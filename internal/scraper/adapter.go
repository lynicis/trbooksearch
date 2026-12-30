package scraper

import (
	"context"

	"github.com/lynicis/trbooksearch/internal/offer"
)

// Adapter extracts observations. Only the router opens network connections.
type Adapter interface {
	Source() Source
	Find(context.Context, offer.Query, FetchFunc) (offer.Batch, error)
}

type FetchFunc func(context.Context, Request) (Page, error)

type Request struct {
	Source   Source
	URL      string
	Render   bool
	WaitFor  string
	proxyURL string
}

type Page struct {
	HTML, FinalURL, Method string
	BrowserMissing         bool
}

type FetchError struct {
	Outcome   Outcome
	Retryable bool
	Err       error
}

// Underlying transport errors may contain credentials or whole request URLs.
func (e *FetchError) Error() string { return string(e.Outcome) }
func (e *FetchError) Unwrap() error { return e.Err }
