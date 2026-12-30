package sites_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/scraper"
	"github.com/lynicis/trbooksearch/internal/scraper/sites"
)

func TestSourceEligibility(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                   string
		support                scraper.Support
		permitted, implemented bool
		ordinary, explicit     bool
	}{
		{name: "supported", support: scraper.Supported, permitted: true, implemented: true, ordinary: true, explicit: true},
		{name: "partial", support: scraper.Partial, permitted: true, implemented: true, ordinary: true, explicit: true},
		{name: "experimental", support: scraper.Experimental, permitted: true, implemented: true, explicit: true},
		{name: "restricted", support: scraper.Restricted, permitted: true, implemented: true},
		{name: "unavailable", support: scraper.Unavailable, permitted: true, implemented: true},
		{name: "inactive", support: scraper.Inactive, permitted: true, implemented: true},
		{name: "unknown", support: "unknown", permitted: true, implemented: true},
		{name: "without permission", support: scraper.Supported, implemented: true},
		{name: "without adapter", support: scraper.Partial, permitted: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := scraper.Source{
				Support: tc.support, Permitted: tc.permitted, Implemented: tc.implemented,
				HTTP: true, Cloud: true, Hosts: []string{"store.example"},
			}
			if got := s.Eligible(false); got != tc.ordinary {
				t.Errorf("default eligibility = %t, want %t", got, tc.ordinary)
			}
			if got := s.Eligible(true); got != tc.explicit {
				t.Errorf("explicit eligibility = %t, want %t", got, tc.explicit)
			}
		})
	}
}

func TestSourceCatalog(t *testing.T) {
	t.Parallel()
	want := map[string]string{
		"bkmkitap.com": "bookstore", "kitapyurdu.com": "bookstore", "dr.com.tr": "bookstore",
		"pandora.com.tr": "bookstore", "idefix.com": "bookstore", "kitapsec.com": "bookstore",
		"kitapambari.com": "bookstore", "ilknokta.com": "bookstore", "kidega.com": "bookstore",
		"amazon.com.tr": "marketplace", "trendyol.com": "marketplace", "hepsiburada.com": "marketplace",
		"n11.com": "marketplace", "pazarama.com": "marketplace", "ciceksepeti.com": "marketplace",
		"nadirkitap.com": "second-hand", "letgo.com": "second-hand", "dolap.com": "second-hand",
		"gardrops.com": "second-hand", "kitantik.com": "second-hand", "sahibinden.com": "second-hand",
	}
	for _, s := range sites.Catalog() {
		category, ok := want[s.Domain]
		if !ok {
			t.Errorf("unexpected or duplicate source: %q", s.Domain)
			continue
		}
		delete(want, s.Domain)
		if s.Category != category || s.Name == "" || s.Evidence == "" || s.CheckedAt.IsZero() {
			t.Errorf("missing or incorrect assessment for %q: %+v", s.Domain, s)
		}
		if got, ok := sites.Lookup(s.Domain); !ok || got.Support != s.Support || got.Evidence != s.Evidence {
			t.Errorf("lookup lost the assessment for %q: %+v", s.Domain, got)
		}
		if s.Domain != "bkmkitap.com" && s.Eligible(true) {
			t.Errorf("explicit selection unlocked unapproved source %q", s.Domain)
		}
	}
	if len(want) != 0 {
		t.Errorf("assessments missing: %v", want)
	}
	for domain, status := range map[string]scraper.Support{
		"kitapsec.com": scraper.Restricted, "kidega.com": scraper.Inactive,
		"kitapambari.com": scraper.Unavailable, "ilknokta.com": scraper.Unavailable,
	} {
		s, _ := sites.Lookup(domain)
		if s.Support != status {
			t.Errorf("%q support = %q, want %q", domain, s.Support, status)
		}
	}
	if _, ok := sites.Lookup("unknown.example"); ok {
		t.Error("unknown domain resolved to a source")
	}
}

func TestBKMReaderSearchPolicy(t *testing.T) {
	t.Parallel()
	s, ok := sites.Lookup("bkmkitap.com")
	if !ok || s.Support != scraper.Partial || !s.Eligible(false) {
		t.Fatalf("BKM is not eligible for limited reader search: %+v", s)
	}
	if !s.HTTP || !s.Render || s.Cloud || s.MaxConcurrent != 1 || !slices.Equal(s.Hosts, []string{"www.bkmkitap.com"}) {
		t.Fatalf("incorrect BKM route scope: %+v", s)
	}

	s.Hosts[0] = "unrelated.example"
	for _, entry := range sites.Catalog() {
		if entry.Domain == s.Domain {
			entry.Hosts[0] = "another.example"
		}
	}
	if got, _ := sites.Lookup(s.Domain); !slices.Equal(got.Hosts, []string{"www.bkmkitap.com"}) {
		t.Errorf("editing a caller's snapshot rewrote the allowed destinations: %v", got.Hosts)
	}
}

func TestTimeoutDoesNotChangeCatalogSupport(t *testing.T) {
	t.Parallel()
	a := sites.NewBkmkitap()
	_, err := a.Find(t.Context(), offer.Query{Text: "Dune"}, func(context.Context, scraper.Request) (scraper.Page, error) {
		return scraper.Page{}, &scraper.FetchError{Outcome: scraper.Timeout, Err: context.DeadlineExceeded}
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("search did not report a timeout: %v", err)
	}
	if s := a.Source(); s.Support != scraper.Partial || !s.Eligible(false) {
		t.Errorf("one timeout changed the support assessment: %+v", s)
	}
}
