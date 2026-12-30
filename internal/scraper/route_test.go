package scraper

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lynicis/trbooksearch/internal/config"
)

const (
	routeStore = "books.example"
	routeURL   = "http://books.example/search?q=query-sentinel"
	routeIP    = "93.184.215.14"
	routeEnv   = "TRBOOKSEARCH_TEST_PROXY"
	routeAuth  = "Basic dXNlcjpzZWNyZXQtc2VudGluZWw=" // user:secret-sentinel
)

func TestRouting(t *testing.T) {
	t.Run("transient failures try proxy before eligible cloud", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			optIn bool
			allow bool
			key   string
			want  []string
		}{
			{"allowed", true, true, "test-key", []string{"direct", "proxy", "cloud"}},
			{"not opted in", false, true, "test-key", []string{"direct", "proxy", "proxy"}},
			{"not eligible", true, false, "test-key", []string{"direct", "proxy", "proxy"}},
			{"no key", true, true, "", []string{"direct", "proxy", "proxy"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				attempts := make(chan string, 8)
				origin := testRouteServer(t, func(w http.ResponseWriter, _ *http.Request) {
					attempts <- "direct"
					w.WriteHeader(http.StatusBadGateway)
				})
				server := testRouteServer(t, func(w http.ResponseWriter, req *http.Request) {
					attempts <- "proxy"
					if req.Method != http.MethodConnect || req.Host != routeStore+":80" {
						t.Errorf("unexpected tunnel destination: %s %s", req.Method, req.Host)
					}
					w.WriteHeader(http.StatusBadGateway)
				})
				t.Setenv(routeEnv, server.URL)
				r := testRouter(t, config.Config{
					Firecrawl: config.FirecrawlConfig{APIKey: tc.key},
					Proxy:     config.ProxyConfig{Enabled: true, URLEnv: routeEnv},
				}, tc.optIn)
				// The proxy's own address must reach the proxy; store dials reach the origin.
				proxyAddr, originAddr := server.Listener.Addr().String(), origin.Listener.Addr().String()
				r.dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
					dest := originAddr
					if addr == proxyAddr {
						dest = proxyAddr
					}
					return (&net.Dialer{}).DialContext(ctx, network, dest)
				}
				r.Cloud = func(_ context.Context, req Request) (Page, error) {
					attempts <- "cloud"
					if req.proxyURL != "" {
						t.Error("store proxy configuration was passed to cloud")
					}
					return Page{HTML: "<p>cloud result</p>", FinalURL: req.URL}, nil
				}
				req := testRouteRequest()
				req.Source.Cloud = tc.allow
				page, err := r.Fetch(t.Context(), req)
				close(attempts)
				var got []string
				for method := range attempts {
					got = append(got, method)
				}
				if !slices.Equal(got, tc.want) {
					t.Fatalf("attempts = %v, want %v", got, tc.want)
				}
				if tc.optIn && tc.allow && tc.key != "" {
					if err != nil || page.HTML != "<p>cloud result</p>" {
						t.Fatalf("cloud did not return its page: %+v, %v", page, err)
					}
				} else {
					assertRouteError(t, err, Failed)
				}
			})
		}
	})

	t.Run("required proxy stays required after redirect", func(t *testing.T) {
		var tunnels atomic.Int32
		var direct atomic.Int32
		server := testRouteServer(t, func(w http.ResponseWriter, req *http.Request) {
			if req.Header.Get("Proxy-Authorization") != routeAuth {
				t.Error("configured proxy did not receive credentials")
			}
			if req.Host != routeStore+":80" && req.Host != "catalog.example:80" {
				t.Errorf("proxy tunnel destination = %q", req.Host)
			}
			if tunnels.Add(1) > 1 {
				w.Header().Set("Proxy-Authenticate", `Basic realm="offline"`)
				w.WriteHeader(http.StatusProxyAuthRequired)
				return
			}
			testRouteTunnel(t, w, func(origin *http.Request, dst io.Writer) {
				if origin.Host != routeStore || origin.Header.Get("Proxy-Authorization") != "" {
					t.Error("origin lost its host or received proxy credentials")
				}
				_, _ = fmt.Fprint(dst, "HTTP/1.1 302 Found\r\nLocation: http://catalog.example/next\r\nContent-Length: 0\r\n\r\n")
			})
		})
		t.Setenv(routeEnv, strings.Replace(server.URL, "://", "://user:secret-sentinel@", 1))
		t.Setenv("NO_PROXY", "books.example,catalog.example,93.184.215.14")
		r := testRouter(t, routeRequiredConfig(), true)
		var lookups atomic.Int32
		r.lookupIP = func(context.Context, string, string) ([]netip.Addr, error) {
			lookups.Add(1)
			return []netip.Addr{netip.MustParseAddr(routeIP)}, nil
		}
		r.dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
			if addr == routeIP+":80" {
				direct.Add(1)
				return nil, errors.New("direct dial forbidden by test")
			}
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		}
		r.Cloud = unexpectedCloud(t)
		req := testRouteRequest()
		req.Source.Hosts = append(req.Source.Hosts, "catalog.example")
		_, err := r.Fetch(t.Context(), req)
		assertRouteError(t, err, MissingConfig)
		if tunnels.Load() != 2 || direct.Load() != 0 {
			t.Fatalf("proxy tunnels = %d; direct dials = %d", tunnels.Load(), direct.Load())
		}
		if lookups.Load() != 0 {
			t.Errorf("required mode made %d local DNS queries", lookups.Load())
		}
	})

	t.Run("DNS-blocked site still reaches proxy and cloud", func(t *testing.T) {
		attempts := make(chan string, 8)
		server := testRouteServer(t, func(w http.ResponseWriter, req *http.Request) {
			attempts <- "proxy"
			if req.Method != http.MethodConnect || req.Host != routeStore+":80" {
				t.Errorf("unexpected tunnel destination: %s %s", req.Method, req.Host)
			}
			w.WriteHeader(http.StatusBadGateway)
		})
		t.Setenv(routeEnv, server.URL)
		r := testRouter(t, config.Config{
			Firecrawl: config.FirecrawlConfig{APIKey: "test-key"},
			Proxy:     config.ProxyConfig{Enabled: true, URLEnv: routeEnv},
		}, true)
		r.lookupIP = func(context.Context, string, string) ([]netip.Addr, error) {
			return nil, &net.DNSError{Err: "local resolution blocked", Name: routeStore, IsNotFound: true}
		}
		proxyAddr := server.Listener.Addr().String()
		r.dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
			if addr != proxyAddr {
				t.Errorf("unexpected dial to %s", addr)
				return nil, errors.New("unexpected dial")
			}
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		}
		r.Cloud = func(_ context.Context, req Request) (Page, error) {
			attempts <- "cloud"
			return Page{HTML: "<p>cloud result</p>", FinalURL: req.URL}, nil
		}
		var proxyReported bool
		r.ProxyResult = func(site, method string, outcome Outcome, authRejected bool) {
			proxyReported = site == routeStore && method == "http-proxy" && outcome == Failed && !authRejected
		}
		page, err := r.Fetch(t.Context(), testRouteRequest())
		if !proxyReported {
			t.Error("cloud fallback hid the earlier failed proxy attempt")
		}
		close(attempts)
		var got []string
		for method := range attempts {
			got = append(got, method)
		}
		if !slices.Equal(got, []string{"proxy", "cloud"}) {
			t.Fatalf("attempts = %v, want [proxy cloud]", got)
		}
		if err != nil || page.HTML != "<p>cloud result</p>" {
			t.Fatalf("cloud did not return its page: %+v, %v", page, err)
		}
	})

	t.Run("cloud failure is a single paid attempt with retry budget left", func(t *testing.T) {
		attempts := make(chan string, 8)
		var cloudCalls atomic.Int32
		origin := testRouteServer(t, func(w http.ResponseWriter, _ *http.Request) {
			attempts <- "direct"
			w.WriteHeader(http.StatusBadGateway)
		})
		r := testRouter(t, config.Config{Firecrawl: config.FirecrawlConfig{APIKey: "test-key"}}, true)
		r.dial = testRouteDial(origin.Listener.Addr().String())
		r.Cloud = func(context.Context, Request) (Page, error) {
			attempts <- "cloud"
			cloudCalls.Add(1)
			return Page{}, &FetchError{Outcome: Failed, Retryable: true}
		}
		_, err := r.Fetch(t.Context(), testRouteRequest())
		close(attempts)
		var got []string
		for method := range attempts {
			got = append(got, method)
		}
		if !slices.Equal(got, []string{"direct", "cloud"}) {
			t.Fatalf("attempts = %v, want [direct cloud]", got)
		}
		if n := cloudCalls.Load(); n != 1 {
			t.Errorf("provider calls = %d, want 1", n)
		}
		assertRouteError(t, err, Failed)
	})

	t.Run("terminal origin responses do not switch identity", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			status int
			body   string
			want   Outcome
		}{
			{"access denied", 403, "forbidden", Denied},
			{"rate limited", 429, "later", RateLimited},
			{"challenge", 503, `<html><title>Just a moment...</title></html>`, Denied},
			{"challenge on success", 200, `<div id="challenge-form"></div>`, Denied},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var calls atomic.Int32
				origin := testRouteServer(t, func(w http.ResponseWriter, _ *http.Request) {
					calls.Add(1)
					w.WriteHeader(tc.status)
					_, _ = fmt.Fprint(w, tc.body)
				})
				t.Setenv(routeEnv, "http://127.0.0.1:1")
				r := testRouter(t, routeOptionalConfig(), true)
				r.Cloud = unexpectedCloud(t)
				r.dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
					if addr != routeIP+":80" {
						t.Error("terminal outcome dialed a proxy")
						return nil, errors.New("unexpected proxy dial")
					}
					return testRouteDial(origin.Listener.Addr().String())(ctx, network, addr)
				}
				_, err := r.Fetch(t.Context(), testRouteRequest())
				assertRouteError(t, err, tc.want)
				if n := calls.Load(); n != 1 {
					t.Errorf("origin requests = %d, want 1", n)
				}
			})
		}
	})

	t.Run("invalid certificate stops before proxy or cloud", func(t *testing.T) {
		origin := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			t.Error("origin request passed invalid certificate")
		}))
		t.Cleanup(origin.Close)
		t.Setenv(routeEnv, "http://127.0.0.1:1")
		r := testRouter(t, routeOptionalConfig(), true)
		r.Cloud = unexpectedCloud(t)
		var dials atomic.Int32
		r.dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
			dials.Add(1)
			if addr != routeIP+":443" {
				t.Error("invalid origin certificate dialed a proxy")
				return nil, errors.New("unexpected proxy dial")
			}
			return testRouteDial(origin.Listener.Addr().String())(ctx, network, addr)
		}
		req := testRouteRequest()
		req.URL = strings.Replace(req.URL, "http:", "https:", 1)
		_, err := r.Fetch(t.Context(), req)
		assertRouteError(t, err, Failed)
		if dials.Load() != 1 {
			t.Errorf("invalid TLS retried %d dials", dials.Load())
		}
	})

	t.Run("unapproved and nonpublic destinations are not dialed", func(t *testing.T) {
		for _, tc := range []struct {
			name, url, redirect string
		}{
			{name: "foreign host", url: "http://books.example.foreign.example/"},
			{name: "credentials", url: "http://user:secret-sentinel@books.example/"},
			{name: "approved name resolves to mixed public and private addresses", url: routeURL},
			{name: "redirect to a private address", url: routeURL, redirect: "http://private.example/"},
			{name: "redirect to a foreign host", url: routeURL, redirect: "http://foreign.example/"},
			{name: "same host rebinds to a private address on redirect", url: routeURL, redirect: "/next"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Setenv(routeEnv, "http://127.0.0.1:1")
				r := testRouter(t, routeOptionalConfig(), true)
				r.Cloud = unexpectedCloud(t)
				var dials, lookups atomic.Int32
				r.lookupIP = func(_ context.Context, _, host string) ([]netip.Addr, error) {
					if tc.redirect != "" && host == routeStore && lookups.Add(1) == 1 {
						return []netip.Addr{netip.MustParseAddr(routeIP)}, nil
					}
					return []netip.Addr{netip.MustParseAddr(routeIP), netip.MustParseAddr("127.0.0.1")}, nil
				}
				r.dial = func(context.Context, string, string) (net.Conn, error) {
					dials.Add(1)
					t.Error("a prohibited destination was dialed")
					return nil, errors.New("unexpected dial")
				}
				var wantDials int32
				if tc.redirect != "" {
					wantDials = 1
					origin := testRouteServer(t, func(w http.ResponseWriter, _ *http.Request) {
						w.Header().Set("Location", tc.redirect)
						w.WriteHeader(http.StatusFound)
					})
					r.dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
						if dials.Add(1) != 1 || addr != routeIP+":80" {
							t.Error("a prohibited redirect destination was dialed")
							return nil, errors.New("unexpected dial")
						}
						return testRouteDial(origin.Listener.Addr().String())(ctx, network, addr)
					}
				}
				req := testRouteRequest()
				req.Source.Hosts = append(req.Source.Hosts, "private.example")
				req.URL = tc.url
				_, err := r.Fetch(t.Context(), req)
				assertRouteError(t, err, Denied)
				if got := dials.Load(); got != wantDials {
					t.Errorf("dials = %d, want %d", got, wantDials)
				}
			})
		}
	})

	t.Run("https and socks5 proxy authentication failures are terminal and redacted", func(t *testing.T) {
		for _, scheme := range []string{"https", "socks5"} {
			t.Run(scheme, func(t *testing.T) {
				r := testRouter(t, routeRequiredConfig(), true)
				r.Cloud = unexpectedCloud(t)
				var proxyAddr string
				var calls atomic.Int32
				if scheme == "https" {
					server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
						calls.Add(1)
						if req.Header.Get("Proxy-Authorization") != routeAuth {
							t.Error("TLS proxy did not receive credentials")
						}
						w.WriteHeader(http.StatusProxyAuthRequired)
					}))
					t.Cleanup(server.Close)
					roots := x509.NewCertPool()
					roots.AddCert(server.Certificate())
					r.tlsConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
					proxyAddr = server.Listener.Addr().String()
				} else {
					proxyAddr = testSOCKSAuthReject(t, &calls)
				}
				t.Setenv(routeEnv, scheme+"://user:secret-sentinel@"+proxyAddr)
				r.dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
					if addr != proxyAddr {
						t.Error("route bypassed the configured proxy")
						return nil, errors.New("unexpected dial")
					}
					return (&net.Dialer{}).DialContext(ctx, network, addr)
				}
				var reports int
				r.ProxyResult = func(site, method string, outcome Outcome, authRejected bool) {
					reports++
					if site != routeStore || method != "http-proxy" || outcome != MissingConfig || !authRejected {
						t.Errorf("proxy result = %s %s %s %t", site, method, outcome, authRejected)
					}
				}
				_, err := r.Fetch(t.Context(), testRouteRequest())
				assertRouteError(t, err, MissingConfig)
				if n := calls.Load(); n != 1 || reports != 1 {
					t.Errorf("proxy requests = %d, reported attempts = %d; want 1 each", n, reports)
				}
			})
		}
	})

	t.Run("missing browser is reported even when cloud succeeds", func(t *testing.T) {
		r := testRouter(t, config.Config{Firecrawl: config.FirecrawlConfig{APIKey: "test-key"}}, true)
		r.Render = func(context.Context, Request) (Page, error) { return Page{}, ErrBrowserMissing }
		r.Cloud = func(_ context.Context, req Request) (Page, error) {
			return Page{HTML: "<p>rendered</p>", FinalURL: req.URL}, nil
		}
		req := testRouteRequest()
		req.Render = true
		page, err := r.Fetch(t.Context(), req)
		if err != nil || !page.BrowserMissing || page.HTML != "<p>rendered</p>" {
			t.Fatalf("missing browser signal lost: %+v, %v", page, err)
		}
		req.Source.Cloud = false
		page, err = r.Fetch(t.Context(), req)
		if !errors.Is(err, ErrBrowserMissing) || !page.BrowserMissing {
			t.Fatalf("missing browser not reported: %+v, %v", page, err)
		}
	})

	t.Run("unavailable browser can fall back without an installation warning", func(t *testing.T) {
		r := testRouter(t, config.Config{Firecrawl: config.FirecrawlConfig{APIKey: "test-key"}}, true)
		r.Render = func(context.Context, Request) (Page, error) {
			return Page{}, &FetchError{Outcome: MissingConfig}
		}
		r.Cloud = func(_ context.Context, req Request) (Page, error) {
			return Page{HTML: "<p>rendered</p>", FinalURL: req.URL}, nil
		}
		req := testRouteRequest()
		req.Render = true
		page, err := r.Fetch(t.Context(), req)
		if err != nil || page.BrowserMissing || page.HTML != "<p>rendered</p>" {
			t.Fatalf("unavailable browser gave wrong fallback or warning: %+v, %v", page, err)
		}
	})

	t.Run("a successful ambiguous page does not trigger a retry", func(t *testing.T) {
		origin := testRouteServer(t, func(w http.ResponseWriter, req *http.Request) {
			if req.URL.Path == "/blank" {
				return
			}
			_, _ = fmt.Fprint(w, `<div id="dynamic-results"></div>`)
		})
		t.Setenv(routeEnv, "http://127.0.0.1:1")
		r := testRouter(t, routeOptionalConfig(), true)
		r.dial = testRouteDial(origin.Listener.Addr().String())
		r.Cloud = unexpectedCloud(t)
		r.Render = func(_ context.Context, req Request) (Page, error) {
			if req.WaitFor != "#dynamic-results" {
				t.Errorf("wait selector = %q", req.WaitFor)
			}
			return Page{HTML: "<p>rendered</p>", FinalURL: req.URL}, nil
		}
		req := testRouteRequest()
		page, err := r.Fetch(t.Context(), req)
		if err != nil || !strings.Contains(page.HTML, "dynamic-results") {
			t.Fatalf("did not return ambiguous HTTP page to adapter: %+v, %v", page, err)
		}
		blank := req
		blank.URL = "http://books.example/blank"
		_, err = r.Fetch(t.Context(), blank)
		assertRouteError(t, err, Unverifiable)
		req.Render = true
		req.WaitFor = "#dynamic-results"
		page, err = r.Fetch(t.Context(), req)
		if err != nil || page.HTML != "<p>rendered</p>" {
			t.Fatalf("explicit render failed: %+v, %v", page, err)
		}
	})

	t.Run("declared Turkish encoding and response byte limit", func(t *testing.T) {
		origin := testRouteServer(t, func(w http.ResponseWriter, req *http.Request) {
			if req.URL.Path == "/oversized" {
				_, _ = fmt.Fprint(w, strings.Repeat("x", maxStoreBody+1))
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=windows-1254")
			_, _ = fmt.Fprint(w, "<p>\xddstanbul, \xdeiir</p>")
		})
		r := testRouter(t, config.Config{}, false)
		r.dial = testRouteDial(origin.Listener.Addr().String())
		req := testRouteRequest()
		page, err := r.Fetch(t.Context(), req)
		if err != nil || page.HTML != "<p>İstanbul, Şiir</p>" {
			t.Fatalf("incorrectly decoded page: %+v, %v", page, err)
		}
		req.URL = "http://books.example/oversized"
		_, err = r.Fetch(t.Context(), req)
		assertRouteError(t, err, Unverifiable)
	})
}

func TestRequestBudgets(t *testing.T) {
	for _, tc := range []struct {
		name       string
		want       int
		sameSite   bool
		siteLimit  int
		mixedModes bool
	}{
		{name: "global HTTP", want: 8},
		{name: "shared cloud and browser", want: 3, mixedModes: true},
		{name: "per source across routes", want: 2, sameSite: true, mixedModes: true},
		{name: "stricter source limit", want: 1, sameSite: true, siteLimit: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				entered := make(chan struct{}, 16)
				release := make(chan struct{})
				block := func(ctx context.Context) {
					entered <- struct{}{}
					select {
					case <-release:
					case <-ctx.Done():
					}
				}
				origin := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
					block(req.Context())
					_, _ = fmt.Fprint(w, "<p>origin</p>")
				}))
				cfg := config.Config{Firecrawl: config.FirecrawlConfig{APIKey: "test-key"}}
				if tc.mixedModes && !tc.sameSite {
					// The three occupied render slots include both browser routes and cloud.
					t.Setenv(routeEnv, "http://127.0.0.1:1")
					cfg.Sites = map[string]config.SiteConfig{"books1.example": {Proxy: "required", URLEnv: routeEnv}}
				}
				r := testRouter(t, cfg, true)
				r.dial = origin.Client().Transport.(*http.Transport).DialContext
				r.Render = func(ctx context.Context, req Request) (Page, error) {
					if (req.Source.Domain == "books1.example") != (req.proxyURL != "") {
						t.Error("render used a route other than its selected proxy policy")
					}
					if req.WaitFor == "cloud" {
						return Page{}, ErrBrowserMissing
					}
					block(ctx)
					return Page{HTML: "<p>browser</p>", FinalURL: req.URL}, ctx.Err()
				}
				r.Cloud = func(ctx context.Context, req Request) (Page, error) {
					block(ctx)
					return Page{HTML: "<p>cloud</p>", FinalURL: req.URL}, ctx.Err()
				}
				start := func(ctx context.Context, i int) <-chan error {
					result := make(chan error, 1)
					req := testRouteRequest()
					if !tc.sameSite {
						req.Source.Domain = fmt.Sprintf("books%d.example", i)
						req.Source.Hosts = []string{req.Source.Domain}
						req.URL = "http://" + req.Source.Domain + "/search"
					}
					req.Source.MaxConcurrent = tc.siteLimit
					req.Render = tc.mixedModes && (i%3 != 0 || !tc.sameSite)
					if i > 0 && i%2 == 0 && req.Render {
						req.WaitFor = "cloud"
					}
					go func() {
						_, err := r.Fetch(ctx, req)
						result <- err
					}()
					return result
				}
				released := false
				defer func() {
					if !released {
						close(release)
					}
				}()
				active := make([]<-chan error, tc.want)
				// Enter each active attempt before starting the next so the cloud
				// fallback, not just its preliminary browser attempt, occupies a slot.
				for i := range active {
					active[i] = start(t.Context(), i)
					synctest.Wait()
					select {
					case <-entered:
					default:
						t.Fatalf("request %d did not fill available slot", i)
					}
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				queued := start(ctx, tc.want)
				synctest.Wait()
				if len(entered) != 0 {
					t.Error("queued request exceeded its concurrency budget")
				}
				cancel()
				if err := <-queued; !errors.Is(err, context.Canceled) {
					t.Errorf("queued request = %v, want cancellation", err)
				}
				waiting := start(t.Context(), tc.want+1)
				synctest.Wait()
				select {
				case release <- struct{}{}:
				default:
					t.Fatal("active attempt did not hold its slot")
				}
				synctest.Wait()
				if len(entered) != 1 {
					t.Error("queued request did not start when a slot was released")
				}
				close(release)
				released = true
				for _, result := range append(active, waiting) {
					if err := <-result; err != nil {
						t.Errorf("eligible attempt returned %v", err)
					}
				}
			})
		})
	}
}

func testRouter(t *testing.T, cfg config.Config, cloud bool) *Router {
	t.Helper()
	r := NewRouter(cfg, cloud)
	r.lookupIP = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr(routeIP)}, nil
	}
	t.Cleanup(func() {
		if err := r.Close(); err != nil {
			t.Errorf("closing router: %v", err)
		}
	})
	return r
}

func testRouteRequest() Request {
	return Request{
		Source: Source{
			Domain: routeStore, Hosts: []string{routeStore}, Support: Supported,
			Permitted: true, Implemented: true, HTTP: true, Render: true, Cloud: true,
		},
		URL: routeURL,
	}
}

func routeOptionalConfig() config.Config {
	return config.Config{
		Proxy:     config.ProxyConfig{Enabled: true, URLEnv: routeEnv},
		Firecrawl: config.FirecrawlConfig{APIKey: "test-key"},
	}
}

func routeRequiredConfig() config.Config {
	return config.Config{
		Sites:     map[string]config.SiteConfig{routeStore: {Proxy: "required", URLEnv: routeEnv}},
		Firecrawl: config.FirecrawlConfig{APIKey: "test-key"},
	}
}

func unexpectedCloud(t *testing.T) FetchFunc {
	return func(context.Context, Request) (Page, error) {
		t.Error("policy unexpectedly contacted cloud")
		return Page{}, errors.New("unexpected cloud request")
	}
}

func assertRouteError(t *testing.T, err error, want Outcome) {
	t.Helper()
	var fetchErr *FetchError
	if !errors.As(err, &fetchErr) || fetchErr.Outcome != want {
		t.Fatalf("error = %v, want outcome %s", err, want)
	}
	for err != nil {
		for _, secret := range []string{"secret-sentinel", "query-sentinel", routeAuth} {
			if strings.Contains(err.Error(), secret) {
				t.Error("transport error exposed credentials or a request URL")
			}
		}
		err = errors.Unwrap(err)
	}
}

func testRouteServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

func testRouteDial(addr string) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
}

func testRouteTunnel(t *testing.T, w http.ResponseWriter, respond func(*http.Request, io.Writer)) {
	t.Helper()
	conn, rw, err := w.(http.Hijacker).Hijack()
	if err != nil {
		t.Errorf("hijack proxy connection: %v", err)
		return
	}
	defer func() { _ = conn.Close() }()
	if _, err := io.WriteString(conn, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		t.Errorf("confirm proxy tunnel: %v", err)
		return
	}
	origin, err := http.ReadRequest(rw.Reader)
	if err != nil {
		t.Errorf("read tunneled request: %v", err)
		return
	}
	defer func() { _ = origin.Body.Close() }()
	respond(origin, conn)
}

func testSOCKSAuthReject(t *testing.T, calls *atomic.Int32) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		if err := conn.SetDeadline(time.Now().Add(time.Second)); err != nil {
			t.Error(err)
			return
		}
		calls.Add(1)
		var header [2]byte
		read := func(buf []byte) bool {
			if _, err := io.ReadFull(conn, buf); err != nil {
				t.Errorf("reading SOCKS5 exchange: %v", err)
				return false
			}
			return true
		}
		if !read(header[:]) || !read(make([]byte, int(header[1]))) {
			return
		}
		if _, err := conn.Write([]byte{5, 2}); err != nil {
			t.Error(err)
			return
		}
		if !read(header[:]) {
			return
		}
		user := make([]byte, header[1])
		if !read(user) || !read(header[:1]) {
			return
		}
		pass := make([]byte, header[0])
		if !read(pass) {
			return
		}
		if string(user) != "user" || string(pass) != "secret-sentinel" {
			t.Error("SOCKS5 proxy did not receive configured credentials")
		}
		if _, err := conn.Write([]byte{1, 1}); err != nil {
			t.Error(err)
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		<-done
	})
	return ln.Addr().String()
}
