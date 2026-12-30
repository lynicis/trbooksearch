# Task 10: Preserve marketplace sellers, variants and conditional prices

Status: ready-for-agent

Requires: 02, 09; authorized evidence for live activation. Read the [plan and global constraints](../../../docs/superpowers/plans/2026-12-30-reliable-book-search.md) and [spec](../spec.md) first. Resolve any listed decision checkpoint before implementing it.

## Files

- Modify under `internal/scraper/sites/`: `amazon.go`, `trendyol.go`, `hepsiburada.go`, `sites_test.go`.
- Create: `internal/scraper/sites/marketplaces_test.go`, `internal/scraper/sites/testdata/marketplace_offers.html`.

## Interfaces

- Consumes: 09 `scraper.Adapter`, `scraper.FetchFunc`, 01 `offer.Batch` and 04 eligibility. Use only permitted, sanitized samples; never issue live requests from unit tests.
- Produces: 09 `Find` implementations for existing marketplace adapters and observations consumable by `offer.Compare`. No automatic activation of unverified candidates.

## Steps

- [ ] **1. Write the failing test** — `TestMarketplaceOffers`. Two merchants on a single product URL remain two offers. A tracking URL for one merchant is not a third. A cart price, loyalty badge or third-party merchant cannot imply free shipping. Do not transfer ISBN from an unavailable variant to an available one. A non-book with the same name is excluded.
- [ ] **2. Demonstrate red** — run `go test ./internal/scraper/sites -run "TestMarketplaceOffers|TestAmazon|TestTrendyol|TestHepsiburada"`. Expect the missing contract or the specific behavior above to fail, not a network or environment failure.
- [ ] **3.** Extract seller and variant identity from supported public structured fields or verified markup. Preserve meaningful seller query parameters and source currency. Keep automatic price, conditional price, shipping, mandatory fees and their evidence separate. Replace unconditional membership rows on the new path.
- [ ] **4.** Use distinct fixtures for a valid offer, confirmed empty, blocked response and changed markup per existing source. A challenge must terminate without a proxy or cloud retry. Keep n11, Pazarama and ÇiçekSepeti restricted until there is documented authorization, actual fixtures and a tested adapter.
- [ ] **5. Verify** — repeat `go test ./internal/scraper/sites -run "TestMarketplaceOffers|TestAmazon|TestTrendyol|TestHepsiburada"`; expect PASS. Check the comparison output through `go test ./internal/offer` as well; expect PASS and no cross-merchant price leakage.
- [ ] **6. Commit only this task** — `Keep marketplace seller identity and conditional prices distinct`.
