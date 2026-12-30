package scraper

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lynicis/trbooksearch/internal/config"
)

func firecrawlTestRequest() Request {
	return Request{
		Source: Source{
			Domain: "store.example", Hosts: []string{"store.example", "www.store.example"},
			Support: Supported, Permitted: true, Implemented: true, HTTP: true, Cloud: true,
		},
		URL: "https://store.example/search?q=book",
	}
}

func TestFirecrawlFetch(t *testing.T) {
	const key = "fc-test-key"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v2/scrape" || r.Header.Get("Content-Type") != "application/json" {
			t.Error("expected a JSON POST to /v2/scrape")
		}
		if r.Header.Get("Authorization") != "Bearer "+key || r.Header.Get("Cookie") != "" || r.Header.Get("Proxy-Authorization") != "" {
			t.Error("provider request is not using provider-only authentication")
		}
		var body map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error("invalid provider request payload")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var timeout int64
		if err := json.Unmarshal(body["timeout"], &timeout); err != nil || timeout < 1000 || timeout > 7000 {
			t.Errorf("provider timeout = %d ms, want remaining caller time within 1000–7000 ms", timeout)
		}
		if string(body["url"]) != `"https://store.example/search?q=book"` ||
			string(body["formats"]) != `["rawHtml"]` || string(body["waitFor"]) != `"#results"` {
			t.Error("public store URL, raw HTML format, or selector missing")
		}
		for _, field := range []string{"headers", "cookies", "actions"} {
			if _, sent := body[field]; sent {
				t.Errorf("sent unrelated store setting %q to provider", field)
			}
		}
		if string(body["proxy"]) != `"basic"` || string(body["maxAge"]) != "0" || string(body["storeInCache"]) != "false" {
			t.Error("provider may upgrade its tier, serve stale data, or cache the search")
		}
		_, _ = fmt.Fprint(w, `{"success":true,"data":{"rawHtml":"<p>book result</p>","metadata":{"sourceURL":"https://store.example/search?q=book","url":"https://www.store.example/search?q=book","statusCode":200}}}`)
	}))
	defer server.Close()
	client := NewFirecrawlClient(key, server.URL+"/")
	defer client.http.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(t.Context(), 7*time.Second)
	defer cancel()
	req := firecrawlTestRequest()
	req.URL += "#private-fragment"
	req.Render, req.WaitFor = true, "#results"
	page, err := client.Fetch(ctx, req)
	if err != nil || page.HTML != "<p>book result</p>" || page.FinalURL != "https://www.store.example/search?q=book" || page.Method != "firecrawl" {
		t.Fatalf("Fetch did not return the provider's observed page: %+v, %v", page, err)
	}
}

func TestFirecrawlErrors(t *testing.T) {
	const secret = "synthetic-provider-secret"
	tests := []struct {
		name      string
		status    int
		body      string
		outcome   Outcome
		retryable bool
	}{
		{"provider credentials", 401, secret, MissingConfig, false},
		{"provider credits", 402, secret, MissingConfig, false},
		{"provider denial", 403, secret, Denied, false},
		{"provider rate limit", 429, secret, RateLimited, false},
		{"provider unavailable", 503, secret, Failed, true},
		{"HTTP timeout", 408, secret, Timeout, true},
		{"provider timeout", 400, `{"success":false,"code":"SCRAPE_TIMEOUT","error":"` + secret + `"}`, Timeout, true},
		{"provider rate limit code", 200, `{"success":false,"code":"RATE_LIMITED","error":"` + secret + `"}`, RateLimited, false},
		{"provider scrape failure", 200, `{"success":false,"error":"` + secret + `"}`, Failed, false},
		{"origin denied", 200, `{"success":true,"data":{"rawHtml":"<p>book</p>","metadata":{"statusCode":403}}}`, Denied, false},
		{"origin rate limit", 200, `{"success":true,"data":{"rawHtml":"<p>book</p>","metadata":{"statusCode":429}}}`, RateLimited, false},
		{"challenge", 200, `{"success":true,"data":{"rawHtml":"<title>Just a moment...</title>","metadata":{"url":"https://store.example/","statusCode":200}}}`, Unverifiable, false},
		{"blank", 200, `{"success":true,"data":{"rawHtml":" \t\n","metadata":{"url":"https://store.example/","statusCode":200}}}`, Unverifiable, false},
		{"invalid JSON", 200, secret, Unverifiable, false},
		{"trailing JSON", 200, `{"success":true,"data":{"rawHtml":"<p>book</p>","metadata":{"url":"https://store.example/","statusCode":200}}}{}`, Unverifiable, false},
		{"missing final URL", 200, `{"success":true,"data":{"rawHtml":"<p>book</p>","metadata":{"sourceURL":"https://store.example/","statusCode":200}}}`, Unverifiable, false},
		{"missing origin status", 200, `{"success":true,"data":{"rawHtml":"<p>book</p>","metadata":{"url":"https://store.example/"}}}`, Unverifiable, false},
		{"off-site redirect", 200, `{"success":true,"data":{"rawHtml":"<p>book</p>","metadata":{"url":"https://unapproved.example/","statusCode":200}}}`, Denied, false},
		{"TLS downgrade", 200, `{"success":true,"data":{"rawHtml":"<p>book</p>","metadata":{"url":"http://store.example/","statusCode":200}}}`, Denied, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			client := NewFirecrawlClient(secret, server.URL)
			defer client.http.CloseIdleConnections()
			page, err := client.Fetch(t.Context(), firecrawlTestRequest())
			var fetchErr *FetchError
			if !errors.As(err, &fetchErr) || fetchErr.Outcome != tc.outcome || fetchErr.Retryable != tc.retryable {
				t.Fatalf("Fetch error = %v, want %s (retryable: %t)", err, tc.outcome, tc.retryable)
			}
			if strings.Contains(fmt.Sprintf("%v %v", err, errors.Unwrap(err)), secret) || page.HTML != "" || page.FinalURL != "" {
				t.Fatal("failed retrieval exposed untrusted data")
			}
			if got := calls.Load(); got != 1 {
				t.Fatalf("sent %d provider requests for one attempt", got)
			}
		})
	}
}

func TestFirecrawlOversizeResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"success":true,"data":{"rawHtml":"<p>book</p>","metadata":{"url":"https://store.example/","statusCode":200}}}`)
		w.(http.Flusher).Flush()
		// A valid prefix is not permission to accept an unbounded response.
		block := strings.Repeat(" ", 64<<10)
		for range 160 {
			if _, err := io.WriteString(w, block); err != nil {
				return
			}
		}
	}))
	defer server.Close()
	client := NewFirecrawlClient("key", server.URL)
	defer client.http.CloseIdleConnections()
	_, err := client.Fetch(t.Context(), firecrawlTestRequest())
	var fetchErr *FetchError
	if !errors.As(err, &fetchErr) || fetchErr.Outcome != Unverifiable {
		t.Fatalf("oversize response error = %v, want unverifiable", err)
	}
}

func TestCloudFallback(t *testing.T) {
	t.Run("missing provider key keeps cloud unavailable and local sites working", func(t *testing.T) {
		for _, key := range []string{"", "   "} {
			origin := testRouteServer(t, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprint(w, "<p>local result</p>")
			})
			r := testRouter(t, config.Config{Firecrawl: config.FirecrawlConfig{APIKey: key}}, true)
			if r.Cloud != nil {
				t.Fatal("router exposed a cloud route without a provider key")
			}
			r.dial = testRouteDial(origin.Listener.Addr().String())

			page, err := r.Fetch(t.Context(), testRouteRequest())
			if err != nil || page.HTML != "<p>local result</p>" || page.Method != "http" {
				t.Fatalf("HTTP site broke without cloud: %+v, %v", page, err)
			}

			r.Render = func(_ context.Context, req Request) (Page, error) {
				return Page{HTML: "<p>rendered locally</p>", FinalURL: req.URL}, nil
			}
			renderReq := testRouteRequest()
			renderReq.Render = true
			page, err = r.Fetch(t.Context(), renderReq)
			if err != nil || page.HTML != "<p>rendered locally</p>" || page.Method != "blood" {
				t.Fatalf("browser site broke without cloud: %+v, %v", page, err)
			}
		}
	})

	t.Run("eligible source without consent never reaches the provider", func(t *testing.T) {
		provider := testRouteServer(t, func(http.ResponseWriter, *http.Request) {
			t.Error("cloud was contacted without per-source consent")
		})
		client := NewFirecrawlClient("key", provider.URL)
		t.Cleanup(client.http.CloseIdleConnections)
		req := firecrawlTestRequest()
		req.Source.Cloud = false
		_, err := client.Fetch(t.Context(), req)
		assertRouteError(t, err, Denied)
	})
}

func TestFirecrawlRefusesUnsafeRequests(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer server.Close()
	tests := []struct {
		name    string
		key     string
		apiURL  string
		alter   func(*Request)
		outcome Outcome
	}{
		{"missing key", " ", server.URL, nil, MissingConfig},
		{"plaintext provider", "key", "http://192.0.2.1", nil, MissingConfig},
		{"credentials in provider URL", "key", strings.Replace(server.URL, "://", "://user:secret@", 1), nil, MissingConfig},
		{"no source consent", "key", server.URL, func(req *Request) { req.Source.Cloud = false }, Denied},
		{"restricted source", "key", server.URL, func(req *Request) { req.Source.Support = Restricted }, Denied},
		{"private route state", "key", server.URL, func(req *Request) { req.proxyURL = "http://user:secret@proxy.example" }, Denied},
		{"store credentials", "key", server.URL, func(req *Request) { req.URL = "https://user:secret@store.example/" }, Denied},
		{"store session", "key", server.URL, func(req *Request) { req.URL += "&%53essionId=secret" }, Denied},
		{"path session", "key", server.URL, func(req *Request) { req.URL = "https://store.example/catalog;jsessionid=secret" }, Denied},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := firecrawlTestRequest()
			if tc.alter != nil {
				tc.alter(&req)
			}
			client := NewFirecrawlClient(tc.key, tc.apiURL)
			defer client.http.CloseIdleConnections()
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			_, err := client.Fetch(ctx, req)
			var fetchErr *FetchError
			if !errors.As(err, &fetchErr) || fetchErr.Outcome != tc.outcome {
				t.Fatalf("Fetch error = %v, want %s", err, tc.outcome)
			}
		})
	}
	if calls.Load() != 0 {
		t.Fatal("an unsafe request reached the provider")
	}
}

func TestFirecrawlDoesNotFollowRedirects(t *testing.T) {
	var redirectCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/scrape" {
			http.Redirect(w, r, "/receive", http.StatusTemporaryRedirect)
			return
		}
		redirectCalls.Add(1)
	}))
	defer server.Close()
	client := NewFirecrawlClient("secret", server.URL)
	defer client.http.CloseIdleConnections()
	_, err := client.Fetch(t.Context(), firecrawlTestRequest())
	var fetchErr *FetchError
	if !errors.As(err, &fetchErr) || fetchErr.Outcome != Denied || redirectCalls.Load() != 0 {
		t.Fatalf("provider redirect was not rejected: %v", err)
	}
}

func TestFirecrawlRefusesBudgetBelowProviderMinimum(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("sent a paid request without enough remaining provider time")
	}))
	defer server.Close()
	client := NewFirecrawlClient("key", server.URL)
	defer client.http.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	_, err := client.Fetch(ctx, firecrawlTestRequest())
	var fetchErr *FetchError
	if !errors.As(err, &fetchErr) || fetchErr.Outcome != Timeout || fetchErr.Retryable {
		t.Fatalf("Fetch error = %v, want non-retryable timeout", err)
	}
}

func TestFirecrawlCancellation(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"success":true,`)
		w.(http.Flusher).Flush()
		close(started)
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer server.Close()
	defer close(release)
	client := NewFirecrawlClient("key", server.URL)
	defer client.http.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := client.Fetch(ctx, firecrawlTestRequest())
		done <- err
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("provider request did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Fetch error = %v, want caller cancellation", err)
		}
	case <-time.After(time.Second):
		t.Fatal("provider request did not stop after caller cancellation")
	}
}
