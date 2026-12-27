package ingest

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"
)

func TestCheckerSSRFBlocksPrivateAndNonHTTP(t *testing.T) {
	checker := NewChecker(CheckerOptions{AllowPrivateForTest: false})
	blockedURLs := []string{
		"http://127.0.0.1:4280/api/v1/health",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.1/internal",
		"http://192.168.1.50/admin",
		"http://172.16.5.4/secret",
		"http://[::1]:8080/local",
		"http://localhost:3000/",
		"file:///etc/passwd",
		"ftp://example.com/jobs.json",
	}
	for _, u := range blockedURLs {
		res := checker.Check(context.Background(), u)
		if res.Status != LinkStatusUnknown {
			t.Errorf("url %q: expected UNKNOWN status on SSRF block, got %q (%s)", u, res.Status, res.Reason)
		}
		if res.Error == "" {
			t.Errorf("url %q: expected non-empty SSRF error", u)
		}
	}
}

func TestCheckerSSRFBlocksRedirectToLoopback(t *testing.T) {
	privateTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer privateTarget.Close()

	// Use strict client (AllowPrivateForTest=false) to verify redirect check rejects loopback.
	strictClient := newSafeHTTPClient(2*time.Second, false)
	if err := strictClient.CheckRedirect(&http.Request{URL: mustParseURL(t, privateTarget.URL)}, []*http.Request{{}}); err == nil {
		t.Fatal("expected CheckRedirect to block redirect to 127.0.0.1")
	}
}

func TestCheckerZeilClosed200Trap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/closed-job":
			_, _ = fmt.Fprint(w, `<!doctype html><html><head><script id="__NEXT_DATA__" type="application/json">{"props":{"pageProps":{"job":{"id":"123","isOpen":false}}}}</script></head><body><div id="__next">Loading...</div></body></html>`)
		case "/open-job":
			_, _ = fmt.Fprint(w, `<!doctype html><html><head><script id="__NEXT_DATA__" type="application/json">{"props":{"pageProps":{"job":{"id":"124","isOpen":true}}}}</script></head><body><div id="__next">Senior Engineer</div></body></html>`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	checker := NewChecker(CheckerOptions{AllowPrivateForTest: true})

	closedRes := checker.Check(context.Background(), srv.URL+"/closed-job")
	if closedRes.Status != LinkStatusClosed || closedRes.Provider != ProviderZeil {
		t.Fatalf("closed ZEIL trap: got status=%q provider=%q reason=%q", closedRes.Status, closedRes.Provider, closedRes.Reason)
	}

	openRes := checker.Check(context.Background(), srv.URL+"/open-job")
	if openRes.Status != LinkStatusOpen || openRes.Provider != ProviderZeil {
		t.Fatalf("open ZEIL job: got status=%q provider=%q reason=%q", openRes.Status, openRes.Provider, openRes.Reason)
	}
}

func TestCheckerATSStructuredProbes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/posting-api/job-board/xero":
			_, _ = fmt.Fprint(w, `{"jobs":[
				{"id":"open-uuid","isListed":true,"jobUrl":"https://jobs.ashbyhq.com/xero/open-uuid"},
				{"id":"unlisted-uuid","isListed":false,"jobUrl":"https://jobs.ashbyhq.com/xero/unlisted-uuid"}
			]}`)
		case "/v1/companies/acme/postings/sr-closed":
			_, _ = fmt.Fprint(w, `{"id":"sr-closed","active":false,"status":"CLOSED"}`)
		case "/v1/companies/acme/postings/744000012345678":
			_, _ = fmt.Fprint(w, `{"id":"744000012345678","active":true,"status":"PUBLIC"}`)
		case "/v1/boards/accesso/jobs/1001":
			_, _ = fmt.Fprint(w, `{"id":1001,"title":"Senior Front-End Engineer"}`)
		case "/v1/boards/accesso/jobs/9999":
			w.WriteHeader(http.StatusNotFound)
		case "/v0/postings/leverco/lev-open":
			_, _ = fmt.Fprint(w, `{"id":"lev-open","text":"Staff Backend Engineer"}`)
		case "/v0/postings/leverco/lev-closed":
			w.WriteHeader(http.StatusNotFound)
		case "/api/v1/widget/accounts/workco":
			_, _ = fmt.Fprint(w, `{"jobs":[
				{"shortcode":"WK1","state":"published"},
				{"shortcode":"WK2","state":"archived"}
			]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	checker := NewChecker(CheckerOptions{
		AllowPrivateForTest: true,
		APIBaseOverrides: map[string]string{
			ProviderAshby:           srv.URL,
			ProviderSmartRecruiters: srv.URL,
			ProviderGreenhouse:      srv.URL,
			ProviderLever:           srv.URL,
			ProviderWorkable:        srv.URL,
		},
	})

	cases := []struct {
		url      string
		status   string
		provider string
	}{
		{"https://jobs.ashbyhq.com/xero/open-uuid", LinkStatusOpen, ProviderAshby},
		{"https://jobs.ashbyhq.com/xero/unlisted-uuid", LinkStatusClosed, ProviderAshby},
		{"https://jobs.ashbyhq.com/xero/missing-uuid", LinkStatusClosed, ProviderAshby},
		{"https://jobs.smartrecruiters.com/acme/744000012345678-senior-engineer", LinkStatusOpen, ProviderSmartRecruiters},
		{"https://jobs.smartrecruiters.com/acme/sr-closed", LinkStatusClosed, ProviderSmartRecruiters},
		{"https://boards.greenhouse.io/accesso/jobs/1001", LinkStatusOpen, ProviderGreenhouse},
		{"https://boards.greenhouse.io/accesso/jobs/9999", LinkStatusClosed, ProviderGreenhouse},
		{"https://jobs.lever.co/leverco/lev-open", LinkStatusOpen, ProviderLever},
		{"https://jobs.lever.co/leverco/lev-closed", LinkStatusClosed, ProviderLever},
		{"https://apply.workable.com/workco/j/WK1/", LinkStatusOpen, ProviderWorkable},
		{"https://apply.workable.com/workco/j/WK2/", LinkStatusClosed, ProviderWorkable},
	}

	for _, tc := range cases {
		res := checker.Check(context.Background(), tc.url)
		if res.Status != tc.status || res.Provider != tc.provider {
			t.Errorf("%s: got (%q, %q, reason=%q, err=%q), want (%q, %q)",
				tc.url, res.Status, res.Provider, res.Reason, res.Error, tc.status, tc.provider)
		}
	}
}

func TestCheckerHTTP404AndClosedPhrases(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/404":
			w.WriteHeader(http.StatusNotFound)
		case "/410":
			w.WriteHeader(http.StatusGone)
		case "/phrase":
			_, _ = fmt.Fprint(w, `<html><body><h1>Engineer</h1><p>Sorry, we are no longer accepting applications for this position.</p></body></html>`)
		case "/open":
			_, _ = fmt.Fprint(w, `<html><body><h1>Go Engineer</h1><p>Apply today in Auckland.</p></body></html>`)
		}
	}))
	defer srv.Close()

	checker := NewChecker(CheckerOptions{AllowPrivateForTest: true})
	if r := checker.Check(context.Background(), srv.URL+"/404"); r.Status != LinkStatusClosed {
		t.Fatalf("404: got %q", r.Status)
	}
	if r := checker.Check(context.Background(), srv.URL+"/410"); r.Status != LinkStatusClosed {
		t.Fatalf("410: got %q", r.Status)
	}
	if r := checker.Check(context.Background(), srv.URL+"/phrase"); r.Status != LinkStatusClosed {
		t.Fatalf("closed phrase: got %q", r.Status)
	}
	if r := checker.Check(context.Background(), srv.URL+"/open"); r.Status != LinkStatusOpen {
		t.Fatalf("open generic: got %q", r.Status)
	}
}

func TestCheckerBatchBoundedConcurrency(t *testing.T) {
	var inFlight int32
	var maxSeen int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cur := atomic.AddInt32(&inFlight, 1)
		for {
			prev := atomic.LoadInt32(&maxSeen)
			if cur <= prev || atomic.CompareAndSwapInt32(&maxSeen, prev, cur) {
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
		atomic.AddInt32(&inFlight, -1)
		_, _ = fmt.Fprint(w, `<html><body>Active Role</body></html>`)
	}))
	defer srv.Close()

	// Requesting MaxConcurrency=16 must still cap at 4 workers.
	checker := NewChecker(CheckerOptions{AllowPrivateForTest: true, MaxConcurrency: 16})
	urls := make([]string, 10)
	for i := range urls {
		urls[i] = fmt.Sprintf("%s/job/%d", srv.URL, i)
	}
	results := checker.CheckBatch(context.Background(), urls)
	if len(results) != len(urls) {
		t.Fatalf("expected %d results, got %d", len(urls), len(results))
	}
	for i, r := range results {
		if r.Status != LinkStatusOpen {
			t.Errorf("result[%d] status=%q, want OPEN", i, r.Status)
		}
	}
	if got := atomic.LoadInt32(&maxSeen); got > maxBatchConcurrency {
		t.Fatalf("concurrency exceeded cap %d: maxSeen=%d", maxBatchConcurrency, got)
	}
}

func TestScraperAllProvidersAndFiltering(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/posting-api/job-board/xero":
			_, _ = fmt.Fprint(w, `{"jobs":[
				{"id":"a1","title":"Lead Engineer - Agentic AI","team":"AI Platform","location":"Auckland, New Zealand","isRemote":true,"isListed":true,"jobUrl":"https://jobs.ashbyhq.com/xero/a1","descriptionHtml":"<p>Build <b>Go</b> &amp; LLM agents</p>","publishedAt":"2026-12-20T00:00:00Z"},
				{"id":"a2","title":"Payroll Specialist","team":"Ops","location":"Wellington, NZ","isListed":true,"jobUrl":"https://jobs.ashbyhq.com/xero/a2","descriptionPlain":"Payroll work"},
				{"id":"a3","title":"Hidden Role","team":"AI","location":"Auckland","isListed":false,"jobUrl":"https://jobs.ashbyhq.com/xero/a3"}
			]}`)
		case "/v1/boards/accesso/jobs":
			_, _ = fmt.Fprint(w, `{"jobs":[
				{"id":201,"title":"Senior Full-Stack Engineer (Go/Angular)","absolute_url":"https://boards.greenhouse.io/accesso/jobs/201","location":{"name":"Auckland, New Zealand (Hybrid)"},"departments":[{"name":"Engineering"}],"content":"<script>evil()</script><p>Enterprise SaaS</p>","updated_at":"2026-12-21T10:00:00Z"}
			]}`)
		case "/v0/postings/leverco":
			_, _ = fmt.Fprint(w, `[
				{"id":"l1","text":"Staff Backend Engineer (Go)","hostedUrl":"https://jobs.lever.co/leverco/l1","categories":{"location":"Wellington, New Zealand","department":"Core","commitment":"Full-time"},"workplaceType":"hybrid","descriptionPlain":"Distributed Go systems","createdAt":1766188800000}
			]`)
		case "/v1/companies/srcomp/postings":
			_, _ = fmt.Fprint(w, `{"content":[
				{"id":"sr1","name":"Platform SRE (Kubernetes)","ref":"https://jobs.smartrecruiters.com/srcomp/sr1","releasedDate":"2026-12-22T01:02:03Z","company":{"name":"SR Corp"},"location":{"city":"Christchurch","country":"nz","remote":false},"department":{"label":"Cloud"}}
			]}`)
		case "/api/remote-jobs":
			_, _ = fmt.Fprint(w, `{"jobs":[
				{"id":501,"url":"https://remotive.com/remote-jobs/software-dev/501","title":"Senior Backend Go Engineer","company_name":"RemoteCo","category":"Software Dev","tags":["golang","kubernetes"],"job_type":"full_time","publication_date":"2026-12-23T00:00:00","candidate_required_location":"APAC / New Zealand","salary":"$150k","description":"<div>Remote Go APIs</div>"}
			]}`)
		case "/feed.json":
			_, _ = fmt.Fprint(w, `{"items":[
				{"id":"j1","title":"Principal AI Architect","company":"KiwiTech","location":"Auckland, NZ","url":"https://example.co.nz/jobs/j1","salary":"NZD 175k","description":"<p>LLM &amp; RAG</p>","tags":["ai","go"]}
			]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	scraper := NewScraper(CheckerOptions{
		AllowPrivateForTest: true,
		APIBaseOverrides: map[string]string{
			ProviderAshby:           srv.URL,
			ProviderGreenhouse:      srv.URL,
			ProviderLever:           srv.URL,
			ProviderSmartRecruiters: srv.URL,
			ProviderRemotive:        srv.URL,
		},
	})

	ashbyJobs, err := scraper.ScrapeSource(context.Background(), SourceSpec{
		Name: "Xero", Provider: ProviderAshby, Endpoint: "xero", Keywords: []string{"engineer", "ai"},
	})
	if err != nil {
		t.Fatalf("ashby scrape: %v", err)
	}
	if len(ashbyJobs) != 1 || ashbyJobs[0].ExternalID != "a1" || ashbyJobs[0].Country != "NZ" ||
		ashbyJobs[0].WorkMode != "remote" || ashbyJobs[0].Track != "ai" ||
		ashbyJobs[0].Description != "Build Go & LLM agents" {
		t.Fatalf("unexpected ashby jobs: %+v", ashbyJobs)
	}

	ghJobs, err := scraper.ScrapeSource(context.Background(), SourceSpec{
		Name: "accesso", Provider: ProviderGreenhouse, Endpoint: "accesso",
	})
	if err != nil || len(ghJobs) != 1 || ghJobs[0].Description != "Enterprise SaaS" || ghJobs[0].WorkMode != "hybrid" {
		t.Fatalf("unexpected greenhouse result: err=%v jobs=%+v", err, ghJobs)
	}

	leverJobs, err := scraper.ScrapeSource(context.Background(), SourceSpec{
		Name: "LeverCo", Provider: ProviderLever, Endpoint: "leverco",
	})
	if err != nil || len(leverJobs) != 1 || leverJobs[0].Track != "backend" || leverJobs[0].Country != "NZ" {
		t.Fatalf("unexpected lever result: err=%v jobs=%+v", err, leverJobs)
	}

	srJobs, err := scraper.ScrapeSource(context.Background(), SourceSpec{
		Name: "SR Corp", Provider: ProviderSmartRecruiters, Endpoint: "srcomp",
	})
	if err != nil || len(srJobs) != 1 || srJobs[0].Country != "NZ" || srJobs[0].Track != "platform" {
		t.Fatalf("unexpected smartrecruiters result: err=%v jobs=%+v", err, srJobs)
	}

	remJobs, err := scraper.ScrapeSource(context.Background(), SourceSpec{
		Name: "Remotive", Provider: ProviderRemotive, Endpoint: "golang",
	})
	if err != nil || len(remJobs) != 1 || remJobs[0].WorkMode != "remote" || remJobs[0].Country != "NZ" {
		t.Fatalf("unexpected remotive result: err=%v jobs=%+v", err, remJobs)
	}

	jsonJobs, err := scraper.ScrapeSource(context.Background(), SourceSpec{
		Name: "Custom Feed", Provider: ProviderJSONURL, Endpoint: srv.URL + "/feed.json", DefaultCountry: "NZ",
	})
	if err != nil || len(jsonJobs) != 1 || jsonJobs[0].Description != "LLM & RAG" || jsonJobs[0].Track != "ai" {
		t.Fatalf("unexpected json_url result: err=%v jobs=%+v", err, jsonJobs)
	}
}

func TestScraperRejectsSSRFEndpoint(t *testing.T) {
	scraper := NewScraper(CheckerOptions{AllowPrivateForTest: false})
	_, err := scraper.ScrapeSource(context.Background(), SourceSpec{
		Name:     "Bad Feed",
		Provider: ProviderJSONURL,
		Endpoint: "http://169.254.169.254/latest/meta-data",
	})
	if err == nil {
		t.Fatal("expected SSRF error for metadata IP endpoint")
	}
}

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := ValidateExternalURL(raw, true)
	if err != nil {
		t.Fatalf("parse %q: %v", raw, err)
	}
	return u
}
