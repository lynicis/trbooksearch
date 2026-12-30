package engine

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lynicis/trbooksearch/internal/cache"
	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/scraper"
)

type fixtureAdapter struct {
	source scraper.Source
	find   func(context.Context, offer.Query, scraper.FetchFunc) (offer.Batch, error)
}

func (f fixtureAdapter) Source() scraper.Source { return f.source }
func (f fixtureAdapter) Find(ctx context.Context, q offer.Query, fetch scraper.FetchFunc) (offer.Batch, error) {
	return f.find(ctx, q, fetch)
}
func fixtureSource(site string) scraper.Source {
	return scraper.Source{Domain: site, Hosts: []string{site}, Permitted: true, Implemented: true, HTTP: true, Support: scraper.Partial, Evidence: "controlled test", CheckedAt: time.Now()}
}
func dune(site string, checked time.Time) offer.Batch {
	zero := int64(0)
	return offer.Batch{CheckedAt: checked, Complete: true, Offers: []offer.Offer{{Site: site, URL: "https://" + site + "/dune", ListingID: "dune", Title: "Dune", Author: "Frank Herbert", Publisher: "İthaki", ISBN: "9786053754794", Format: "physical", Condition: "new", Collectible: "ordinary", Availability: "in-stock", Price: 51600, Shipping: &zero, Fees: &zero, CheckedAt: checked, Evidence: map[string]string{"isbn": "isbn"}}}}
}

func TestStreamingSearch(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan struct{})
	joined := make(chan struct{})
	release := make(chan struct{})
	start := time.Now()
	slow := fixtureAdapter{fixtureSource("slow.example"), func(ctx context.Context, _ offer.Query, _ scraper.FetchFunc) (offer.Batch, error) {
		defer close(joined)
		if deadline, ok := ctx.Deadline(); !ok || deadline.After(start.Add(21*time.Second)) {
			t.Error("site lacks dispatch deadline")
		}
		close(started)
		<-ctx.Done()
		return offer.Batch{}, ctx.Err()
	}}
	fast := fixtureAdapter{fixtureSource("fast.example"), func(ctx context.Context, q offer.Query, f scraper.FetchFunc) (offer.Batch, error) {
		<-started
		return dune("fast.example", time.Now()), nil
	}}
	failed := fixtureAdapter{fixtureSource("bad.example"), func(ctx context.Context, q offer.Query, f scraper.FetchFunc) (offer.Batch, error) {
		<-release
		return offer.Batch{}, &scraper.FetchError{Outcome: scraper.LayoutChanged, Err: errors.New("secret")}
	}}
	stream := New([]scraper.Adapter{slow, failed, fast}, nil, nil, offer.Buyer{}).Search(ctx, offer.Query{Text: "Dune", Limit: 5})
	first := <-stream
	close(release)
	if first.Site != "fast.example" || len(first.Results) != 1 || first.Outcome != scraper.Offers {
		t.Errorf("early event: %+v", first)
	}
	if bad := <-stream; bad.Outcome != scraper.LayoutChanged || bad.Complete || strings.Contains(bad.Reason, "secret") {
		t.Errorf("failure: %+v", bad)
	}
	cancel()
	for range stream {
	}
	select {
	case <-joined:
	default:
		t.Fatal("producer closed before joining workers")
	}
}

func TestRefreshAndEligibility(t *testing.T) {
	store, err := cache.Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	ctx := t.Context()
	q := offer.Query{Text: "Dune", Limit: 5, Format: "physical"}
	site := "test.example"
	key := cache.Key{Site: site, Query: q}
	var calls atomic.Int32
	adapter := fixtureAdapter{fixtureSource(site), func(ctx context.Context, q offer.Query, f scraper.FetchFunc) (offer.Batch, error) {
		calls.Add(1)
		return offer.Batch{}, &scraper.FetchError{Outcome: scraper.Timeout}
	}}
	run := func() Event { return <-New([]scraper.Adapter{adapter}, nil, store, offer.Buyer{}).Search(ctx, q) }
	if err := store.Put(ctx, key, dune(site, time.Now())); err != nil {
		t.Fatal(err)
	}
	adapter.source.Permitted = false
	if e := run(); e.Outcome != scraper.Denied || len(e.Results) != 0 || calls.Load() != 0 {
		t.Fatalf("policy leak %+v", e)
	}
	adapter.source.Permitted = true
	if e := run(); len(e.Results) != 1 || e.Cache != "fresh" || calls.Load() != 0 {
		t.Fatalf("missed fresh %+v", e)
	}
	q.Refresh = true
	if e := run(); e.Outcome != scraper.Timeout || e.Complete || calls.Load() != 1 {
		t.Fatalf("refresh %+v", e)
	}
	old := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	if err := store.Put(ctx, key, dune(site, old)); err != nil {
		t.Fatal(err)
	}
	if e := run(); len(e.Results) != 1 || !e.Results[0].Stale || e.Results[0].Eligible || e.Results[0].Total != nil || !e.Results[0].Offer.CheckedAt.Equal(old) {
		t.Fatalf("stale: %+v", e)
	}
	adapter.find = func(context.Context, offer.Query, scraper.FetchFunc) (offer.Batch, error) {
		return offer.Batch{}, &scraper.FetchError{Outcome: scraper.Denied}
	}
	if e := run(); e.Outcome != scraper.Denied || len(e.Results) > 0 {
		t.Fatal("access denial exposed saved rows")
	}
}

func TestCacheFallbackRechecksFreshnessAtTimeout(t *testing.T) {
	store, err := cache.Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	synctest.Test(t, func(t *testing.T) {
		const site = "books.example"
		q := offer.Query{Text: "Dune", Limit: 5}
		now := time.Now()
		batch := dune(site, now)
		batch.Complete = false
		aging := batch.Offers[0]
		aging.ListingID = "aging"
		aging.CheckedAt = now.Add(-15*time.Minute + 5*time.Second)
		unverified := batch.Offers[0]
		unverified.ListingID, unverified.ISBN, unverified.Evidence = "unverified", "", nil
		unknownTotal := aging
		unknownTotal.ListingID, unknownTotal.Shipping = "unknown-total", nil
		batch.Offers = append(batch.Offers, aging, unverified, unknownTotal)
		if err := store.Put(t.Context(), cache.Key{Site: site, Query: q}, batch); err != nil {
			t.Fatal(err)
		}

		a := fixtureAdapter{source: fixtureSource(site), find: func(ctx context.Context, _ offer.Query, _ scraper.FetchFunc) (offer.Batch, error) {
			<-ctx.Done()
			return offer.Batch{}, ctx.Err()
		}}
		events := New([]scraper.Adapter{a}, nil, store, offer.Buyer{}).Search(t.Context(), q)
		ev := <-events
		for range events {
		}
		if ev.Outcome != scraper.Timeout || ev.Complete || ev.Cache != "stale" {
			t.Errorf("fallback status: outcome=%q complete=%t cache=%q", ev.Outcome, ev.Complete, ev.Cache)
		}
		if len(ev.Results) != 2 {
			t.Errorf("fallback returned %d rows, want only the fresh and aged verified offers", len(ev.Results))
		}
		var freshSeen, staleSeen bool
		for _, r := range ev.Results {
			switch r.Offer.ListingID {
			case "dune":
				freshSeen = true
				if !r.Eligible || r.Stale || r.Total == nil || *r.Total != 51600 {
					t.Errorf("still-fresh offer should be rankable: %+v", r)
				}
			case "aging":
				staleSeen = true
				if !r.Stale || r.Eligible || r.Total != nil || !r.Offer.CheckedAt.Equal(aging.CheckedAt) {
					t.Errorf("aged offer must be stale with its original check time and no total: %+v", r)
				}
			default:
				t.Errorf("fallback returned unrankable offer %q", r.Offer.ListingID)
			}
		}
		if !freshSeen || !staleSeen {
			t.Error("fallback did not preserve both verified offers")
		}
	})
}

func TestPartialFailure(t *testing.T) {
	a := fixtureAdapter{fixtureSource("shop.example"), func(ctx context.Context, q offer.Query, f scraper.FetchFunc) (offer.Batch, error) {
		_, err := f(ctx, scraper.Request{URL: "https://shop.example/detail"})
		return dune("shop.example", time.Now()), err
	}}
	fetch := func(_ context.Context, r scraper.Request) (scraper.Page, error) {
		if r.Source.Domain != "shop.example" {
			t.Error("fetch not bound to site")
		}
		return scraper.Page{Method: "blood"}, scraper.ErrBrowserMissing
	}
	e := <-New([]scraper.Adapter{a}, fetch, nil, offer.Buyer{}).Search(t.Context(), offer.Query{Text: "Dune", Limit: 3})
	if e.Complete || !e.BrowserMissing || len(e.Results) != 1 || e.Outcome != scraper.MissingConfig {
		t.Fatalf("lost partial evidence: %+v", e)
	}
}
