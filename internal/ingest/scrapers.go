package ingest

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	htmlTagRe     = regexp.MustCompile(`(?is)<[^>]+>`)
	multiSpaceRe  = regexp.MustCompile(`\s+`)
	scriptStyleRe = regexp.MustCompile(`(?is)<(script|style)[^>]*>.*?</(script|style)>`)
)

// Scraper fetches and normalizes job postings across supported ATS and JSON feeds.
type Scraper struct {
	opts   CheckerOptions
	client *http.Client
}

// NewScraper constructs an SSRF-protected Scraper.
func NewScraper(opts CheckerOptions) *Scraper {
	if opts.Timeout <= 0 {
		opts.Timeout = defaultRequestTimeout
	}
	if strings.TrimSpace(opts.UserAgent) == "" {
		opts.UserAgent = "JobCompassBot/1.0 (+https://jobs.bennasolutions.com)"
	}
	return &Scraper{
		opts:   opts,
		client: newSafeHTTPClient(opts.Timeout, opts.AllowPrivateForTest),
	}
}

// ScrapeSource fetches jobs for spec, normalizes fields, and applies keyword filters.
func (s *Scraper) ScrapeSource(ctx context.Context, spec SourceSpec) ([]ScrapedJob, error) {
	provider := strings.ToLower(strings.TrimSpace(spec.Provider))
	endpoint, err := s.resolveProviderEndpoint(provider, spec.Endpoint)
	if err != nil {
		return nil, err
	}
	if _, err := ValidateExternalURL(endpoint, s.opts.AllowPrivateForTest); err != nil {
		return nil, err
	}

	body, err := s.fetchJSON(ctx, endpoint)
	if err != nil {
		return nil, err
	}

	var raw []ScrapedJob
	switch provider {
	case ProviderAshby:
		raw, err = parseAshbyJobs(body, spec)
	case ProviderGreenhouse:
		raw, err = parseGreenhouseJobs(body, spec)
	case ProviderLever:
		raw, err = parseLeverJobs(body, spec)
	case ProviderSmartRecruiters:
		raw, err = parseSmartRecruitersJobs(body, spec)
	case ProviderRemotive:
		raw, err = parseRemotiveJobs(body, spec)
	case ProviderJSONURL:
		raw, err = parseGenericJSONJobs(body, spec)
	default:
		return nil, fmt.Errorf("unsupported scraper provider %q", spec.Provider)
	}
	if err != nil {
		return nil, err
	}

	return filterAndEnrichJobs(raw, spec), nil
}

func (s *Scraper) resolveProviderEndpoint(provider, endpoint string) (string, error) {
	ep := strings.TrimSpace(endpoint)
	if ep == "" {
		return "", fmt.Errorf("source endpoint is required for provider %q", provider)
	}
	if strings.HasPrefix(strings.ToLower(ep), "http://") || strings.HasPrefix(strings.ToLower(ep), "https://") {
		return ep, nil
	}
	slug := url.PathEscape(strings.Trim(ep, "/"))
	switch provider {
	case ProviderAshby:
		return s.baseFor(provider, "https://api.ashbyhq.com") + "/posting-api/job-board/" + slug, nil
	case ProviderGreenhouse:
		return s.baseFor(provider, "https://boards-api.greenhouse.io") + "/v1/boards/" + slug + "/jobs?content=true", nil
	case ProviderLever:
		return s.baseFor(provider, "https://api.lever.co") + "/v0/postings/" + slug + "?mode=json", nil
	case ProviderSmartRecruiters:
		return s.baseFor(provider, "https://api.smartrecruiters.com") + "/v1/companies/" + slug + "/postings", nil
	case ProviderRemotive:
		return s.baseFor(provider, "https://remotive.com") + "/api/remote-jobs?search=" + url.QueryEscape(ep), nil
	default:
		return "", fmt.Errorf("provider %q requires a full http(s) URL, got %q", provider, ep)
	}
}

func (s *Scraper) baseFor(provider, fallback string) string {
	if s.opts.APIBaseOverrides != nil {
		if ov := strings.TrimRight(strings.TrimSpace(s.opts.APIBaseOverrides[provider]), "/"); ov != "" {
			return ov
		}
	}
	return fallback
}

func (s *Scraper) fetchJSON(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", s.opts.UserAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("scrape %s returned http %d", rawURL, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes))
}

func parseAshbyJobs(body []byte, spec SourceSpec) ([]ScrapedJob, error) {
	var payload struct {
		Jobs []struct {
			ID               string `json:"id"`
			Title            string `json:"title"`
			Department       string `json:"department"`
			Team             string `json:"team"`
			Location         string `json:"location"`
			EmploymentType   string `json:"employmentType"`
			IsRemote         bool   `json:"isRemote"`
			IsListed         *bool  `json:"isListed"`
			JobURL           string `json:"jobUrl"`
			DescriptionPlain string `json:"descriptionPlain"`
			DescriptionHTML  string `json:"descriptionHtml"`
			PublishedAt      string `json:"publishedAt"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("ashby decode: %w", err)
	}
	out := make([]ScrapedJob, 0, len(payload.Jobs))
	for _, item := range payload.Jobs {
		if item.IsListed != nil && !*item.IsListed {
			continue
		}
		desc := strings.TrimSpace(item.DescriptionPlain)
		if desc == "" {
			desc = stripHTML(item.DescriptionHTML)
		}
		loc := item.Location
		if item.IsRemote && !strings.Contains(strings.ToLower(loc), "remote") {
			loc = strings.TrimSpace(loc + " (Remote)")
		}
		out = append(out, ScrapedJob{
			ExternalID:  item.ID,
			Source:      spec.Name,
			Provider:    ProviderAshby,
			Title:       strings.TrimSpace(item.Title),
			Company:     fallbackCompany(spec.Name, item.Team),
			Location:    loc,
			URL:         strings.TrimSpace(item.JobURL),
			Description: desc,
			Tags:        compactStrings(item.Department, item.Team, item.EmploymentType),
			PublishedAt: parseFlexibleTime(item.PublishedAt),
		})
	}
	return out, nil
}

func parseGreenhouseJobs(body []byte, spec SourceSpec) ([]ScrapedJob, error) {
	var payload struct {
		Jobs []struct {
			ID          int64  `json:"id"`
			Title       string `json:"title"`
			AbsoluteURL string `json:"absolute_url"`
			UpdatedAt   string `json:"updated_at"`
			Content     string `json:"content"`
			Location    struct {
				Name string `json:"name"`
			} `json:"location"`
			Departments []struct {
				Name string `json:"name"`
			} `json:"departments"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("greenhouse decode: %w", err)
	}
	out := make([]ScrapedJob, 0, len(payload.Jobs))
	for _, item := range payload.Jobs {
		var tags []string
		for _, d := range item.Departments {
			tags = append(tags, d.Name)
		}
		out = append(out, ScrapedJob{
			ExternalID:  fmt.Sprintf("%d", item.ID),
			Source:      spec.Name,
			Provider:    ProviderGreenhouse,
			Title:       strings.TrimSpace(item.Title),
			Company:     spec.Name,
			Location:    strings.TrimSpace(item.Location.Name),
			URL:         strings.TrimSpace(item.AbsoluteURL),
			Description: stripHTML(item.Content),
			Tags:        compactStrings(tags...),
			PublishedAt: parseFlexibleTime(item.UpdatedAt),
		})
	}
	return out, nil
}

func parseLeverJobs(body []byte, spec SourceSpec) ([]ScrapedJob, error) {
	var items []struct {
		ID               string `json:"id"`
		Text             string `json:"text"`
		HostedURL        string `json:"hostedUrl"`
		DescriptionPlain string `json:"descriptionPlain"`
		Description      string `json:"description"`
		CreatedAt        int64  `json:"createdAt"`
		Categories       struct {
			Commitment string `json:"commitment"`
			Department string `json:"department"`
			Location   string `json:"location"`
			Team       string `json:"team"`
		} `json:"categories"`
		WorkplaceType string `json:"workplaceType"`
	}
	if err := json.Unmarshal(body, &items); err != nil {
		return nil, fmt.Errorf("lever decode: %w", err)
	}
	out := make([]ScrapedJob, 0, len(items))
	for _, item := range items {
		desc := strings.TrimSpace(item.DescriptionPlain)
		if desc == "" {
			desc = stripHTML(item.Description)
		}
		loc := item.Categories.Location
		if item.WorkplaceType != "" && !strings.Contains(strings.ToLower(loc), strings.ToLower(item.WorkplaceType)) {
			loc = strings.TrimSpace(loc + " (" + item.WorkplaceType + ")")
		}
		var pub time.Time
		if item.CreatedAt > 0 {
			pub = time.UnixMilli(item.CreatedAt).UTC()
		}
		out = append(out, ScrapedJob{
			ExternalID:  item.ID,
			Source:      spec.Name,
			Provider:    ProviderLever,
			Title:       strings.TrimSpace(item.Text),
			Company:     spec.Name,
			Location:    loc,
			URL:         strings.TrimSpace(item.HostedURL),
			Description: desc,
			Tags:        compactStrings(item.Categories.Department, item.Categories.Team, item.Categories.Commitment),
			PublishedAt: pub,
		})
	}
	return out, nil
}

func parseSmartRecruitersJobs(body []byte, spec SourceSpec) ([]ScrapedJob, error) {
	var payload struct {
		Content []struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Ref      string `json:"ref"`
			Released string `json:"releasedDate"`
			Company  struct {
				Name string `json:"name"`
			} `json:"company"`
			Location struct {
				City    string `json:"city"`
				Country string `json:"country"`
				Remote  bool   `json:"remote"`
			} `json:"location"`
			Department struct {
				Label string `json:"label"`
			} `json:"department"`
		} `json:"content"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("smartrecruiters decode: %w", err)
	}
	out := make([]ScrapedJob, 0, len(payload.Content))
	for _, item := range payload.Content {
		locParts := compactStrings(item.Location.City, strings.ToUpper(item.Location.Country))
		loc := strings.Join(locParts, ", ")
		if item.Location.Remote {
			loc = strings.TrimSpace(loc + " (Remote)")
		}
		jobURL := strings.TrimSpace(item.Ref)
		if !strings.HasPrefix(jobURL, "http") && spec.Endpoint != "" && !strings.HasPrefix(spec.Endpoint, "http") {
			jobURL = fmt.Sprintf("https://jobs.smartrecruiters.com/%s/%s", url.PathEscape(spec.Endpoint), url.PathEscape(item.ID))
		}
		out = append(out, ScrapedJob{
			ExternalID:  item.ID,
			Source:      spec.Name,
			Provider:    ProviderSmartRecruiters,
			Title:       strings.TrimSpace(item.Name),
			Company:     fallbackCompany(item.Company.Name, spec.Name),
			Location:    loc,
			Country:     strings.ToUpper(strings.TrimSpace(item.Location.Country)),
			URL:         jobURL,
			Tags:        compactStrings(item.Department.Label),
			PublishedAt: parseFlexibleTime(item.Released),
		})
	}
	return out, nil
}

func parseRemotiveJobs(body []byte, spec SourceSpec) ([]ScrapedJob, error) {
	var payload struct {
		Jobs []struct {
			ID          int64    `json:"id"`
			URL         string   `json:"url"`
			Title       string   `json:"title"`
			CompanyName string   `json:"company_name"`
			Category    string   `json:"category"`
			Tags        []string `json:"tags"`
			JobType     string   `json:"job_type"`
			PubDate     string   `json:"publication_date"`
			Location    string   `json:"candidate_required_location"`
			Salary      string   `json:"salary"`
			Description string   `json:"description"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("remotive decode: %w", err)
	}
	out := make([]ScrapedJob, 0, len(payload.Jobs))
	for _, item := range payload.Jobs {
		tags := append([]string{item.Category, item.JobType}, item.Tags...)
		out = append(out, ScrapedJob{
			ExternalID:  fmt.Sprintf("%d", item.ID),
			Source:      spec.Name,
			Provider:    ProviderRemotive,
			Title:       strings.TrimSpace(item.Title),
			Company:     fallbackCompany(item.CompanyName, spec.Name),
			Location:    strings.TrimSpace(item.Location),
			WorkMode:    "remote",
			URL:         strings.TrimSpace(item.URL),
			Salary:      strings.TrimSpace(item.Salary),
			Description: stripHTML(item.Description),
			Tags:        compactStrings(tags...),
			PublishedAt: parseFlexibleTime(item.PubDate),
		})
	}
	return out, nil
}

type genericJSONJob struct {
	ID          json.RawMessage `json:"id"`
	Title       string          `json:"title"`
	Company     string          `json:"company"`
	Location    string          `json:"location"`
	Country     string          `json:"country"`
	WorkMode    string          `json:"workMode"`
	Track       string          `json:"track"`
	URL         string          `json:"url"`
	Salary      string          `json:"salary"`
	Description string          `json:"description"`
	Tags        []string        `json:"tags"`
	PublishedAt string          `json:"publishedAt"`
}

func parseGenericJSONJobs(body []byte, spec SourceSpec) ([]ScrapedJob, error) {
	var rawItems []genericJSONJob
	if err := json.Unmarshal(body, &rawItems); err != nil {
		var wrapped struct {
			Jobs  []genericJSONJob `json:"jobs"`
			Items []genericJSONJob `json:"items"`
		}
		if err2 := json.Unmarshal(body, &wrapped); err2 != nil {
			return nil, fmt.Errorf("json_url decode: %w", err)
		}
		rawItems = wrapped.Jobs
		if len(rawItems) == 0 {
			rawItems = wrapped.Items
		}
	}
	out := make([]ScrapedJob, 0, len(rawItems))
	for _, item := range rawItems {
		id := strings.Trim(string(item.ID), `" `)
		out = append(out, ScrapedJob{
			ExternalID:  id,
			Source:      spec.Name,
			Provider:    ProviderJSONURL,
			Title:       strings.TrimSpace(item.Title),
			Company:     fallbackCompany(item.Company, spec.Name),
			Location:    strings.TrimSpace(item.Location),
			Country:     strings.TrimSpace(item.Country),
			WorkMode:    strings.TrimSpace(item.WorkMode),
			Track:       strings.TrimSpace(item.Track),
			URL:         strings.TrimSpace(item.URL),
			Salary:      strings.TrimSpace(item.Salary),
			Description: stripHTML(item.Description),
			Tags:        compactStrings(item.Tags...),
			PublishedAt: parseFlexibleTime(item.PublishedAt),
		})
	}
	return out, nil
}

func filterAndEnrichJobs(jobs []ScrapedJob, spec SourceSpec) []ScrapedJob {
	keywords := make([]string, 0, len(spec.Keywords))
	for _, kw := range spec.Keywords {
		if k := strings.ToLower(strings.TrimSpace(kw)); k != "" {
			keywords = append(keywords, k)
		}
	}

	out := make([]ScrapedJob, 0, len(jobs))
	for _, job := range jobs {
		if job.Title == "" || job.URL == "" {
			continue
		}
		if job.Country == "" {
			job.Country = inferCountry(job.Location, spec.DefaultCountry)
		}
		if job.WorkMode == "" {
			job.WorkMode = inferWorkMode(job.Location, job.Description)
		}
		if job.Track == "" {
			job.Track = inferTrack(job.Title, job.Description, job.Tags)
		}
		if len(keywords) > 0 && !matchesAnyKeyword(job, keywords) {
			continue
		}
		out = append(out, job)
		if spec.MaxItems > 0 && len(out) >= spec.MaxItems {
			break
		}
	}
	return out
}

func matchesAnyKeyword(job ScrapedJob, lowerKeywords []string) bool {
	haystack := strings.ToLower(strings.Join([]string{
		job.Title, job.Company, job.Location, job.Description, strings.Join(job.Tags, " "),
	}, " "))
	for _, kw := range lowerKeywords {
		if strings.Contains(haystack, kw) {
			return true
		}
	}
	return false
}

// inferCountry maps common location hints to ISO country codes.
func inferCountry(location, fallback string) string {
	l := strings.ToLower(location)
	switch {
	case strings.Contains(l, "new zealand") || strings.Contains(l, "auckland") ||
		strings.Contains(l, "wellington") || strings.Contains(l, "christchurch") ||
		strings.Contains(l, ", nz") || strings.HasSuffix(l, " nz"):
		return "NZ"
	case strings.Contains(l, "australia") || strings.Contains(l, "sydney") || strings.Contains(l, "melbourne"):
		return "AU"
	case strings.Contains(l, "singapore"):
		return "SG"
	case strings.Contains(l, "vietnam") || strings.Contains(l, "ho chi minh") || strings.Contains(l, "hanoi"):
		return "VN"
	case strings.Contains(l, "united states") || strings.Contains(l, "usa") || strings.Contains(l, "san francisco") || strings.Contains(l, "new york"):
		return "US"
	case strings.Contains(l, "united kingdom") || strings.Contains(l, "london") || strings.Contains(l, ", uk"):
		return "UK"
	case strings.TrimSpace(fallback) != "":
		return strings.ToUpper(strings.TrimSpace(fallback))
	default:
		return "GLOBAL"
	}
}

func inferWorkMode(location, description string) string {
	text := strings.ToLower(location + " " + description)
	switch {
	case strings.Contains(text, "hybrid"):
		return "hybrid"
	case strings.Contains(text, "remote") || strings.Contains(text, "wfh") || strings.Contains(text, "work from home"):
		return "remote"
	case strings.Contains(text, "on-site") || strings.Contains(text, "onsite") || strings.Contains(text, "in office"):
		return "onsite"
	default:
		return "unknown"
	}
}

func inferTrack(title, description string, tags []string) string {
	text := strings.ToLower(title + " " + strings.Join(tags, " ") + " " + description)
	switch {
	case strings.Contains(text, "agentic") || strings.Contains(text, "llm") ||
		strings.Contains(text, "machine learning") || strings.Contains(text, "ai ") ||
		strings.Contains(text, " ai"):
		return "ai"
	case strings.Contains(text, "full stack") || strings.Contains(text, "full-stack") || strings.Contains(text, "fullstack"):
		return "fullstack"
	case strings.Contains(text, "devops") || strings.Contains(text, "sre") ||
		strings.Contains(text, "platform engineer") || strings.Contains(text, "kubernetes"):
		return "platform"
	case strings.Contains(text, "frontend") || strings.Contains(text, "front-end") ||
		strings.Contains(text, "angular") || strings.Contains(text, "react"):
		return "frontend"
	case strings.Contains(text, "backend") || strings.Contains(text, "golang") ||
		strings.Contains(text, "spring boot") || strings.Contains(text, "distributed"):
		return "backend"
	default:
		return "other"
	}
}

func stripHTML(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	cleaned := scriptStyleRe.ReplaceAllString(raw, " ")
	cleaned = htmlTagRe.ReplaceAllString(cleaned, " ")
	cleaned = html.UnescapeString(cleaned)
	return strings.TrimSpace(multiSpaceRe.ReplaceAllString(cleaned, " "))
}

func compactStrings(values ...string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, v := range values {
		t := strings.TrimSpace(v)
		if t == "" {
			continue
		}
		key := strings.ToLower(t)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, t)
	}
	return out
}

func fallbackCompany(primary, secondary string) string {
	if s := strings.TrimSpace(primary); s != "" {
		return s
	}
	return strings.TrimSpace(secondary)
}

func parseFlexibleTime(raw string) time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if ts, err := time.Parse(layout, s); err == nil {
			return ts.UTC()
		}
	}
	return time.Time{}
}
