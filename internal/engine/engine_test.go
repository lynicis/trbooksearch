package engine

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lynicis/trbooksearch/internal/cache"
	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/scraper"
)

func optsNoFilter(query string, searchType scraper.SearchType) SearchOptions {
	return SearchOptions{
		Query:        query,
		SearchType:   searchType,
		MinRelevance: 0, // disable filtering for legacy tests
	}
}

type mockScraper struct {
	name     string
	category scraper.Category
	results  []scraper.BookResult
	err      error
	delay    time.Duration
	fc       *scraper.FirecrawlClient
}

func (m *mockScraper) Name() string                                 { return m.name }
func (m *mockScraper) SiteCategory() scraper.Category               { return m.category }
func (m *mockScraper) SetFirecrawl(client *scraper.FirecrawlClient) { m.fc = client }
func (m *mockScraper) Search(_ context.Context, _ string, _ scraper.SearchType) ([]scraper.BookResult, error) {
	if m.delay > 0 {
		time.Sleep(m.delay)
	}
	return m.results, m.err
}

func TestNewEngine(t *testing.T) {
	s1 := &mockScraper{name: "site-a"}
	s2 := &mockScraper{name: "site-b"}

	e := NewEngine(nil, s1, s2)
	if e == nil {
		t.Fatal("expected non-nil engine")
	}
	if len(e.scrapers) != 2 {
		t.Fatalf("expected 2 scrapers, got %d", len(e.scrapers))
	}
	if e.scrapers[0].Name() != "site-a" {
		t.Errorf("expected first scraper name %q, got %q", "site-a", e.scrapers[0].Name())
	}
	if e.scrapers[1].Name() != "site-b" {
		t.Errorf("expected second scraper name %q, got %q", "site-b", e.scrapers[1].Name())
	}
	if e.firecrawl != nil {
		t.Error("expected nil firecrawl")
	}
}

func TestNewEngine_WithFirecrawl(t *testing.T) {
	fc := scraper.NewFirecrawlClient("key", "http://localhost")
	e := NewEngine(fc)
	if e.firecrawl == nil {
		t.Fatal("expected non-nil firecrawl")
	}
	if len(e.scrapers) != 0 {
		t.Fatalf("expected 0 scrapers, got %d", len(e.scrapers))
	}
}
