# Task 06: Manage Blood Browser and isolate proxy-backed renders

Status: needs-info

Requires: 05; maintainer approval for the isolation runtime and test destination. Read the [plan and global constraints](../../../docs/superpowers/plans/2026-12-30-reliable-book-search.md) and [spec](../spec.md) first. Resolve any listed decision checkpoint before implementing it.

## Files

- Create: `internal/scraper/blood.go`, `internal/scraper/isolated.go`, `internal/scraper/blood_test.go`, `internal/scraper/blood_integration_test.go`.
- Reference: [observed browser constraints](../../../docs/plans/2026-12-30-source-feasibility.md#transport-implications).

## Interfaces

- Consumes: 05 `Request`, `Page`, shared page budget and selected proxy route. Installed `blood-browser` only; no implicit installation.
- Produces: `(*scraper.Browser).Render(ctx context.Context, req Request) (Page, error)`, `(*scraper.Browser).Close() error`, `scraper.ErrBrowserMissing`; one managed owner per search.

## Steps

- [ ] **1. Write the failing test** — `TestBloodLifecycle`. Assert HTTP-only searches start no process, simultaneous first renders start one owned service, unrelated sessions share no cookies, missing executable returns `ErrBrowserMissing`, startup failure releases workers and cancel/close leaves no child. No token in arguments or errors.
- [ ] **2. Demonstrate red** — run `go test -race ./internal/scraper -run "TestBloodLifecycle|TestIsolatedRender"`. Expect the missing contract or the specific behavior above to fail, not a network or environment failure.
  - Isolation decision before coding: agree on an externally enforced runtime with the maintainer. Prove a test worker cannot contact a controlled destination except through the designated proxy. If the runtime cannot enforce this on a target platform, document that limitation and keep that capability disabled there.
- [ ] **3.** Start `blood-browser serve` lazily on a dedicated loopback endpoint, authenticate with a fresh secret delivered outside arguments, cap workers/in-flight at 3. Bound readiness, `/v1/html` and cleanup. Use unnamed jobs, validate responses and limit subresources. Never reuse a user service or enable private networks on this ordinary instance.
- [ ] **4.** For proxied renders use a separate disposable sandbox with an authenticated private control channel, no user files, and outbound access only to the configured enforcing proxy. Verify runtime/network policy before load; protect credentials and require destination checks for redirects and subresources. No unsafe CLI fallback. If isolation is unavailable, report that route unavailable; never fall back to direct in required mode.
- [ ] **5.** Add `TestIsolatedRender` for unavailable isolation and the shared 3-page limit. Add opt-in `TestBloodEndToEnd` with controlled HTTPS content requiring JS, a working proxy, and a prohibited subresource. Confirm the DOM, proxy observation, zero direct egress and cleanup.
- [ ] **6. Verify** — repeat `go test -race ./internal/scraper -run "TestBloodLifecycle|TestIsolatedRender"`; expect PASS. With approved infrastructure run `go test -tags=integration ./internal/scraper -run TestBloodEndToEnd -count=1 -v`; require actual PASS, not skip or CONNECT alone. Block the capability without evidence.
- [ ] **7. Commit only this task** — `Manage authenticated Blood Browser rendering with isolated proxy egress`.
