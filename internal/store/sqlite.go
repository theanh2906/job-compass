package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"job-compass/internal/model"

	_ "modernc.org/sqlite"
)

var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("conflict")
	ErrInvalid  = errors.New("invalid input")
)

type Store struct {
	mu   sync.Mutex
	db   *sql.DB
	path string
}

type JobPatch struct {
	Source         *string
	Title          *string
	Company        *string
	Country        *string
	Location       *string
	WorkMode       *string
	Track          *string
	URL            *string
	Salary         *string
	Currency       *string
	VisaSignal     *string
	MatchScore     *int
	StackMatched   *[]string
	WhyFit         *string
	Status         *string
	Notes          *string
	HealthStatus   *string
	HealthHTTPCode *int
	HealthDetail   *string
	LastCheckedAt  *string
	VerifiedDate   *string
	IsNew          *bool
	AppliedAt      *string
}

type KitPatch struct {
	Kind     *string
	Market   *string
	Track    *string
	Title    *string
	Subtitle *string
	Content  *string
	Tags     *[]string
	IsPinned *bool
}

type SourcePatch struct {
	Name           *string
	Provider       *string
	BoardToken     *string
	Country        *string
	DefaultTrack   *string
	DefaultVisa    *string
	Keywords       *[]string
	Enabled        *bool
	LastRunAt      *string
	LastStatus     *string
	LastAddedCount *int
}

func Open(dbPath string) (*Store, error) {
	trimmed := strings.TrimSpace(dbPath)
	if trimmed == "" {
		return nil, fmt.Errorf("sqlite db path is required")
	}
	if trimmed != ":memory:" && !strings.HasPrefix(trimmed, "file:") {
		if err := os.MkdirAll(filepath.Dir(trimmed), 0o755); err != nil {
			return nil, fmt.Errorf("create sqlite dir: %w", err)
		}
	}

	db, err := sql.Open("sqlite", trimmed)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %s: %w", trimmed, err)
	}
	db.SetMaxOpenConns(1)

	for _, pragma := range []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA synchronous=NORMAL;",
		"PRAGMA busy_timeout=5000;",
		"PRAGMA foreign_keys=ON;",
	} {
		if _, err := db.Exec(pragma); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("exec %s: %w", pragma, err)
		}
	}

	if err := migrateSchema(db); err != nil {
		_ = db.Close()
		return nil, err
	}

	return &Store{db: db, path: trimmed}, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func migrateSchema(db *sql.DB) error {
	ddl := []string{
		`CREATE TABLE IF NOT EXISTS jobs (
			id TEXT PRIMARY KEY,
			source TEXT NOT NULL DEFAULT '',
			title TEXT NOT NULL DEFAULT '',
			company TEXT NOT NULL DEFAULT '',
			country TEXT NOT NULL DEFAULT '',
			location TEXT NOT NULL DEFAULT '',
			work_mode TEXT NOT NULL DEFAULT 'unknown',
			track TEXT NOT NULL DEFAULT 'other',
			url TEXT NOT NULL DEFAULT '',
			canonical_url TEXT NOT NULL DEFAULT '',
			salary TEXT NOT NULL DEFAULT '',
			currency TEXT NOT NULL DEFAULT '',
			visa_signal TEXT NOT NULL DEFAULT '',
			match_score INTEGER NOT NULL DEFAULT 0,
			stack_matched_json TEXT NOT NULL DEFAULT '[]',
			why_fit TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'saved',
			notes TEXT NOT NULL DEFAULT '',
			health_status TEXT NOT NULL DEFAULT 'unknown',
			health_http_code INTEGER NOT NULL DEFAULT 0,
			health_detail TEXT NOT NULL DEFAULT '',
			last_checked_at TEXT NOT NULL DEFAULT '',
			verified_date TEXT NOT NULL DEFAULT '',
			is_new INTEGER NOT NULL DEFAULT 0,
			applied_at TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_jobs_canonical_url ON jobs(canonical_url);`,
		`CREATE INDEX IF NOT EXISTS idx_jobs_country ON jobs(country);`,
		`CREATE INDEX IF NOT EXISTS idx_jobs_status ON jobs(status);`,
		`CREATE INDEX IF NOT EXISTS idx_jobs_track ON jobs(track);`,
		`CREATE INDEX IF NOT EXISTS idx_jobs_work_mode ON jobs(work_mode);`,
		`CREATE INDEX IF NOT EXISTS idx_jobs_health_status ON jobs(health_status);`,
		`CREATE INDEX IF NOT EXISTS idx_jobs_match_score ON jobs(match_score DESC);`,

		`CREATE TABLE IF NOT EXISTS application_assets (
			id TEXT PRIMARY KEY,
			kind TEXT NOT NULL,
			market TEXT NOT NULL DEFAULT 'GLOBAL',
			track TEXT NOT NULL DEFAULT 'other',
			title TEXT NOT NULL,
			subtitle TEXT NOT NULL DEFAULT '',
			content TEXT NOT NULL DEFAULT '',
			tags_json TEXT NOT NULL DEFAULT '[]',
			is_pinned INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_assets_kind_market ON application_assets(kind, market);`,

		`CREATE TABLE IF NOT EXISTS scraper_sources (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			provider TEXT NOT NULL,
			board_token TEXT NOT NULL DEFAULT '',
			country TEXT NOT NULL DEFAULT '',
			default_track TEXT NOT NULL DEFAULT 'other',
			default_visa TEXT NOT NULL DEFAULT '',
			keywords_json TEXT NOT NULL DEFAULT '[]',
			enabled INTEGER NOT NULL DEFAULT 1,
			last_run_at TEXT NOT NULL DEFAULT '',
			last_status TEXT NOT NULL DEFAULT '',
			last_added_count INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,

		`CREATE TABLE IF NOT EXISTS users (
			id TEXT PRIMARY KEY,
			email TEXT NOT NULL UNIQUE,
			password_hash TEXT NOT NULL,
			role TEXT NOT NULL DEFAULT 'admin',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
	}

	for _, stmt := range ddl {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("migrate schema: %w", err)
		}
	}
	return nil
}

func nowRFC3339() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func newID(prefix string) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}

func encodeStringSlice(items []string) string {
	if len(items) == 0 {
		return "[]"
	}
	cleaned := make([]string, 0, len(items))
	for _, item := range items {
		t := strings.TrimSpace(item)
		if t != "" {
			cleaned = append(cleaned, t)
		}
	}
	if len(cleaned) == 0 {
		return "[]"
	}
	raw, err := json.Marshal(cleaned)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

func decodeStringSlice(raw string) []string {
	var out []string
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func normalizeJobForInsert(job model.Job, now string) model.Job {
	if strings.TrimSpace(job.ID) == "" {
		job.ID = newID("job")
	} else {
		job.ID = strings.TrimSpace(job.ID)
	}
	job.Source = strings.TrimSpace(job.Source)
	job.Title = strings.TrimSpace(job.Title)
	job.Company = strings.TrimSpace(job.Company)
	job.Country = model.NormalizeCountry(job.Country)
	job.Location = strings.TrimSpace(job.Location)
	if wm, ok := model.NormalizeWorkMode(job.WorkMode); ok && wm != model.WorkModeUnknown {
		job.WorkMode = wm
	} else {
		job.WorkMode = model.InferWorkMode(job.Location, job.Title)
	}
	if tr, ok := model.NormalizeTrack(job.Track); ok {
		job.Track = tr
	} else {
		job.Track = model.TrackOther
	}
	job.URL = strings.TrimSpace(job.URL)
	job.Salary = strings.TrimSpace(job.Salary)
	job.Currency = strings.ToUpper(strings.TrimSpace(job.Currency))
	job.VisaSignal = strings.TrimSpace(job.VisaSignal)
	job.MatchScore = model.ClampScore(job.MatchScore)
	if job.StackMatched == nil {
		job.StackMatched = []string{}
	}
	job.WhyFit = strings.TrimSpace(job.WhyFit)
	if st, ok := model.NormalizeStatus(job.Status); ok {
		job.Status = st
	} else {
		job.Status = model.StatusSaved
	}
	job.Notes = strings.TrimSpace(job.Notes)
	if hs, ok := model.NormalizeHealthStatus(job.HealthStatus); ok {
		job.HealthStatus = hs
	} else {
		job.HealthStatus = model.HealthUnknown
	}
	job.HealthDetail = strings.TrimSpace(job.HealthDetail)
	job.LastCheckedAt = strings.TrimSpace(job.LastCheckedAt)
	job.VerifiedDate = strings.TrimSpace(job.VerifiedDate)
	job.AppliedAt = strings.TrimSpace(job.AppliedAt)
	if job.Status == model.StatusApplied && job.AppliedAt == "" {
		job.AppliedAt = now
	}
	if strings.TrimSpace(job.CreatedAt) == "" {
		job.CreatedAt = now
	}
	if strings.TrimSpace(job.UpdatedAt) == "" {
		job.UpdatedAt = now
	}
	return job
}

func scanJobRow(scanner interface{ Scan(...any) error }) (model.Job, error) {
	var job model.Job
	var stackJSON string
	var isNewInt int
	err := scanner.Scan(
		&job.ID, &job.Source, &job.Title, &job.Company, &job.Country, &job.Location,
		&job.WorkMode, &job.Track, &job.URL, &job.Salary, &job.Currency, &job.VisaSignal,
		&job.MatchScore, &stackJSON, &job.WhyFit, &job.Status, &job.Notes,
		&job.HealthStatus, &job.HealthHTTPCode, &job.HealthDetail, &job.LastCheckedAt,
		&job.VerifiedDate, &isNewInt, &job.AppliedAt, &job.CreatedAt, &job.UpdatedAt,
	)
	if err != nil {
		return model.Job{}, err
	}
	job.StackMatched = decodeStringSlice(stackJSON)
	job.IsNew = isNewInt != 0
	return job, nil
}

const jobSelectCols = `id, source, title, company, country, location, work_mode, track, url,
	salary, currency, visa_signal, match_score, stack_matched_json, why_fit, status, notes,
	health_status, health_http_code, health_detail, last_checked_at, verified_date, is_new,
	applied_at, created_at, updated_at`

func (s *Store) HealthCounts(ctx context.Context) (map[string]int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	counts := map[string]int{"jobs": 0, "kits": 0, "sources": 0, "users": 0}
	queries := map[string]string{
		"jobs":    `SELECT COUNT(*) FROM jobs`,
		"kits":    `SELECT COUNT(*) FROM application_assets`,
		"sources": `SELECT COUNT(*) FROM scraper_sources`,
		"users":   `SELECT COUNT(*) FROM users`,
	}
	for k, q := range queries {
		var n int
		if err := s.db.QueryRowContext(ctx, q).Scan(&n); err != nil {
			return nil, err
		}
		counts[k] = n
	}
	return counts, nil
}

func (s *Store) ListJobs(ctx context.Context, f model.JobFilter) ([]model.Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var where []string
	var args []any

	if q := strings.TrimSpace(f.Q); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		where = append(where, `(LOWER(title) LIKE ? OR LOWER(company) LIKE ? OR LOWER(location) LIKE ? OR LOWER(why_fit) LIKE ? OR LOWER(notes) LIKE ? OR LOWER(stack_matched_json) LIKE ? OR LOWER(source) LIKE ? OR LOWER(visa_signal) LIKE ?)`)
		for i := 0; i < 8; i++ {
			args = append(args, like)
		}
	}
	if c := model.NormalizeCountry(f.Country); c != "" && c != "ALL" {
		where = append(where, `UPPER(country) = ?`)
		args = append(args, c)
	}
	if wm := strings.TrimSpace(f.WorkMode); wm != "" && strings.ToLower(wm) != "all" {
		if norm, ok := model.NormalizeWorkMode(wm); ok {
			where = append(where, `work_mode = ?`)
			args = append(args, norm)
		}
	}
	if tr := strings.TrimSpace(f.Track); tr != "" && strings.ToLower(tr) != "all" {
		if norm, ok := model.NormalizeTrack(tr); ok {
			where = append(where, `track = ?`)
			args = append(args, norm)
		}
	}
	if visa := strings.TrimSpace(f.Visa); visa != "" && strings.ToLower(visa) != "all" {
		where = append(where, `LOWER(visa_signal) LIKE ?`)
		args = append(args, "%"+strings.ToLower(visa)+"%")
	}
	if st := strings.TrimSpace(f.Status); st != "" && strings.ToLower(st) != "all" {
		parts := strings.Split(st, ",")
		var placeholders []string
		for _, part := range parts {
			if norm, ok := model.NormalizeStatus(part); ok {
				placeholders = append(placeholders, "?")
				args = append(args, norm)
			}
		}
		if len(placeholders) > 0 {
			where = append(where, `status IN (`+strings.Join(placeholders, ",")+`)`)
		}
	}
	if h := strings.TrimSpace(f.Health); h != "" && strings.ToLower(h) != "all" {
		if norm, ok := model.NormalizeHealthStatus(h); ok {
			where = append(where, `health_status = ?`)
			args = append(args, norm)
		}
	}
	if f.MinScore > 0 {
		where = append(where, `match_score >= ?`)
		args = append(args, f.MinScore)
	}
	if src := strings.TrimSpace(f.Source); src != "" && strings.ToLower(src) != "all" {
		where = append(where, `LOWER(source) LIKE ?`)
		args = append(args, "%"+strings.ToLower(src)+"%")
	}

	query := `SELECT ` + jobSelectCols + ` FROM jobs`
	if len(where) > 0 {
		query += ` WHERE ` + strings.Join(where, " AND ")
	}

	switch strings.ToLower(strings.TrimSpace(f.Sort)) {
	case "updated_desc":
		query += ` ORDER BY updated_at DESC, match_score DESC, id ASC`
	case "newest":
		query += ` ORDER BY created_at DESC, verified_date DESC, id ASC`
	case "company_asc":
		query += ` ORDER BY LOWER(company) ASC, match_score DESC, id ASC`
	default:
		query += ` ORDER BY match_score DESC, updated_at DESC, id ASC`
	}

	if f.Limit > 0 {
		query += ` LIMIT ?`
		args = append(args, f.Limit)
		if f.Offset > 0 {
			query += ` OFFSET ?`
			args = append(args, f.Offset)
		}
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	jobs := make([]model.Job, 0)
	for rows.Next() {
		job, err := scanJobRow(rows)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

func (s *Store) GetJob(ctx context.Context, id string) (model.Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	row := s.db.QueryRowContext(ctx, `SELECT `+jobSelectCols+` FROM jobs WHERE id = ?`, strings.TrimSpace(id))
	job, err := scanJobRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Job{}, ErrNotFound
	}
	return job, err
}

func (s *Store) CreateJob(ctx context.Context, job model.Job) (model.Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if strings.TrimSpace(job.Title) == "" && strings.TrimSpace(job.URL) == "" {
		return model.Job{}, fmt.Errorf("%w: title or url is required", ErrInvalid)
	}
	now := nowRFC3339()
	job = normalizeJobForInsert(job, now)
	canon := model.CanonicalizeURL(job.URL)

	_, err := s.db.ExecContext(ctx, `INSERT INTO jobs (
		id, source, title, company, country, location, work_mode, track, url, canonical_url,
		salary, currency, visa_signal, match_score, stack_matched_json, why_fit, status, notes,
		health_status, health_http_code, health_detail, last_checked_at, verified_date, is_new,
		applied_at, created_at, updated_at
	) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		job.ID, job.Source, job.Title, job.Company, job.Country, job.Location, job.WorkMode,
		job.Track, job.URL, canon, job.Salary, job.Currency, job.VisaSignal, job.MatchScore,
		encodeStringSlice(job.StackMatched), job.WhyFit, job.Status, job.Notes, job.HealthStatus,
		job.HealthHTTPCode, job.HealthDetail, job.LastCheckedAt, job.VerifiedDate, boolToInt(job.IsNew),
		job.AppliedAt, job.CreatedAt, job.UpdatedAt,
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return model.Job{}, ErrConflict
		}
		return model.Job{}, err
	}
	return job, nil
}

func (s *Store) UpdateJob(ctx context.Context, id string, patch JobPatch) (model.Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	row := s.db.QueryRowContext(ctx, `SELECT `+jobSelectCols+` FROM jobs WHERE id = ?`, strings.TrimSpace(id))
	cur, err := scanJobRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Job{}, ErrNotFound
	}
	if err != nil {
		return model.Job{}, err
	}

	if patch.Source != nil {
		cur.Source = strings.TrimSpace(*patch.Source)
	}
	if patch.Title != nil {
		cur.Title = strings.TrimSpace(*patch.Title)
	}
	if patch.Company != nil {
		cur.Company = strings.TrimSpace(*patch.Company)
	}
	if patch.Country != nil {
		cur.Country = model.NormalizeCountry(*patch.Country)
	}
	if patch.Location != nil {
		cur.Location = strings.TrimSpace(*patch.Location)
	}
	if patch.WorkMode != nil {
		wm, ok := model.NormalizeWorkMode(*patch.WorkMode)
		if !ok {
			return model.Job{}, fmt.Errorf("%w: invalid workMode", ErrInvalid)
		}
		cur.WorkMode = wm
	}
	if patch.Track != nil {
		tr, ok := model.NormalizeTrack(*patch.Track)
		if !ok {
			return model.Job{}, fmt.Errorf("%w: invalid track", ErrInvalid)
		}
		cur.Track = tr
	}
	if patch.URL != nil {
		cur.URL = strings.TrimSpace(*patch.URL)
	}
	if patch.Salary != nil {
		cur.Salary = strings.TrimSpace(*patch.Salary)
	}
	if patch.Currency != nil {
		cur.Currency = strings.ToUpper(strings.TrimSpace(*patch.Currency))
	}
	if patch.VisaSignal != nil {
		cur.VisaSignal = strings.TrimSpace(*patch.VisaSignal)
	}
	if patch.MatchScore != nil {
		cur.MatchScore = model.ClampScore(*patch.MatchScore)
	}
	if patch.StackMatched != nil {
		cur.StackMatched = append([]string(nil), (*patch.StackMatched)...)
	}
	if patch.WhyFit != nil {
		cur.WhyFit = strings.TrimSpace(*patch.WhyFit)
	}
	if patch.Status != nil {
		st, ok := model.NormalizeStatus(*patch.Status)
		if !ok {
			return model.Job{}, fmt.Errorf("%w: invalid status", ErrInvalid)
		}
		cur.Status = st
	}
	if patch.Notes != nil {
		cur.Notes = strings.TrimSpace(*patch.Notes)
	}
	if patch.HealthStatus != nil {
		hs, ok := model.NormalizeHealthStatus(*patch.HealthStatus)
		if !ok {
			return model.Job{}, fmt.Errorf("%w: invalid healthStatus", ErrInvalid)
		}
		cur.HealthStatus = hs
	}
	if patch.HealthHTTPCode != nil {
		cur.HealthHTTPCode = *patch.HealthHTTPCode
	}
	if patch.HealthDetail != nil {
		cur.HealthDetail = strings.TrimSpace(*patch.HealthDetail)
	}
	if patch.LastCheckedAt != nil {
		cur.LastCheckedAt = strings.TrimSpace(*patch.LastCheckedAt)
	}
	if patch.VerifiedDate != nil {
		cur.VerifiedDate = strings.TrimSpace(*patch.VerifiedDate)
	}
	if patch.IsNew != nil {
		cur.IsNew = *patch.IsNew
	}
	if patch.AppliedAt != nil {
		cur.AppliedAt = strings.TrimSpace(*patch.AppliedAt)
	}

	now := nowRFC3339()
	if cur.Status == model.StatusApplied && cur.AppliedAt == "" && patch.AppliedAt == nil {
		cur.AppliedAt = now
	}
	cur.UpdatedAt = now
	canon := model.CanonicalizeURL(cur.URL)

	_, err = s.db.ExecContext(ctx, `UPDATE jobs SET
		source=?, title=?, company=?, country=?, location=?, work_mode=?, track=?, url=?, canonical_url=?,
		salary=?, currency=?, visa_signal=?, match_score=?, stack_matched_json=?, why_fit=?, status=?, notes=?,
		health_status=?, health_http_code=?, health_detail=?, last_checked_at=?, verified_date=?, is_new=?,
		applied_at=?, updated_at=?
		WHERE id=?`,
		cur.Source, cur.Title, cur.Company, cur.Country, cur.Location, cur.WorkMode, cur.Track,
		cur.URL, canon, cur.Salary, cur.Currency, cur.VisaSignal, cur.MatchScore,
		encodeStringSlice(cur.StackMatched), cur.WhyFit, cur.Status, cur.Notes,
		cur.HealthStatus, cur.HealthHTTPCode, cur.HealthDetail, cur.LastCheckedAt, cur.VerifiedDate,
		boolToInt(cur.IsNew), cur.AppliedAt, cur.UpdatedAt, cur.ID,
	)
	if err != nil {
		return model.Job{}, err
	}
	return cur, nil
}

func (s *Store) DeleteJob(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	res, err := s.db.ExecContext(ctx, `DELETE FROM jobs WHERE id = ?`, strings.TrimSpace(id))
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// UpsertJobs matches existing rows by id OR canonical URL while preserving user status, notes, appliedAt, and original id.
func (s *Store) UpsertJobs(ctx context.Context, incoming []model.Job) (model.UpsertJobsResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return model.UpsertJobsResult{}, err
	}
	defer func() { _ = tx.Rollback() }()

	now := nowRFC3339()
	result := model.UpsertJobsResult{Jobs: make([]model.Job, 0, len(incoming))}

	for _, raw := range incoming {
		if strings.TrimSpace(raw.Title) == "" && strings.TrimSpace(raw.URL) == "" {
			result.Skipped++
			continue
		}
		norm := normalizeJobForInsert(raw, now)
		canon := model.CanonicalizeURL(norm.URL)

		var existing model.Job
		found := false

		if rawID := strings.TrimSpace(raw.ID); rawID != "" {
			row := tx.QueryRowContext(ctx, `SELECT `+jobSelectCols+` FROM jobs WHERE id = ?`, rawID)
			ex, err := scanJobRow(row)
			if err == nil {
				existing = ex
				found = true
			} else if !errors.Is(err, sql.ErrNoRows) {
				return model.UpsertJobsResult{}, err
			}
		}
		if !found && canon != "" {
			row := tx.QueryRowContext(ctx, `SELECT `+jobSelectCols+` FROM jobs WHERE canonical_url = ? LIMIT 1`, canon)
			ex, err := scanJobRow(row)
			if err == nil {
				existing = ex
				found = true
			} else if !errors.Is(err, sql.ErrNoRows) {
				return model.UpsertJobsResult{}, err
			}
		}

		if found {
			merged := norm
			merged.ID = existing.ID
			merged.CreatedAt = existing.CreatedAt
			merged.UpdatedAt = now
			if existing.Status != "" {
				merged.Status = existing.Status
			}
			if existing.Notes != "" {
				merged.Notes = existing.Notes
			}
			if existing.AppliedAt != "" {
				merged.AppliedAt = existing.AppliedAt
			}
			if merged.Country == "" {
				merged.Country = existing.Country
			}
			if merged.WorkMode == model.WorkModeUnknown && existing.WorkMode != "" {
				merged.WorkMode = existing.WorkMode
			}
			if merged.HealthStatus == model.HealthUnknown && existing.HealthStatus != "" {
				merged.HealthStatus = existing.HealthStatus
				merged.HealthHTTPCode = existing.HealthHTTPCode
				merged.HealthDetail = existing.HealthDetail
				merged.LastCheckedAt = existing.LastCheckedAt
			}

			_, err = tx.ExecContext(ctx, `UPDATE jobs SET
				source=?, title=?, company=?, country=?, location=?, work_mode=?, track=?, url=?, canonical_url=?,
				salary=?, currency=?, visa_signal=?, match_score=?, stack_matched_json=?, why_fit=?, status=?, notes=?,
				health_status=?, health_http_code=?, health_detail=?, last_checked_at=?, verified_date=?, is_new=?,
				applied_at=?, updated_at=?
				WHERE id=?`,
				merged.Source, merged.Title, merged.Company, merged.Country, merged.Location, merged.WorkMode,
				merged.Track, merged.URL, canon, merged.Salary, merged.Currency, merged.VisaSignal, merged.MatchScore,
				encodeStringSlice(merged.StackMatched), merged.WhyFit, merged.Status, merged.Notes,
				merged.HealthStatus, merged.HealthHTTPCode, merged.HealthDetail, merged.LastCheckedAt,
				merged.VerifiedDate, boolToInt(merged.IsNew), merged.AppliedAt, merged.UpdatedAt, merged.ID,
			)
			if err != nil {
				return model.UpsertJobsResult{}, err
			}
			result.Updated++
			result.Jobs = append(result.Jobs, merged)
			continue
		}

		_, err = tx.ExecContext(ctx, `INSERT INTO jobs (
			id, source, title, company, country, location, work_mode, track, url, canonical_url,
			salary, currency, visa_signal, match_score, stack_matched_json, why_fit, status, notes,
			health_status, health_http_code, health_detail, last_checked_at, verified_date, is_new,
			applied_at, created_at, updated_at
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			norm.ID, norm.Source, norm.Title, norm.Company, norm.Country, norm.Location, norm.WorkMode,
			norm.Track, norm.URL, canon, norm.Salary, norm.Currency, norm.VisaSignal, norm.MatchScore,
			encodeStringSlice(norm.StackMatched), norm.WhyFit, norm.Status, norm.Notes, norm.HealthStatus,
			norm.HealthHTTPCode, norm.HealthDetail, norm.LastCheckedAt, norm.VerifiedDate, boolToInt(norm.IsNew),
			norm.AppliedAt, norm.CreatedAt, norm.UpdatedAt,
		)
		if err != nil {
			return model.UpsertJobsResult{}, err
		}
		result.Inserted++
		result.Jobs = append(result.Jobs, norm)
	}

	if err := tx.Commit(); err != nil {
		return model.UpsertJobsResult{}, err
	}
	result.Total = result.Inserted + result.Updated
	return result, nil
}

// ApplyJobOverlays updates existing jobs' status and notes from legacy localStorage backup maps.
func (s *Store) ApplyJobOverlays(ctx context.Context, statuses, notes map[string]string) (int, error) {
	if len(statuses) == 0 && len(notes) == 0 {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	keys := make(map[string]struct{})
	for k := range statuses {
		keys[k] = struct{}{}
	}
	for k := range notes {
		keys[k] = struct{}{}
	}

	now := nowRFC3339()
	updated := 0
	for key := range keys {
		trimmedKey := strings.TrimSpace(key)
		if trimmedKey == "" {
			continue
		}
		row := tx.QueryRowContext(ctx, `SELECT `+jobSelectCols+` FROM jobs WHERE id = ? OR canonical_url = ? LIMIT 1`,
			trimmedKey, model.CanonicalizeURL(trimmedKey))
		cur, err := scanJobRow(row)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return 0, err
		}
		changed := false
		if rawStatus, ok := statuses[key]; ok {
			if norm, valid := model.NormalizeStatus(rawStatus); valid && norm != cur.Status {
				cur.Status = norm
				if norm == model.StatusApplied && cur.AppliedAt == "" {
					cur.AppliedAt = now
				}
				changed = true
			}
		}
		if rawNote, ok := notes[key]; ok {
			trimmedNote := strings.TrimSpace(rawNote)
			if trimmedNote != "" && trimmedNote != cur.Notes {
				cur.Notes = trimmedNote
				changed = true
			}
		}
		if !changed {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE jobs SET status=?, notes=?, applied_at=?, updated_at=? WHERE id=?`,
			cur.Status, cur.Notes, cur.AppliedAt, now, cur.ID); err != nil {
			return 0, err
		}
		updated++
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return updated, nil
}

func (s *Store) UpdateJobHealth(ctx context.Context, id, healthStatus string, httpCode int, detail, checkedAt string) (model.Job, error) {
	norm, ok := model.NormalizeHealthStatus(healthStatus)
	if !ok {
		return model.Job{}, fmt.Errorf("%w: invalid healthStatus", ErrInvalid)
	}
	if strings.TrimSpace(checkedAt) == "" {
		checkedAt = nowRFC3339()
	}
	return s.UpdateJob(ctx, id, JobPatch{
		HealthStatus:   &norm,
		HealthHTTPCode: &httpCode,
		HealthDetail:   &detail,
		LastCheckedAt:  &checkedAt,
	})
}

func (s *Store) Stats(ctx context.Context) (model.JobStats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	stats := model.JobStats{
		ByStatus:  make(map[string]int),
		ByCountry: make(map[string]int),
		ByHealth:  make(map[string]int),
	}

	var avg sql.NullFloat64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*), AVG(match_score) FROM jobs`).Scan(&stats.Total, &avg); err != nil {
		return model.JobStats{}, err
	}
	if avg.Valid {
		stats.AvgScore = avg.Float64
	}

	agg := func(col string, dest map[string]int) error {
		rows, err := s.db.QueryContext(ctx, `SELECT `+col+`, COUNT(*) FROM jobs GROUP BY `+col)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var k string
			var n int
			if err := rows.Scan(&k, &n); err != nil {
				return err
			}
			if k == "" {
				k = "unknown"
			}
			dest[k] = n
		}
		return rows.Err()
	}

	if err := agg("status", stats.ByStatus); err != nil {
		return model.JobStats{}, err
	}
	if err := agg("country", stats.ByCountry); err != nil {
		return model.JobStats{}, err
	}
	if err := agg("health_status", stats.ByHealth); err != nil {
		return model.JobStats{}, err
	}
	return stats, nil
}

const kitSelectCols = `id, kind, market, track, title, subtitle, content, tags_json, is_pinned, created_at, updated_at`

func scanKitRow(scanner interface{ Scan(...any) error }) (model.ApplicationAsset, error) {
	var k model.ApplicationAsset
	var tagsJSON string
	var pinnedInt int
	err := scanner.Scan(&k.ID, &k.Kind, &k.Market, &k.Track, &k.Title, &k.Subtitle, &k.Content, &tagsJSON, &pinnedInt, &k.CreatedAt, &k.UpdatedAt)
	if err != nil {
		return model.ApplicationAsset{}, err
	}
	k.Tags = decodeStringSlice(tagsJSON)
	k.IsPinned = pinnedInt != 0
	return k, nil
}

func (s *Store) ListKits(ctx context.Context, kind, market, track string) ([]model.ApplicationAsset, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var where []string
	var args []any
	if strings.TrimSpace(kind) != "" && strings.ToLower(strings.TrimSpace(kind)) != "all" {
		if norm, ok := model.NormalizeKitKind(kind); ok {
			where = append(where, `kind = ?`)
			args = append(args, norm)
		}
	}
	if m := model.NormalizeCountry(market); m != "" && m != "ALL" {
		where = append(where, `UPPER(market) = ?`)
		args = append(args, m)
	}
	if tr := strings.TrimSpace(track); tr != "" && strings.ToLower(tr) != "all" {
		if norm, ok := model.NormalizeTrack(tr); ok {
			where = append(where, `track = ?`)
			args = append(args, norm)
		}
	}

	query := `SELECT ` + kitSelectCols + ` FROM application_assets`
	if len(where) > 0 {
		query += ` WHERE ` + strings.Join(where, " AND ")
	}
	query += ` ORDER BY is_pinned DESC, updated_at DESC, id ASC`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]model.ApplicationAsset, 0)
	for rows.Next() {
		item, err := scanKitRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) CreateKit(ctx context.Context, kit model.ApplicationAsset) (model.ApplicationAsset, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	normKind, ok := model.NormalizeKitKind(kit.Kind)
	if !ok {
		return model.ApplicationAsset{}, fmt.Errorf("%w: invalid kit kind", ErrInvalid)
	}
	if strings.TrimSpace(kit.Title) == "" {
		return model.ApplicationAsset{}, fmt.Errorf("%w: kit title is required", ErrInvalid)
	}
	now := nowRFC3339()
	if strings.TrimSpace(kit.ID) == "" {
		kit.ID = newID("kit")
	} else {
		kit.ID = strings.TrimSpace(kit.ID)
	}
	kit.Kind = normKind
	kit.Market = model.NormalizeCountry(kit.Market)
	if kit.Market == "" {
		kit.Market = "GLOBAL"
	}
	if tr, ok := model.NormalizeTrack(kit.Track); ok {
		kit.Track = tr
	} else if strings.TrimSpace(kit.Track) == "" {
		kit.Track = model.TrackOther
	} else {
		kit.Track = strings.TrimSpace(kit.Track)
	}
	kit.Title = strings.TrimSpace(kit.Title)
	kit.Subtitle = strings.TrimSpace(kit.Subtitle)
	if kit.Tags == nil {
		kit.Tags = []string{}
	}
	if kit.CreatedAt == "" {
		kit.CreatedAt = now
	}
	if kit.UpdatedAt == "" {
		kit.UpdatedAt = now
	}

	_, err := s.db.ExecContext(ctx, `INSERT INTO application_assets (
		id, kind, market, track, title, subtitle, content, tags_json, is_pinned, created_at, updated_at
	) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		kit.ID, kit.Kind, kit.Market, kit.Track, kit.Title, kit.Subtitle, kit.Content,
		encodeStringSlice(kit.Tags), boolToInt(kit.IsPinned), kit.CreatedAt, kit.UpdatedAt,
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return model.ApplicationAsset{}, ErrConflict
		}
		return model.ApplicationAsset{}, err
	}
	return kit, nil
}

func (s *Store) UpdateKit(ctx context.Context, id string, patch KitPatch) (model.ApplicationAsset, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	row := s.db.QueryRowContext(ctx, `SELECT `+kitSelectCols+` FROM application_assets WHERE id = ?`, strings.TrimSpace(id))
	cur, err := scanKitRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return model.ApplicationAsset{}, ErrNotFound
	}
	if err != nil {
		return model.ApplicationAsset{}, err
	}

	if patch.Kind != nil {
		k, ok := model.NormalizeKitKind(*patch.Kind)
		if !ok {
			return model.ApplicationAsset{}, fmt.Errorf("%w: invalid kit kind", ErrInvalid)
		}
		cur.Kind = k
	}
	if patch.Market != nil {
		cur.Market = model.NormalizeCountry(*patch.Market)
	}
	if patch.Track != nil {
		if tr, ok := model.NormalizeTrack(*patch.Track); ok {
			cur.Track = tr
		} else {
			cur.Track = strings.TrimSpace(*patch.Track)
		}
	}
	if patch.Title != nil {
		cur.Title = strings.TrimSpace(*patch.Title)
	}
	if patch.Subtitle != nil {
		cur.Subtitle = strings.TrimSpace(*patch.Subtitle)
	}
	if patch.Content != nil {
		cur.Content = *patch.Content
	}
	if patch.Tags != nil {
		cur.Tags = append([]string(nil), (*patch.Tags)...)
	}
	if patch.IsPinned != nil {
		cur.IsPinned = *patch.IsPinned
	}
	cur.UpdatedAt = nowRFC3339()

	_, err = s.db.ExecContext(ctx, `UPDATE application_assets SET
		kind=?, market=?, track=?, title=?, subtitle=?, content=?, tags_json=?, is_pinned=?, updated_at=?
		WHERE id=?`,
		cur.Kind, cur.Market, cur.Track, cur.Title, cur.Subtitle, cur.Content,
		encodeStringSlice(cur.Tags), boolToInt(cur.IsPinned), cur.UpdatedAt, cur.ID,
	)
	if err != nil {
		return model.ApplicationAsset{}, err
	}
	return cur, nil
}

func (s *Store) DeleteKit(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	res, err := s.db.ExecContext(ctx, `DELETE FROM application_assets WHERE id = ?`, strings.TrimSpace(id))
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

const sourceSelectCols = `id, name, provider, board_token, country, default_track, default_visa, keywords_json, enabled, last_run_at, last_status, last_added_count, created_at, updated_at`

func scanSourceRow(scanner interface{ Scan(...any) error }) (model.ScraperSource, error) {
	var src model.ScraperSource
	var kwJSON string
	var enabledInt int
	err := scanner.Scan(&src.ID, &src.Name, &src.Provider, &src.BoardToken, &src.Country,
		&src.DefaultTrack, &src.DefaultVisa, &kwJSON, &enabledInt, &src.LastRunAt,
		&src.LastStatus, &src.LastAddedCount, &src.CreatedAt, &src.UpdatedAt)
	if err != nil {
		return model.ScraperSource{}, err
	}
	src.Keywords = decodeStringSlice(kwJSON)
	src.Enabled = enabledInt != 0
	return src, nil
}

func (s *Store) ListSources(ctx context.Context) ([]model.ScraperSource, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rows, err := s.db.QueryContext(ctx, `SELECT `+sourceSelectCols+` FROM scraper_sources ORDER BY enabled DESC, LOWER(name) ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]model.ScraperSource, 0)
	for rows.Next() {
		src, err := scanSourceRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, src)
	}
	return out, rows.Err()
}

func (s *Store) GetSource(ctx context.Context, id string) (model.ScraperSource, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	row := s.db.QueryRowContext(ctx, `SELECT `+sourceSelectCols+` FROM scraper_sources WHERE id = ?`, strings.TrimSpace(id))
	src, err := scanSourceRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return model.ScraperSource{}, ErrNotFound
	}
	return src, err
}

func (s *Store) CreateSource(ctx context.Context, src model.ScraperSource) (model.ScraperSource, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	prov, ok := model.NormalizeProvider(src.Provider)
	if !ok {
		return model.ScraperSource{}, fmt.Errorf("%w: invalid provider", ErrInvalid)
	}
	if strings.TrimSpace(src.Name) == "" {
		return model.ScraperSource{}, fmt.Errorf("%w: source name is required", ErrInvalid)
	}
	now := nowRFC3339()
	if strings.TrimSpace(src.ID) == "" {
		src.ID = newID("src")
	} else {
		src.ID = strings.TrimSpace(src.ID)
	}
	src.Name = strings.TrimSpace(src.Name)
	src.Provider = prov
	src.BoardToken = strings.TrimSpace(src.BoardToken)
	src.Country = model.NormalizeCountry(src.Country)
	if tr, ok := model.NormalizeTrack(src.DefaultTrack); ok {
		src.DefaultTrack = tr
	} else {
		src.DefaultTrack = model.TrackOther
	}
	src.DefaultVisa = strings.TrimSpace(src.DefaultVisa)
	if src.Keywords == nil {
		src.Keywords = []string{}
	}
	if src.CreatedAt == "" {
		src.CreatedAt = now
	}
	if src.UpdatedAt == "" {
		src.UpdatedAt = now
	}

	_, err := s.db.ExecContext(ctx, `INSERT INTO scraper_sources (
		id, name, provider, board_token, country, default_track, default_visa, keywords_json,
		enabled, last_run_at, last_status, last_added_count, created_at, updated_at
	) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		src.ID, src.Name, src.Provider, src.BoardToken, src.Country, src.DefaultTrack, src.DefaultVisa,
		encodeStringSlice(src.Keywords), boolToInt(src.Enabled), src.LastRunAt, src.LastStatus,
		src.LastAddedCount, src.CreatedAt, src.UpdatedAt,
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return model.ScraperSource{}, ErrConflict
		}
		return model.ScraperSource{}, err
	}
	return src, nil
}

func (s *Store) UpdateSource(ctx context.Context, id string, patch SourcePatch) (model.ScraperSource, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	row := s.db.QueryRowContext(ctx, `SELECT `+sourceSelectCols+` FROM scraper_sources WHERE id = ?`, strings.TrimSpace(id))
	cur, err := scanSourceRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return model.ScraperSource{}, ErrNotFound
	}
	if err != nil {
		return model.ScraperSource{}, err
	}

	if patch.Name != nil {
		cur.Name = strings.TrimSpace(*patch.Name)
	}
	if patch.Provider != nil {
		prov, ok := model.NormalizeProvider(*patch.Provider)
		if !ok {
			return model.ScraperSource{}, fmt.Errorf("%w: invalid provider", ErrInvalid)
		}
		cur.Provider = prov
	}
	if patch.BoardToken != nil {
		cur.BoardToken = strings.TrimSpace(*patch.BoardToken)
	}
	if patch.Country != nil {
		cur.Country = model.NormalizeCountry(*patch.Country)
	}
	if patch.DefaultTrack != nil {
		if tr, ok := model.NormalizeTrack(*patch.DefaultTrack); ok {
			cur.DefaultTrack = tr
		}
	}
	if patch.DefaultVisa != nil {
		cur.DefaultVisa = strings.TrimSpace(*patch.DefaultVisa)
	}
	if patch.Keywords != nil {
		cur.Keywords = append([]string(nil), (*patch.Keywords)...)
	}
	if patch.Enabled != nil {
		cur.Enabled = *patch.Enabled
	}
	if patch.LastRunAt != nil {
		cur.LastRunAt = strings.TrimSpace(*patch.LastRunAt)
	}
	if patch.LastStatus != nil {
		cur.LastStatus = strings.TrimSpace(*patch.LastStatus)
	}
	if patch.LastAddedCount != nil {
		cur.LastAddedCount = *patch.LastAddedCount
	}
	cur.UpdatedAt = nowRFC3339()

	_, err = s.db.ExecContext(ctx, `UPDATE scraper_sources SET
		name=?, provider=?, board_token=?, country=?, default_track=?, default_visa=?, keywords_json=?,
		enabled=?, last_run_at=?, last_status=?, last_added_count=?, updated_at=?
		WHERE id=?`,
		cur.Name, cur.Provider, cur.BoardToken, cur.Country, cur.DefaultTrack, cur.DefaultVisa,
		encodeStringSlice(cur.Keywords), boolToInt(cur.Enabled), cur.LastRunAt, cur.LastStatus,
		cur.LastAddedCount, cur.UpdatedAt, cur.ID,
	)
	if err != nil {
		return model.ScraperSource{}, err
	}
	return cur, nil
}

func (s *Store) DeleteSource(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	res, err := s.db.ExecContext(ctx, `DELETE FROM scraper_sources WHERE id = ?`, strings.TrimSpace(id))
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) RecordSourceRun(ctx context.Context, id, lastRunAt, lastStatus string, addedCount int) (model.ScraperSource, error) {
	if strings.TrimSpace(lastRunAt) == "" {
		lastRunAt = nowRFC3339()
	}
	return s.UpdateSource(ctx, id, SourcePatch{
		LastRunAt:      &lastRunAt,
		LastStatus:     &lastStatus,
		LastAddedCount: &addedCount,
	})
}

func (s *Store) CountUsers(ctx context.Context) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

func (s *Store) GetUserByEmail(ctx context.Context, email string) (model.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var u model.User
	err := s.db.QueryRowContext(ctx, `SELECT id, email, password_hash, role, created_at, updated_at FROM users WHERE LOWER(email) = LOWER(?)`,
		strings.TrimSpace(email)).Scan(&u.ID, &u.Email, &u.PasswordHash, &u.Role, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return model.User{}, ErrNotFound
	}
	return u, err
}

func (s *Store) GetUserByID(ctx context.Context, id string) (model.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var u model.User
	err := s.db.QueryRowContext(ctx, `SELECT id, email, password_hash, role, created_at, updated_at FROM users WHERE id = ?`,
		strings.TrimSpace(id)).Scan(&u.ID, &u.Email, &u.PasswordHash, &u.Role, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return model.User{}, ErrNotFound
	}
	return u, err
}

func (s *Store) CreateUser(ctx context.Context, u model.User) (model.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	email := strings.ToLower(strings.TrimSpace(u.Email))
	if email == "" || !strings.Contains(email, "@") || strings.TrimSpace(u.PasswordHash) == "" {
		return model.User{}, fmt.Errorf("%w: valid email and password hash are required", ErrInvalid)
	}
	now := nowRFC3339()
	if strings.TrimSpace(u.ID) == "" {
		u.ID = newID("usr")
	}
	u.Email = email
	if strings.TrimSpace(u.Role) == "" {
		u.Role = "admin"
	}
	u.CreatedAt = now
	u.UpdatedAt = now

	_, err := s.db.ExecContext(ctx, `INSERT INTO users (id, email, password_hash, role, created_at, updated_at) VALUES (?,?,?,?,?,?)`,
		u.ID, u.Email, u.PasswordHash, u.Role, u.CreatedAt, u.UpdatedAt)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return model.User{}, ErrConflict
		}
		return model.User{}, err
	}
	return u, nil
}

func (s *Store) EnsureAdminUser(ctx context.Context, email, passwordHash string) (model.User, bool, error) {
	existing, err := s.GetUserByEmail(ctx, email)
	if err == nil {
		return existing, false, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return model.User{}, false, err
	}
	created, err := s.CreateUser(ctx, model.User{
		Email:        email,
		PasswordHash: passwordHash,
		Role:         "admin",
	})
	if err != nil {
		return model.User{}, false, err
	}
	return created, true, nil
}
