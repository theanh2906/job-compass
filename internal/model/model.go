package model

import (
	"net/url"
	"strings"
)

const (
	StatusSaved     = "saved"
	StatusShortlist = "shortlist"
	StatusApplied   = "applied"
	StatusInterview = "interview"
	StatusOffer     = "offer"
	StatusRejected  = "rejected"
	StatusArchived  = "archived"
)

const (
	WorkModeRemote  = "remote"
	WorkModeHybrid  = "hybrid"
	WorkModeOnsite  = "onsite"
	WorkModeUnknown = "unknown"
)

const (
	TrackFullstack = "fullstack"
	TrackBackend   = "backend"
	TrackAI        = "ai"
	TrackFrontend  = "frontend"
	TrackPlatform  = "platform"
	TrackOther     = "other"
)

const (
	HealthOpen       = "open"
	HealthClosed     = "closed"
	HealthUnverified = "unverified"
	HealthUnknown    = "unknown"
)

const (
	KitKindCV          = "cv"
	KitKindCoverLetter = "cover_letter"
	KitKindScreeningQA = "screening_qa"
)

const (
	ProviderAshby           = "ashby"
	ProviderGreenhouse      = "greenhouse"
	ProviderLever           = "lever"
	ProviderSmartRecruiters = "smartrecruiters"
	ProviderRemotive        = "remotive"
	ProviderJSONURL         = "json_url"
)

type Job struct {
	ID             string   `json:"id"`
	Source         string   `json:"source"`
	Title          string   `json:"title"`
	Company        string   `json:"company"`
	Country        string   `json:"country"`
	Location       string   `json:"location"`
	WorkMode       string   `json:"workMode"`
	Track          string   `json:"track"`
	URL            string   `json:"url"`
	Salary         string   `json:"salary"`
	Currency       string   `json:"currency"`
	VisaSignal     string   `json:"visaSignal"`
	MatchScore     int      `json:"matchScore"`
	StackMatched   []string `json:"stackMatched"`
	WhyFit         string   `json:"whyFit"`
	Status         string   `json:"status"`
	Notes          string   `json:"notes"`
	HealthStatus   string   `json:"healthStatus"`
	HealthHTTPCode int      `json:"healthHttpCode"`
	HealthDetail   string   `json:"healthDetail"`
	LastCheckedAt  string   `json:"lastCheckedAt"`
	VerifiedDate   string   `json:"verifiedDate"`
	IsNew          bool     `json:"isNew"`
	AppliedAt      string   `json:"appliedAt"`
	CreatedAt      string   `json:"createdAt"`
	UpdatedAt      string   `json:"updatedAt"`
}

type ApplicationAsset struct {
	ID        string   `json:"id"`
	Kind      string   `json:"kind"`
	Market    string   `json:"market"`
	Track     string   `json:"track"`
	Title     string   `json:"title"`
	Subtitle  string   `json:"subtitle"`
	Content   string   `json:"content"`
	Tags      []string `json:"tags"`
	IsPinned  bool     `json:"isPinned"`
	CreatedAt string   `json:"createdAt"`
	UpdatedAt string   `json:"updatedAt"`
}

type ScraperSource struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Provider       string   `json:"provider"`
	BoardToken     string   `json:"boardToken"`
	Country        string   `json:"country"`
	DefaultTrack   string   `json:"defaultTrack"`
	DefaultVisa    string   `json:"defaultVisa"`
	Keywords       []string `json:"keywords"`
	Enabled        bool     `json:"enabled"`
	LastRunAt      string   `json:"lastRunAt"`
	LastStatus     string   `json:"lastStatus"`
	LastAddedCount int      `json:"lastAddedCount"`
	CreatedAt      string   `json:"createdAt"`
	UpdatedAt      string   `json:"updatedAt"`
}

type User struct {
	ID           string `json:"id"`
	Email        string `json:"email"`
	PasswordHash string `json:"-"`
	Role         string `json:"role"`
	CreatedAt    string `json:"createdAt"`
	UpdatedAt    string `json:"updatedAt"`
}

type JobFilter struct {
	Q        string
	Country  string
	WorkMode string
	Track    string
	Visa     string
	Status   string
	Health   string
	MinScore int
	Source   string
	Sort     string
	Limit    int
	Offset   int
}

type JobStats struct {
	Total     int            `json:"total"`
	ByStatus  map[string]int `json:"byStatus"`
	ByCountry map[string]int `json:"byCountry"`
	ByHealth  map[string]int `json:"byHealth"`
	AvgScore  float64        `json:"avgScore"`
}

type UpsertJobsResult struct {
	Inserted int   `json:"inserted"`
	Updated  int   `json:"updated"`
	Skipped  int   `json:"skipped"`
	Total    int   `json:"total"`
	Jobs     []Job `json:"jobs"`
}

type ExportBundle struct {
	ExportedAt string             `json:"exportedAt"`
	Jobs       []Job              `json:"jobs"`
	Kits       []ApplicationAsset `json:"kits"`
	Sources    []ScraperSource    `json:"sources"`
}

var validStatuses = map[string]string{
	"saved":     StatusSaved,
	"to apply":  StatusSaved,
	"to_apply":  StatusSaved,
	"shortlist": StatusShortlist,
	"applied":   StatusApplied,
	"interview": StatusInterview,
	"offer":     StatusOffer,
	"rejected":  StatusRejected,
	"archived":  StatusArchived,
	"skipped":   StatusArchived,
}

var validWorkModes = map[string]string{
	"remote":  WorkModeRemote,
	"hybrid":  WorkModeHybrid,
	"onsite":  WorkModeOnsite,
	"on-site": WorkModeOnsite,
	"unknown": WorkModeUnknown,
}

var validTracks = map[string]string{
	"fullstack":  TrackFullstack,
	"full-stack": TrackFullstack,
	"full_stack": TrackFullstack,
	"backend":    TrackBackend,
	"ai":         TrackAI,
	"frontend":   TrackFrontend,
	"front-end":  TrackFrontend,
	"platform":   TrackPlatform,
	"other":      TrackOther,
}

var validHealth = map[string]string{
	"open":       HealthOpen,
	"closed":     HealthClosed,
	"unverified": HealthUnverified,
	"unknown":    HealthUnknown,
}

var validKitKinds = map[string]string{
	"cv":            KitKindCV,
	"cover_letter":  KitKindCoverLetter,
	"cover-letter":  KitKindCoverLetter,
	"screening_qa":  KitKindScreeningQA,
	"screening-qa":  KitKindScreeningQA,
	"screening":     KitKindScreeningQA,
}

var validProviders = map[string]string{
	"ashby":           ProviderAshby,
	"greenhouse":      ProviderGreenhouse,
	"lever":           ProviderLever,
	"smartrecruiters": ProviderSmartRecruiters,
	"remotive":        ProviderRemotive,
	"json_url":        ProviderJSONURL,
}

func NormalizeStatus(raw string) (string, bool) {
	v, ok := validStatuses[strings.ToLower(strings.TrimSpace(raw))]
	return v, ok
}

func NormalizeWorkMode(raw string) (string, bool) {
	v, ok := validWorkModes[strings.ToLower(strings.TrimSpace(raw))]
	return v, ok
}

func NormalizeTrack(raw string) (string, bool) {
	v, ok := validTracks[strings.ToLower(strings.TrimSpace(raw))]
	return v, ok
}

func NormalizeHealthStatus(raw string) (string, bool) {
	v, ok := validHealth[strings.ToLower(strings.TrimSpace(raw))]
	return v, ok
}

func NormalizeKitKind(raw string) (string, bool) {
	v, ok := validKitKinds[strings.ToLower(strings.TrimSpace(raw))]
	return v, ok
}

func NormalizeProvider(raw string) (string, bool) {
	v, ok := validProviders[strings.ToLower(strings.TrimSpace(raw))]
	return v, ok
}

func NormalizeCountry(raw string) string {
	return strings.ToUpper(strings.TrimSpace(raw))
}

func ClampScore(score int) int {
	if score < 0 {
		return 0
	}
	if score > 10 {
		return 10
	}
	return score
}

// InferWorkMode inspects location and title text, prioritizing hybrid before remote/onsite.
func InferWorkMode(location, title string) string {
	combined := strings.ToLower(strings.TrimSpace(location + " " + title))
	if combined == "" {
		return WorkModeUnknown
	}
	if strings.Contains(combined, "hybrid") {
		return WorkModeHybrid
	}
	if strings.Contains(combined, "remote") || strings.Contains(combined, "wfh") || strings.Contains(combined, "work from home") {
		return WorkModeRemote
	}
	if strings.Contains(combined, "onsite") || strings.Contains(combined, "on-site") || strings.Contains(combined, "in-office") || strings.Contains(combined, "in office") {
		return WorkModeOnsite
	}
	return WorkModeUnknown
}

// CanonicalizeURL normalizes scheme/host, removes tracking params, and strips trailing slashes.
func CanonicalizeURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return strings.TrimRight(strings.ToLower(trimmed), "/")
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	u.Fragment = ""
	if (u.Scheme == "http" && strings.HasSuffix(u.Host, ":80")) || (u.Scheme == "https" && strings.HasSuffix(u.Host, ":443")) {
		if idx := strings.LastIndex(u.Host, ":"); idx > 0 {
			u.Host = u.Host[:idx]
		}
	}
	if u.Path != "/" {
		u.Path = strings.TrimRight(u.Path, "/")
	}
	q := u.Query()
	for k := range q {
		lk := strings.ToLower(k)
		if strings.HasPrefix(lk, "utm_") || lk == "fbclid" || lk == "gclid" || lk == "ref" {
			q.Del(k)
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}
