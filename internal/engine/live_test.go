//go:build integration

package engine

import (
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lynicis/trbooksearch/internal/config"
	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/scraper"
	"github.com/lynicis/trbooksearch/internal/scraper/sites"
)

func TestLiveSources(t *testing.T) {
	allow := os.Getenv("TRBOOKSEARCH_LIVE_SITES")
	if allow == "" {
		t.Skip("TRBOOKSEARCH_LIVE_SITES must explicitly name the authorized domains")
	}
	available := sites.Adapters()
	var adapters []scraper.Adapter
	seen := make(map[string]bool)
	for domain := range strings.SplitSeq(allow, ",") {
		domain = strings.TrimSpace(domain)
		i := slices.IndexFunc(available, func(a scraper.Adapter) bool { return a.Source().Domain == domain })
		if i < 0 || !available[i].Source().Eligible(true) || seen[domain] {
			t.Fatalf("unknown, duplicate or ineligible domain: %q", domain)
		}
		seen[domain] = true
		adapters = append(adapters, available[i])
	}
	router := scraper.NewRouter(config.Config{}, false)
	defer router.Close()
	eng := New(adapters, router.Fetch, nil, offer.Buyer{})
	const isbn = "9786053754794"
	for _, tc := range []struct{ kind, text, id string }{{"title", "Dune", ""}, {"isbn", isbn, isbn}, {"empty", "trbsnoresultxcy741092", ""}} {
		t.Run(tc.kind, func(t *testing.T) {
			start := time.Now()
			within, completed, deadlines := 0, 0, 0
			var first time.Duration
			for ev := range eng.Search(t.Context(), offer.Query{Text: tc.text, ISBN: tc.id, Limit: 32, MinRelevance: 0.3, Refresh: true}) {
				completed++
				if ev.Duration <= 10*time.Second {
					within++
				}
				if ev.Outcome == scraper.Timeout {
					deadlines++
				}
				t.Logf("%s via %s: %v (%d offers, complete=%t) in %s", ev.Site, ev.Method, ev.Outcome, len(ev.Results), ev.Complete, ev.Duration)
				if tc.kind == "empty" {
					if ev.Outcome != scraper.ConfirmedEmpty || len(ev.Results) > 0 || !ev.Complete {
						t.Errorf("%s: no verified empty response: %s", ev.Site, ev.Reason)
					}
					continue
				}
				var referenceGroup string
				for _, r := range ev.Results {
					o := r.Offer
					u, err := url.Parse(o.URL)
					if err != nil || u.Scheme != "https" || u.User != nil || strings.TrimPrefix(u.Host, "www.") != ev.Site || u.Path == "/" {
						t.Errorf("%s invalid product link", ev.Site)
					}
					if tc.id != "" && o.ISBN != isbn {
						t.Errorf("%s unrelated ISBN result: %q", ev.Site, o.Title)
					}
					if tc.id == "" && strings.EqualFold(o.Title, "Dune Mesihi") &&
						(r.Match != "unverified" || r.Eligible) {
						t.Errorf("%s sequel treated as comparable: %q", ev.Site, o.Title)
					}
					if o.ISBN != isbn {
						continue
					}
					if r.Match != "exact" || o.Price <= 0 || o.Title == "" || o.CheckedAt.IsZero() {
						t.Errorf("%s incomplete edition evidence", ev.Site)
						continue
					}
					if (o.Shipping == nil || o.Fees == nil) && r.Total != nil {
						t.Errorf("%s guessed payable total", ev.Site)
					}
					referenceGroup = r.Group
					if first == 0 {
						first = time.Since(start)
					}
					t.Logf("%s: price=%d kurus, shipping known=%t fees known=%t", ev.Site, o.Price, o.Shipping != nil, o.Fees != nil)
				}
				if referenceGroup == "" {
					t.Errorf("%s: reference edition not verified: %s", ev.Site, ev.Reason)
				}
				for _, leader := range offer.Cheapest(ev.Results, referenceGroup, 3) {
					if leader.Offer.ISBN != isbn || leader.Offer.Fees == nil || leader.Offer.Shipping == nil {
						t.Errorf("%s: different edition or incomplete charges in price ranking", ev.Site)
					}
				}
			}
			if completed != len(adapters) {
				t.Fatalf("completed %d/%d", completed, len(adapters))
			}
			t.Logf("first verified offer=%s; within 10s=%d/%d; deadlines=%d", first, within, completed, deadlines)
		})
	}
}
