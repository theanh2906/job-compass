package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"job-compass/internal/auth"
	"job-compass/internal/model"
	"job-compass/internal/store"
)

type mockIngest struct {
	checkJobFn func(ctx context.Context, id string) (model.Job, error)
	syncSrcFn  func(ctx context.Context, id string) (SyncResult, error)
}

func (m *mockIngest) CheckJob(ctx context.Context, jobID string) (model.Job, error) {
	if m.checkJobFn != nil {
		return m.checkJobFn(ctx, jobID)
	}
	return model.Job{ID: jobID, HealthStatus: model.HealthOpen, HealthHTTPCode: 200}, nil
}

func (m *mockIngest) CheckAllJobs(ctx context.Context) (CheckResult, error) {
	return CheckResult{Checked: 2, Open: 2}, nil
}

func (m *mockIngest) SyncSource(ctx context.Context, sourceID string) (SyncResult, error) {
	if m.syncSrcFn != nil {
		return m.syncSrcFn(ctx, sourceID)
	}
	return SyncResult{SourceID: sourceID, Fetched: 5, Added: 2, Status: "ok"}, nil
}

func (m *mockIngest) SyncAllSources(ctx context.Context) ([]SyncResult, error) {
	return []SyncResult{{SourceID: "src_1", Fetched: 3, Added: 1, Status: "ok"}}, nil
}

func newTestServer(t *testing.T, optsFn func(*Options, *store.Store)) (*Server, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "server-test.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	opts := Options{
		Store:   st,
		Version: "test-1.0",
	}
	if optsFn != nil {
		optsFn(&opts, st)
	}
	srv, err := New(opts)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	return srv, st
}

func doReq(t *testing.T, h http.Handler, method, target, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var bodyReader *bytes.Reader
	if body != "" {
		bodyReader = bytes.NewReader([]byte(body))
	} else {
		bodyReader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, target, bodyReader)
	trimmedBody := strings.TrimSpace(body)
	if trimmedBody != "" && (strings.HasPrefix(trimmedBody, "{") || strings.HasPrefix(trimmedBody, "[")) {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAuthFlowAndProtectedRoutes(t *testing.T) {
	srv, st := newTestServer(t, func(o *Options, s *store.Store) {
		mgr, err := auth.NewManager(auth.Config{
			Store:         s,
			SessionSecret: "secret-1",
		})
		if err != nil {
			t.Fatalf("auth.NewManager: %v", err)
		}
		o.Auth = mgr
		o.PublicOrigin = "https://compass.example.com"
	})
	_ = st

	// Public health works and shows needsSetup=true
	hRec := doReq(t, srv, http.MethodGet, "/api/v1/health", "")
	if hRec.Code != http.StatusOK {
		t.Fatalf("expected 200 health, got %d: %s", hRec.Code, hRec.Body.String())
	}
	var health map[string]any
	_ = json.Unmarshal(hRec.Body.Bytes(), &health)
	if health["ok"] != true || health["needsSetup"] != true || health["authRequired"] != true {
		t.Fatalf("unexpected health payload: %+v", health)
	}

	// Protected route rejects unauthenticated request
	if rec := doReq(t, srv, http.MethodGet, "/api/v1/jobs", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauthenticated, got %d", rec.Code)
	}

	// Setup creates first admin and sets session cookie
	setupRec := doReq(t, srv, http.MethodPost, "/api/v1/auth/setup", `{"email":"owner@example.com","password":"password123"}`)
	if setupRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 setup, got %d: %s", setupRec.Code, setupRec.Body.String())
	}
	cookies := setupRec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("expected session cookie on setup")
	}

	// Second setup rejected with 409
	if dupSetup := doReq(t, srv, http.MethodPost, "/api/v1/auth/setup", `{"email":"other@example.com","password":"password123"}`); dupSetup.Code != http.StatusConflict {
		t.Fatalf("expected 409 on second setup, got %d", dupSetup.Code)
	}

	// Cookie grants access to /api/v1/jobs and /api/v1/auth/me
	meRec := doReq(t, srv, http.MethodGet, "/api/v1/auth/me", "", cookies...)
	if meRec.Code != http.StatusOK || !strings.Contains(meRec.Body.String(), `"authenticated":true`) {
		t.Fatalf("expected authenticated /me, got %d: %s", meRec.Code, meRec.Body.String())
	}

	// Bearer token is rejected (account cookie auth only)
	badTokReq := httptest.NewRequest(http.MethodGet, "/api/v1/stats", nil)
	badTokReq.Header.Set("Authorization", "Bearer automation-token-xyz")
	badTokRec := httptest.NewRecorder()
	srv.ServeHTTP(badTokRec, badTokReq)
	if badTokRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for Bearer token, got %d", badTokRec.Code)
	}

	// Session cookie grants access & CORS reflects matching PublicOrigin
	req := httptest.NewRequest(http.MethodGet, "/api/v1/stats", nil)
	req.AddCookie(cookies[0])
	req.Header.Set("Origin", "https://compass.example.com")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 stats with session cookie, got %d", rec.Code)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "https://compass.example.com" {
		t.Fatalf("expected CORS origin header, got %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}

	// Logout clears cookie, login restores it
	outRec := doReq(t, srv, http.MethodPost, "/api/v1/auth/logout", "", cookies...)
	if outRec.Code != http.StatusOK {
		t.Fatalf("expected 200 logout, got %d", outRec.Code)
	}
	loginRec := doReq(t, srv, http.MethodPost, "/api/v1/auth/login", `{"email":"owner@example.com","password":"password123"}`)
	if loginRec.Code != http.StatusOK || len(loginRec.Result().Cookies()) != 1 {
		t.Fatalf("expected login 200 + cookie, got %d: %s", loginRec.Code, loginRec.Body.String())
	}
}

func TestJobsImportRawJSOverlaysExportAndIngest503(t *testing.T) {
	srv, _ := newTestServer(t, func(o *Options, _ *store.Store) {
		o.DisableAuth = true
	})

	// 1. Import raw window.NZ_JOBS JS directly (text/plain)
	rawJS := `// NZ Job Tracker dataset [test bracket in comment]
window.NZ_JOBS = [
  {
    "id": "seek-r2-02",
    "source": "Absolute IT",
    "title": "Senior Software Engineer",
    "company": "Global SaaS Client",
    "location": "Auckland Central (Hybrid, 3d office / 2d WFH)",
    "track": "ai",
    "url": "https://example.com/jobs/145358",
    "salary": "Up to NZD $150,000",
    "visaSignal": "Sponsors AEWV",
    "matchScore": 10,
    "stackMatched": ["React", "Go"],
    "whyFit": "Strong Go + AI fit",
    "verifiedDate": "2026-12-08",
    "isNew": true
  }
];`
	reqJS := httptest.NewRequest(http.MethodPost, "/api/v1/jobs/import", strings.NewReader(rawJS))
	reqJS.Header.Set("Content-Type", "text/plain")
	recJS := httptest.NewRecorder()
	srv.ServeHTTP(recJS, reqJS)
	if recJS.Code != http.StatusOK {
		t.Fatalf("expected 200 rawJS import, got %d: %s", recJS.Code, recJS.Body.String())
	}
	var res1 model.UpsertJobsResult
	_ = json.Unmarshal(recJS.Body.Bytes(), &res1)
	if res1.Inserted != 1 || res1.Jobs[0].Country != "NZ" || res1.Jobs[0].WorkMode != model.WorkModeHybrid {
		t.Fatalf("expected country=NZ and workMode=hybrid inferred, got %+v", res1)
	}

	// 2. Import JSON with rawJs + legacy statuses & notes overlays
	overlayPayload := `{
		"rawJs": "window.NZ_JOBS = [{\"id\":\"ats-01\",\"title\":\"Lead AI Engineer\",\"company\":\"Xero\",\"location\":\"Remote NZ\",\"track\":\"ai\",\"url\":\"https://jobs.ashbyhq.com/xero/1\",\"matchScore\":9}];",
		"statuses": {"seek-r2-02": "Applied", "ats-01": "To Apply"},
		"notes": {"seek-r2-02": "Referred by contact"}
	}`
	recOverlay := doReq(t, srv, http.MethodPost, "/api/v1/jobs/import", overlayPayload)
	if recOverlay.Code != http.StatusOK {
		t.Fatalf("expected 200 overlay import, got %d: %s", recOverlay.Code, recOverlay.Body.String())
	}

	// Verify seek-r2-02 got Applied + note
	got1 := doReq(t, srv, http.MethodGet, "/api/v1/jobs/seek-r2-02", "")
	if got1.Code != http.StatusOK {
		t.Fatalf("GET job seek-r2-02: %d", got1.Code)
	}
	var j1 model.Job
	_ = json.Unmarshal(got1.Body.Bytes(), &j1)
	if j1.Status != model.StatusApplied || j1.Notes != "Referred by contact" || j1.AppliedAt == "" {
		t.Fatalf("expected Applied + note + appliedAt, got %+v", j1)
	}

	// 3. Re-import via canonical URL without status/notes -> preserves Applied & note!
	reimport := `[{"id":"different-id","title":"Senior Software Engineer v2","company":"Global SaaS Client","location":"Auckland","url":"https://EXAMPLE.COM/jobs/145358/?utm_source=test","matchScore":10}]`
	recRe := doReq(t, srv, http.MethodPost, "/api/v1/jobs/import", reimport)
	if recRe.Code != http.StatusOK {
		t.Fatalf("re-import failed: %d: %s", recRe.Code, recRe.Body.String())
	}
	got1Again := doReq(t, srv, http.MethodGet, "/api/v1/jobs/seek-r2-02", "")
	var j1Again model.Job
	_ = json.Unmarshal(got1Again.Body.Bytes(), &j1Again)
	if j1Again.Title != "Senior Software Engineer v2" || j1Again.Status != model.StatusApplied || j1Again.Notes != "Referred by contact" {
		t.Fatalf("re-import did not preserve user state or update title: %+v", j1Again)
	}

	// 4. Kits markdown import (splitting ## sections)
	mdPayload := `{"kind":"cover_letter","market":"NZ","track":"fullstack","markdown":"# Cover Letters\n\nIntro\n\n## Track A — Fullstack\n\nBody A line 1\n---\n\n## Track B — AI\n\nBody B line 1"}`
	kitRec := doReq(t, srv, http.MethodPost, "/api/v1/kits/import-markdown", mdPayload)
	if kitRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 kits import-markdown, got %d: %s", kitRec.Code, kitRec.Body.String())
	}
	if !strings.Contains(kitRec.Body.String(), `"imported":2`) {
		t.Fatalf("expected 2 imported kits, got %s", kitRec.Body.String())
	}

	// 5. Sources CRUD
	srcRec := doReq(t, srv, http.MethodPost, "/api/v1/sources", `{"name":"Xero","provider":"ashby","boardToken":"xero","country":"NZ"}`)
	if srcRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 create source, got %d: %s", srcRec.Code, srcRec.Body.String())
	}

	// 6. Export bundle includes jobs, kits, and sources
	expRec := doReq(t, srv, http.MethodGet, "/api/v1/jobs/export", "")
	if expRec.Code != http.StatusOK {
		t.Fatalf("expected 200 export, got %d", expRec.Code)
	}
	var bundle model.ExportBundle
	_ = json.Unmarshal(expRec.Body.Bytes(), &bundle)
	if len(bundle.Jobs) != 2 || len(bundle.Kits) != 2 || len(bundle.Sources) != 1 {
		t.Fatalf("unexpected export bundle counts: jobs=%d kits=%d sources=%d", len(bundle.Jobs), len(bundle.Kits), len(bundle.Sources))
	}

	// 7. Ingest == nil returns 503 JSON on check/sync routes
	for _, path := range []string{
		"/api/v1/jobs/seek-r2-02/check",
		"/api/v1/jobs/check-all",
		"/api/v1/sources/src_1/sync",
		"/api/v1/sources/sync-all",
	} {
		rec := doReq(t, srv, http.MethodPost, path, "")
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"error"`) {
			t.Fatalf("expected 503 JSON for %s, got %d: %s", path, rec.Code, rec.Body.String())
		}
	}
}

func TestIngestIntegrationAndWebFSSPA(t *testing.T) {
	srv, _ := newTestServer(t, func(o *Options, _ *store.Store) {
		o.DisableAuth = true
		o.Ingest = &mockIngest{}
		o.WebFS = fstest.MapFS{
			"index.html":  {Data: []byte("<html><body>Job Compass SPA</body></html>")},
			"app.js":      {Data: []byte("console.log('ok');")},
			"styles.css":  {Data: []byte("body{margin:0}")},
		}
	})

	// Wired IngestService endpoints return 200
	if rec := doReq(t, srv, http.MethodPost, "/api/v1/jobs/job-9/check", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"open"`) {
		t.Fatalf("expected 200 check job, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(t, srv, http.MethodPost, "/api/v1/jobs/check-all", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"checked":2`) {
		t.Fatalf("expected 200 check-all, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(t, srv, http.MethodPost, "/api/v1/sources/src-9/sync", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"fetched":5`) {
		t.Fatalf("expected 200 sync source, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(t, srv, http.MethodPost, "/api/v1/sources/sync-all", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"results"`) {
		t.Fatalf("expected 200 sync-all, got %d: %s", rec.Code, rec.Body.String())
	}

	// Static file served directly
	jsRec := doReq(t, srv, http.MethodGet, "/app.js", "")
	if jsRec.Code != http.StatusOK || !strings.Contains(jsRec.Body.String(), "console.log") {
		t.Fatalf("expected static /app.js, got %d: %s", jsRec.Code, jsRec.Body.String())
	}

	// SPA fallback serves index.html for client route
	spaRec := doReq(t, srv, http.MethodGet, "/kits/nz", "")
	if spaRec.Code != http.StatusOK || !strings.Contains(spaRec.Body.String(), "Job Compass SPA") {
		t.Fatalf("expected SPA fallback index.html, got %d: %s", spaRec.Code, spaRec.Body.String())
	}

	// Unknown /api route still returns JSON 404 (not SPA HTML)
	api404 := doReq(t, srv, http.MethodGet, "/api/v1/does-not-exist", "")
	if api404.Code != http.StatusNotFound || !strings.Contains(api404.Body.String(), `"error"`) {
		t.Fatalf("expected JSON 404 for unknown /api route, got %d: %s", api404.Code, api404.Body.String())
	}
}

func TestWebFSAssetCacheBustingAndHeaders(t *testing.T) {
	srv, _ := newTestServer(t, func(o *Options, _ *store.Store) {
		o.DisableAuth = true
		o.WebFS = fstest.MapFS{
			"index.html": {Data: []byte(`<html><head><link rel="stylesheet" href="./styles.css"></head><body><img src="./logo.svg"><script src="./app.js"></script></body></html>`)},
			"styles.css": {Data: []byte("body{color:#18181b}")},
			"logo.svg":   {Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`)},
			"app.js":     {Data: []byte("console.log('v2');")},
		}
	})

	if len(srv.assetVersion) != 12 {
		t.Fatalf("expected 12-char assetVersion, got %q", srv.assetVersion)
	}
	v := srv.assetVersion

	// Index HTML is never cached and rewrites local asset refs with ?v=<hash>
	idxRec := doReq(t, srv, http.MethodGet, "/", "")
	if idxRec.Code != http.StatusOK {
		t.Fatalf("expected 200 index, got %d", idxRec.Code)
	}
	if cc := idxRec.Header().Get("Cache-Control"); cc != "no-store, no-cache, must-revalidate" {
		t.Fatalf("unexpected index Cache-Control: %q", cc)
	}
	body := idxRec.Body.String()
	for _, want := range []string{"./styles.css?v=" + v, "./logo.svg?v=" + v, "./app.js?v=" + v} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected rewritten ref %q in %s", want, body)
		}
	}

	// Versioned static asset gets immutable caching and ETag (304 on If-None-Match)
	verRec := doReq(t, srv, http.MethodGet, "/styles.css?v="+v, "")
	if verRec.Code != http.StatusOK {
		t.Fatalf("expected 200 versioned css, got %d", verRec.Code)
	}
	if cc := verRec.Header().Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
		t.Fatalf("unexpected versioned Cache-Control: %q", cc)
	}
	etag := verRec.Header().Get("ETag")
	if etag == "" {
		t.Fatalf("expected non-empty ETag on static asset")
	}
	inmReq := httptest.NewRequest(http.MethodGet, "/styles.css?v="+v, nil)
	inmReq.Header.Set("If-None-Match", etag)
	inmRec := httptest.NewRecorder()
	srv.ServeHTTP(inmRec, inmReq)
	if inmRec.Code != http.StatusNotModified {
		t.Fatalf("expected 304 for matching ETag, got %d", inmRec.Code)
	}

	// Unversioned static asset forces revalidation
	unvRec := doReq(t, srv, http.MethodGet, "/styles.css", "")
	if unvRec.Code != http.StatusOK {
		t.Fatalf("expected 200 unversioned css, got %d", unvRec.Code)
	}
	if cc := unvRec.Header().Get("Cache-Control"); cc != "no-cache, must-revalidate" {
		t.Fatalf("unexpected unversioned Cache-Control: %q", cc)
	}
}
