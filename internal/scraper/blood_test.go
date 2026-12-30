package scraper

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func browserTestRequest() Request {
	return Request{
		Source: Source{Domain: "books.example", Hosts: []string{"books.example"}},
		URL:    "https://books.example/search",
		Render: true,
	}
}

func TestBloodLifecycle(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("fake native browser requires a POSIX process group")
	}

	t.Run("missing executable", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		var browser Browser
		t.Cleanup(func() { _ = browser.Close() })
		if _, err := browser.Render(t.Context(), browserTestRequest()); !errors.Is(err, ErrBrowserMissing) {
			t.Fatalf("missing executable: got %v", err)
		}
	})

	t.Run("lazy single owner and separate jobs", func(t *testing.T) {
		state := installBloodTestProcess(t, "serve")
		var unused Browser
		if err := unused.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(state); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("closing unused browser started a process: %v", err)
		}

		var browser Browser
		t.Cleanup(func() { _ = browser.Close() })
		results := make(chan error, 3)
		start := make(chan struct{})
		for i := range 3 {
			go func() {
				<-start
				request := browserTestRequest()
				request.URL += fmt.Sprintf("?job=%d", i)
				page, err := browser.Render(t.Context(), request)
				if err == nil && (page.FinalURL != request.URL || page.HTML != "<p>fresh job</p>") {
					err = errors.New("not a fresh rendered page")
				}
				results <- err
			}()
		}
		close(start)
		for range 3 {
			if err := <-results; err != nil {
				t.Fatal(err)
			}
		}
		address := bloodTestProcessAddress(t, state)
		if err := browser.Close(); err != nil {
			t.Fatal(err)
		}
		assertBloodTestProcessStopped(t, address)
	})

	t.Run("startup failure leaves no owned listener", func(t *testing.T) {
		state := installBloodTestProcess(t, "unready")
		var browser Browser
		t.Cleanup(func() { _ = browser.Close() })
		if _, err := browser.Render(t.Context(), browserTestRequest()); err == nil || errors.Is(err, ErrBrowserMissing) {
			t.Fatalf("unready executable: got %v", err)
		}
		assertBloodTestProcessStopped(t, bloodTestProcessAddress(t, state))
	})

	t.Run("cancel closes request and close reaps process", func(t *testing.T) {
		state := installBloodTestProcess(t, "serve")
		var browser Browser
		t.Cleanup(func() { _ = browser.Close() })
		if _, err := browser.Render(t.Context(), browserTestRequest()); err != nil {
			t.Fatal(err)
		}
		address := bloodTestProcessAddress(t, state)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		results := make(chan error, 1)
		go func() {
			request := browserTestRequest()
			request.URL += "?hold=1"
			_, err := browser.Render(ctx, request)
			results <- err
		}()
		waitForBloodTestSignal(t, state+"-held")
		cancel()
		if err := <-results; !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled job: got %v", err)
		}
		waitForBloodTestSignal(t, state+"-canceled")
		if err := browser.Close(); err != nil {
			t.Fatal(err)
		}
		assertBloodTestProcessStopped(t, address)
	})
}

func TestBloodReadyProbe(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       int
	}{
		{"ready", `{"ready":true}`, http.StatusOK},
		{"still starting", `{"ready":false}`, http.StatusServiceUnavailable},
		{"missing flag", `{}`, http.StatusUnprocessableEntity},
		{"malformed response", `{"ready":`, http.StatusUnprocessableEntity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Header.Get("Authorization") != "Bearer ready-fixture-token" {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				_, _ = fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			control := bloodControl{client: server.Client(), base: server.URL, token: "ready-fixture-token"}
			status, err := control.readyProbe(t.Context(), control.token)
			if err != nil || status != tc.want {
				t.Fatalf("readiness = %d, %v; want %d", status, err, tc.want)
			}
		})
	}
}

func installBloodTestProcess(t *testing.T, mode string) string {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	state := filepath.Join(dir, "started")
	quote := func(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'" }
	script := "#!/bin/sh\nexec " + quote(executable) + " -test.run=^TestBloodTestProcess$ -- " +
		quote(state) + " " + quote(mode) + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "blood-browser"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("BLOOD_BROWSER_TOKEN", "user-browser-token-must-not-be-reused")
	t.Setenv("HTTPS_PROXY", "http://secret:ambient-proxy@127.0.0.1:1")
	return state
}

func TestBloodTestProcess(t *testing.T) {
	i := slices.Index(os.Args, "--")
	if i < 0 || len(os.Args) < i+4 || os.Args[i+3] != "serve" {
		return
	}
	state, mode, args := os.Args[i+1], os.Args[i+2], os.Args[i+3:]
	position := slices.Index(args, "--port")
	token := os.Getenv("BLOOD_BROWSER_TOKEN")
	if position < 0 || position+1 >= len(args) || len(token) < 32 || strings.HasPrefix(token, "user-browser-") ||
		strings.Contains(strings.Join(args, " "), token) || slices.Contains(args, "--allow-private-networks") ||
		os.Getenv("HTTPS_PROXY") != "" {
		t.Fatal("unsafe startup parameters")
	}
	address := "127.0.0.1:" + args[position+1]
	listener, err := net.Listen("tcp4", address)
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(state, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = fmt.Fprintln(file, address)
	if closeErr := file.Close(); err != nil || closeErr != nil {
		t.Fatal("cannot record child listener")
	}
	var cookies sync.Map
	_ = http.Serve(listener, http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if request.URL.Path == "/ready" {
			w.Header().Set("Content-Type", "application/json")
			if mode == "unready" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_, _ = fmt.Fprint(w, `{"ready":true}`)
			return
		}
		if request.URL.Path != "/v1/html" || request.Method != http.MethodPost {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var job struct {
			URL, Session, Proxy string
			JSON                bool
			Block               []string
		}
		if err := json.NewDecoder(request.Body).Decode(&job); err != nil || !job.JSON || job.Proxy != "" ||
			!slices.Contains(job.Block, "image") || !slices.Contains(job.Block, "font") ||
			!slices.Contains(job.Block, "media") {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		content := "<p>fresh job</p>"
		if job.Session != "" {
			if _, loaded := cookies.LoadOrStore(job.Session, true); loaded {
				content = "<p>inherited cookie</p>"
			}
		}
		if strings.HasSuffix(job.URL, "?hold=1") {
			_ = os.WriteFile(state+"-held", nil, 0o600)
			<-request.Context().Done()
			_ = os.WriteFile(state+"-canceled", nil, 0o600)
			return
		}
		bloodTestHTML(w, job.URL, content, http.StatusOK)
	}))
}

func waitForBloodTestSignal(t *testing.T, path string) {
	t.Helper()
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, err := os.Stat(path); err == nil {
			return
		}
		select {
		case <-timer.C:
			t.Fatal("browser did not observe job state change: " + filepath.Base(path))
		case <-ticker.C:
		}
	}
}

func bloodTestProcessAddress(t *testing.T, state string) string {
	t.Helper()
	data, err := os.ReadFile(state)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Fields(string(data))
	if len(lines) != 1 {
		t.Fatalf("browser started %d services", len(lines))
	}
	return lines[0]
}

func assertBloodTestProcessStopped(t *testing.T, address string) {
	t.Helper()
	if conn, err := net.DialTimeout("tcp4", address, 100*time.Millisecond); err == nil {
		_ = conn.Close()
		t.Fatal("owned browser process still listening")
	}
}

func bloodTestHTML(w http.ResponseWriter, finalURL, content string, status int) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"url": finalURL, "content": content, "status": status,
		"content_type": "text/html; charset=utf-8", "request_id": "1", "title": "fixture", "notes": []string{},
	})
}

func TestIsolatedRender(t *testing.T) {
	request := browserTestRequest()
	request.proxyURL = "http://proxy-user:proxy-secret@proxy.example:3128"
	const token = "isolated-control-secret-for-test"
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		calls.Add(1)
		var job struct{ URL, Proxy, Session string }
		if req.URL.Path != "/v1/html" || req.Header.Get("Authorization") != "Bearer "+token ||
			json.NewDecoder(req.Body).Decode(&job) != nil || job.Proxy != request.proxyURL || job.Session != "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case strings.HasSuffix(job.URL, "?redirect=1"):
			w.Header().Set("Location", "/forwarded-control")
			w.WriteHeader(http.StatusTemporaryRedirect)
		case strings.HasSuffix(job.URL, "?offsite=1"):
			bloodTestHTML(w, "https://prohibited.example/search", "<p>wrong destination</p>", http.StatusOK)
		case strings.HasSuffix(job.URL, "?challenge-ok=1"):
			bloodTestHTML(w, job.URL, "<title>Just a moment...</title>", http.StatusOK)
		case strings.HasSuffix(job.URL, "?challenge-unavailable=1"):
			bloodTestHTML(w, job.URL, "<title>Just a moment...</title>", http.StatusServiceUnavailable)
		case strings.HasSuffix(job.URL, "?error=1"):
			w.WriteHeader(http.StatusBadGateway)
			_, _ = fmt.Fprint(w, `{"error":{"code":"tls_failed","message":"proxy-secret"}}`)
		default:
			bloodTestHTML(w, job.URL, "<p>isolated</p>", http.StatusOK)
		}
	}))
	t.Cleanup(server.Close)
	t.Setenv("TRBOOKSEARCH_BLOOD_ISOLATED_URL", server.URL)
	t.Setenv("TRBOOKSEARCH_BLOOD_ISOLATED_TOKEN", token)
	t.Setenv("TRBOOKSEARCH_BLOOD_ISOLATED_CA_FILE", writeBloodTestCertificate(t, server.Certificate().Raw))
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	path := filepath.Join(t.TempDir(), "proof.json")
	t.Setenv("TRBOOKSEARCH_BLOOD_ISOLATED_PROOF", path)

	var browser Browser
	t.Cleanup(func() { _ = browser.Close() })
	if _, err := browser.Render(t.Context(), request); !isBloodMissingConfig(err) {
		t.Fatalf("missing proof: got %v", err)
	}
	proof := isolatedBloodProof{
		Version: 1, Endpoint: server.URL, PeerSPKI: bloodSPKIPin(server.Certificate()),
		ProxyBinding: bloodProxyBinding(token, request.proxyURL), VerifiedAt: time.Now().UTC(),
	}
	writeProof := func(value isolatedBloodProof) {
		t.Helper()
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	invalid := proof
	invalid.ProxyBinding = bloodProxyBinding(token, "http://other.example:3128")
	writeProof(invalid)
	if _, err := browser.Render(t.Context(), request); !isBloodMissingConfig(err) {
		t.Fatalf("mismatched proxy proof: got %v", err)
	}
	invalid = proof
	invalid.VerifiedAt = time.Now().Add(-8 * 24 * time.Hour)
	writeProof(invalid)
	if _, err := browser.Render(t.Context(), request); !isBloodMissingConfig(err) {
		t.Fatalf("expired proof: got %v", err)
	}
	invalid = proof
	invalid.PeerSPKI = strings.Repeat("0", 64)
	writeProof(invalid)
	_, err := browser.Render(t.Context(), request)
	var denied *FetchError
	if !errors.As(err, &denied) || denied.Outcome != Denied || denied.Retryable {
		t.Fatalf("mismatched TLS peer: got %v", err)
	}
	if n := calls.Load(); n != 0 {
		t.Fatalf("unproven endpoint received %d jobs", n)
	}

	writeProof(proof)
	page, err := browser.Render(t.Context(), request)
	if err != nil || page.HTML != "<p>isolated</p>" || page.FinalURL != request.URL {
		t.Fatalf("proven isolated endpoint: got %+v, %v", page, err)
	}
	for _, outcome := range []struct {
		name string
		want Outcome
	}{
		{name: "redirect", want: Unverifiable},
		{name: "offsite", want: Denied},
		{name: "challenge-ok", want: Denied},
		{name: "challenge-unavailable", want: Denied},
		{name: "error", want: Denied},
	} {
		t.Run(outcome.name, func(t *testing.T) {
			job := request
			job.URL += "?" + outcome.name + "=1"
			before := calls.Load()
			_, err := browser.Render(t.Context(), job)
			var fetch *FetchError
			if !errors.As(err, &fetch) || fetch.Outcome != outcome.want || fetch.Retryable ||
				strings.Contains(err.Error(), "proxy-secret") || strings.Contains(err.Error(), token) {
				t.Fatalf("expected sanitized terminal %s, got %v", outcome.want, err)
			}
			if calls.Load() != before+1 {
				t.Fatal("renderer followed a control redirect or retried")
			}
		})
	}
}

func writeBloodTestCertificate(t *testing.T, der []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "operator-ca.pem")
	data := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func isBloodMissingConfig(err error) bool {
	var fetch *FetchError
	return errors.As(err, &fetch) && fetch.Outcome == MissingConfig
}
