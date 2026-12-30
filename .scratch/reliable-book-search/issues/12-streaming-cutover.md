# Task 12: Switch every caller to one cancellable result stream

Status: ready-for-agent

Requires: 02, 07–11; Q43. Read the [plan and global constraints](../../../docs/superpowers/plans/2026-12-30-reliable-book-search.md) and [spec](../spec.md) first. Resolve any listed decision checkpoint before implementing it.

## Files

- Modify: `internal/engine/engine.go`, `internal/scraper/sites/registry.go`, all 12 adapters named in 09–11, `internal/scraper/scraper.go`, `internal/scraper/firecrawl.go`, `cmd/search.go`, `cmd/root.go`, `internal/tui/model.go`, `internal/tui/update.go`, `internal/tui/view.go`, `go.mod`, `go.sum`.
- Test: `internal/engine/engine_test.go`, `internal/scraper/{scraper,firecrawl}_test.go`, `internal/scraper/sites/sites_test.go`, `cmd/cmd_test.go`, `internal/tui/tui_test.go`.

## Interfaces

- Consumes: 02 `offer.Compare`, 03 settings, 04 eligibility, 05–07 router, 08 store, 09–11 adapters.
- Produces: `sites.Adapters() []scraper.Adapter`, `engine.New(adapters []scraper.Adapter, fetch scraper.FetchFunc, store *cache.Store, buyer offer.Buyer) *Engine`, `(*Engine).Search(ctx context.Context, q offer.Query) <-chan engine.Event`. An event contains site, outcome, method, duration, checked time, cache state, coverage, sanitized reason and per-site `[]offer.Result`.

## Steps

- [ ] **1. Write the failing test** — `TestStreamingSearch`. Use channel barriers, not real sleeps. First source results arrive before a slow site finishes. A third source fails without erasing rows. Quitting with blocked workers closes the channel and joins workers. Verify the deadline begins before admission; failed partial enrichment preserves validated offers. No adapter or cache read on disallowed selection.
  - Add a cache-open failure case: one visible warning, live eligible rows still delivered, and no cache access through a nil store. Test valid cached metadata cannot identify an unrelated listing.
- [ ] **2. Demonstrate red** — run `go test -race ./internal/engine ./internal/scraper/... ./cmd ./internal/tui`. Expect the missing contract or the specific behavior above to fail, not a network or environment failure.
- [ ] **3.** Assemble only implemented adapters. Select catalog entries by `--sites` and `--exclude` with exclusion winning. Apply policy before cache. Separate unknown sites, skipped sites, unavailable configuration and zero matching offers. A selection with no eligible source must report why. Do not send a request for invalid ISBN input.
- [ ] **4.** Start each 20-second deadline at dispatch. Remove fixed staggering and the 210-second provider workaround. Run cache lookup, retrieve missing observations, validate, cache authorized evidence and compare with current buyer benefits. Preserve per-row freshness; treat `--refresh` as bypass. Only failed refresh may surface stale rows per Q43. No stale totals in leaders.
- [ ] **5.** Emit immutable batches as each site completes. The producer alone closes the stream after all workers finish; sends must honor cancellation. Replace the TUI status/result race with a single event listener. Keep one current batch per site, mark end on stream close, and cancel before closing resources. Rewire all existing readers of `BookResult` and the old synchronous engine in this commit.
- [ ] **6.** Load configuration even without cloud. Bind `--refresh`, `--format` (physical, set, ebook, audio) and `--collectible` (any, ordinary, signed, first-print, collectible); keep existing flags. Validate inputs before I/O. On missing browser warn once in Turkish with the official download URL, ask the reader to install it, never wait for stdin or download automatically. Test HTTP completion without Blood or key.
- [ ] **7.** After approved Blood parity evidence, remove prior `Search`/`SetFirecrawl` adapter paths, global scraper mutation, Chromium launch helpers, stale category/price fields and unused provider retries. Remove Rod and stealth and run `go mod tidy`. Migrate affected tests, retaining the extraction and behavior cases rather than testing registration counts.
- [ ] **8. Verify** — repeat `go test -race ./internal/engine ./internal/scraper/... ./cmd ./internal/tui`; expect PASS. Require no race reports and no skipped offline cases. Verify `CGO_ENABLED=0 go build -o /dev/null .` on Unix and exercise a mixed-success search in a PTY against permitted fixtures.
- [ ] **9. Commit only this task** — `Stream verified offers and retire the global browser path`.
