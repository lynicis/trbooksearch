package scraper

import (
	"context"
	"sync"
	"time"
)

const (
	siteTimeLimit = 20 * time.Second
	maxHTTP       = 8
	maxRendered   = 3
	maxPerSite    = 2
	maxAttempts   = 3
)

type requestLimits struct {
	mu      sync.Mutex
	http    int
	renders int
	sites   map[string]int
	changed chan struct{}
}

func (l *requestLimits) acquire(ctx context.Context, source Source, rendered bool) error {
	siteMax := maxPerSite
	if source.MaxConcurrent > 0 {
		siteMax = min(siteMax, source.MaxConcurrent)
	}
	for {
		l.mu.Lock()
		if err := ctx.Err(); err != nil {
			l.mu.Unlock()
			return err
		}
		used, total := &l.http, maxHTTP
		if rendered {
			used, total = &l.renders, maxRendered
		}
		if l.sites[source.Domain] < siteMax && *used < total {
			l.sites[source.Domain]++
			(*used)++
			l.mu.Unlock()
			return nil
		}
		if l.changed == nil {
			l.changed = make(chan struct{})
		}
		changed := l.changed
		l.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
	}
}

func (l *requestLimits) release(source Source, rendered bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if rendered {
		l.renders--
	} else {
		l.http--
	}
	if l.sites[source.Domain] == 1 {
		delete(l.sites, source.Domain)
	} else {
		l.sites[source.Domain]--
	}
	if l.changed != nil {
		close(l.changed)
		l.changed = nil
	}
}
