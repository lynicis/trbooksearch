//go:build integration

package scraper

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/lynicis/trbooksearch/internal/config"
)

// The caller must control the public fixture and permit Firecrawl to fetch it.
// Its response must contain trbooksearch-cloud-proof-<nonce> for the nonce query parameter.
func TestCloudEndToEnd(t *testing.T) {
	if os.Getenv("TRBOOKSEARCH_FIRECRAWL_INTEGRATION") != "1" {
		t.Skip("requires explicit consent for paid Firecrawl requests and an authorized public fixture")
	}
	key := strings.TrimSpace(os.Getenv("FIRECRAWL_API_KEY"))
	if key == "" {
		t.Fatal("set FIRECRAWL_API_KEY to run the paid integration test")
	}
	fixture, err := url.Parse(os.Getenv("TRBOOKSEARCH_FIRECRAWL_TEST_URL"))
	if err != nil || fixture.Scheme != "https" || fixture.Hostname() == "" || fixture.User != nil ||
		fixture.Fragment != "" || fixture.RawQuery != "" || fixture.ForceQuery || fixture.Path == "" || fixture.Path == "/" {
		t.Fatal("set TRBOOKSEARCH_FIRECRAWL_TEST_URL to a dedicated, controlled public HTTPS fixture")
	}

	var nonceBytes [16]byte
	if _, err := rand.Read(nonceBytes[:]); err != nil {
		t.Fatal("cannot generate integration nonce")
	}
	nonce := hex.EncodeToString(nonceBytes[:])
	fixture.RawQuery = url.Values{"nonce": {nonce}}.Encode()
	req := Request{
		URL: fixture.String(), Render: true,
		Source: Source{
			Domain: fixture.Hostname(), Hosts: []string{fixture.Hostname()},
			Support: Experimental, Permitted: true, Implemented: true, Render: true,
		},
	}
	router := NewRouter(config.Config{Firecrawl: config.FirecrawlConfig{APIKey: key}}, true)
	defer router.Close()
	router.Render = func(context.Context, Request) (Page, error) { return Page{}, ErrBrowserMissing }
	fetchCloud := router.Cloud
	router.Cloud = func(ctx context.Context, req Request) (Page, error) {
		if !req.Source.Cloud {
			t.Error("router attempted a paid request for a source without cloud consent")
			return Page{}, &FetchError{Outcome: Denied}
		}
		return fetchCloud(ctx, req)
	}
	if _, err := router.Fetch(t.Context(), req); !errors.Is(err, ErrBrowserMissing) {
		t.Fatalf("ineligible fixture did not stay local: %v", err)
	}
	req.Source.Cloud = true
	page, err := router.Fetch(t.Context(), req)
	if err != nil {
		t.Fatalf("authorized cloud fallback failed: %v", err)
	}
	if page.Method != "firecrawl" || !strings.Contains(page.HTML, "trbooksearch-cloud-proof-"+nonce) {
		t.Fatal("cloud fallback did not return the nonce-bearing fixture content")
	}
}
