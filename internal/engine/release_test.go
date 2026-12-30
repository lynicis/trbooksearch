package engine

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/scraper"
	"github.com/lynicis/trbooksearch/internal/scraper/sites"
)

func releaseEvidence(catalog []scraper.Source, adapters []scraper.Adapter, categories ...string) error {
	verified := map[string]bool{}
	for _, s := range catalog {
		if s.Support != scraper.Supported && s.Support != scraper.Partial {
			continue
		}
		if !s.Eligible(false) || s.CheckedAt.IsZero() || s.Evidence == "" || !slices.ContainsFunc(adapters, func(a scraper.Adapter) bool { return a.Source().Domain == s.Domain }) {
			return fmt.Errorf("missing permission, evidence or parser for %s", s.Domain)
		}
		verified[s.Category] = true
	}
	if len(verified) == 0 {
		return fmt.Errorf("no eligible source")
	}
	var missing []string
	for _, kind := range categories {
		if !verified[kind] {
			missing = append(missing, kind)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing verified coverage: %s", strings.Join(missing, ", "))
	}
	return nil
}

func TestReleaseCoverage(t *testing.T) {
	if err := releaseEvidence(sites.Catalog(), sites.Adapters(), "bookstore"); err != nil {
		t.Fatal(err)
	}
	src := fixtureSource("books.example")
	src.Category = "bookstore"
	book := fixtureAdapter{src, func(context.Context, offer.Query, scraper.FetchFunc) (offer.Batch, error) {
		batch := dune(src.Domain, time.Now())
		delayed := batch.Offers[0]
		delayed.ListingID = "supplier"
		delayed.Availability = "orderable"
		delayed.Price = 30000
		uncertain := delayed
		uncertain.ListingID = "unknown"
		uncertain.ISBN = ""
		uncertain.Evidence = nil
		uncertain.Price = 100
		uncertain.Availability = "in-stock"
		uncertain.Fees = nil
		batch.Offers = append(batch.Offers, delayed, uncertain)
		return batch, nil
	}}
	adapters := []scraper.Adapter{book}
	if err := releaseEvidence(nil, adapters); err == nil {
		t.Error("zero coverage accepted")
	}
	if err := releaseEvidence([]scraper.Source{src}, adapters, "bookstore", "marketplace", "second-hand"); err == nil || !strings.Contains(err.Error(), "marketplace, second-hand") {
		t.Errorf("unsupported categories: %v", err)
	}
	bad := src
	bad.Support = scraper.Supported
	bad.Evidence = ""
	if err := releaseEvidence([]scraper.Source{bad}, adapters); err == nil {
		t.Error("unsubstantiated support")
	}
	blocked := fixtureSource("blocked.example")
	blocked.Support = scraper.Restricted
	adapters = append(adapters, fixtureAdapter{source: blocked})
	var results []offer.Result
	denied := false
	for ev := range New(adapters, nil, nil, offer.Buyer{}).Search(t.Context(), offer.Query{Text: "Dune", Limit: 5}) {
		if ev.Outcome == scraper.Denied {
			denied = true
		}
		results = append(results, ev.Results...)
	}
	if !denied || len(results) != 3 {
		t.Fatalf("lost coverage information: %t %+v", denied, results)
	}
	for _, r := range results {
		if r.Offer.ListingID != "dune" {
			continue
		}
		leaders := offer.Cheapest(results, r.Group, 3)
		if len(leaders) != 1 || leaders[0].ID != r.ID || *leaders[0].Total != 51600 {
			t.Errorf("mixed incompatible prices: %+v", leaders)
		}
		return
	}
	t.Error("immediate-stock offer missing")
}
