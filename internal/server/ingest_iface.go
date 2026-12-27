package server

import (
	"context"

	"job-compass/internal/model"
)

type CheckResult struct {
	Checked int         `json:"checked"`
	Open    int         `json:"open"`
	Closed  int         `json:"closed"`
	Unknown int         `json:"unknown"`
	Jobs    []model.Job `json:"jobs,omitempty"`
}

type SyncResult struct {
	SourceID   string `json:"sourceId,omitempty"`
	SourceName string `json:"sourceName,omitempty"`
	Fetched    int    `json:"fetched"`
	Added      int    `json:"added"`
	Updated    int    `json:"updated"`
	Status     string `json:"status"`
	Error      string `json:"error,omitempty"`
}

// IngestService defines the Wave 2 ATS sync and live job-link health checker contract.
type IngestService interface {
	CheckJob(ctx context.Context, jobID string) (model.Job, error)
	CheckAllJobs(ctx context.Context) (CheckResult, error)
	SyncSource(ctx context.Context, sourceID string) (SyncResult, error)
	SyncAllSources(ctx context.Context) ([]SyncResult, error)
}
