# Task 15: Prove allowed end-to-end coverage and document limits

Status: needs-info

BKM Kitap passed its [authorized live verification](../../../docs/plans/2026-12-30-source-feasibility.md#implementation-verification--2026-12-30) and remains Partial. Broader live coverage is blocked on authorized sources for marketplaces and second-hand listings. Isolated Blood needs a controlled deployment with an independent egress observer; paid Firecrawl qualification requires a controlled fixture and separate consent. Neither route is qualified by the offline checks.

Requires: 13, 14; maintainer-supplied source permissions and approved test infrastructure. Read the [plan and global constraints](../../../docs/superpowers/plans/2026-12-30-reliable-book-search.md) and [spec](../spec.md) first. Resolve any listed decision checkpoint before implementing it.

## Files

- Create: `internal/engine/live_test.go`, `internal/engine/release_test.go`.
- Modify: `README.md`, `internal/scraper/sites/catalog.go`, `docs/plans/2026-12-30-source-feasibility.md` (append separately dated evidence, never rewrite measurements).
- Reference: `.github/workflows/ci.yml`, `.goreleaser.yml`, `Makefile`.

## Interfaces

- Consumes: 12 event stream, 13 terminal behavior and 14 diagnostics. Separate approved live inputs from offline fixtures.
- Produces: `TestReleaseCoverage` (offline), `TestLiveSources` (integration tag) and a dated evidence record by source and method. No support promotion on skipped checks.

## Steps

- [ ] **1. Write the failing test** — `TestReleaseCoverage`. An offline acceptance set must reject a purported supported source lacking evidence, a zero-eligible launch and a three-category claim backed only by bookstore fixtures. A category with no approved data must be named. Exercise one mixed search with verified, delayed, ambiguous and inaccessible rows.
- [ ] **2. Demonstrate red** — run `go test -race ./internal/engine -run TestReleaseCoverage -count=1`. Expect the missing contract or the specific behavior above to fail, not a network or environment failure.
- [ ] **3.** Implement an evidence check and `TestLiveSources` behind `//go:build integration` plus explicit `TRBOOKSEARCH_LIVE_SITES` allowlisting. Never auto-enable restricted sites, paid calls or proxy credentials. For each authorized adapter check title, ISBN, unrelated result, confirmed empty, canonical links, matching and known costs. Include controlled Blood and cloud evidence from 06–07 separately.
- [ ] **4.** Run `go test -tags=integration ./internal/engine -run TestLiveSources -count=1 -v` only with approved sites. Record actual time to first validated offer, count of completed eligible sources by 10 s, deadline failures, method, missing fields and sample size. Compare with goals (first within 3 s, majority by 10 s, site work capped at 20 s); never treat a skipped or blocked probe as success.
- [ ] **5.** Exercise the documented CLI in a PTY; verify one working authorized integration per category before claiming all three. Update English README examples for site support, physical format default, filters, fees, cache, buyer settings, install warning, proxy modes, opt-in cloud and `doctor`. Remove Chrome/stealth instructions and unsupported promises.
- [ ] **6.** Check the GoReleaser OS/architecture matrix in a temporary output directory using `CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -o "$out/$os-$arch" .` for linux, darwin, windows × amd64, arm64. Keep default CI offline. Confirm existing CI lint, race and build jobs pass on the integrated branch.
- [ ] **7. Verify** — repeat `go test -race ./internal/engine -run TestReleaseCoverage -count=1`; expect PASS. Report evidence gaps explicitly. No release with zero eligible sources, false coverage claims or unverified proxy isolation. Retain the dated provenance for each level change.
- [ ] **8. Commit only this task** — `Verify permitted source coverage and document the new search contract`.
