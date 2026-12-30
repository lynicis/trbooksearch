# Task 05: Enforce network policy, proxy order and request limits

Status: ready-for-agent

Requires: 03, 04. Read the [plan and global constraints](../../../docs/superpowers/plans/2026-12-30-reliable-book-search.md) and [spec](../spec.md) first. Resolve any listed decision checkpoint before implementing it.

## Files

- Create: `internal/scraper/route.go`, `internal/scraper/http.go`, `internal/scraper/limits.go`.
- Test: `internal/scraper/route_test.go`.

## Interfaces

- Consumes: `config.Config.Route`, `scraper.Source`, `scraper.Outcome` and a caller-owned site context.
- Produces: `scraper.Request{Source Source, URL string, Render bool, WaitFor string}`, `scraper.Page{HTML, FinalURL, Method string}`, `(*scraper.Router).Fetch(ctx context.Context, req Request) (Page, error)` and `scraper.FetchError` carrying outcome and retryability. `Router` accepts optional render and cloud functions with the same fetch signature.

## Steps

- [ ] **1. Write the failing test** — `TestRouting`. Use a controlled origin and recording proxies. Assert transient direct failure → optional proxy → eligible cloud; required proxy failure causes zero direct, ambient `NO_PROXY` or cloud requests, including after redirect. Assert no fallback on 403, 429, challenges, invalid TLS or prohibited targets. Cover auth failure and redaction for HTTP, HTTPS and SOCKS5.
- [ ] **2. Demonstrate red** — run `go test -race ./internal/scraper -run "TestRouting|TestRequestBudgets"`. Expect the missing contract or the specific behavior above to fail, not a network or environment failure.
- [ ] **3.** Use explicit Go transports and scoped environment lookups. Support all three proxy schemes with authentication; verify TLS. Validate source and redirect destinations before sending, reject private or non-approved targets and guard DNS changes. Never attach proxy credentials to origin requests. Keep control/provider connections separate.
- [ ] **4.** Route optional transient failures through the proxy before cloud. Required mode uses only its proxy. Cap each failed operation at 2 retries total including route changes; never retry confirmed empty, terminal policy or validation failures. Distinguish an ambiguous successful document requiring rendering from a transport failure.
- [ ] **5.** In `TestRequestBudgets` gate concurrent fetches with channels and canceled contexts. Enforce 8 HTTP, 3 render and 2 per-site slots, tighter source limits, cancellation while queued and prompt slot release. Bound downloaded bytes and decode declared HTML charsets, including Windows-1254. Never include sensitive URLs in error strings.
- [ ] **6. Verify** — repeat `go test -race ./internal/scraper -run "TestRouting|TestRequestBudgets"`; expect PASS. Use loopback-only test infrastructure without adding a production exception to the destination policy. Assert credential sentinels absent from all errors.
- [ ] **7. Commit only this task** — `Route permitted retrieval through bounded direct and proxy transports`.
