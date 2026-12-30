# Task 07: Limit Firecrawl to authorized last-resort requests

Status: ready-for-agent

Requires: 05, 06. Read the [plan and global constraints](../../../docs/superpowers/plans/2026-12-30-reliable-book-search.md) and [spec](../spec.md) first. Resolve any listed decision checkpoint before implementing it.

## Files

- Modify: `internal/scraper/firecrawl.go`, `internal/scraper/route.go`.
- Test: `internal/scraper/firecrawl_test.go`, `internal/scraper/cloud_integration_test.go`.

## Interfaces

- Consumes: 05 `Router.Fetch`, 06 `Browser.Render`, existing `NewFirecrawlClient(apiKey, apiURL string) *FirecrawlClient` and per-source cloud consent.
- Produces: `(*scraper.FirecrawlClient).Fetch(ctx context.Context, req Request) (Page, error)` for a single provider attempt; shared routing owns retries.

## Steps

- [ ] **1. Write the failing test** — `TestCloudFallback`. Record the actual request sequence on local test servers. Require opt-in AND eligibility AND key, after the optional proxy. Missing browser may use authorized cloud; missing key must not break local sites. No direct/proxy success, denied response, 429 or required-proxy case may trigger cloud.
- [ ] **2. Demonstrate red** — run `go test -race ./internal/scraper -run "TestCloudFallback|TestFirecrawl"`. Expect the missing contract or the specific behavior above to fail, not a network or environment failure.
- [ ] **3.** Add the single-attempt call using the existing provider client. Propagate remaining site time into provider timeout and request context. Bound response decoding, classify provider errors and reject challenge or empty markup as unverified. Never transmit store credentials, private cookies, proxy settings or a user session.
- [ ] **4.** Connect the final route in `Router.Fetch`. Keep provider tier distinct from user proxy settings. Test no nested retry loop, canceled backoff, and sanitized errors. Delete the old global provider selection and legacy adapter-facing methods with the final callers in 12.
- [ ] **5.** Add opt-in `TestCloudEndToEnd` with a dedicated authorized public destination, explicit cost consent and provider key. Assert observed origin content and per-source eligibility, not merely HTTP success.
- [ ] **6. Verify** — repeat `go test -race ./internal/scraper -run "TestCloudFallback|TestFirecrawl"`; expect PASS. With explicit paid-test permission run `go test -tags=integration ./internal/scraper -run TestCloudEndToEnd -count=1 -v`; a skip is not evidence.
- [ ] **7. Commit only this task** — `Restrict Firecrawl to explicit per-source fallback`.
