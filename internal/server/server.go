package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"job-compass/internal/auth"
	"job-compass/internal/model"
	"job-compass/internal/store"
)

const maxRequestBodyBytes = 10 << 20 // 10 MiB

type Options struct {
	Store        *store.Store
	Auth         *auth.Manager
	Ingest       IngestService
	WebFS        fs.FS
	Version      string
	DisableAuth  bool
	PublicOrigin string
}

type Server struct {
	store        *store.Store
	auth         *auth.Manager
	ingest       IngestService
	webFS        fs.FS
	assetVersion string
	indexHTML    []byte
	version      string
	publicOrigin string
	handler      http.Handler
}

func New(opts Options) (*Server, error) {
	if opts.Store == nil {
		return nil, errors.New("server requires non-nil Store")
	}
	authMgr := opts.Auth
	if authMgr == nil {
		var err error
		authMgr, err = auth.NewManager(auth.Config{
			Store:       opts.Store,
			DisableAuth: opts.DisableAuth,
		})
		if err != nil {
			return nil, err
		}
	}
	ver := strings.TrimSpace(opts.Version)
	if ver == "" {
		ver = "dev"
	}

	s := &Server{
		store:        opts.Store,
		auth:         authMgr,
		ingest:       opts.Ingest,
		webFS:        opts.WebFS,
		version:      ver,
		publicOrigin: strings.TrimSpace(opts.PublicOrigin),
	}
	if s.webFS != nil {
		s.assetVersion, s.indexHTML = prepareWebAssets(s.webFS)
	}
	s.handler = s.buildHandler()
	return s, nil
}

var versionedAssets = []string{
	"./favicon.svg",
	"./styles.css",
	"./logo.svg",
	"./app.js",
	"./kanban.js",
	"./kits.js",
	"./sources.js",
}

func prepareWebAssets(webFS fs.FS) (string, []byte) {
	var paths []string
	_ = fs.WalkDir(webFS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		paths = append(paths, p)
		return nil
	})
	sort.Strings(paths)

	h := sha256.New()
	for _, p := range paths {
		data, err := fs.ReadFile(webFS, p)
		if err != nil {
			continue
		}
		h.Write([]byte(p))
		h.Write([]byte{0})
		h.Write(data)
		h.Write([]byte{0})
	}
	assetVersion := ""
	if len(paths) > 0 {
		assetVersion = hex.EncodeToString(h.Sum(nil))[:12]
	}

	rawIndex, err := fs.ReadFile(webFS, "index.html")
	if err != nil {
		return assetVersion, nil
	}
	if assetVersion == "" {
		return "", rawIndex
	}
	rewritten := string(rawIndex)
	for _, ref := range versionedAssets {
		rewritten = strings.ReplaceAll(rewritten, ref, ref+"?v="+assetVersion)
	}
	return assetVersion, []byte(rewritten)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

func (s *Server) buildHandler() http.Handler {
	mux := http.NewServeMux()

	// Public endpoints
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("GET /api/v1/auth/me", s.handleAuthMe)
	mux.HandleFunc("POST /api/v1/auth/setup", s.handleAuthSetup)
	mux.HandleFunc("POST /api/v1/auth/login", s.handleAuthLogin)
	mux.HandleFunc("POST /api/v1/auth/logout", s.handleAuthLogout)

	// Protected endpoints
	mux.Handle("GET /api/v1/stats", s.requireAuth(s.handleStats))

	mux.Handle("GET /api/v1/jobs", s.requireAuth(s.handleListJobs))
	mux.Handle("POST /api/v1/jobs", s.requireAuth(s.handleCreateJob))
	mux.Handle("POST /api/v1/jobs/import", s.requireAuth(s.handleImportJobs))
	mux.Handle("GET /api/v1/jobs/export", s.requireAuth(s.handleExportJobs))
	mux.Handle("POST /api/v1/jobs/check-all", s.requireAuth(s.handleCheckAllJobs))
	mux.Handle("GET /api/v1/jobs/{id}", s.requireAuth(s.handleGetJob))
	mux.Handle("PATCH /api/v1/jobs/{id}", s.requireAuth(s.handlePatchJob))
	mux.Handle("DELETE /api/v1/jobs/{id}", s.requireAuth(s.handleDeleteJob))
	mux.Handle("POST /api/v1/jobs/{id}/check", s.requireAuth(s.handleCheckJob))

	mux.Handle("GET /api/v1/kits", s.requireAuth(s.handleListKits))
	mux.Handle("POST /api/v1/kits", s.requireAuth(s.handleCreateKit))
	mux.Handle("POST /api/v1/kits/import-markdown", s.requireAuth(s.handleImportKitsMarkdown))
	mux.Handle("PATCH /api/v1/kits/{id}", s.requireAuth(s.handlePatchKit))
	mux.Handle("DELETE /api/v1/kits/{id}", s.requireAuth(s.handleDeleteKit))

	mux.Handle("GET /api/v1/sources", s.requireAuth(s.handleListSources))
	mux.Handle("POST /api/v1/sources", s.requireAuth(s.handleCreateSource))
	mux.Handle("POST /api/v1/sources/sync-all", s.requireAuth(s.handleSyncAllSources))
	mux.Handle("PATCH /api/v1/sources/{id}", s.requireAuth(s.handlePatchSource))
	mux.Handle("DELETE /api/v1/sources/{id}", s.requireAuth(s.handleDeleteSource))
	mux.Handle("POST /api/v1/sources/{id}/sync", s.requireAuth(s.handleSyncSource))

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "api endpoint not found")
	})

	if s.webFS != nil {
		mux.HandleFunc("/", s.handleSPA)
	}

	return s.withMiddleware(mux)
}

func (s *Server) withMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")

		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if s.publicOrigin != "" && origin != "" && (s.publicOrigin == "*" || strings.EqualFold(origin, s.publicOrigin)) {
			if s.publicOrigin == "*" {
				w.Header().Set("Access-Control-Allow-Origin", "*")
			} else {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Add("Vary", "Origin")
			}
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		}

		if r.Method == http.MethodOptions && strings.HasPrefix(r.URL.Path, "/api/") {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAuth(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.auth.AuthenticateRequest(r); !ok {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		next(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	dec := json.NewDecoder(r.Body)
	return dec.Decode(dst)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	needsSetup, err := s.auth.NeedsSetup(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to inspect setup state")
		return
	}
	counts, err := s.store.HealthCounts(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read store health")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"version":      s.version,
		"authRequired": s.auth.AuthRequired(),
		"needsSetup":   needsSetup,
		"counts":       counts,
	})
}

func (s *Server) handleAuthMe(w http.ResponseWriter, r *http.Request) {
	needsSetup, err := s.auth.NeedsSetup(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to inspect setup state")
		return
	}
	principal, ok := s.auth.AuthenticateRequest(r)
	resp := map[string]any{
		"authenticated": ok,
		"authRequired":  s.auth.AuthRequired(),
		"needsSetup":    needsSetup,
	}
	if ok {
		resp["user"] = principal
	}
	writeJSON(w, http.StatusOK, resp)
}

type authCredentialsReq struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (s *Server) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	var req authCredentialsReq
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	user, err := s.auth.SetupFirstAdmin(r.Context(), req.Email, req.Password)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrSetupAlreadyCompleted):
			writeError(w, http.StatusConflict, err.Error())
		case errors.Is(err, auth.ErrWeakInput):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "failed to create admin")
		}
		return
	}
	if err := s.auth.SetSessionCookie(w, r, user); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create session")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"authenticated": true,
		"user":          user,
	})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	var req authCredentialsReq
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	user, err := s.auth.Login(r.Context(), req.Email, req.Password)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid email or password")
		return
	}
	if err := s.auth.SetSessionCookie(w, r, user); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create session")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"user":          user,
	})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	s.auth.ClearSessionCookie(w, r)
	writeJSON(w, http.StatusOK, map[string]any{"authenticated": false})
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	stats, err := s.store.Stats(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load stats")
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handleListJobs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	minScore, _ := strconv.Atoi(strings.TrimSpace(q.Get("minScore")))
	limit, _ := strconv.Atoi(strings.TrimSpace(q.Get("limit")))
	offset, _ := strconv.Atoi(strings.TrimSpace(q.Get("offset")))

	filter := model.JobFilter{
		Q:        q.Get("q"),
		Country:  q.Get("country"),
		WorkMode: q.Get("workMode"),
		Track:    q.Get("track"),
		Visa:     q.Get("visa"),
		Status:   q.Get("status"),
		Health:   q.Get("health"),
		MinScore: minScore,
		Source:   q.Get("source"),
		Sort:     q.Get("sort"),
		Limit:    limit,
		Offset:   offset,
	}
	jobs, err := s.store.ListJobs(r.Context(), filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list jobs")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"jobs":  jobs,
		"total": len(jobs),
	})
}

func (s *Server) handleGetJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	job, err := s.store.GetJob(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "job not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to get job")
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) handleCreateJob(w http.ResponseWriter, r *http.Request) {
	var job model.Job
	if err := decodeJSON(w, r, &job); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	created, err := s.store.CreateJob(r.Context(), job)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrInvalid):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, store.ErrConflict):
			writeError(w, http.StatusConflict, "job already exists")
		default:
			writeError(w, http.StatusInternalServerError, "failed to create job")
		}
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

type jobPatchPayload struct {
	Source         *string   `json:"source"`
	Title          *string   `json:"title"`
	Company        *string   `json:"company"`
	Country        *string   `json:"country"`
	Location       *string   `json:"location"`
	WorkMode       *string   `json:"workMode"`
	Track          *string   `json:"track"`
	URL            *string   `json:"url"`
	Salary         *string   `json:"salary"`
	Currency       *string   `json:"currency"`
	VisaSignal     *string   `json:"visaSignal"`
	MatchScore     *int      `json:"matchScore"`
	StackMatched   *[]string `json:"stackMatched"`
	WhyFit         *string   `json:"whyFit"`
	Status         *string   `json:"status"`
	Notes          *string   `json:"notes"`
	HealthStatus   *string   `json:"healthStatus"`
	HealthHTTPCode *int      `json:"healthHttpCode"`
	HealthDetail   *string   `json:"healthDetail"`
	LastCheckedAt  *string   `json:"lastCheckedAt"`
	VerifiedDate   *string   `json:"verifiedDate"`
	IsNew          *bool     `json:"isNew"`
	AppliedAt      *string   `json:"appliedAt"`
}

func (s *Server) handlePatchJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var payload jobPatchPayload
	if err := decodeJSON(w, r, &payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	updated, err := s.store.UpdateJob(r.Context(), id, store.JobPatch{
		Source:         payload.Source,
		Title:          payload.Title,
		Company:        payload.Company,
		Country:        payload.Country,
		Location:       payload.Location,
		WorkMode:       payload.WorkMode,
		Track:          payload.Track,
		URL:            payload.URL,
		Salary:         payload.Salary,
		Currency:       payload.Currency,
		VisaSignal:     payload.VisaSignal,
		MatchScore:     payload.MatchScore,
		StackMatched:   payload.StackMatched,
		WhyFit:         payload.WhyFit,
		Status:         payload.Status,
		Notes:          payload.Notes,
		HealthStatus:   payload.HealthStatus,
		HealthHTTPCode: payload.HealthHTTPCode,
		HealthDetail:   payload.HealthDetail,
		LastCheckedAt:  payload.LastCheckedAt,
		VerifiedDate:   payload.VerifiedDate,
		IsNew:          payload.IsNew,
		AppliedAt:      payload.AppliedAt,
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "job not found")
		case errors.Is(err, store.ErrInvalid):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "failed to update job")
		}
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.DeleteJob(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "job not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to delete job")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
}

type jobsImportPayload struct {
	Jobs           []model.Job       `json:"jobs"`
	RawJS          string            `json:"rawJs"`
	DefaultCountry string            `json:"defaultCountry"`
	Statuses       map[string]string `json:"statuses"`
	Notes          map[string]string `json:"notes"`
}

func (s *Server) handleImportJobs(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read import body")
		return
	}

	req, err := parseJobsImportBody(raw, strings.TrimSpace(r.URL.Query().Get("defaultCountry")))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	for i := range req.Jobs {
		if strings.TrimSpace(req.Jobs[i].Country) == "" && req.DefaultCountry != "" {
			req.Jobs[i].Country = req.DefaultCountry
		}
		if strings.TrimSpace(req.Jobs[i].WorkMode) == "" || strings.EqualFold(req.Jobs[i].WorkMode, model.WorkModeUnknown) {
			req.Jobs[i].WorkMode = model.InferWorkMode(req.Jobs[i].Location, req.Jobs[i].Title)
		}
		applyImportMapValue(&req.Jobs[i], req.Statuses, req.Notes)
	}

	result, err := s.store.UpsertJobs(r.Context(), req.Jobs)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to import jobs")
		return
	}

	if len(req.Statuses) > 0 || len(req.Notes) > 0 {
		overlayCount, err := s.store.ApplyJobOverlays(r.Context(), req.Statuses, req.Notes)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to apply status/note overlays")
			return
		}
		if overlayCount > 0 && len(result.Jobs) > 0 {
			for i := range result.Jobs {
				if refreshed, err := s.store.GetJob(r.Context(), result.Jobs[i].ID); err == nil {
					result.Jobs[i] = refreshed
				}
			}
		}
	}

	writeJSON(w, http.StatusOK, result)
}

func applyImportMapValue(job *model.Job, statuses, notes map[string]string) {
	if job == nil {
		return
	}
	canon := model.CanonicalizeURL(job.URL)
	candidates := []string{job.ID, job.URL, canon}
	if len(statuses) > 0 {
		for _, k := range candidates {
			if k == "" {
				continue
			}
			if rawStatus, ok := statuses[k]; ok {
				if norm, valid := model.NormalizeStatus(rawStatus); valid {
					job.Status = norm
					break
				}
			}
		}
	}
	if len(notes) > 0 {
		for _, k := range candidates {
			if k == "" {
				continue
			}
			if rawNote, ok := notes[k]; ok && strings.TrimSpace(rawNote) != "" {
				job.Notes = strings.TrimSpace(rawNote)
				break
			}
		}
	}
}

func parseJobsImportBody(raw []byte, queryCountry string) (jobsImportPayload, error) {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")))
	if len(trimmed) == 0 {
		return jobsImportPayload{}, errors.New("empty import payload")
	}

	var out jobsImportPayload
	switch trimmed[0] {
	case '[':
		if err := json.Unmarshal(trimmed, &out.Jobs); err != nil {
			return jobsImportPayload{}, errors.New("invalid json jobs array")
		}
	case '{':
		if err := json.Unmarshal(trimmed, &out); err != nil {
			return jobsImportPayload{}, errors.New("invalid json import object")
		}
		if strings.TrimSpace(out.RawJS) != "" {
			arrBytes, err := extractJSONArrayFromJS(out.RawJS)
			if err != nil {
				return jobsImportPayload{}, err
			}
			var parsed []model.Job
			if err := json.Unmarshal(arrBytes, &parsed); err != nil {
				return jobsImportPayload{}, errors.New("invalid json array inside rawJs")
			}
			out.Jobs = append(out.Jobs, parsed...)
			if out.DefaultCountry == "" && strings.Contains(out.RawJS, "window.NZ_JOBS") {
				out.DefaultCountry = "NZ"
			}
		}
	default:
		text := string(trimmed)
		arrBytes, err := extractJSONArrayFromJS(text)
		if err != nil {
			return jobsImportPayload{}, err
		}
		if err := json.Unmarshal(arrBytes, &out.Jobs); err != nil {
			return jobsImportPayload{}, errors.New("invalid js jobs array")
		}
		if strings.Contains(text, "window.NZ_JOBS") {
			out.DefaultCountry = "NZ"
		}
	}

	if out.DefaultCountry == "" && queryCountry != "" {
		out.DefaultCountry = queryCountry
	}
	out.DefaultCountry = model.NormalizeCountry(out.DefaultCountry)

	if len(out.Jobs) == 0 && len(out.Statuses) == 0 && len(out.Notes) == 0 {
		return jobsImportPayload{}, errors.New("no jobs or overlays found in import payload")
	}
	return out, nil
}

// extractJSONArrayFromJS locates the first top-level JSON array literal outside JS comments and strings.
func extractJSONArrayFromJS(src string) ([]byte, error) {
	inString := byte(0)
	escaped := false
	inLineComment := false
	inBlockComment := false
	start := -1
	depth := 0

	for i := 0; i < len(src); i++ {
		c := src[i]
		if inLineComment {
			if c == '\n' {
				inLineComment = false
			}
			continue
		}
		if inBlockComment {
			if c == '*' && i+1 < len(src) && src[i+1] == '/' {
				inBlockComment = false
				i++
			}
			continue
		}
		if inString != 0 {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == inString {
				inString = 0
			}
			continue
		}

		if c == '/' && i+1 < len(src) {
			if src[i+1] == '/' {
				inLineComment = true
				i++
				continue
			}
			if src[i+1] == '*' {
				inBlockComment = true
				i++
				continue
			}
		}

		if c == '"' || c == '\'' {
			inString = c
			continue
		}

		if c == '[' {
			if start == -1 {
				start = i
			}
			depth++
			continue
		}
		if c == ']' && start != -1 {
			depth--
			if depth == 0 {
				return []byte(src[start : i+1]), nil
			}
		}
	}
	return nil, errors.New("unable to locate JSON array in JS payload")
}

func (s *Server) handleExportJobs(w http.ResponseWriter, r *http.Request) {
	jobs, err := s.store.ListJobs(r.Context(), model.JobFilter{Sort: "score_desc"})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to export jobs")
		return
	}
	kits, err := s.store.ListKits(r.Context(), "", "", "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to export kits")
		return
	}
	sources, err := s.store.ListSources(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to export sources")
		return
	}
	writeJSON(w, http.StatusOK, model.ExportBundle{
		ExportedAt: time.Now().UTC().Format(time.RFC3339),
		Jobs:       jobs,
		Kits:       kits,
		Sources:    sources,
	})
}

func (s *Server) handleCheckJob(w http.ResponseWriter, r *http.Request) {
	if s.ingest == nil {
		writeError(w, http.StatusServiceUnavailable, "ingest service unavailable")
		return
	}
	id := r.PathValue("id")
	job, err := s.ingest.CheckJob(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "job not found")
			return
		}
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) handleCheckAllJobs(w http.ResponseWriter, r *http.Request) {
	if s.ingest == nil {
		writeError(w, http.StatusServiceUnavailable, "ingest service unavailable")
		return
	}
	res, err := s.ingest.CheckAllJobs(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleListKits(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kits, err := s.store.ListKits(r.Context(), q.Get("kind"), q.Get("market"), q.Get("track"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list kits")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"kits":  kits,
		"total": len(kits),
	})
}

func (s *Server) handleCreateKit(w http.ResponseWriter, r *http.Request) {
	var kit model.ApplicationAsset
	if err := decodeJSON(w, r, &kit); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	created, err := s.store.CreateKit(r.Context(), kit)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrInvalid):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, store.ErrConflict):
			writeError(w, http.StatusConflict, "kit already exists")
		default:
			writeError(w, http.StatusInternalServerError, "failed to create kit")
		}
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

type kitPatchPayload struct {
	Kind     *string   `json:"kind"`
	Market   *string   `json:"market"`
	Track    *string   `json:"track"`
	Title    *string   `json:"title"`
	Subtitle *string   `json:"subtitle"`
	Content  *string   `json:"content"`
	Tags     *[]string `json:"tags"`
	IsPinned *bool     `json:"isPinned"`
}

func (s *Server) handlePatchKit(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var payload kitPatchPayload
	if err := decodeJSON(w, r, &payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	updated, err := s.store.UpdateKit(r.Context(), id, store.KitPatch{
		Kind:     payload.Kind,
		Market:   payload.Market,
		Track:    payload.Track,
		Title:    payload.Title,
		Subtitle: payload.Subtitle,
		Content:  payload.Content,
		Tags:     payload.Tags,
		IsPinned: payload.IsPinned,
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "kit not found")
		case errors.Is(err, store.ErrInvalid):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "failed to update kit")
		}
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteKit(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.DeleteKit(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "kit not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to delete kit")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
}

type importMarkdownKitPayload struct {
	Kind     string `json:"kind"`
	Market   string `json:"market"`
	Track    string `json:"track"`
	Markdown string `json:"markdown"`
}

func (s *Server) handleImportKitsMarkdown(w http.ResponseWriter, r *http.Request) {
	var req importMarkdownKitPayload
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	normKind, ok := model.NormalizeKitKind(req.Kind)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid kit kind")
		return
	}
	if strings.TrimSpace(req.Markdown) == "" {
		writeError(w, http.StatusBadRequest, "markdown content is required")
		return
	}
	sections := splitMarkdownH2Sections(req.Markdown)
	if len(sections) == 0 {
		writeError(w, http.StatusBadRequest, "no sections found in markdown")
		return
	}
	market := model.NormalizeCountry(req.Market)
	if market == "" {
		market = "GLOBAL"
	}

	created := make([]model.ApplicationAsset, 0, len(sections))
	for _, sec := range sections {
		kit, err := s.store.CreateKit(r.Context(), model.ApplicationAsset{
			Kind:    normKind,
			Market:  market,
			Track:   req.Track,
			Title:   sec.Title,
			Content: sec.Content,
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to save imported kit")
			return
		}
		created = append(created, kit)
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"imported": len(created),
		"kits":     created,
	})
}

type mdSection struct {
	Title   string
	Content string
}

func splitMarkdownH2Sections(markdown string) []mdSection {
	normalized := strings.ReplaceAll(markdown, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	var sections []mdSection
	var h1Title string
	var curTitle string
	var buf []string
	inFence := false

	flush := func() {
		if curTitle == "" {
			return
		}
		body := strings.TrimSpace(strings.Join(buf, "\n"))
		body = strings.TrimSpace(strings.TrimSuffix(body, "---"))
		sections = append(sections, mdSection{Title: curTitle, Content: body})
		buf = nil
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
		}
		if !inFence && strings.HasPrefix(line, "# ") && h1Title == "" {
			h1Title = strings.TrimSpace(strings.TrimPrefix(line, "# "))
		}
		if !inFence && strings.HasPrefix(line, "## ") {
			flush()
			curTitle = strings.TrimSpace(strings.TrimPrefix(line, "## "))
			continue
		}
		if curTitle != "" {
			buf = append(buf, line)
		}
	}
	flush()

	if len(sections) == 0 && strings.TrimSpace(normalized) != "" {
		title := h1Title
		if title == "" {
			title = "Imported Kit"
		}
		sections = append(sections, mdSection{
			Title:   title,
			Content: strings.TrimSpace(normalized),
		})
	}
	return sections
}

func (s *Server) handleListSources(w http.ResponseWriter, r *http.Request) {
	sources, err := s.store.ListSources(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list sources")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sources": sources,
		"total":   len(sources),
	})
}

func (s *Server) handleCreateSource(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		ID           string   `json:"id"`
		Name         string   `json:"name"`
		Provider     string   `json:"provider"`
		BoardToken   string   `json:"boardToken"`
		Country      string   `json:"country"`
		DefaultTrack string   `json:"defaultTrack"`
		DefaultVisa  string   `json:"defaultVisa"`
		Keywords     []string `json:"keywords"`
		Enabled      *bool    `json:"enabled"`
	}
	if err := decodeJSON(w, r, &payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	enabled := true
	if payload.Enabled != nil {
		enabled = *payload.Enabled
	}
	created, err := s.store.CreateSource(r.Context(), model.ScraperSource{
		ID:           payload.ID,
		Name:         payload.Name,
		Provider:     payload.Provider,
		BoardToken:   payload.BoardToken,
		Country:      payload.Country,
		DefaultTrack: payload.DefaultTrack,
		DefaultVisa:  payload.DefaultVisa,
		Keywords:     payload.Keywords,
		Enabled:      enabled,
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrInvalid):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, store.ErrConflict):
			writeError(w, http.StatusConflict, "source already exists")
		default:
			writeError(w, http.StatusInternalServerError, "failed to create source")
		}
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

type sourcePatchPayload struct {
	Name         *string   `json:"name"`
	Provider     *string   `json:"provider"`
	BoardToken   *string   `json:"boardToken"`
	Country      *string   `json:"country"`
	DefaultTrack *string   `json:"defaultTrack"`
	DefaultVisa  *string   `json:"defaultVisa"`
	Keywords     *[]string `json:"keywords"`
	Enabled      *bool     `json:"enabled"`
}

func (s *Server) handlePatchSource(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var payload sourcePatchPayload
	if err := decodeJSON(w, r, &payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	updated, err := s.store.UpdateSource(r.Context(), id, store.SourcePatch{
		Name:         payload.Name,
		Provider:     payload.Provider,
		BoardToken:   payload.BoardToken,
		Country:      payload.Country,
		DefaultTrack: payload.DefaultTrack,
		DefaultVisa:  payload.DefaultVisa,
		Keywords:     payload.Keywords,
		Enabled:      payload.Enabled,
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "source not found")
		case errors.Is(err, store.ErrInvalid):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "failed to update source")
		}
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteSource(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.DeleteSource(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "source not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to delete source")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
}

func (s *Server) handleSyncSource(w http.ResponseWriter, r *http.Request) {
	if s.ingest == nil {
		writeError(w, http.StatusServiceUnavailable, "ingest service unavailable")
		return
	}
	id := r.PathValue("id")
	res, err := s.ingest.SyncSource(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "source not found")
			return
		}
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSyncAllSources(w http.ResponseWriter, r *http.Request) {
	if s.ingest == nil {
		writeError(w, http.StatusServiceUnavailable, "ingest service unavailable")
		return
	}
	results, err := s.ingest.SyncAllSources(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

func (s *Server) handleSPA(w http.ResponseWriter, r *http.Request) {
	clean := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if clean != "" && clean != "." && clean != "index.html" {
		if info, err := fs.Stat(s.webFS, clean); err == nil && !info.IsDir() {
			data, readErr := fs.ReadFile(s.webFS, clean)
			if readErr == nil {
				sum := sha256.Sum256(data)
				etag := `"` + hex.EncodeToString(sum[:8]) + `"`
				w.Header().Set("ETag", etag)
				if s.assetVersion != "" && r.URL.Query().Get("v") == s.assetVersion {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "no-cache, must-revalidate")
				}
				if ct := mime.TypeByExtension(path.Ext(clean)); ct != "" {
					w.Header().Set("Content-Type", ct)
				}
				if r.Header.Get("If-None-Match") == etag {
					w.WriteHeader(http.StatusNotModified)
					return
				}
				http.ServeContent(w, r, path.Base(clean), info.ModTime(), bytes.NewReader(data))
				return
			}
		}
	}

	indexBytes := s.indexHTML
	if len(indexBytes) == 0 {
		var err error
		indexBytes, err = fs.ReadFile(s.webFS, "index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(indexBytes)
}
