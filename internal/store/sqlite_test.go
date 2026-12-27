package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"job-compass/internal/model"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "nested", "job-compass.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open(%s): %v", dbPath, err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestOpenPragmasAndCounts(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	var journal string
	if err := st.db.QueryRowContext(ctx, `PRAGMA journal_mode;`).Scan(&journal); err != nil {
		t.Fatalf("PRAGMA journal_mode: %v", err)
	}
	if journal != "wal" {
		t.Fatalf("expected journal_mode=wal, got %q", journal)
	}

	var fk int
	if err := st.db.QueryRowContext(ctx, `PRAGMA foreign_keys;`).Scan(&fk); err != nil {
		t.Fatalf("PRAGMA foreign_keys: %v", err)
	}
	if fk != 1 {
		t.Fatalf("expected foreign_keys=1, got %d", fk)
	}

	counts, err := st.HealthCounts(ctx)
	if err != nil {
		t.Fatalf("HealthCounts: %v", err)
	}
	if counts["jobs"] != 0 || counts["kits"] != 0 || counts["sources"] != 0 || counts["users"] != 0 {
		t.Fatalf("unexpected initial counts: %+v", counts)
	}
}

func TestJobCRUDFilterSortAndStats(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	j1, err := st.CreateJob(ctx, model.Job{
		ID:           "job-1",
		Source:       "Ashby",
		Title:        "Senior Go Backend Engineer",
		Company:      "Acme Cloud",
		Country:      "nz",
		Location:     "Auckland (Hybrid, 2d WFH)",
		Track:        "backend",
		URL:          "https://jobs.example.com/acme/1",
		VisaSignal:   "Accredited Employer AEWV",
		MatchScore:   9,
		StackMatched: []string{"Go", "SQLite"},
		Status:       "shortlist",
		HealthStatus: "open",
	})
	if err != nil {
		t.Fatalf("CreateJob j1: %v", err)
	}
	if j1.Country != "NZ" || j1.WorkMode != model.WorkModeHybrid {
		t.Fatalf("expected normalized country NZ & workMode hybrid, got %q / %q", j1.Country, j1.WorkMode)
	}

	_, err = st.CreateJob(ctx, model.Job{
		ID:           "job-2",
		Source:       "Remotive",
		Title:        "Staff AI Platform Engineer",
		Company:      "Beta Labs",
		Country:      "REMOTE",
		Location:     "Remote APAC",
		Track:        "ai",
		URL:          "https://jobs.example.com/beta/2",
		VisaSignal:   "Global Remote",
		MatchScore:   10,
		Status:       "applied",
		HealthStatus: "open",
	})
	if err != nil {
		t.Fatalf("CreateJob j2: %v", err)
	}

	_, err = st.CreateJob(ctx, model.Job{
		ID:           "job-3",
		Source:       "Seek",
		Title:        "Frontend Engineer",
		Company:      "Charlie Co",
		Country:      "AU",
		Location:     "Sydney Onsite",
		Track:        "frontend",
		URL:          "https://jobs.example.com/charlie/3",
		MatchScore:   6,
		Status:       "saved",
		HealthStatus: "closed",
	})
	if err != nil {
		t.Fatalf("CreateJob j3: %v", err)
	}

	// Filter by country + minScore + q
	list, err := st.ListJobs(ctx, model.JobFilter{Country: "NZ", MinScore: 8, Q: "sqlite"})
	if err != nil {
		t.Fatalf("ListJobs NZ: %v", err)
	}
	if len(list) != 1 || list[0].ID != "job-1" {
		t.Fatalf("expected only job-1, got %+v", list)
	}

	// Filter by visa + workMode
	list, err = st.ListJobs(ctx, model.JobFilter{Visa: "aewv", WorkMode: "hybrid"})
	if err != nil {
		t.Fatalf("ListJobs visa+workMode: %v", err)
	}
	if len(list) != 1 || list[0].ID != "job-1" {
		t.Fatalf("expected job-1 for visa+workMode filter, got %+v", list)
	}

	// Sort company_asc
	list, err = st.ListJobs(ctx, model.JobFilter{Sort: "company_asc"})
	if err != nil {
		t.Fatalf("ListJobs company_asc: %v", err)
	}
	if len(list) != 3 || list[0].Company != "Acme Cloud" || list[2].Company != "Charlie Co" {
		t.Fatalf("unexpected company_asc order: %+v", list)
	}

	// Patch job-1 to applied -> auto-populates appliedAt
	appliedStatus := model.StatusApplied
	notes := "Submitted via portal"
	patched, err := st.UpdateJob(ctx, "job-1", JobPatch{Status: &appliedStatus, Notes: &notes})
	if err != nil {
		t.Fatalf("UpdateJob: %v", err)
	}
	if patched.Status != model.StatusApplied || patched.AppliedAt == "" || patched.Notes != notes {
		t.Fatalf("unexpected patched job: %+v", patched)
	}

	stats, err := st.Stats(ctx)
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if stats.Total != 3 || stats.ByStatus["applied"] != 2 || stats.ByCountry["NZ"] != 1 || stats.ByHealth["closed"] != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}

	if err := st.DeleteJob(ctx, "job-3"); err != nil {
		t.Fatalf("DeleteJob: %v", err)
	}
	if _, err := st.GetJob(ctx, "job-3"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestUpsertJobsPreservesUserStateAndCanonicalURL(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	_, err := st.CreateJob(ctx, model.Job{
		ID:         "orig-nz-1",
		Source:     "Ashby",
		Title:      "Senior Engineer",
		Company:    "Kauri Tech",
		Country:    "NZ",
		Location:   "Wellington (Hybrid)",
		Track:      "fullstack",
		URL:        "https://jobs.ashbyhq.com/kauri/role-123/",
		MatchScore: 8,
		Status:     "applied",
		Notes:      "Spoke with hiring manager",
		AppliedAt:  "2026-12-20T09:00:00Z",
	})
	if err != nil {
		t.Fatalf("CreateJob: %v", err)
	}

	// Incoming job has a DIFFERENT id, uppercase host, tracking utm_source, and default status/empty notes.
	res, err := st.UpsertJobs(ctx, []model.Job{
		{
			ID:         "new-scraped-id",
			Source:     "Ashby Sync",
			Title:      "Senior Engineer (Updated Title)",
			Company:    "Kauri Tech",
			Country:    "NZ",
			Location:   "Wellington (Hybrid)",
			Track:      "fullstack",
			URL:        "https://JOBS.ASHBYHQ.COM/kauri/role-123?utm_source=seek#top",
			MatchScore: 10,
			Status:     "saved",
			Notes:      "",
		},
		{
			ID:         "brand-new-2",
			Source:     "Remotive",
			Title:      "Backend Engineer",
			Company:    "Kiwi Cloud",
			Country:    "NZ",
			Location:   "Remote NZ",
			Track:      "backend",
			URL:        "https://example.com/kiwi/2",
			MatchScore: 9,
		},
	})
	if err != nil {
		t.Fatalf("UpsertJobs: %v", err)
	}
	if res.Updated != 1 || res.Inserted != 1 || res.Total != 2 {
		t.Fatalf("unexpected UpsertJobs counts: %+v", res)
	}

	got, err := st.GetJob(ctx, "orig-nz-1")
	if err != nil {
		t.Fatalf("GetJob(orig-nz-1): %v", err)
	}
	if got.Title != "Senior Engineer (Updated Title)" || got.MatchScore != 10 {
		t.Fatalf("expected metadata updated, got %+v", got)
	}
	if got.Status != "applied" || got.Notes != "Spoke with hiring manager" || got.AppliedAt != "2026-12-20T09:00:00Z" {
		t.Fatalf("expected user fields preserved, got status=%q notes=%q appliedAt=%q", got.Status, got.Notes, got.AppliedAt)
	}
	if _, err := st.GetJob(ctx, "new-scraped-id"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected original id to be preserved instead of creating new-scraped-id")
	}

	// Overlay compatibility test
	overlayUpdated, err := st.ApplyJobOverlays(ctx,
		map[string]string{"brand-new-2": "Interview"},
		map[string]string{"brand-new-2": "Round 1 scheduled"},
	)
	if err != nil {
		t.Fatalf("ApplyJobOverlays: %v", err)
	}
	if overlayUpdated != 1 {
		t.Fatalf("expected 1 overlay updated, got %d", overlayUpdated)
	}
	got2, err := st.GetJob(ctx, "brand-new-2")
	if err != nil {
		t.Fatalf("GetJob(brand-new-2): %v", err)
	}
	if got2.Status != model.StatusInterview || got2.Notes != "Round 1 scheduled" {
		t.Fatalf("unexpected overlay result: %+v", got2)
	}
}

func TestKitsSourcesAndUsersCRUD(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	kit, err := st.CreateKit(ctx, model.ApplicationAsset{
		Kind:     "cover_letter",
		Market:   "nz",
		Track:    "fullstack",
		Title:    "Track A Cover Letter",
		Content:  "Kia ora team, ...",
		Tags:     []string{"aewv", "go"},
		IsPinned: true,
	})
	if err != nil {
		t.Fatalf("CreateKit: %v", err)
	}
	kits, err := st.ListKits(ctx, "cover_letter", "NZ", "fullstack")
	if err != nil || len(kits) != 1 || kits[0].ID != kit.ID {
		t.Fatalf("ListKits mismatch: err=%v kits=%+v", err, kits)
	}
	newTitle := "Track A Cover Letter v2"
	updatedKit, err := st.UpdateKit(ctx, kit.ID, KitPatch{Title: &newTitle})
	if err != nil || updatedKit.Title != newTitle {
		t.Fatalf("UpdateKit mismatch: err=%v kit=%+v", err, updatedKit)
	}
	if err := st.DeleteKit(ctx, kit.ID); err != nil {
		t.Fatalf("DeleteKit: %v", err)
	}

	src, err := st.CreateSource(ctx, model.ScraperSource{
		Name:         "Xero Ashby",
		Provider:     "ashby",
		BoardToken:   "xero",
		Country:      "NZ",
		DefaultTrack: "ai",
		DefaultVisa:  "Accredited Employer",
		Keywords:     []string{"engineer", "ai"},
		Enabled:      true,
	})
	if err != nil {
		t.Fatalf("CreateSource: %v", err)
	}
	src, err = st.RecordSourceRun(ctx, src.ID, "2026-12-28T02:10:00Z", "ok", 4)
	if err != nil || src.LastAddedCount != 4 || src.LastStatus != "ok" {
		t.Fatalf("RecordSourceRun mismatch: err=%v src=%+v", err, src)
	}
	if err := st.DeleteSource(ctx, src.ID); err != nil {
		t.Fatalf("DeleteSource: %v", err)
	}

	u, created, err := st.EnsureAdminUser(ctx, "Admin@Example.com", "hash1")
	if err != nil || !created || u.Email != "admin@example.com" {
		t.Fatalf("EnsureAdminUser 1 mismatch: err=%v created=%v u=%+v", err, created, u)
	}
	_, created2, err := st.EnsureAdminUser(ctx, "admin@example.com", "hash2")
	if err != nil || created2 {
		t.Fatalf("EnsureAdminUser 2 should be idempotent: err=%v created=%v", err, created2)
	}
}
