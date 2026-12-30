package engine

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/lynicis/trbooksearch/internal/cache"
	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/scraper"
)

type Event struct {
	Site, Method, Cache, Reason, Warning string
	Outcome                              scraper.Outcome
	Duration                             time.Duration
	CheckedAt                            time.Time
	Complete, BrowserMissing             bool
	Results                              []offer.Result
}

type Engine struct {
	adapters []scraper.Adapter
	fetch    scraper.FetchFunc
	store    *cache.Store
	buyer    offer.Buyer
}

// New takes adapters selected by the caller, including any explicit opt-ins.
func New(adapters []scraper.Adapter, fetch scraper.FetchFunc, store *cache.Store, buyer offer.Buyer) *Engine {
	return &Engine{adapters: adapters, fetch: fetch, store: store, buyer: buyer}
}

func (e *Engine) Search(ctx context.Context, q offer.Query) <-chan Event {
	events := make(chan Event, len(e.adapters))
	start := time.Now()
	var workers sync.WaitGroup
	for _, a := range e.adapters {
		workers.Go(func() {
			siteCtx, cancel := context.WithDeadline(ctx, start.Add(20*time.Second))
			defer cancel()
			ev := e.searchSite(siteCtx, a, q)
			ev.Duration = time.Since(start)
			if ctx.Err() != nil {
				return
			}
			events <- ev
			if e.store != nil && ev.Cache != "fresh" && a.Source().Eligible(true) {
				check := cache.Check{
					Site: ev.Site, Method: ev.Method, Outcome: ev.Outcome, Reason: ev.Reason,
					CheckedAt: time.Now(), SupportCheckedAt: a.Source().CheckedAt, Duration: ev.Duration,
				}
				_ = e.store.Record(ctx, check)
			}
		})
	}
	go func() { workers.Wait(); close(events) }()
	return events
}

func (e *Engine) searchSite(ctx context.Context, a scraper.Adapter, q offer.Query) Event {
	source := a.Source()
	ev := Event{Site: source.Domain, CheckedAt: time.Now()}
	if !source.Eligible(true) {
		ev.Outcome = scraper.Denied
		ev.Reason = source.Evidence
		return ev
	}
	key := cache.Key{Site: ev.Site, Query: q, City: e.buyer.City, District: e.buyer.District}
	var saved cache.Entry
	if e.store != nil {
		var err error
		saved, err = e.store.Lookup(ctx, key, ev.CheckedAt)
		if err != nil {
			ev.Warning = "Önbellek okunamadı; canlı arama yapılıyor."
		}
		if q.ISBN != "" && !q.Refresh && q.ISBNMetadata == nil {
			q.ISBNMetadata, _ = e.store.Metadata(ctx, q.ISBN, ev.CheckedAt)
		}
		if !q.Refresh && saved.Fresh.Complete {
			ev.Cache = "fresh"
			ev.apply(saved.Fresh, q, e.buyer)
			return ev
		}
	}
	// An adapter cannot promote another source or a different access policy.
	var mu sync.Mutex
	fetch := func(c context.Context, r scraper.Request) (scraper.Page, error) {
		r.Source = source
		p, err := e.fetch(c, r)
		mu.Lock()
		if p.Method != "" {
			ev.Method = p.Method
		}
		ev.BrowserMissing = ev.BrowserMissing || p.BrowserMissing || errors.Is(err, scraper.ErrBrowserMissing)
		mu.Unlock()
		return p, err
	}
	batch, err := a.Find(ctx, q, fetch)
	if err == nil {
		err = ctx.Err()
	}
	if invalid := batch.Validate(); invalid != nil {
		batch = offer.Batch{}
		if err == nil {
			err = &scraper.FetchError{Outcome: scraper.Unverifiable, Err: invalid}
		}
	}
	if err == nil {
		if e.store != nil && e.store.Put(ctx, key, batch) != nil {
			ev.Warning = "Sonuçlar önbelleğe kaydedilemedi."
		}
		ev.apply(batch, q, e.buyer)
		return ev
	}
	ev.Outcome, ev.Reason = failure(err)
	if len(batch.Offers) > 0 {
		ev.Results = offer.Compare(q, e.buyer, batch.Offers)
	} else if ev.Outcome != scraper.Denied && ev.Outcome != scraper.RateLimited {
		if len(saved.Fresh.Offers) > 0 {
			ev.Cache = "partial"
			ev.Results = offer.Compare(q, e.buyer, saved.Fresh.Offers)
		}
		if len(saved.Expired) > 0 {
			ev.Cache = "stale"
			stale := offer.Compare(q, e.buyer, saved.Expired)
			for i := range stale {
				stale[i].Stale = true
				stale[i].Eligible = false
				stale[i].Total = nil
				stale[i].Reason = "Süresi doldu; fiyat doğrulanamadı."
			}
			ev.Results = append(ev.Results, stale...)
		}
	}
	return ev
}

func (ev *Event) apply(b offer.Batch, q offer.Query, buyer offer.Buyer) {
	ev.CheckedAt = b.CheckedAt
	ev.Complete = b.Complete
	ev.Results = offer.Compare(q, buyer, b.Offers)
	switch {
	case b.ConfirmedEmpty:
		ev.Outcome = scraper.ConfirmedEmpty
		ev.Reason = "Sonuç bulunmadığı doğrulandı."
	case len(ev.Results) == 0:
		ev.Outcome = scraper.NoMatch
		ev.Reason = "Arama ölçütlerine uyan teklif yok."
	default:
		ev.Outcome = scraper.Offers
	}
}

func failure(err error) (scraper.Outcome, string) {
	var fe *scraper.FetchError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return scraper.Timeout, "Zaman aşımı."
	case errors.Is(err, scraper.ErrBrowserMissing):
		return scraper.MissingConfig, "Blood Browser bulunamadı."
	case errors.As(err, &fe):
		switch fe.Outcome {
		case scraper.Timeout:
			return fe.Outcome, "Zaman aşımı."
		case scraper.Denied:
			return fe.Outcome, "Erişim reddedildi."
		case scraper.RateLimited:
			return fe.Outcome, "İstek sınırı aşıldı."
		case scraper.LayoutChanged:
			return fe.Outcome, "Sayfa yapısı tanınmadı."
		case scraper.Unverifiable:
			return fe.Outcome, "Teklifler doğrulanamadı."
		case scraper.MissingConfig:
			return fe.Outcome, "Bağlantı yapılandırması eksik veya geçersiz."
		}
	}
	return scraper.Failed, "Bağlantı başarısız."
}
