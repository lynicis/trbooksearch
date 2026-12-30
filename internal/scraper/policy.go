package scraper

import "time"

// Support is the evidence-backed assessment of a source, not a search outcome.
type Support string

const (
	Supported    Support = "supported"
	Partial      Support = "partial"
	Experimental Support = "experimental"
	Restricted   Support = "restricted"
	Unavailable  Support = "unavailable"
	Inactive     Support = "inactive"
)

// Outcome describes a single search or retrieval attempt.
type Outcome string

const (
	Offers         Outcome = "offers"
	ConfirmedEmpty Outcome = "confirmed-empty"
	NoMatch        Outcome = "no-match"
	Timeout        Outcome = "timeout"
	Denied         Outcome = "denied"
	RateLimited    Outcome = "rate-limited"
	LayoutChanged  Outcome = "layout-changed"
	Unverifiable   Outcome = "unverifiable"
	MissingConfig  Outcome = "missing-config"
	Failed         Outcome = "failed"
)

// Source records a platform assessment and the allowed retrieval capabilities.
type Source struct {
	Domain, Name, Evidence, Category string
	Support                          Support
	CheckedAt                        time.Time
	Hosts                            []string
	Permitted, Implemented           bool
	HTTP, Render, Cloud              bool
	MaxConcurrent                    int
}

// Eligible reports whether the application enables this source for reader searches.
func (s Source) Eligible() bool {
	if !s.Permitted || !s.Implemented {
		return false
	}
	switch s.Support {
	case Supported, Partial, Experimental:
		return true
	default:
		return false
	}
}
