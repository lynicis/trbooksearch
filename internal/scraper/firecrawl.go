package scraper

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

const maxFirecrawlBody = 2 * maxStoreBody

// FirecrawlClient wraps Firecrawl's v2 scrape endpoint.
type FirecrawlClient struct {
	apiKey   string
	endpoint string
	http     *http.Client
}

// NewFirecrawlClient creates a client for a configured Firecrawl base URL.
func NewFirecrawlClient(apiKey, apiURL string) *FirecrawlClient {
	return &FirecrawlClient{
		apiKey:   strings.TrimSpace(apiKey),
		endpoint: firecrawlEndpoint(apiURL),
		http: &http.Client{
			// Provider credentials must not travel through an ambient or store proxy.
			Transport: &http.Transport{
				DisableKeepAlives:      true,
				TLSHandshakeTimeout:    storeDialTimeout,
				MaxResponseHeaderBytes: maxStoreHeaders,
			},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func firecrawlEndpoint(base string) string {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Opaque != "" ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return ""
	}
	if u.Scheme != "https" {
		// Bare HTTP is only for literal loopback endpoints such as test fixtures.
		ip, err := netip.ParseAddr(u.Hostname())
		if u.Scheme != "http" || err != nil || !ip.IsLoopback() || ip.Zone() != "" {
			return ""
		}
	}
	return u.JoinPath("v2", "scrape").String()
}

type firecrawlRequest struct {
	URL          string    `json:"url"`
	Formats      [1]string `json:"formats"`
	WaitFor      string    `json:"waitFor,omitempty"`
	Timeout      int64     `json:"timeout"`
	Proxy        string    `json:"proxy"`
	MaxAge       int       `json:"maxAge"`
	StoreInCache bool      `json:"storeInCache"`
}

type firecrawlResponse struct {
	Success bool   `json:"success"`
	Code    string `json:"code"`
	Data    struct {
		RawHTML  string `json:"rawHtml"`
		Metadata struct {
			URL        string `json:"url"`
			StatusCode int    `json:"statusCode"`
		} `json:"metadata"`
	} `json:"data"`
}

// Fetch makes one authorized provider attempt. The router owns fallback and retries.
func (fc *FirecrawlClient) Fetch(ctx context.Context, req Request) (Page, error) {
	page := Page{Method: "firecrawl"}
	if !req.Source.Cloud || !req.Source.Eligible(true) || req.proxyURL != "" {
		return page, &FetchError{Outcome: Denied}
	}
	if fc.apiKey == "" || fc.endpoint == "" {
		return page, &FetchError{Outcome: MissingConfig}
	}
	target, err := firecrawlStoreURL(req.URL, req.Source)
	if err != nil {
		return page, err
	}

	ctx, cancel := context.WithTimeout(ctx, siteTimeLimit)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return page, classifyStoreError(err)
	}
	deadline, _ := ctx.Deadline()
	timeout := time.Until(deadline).Milliseconds()
	if timeout < 1000 { // v2 rejects a provider timeout below one second.
		return page, &FetchError{Outcome: Timeout}
	}
	body, err := json.Marshal(firecrawlRequest{
		URL: target.String(), Formats: [1]string{"rawHtml"}, WaitFor: req.WaitFor, Timeout: timeout,
		Proxy: "basic", MaxAge: 0, StoreInCache: false,
	})
	if err != nil {
		return page, &FetchError{Outcome: Failed}
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, fc.endpoint, bytes.NewReader(body))
	if err != nil {
		return page, &FetchError{Outcome: MissingConfig}
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+fc.apiKey)
	resp, err := fc.http.Do(httpReq)
	if err != nil {
		return page, classifyStoreError(err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusPaymentRequired {
		return page, &FetchError{Outcome: MissingConfig}
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return page, &FetchError{Outcome: Denied}
	}
	if err := storeAccessError(resp); err != nil {
		return page, err
	}
	statusErr := storeStatusError(resp.StatusCode)
	var result firecrawlResponse
	if resp.ContentLength > maxFirecrawlBody {
		return page, &FetchError{Outcome: Unverifiable}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxFirecrawlBody+1))
	if err != nil {
		return page, classifyStoreError(err)
	}
	if len(data) > maxFirecrawlBody || json.Unmarshal(data, &result) != nil {
		if statusErr != nil {
			return page, statusErr
		}
		return page, &FetchError{Outcome: Unverifiable}
	}
	switch strings.ToUpper(result.Code) {
	case "SCRAPE_TIMEOUT", "TIMEOUT":
		return page, &FetchError{Outcome: Timeout, Retryable: true}
	case "RATE_LIMITED":
		return page, &FetchError{Outcome: RateLimited}
	}
	if statusErr != nil {
		return page, statusErr
	}

	metadata := result.Data.Metadata
	if metadata.StatusCode != 0 {
		if err := storeAccessError(&http.Response{StatusCode: metadata.StatusCode}); err != nil {
			return page, err
		}
		if err := storeStatusError(metadata.StatusCode); err != nil {
			return page, err
		}
	}
	if !result.Success {
		return page, &FetchError{Outcome: Failed}
	}
	html := result.Data.RawHTML
	if metadata.StatusCode == 0 || metadata.URL == "" || len(html) > maxStoreBody ||
		strings.TrimSpace(html) == "" || storeChallenge.MatchString(html) {
		return page, &FetchError{Outcome: Unverifiable}
	}
	final, err := firecrawlStoreURL(metadata.URL, req.Source)
	if err != nil || target.Scheme == "https" && final.Scheme != "https" {
		return page, &FetchError{Outcome: Denied}
	}
	page.HTML, page.FinalURL = html, final.String()
	return page, nil
}

func firecrawlStoreURL(raw string, source Source) (*url.URL, error) {
	u, err := parseStoreURL(raw, source)
	if err != nil {
		return nil, err
	}
	params, err := url.ParseQuery(u.RawQuery)
	if err != nil || strings.Contains(strings.ToLower(u.Path), ";jsessionid=") {
		return nil, &FetchError{Outcome: Denied}
	}
	for key := range params {
		switch strings.ToLower(key) {
		case "api_key", "api-key", "apikey", "authorization", "access_token", "refresh_token",
			"token", "password", "cookie", "session", "session_id", "sessionid", "jsessionid", "phpsessid":
			return nil, &FetchError{Outcome: Denied}
		}
	}
	return u, nil
}
