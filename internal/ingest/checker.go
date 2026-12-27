package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

var nextDataScriptRe = regexp.MustCompile(`(?is)<script[^>]*\bid=["']__NEXT_DATA__["'][^>]*>(.*?)</script>`)

var closedBodyPhrases = []string{
	"no longer accepting applications",
	"this job is no longer available",
	"this position is no longer available",
	"this position has been filled",
	"this job has been filled",
	"job posting has expired",
	"this role has been closed",
	"this position is closed",
	"sorry, this job is closed",
	"job you are looking for is no longer open",
	"application deadline has passed",
	"posting is no longer active",
}

var cgnatRange = mustParseCIDR("100.64.0.0/10")

func mustParseCIDR(cidr string) *net.IPNet {
	_, n, err := net.ParseCIDR(cidr)
	if err != nil {
		panic(err)
	}
	return n
}

// Checker verifies whether job posting URLs are open, closed, or unknown.
type Checker struct {
	opts   CheckerOptions
	client *http.Client
}

// NewChecker constructs an SSRF-protected Checker with bounded concurrency.
func NewChecker(opts CheckerOptions) *Checker {
	if opts.Timeout <= 0 {
		opts.Timeout = defaultRequestTimeout
	}
	if opts.MaxConcurrency <= 0 || opts.MaxConcurrency > maxBatchConcurrency {
		opts.MaxConcurrency = maxBatchConcurrency
	}
	if strings.TrimSpace(opts.UserAgent) == "" {
		opts.UserAgent = "JobCompassBot/1.0 (+https://jobs.bennasolutions.com)"
	}
	client := newSafeHTTPClient(opts.Timeout, opts.AllowPrivateForTest)
	return &Checker{opts: opts, client: client}
}

func newSafeHTTPClient(timeout time.Duration, allowPrivate bool) *http.Client {
	dialer := &net.Dialer{
		Timeout:   timeout,
		KeepAlive: 15 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			if allowPrivate {
				return nil
			}
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return fmt.Errorf("ssrf: invalid dial target %q: %w", address, err)
			}
			ip := net.ParseIP(host)
			if isBlockedIP(ip) {
				return fmt.Errorf("ssrf: blocked non-public IP %s", host)
			}
			return nil
		},
	}
	transport := &http.Transport{
		DialContext:         dialer.DialContext,
		ForceAttemptHTTP2:   true,
		MaxIdleConns:        16,
		IdleConnTimeout:     30 * time.Second,
		TLSHandshakeTimeout: 8 * time.Second,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("stopped after 5 redirects")
			}
			_, err := ValidateExternalURL(req.URL.String(), allowPrivate)
			return err
		},
	}
}

// ValidateExternalURL enforces http(s) schemes and blocks private/local hosts.
func ValidateExternalURL(rawURL string, allowPrivate bool) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("ssrf: unsupported scheme %q", u.Scheme)
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return nil, errors.New("invalid URL: missing host")
	}
	if !allowPrivate {
		if host == "localhost" || strings.HasSuffix(host, ".localhost") ||
			strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
			return nil, fmt.Errorf("ssrf: blocked local hostname %q", host)
		}
		if ip := net.ParseIP(host); ip != nil && isBlockedIP(ip) {
			return nil, fmt.Errorf("ssrf: blocked IP address %s", host)
		}
	}
	return u, nil
}

func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
	}
	if ip.IsUnspecified() || ip.IsLoopback() || ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return true
	}
	return cgnatRange.Contains(ip)
}

// CheckBatch verifies a slice of URLs with at most 4 concurrent workers.
func (c *Checker) CheckBatch(ctx context.Context, urls []string) []CheckResult {
	results := make([]CheckResult, len(urls))
	if len(urls) == 0 {
		return results
	}
	workers := c.opts.MaxConcurrency
	if workers <= 0 || workers > maxBatchConcurrency {
		workers = maxBatchConcurrency
	}
	if len(urls) < workers {
		workers = len(urls)
	}

	jobs := make(chan int, len(urls))
	for i := range urls {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if ctx.Err() != nil {
					results[idx] = CheckResult{
						URL:       urls[idx],
						Status:    LinkStatusUnknown,
						Provider:  ProviderGeneric,
						Reason:    "context cancelled",
						Error:     ctx.Err().Error(),
						CheckedAt: time.Now().UTC(),
					}
					continue
				}
				results[idx] = c.Check(ctx, urls[idx])
			}
		}()
	}
	wg.Wait()
	return results
}

// Check inspects a single job URL using ATS/SPA structured checks and HTML fallback.
func (c *Checker) Check(ctx context.Context, rawURL string) CheckResult {
	res := CheckResult{
		URL:       strings.TrimSpace(rawURL),
		Status:    LinkStatusUnknown,
		Provider:  ProviderGeneric,
		CheckedAt: time.Now().UTC(),
	}
	parsed, err := ValidateExternalURL(res.URL, c.opts.AllowPrivateForTest)
	if err != nil {
		res.Error = err.Error()
		res.Reason = "blocked or invalid URL"
		return res
	}

	if provider, ok := c.tryCheckATS(ctx, parsed, &res); ok {
		res.Provider = provider
		return res
	}

	status, finalURL, body, err := c.fetchText(ctx, parsed.String())
	res.HTTPStatus = status
	res.FinalURL = finalURL
	if err != nil {
		res.Error = err.Error()
		res.Reason = "request failed"
		return res
	}
	if status == http.StatusNotFound || status == http.StatusGone {
		res.Status = LinkStatusClosed
		res.Reason = fmt.Sprintf("http %d", status)
		return res
	}
	if status < 200 || status >= 400 {
		res.Status = LinkStatusUnknown
		res.Reason = fmt.Sprintf("http %d", status)
		return res
	}

	// Guard against SPA shells (e.g. zeil.com) that return HTTP 200 when closed.
	if zeilStatus, zeilReason, isZeil := evaluateZeilNextData(body, parsed.Hostname()); isZeil {
		res.Provider = ProviderZeil
		res.Status = zeilStatus
		res.Reason = zeilReason
		return res
	}

	lower := strings.ToLower(stripHTML(body))
	for _, phrase := range closedBodyPhrases {
		if strings.Contains(lower, phrase) {
			res.Status = LinkStatusClosed
			res.Reason = "matched closed phrase: " + phrase
			return res
		}
	}

	res.Status = LinkStatusOpen
	res.Reason = "http 200 active posting"
	return res
}

func (c *Checker) tryCheckATS(ctx context.Context, parsed *url.URL, res *CheckResult) (string, bool) {
	host := strings.ToLower(parsed.Hostname())
	segs := splitPathSegments(parsed.Path)

	switch {
	case hasHostDomain(host, "ashbyhq.com") && len(segs) >= 2:
		org, jobID := segs[0], segs[1]
		apiURL := c.atsAPIURL(ProviderAshby, "https://api.ashbyhq.com", "/posting-api/job-board/"+url.PathEscape(org))
		return ProviderAshby, c.checkAshby(ctx, apiURL, jobID, res)

	case hasHostDomain(host, "smartrecruiters.com") && len(segs) >= 2:
		company, postingID := segs[0], extractSmartRecruitersID(segs[1])
		apiURL := c.atsAPIURL(ProviderSmartRecruiters, "https://api.smartrecruiters.com",
			"/v1/companies/"+url.PathEscape(company)+"/postings/"+url.PathEscape(postingID))
		return ProviderSmartRecruiters, c.checkSmartRecruiters(ctx, apiURL, res)

	case hasHostDomain(host, "greenhouse.io") && len(segs) >= 3 && segs[1] == "jobs":
		board, jobID := segs[0], segs[2]
		apiURL := c.atsAPIURL(ProviderGreenhouse, "https://boards-api.greenhouse.io",
			"/v1/boards/"+url.PathEscape(board)+"/jobs/"+url.PathEscape(jobID))
		return ProviderGreenhouse, c.checkGreenhouse(ctx, apiURL, res)

	case hasHostDomain(host, "lever.co") && len(segs) >= 2:
		company, postingID := segs[0], segs[1]
		apiURL := c.atsAPIURL(ProviderLever, "https://api.lever.co",
			"/v0/postings/"+url.PathEscape(company)+"/"+url.PathEscape(postingID))
		return ProviderLever, c.checkLever(ctx, apiURL, res)

	case hasHostDomain(host, "workable.com") && len(segs) >= 3 && segs[1] == "j":
		company, shortcode := segs[0], segs[2]
		apiURL := c.atsAPIURL(ProviderWorkable, "https://apply.workable.com",
			"/api/v1/widget/accounts/"+url.PathEscape(company))
		return ProviderWorkable, c.checkWorkable(ctx, apiURL, shortcode, res)
	}
	return "", false
}

func (c *Checker) atsAPIURL(provider, defaultBase, path string) string {
	base := defaultBase
	if c.opts.APIBaseOverrides != nil {
		if ov := strings.TrimRight(strings.TrimSpace(c.opts.APIBaseOverrides[provider]), "/"); ov != "" {
			base = ov
		}
	}
	return base + path
}

func (c *Checker) checkAshby(ctx context.Context, apiURL, jobID string, res *CheckResult) bool {
	status, finalURL, body, err := c.fetchText(ctx, apiURL)
	res.HTTPStatus, res.FinalURL = status, finalURL
	if err != nil {
		res.Error = err.Error()
		res.Reason = "ashby api failed"
		return true
	}
	if status == http.StatusNotFound || status == http.StatusGone {
		res.Status = LinkStatusClosed
		res.Reason = fmt.Sprintf("ashby board http %d", status)
		return true
	}
	if status != http.StatusOK {
		res.Reason = fmt.Sprintf("ashby api http %d", status)
		return true
	}
	var payload struct {
		Jobs []struct {
			ID       string `json:"id"`
			JobURL   string `json:"jobUrl"`
			IsListed *bool  `json:"isListed"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		res.Error = err.Error()
		res.Reason = "ashby invalid json"
		return true
	}
	for _, j := range payload.Jobs {
		if strings.EqualFold(j.ID, jobID) || strings.Contains(j.JobURL, jobID) {
			if j.IsListed != nil && !*j.IsListed {
				res.Status = LinkStatusClosed
				res.Reason = "ashby isListed=false"
				return true
			}
			res.Status = LinkStatusOpen
			res.Reason = "ashby isListed=true"
			return true
		}
	}
	res.Status = LinkStatusClosed
	res.Reason = "ashby posting missing from board"
	return true
}

func (c *Checker) checkSmartRecruiters(ctx context.Context, apiURL string, res *CheckResult) bool {
	status, finalURL, body, err := c.fetchText(ctx, apiURL)
	res.HTTPStatus, res.FinalURL = status, finalURL
	if err != nil {
		res.Error = err.Error()
		res.Reason = "smartrecruiters api failed"
		return true
	}
	if status == http.StatusNotFound || status == http.StatusGone {
		res.Status = LinkStatusClosed
		res.Reason = fmt.Sprintf("smartrecruiters http %d", status)
		return true
	}
	if status != http.StatusOK {
		res.Reason = fmt.Sprintf("smartrecruiters api http %d", status)
		return true
	}
	var payload struct {
		Active *bool  `json:"active"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		res.Error = err.Error()
		res.Reason = "smartrecruiters invalid json"
		return true
	}
	if payload.Active != nil && !*payload.Active {
		res.Status = LinkStatusClosed
		res.Reason = "smartrecruiters active=false"
		return true
	}
	upperStatus := strings.ToUpper(strings.TrimSpace(payload.Status))
	if upperStatus == "CLOSED" || upperStatus == "CANCELLED" || upperStatus == "FILLED" || upperStatus == "INACTIVE" {
		res.Status = LinkStatusClosed
		res.Reason = "smartrecruiters status=" + upperStatus
		return true
	}
	res.Status = LinkStatusOpen
	res.Reason = "smartrecruiters active"
	return true
}

func (c *Checker) checkGreenhouse(ctx context.Context, apiURL string, res *CheckResult) bool {
	status, finalURL, body, err := c.fetchText(ctx, apiURL)
	res.HTTPStatus, res.FinalURL = status, finalURL
	if err != nil {
		res.Error = err.Error()
		res.Reason = "greenhouse api failed"
		return true
	}
	if status == http.StatusNotFound || status == http.StatusGone {
		res.Status = LinkStatusClosed
		res.Reason = fmt.Sprintf("greenhouse http %d", status)
		return true
	}
	if status != http.StatusOK {
		res.Reason = fmt.Sprintf("greenhouse api http %d", status)
		return true
	}
	var payload struct {
		ID    int64  `json:"id"`
		Title string `json:"title"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		res.Error = err.Error()
		res.Reason = "greenhouse invalid json"
		return true
	}
	if payload.ID == 0 && strings.TrimSpace(payload.Title) == "" {
		res.Status = LinkStatusClosed
		res.Reason = "greenhouse empty posting"
		return true
	}
	res.Status = LinkStatusOpen
	res.Reason = "greenhouse active posting"
	return true
}

func (c *Checker) checkLever(ctx context.Context, apiURL string, res *CheckResult) bool {
	status, finalURL, body, err := c.fetchText(ctx, apiURL)
	res.HTTPStatus, res.FinalURL = status, finalURL
	if err != nil {
		res.Error = err.Error()
		res.Reason = "lever api failed"
		return true
	}
	if status == http.StatusNotFound || status == http.StatusGone {
		res.Status = LinkStatusClosed
		res.Reason = fmt.Sprintf("lever http %d", status)
		return true
	}
	if status != http.StatusOK {
		res.Reason = fmt.Sprintf("lever api http %d", status)
		return true
	}
	var payload struct {
		ID   string `json:"id"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		res.Error = err.Error()
		res.Reason = "lever invalid json"
		return true
	}
	if strings.TrimSpace(payload.ID) == "" && strings.TrimSpace(payload.Text) == "" {
		res.Status = LinkStatusClosed
		res.Reason = "lever empty posting"
		return true
	}
	res.Status = LinkStatusOpen
	res.Reason = "lever active posting"
	return true
}

func (c *Checker) checkWorkable(ctx context.Context, apiURL, shortcode string, res *CheckResult) bool {
	status, finalURL, body, err := c.fetchText(ctx, apiURL)
	res.HTTPStatus, res.FinalURL = status, finalURL
	if err != nil {
		res.Error = err.Error()
		res.Reason = "workable api failed"
		return true
	}
	if status == http.StatusNotFound || status == http.StatusGone {
		res.Status = LinkStatusClosed
		res.Reason = fmt.Sprintf("workable http %d", status)
		return true
	}
	if status != http.StatusOK {
		res.Reason = fmt.Sprintf("workable api http %d", status)
		return true
	}
	var payload struct {
		State string `json:"state"`
		Jobs  []struct {
			Shortcode string `json:"shortcode"`
			State     string `json:"state"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		res.Error = err.Error()
		res.Reason = "workable invalid json"
		return true
	}
	for _, j := range payload.Jobs {
		if strings.EqualFold(j.Shortcode, shortcode) {
			if strings.EqualFold(strings.TrimSpace(j.State), "published") {
				res.Status = LinkStatusOpen
				res.Reason = "workable state=published"
				return true
			}
			res.Status = LinkStatusClosed
			res.Reason = "workable state=" + j.State
			return true
		}
	}
	if len(payload.Jobs) == 0 && payload.State != "" {
		if strings.EqualFold(strings.TrimSpace(payload.State), "published") {
			res.Status = LinkStatusOpen
			res.Reason = "workable state=published"
			return true
		}
		res.Status = LinkStatusClosed
		res.Reason = "workable state=" + payload.State
		return true
	}
	res.Status = LinkStatusClosed
	res.Reason = "workable shortcode missing"
	return true
}

func evaluateZeilNextData(body, hostname string) (string, string, bool) {
	m := nextDataScriptRe.FindStringSubmatch(body)
	if len(m) < 2 {
		return "", "", false
	}
	var nextData struct {
		Props struct {
			PageProps struct {
				Job *struct {
					IsOpen *bool `json:"isOpen"`
				} `json:"job"`
			} `json:"pageProps"`
		} `json:"props"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(m[1])), &nextData); err != nil {
		if hasHostDomain(strings.ToLower(hostname), "zeil.com") {
			return LinkStatusUnknown, "zeil __NEXT_DATA__ parse error", true
		}
		return "", "", false
	}
	if nextData.Props.PageProps.Job == nil || nextData.Props.PageProps.Job.IsOpen == nil {
		return "", "", false
	}
	if *nextData.Props.PageProps.Job.IsOpen {
		return LinkStatusOpen, "zeil __NEXT_DATA__ isOpen=true", true
	}
	return LinkStatusClosed, "zeil __NEXT_DATA__ isOpen=false", true
}

func (c *Checker) fetchText(ctx context.Context, rawURL string) (int, string, string, error) {
	if _, err := ValidateExternalURL(rawURL, c.opts.AllowPrivateForTest); err != nil {
		return 0, "", "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, "", "", err
	}
	req.Header.Set("User-Agent", c.opts.UserAgent)
	req.Header.Set("Accept", "application/json, text/html;q=0.9, */*;q=0.8")

	resp, err := c.client.Do(req)
	if err != nil {
		return 0, "", "", err
	}
	defer resp.Body.Close()

	finalURL := rawURL
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	limited := io.LimitReader(resp.Body, maxResponseBodyBytes)
	data, err := io.ReadAll(limited)
	if err != nil {
		return resp.StatusCode, finalURL, "", err
	}
	return resp.StatusCode, finalURL, string(data), nil
}

func hasHostDomain(host, domain string) bool {
	return host == domain || strings.HasSuffix(host, "."+domain)
}

func splitPathSegments(p string) []string {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	out := make([]string, 0, len(parts))
	for _, s := range parts {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func extractSmartRecruitersID(seg string) string {
	if idx := strings.IndexByte(seg, '-'); idx > 0 && isAllDigits(seg[:idx]) {
		return seg[:idx]
	}
	return seg
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
