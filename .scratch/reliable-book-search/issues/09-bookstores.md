# Task 09: Extract trustworthy bookstore observations

Status: ready-for-agent

Requires: 01, 04, 07; permissions required for live activation. Read the [plan and global constraints](../../../docs/superpowers/plans/2026-12-30-reliable-book-search.md) and [spec](../spec.md) first. Resolve any listed decision checkpoint before implementing it.

## Files

- Create: `internal/scraper/adapter.go`, `internal/scraper/sites/bookstores_test.go`, `internal/scraper/sites/testdata/bkm_search.html`, `internal/scraper/sites/testdata/bkm_empty.html`.
- Modify under `internal/scraper/sites/`: `bkmkitap.go`, `kitapyurdu.go`, `dr.go`, `pandora.go`, `idefix.go`, `sites_test.go`. Add `kitapsec.go` only with verified usage rights and permitted examples.

## Interfaces

- Consumes: 01 query and batch; 04 source policy; 05 `Router.Fetch` with 06–07 rendering routes.
- Produces: `scraper.FetchFunc func(context.Context, Request) (Page, error)`; `scraper.Adapter` with `Source() Source` and `Find(ctx context.Context, q offer.Query, fetch FetchFunc) (offer.Batch, error)`. Each implementation supplies one platform. `sites.Adapters() []scraper.Adapter` is assembled in 12.

## Steps

- [ ] **1. Write the failing test** — `TestBookstoreFind`. A BKM-shaped positive fixture contains both an ItemList and the hidden empty template. Expect one exact `9786053754794` at `51600` kuruş, not the crossed-out `86000`, and no invented shipping. Missing list alone is not empty: only a rendered negative signal can confirm that result. A layout change must be distinguishable from both.
- [ ] **2. Demonstrate red** — run `go test ./internal/scraper/sites -run "TestBookstoreFind|TestBkm|TestKitapyurdu|TestDR|TestPandora|TestIdefix"`. Expect the missing contract or the specific behavior above to fail, not a network or environment failure.
- [ ] **3.** Implement the new contract beside the current command path until 12. Parse BKM JSON-LD graph/list entries first, verify price currency, product identity, availability and canonical product link. Exclude action links. Test a SKU resembling an ISBN and seller conflicts. Carry unverified fields explicitly.
- [ ] **4.** Migrate the other existing bookstore parsers to the same observation contract with permitted fixtures. Remove hardcoded freight and synthetic benefit rows from the new path. Mark unresolved access in the catalog. For a Kitapseç-shaped offline case, require correctly decoded Turkish, separately confirmed barcode, and delayed supply despite an InStock card.
- [ ] **5.** For each eligible source enrich only relevant, incomplete or conflicting candidates. Use verified next links or controls until the per-site limit or deadline; detect repeats and retain incomplete coverage. Keep Kitap Ambarı, İlknokta and Kidega assessment-only until a real route is verified. Do not fabricate search parameters.
- [ ] **6. Verify** — repeat `go test ./internal/scraper/sites -run "TestBookstoreFind|TestBkm|TestKitapyurdu|TestDR|TestPandora|TestIdefix"`; expect PASS. Require positive, explicit empty and changed-layout fixtures per implemented adapter. No passing fixture authorizes deployment.
- [ ] **7. Commit only this task** — `Extract bookstore evidence without synthetic shipping offers`.
