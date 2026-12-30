# Task 11: Identify individual copies and mandatory charges

Status: ready-for-agent

Requires: 02, 09; authorized evidence for live activation. Read the [plan and global constraints](../../../docs/superpowers/plans/2026-12-30-reliable-book-search.md) and [spec](../spec.md) first. Resolve any listed decision checkpoint before implementing it.

## Files

- Modify under `internal/scraper/sites/`: `nadirkitap.go`, `letgo.go`, `dolap.go`, `gardrops.go`, `sites_test.go`.
- Create: `internal/scraper/sites/second_hand_test.go`, `internal/scraper/sites/testdata/second_hand.html`.

## Interfaces

- Consumes: 09 `scraper.Adapter`, `scraper.FetchFunc`, 01 `offer.Batch` and 04 eligibility. Use only permitted, sanitized samples; never issue live requests from unit tests.
- Produces: 09 `Find` implementations producing evidence for individual copies, not one record per platform or title.

## Steps

- [ ] **1. Write the failing test** — `TestSecondHandCopies`. Two copies from the same seller remain distinct by listing ID. A new NadirKitap copy is new, a missing condition is unspecified and a city is not a merchant. Buyer-paid shipping without an amount and a package-dependent fee each leave the total unknown. Reject sold listings, fashion results and bundle prices in single-book mode.
- [ ] **2. Demonstrate red** — run `go test ./internal/scraper/sites -run "TestSecondHandCopies|TestNadir|TestLetgo|TestDolap|TestGardrops"`. Expect the missing contract or the specific behavior above to fail, not a network or environment failure.
- [ ] **3.** Extract stable listing identity, seller, original condition, stock and verified charges for each supported input. Normalize new, like new, very good, good, acceptable, worn and unspecified. Distinguish set, collectible and damaged copies. Do not assign a book from a URL slug alone.
- [ ] **4.** Remove guessed freight, default-used classification and false zero fees on the new path. Test explicit empty vs inaccessible vs malformed pages for each parser. Keep Kitantik and Sahibinden assessment-only without permitted routes and independent evidence.
- [ ] **5. Verify** — repeat `go test ./internal/scraper/sites -run "TestSecondHandCopies|TestNadir|TestLetgo|TestDolap|TestGardrops"`; expect PASS. Run `go test ./internal/offer` too; expect PASS including no ranking by incomplete totals.
- [ ] **6. Commit only this task** — `Preserve used-copy identity and unknown selling costs`.
