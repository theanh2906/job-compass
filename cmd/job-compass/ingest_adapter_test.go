package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"job-compass/internal/ingest"
	"job-compass/internal/model"
	"job-compass/internal/store"
)

func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestIngestAdapterCheckJobAndCheckAll(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/open":
			_, _ = fmt.Fprint(w, `<html><body><h1>Senior Go Engineer</h1></body></html>`)
		case "/closed":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	st := openTestStore(t)
	ctx := context.Background()

	jOpen, err := st.CreateJob(ctx, model.Job{
		Title: "Go Engineer", Company: "Acme", Country: "NZ", URL: srv.URL + "/open",
	})
	if err != nil {
		t.Fatalf("create open job: %v", err)
	}
	jClosed, err := st.CreateJob(ctx, model.Job{
		Title: "Closed Role", Company: "Beta", Country: "SG", URL: srv.URL + "/closed",
	})
	if err != nil {
		t.Fatalf("create closed job: %v", err)
	}
	_, err = st.CreateJob(ctx, model.Job{
		Title: "No URL Role", Company: "Gamma", Country: "AU",
	})
	if err != nil {
		t.Fatalf("create no-url job: %v", err)
	}

	opts := ingest.CheckerOptions{AllowPrivateForTest: true}
	adapter := newIngestAdapter(st, ingest.NewChecker(opts), ingest.NewScraper(opts))

	checkedSingle, err := adapter.CheckJob(ctx, jOpen.ID)
	if err != nil {
		t.Fatalf("CheckJob: %v", err)
	}
	if checkedSingle.HealthStatus != model.HealthOpen || checkedSingle.HealthHTTPCode != 200 {
		t.Fatalf("unexpected single check result: %+v", checkedSingle)
	}

	batchRes, err := adapter.CheckAllJobs(ctx)
	if err != nil {
		t.Fatalf("CheckAllJobs: %v", err)
	}
	if batchRes.Checked != 2 || batchRes.Open != 1 || batchRes.Closed != 1 || batchRes.Unknown != 0 {
		t.Fatalf("unexpected CheckAllJobs tally: %+v", batchRes)
	}

	persistedClosed, err := st.GetJob(ctx, jClosed.ID)
	if err != nil {
		t.Fatalf("GetJob closed: %v", err)
	}
	if persistedClosed.HealthStatus != model.HealthClosed || persistedClosed.HealthHTTPCode != 404 {
		t.Fatalf("expected persisted closed job, got %+v", persistedClosed)
	}
}

func TestIngestAdapterSyncSourceAndSyncAll(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/posting-api/job-board/xero":
			_, _ = fmt.Fprint(w, `{"jobs":[
				{"id":"x1","title":"Senior Go Backend Engineer","team":"Core","location":"Wellington, NZ","isRemote":false,"isListed":true,"jobUrl":"https://jobs.ashbyhq.com/xero/x1","descriptionPlain":"Go microservices"}
			]}`)
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	st := openTestStore(t)
	ctx := context.Background()

	srcOK, err := st.CreateSource(ctx, model.ScraperSource{
		Name:         "Xero",
		Provider:     model.ProviderAshby,
		BoardToken:   "xero",
		Country:      "NZ",
		DefaultTrack: model.TrackBackend,
		DefaultVisa:  "Accredited Employer",
		Enabled:      true,
	})
	if err != nil {
		t.Fatalf("create ok source: %v", err)
	}
	srcDisabled, err := st.CreateSource(ctx, model.ScraperSource{
		Name:       "Disabled",
		Provider:   model.ProviderAshby,
		BoardToken: "none",
		Country:    "NZ",
		Enabled:    false,
	})
	if err != nil {
		t.Fatalf("create disabled source: %v", err)
	}

	opts := ingest.CheckerOptions{
		AllowPrivateForTest: true,
		APIBaseOverrides:    map[string]string{ingest.ProviderAshby: srv.URL},
	}
	adapter := newIngestAdapter(st, ingest.NewChecker(opts), ingest.NewScraper(opts))

	syncRes, err := adapter.SyncSource(ctx, srcOK.ID)
	if err != nil {
		t.Fatalf("SyncSource: %v", err)
	}
	if syncRes.Fetched != 1 || syncRes.Added != 1 || syncRes.Status != "ok" {
		t.Fatalf("unexpected SyncSource result: %+v", syncRes)
	}

	// Second SyncAllSources should skip disabled source and upsert cleanly (Added=0, Updated=1).
	allRes, err := adapter.SyncAllSources(ctx)
	if err != nil {
		t.Fatalf("SyncAllSources: %v", err)
	}
	if len(allRes) != 1 || allRes[0].Updated != 1 || allRes[0].SourceID != srcOK.ID {
		t.Fatalf("unexpected SyncAllSources result: %+v", allRes)
	}

	jobs, err := st.ListJobs(ctx, model.JobFilter{})
	if err != nil || len(jobs) != 1 || jobs[0].VisaSignal != "Accredited Employer" || jobs[0].Track != model.TrackBackend {
		t.Fatalf("unexpected persisted scraped jobs: err=%v jobs=%+v", err, jobs)
	}

	disabledFetched, err := st.GetSource(ctx, srcDisabled.ID)
	if err != nil || disabledFetched.LastRunAt != "" {
		t.Fatalf("disabled source should not run: err=%v src=%+v", err, disabledFetched)
	}
}

func TestBootstrapStarterDataAndScrapedEnrichment(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	src1, kit1, err := bootstrapStarterData(ctx, st)
	if err != nil {
		t.Fatalf("first bootstrapStarterData: %v", err)
	}
	if src1 != 10 || kit1 != 3 {
		t.Fatalf("expected 10 sources and 3 kits seeded, got sources=%d kits=%d", src1, kit1)
	}

	// Idempotent on second run
	src2, kit2, err := bootstrapStarterData(ctx, st)
	if err != nil {
		t.Fatalf("second bootstrapStarterData: %v", err)
	}
	if src2 != 0 || kit2 != 0 {
		t.Fatalf("expected idempotent re-run (0, 0), got sources=%d kits=%d", src2, kit2)
	}

	// Enrichment produces realistic score and open health status
	src := model.ScraperSource{
		Name:         "Linear",
		Provider:     model.ProviderAshby,
		Country:      "REMOTE",
		DefaultTrack: model.TrackFullstack,
		DefaultVisa:  "Remote Worldwide",
	}
	job := toModelJob(ingest.ScrapedJob{
		Title:       "Senior Engineer",
		Company:     "Linear",
		Location:    "Remote",
		URL:         "https://jobs.ashbyhq.com/linear/1",
		Salary:      "$180k",
		Tags:        []string{"Engineering", "Remote"},
		PublishedAt: time.Now().UTC(),
	}, src)
	if job.HealthStatus != model.HealthOpen || job.HealthHTTPCode != 200 || job.LastCheckedAt == "" {
		t.Fatalf("expected open health metadata, got %+v", job)
	}
	if job.MatchScore < 6 || job.MatchScore > 9 {
		t.Fatalf("expected score in [6,9], got %d", job.MatchScore)
	}
}
