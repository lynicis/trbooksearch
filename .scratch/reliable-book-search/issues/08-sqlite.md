# Task 08: Cache public evidence by freshness and coverage

Status: needs-info

Requires: 01, 03, 04; Q40, Q43 and SQLite driver approval. Read the [plan and global constraints](../../../docs/superpowers/plans/2026-12-30-reliable-book-search.md) and [spec](../spec.md) first. Resolve any listed decision checkpoint before implementing it.

## Files

- Create: `internal/cache/store.go`, `internal/cache/store_test.go`.
- Modify: `go.mod`, `go.sum`.

## Interfaces

- Consumes: 01 `offer.Query`, `offer.Batch`, `offer.Offer`; 04 `scraper.Outcome`; caller-supplied clock times and delivery region.
- Produces: `cache.Open(path string) (*Store, error)`, `(*Store).Lookup(ctx context.Context, key Key, now time.Time) (Entry, error)`, `(*Store).Put(ctx context.Context, key Key, batch offer.Batch) error`, `(*Store).Record(ctx context.Context, check Check) error`, `(*Store).Last(ctx context.Context, site string) (Check, error)`, `(*Store).Close() error`. `Entry` separates fresh, expired and incomplete evidence.

## Steps

- [ ] **1. Write the failing test** — `TestCacheFreshness`. Use a temporary database and a fixed clock. At exactly 5 min a mixed result must expire used copies, mark coverage incomplete and retain fresh new ones. Check 15 min new, 30 days metadata/ISBN, 2 min confirmed empty. Verify stale offers never acquire a new timestamp, a partial hit cannot mask a wider query, and an error cannot replace good data.
- [ ] **2. Demonstrate red** — run `go test -race ./internal/cache -count=1`. Expect the missing contract or the specific behavior above to fail, not a network or environment failure.
- [ ] **3.** After approval select a pure-Go SQLite driver compatible with all release targets (candidate `modernc.org/sqlite`). Pin it in the module. Use `database/sql`, private user cache storage, versioned transactional schema setup, parameterized queries and bounded concurrency. Test reopen, rollback and interrupted writes.
- [ ] **4.** Store verified metadata by edition, observations with individual expiry, query coverage and sanitized site checks. Key by site, mode, normalized query, retrieval filters, destination and coverage. Never store secrets, raw pages or buyer-specific computed totals. Expose metadata separately from offer freshness; never infer an edition from another seller’s row.
- [ ] **5.** Return expired evidence only for the Q43 display policy. Require explicit confirmed-empty evidence, never a failed parse or a post-filter zero. Exercise independent destinations, changed membership, refresh and diagnostic persistence.
- [ ] **6. Verify** — repeat `go test -race ./internal/cache -count=1`; expect PASS. Run `CGO_ENABLED=0 go test ./internal/cache` on the host; expect PASS. Verify the release matrix in 15.
- [ ] **7. Commit only this task** — `Store time-bounded offer evidence and diagnostics in SQLite`.
