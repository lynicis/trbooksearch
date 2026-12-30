# Task 04: Separate support evidence from search outcomes

Status: ready-for-agent

Requires: 01. Read the [plan and global constraints](../../../docs/superpowers/plans/2026-12-30-reliable-book-search.md) and [spec](../spec.md) first. Resolve any listed decision checkpoint before implementing it.

## Files

- Create: `internal/scraper/policy.go`, `internal/scraper/sites/catalog.go`.
- Test: `internal/scraper/sites/catalog_test.go`.
- Reference: [source study](../../../docs/plans/2026-12-30-source-feasibility.md).

## Interfaces

- Consumes: The source ledger, explicit authorization evidence and existing site names in `internal/scraper/sites/registry.go`.
- Produces: `scraper.Source` (domain, support, evidence, checked time, permitted destinations, methods, cloud eligibility and limits), `scraper.Outcome`, `sites.Catalog() []scraper.Source`, `(scraper.Source) Eligible(explicit bool) bool`.

## Steps

- [ ] **1. Write the failing test** — `TestSourceEligibility`. Table-test the six levels: authorized Supported and Partial run by default, authorized Experimental only explicitly, Restricted/Unavailable/Inactive never. No permission or adapter means no request even with `--sites` or `--firecrawl`. A timeout must not change the underlying support level.
- [ ] **2. Demonstrate red** — run `go test ./internal/scraper/sites -run TestSourceEligibility`. Expect the missing contract or the specific behavior above to fail, not a network or environment failure.
- [ ] **3.** Inventory all 12 existing and 9 candidate names from the study. Record dated evidence and reasons, not scraper stubs. Keep Kidega inactive, unresolved technical failures unavailable and permission-dependent routes restricted. BKM requires explicit evidence review, not automatic promotion. Treat route permissions and adapter readiness as independent prerequisites.
- [ ] **4.** Define typed per-run outcomes for offers, confirmed empty, no matching offers, timeout, denied, rate limited, layout change, unverifiable data and missing configuration. Preserve incomplete coverage with valid rows. Define `scraper.Source` and `Outcome` without importing engine or UI.
- [ ] **5. Verify** — repeat `go test ./internal/scraper/sites -run TestSourceEligibility`; expect PASS. Test every assessed name resolves once and a restricted explicit selection reports its reason without touching the network.
- [ ] **6. Commit only this task** — `Gate platform access on evidence rather than registration`.
