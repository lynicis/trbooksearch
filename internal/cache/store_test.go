package cache

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/scraper"
)

const verifiedISBN = "9780804429573"

func TestCacheFreshness(t *testing.T) {
	store, _ := testStore(t)
	now := time.Date(2026, 1, 2, 12, 0, 0, 42, time.UTC)
	key := Key{Site: "shop.example", Query: offer.Query{Text: "İnce Memed", Limit: 2}}
	batch := offer.Batch{Complete: true, CheckedAt: now.Add(time.Minute), Offers: []offer.Offer{
		{ListingID: "new", Condition: "new", CheckedAt: now},
		{ListingID: "used", Condition: "good", CheckedAt: now},
		{ListingID: "unknown", CheckedAt: now},
	}}
	putBatch(t, store, key, batch)

	for _, tc := range []struct {
		name           string
		age            time.Duration
		fresh, expired int
		complete       bool
	}{
		{"before used expiry", 5*time.Minute - time.Nanosecond, 3, 0, true},
		{"at used expiry", 5 * time.Minute, 1, 2, false},
		{"before new expiry", 15*time.Minute - time.Nanosecond, 1, 2, false},
		{"at new expiry", 15 * time.Minute, 0, 3, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := lookup(t, store, key, now.Add(tc.age))
			if len(entry.Fresh.Offers) != tc.fresh || len(entry.Expired) != tc.expired || entry.Fresh.Complete != tc.complete {
				t.Fatalf("unexpected coverage: %+v", entry)
			}
			if tc.fresh == 1 && entry.Fresh.Offers[0].ListingID != "new" {
				t.Fatalf("wrong offer remained fresh: %+v", entry.Fresh.Offers)
			}
			for _, row := range entry.Expired {
				if !row.CheckedAt.Equal(now) {
					t.Fatalf("expired offer check time changed: %v", row.CheckedAt)
				}
			}
		})
	}

	key.Query.Text = "empty"
	putBatch(t, store, key, offer.Batch{ConfirmedEmpty: true, Complete: true, CheckedAt: now})
	if fresh := lookup(t, store, key, now.Add(2*time.Minute-time.Nanosecond)).Fresh; !fresh.Complete || !fresh.ConfirmedEmpty {
		t.Fatalf("confirmed-empty evidence expired early: %+v", fresh)
	}
	if entry := lookup(t, store, key, now.Add(2*time.Minute)); entry.Fresh.Complete || entry.Fresh.ConfirmedEmpty || len(entry.Expired) != 0 {
		t.Fatalf("expired negative evidence was reused: %+v", entry)
	}
}

func TestCacheScopeAndBuyerPricing(t *testing.T) {
	store, _ := testStore(t)
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	key := Key{Site: "amazon.com.tr", City: "İstanbul", District: "Kadıköy", Query: offer.Query{
		Text: "İnce Memed", Author: "Yaşar Kemal", Publisher: "Yapı Kredi", Format: "physical", Collectible: "ordinary", Limit: 1,
	}}
	shipping, fees := int64(2500), int64(0)
	row := offer.Offer{
		Site: key.Site, ListingID: "new", Title: key.Query.Text, Author: key.Query.Author, Publisher: key.Query.Publisher,
		Format: "physical", Collectible: "ordinary", Condition: "new", Availability: "in-stock", ISBN: verifiedISBN,
		Price: 50000, Shipping: &shipping, Fees: &fees, CheckedAt: now,
		Benefits: []offer.Benefit{{Membership: "prime", Verified: true, FreeShipping: true}},
	}
	putBatch(t, store, key, offer.Batch{CheckedAt: now, Offers: []offer.Offer{row}})

	lookupKey := key
	lookupKey.Query.Text = "  ince   memed "
	lookupKey.Query.Refresh = true
	lookupKey.Query.MinRelevance = 0.9
	lookupKey.Query.ISBNMetadata = &offer.ISBNMetadata{ISBN: verifiedISBN, Title: row.Title}
	fresh := lookup(t, store, lookupKey, now).Fresh
	if fresh.Complete || len(fresh.Offers) != 1 {
		t.Fatalf("partial scope lookup failed: %+v", fresh)
	}
	for _, tc := range []struct {
		name   string
		change func(*Key)
	}{
		{"wider limit", func(k *Key) { k.Query.Limit++ }},
		{"different author", func(k *Key) { k.Query.Author = "other" }},
		{"different publisher", func(k *Key) { k.Query.Publisher = "other" }},
		{"different format", func(k *Key) { k.Query.Format = "ebook" }},
		{"different collectible", func(k *Key) { k.Query.Collectible = "signed" }},
		{"different city", func(k *Key) { k.City = "Ankara" }},
		{"different district", func(k *Key) { k.District = "Üsküdar" }},
		{"different site", func(k *Key) { k.Site = "other.example" }},
		{"ISBN mode", func(k *Key) { k.Query.ISBN = verifiedISBN }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			other := key
			tc.change(&other)
			if entry := lookup(t, store, other, now); entry.Fresh.Complete || len(entry.Fresh.Offers) != 0 || len(entry.Expired) != 0 {
				t.Fatalf("observations crossed scopes: %+v", entry)
			}
		})
	}

	q := offer.Query{ISBN: verifiedISBN}
	without := offer.Compare(q, offer.Buyer{Now: now}, fresh.Offers)
	with := offer.Compare(q, offer.Buyer{Now: now, AmazonPrime: true}, fresh.Offers)
	if len(without) != 1 || without[0].Total == nil || *without[0].Total != 52500 || len(with) != 1 || with[0].Total == nil || *with[0].Total != 50000 {
		t.Fatalf("cached offer did not allow recomputing buyer totals: without=%+v with=%+v", without, with)
	}
}

func TestMetadataUsesOnlyVerifiedCanonicalISBN(t *testing.T) {
	store, _ := testStore(t)
	now := time.Date(2026, 1, 2, 12, 0, 0, 42, time.UTC)
	key := Key{Site: "shop.example", Query: offer.Query{Text: "test"}}
	putBatch(t, store, key, offer.Batch{CheckedAt: now, Complete: true, Offers: []offer.Offer{
		{Title: "Verified", Author: "Writer", ISBN: verifiedISBN, CheckedAt: now, Format: "physical"},
		{Title: "Raw declaration", DeclaredISBN: "9780140328721", CheckedAt: now},
		{Title: "SKU", ListingID: "9780441172719", CheckedAt: now},
		{Title: "Invalid check digit", ISBN: "9780804429574", CheckedAt: now},
	}})
	for _, isbn := range []string{"", "0-8044-2957-X", "9780140328721", "9780441172719", "9780804429574"} {
		if meta, err := store.Metadata(t.Context(), isbn, now); err != nil || meta != nil {
			t.Fatalf("metadata for %q without canonical verified evidence: %+v, %v", isbn, meta, err)
		}
	}
	expires := now.Add(30 * 24 * time.Hour)
	meta, err := store.Metadata(t.Context(), verifiedISBN, expires.Add(-time.Nanosecond))
	if err != nil || meta == nil || meta.Title != "Verified" || meta.Author != "Writer" || meta.Format != "physical" {
		t.Fatalf("metadata should outlive offers: %+v, %v", meta, err)
	}
	if meta, err := store.Metadata(t.Context(), verifiedISBN, expires); err != nil || meta != nil {
		t.Fatalf("expired metadata was reused: %+v, %v", meta, err)
	}
}

func TestCachePreservesEvidenceAcrossFailuresAndReopen(t *testing.T) {
	store, path := testStore(t)
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	key := Key{Site: "shop.example", Query: offer.Query{ISBN: verifiedISBN}}
	batch := offer.Batch{CheckedAt: now, Complete: true, Offers: []offer.Offer{{Title: "Original", ISBN: verifiedISBN, Condition: "new", CheckedAt: now}}}
	putBatch(t, store, key, batch)
	putBatch(t, store, key, offer.Batch{CheckedAt: now.Add(time.Minute), Complete: true})

	check := Check{Site: key.Site, Method: "http-proxy", Outcome: scraper.Timeout, CheckedAt: now, Duration: time.Second,
		SupportCheckedAt: now.AddDate(0, 0, -2), Reason: "GET https://user:password@proxy.example?api_key=secret"}
	if err := store.Record(t.Context(), check); err != nil {
		t.Fatal(err)
	}

	// Fail the metadata write after the batch write, so an autocommit would lose the original batch.
	_, err := store.db.ExecContext(t.Context(), `CREATE TRIGGER reject_metadata BEFORE UPDATE ON edition_metadata
		BEGIN SELECT RAISE(ABORT, 'injected write failure'); END`)
	if err != nil {
		t.Fatal(err)
	}
	batch.Offers[0].Title = "Replacement"
	batch.CheckedAt = now.Add(time.Minute)
	batch.Offers[0].CheckedAt = batch.CheckedAt
	if err := store.Put(t.Context(), key, batch); err == nil {
		t.Fatal("injected failure did not abort the write")
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := store.Put(canceled, key, offer.Batch{ConfirmedEmpty: true, Complete: true, CheckedAt: batch.CheckedAt}); !errors.Is(err, context.Canceled) {
		t.Fatalf("interrupted write returned %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	entry := lookup(t, reopened, key, now.Add(time.Minute))
	if len(entry.Fresh.Offers) != 1 || entry.Fresh.Offers[0].Title != "Original" || !entry.Fresh.CheckedAt.Equal(now) {
		t.Fatalf("original evidence did not survive: %+v", entry)
	}
	meta, err := reopened.Metadata(t.Context(), verifiedISBN, now)
	if err != nil || meta == nil || meta.Title != "Original" {
		t.Fatalf("original edition metadata did not survive: %+v, %v", meta, err)
	}
	last, err := reopened.Last(t.Context(), key.Site)
	if err != nil || last.Method != check.Method || last.Outcome != scraper.Timeout || last.Duration != time.Second ||
		!last.CheckedAt.Equal(now) || !last.SupportCheckedAt.Equal(check.SupportCheckedAt) || last.Reason != "Zaman aşımı." {
		t.Fatalf("last check was not persisted safely: %+v, %v", last, err)
	}
	if _, err := reopened.db.ExecContext(t.Context(), "DROP TRIGGER reject_metadata"); err != nil {
		t.Fatal(err)
	}
	forced := key
	forced.Query.Refresh = true
	putBatch(t, reopened, forced, batch)
	entry = lookup(t, reopened, key, batch.CheckedAt)
	if !entry.Fresh.Complete || len(entry.Fresh.Offers) != 1 || entry.Fresh.Offers[0].Title != "Replacement" {
		t.Fatalf("successful refresh did not replace the previous evidence: %+v", entry)
	}
}

func testStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test#book.db")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store, path
}

func putBatch(t *testing.T, store *Store, key Key, batch offer.Batch) {
	t.Helper()
	if err := store.Put(t.Context(), key, batch); err != nil {
		t.Fatal(err)
	}
}

func lookup(t *testing.T, store *Store, key Key, now time.Time) Entry {
	t.Helper()
	entry, err := store.Lookup(t.Context(), key, now)
	if err != nil {
		t.Fatal(err)
	}
	return entry
}
