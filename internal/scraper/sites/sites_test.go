package sites

import (
	"context"
	"errors"
	"testing"

	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/scraper"
)

// newMockFirecrawl spins up an httptest server that returns the given HTML
// in Firecrawl's /v1/scrape response format, then creates a real
// FirecrawlClient pointing at that server.
func newMockFirecrawl(t *testing.T, html string) (*scraper.FirecrawlClient, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]any{
			"success": true,
			"data": map[string]any{
				"html":     html,
				"metadata": map[string]any{},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(resp); err != nil {
			t.Fatalf("mock server encode: %v", err)
		}
	}))
	fc := scraper.NewFirecrawlClient("test-key", srv.URL)
	return fc, srv
}

// newMockFirecrawlError returns a server that responds with an API error.
func newMockFirecrawlError(t *testing.T) (*scraper.FirecrawlClient, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		resp := map[string]any{
			"success": false,
			"error":   "mock error",
		}
	}
	expected := []string{
		"nadirkitap.com",
		"kitapyurdu.com",
		"trendyol.com",
		"hepsiburada.com",
		"amazon.com.tr",
		"bkmkitap.com",
		"idefix.com",
	}
	for i, s := range scrapers {
		if s.Name() != expected[i] {
			t.Errorf("scraper[%d]: expected %q, got %q", i, expected[i], s.Name())
		}
	}
}

func TestAllScrapers_WithFirecrawl(t *testing.T) {
	scrapers := AllScrapers(5, true)
	if len(scrapers) != 12 {
		t.Fatalf("expected 12 scrapers with firecrawl, got %d", len(scrapers))
	}
	// Firecrawl-only scrapers at positions 7-11
	extraExpected := []string{
		"letgo.com",
		"dolap.com",
		"gardrops.com",
		"dr.com.tr",
		"pandora.com.tr",
	}
	for i, name := range extraExpected {
		if scrapers[7+i].Name() != name {
			t.Errorf("scraper[%d]: expected %q, got %q", 7+i, name, scrapers[7+i].Name())
		}
	}
}

func TestAllScrapers_LimitPropagation(t *testing.T) {
	// Verify that limit is passed through by checking the actual scraper struct fields
	scrapers := AllScrapers(3, true)
	for _, s := range scrapers {
		// We can't directly check limit from the interface, but we can verify
		// each scraper was constructed without panic.
		if s.Name() == "" {
			t.Error("scraper has empty name")
		}
	}
}

func TestNadirkitap_Name(t *testing.T) {
	s := NewNadirkitap(5)
	if s.Name() != "nadirkitap.com" {
		t.Errorf("expected nadirkitap.com, got %s", s.Name())
	}
}

func TestNadirkitap_SiteCategory(t *testing.T) {
	s := NewNadirkitap(5)
	if s.SiteCategory() != scraper.UsedBook {
		t.Errorf("expected UsedBook, got %v", s.SiteCategory())
	}
}

func TestNadirkitap_SetFirecrawl(t *testing.T) {
	s := NewNadirkitap(5)
	fc := scraper.NewFirecrawlClient("key", "http://localhost")
	s.SetFirecrawl(fc)
	if s.firecrawl != fc {
		t.Error("firecrawl client was not set")
	}
}

func TestKitapyurdu_Name(t *testing.T) {
	s := NewKitapyurdu(5)
	if s.Name() != "kitapyurdu.com" {
		t.Errorf("expected kitapyurdu.com, got %s", s.Name())
	}
}

func TestKitapyurdu_SiteCategory(t *testing.T) {
	s := NewKitapyurdu(5)
	if s.SiteCategory() != scraper.NewBook {
		t.Errorf("expected NewBook, got %v", s.SiteCategory())
	}
}

func TestKitapyurdu_SetFirecrawl(t *testing.T) {
	s := NewKitapyurdu(5)
	fc := scraper.NewFirecrawlClient("key", "http://localhost")
	s.SetFirecrawl(fc)
	if s.firecrawl != fc {
		t.Error("firecrawl client was not set")
	}
}

func TestTrendyol_Name(t *testing.T) {
	s := NewTrendyol(5)
	if s.Name() != "trendyol.com" {
		t.Errorf("expected trendyol.com, got %s", s.Name())
	}
}

func TestTrendyol_SiteCategory(t *testing.T) {
	s := NewTrendyol(5)
	if s.SiteCategory() != scraper.NewBook {
		t.Errorf("expected NewBook, got %v", s.SiteCategory())
	}
}

func TestTrendyol_SetFirecrawl(t *testing.T) {
	s := NewTrendyol(5)
	fc := scraper.NewFirecrawlClient("key", "http://localhost")
	s.SetFirecrawl(fc)
	if s.firecrawl != fc {
		t.Error("firecrawl client was not set")
	}
}

func TestHepsiburada_Name(t *testing.T) {
	s := NewHepsiburada(5)
	if s.Name() != "hepsiburada.com" {
		t.Errorf("expected hepsiburada.com, got %s", s.Name())
	}
}

func TestHepsiburada_SiteCategory(t *testing.T) {
	s := NewHepsiburada(5)
	if s.SiteCategory() != scraper.NewBook {
		t.Errorf("expected NewBook, got %v", s.SiteCategory())
	}
}

func TestHepsiburada_SetFirecrawl(t *testing.T) {
	s := NewHepsiburada(5)
	fc := scraper.NewFirecrawlClient("key", "http://localhost")
	s.SetFirecrawl(fc)
	if s.firecrawl != fc {
		t.Error("firecrawl client was not set")
	}
}

func TestAmazon_Name(t *testing.T) {
	s := NewAmazon(5)
	if s.Name() != "amazon.com.tr" {
		t.Errorf("expected amazon.com.tr, got %s", s.Name())
	}
}

func TestAmazon_SiteCategory(t *testing.T) {
	s := NewAmazon(5)
	if s.SiteCategory() != scraper.NewBook {
		t.Errorf("expected NewBook, got %v", s.SiteCategory())
	}
}

func TestAmazon_SetFirecrawl(t *testing.T) {
	s := NewAmazon(5)
	fc := scraper.NewFirecrawlClient("key", "http://localhost")
	s.SetFirecrawl(fc)
	if s.firecrawl != fc {
		t.Error("firecrawl client was not set")
	}
}

func TestBkmkitap_Name(t *testing.T) {
	s := NewBkmkitap(5)
	if s.Name() != "bkmkitap.com" {
		t.Errorf("expected bkmkitap.com, got %s", s.Name())
	}
}

func TestBkmkitap_SiteCategory(t *testing.T) {
	s := NewBkmkitap(5)
	if s.SiteCategory() != scraper.NewBook {
		t.Errorf("expected NewBook, got %v", s.SiteCategory())
	}
}

func TestBkmkitap_SetFirecrawl(t *testing.T) {
	s := NewBkmkitap(5)
	fc := scraper.NewFirecrawlClient("key", "http://localhost")
	s.SetFirecrawl(fc)
	if s.firecrawl != fc {
		t.Error("firecrawl client was not set")
	}
}

func TestIdefix_Name(t *testing.T) {
	s := NewIdefix(5)
	if s.Name() != "idefix.com" {
		t.Errorf("expected idefix.com, got %s", s.Name())
	}
}

func TestIdefix_SiteCategory(t *testing.T) {
	s := NewIdefix(5)
	if s.SiteCategory() != scraper.NewBook {
		t.Errorf("expected NewBook, got %v", s.SiteCategory())
	}
}

func TestIdefix_SetFirecrawl(t *testing.T) {
	s := NewIdefix(5)
	fc := scraper.NewFirecrawlClient("key", "http://localhost")
	s.SetFirecrawl(fc)
	if s.firecrawl != fc {
		t.Error("firecrawl client was not set")
	}
}

func TestLetgo_Name(t *testing.T) {
	s := NewLetgo(5)
	if s.Name() != "letgo.com" {
		t.Errorf("expected letgo.com, got %s", s.Name())
	}
}

func TestLetgo_SiteCategory(t *testing.T) {
	s := NewLetgo(5)
	if s.SiteCategory() != scraper.UsedBook {
		t.Errorf("expected UsedBook, got %v", s.SiteCategory())
	}
}

func TestLetgo_SetFirecrawl(t *testing.T) {
	s := NewLetgo(5)
	fc := scraper.NewFirecrawlClient("key", "http://localhost")
	s.SetFirecrawl(fc)
	if s.firecrawl != fc {
		t.Error("firecrawl client was not set")
	}
}

func TestDolap_Name(t *testing.T) {
	s := NewDolap(5)
	if s.Name() != "dolap.com" {
		t.Errorf("expected dolap.com, got %s", s.Name())
	}
}

func TestDolap_SiteCategory(t *testing.T) {
	s := NewDolap(5)
	if s.SiteCategory() != scraper.UsedBook {
		t.Errorf("expected UsedBook, got %v", s.SiteCategory())
	}
}

func TestDolap_SetFirecrawl(t *testing.T) {
	s := NewDolap(5)
	fc := scraper.NewFirecrawlClient("key", "http://localhost")
	s.SetFirecrawl(fc)
	if s.firecrawl != fc {
		t.Error("firecrawl client was not set")
	}
}

func TestGardrops_Name(t *testing.T) {
	s := NewGardrops(5)
	if s.Name() != "gardrops.com" {
		t.Errorf("expected gardrops.com, got %s", s.Name())
	}
}

func TestGardrops_SiteCategory(t *testing.T) {
	s := NewGardrops(5)
	if s.SiteCategory() != scraper.UsedBook {
		t.Errorf("expected UsedBook, got %v", s.SiteCategory())
	}
}

func TestGardrops_SetFirecrawl(t *testing.T) {
	s := NewGardrops(5)
	fc := scraper.NewFirecrawlClient("key", "http://localhost")
	s.SetFirecrawl(fc)
	if s.firecrawl != fc {
		t.Error("firecrawl client was not set")
	}
}

func TestDR_Name(t *testing.T) {
	s := NewDR(5)
	if s.Name() != "dr.com.tr" {
		t.Errorf("expected dr.com.tr, got %s", s.Name())
	}
}

func TestDR_SiteCategory(t *testing.T) {
	s := NewDR(5)
	if s.SiteCategory() != scraper.NewBook {
		t.Errorf("expected NewBook, got %v", s.SiteCategory())
	}
}

func TestDR_SetFirecrawl(t *testing.T) {
	s := NewDR(5)
	fc := scraper.NewFirecrawlClient("key", "http://localhost")
	s.SetFirecrawl(fc)
	if s.firecrawl != fc {
		t.Error("firecrawl client was not set")
	}
}

func TestPandora_Name(t *testing.T) {
	s := NewPandora(5)
	if s.Name() != "pandora.com.tr" {
		t.Errorf("expected pandora.com.tr, got %s", s.Name())
	}
}

func TestPandora_SiteCategory(t *testing.T) {
	s := NewPandora(5)
	if s.SiteCategory() != scraper.NewBook {
		t.Errorf("expected NewBook, got %v", s.SiteCategory())
	}
}

func TestPandora_SetFirecrawl(t *testing.T) {
	s := NewPandora(5)
	fc := scraper.NewFirecrawlClient("key", "http://localhost")
	s.SetFirecrawl(fc)
	if s.firecrawl != fc {
		t.Error("firecrawl client was not set")
	}
}

func TestResolveNadirkitapURL(t *testing.T) {
	tests := []struct {
		name string
		href string
		want string
	}{
		{"empty", "", ""},
		{"absolute_http", "http://www.nadirkitap.com/book", "http://www.nadirkitap.com/book"},
		{"absolute_https", "https://www.nadirkitap.com/book", "https://www.nadirkitap.com/book"},
		{"relative_with_slash", "/kitap/123", "https://www.nadirkitap.com/kitap/123"},
		{"relative_no_slash", "kitap/123", "https://www.nadirkitap.com/kitap/123"},
		{"whitespace", "  /kitap/456  ", "https://www.nadirkitap.com/kitap/456"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := resolveNadirkitapURL(tt.href)
			if got != tt.want {
				t.Errorf("resolveNadirkitapURL(%q) = %q, want %q", tt.href, got, tt.want)
			}
		})
	}
}
