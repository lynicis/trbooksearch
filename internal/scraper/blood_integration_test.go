//go:build integration

package scraper

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// TestBloodEndToEnd qualifies the provisioned external service, not vendor sites.
// The independent observer must report origin, proxy, and worker-network observations
// from outside the Blood sandbox. A report from the render service itself is not evidence.
func TestBloodEndToEnd(t *testing.T) {
	if os.Getenv("TRBOOKSEARCH_BLOOD_INTEGRATION") != "1" {
		t.Skip("requires explicitly provisioned HTTPS fixture, enforcing proxy, and egress observer")
	}
	base, token := isolatedBloodConfig()
	proxyURL, proxyErr := parseStoreProxy(os.Getenv("TRBOOKSEARCH_BLOOD_TEST_PROXY_URL"))
	observerBase := bloodHTTPSOrigin(os.Getenv("TRBOOKSEARCH_BLOOD_TEST_OBSERVER_URL"))
	observerToken := os.Getenv("TRBOOKSEARCH_BLOOD_TEST_OBSERVER_TOKEN")
	proofPath := os.Getenv(isolatedBloodProofEnv)
	fixture, err := url.Parse(os.Getenv("TRBOOKSEARCH_BLOOD_TEST_FIXTURE_URL"))
	if err != nil || fixture.Scheme != "https" || fixture.Hostname() == "" || fixture.User != nil || fixture.Fragment != "" {
		t.Fatal("set a controlled HTTPS fixture URL")
	}
	if base == "" || proxyErr != nil || proofPath == "" || observerBase == "" || observerToken == "" ||
		observerBase == base || "https://"+fixture.Host == base || "https://"+fixture.Host == observerBase {
		t.Fatal("configure distinct control, fixture, and observer origins, proxy URL, tokens, and proof path")
	}
	proxy := proxyURL.String()
	if _, err := os.Stat(proofPath); !os.IsNotExist(err) {
		t.Fatal("set proof path to a new file in an existing private directory")
	}
	ctx, cancel := context.WithTimeout(t.Context(), bloodRenderLimit)
	defer cancel()
	client, err := isolatedBloodHTTPClient("")
	if err != nil {
		t.Fatal("cannot configure integration TLS trust")
	}
	defer client.CloseIdleConnections()
	pin := qualifyBloodTLSPeer(t, ctx, client, base, token)
	controlClient, err := isolatedBloodHTTPClient(pin)
	if err != nil {
		t.Fatal("cannot pin provisioned render peer")
	}
	defer controlClient.CloseIdleConnections()
	var rawNonce [16]byte
	if _, err := rand.Read(rawNonce[:]); err != nil {
		t.Fatal("cannot generate integration nonce")
	}
	nonce := hex.EncodeToString(rawNonce[:])
	query := fixture.Query()
	query.Set("nonce", nonce)
	fixture.RawQuery = query.Encode()
	target := Request{
		Source: Source{Domain: fixture.Hostname(), Hosts: []string{fixture.Hostname()}},
		URL:    fixture.String(), Render: true, WaitFor: "#blood-proof", proxyURL: proxy,
	}
	control := bloodControl{client: controlClient, base: base, token: token}
	page, err := control.render(ctx, target, "blood-proxy")
	if err != nil {
		t.Fatalf("provisioned render failed: %v", err)
	}
	if !strings.Contains(page.HTML, `<p id="blood-proof">rendered-`+nonce+`</p>`) {
		t.Fatal("no nonce-bearing DOM produced by JavaScript")
	}
	verifyBloodObservations(t, ctx, client, observerBase, observerToken, nonce)
	proof := isolatedBloodProof{
		Version: 1, Endpoint: base, PeerSPKI: pin, ProxyBinding: bloodProxyBinding(token, proxy), VerifiedAt: time.Now().UTC(),
	}
	file, err := os.OpenFile(proofPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatal("cannot create proof file")
	}
	writeErr := json.NewEncoder(file).Encode(proof)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(proofPath)
		t.Fatal("cannot write proof file")
	}
}

func qualifyBloodTLSPeer(t *testing.T, ctx context.Context, client *http.Client, base, token string) string {
	t.Helper()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/ready", nil)
	if err != nil {
		t.Fatal("invalid render readiness URL")
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal("cannot reach control endpoint")
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatal("control endpoint must require authentication even for readiness")
	}
	request, err = http.NewRequestWithContext(ctx, http.MethodGet, base+"/ready", nil)
	if err != nil {
		t.Fatal("invalid render readiness URL")
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err = client.Do(request)
	if err != nil {
		t.Fatal("cannot reach authenticated readiness endpoint")
	}
	defer response.Body.Close()
	var state struct{ Ready bool }
	if response.StatusCode != http.StatusOK || response.TLS == nil || len(response.TLS.PeerCertificates) == 0 ||
		!decodeBloodJSON(response.Body, &state, 4096) || !state.Ready {
		t.Fatal("control endpoint did not establish authenticated TLS readiness")
	}
	return bloodSPKIPin(response.TLS.PeerCertificates[0])
}

func verifyBloodObservations(t *testing.T, ctx context.Context, client *http.Client, base, token, nonce string) {
	t.Helper()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/observation?nonce="+nonce, nil)
	if err != nil {
		t.Fatal("invalid observation endpoint")
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := client.Do(request)
	if err != nil {
		t.Fatal("independent egress observation unavailable")
	}
	defer response.Body.Close()
	var observation struct {
		Version                   int    `json:"version"`
		Nonce                     string `json:"nonce"`
		ProxiedHTTPSRequests      int    `json:"proxied_https_requests"`
		DirectAttemptsBlocked     int    `json:"direct_attempts_blocked"`
		ProhibitedAttemptsBlocked int    `json:"prohibited_attempts_blocked"`
		DirectHTTPSRequests       *int   `json:"direct_https_requests"`
		ProhibitedHTTPSRequests   *int   `json:"prohibited_https_requests"`
		ActiveJobs                *int   `json:"active_jobs"`
	}
	if response.StatusCode != http.StatusOK || !decodeBloodJSON(response.Body, &observation, 4096) {
		t.Fatal("no valid independent egress observation")
	}
	if observation.Version != 1 || observation.Nonce != nonce || observation.ProxiedHTTPSRequests < 1 ||
		observation.DirectAttemptsBlocked < 1 || observation.ProhibitedAttemptsBlocked < 1 {
		t.Fatal("missing observed HTTPS proxied render or positive evidence of egress enforcement")
	}
	for _, count := range []*int{observation.DirectHTTPSRequests, observation.ProhibitedHTTPSRequests, observation.ActiveJobs} {
		if count == nil || *count != 0 {
			t.Fatal("direct or prohibited request reached its origin, or job cleanup has not finished")
		}
	}
}
