# Reliable Book Search Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let a reader compare verified offers for the same book across Turkish bookstores, marketplaces and second-hand platforms without inventing availability or delivered prices.

**Architecture:** Independent adapters extract evidence. One policy-aware retrieval module schedules direct HTTP, Blood Browser, configured proxies and optional Firecrawl; the engine streams per-source results through local SQLite, matching and pricing into the existing terminal UI. A support assessment is not a request outcome, and a technically reachable page is not authorization.

**Tech Stack:** Go 1.27, Cobra, Bubble Tea v2, Lip Gloss, goquery, YAML, `net/http`, `database/sql`, SQLite and Blood Browser. Keep the existing Go module. No new SDK for Firecrawl.

**Spec:** [Design](../../../.scratch/reliable-book-search/spec.md) · [Vocabulary](../../../GLOSSARY.md) · [21-source study](../../plans/2026-12-30-source-feasibility.md). Read these with this plan and the linked task. Planning does not authorize implementation, vendor access or paid calls.

## Global Constraints

- English Markdown, Turkish CLI. Preserve title search, `--isbn`, `--author`, `--publisher`, `--min-relevance`, `--sites`, `--exclude`, `--limit`, `--flat`, filtering, sorting and links. `--firecrawl` becomes permission for eligible sources only.
- Target first results in 1–3 seconds, most within 10 seconds. Hard deadline: 20 seconds per site **including queueing**, enrichment, retries and provider fallbacks. At most 8 concurrent HTTP requests, 3 rendered pages across both renderers, 2 top-level requests per site and 2 retries per failed operation. Stricter site limits win.
- Policy precedes cache reads and network access. No identity switching on denials, rate limits or challenges. No credential-bearing output. Required proxy means no direct or cloud route. Optional proxy precedes Firecrawl. No automatic browser download or hidden Chromium fallback.
- TTLs: metadata and verified ISBN associations 30 days; new offers 15 minutes; second-hand or uncertain condition 5 minutes; confirmed empty 2 minutes. Never cache errors as empty. TRY amounts use integer kuruş; only complete, comparable offers qualify for cheapest.
- Tests are offline unless explicitly opted in. Keep `CGO_ENABLED=0` release builds for Linux, macOS and Windows on amd64 and arm64. No background catalog crawl, checkout, carts, alerts or price history.

## Review Focus

1. A valid ISBN-10 ending in X should match its ISBN-13 counterpart, not an arbitrary numeric SKU — 01.
2. A site requiring a proxy must not leak via `NO_PROXY`, a redirect or a cloud fallback — 05.
3. A mixed new/used cached result must not keep expired copies fresh or silently lose coverage — 08.
4. Hidden empty-state markup on a successful page must not overwrite real offers — 09.
5. A cheaper late result must not change which offer the reader opens — 13.

---

## Decision checkpoints

The following are **proposals from Q39–Q45, not independently confirmed requirements**. Resolve before the indicated tasks. Changing one should not require rewriting the transport.

| Decision | Planning assumption | Owner |
|---|---|---|
| Q39 | For ISBN queries, show unverified candidates separately only when independent metadata supports the work. Never transfer an ISBN from another offer. | 02 |
| Q40 | Optional city and district only; no street address. Use only for verified shipping quotes and partition cached quotes by destination. | 03, 08 |
| Q41 | Supplier-orderable copies have their own availability group, not immediate stock. | 02, 13 |
| Q42 | Show provisional leaders while searching; retain a coverage warning if a site or page is missing. | 13 |
| Q43 | After a failed refresh, label expired offers separately with the original timestamp, never rank them. No stale display for policy-denied sources. | 08, 12 |
| Q44 | Separate signed, first-print and collectible copies from ordinary copies in filters and rankings. | 01, 02, 13 |
| Q45 | Deliver in reviewable increments. Build matching rules early as pure functions and connect them only after adapter migration. | All |

## File and ownership map

All code paths in the task files are relative to the repository root. New names are proposed contracts, not existing symbols. `internal/offer` is independent of routing and UI; keep Turkish normalization in `internal/relevance`. `internal/config` holds serializable settings, never resolved proxy secrets. `internal/scraper` owns retrieval, process cleanup, policy and typed outcomes; `internal/scraper/sites` owns source registration and parsing. `internal/cache` owns SQLite. `internal/engine` orchestrates without importing `internal/tui` or `cmd`. The CLI creates and closes resources. Preserve the existing test packages and replace assertions tied to obsolete behavior in the same change as their callers.

### Cross-task contracts

- **01–02:** `Query.ISBN` is empty for title search and canonical ISBN-13 otherwise. `Offer` separates declared identifiers from verified `ISBN`. Store `CheckedAt` and verified fields on each observation. Use `Result.ID` for selection, `Result.Group` for comparability, `Result.Total *int64` for a known amount or nil, and `Result.Eligible` independently of price. Exact matches in a title search belong to their own verified edition, not to every book matching a token.
- **04–07:** `scraper.NewRouter(cfg config.Config, cloudEnabled bool) *Router` defers network setup until a permitted request. `(*Router).Close() error` releases owned transports and renderers. The router selects the effective route before invoking `Render` or the cloud client. Carry the resolved route as private request state, never as a loggable URL. The router, not an adapter or provider client, owns attempt counting and slot acquisition.
- **08–12:** `cache.Key` partitions by platform, query mode/text, retrieval filters, coverage and destination. `cache.Entry` returns a fresh batch and expired observations separately. `cache.Check` contains site, support evidence date, outcome, method, duration, check time and a sanitized reason. Open the database under `os.UserCacheDir()/trbooksearch/`, never beside secrets. If the cache cannot open, report degraded operation and run eligible searches without cache reads or writes.
- **12–14:** `engine.Event` is a per-site replacement, not a delta. The engine emits a terminal outcome for each attempted site unless canceled. Classify partial results before publishing and prevent stale offers entering `Cheapest`. The command reports policy-excluded selections separately from searches returning zero offers. TUI and `doctor` use the same outcome names and resource cleanup.

## Execution order and task files

Each link is one local issue with its own interface, failing case, commands and acceptance checks. Dependencies govern execution; the numbers give a safe serial order. Parallelize only disjoint files. Keep the existing command buildable until the coordinated cutover in 12. Do not ship intermediate branches with two search paths.

| ID | Deliverable | Requires |
|---|---|---|
| [01](../../../.scratch/reliable-book-search/issues/01-offer-evidence.md) | Observed book, seller, money and identifier data | — |
| [02](../../../.scratch/reliable-book-search/issues/02-comparison.md) | Edition matching, deduplication and payable totals | 01 |
| [03](../../../.scratch/reliable-book-search/issues/03-configuration.md) | Routing settings and buyer preferences | — |
| [04](../../../.scratch/reliable-book-search/issues/04-source-policy.md) | Source assessments and eligibility | 01 |
| [05](../../../.scratch/reliable-book-search/issues/05-http-routing.md) | HTTP, proxy routing and shared request budgets | 03, 04 |
| [06](../../../.scratch/reliable-book-search/issues/06-blood-browser.md) | Authenticated rendering and isolated proxy route | 05 |
| [07](../../../.scratch/reliable-book-search/issues/07-cloud-fallback.md) | Explicit Firecrawl fallback | 05, 06 |
| [08](../../../.scratch/reliable-book-search/issues/08-sqlite.md) | Expiring evidence and diagnostic storage | 01, 03, 04 |
| [09](../../../.scratch/reliable-book-search/issues/09-bookstores.md) | Bookstore extraction and empty-state validation | 01, 04, 07 |
| [10](../../../.scratch/reliable-book-search/issues/10-marketplaces.md) | Marketplace seller and variant identity | 02, 09 |
| [11](../../../.scratch/reliable-book-search/issues/11-second-hand.md) | Second-hand listing identity and fees | 02, 09 |
| [12](../../../.scratch/reliable-book-search/issues/12-streaming-cutover.md) | Streaming engine, command wiring and legacy removal | 02, 07–11 |
| [13](../../../.scratch/reliable-book-search/issues/13-terminal.md) | Comparable groups, navigation and provisional leaders | 12 |
| [14](../../../.scratch/reliable-book-search/issues/14-doctor.md) | Source and transport diagnostics | 12 |
| [15](../../../.scratch/reliable-book-search/issues/15-release-evidence.md) | Opt-in live proof, release checks and accurate documentation | 13, 14 |

## Release gates

- The [study](../../plans/2026-12-30-source-feasibility.md) supplies technical observations, not a production allowlist. A maintainer must supply the applicable rights, permitted routes, limits and independent verification for each enabled source. Work on offline extraction and the general engine need not wait. If a category lacks an authorized source, explicitly report that gap; do not mark three-category coverage complete. No default release with zero eligible sources.
- Before adding dependencies, confirm the SQLite driver and isolation runtime with the maintainer. Confirm the release matrix rather than assuming a working developer machine proves portability. Plain HTTP must remain usable where the browser or isolation runtime is unavailable.
- Tasks 06 and 07 require separate end-to-end evidence on controlled destinations. A local CONNECT attempt, a mock response or a missing credential is not live proof. Paid tests require separate permission. Failure leaves the relevant capability unverified, not silently enabled.
- Before changing an exported symbol, locate consumers with language-server references. Each task ends with a reviewed, scoped commit using the workspace's selective commit mechanism; do not include unrelated changes. A failing existing check outside scope must be reported separately.
