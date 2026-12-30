package scraper

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/lynicis/trbooksearch/internal/config"
)

// Router schedules permitted retrieval. Set optional fetch functions before using it concurrently.
type Router struct {
	Render FetchFunc
	Cloud  FetchFunc

	// ProxyResult reports the outcome of a normal proxy attempt (empty on success).
	// It may run concurrently and never receives endpoints or credentials.
	ProxyResult func(site, method string, outcome Outcome, authRejected bool)

	cfg        config.Config
	cloudOK    bool
	browser    Browser
	closeCloud func()
	limits     requestLimits
	lookupIP   func(context.Context, string, string) ([]netip.Addr, error)
	dial       func(context.Context, string, string) (net.Conn, error)
	tlsConfig  *tls.Config
}

type retrievalRoute uint8

const (
	directRoute retrievalRoute = iota
	proxyRoute
	cloudRoute
)

// NewRouter creates a search's retrieval owner without opening network connections.
func NewRouter(cfg config.Config, cloudEnabled bool) *Router {
	r := &Router{
		cfg:      cfg,
		limits:   requestLimits{sites: make(map[string]int)},
		lookupIP: net.DefaultResolver.LookupNetIP,
		dial:     (&net.Dialer{}).DialContext,
	}
	r.Render = r.browser.Render
	if key := strings.TrimSpace(cfg.Firecrawl.APIKey); cloudEnabled && key != "" {
		apiURL := cfg.Firecrawl.APIURL
		if apiURL == "" {
			apiURL = "https://api.firecrawl.dev"
		}
		client := NewFirecrawlClient(key, apiURL)
		r.Cloud, r.cloudOK = client.Fetch, true
		r.closeCloud = client.http.CloseIdleConnections
	}
	return r
}

// Close releases the router's owned resources after its fetches have finished.
func (r *Router) Close() error {
	if r.closeCloud != nil {
		r.closeCloud()
	}
	return r.browser.Close()
}

// Fetch runs one retrieval operation within the caller's shared site deadline.
func (r *Router) Fetch(ctx context.Context, req Request) (Page, error) {
	ctx, cancel := context.WithTimeout(ctx, siteTimeLimit)
	defer cancel()

	allowedMethod := req.Render && req.Source.Render || !req.Render && req.Source.HTTP
	if !req.Source.Eligible(true) || !allowedMethod {
		return Page{}, &FetchError{Outcome: Denied}
	}
	target, err := parseStoreURL(req.URL, req.Source)
	if err != nil {
		return Page{}, err
	}
	req.URL = target.String()
	req.proxyURL = ""
	setting, err := r.cfg.Route(req.Source.Domain)
	if err != nil {
		return Page{}, &FetchError{Outcome: MissingConfig}
	}

	route := directRoute
	var proxyURL *url.URL
	if setting.Mode == "required" {
		route = proxyRoute
		proxyURL, err = parseStoreProxy(os.Getenv(setting.URLEnv))
		if err != nil {
			return Page{}, err
		}
	}
	canCloud := r.cloudOK && r.Cloud != nil && req.Source.Cloud && setting.Mode != "required"
	var page Page
	var browserMissing bool
	for attempt := range maxAttempts {
		page, err = r.attempt(ctx, req, target, route, proxyURL, attempt)
		if route == proxyRoute && r.ProxyResult != nil && page.Method != "" {
			var outcome Outcome
			if err != nil {
				outcome = classifyStoreError(err).Outcome
			}
			method := "http-proxy"
			if req.Render {
				method = "blood-proxy"
			}
			// An unavailable or unproven renderer has not exercised the proxy.
			if !req.Render || outcome != MissingConfig && !errors.Is(err, errIsolatedBloodUnproven) {
				r.ProxyResult(req.Source.Domain, method, outcome, errors.Is(err, errProxyAuth))
			}
		}
		browserMissing = browserMissing || page.BrowserMissing || errors.Is(err, ErrBrowserMissing)
		page.BrowserMissing = browserMissing
		if err == nil {
			return page, nil
		}
		if ctx.Err() != nil || attempt+1 == maxAttempts {
			break
		}

		fetchErr := classifyStoreError(err)
		canRetry := fetchErr.Retryable && (fetchErr.Outcome == Failed || fetchErr.Outcome == Timeout)
		unavailableBrowser := req.Render && route != cloudRoute && fetchErr.Outcome == MissingConfig
		if !canRetry && !unavailableBrowser {
			break
		}
		if route == cloudRoute {
			break // a paid provider attempt is never repeated within one Fetch
		}
		if route == directRoute && setting.Mode == "optional" {
			if raw := os.Getenv(setting.URLEnv); raw != "" {
				proxyURL, err = parseStoreProxy(raw)
				if err != nil {
					return page, err
				}
				route = proxyRoute
				continue
			}
		}
		if canCloud && route != cloudRoute {
			route = cloudRoute
			continue
		}
		if !canRetry {
			break
		}
	}
	return page, err
}

func (r *Router) attempt(
	ctx context.Context,
	req Request,
	target *url.URL,
	route retrievalRoute,
	proxyURL *url.URL,
	attempt int,
) (Page, error) {
	rendered := req.Render || route == cloudRoute
	if err := r.limits.acquire(ctx, req.Source, rendered); err != nil {
		return Page{}, classifyStoreError(err)
	}
	defer r.limits.release(req.Source, rendered)

	if !rendered {
		return r.fetchHTTP(ctx, req, proxyURL, attempt)
	}

	method, fetch := "blood", r.Render
	switch route {
	case proxyRoute:
		method = "blood-proxy"
		req.proxyURL = proxyURL.String()
	case cloudRoute:
		method, fetch = "firecrawl", r.Cloud
	}
	page := Page{Method: method}
	if fetch == nil {
		return page, &FetchError{Outcome: MissingConfig, Err: ErrBrowserMissing}
	}
	// Only the direct browser route guards DNS locally; the enforcing proxy and
	// the provider resolve the allowlisted destination themselves.
	if route == directRoute {
		if _, err := r.storeIPs(ctx, target.Hostname()); err != nil {
			return page, classifyStoreError(err)
		}
	}
	p, err := fetch(ctx, req)
	p.BrowserMissing = p.BrowserMissing || errors.Is(err, ErrBrowserMissing)
	if p.Method == "" {
		p.Method = method
	}
	if ctx.Err() != nil {
		return p, classifyStoreError(ctx.Err())
	}
	if err != nil {
		return p, classifyStoreError(err)
	}
	if p.FinalURL == "" {
		p.FinalURL = req.URL
	}
	final, err := parseStoreURL(p.FinalURL, req.Source)
	if err != nil || target.Scheme == "https" && final.Scheme != "https" {
		return page, &FetchError{Outcome: Denied}
	}
	if route == directRoute && !strings.EqualFold(target.Hostname(), final.Hostname()) {
		if _, err := r.storeIPs(ctx, final.Hostname()); err != nil {
			return page, classifyStoreError(err)
		}
	}
	p.FinalURL = final.String()
	return p, nil
}

func parseStoreURL(raw string, source Source) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Opaque != "" || !validStorePort(u) {
		return nil, &FetchError{Outcome: Denied}
	}
	host := u.Hostname()
	if host == "" || strings.Contains(host, "%") {
		return nil, &FetchError{Outcome: Denied}
	}
	if ip, err := netip.ParseAddr(host); err == nil && !publicStoreIP(ip) {
		return nil, &FetchError{Outcome: Denied}
	}
	for _, allowed := range source.Hosts {
		if strings.EqualFold(host, allowed) {
			u.Fragment, u.RawFragment = "", ""
			return u, nil
		}
	}
	return nil, &FetchError{Outcome: Denied}
}

func validStorePort(u *url.URL) bool {
	port := u.Port()
	if strings.HasSuffix(u.Host, ":") {
		return false
	}
	switch u.Scheme {
	case "http":
		return port == "" || port == "80"
	case "https":
		return port == "" || port == "443"
	default:
		return false
	}
}

// ProxyURLStatus describes a proxy address without exposing its endpoint or credentials.
// An empty scheme means the address is invalid.
func ProxyURLStatus(raw string) (scheme string, credentials bool) {
	u, err := parseStoreProxy(raw)
	if err != nil {
		return "", false
	}
	return u.Scheme, u.User != nil
}

func parseStoreProxy(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery ||
		u.Fragment != "" || u.Path != "" && u.Path != "/" || strings.HasSuffix(u.Host, ":") {
		return nil, &FetchError{Outcome: MissingConfig}
	}
	switch u.Scheme {
	case "http", "https", "socks5":
	default:
		return nil, &FetchError{Outcome: MissingConfig}
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.ParseUint(p, 10, 16); err != nil || n == 0 {
			return nil, &FetchError{Outcome: MissingConfig}
		}
	}
	return u, nil
}
