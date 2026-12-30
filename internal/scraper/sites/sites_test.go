package sites

import (
	"context"
	"errors"
	"testing"

	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/scraper"
)

func TestProductURL(t *testing.T) {
	for _, bad := range []string{"", "#", "javascript:alert(1)", "//other.example/p", "https://user@store.example/p", "https://store.example:444/p", "/cart/add?id=1", "/?action=buy", "/product?token=secret", "/order\x1b"} {
		if got := productURL("store.example", bad); got != "" {
			t.Errorf("unsafe URL %q returned %q", bad, got)
		}
	}
	if got := productURL("store.example", "/book?utm_source=ad&merchant=2&variant=4#top"); got != "https://www.store.example/book?merchant=2&variant=4" {
		t.Errorf("product link = %q", got)
	}
}

func TestAdapterFailures(t *testing.T) {
	for _, a := range Adapters() {
		src := a.Source()
		t.Run(src.Domain, func(t *testing.T) {
			for _, err := range []error{context.Canceled, &scraper.FetchError{Outcome: scraper.Denied}} {
				ctx, cancel := context.WithCancel(t.Context())
				if err == context.Canceled {
					cancel()
				}
				calls := 0
				batch, got := a.Find(ctx, offer.Query{Text: "Dune", Limit: 2, Format: "physical"}, func(_ context.Context, req scraper.Request) (scraper.Page, error) {
					calls++
					if req.Source.Domain != src.Domain || req.URL == "" {
						t.Error("request lost platform or destination")
					}
					return scraper.Page{}, err
				})
				cancel()
				if !errors.Is(got, err) || batch.ConfirmedEmpty || calls > 1 {
					t.Errorf("terminal failure %v: %v, empty=%v, %d calls", err, got, batch.ConfirmedEmpty, calls)
				}
			}
		})
	}
}
