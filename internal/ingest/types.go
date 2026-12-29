package ingest

import "time"

const (
	// LinkStatusOpen indicates an active, accepting job posting.
	LinkStatusOpen = "OPEN"
	// LinkStatusClosed indicates a closed, removed, or unlisted job posting.
	LinkStatusClosed = "CLOSED"
	// LinkStatusUnknown indicates verification failed or was inconclusive.
	LinkStatusUnknown = "UNKNOWN"
)

const (
	ProviderAshby           = "ashby"
	ProviderGreenhouse      = "greenhouse"
	ProviderLever           = "lever"
	ProviderSmartRecruiters = "smartrecruiters"
	ProviderRemotive        = "remotive"
	ProviderJSONURL         = "json_url"
	ProviderWorkable        = "workable"
	ProviderZeil            = "zeil"
	ProviderGeneric         = "generic"
)

const (
	defaultRequestTimeout = 12 * time.Second
	defaultScraperTimeout = 20 * time.Second
	maxBatchConcurrency   = 4
	maxResponseBodyBytes  = 2 << 20  // 2 MiB safety cap per HTML fetch
	maxScraperBodyBytes   = 16 << 20 // 16 MiB cap for large ATS boards
)

// CheckResult captures the outcome of verifying a single job posting URL.
type CheckResult struct {
	URL        string    `json:"url"`
	FinalURL   string    `json:"finalUrl,omitempty"`
	Status     string    `json:"status"`
	HTTPStatus int       `json:"httpStatus,omitempty"`
	Provider   string    `json:"provider"`
	Reason     string    `json:"reason,omitempty"`
	CheckedAt  time.Time `json:"checkedAt"`
	Error      string    `json:"error,omitempty"`
}

// ScrapedJob is a normalized job record produced by an ATS or feed scraper.
type ScrapedJob struct {
	ExternalID  string    `json:"externalId"`
	Source      string    `json:"source"`
	Provider    string    `json:"provider"`
	Title       string    `json:"title"`
	Company     string    `json:"company"`
	Location    string    `json:"location"`
	Country     string    `json:"country"`
	WorkMode    string    `json:"workMode"`
	Track       string    `json:"track"`
	URL         string    `json:"url"`
	Salary      string    `json:"salary,omitempty"`
	Description string    `json:"description,omitempty"`
	Tags        []string  `json:"tags,omitempty"`
	PublishedAt time.Time `json:"publishedAt,omitempty"`
}

// SourceSpec configures a remote ATS or JSON job source to scrape.
type SourceSpec struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Provider       string   `json:"provider"`
	Endpoint       string   `json:"endpoint"`
	Keywords       []string `json:"keywords,omitempty"`
	DefaultCountry string   `json:"defaultCountry,omitempty"`
	MaxItems       int      `json:"maxItems,omitempty"`
}

// CheckerOptions tunes HTTP timeouts, SSRF rules, and ATS endpoints.
type CheckerOptions struct {
	Timeout             time.Duration
	MaxConcurrency      int
	UserAgent           string
	AllowPrivateForTest bool
	APIBaseOverrides    map[string]string
}
