# Task 01: Represent observations without guessing

Status: ready-for-agent

Requires: None; Q44 for collectible distinctions. Read the [plan and global constraints](../../../docs/superpowers/plans/2026-12-30-reliable-book-search.md) and [spec](../spec.md) first. Resolve any listed decision checkpoint before implementing it.

## Files

- Create: `internal/offer/offer.go`, `internal/offer/isbn.go`, `internal/offer/money.go`.
- Test: `internal/offer/offer_test.go`.

## Interfaces

- Consumes: Raw listing fields and declared source evidence. No network access.
- Produces: `offer.NormalizeISBN(s string) (string, error)`, `offer.ParseTRY(s string) (int64, error)`, `offer.Query`, `offer.Offer`, `offer.Batch`.

## Steps

- [ ] **1. Write the failing test** — `TestOfferEvidence`. Assert `NormalizeISBN("0-8044-2957-X") == ("9780804429573", nil)` in a two-value check; reject a changed check digit and a valid non-book EAN. Require `1.234,50 TL → 123450`, `516.00 → 51600`, `0,00 → 0`; reject negative, ambiguous, overflowing and missing amounts.
- [ ] **2. Demonstrate red** — run `go test ./internal/offer -run TestOfferEvidence -count=1`. Expect the missing contract or the specific behavior above to fail, not a network or environment failure.
- [ ] **3.** Implement checksum validation and canonical ISBN-13 for book prefixes, stripping spaces and hyphens. Accept ISBN evidence only from labeled or independently verified fields. Parse decimal text without floats; keep unknown charges distinct from zero.
- [ ] **4.** Define `Query` with `Text, ISBN, Author, Publisher, Format string`, `Limit int`, `MinRelevance float64` and `Refresh bool`. Retain original display text. Define `Offer` with site, seller ID/name, listing/variant IDs, canonical URL, title, author, publisher, translator, ISBN, format, set flag, collectible traits, original and normalized condition, availability, dispatch note, verification time and per-field evidence.
- [ ] **5.** Use `Price int64`, `Shipping, Fees *int64` (nil means unknown), charge reasons and itemized benefit conditions with applied/eligible evidence. Use explicit unknown states: no zero-value free shipping, in-stock, new or exact match. `Batch` holds `Offers []Offer`, `ConfirmedEmpty, Complete bool` and `CheckedAt time.Time`. Reject contradictory batch flags.
- [ ] **6. Verify** — repeat `go test ./internal/offer -run TestOfferEvidence -count=1`; expect PASS. Check that missing fees survive serialization as unknown and labels survive normalization.
- [ ] **7. Commit only this task** — `Model verified book observations and exact TRY values`.
