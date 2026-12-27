package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"job-compass/internal/ingest"
	"job-compass/internal/model"
	"job-compass/internal/server"
	"job-compass/internal/store"
)

type ingestAdapter struct {
	store   *store.Store
	checker *ingest.Checker
	scraper *ingest.Scraper
}

func newIngestAdapter(st *store.Store, checker *ingest.Checker, scraper *ingest.Scraper) *ingestAdapter {
	return &ingestAdapter{
		store:   st,
		checker: checker,
		scraper: scraper,
	}
}

func (a *ingestAdapter) CheckJob(ctx context.Context, jobID string) (model.Job, error) {
	job, err := a.store.GetJob(ctx, jobID)
	if err != nil {
		return model.Job{}, err
	}
	if strings.TrimSpace(job.URL) == "" {
		return a.store.UpdateJobHealth(ctx, job.ID, model.HealthUnknown, 0, "job has no url", time.Now().UTC().Format(time.RFC3339))
	}
	res := a.checker.Check(ctx, job.URL)
	return a.persistJobCheck(ctx, job.ID, res)
}

func (a *ingestAdapter) CheckAllJobs(ctx context.Context) (server.CheckResult, error) {
	jobs, err := a.store.ListJobs(ctx, model.JobFilter{})
	if err != nil {
		return server.CheckResult{}, err
	}

	targets := make([]model.Job, 0, len(jobs))
	urls := make([]string, 0, len(jobs))
	for _, j := range jobs {
		if strings.TrimSpace(j.URL) == "" {
			continue
		}
		targets = append(targets, j)
		urls = append(urls, j.URL)
	}

	out := server.CheckResult{Jobs: make([]model.Job, 0, len(targets))}
	if len(targets) == 0 {
		return out, nil
	}

	results := a.checker.CheckBatch(ctx, urls)
	for i, job := range targets {
		updated, err := a.persistJobCheck(ctx, job.ID, results[i])
		if err != nil {
			return out, err
		}
		out.Checked++
		switch updated.HealthStatus {
		case model.HealthOpen:
			out.Open++
		case model.HealthClosed:
			out.Closed++
		default:
			out.Unknown++
		}
		out.Jobs = append(out.Jobs, updated)
	}
	return out, nil
}

func (a *ingestAdapter) SyncSource(ctx context.Context, sourceID string) (server.SyncResult, error) {
	src, err := a.store.GetSource(ctx, sourceID)
	if err != nil {
		return server.SyncResult{}, err
	}
	return a.syncOneSource(ctx, src)
}

func (a *ingestAdapter) SyncAllSources(ctx context.Context) ([]server.SyncResult, error) {
	sources, err := a.store.ListSources(ctx)
	if err != nil {
		return nil, err
	}
	results := make([]server.SyncResult, 0, len(sources))
	for _, src := range sources {
		if !src.Enabled {
			continue
		}
		res, _ := a.syncOneSource(ctx, src)
		results = append(results, res)
	}
	return results, nil
}

func (a *ingestAdapter) syncOneSource(ctx context.Context, src model.ScraperSource) (server.SyncResult, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	spec := ingest.SourceSpec{
		ID:             src.ID,
		Name:           src.Name,
		Provider:       src.Provider,
		Endpoint:       src.BoardToken,
		Keywords:       src.Keywords,
		DefaultCountry: src.Country,
	}

	scraped, err := a.scraper.ScrapeSource(ctx, spec)
	if err != nil {
		_, _ = a.store.RecordSourceRun(ctx, src.ID, now, "error: "+err.Error(), 0)
		return server.SyncResult{
			SourceID:   src.ID,
			SourceName: src.Name,
			Status:     "error",
			Error:      err.Error(),
		}, err
	}

	incoming := make([]model.Job, 0, len(scraped))
	for _, item := range scraped {
		incoming = append(incoming, toModelJob(item, src))
	}

	upserted, err := a.store.UpsertJobs(ctx, incoming)
	if err != nil {
		_, _ = a.store.RecordSourceRun(ctx, src.ID, now, "error: "+err.Error(), 0)
		return server.SyncResult{
			SourceID:   src.ID,
			SourceName: src.Name,
			Fetched:    len(scraped),
			Status:     "error",
			Error:      err.Error(),
		}, err
	}

	_, _ = a.store.RecordSourceRun(ctx, src.ID, now, "ok", upserted.Inserted)
	return server.SyncResult{
		SourceID:   src.ID,
		SourceName: src.Name,
		Fetched:    len(scraped),
		Added:      upserted.Inserted,
		Updated:    upserted.Updated,
		Status:     "ok",
	}, nil
}

func (a *ingestAdapter) persistJobCheck(ctx context.Context, jobID string, res ingest.CheckResult) (model.Job, error) {
	healthStatus := mapHealthStatus(res.Status)
	detail := strings.TrimSpace(res.Reason)
	if res.Error != "" {
		if detail != "" {
			detail = fmt.Sprintf("%s: %s", detail, res.Error)
		} else {
			detail = res.Error
		}
	}
	checkedAt := res.CheckedAt
	if checkedAt.IsZero() {
		checkedAt = time.Now().UTC()
	}
	return a.store.UpdateJobHealth(ctx, jobID, healthStatus, res.HTTPStatus, detail, checkedAt.Format(time.RFC3339))
}

func mapHealthStatus(ingestStatus string) string {
	switch strings.ToUpper(strings.TrimSpace(ingestStatus)) {
	case ingest.LinkStatusOpen:
		return model.HealthOpen
	case ingest.LinkStatusClosed:
		return model.HealthClosed
	default:
		return model.HealthUnknown
	}
}

func toModelJob(item ingest.ScrapedJob, src model.ScraperSource) model.Job {
	country := model.NormalizeCountry(firstNonEmpty(item.Country, src.Country, "GLOBAL"))
	workMode, ok := model.NormalizeWorkMode(item.WorkMode)
	if !ok {
		workMode = model.InferWorkMode(item.Location, item.Title)
	}
	track, ok := model.NormalizeTrack(item.Track)
	if !ok {
		track, ok = model.NormalizeTrack(src.DefaultTrack)
		if !ok {
			track = model.TrackOther
		}
	}

	verifiedDate := time.Now().UTC().Format("2006-01-02")
	if !item.PublishedAt.IsZero() {
		verifiedDate = item.PublishedAt.UTC().Format("2006-01-02")
	}

	whyFit := strings.TrimSpace(item.Description)
	if len(whyFit) > 280 {
		whyFit = strings.TrimSpace(whyFit[:277]) + "..."
	}

	return model.Job{
		Source:       firstNonEmpty(item.Source, src.Name, src.Provider),
		Title:        item.Title,
		Company:      firstNonEmpty(item.Company, src.Name),
		Country:      country,
		Location:     item.Location,
		WorkMode:     workMode,
		Track:        track,
		URL:          item.URL,
		Salary:       item.Salary,
		VisaSignal:   firstNonEmpty(src.DefaultVisa, "Check Visa"),
		MatchScore:   7,
		StackMatched: item.Tags,
		WhyFit:       whyFit,
		Status:       model.StatusSaved,
		HealthStatus: model.HealthUnverified,
		VerifiedDate: verifiedDate,
		IsNew:        true,
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
