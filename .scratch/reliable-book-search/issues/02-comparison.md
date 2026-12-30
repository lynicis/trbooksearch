# Task 02: Compare only equivalent, purchasable offers

Status: ready-for-agent

Requires: 01; Q39, Q41, Q44. Read the [plan and global constraints](../../../docs/superpowers/plans/2026-12-30-reliable-book-search.md) and [spec](../spec.md) first. Resolve any listed decision checkpoint before implementing it.

## Files

- Create: `internal/offer/match.go`, `internal/offer/price.go`, `internal/offer/compare.go`.
- Reuse: `internal/relevance/normalize.go`, `internal/relevance/score.go`.
- Test: `internal/offer/compare_test.go`.

## Interfaces

- Consumes: 01 `Query`, `Offer`; `relevance.ComputeRelevance(title, author, publisher, query, authorFilter, publisherFilter string) float64` for title relevance only.
- Produces: `offer.Buyer` (membership flags and optional city/district), `offer.Result` (offer, stable ID, group, match, relevance, total, eligibility and reason), `offer.Compare(q Query, buyer Buyer, rows []Offer) []Result`, `offer.Cheapest(rows []Result, group string, n int) []Result`.

## Steps

- [ ] **1. Write the failing test** — `TestCompare`. Use one ISBN, two sellers, two copies, one duplicate, a sequel, a set and a conflicting ISBN. Assert distinct sellers and copies survive, unknown shipping cannot win, and `10000 + 3500 + 1500 = 15000` kuruş. Include unknown fees, a verified free charge, expired membership, an already discounted price and exact vs unmet thresholds.
- [ ] **2. Demonstrate red** — run `go test ./internal/offer ./internal/relevance`. Expect the missing contract or the specific behavior above to fail, not a network or environment failure.
- [ ] **3.** Normalize Turkish comparisons, not labels. Match validated ISBN without comparing its digits to title tokens. For title queries group each verified edition separately. Use exact/probable/work/unverified tiers from the glossary, reject contradictions, and keep title-only or unidentified ISBN candidates outside exact ranking. Test `Dune` vs `Dune Mesihi` and a matching SKU with no ISBN evidence.
- [ ] **4.** Deduplicate by site, seller and listing/variant or identity-preserving URL. Never merge on title or ISBN alone. Keep separate used grades, delayed supply, collectibles, unknown condition and format. Filter sold, withdrawn and unavailable offers; unknown availability is visible but ineligible.
- [ ] **5.** Apply each verified automatic or buyer-qualified benefit once. Treat ambiguous charges and overflow as unrankable. Rank only eligible totals per group, breaking ties by stable ID. Exercise no eligible result, different membership settings and multiple formats in the same test table.
- [ ] **6. Verify** — repeat `go test ./internal/offer ./internal/relevance`; expect PASS. Changing buyer eligibility must change pricing without duplicating offers or mutating cached observations.
- [ ] **7. Commit only this task** — `Match editions and rank verified payable totals`.
