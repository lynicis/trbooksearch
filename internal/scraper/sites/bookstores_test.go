package sites

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"golang.org/x/text/encoding/charmap"

	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/scraper"
)

func TestBookstoreFind(t *testing.T) {
	for _, tc := range []struct {
		name, raw, rendered string
		wantEmpty           bool
		wantError           scraper.Outcome
	}{
		{name: "structured offer wins over hidden template", raw: bookstoreFixture(t, "bkm_search.html")},
		{name: "empty must be rendered", raw: bookstoreFixture(t, "bkm_empty.html"),
			rendered: bookstoreFixture(t, "bkm_empty.html"), wantEmpty: true},
		{name: "rendered empty with category suggestion", raw: `<template><div>Arama kriterlerinize uygun ürün bulunamadı.</div></template>`,
			rendered:  `<section class="ai-search-result" data-v-app><div>Arama kriterlerinize uygun ürün bulunamadı. Yukarıda yer alan aramanıza benzer tahminlere göz atabilir veya kategori menüsünden ilginizi çekenleri inceleyebilirsiniz.</div></section>`,
			wantEmpty: true},
		{name: "rendered message outside mounted results is not empty", raw: `<main></main>`,
			rendered:  `<style>.helper{display:none}</style><p class="helper">Arama kriterlerinize uygun ürün bulunamadı.</p><section class="ai-search-result" data-v-app></section>`,
			wantError: scraper.LayoutChanged},
		{name: "hidden mounted result is not empty", raw: `<main></main>`,
			rendered:  `<section class="ai-search-result" data-v-app hidden><p>Arama kriterlerinize uygun ürün bulunamadı.</p></section>`,
			wantError: scraper.LayoutChanged},
		{name: "hidden ancestor is not empty", raw: `<main hidden><p>Arama kriterlerinize uygun ürün bulunamadı.</p></main>`,
			rendered:  `<main style="DISPLAY: none"><p>Arama kriterlerinize uygun ürün bulunamadı.</p></main>`,
			wantError: scraper.LayoutChanged},
		{name: "changed layout", raw: `<main>Arama</main>`, rendered: `<main>0</main>`, wantError: scraper.LayoutChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls int
			batch, err := NewBkmkitap().Find(t.Context(), offer.Query{ISBN: "9786053754794", Limit: 10},
				func(_ context.Context, req scraper.Request) (scraper.Page, error) {
					calls++
					if req.URL != "https://www.bkmkitap.com/arama?q=9786053754794" || req.Render != (calls == 2) || calls > 2 {
						t.Fatalf("unexpected fetch %d: %+v", calls, req)
					}
					if req.Render {
						return scraper.Page{HTML: tc.rendered, Method: "blood"}, nil
					}
					return scraper.Page{HTML: tc.raw, Method: "http"}, nil
				})
			if tc.wantError != "" {
				bookstoreAssertOutcome(t, err, tc.wantError)
				if batch.ConfirmedEmpty || batch.Complete {
					t.Fatalf("layout change became confirmed coverage: %+v", batch)
				}
				return
			}
			if err != nil || batch.ConfirmedEmpty != tc.wantEmpty {
				t.Fatalf("Find: batch=%+v error=%v", batch, err)
			}
			if tc.wantEmpty {
				if calls != 2 || !batch.Complete || len(batch.Offers) != 0 {
					t.Fatalf("incorrect confirmed empty: calls=%d batch=%+v", calls, batch)
				}
				return
			}
			if batch.Complete || calls != 1 || len(batch.Offers) != 1 {
				t.Fatalf("incomplete page one lost or extended: calls=%d batch=%+v", calls, batch)
			}
			o := batch.Offers[0]
			if o.ISBN != "9786053754794" || o.DeclaredISBN != o.ISBN || o.Title != "Dune" || o.Author != "Frank Herbert" ||
				o.Publisher != "İthaki Yayınları" || o.Format != "physical" || o.Price != 51600 || o.Condition != "new" ||
				o.Availability != "in-stock" || o.URL != "https://www.bkmkitap.com/dune-149980" || o.CheckedAt.IsZero() {
				t.Fatalf("incorrect observed offer: %+v", o)
			}
			bookstoreAssertUnknownCharges(t, o)
		})
	}
}

func TestBkmRejectsUnverifiedOffers(t *testing.T) {
	for _, tc := range []struct{ name, before, after string }{
		{"foreign currency", `"priceCurrency":"TRY"`, `"priceCurrency":"USD"`},
		{"action URL", `"offers":{"@type":"Offer","url":"https://www.bkmkitap.com/dune-149980"`,
			`"offers":{"@type":"Offer","url":"https://www.bkmkitap.com/cart/dune-149980"`},
		{"seller conflict", `"offers":{"@type":"Offer"`,
			`"seller":{"name":"BKM Kitap"},"offers":{"@type":"Offer","seller":{"name":"Başka Mağaza"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			page := strings.Replace(bookstoreFixture(t, "bkm_search.html"), tc.before, tc.after, 1)
			batch, err := bookstoreFindHTML(t, NewBkmkitap(), offer.Query{Text: "Dune"}, page)
			bookstoreAssertOutcome(t, err, scraper.Unverifiable)
			if len(batch.Offers) != 0 || batch.ConfirmedEmpty {
				t.Fatalf("unsafe offer or empty claim: %+v", batch)
			}
		})
	}
}

func TestBkmFallbackAndISBN(t *testing.T) {
	page := `<div class="waw-product" data-price="10,00"><div class="waw-product-item-area"><a href="/kitap/adsiz-123">Link</a></div></div>
<div class="waw-product" data-price="32,50" data-sku="9786053754794">
<div class="waw-product-item-area"><a href="/kitap/test-bkm-123">Link</a></div>
<p class="product-title">BKM Test Kitap</p><p class="txt-title">BKM Yayınevi</p><p class="txt-title">BKM Yazar</p></div>`
	batch, err := bookstoreFindHTML(t, NewBkmkitap(), offer.Query{Text: "Test", Limit: 1}, page)
	if err != nil || len(batch.Offers) != 1 {
		t.Fatalf("Find: batch=%+v error=%v", batch, err)
	}
	o := batch.Offers[0]
	if o.Title != "BKM Test Kitap" || o.Author != "BKM Yazar" || o.Publisher != "BKM Yayınevi" || o.Price != 3250 ||
		o.ISBN != "" || o.DeclaredISBN != "" || o.Availability != "" || o.Format != "" || batch.Complete {
		t.Fatalf("incorrect card evidence: %+v", batch)
	}
	bookstoreAssertUnknownCharges(t, o)
}

func TestBkmEnrichesRelevantIncompleteOffer(t *testing.T) {
	const detail = `<script type="application/ld+json">{
  "@type":["Product","Book"],"name":"Dune","url":"https://www.bkmkitap.com/dune-149980",
  "isbn":"9786053754794","bookFormat":"https://schema.org/Paperback",
  "offers":{"price":"512.00","priceCurrency":"TRY","availability":"https://schema.org/InStock",
    "itemCondition":"https://schema.org/NewCondition"}
}</script>`
	const card = `<div class="waw-product" data-price="516,00" data-sku="9786053754794">
<div class="waw-product-item-area"><a href="/dune-149980">Link</a></div>
<p class="product-title">Dune</p><p class="txt-title">İthaki Yayınları</p><p class="txt-title">Frank Herbert</p></div>`
	var calls int
	batch, err := NewBkmkitap().Find(t.Context(), offer.Query{Text: "Dune", Limit: 10},
		func(_ context.Context, req scraper.Request) (scraper.Page, error) {
			calls++
			switch req.URL {
			case "https://www.bkmkitap.com/arama?q=Dune":
				return scraper.Page{HTML: card}, nil
			case "https://www.bkmkitap.com/dune-149980":
				return scraper.Page{HTML: detail, FinalURL: req.URL}, nil
			default:
				t.Fatalf("unexpected fetch: %+v", req)
				return scraper.Page{}, nil
			}
		})
	if err != nil || calls != 2 || len(batch.Offers) != 1 {
		t.Fatalf("incorrect enrichment: calls=%d batch=%+v err=%v", calls, batch, err)
	}
	o := batch.Offers[0]
	if o.ISBN != "9786053754794" || o.Availability != "in-stock" || o.Condition != "new" || o.Price != 51200 {
		t.Fatalf("offer does not reflect verified detail: %+v", o)
	}
}

func TestBookstoreFindPagination(t *testing.T) {
	page := bookstoreFixture(t, "bkm_search.html")
	startURL := "https://www.bkmkitap.com/arama?q=Dune"
	nextURL := "https://www.bkmkitap.com/arama?page=2&q=Dune"
	for _, tc := range []struct {
		name, next, second  string
		limit, calls, count int
		failure             bool
	}{
		{"follow real link", `?q=Dune&page=2`, strings.ReplaceAll(page, "dune-149980", "dune-149981"), 10, 2, 2, false},
		{"stop at cap", `?q=Dune&page=2`, "", 1, 1, 1, false},
		{"repeat", `?q=Dune`, "", 10, 1, 1, false},
		{"duplicate page", `?q=Dune&page=2`, page, 10, 2, 1, false},
		{"cross-site", `https://example.org/arama?q=Dune&page=2`, "", 10, 1, 1, false},
		{"changed search", `?q=Another&page=2`, "", 10, 1, 1, false},
		{"failure preserves first page", `?q=Dune&page=2`, "", 10, 2, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			batch, err := NewBkmkitap().Find(t.Context(), offer.Query{Text: "Dune", Limit: tc.limit},
				func(_ context.Context, req scraper.Request) (scraper.Page, error) {
					calls++
					switch {
					case calls == 1 && req.URL == startURL:
						return scraper.Page{HTML: page + `<a rel="next" href="` + tc.next + `">Sonraki</a>`}, nil
					case calls == 2 && req.URL == nextURL:
						if tc.failure {
							return scraper.Page{}, &scraper.FetchError{Outcome: scraper.Timeout}
						}
						return scraper.Page{HTML: tc.second}, nil
					default:
						t.Fatalf("unexpected fetch %d: %+v", calls, req)
						return scraper.Page{}, nil
					}
				})
			if tc.failure {
				bookstoreAssertOutcome(t, err, scraper.Timeout)
			} else if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if calls != tc.calls || len(batch.Offers) != tc.count || batch.Complete || batch.ConfirmedEmpty {
				t.Fatalf("incorrect coverage: calls=%d batch=%+v", calls, batch)
			}
		})
	}
}

func TestBookstoreFindMultiplePages(t *testing.T) {
	const start = "https://www.bkmkitap.com/arama?q=Dune"
	const second = "https://www.bkmkitap.com/arama?page=2&q=Dune"
	const third = "https://www.bkmkitap.com/arama?page=3&q=Dune"
	page := strings.Replace(bookstoreFixture(t, "bkm_search.html"), `<button type="button" data-page="2">2</button>`, "", 1)
	page = strings.Replace(page, `"@type":"ItemList"`, `"@type":"ItemList","numberOfItems":3`, 1)
	pages := [3]string{
		page,
		strings.ReplaceAll(page, "dune-149980", "dune-149981"),
		strings.ReplaceAll(page, "dune-149980", "dune-149982"),
	}
	withNext := func(html, href string) string {
		return html + `<a rel="next" href="` + href + `">Sonraki</a>`
	}
	for _, tc := range []struct {
		name                    string
		second, third, thirdURL string
		limit, calls, offers    int
		complete                bool
	}{
		{"three distinct pages", pages[1], pages[2], third, 10, 3, 3, true},
		{"stop at limit on page two", pages[1], "", "", 2, 2, 2, false},
		{"cycle to previously visited page", pages[1], withNext(pages[2], `?q=Dune&page=2`), third, 10, 3, 3, false},
		{"redirect to visited page", pages[1], pages[2], second + "&utm_source=ref", 10, 3, 2, false},
		{"no new offers despite next link", pages[0], pages[2], third, 10, 2, 1, false},
		{"partial page retains valid offers", strings.Replace(pages[1], `}]}`, `},{"item":{"@type":"Book"}}]}`, 1),
			pages[2], third, 10, 3, 3, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			batch, err := NewBkmkitap().Find(t.Context(), offer.Query{Text: "Dune", Limit: tc.limit},
				func(_ context.Context, req scraper.Request) (scraper.Page, error) {
					calls++
					switch {
					case calls == 1 && req.URL == start:
						return scraper.Page{HTML: withNext(pages[0], `?q=Dune&page=2`)}, nil
					case calls == 2 && req.URL == second:
						return scraper.Page{HTML: withNext(tc.second, `?q=Dune&page=3`)}, nil
					case calls == 3 && req.URL == third && tc.calls == 3:
						return scraper.Page{HTML: tc.third, FinalURL: tc.thirdURL}, nil
					default:
						t.Fatalf("unexpected fetch %d: %+v", calls, req)
						return scraper.Page{}, nil
					}
				})
			if err != nil || calls != tc.calls || batch.Complete != tc.complete ||
				len(batch.Offers) != tc.offers || batch.ConfirmedEmpty {
				t.Fatalf("coverage: calls=%d batch=%+v error=%v", calls, batch, err)
			}
			wantURLs := [...]string{
				"https://www.bkmkitap.com/dune-149980",
				"https://www.bkmkitap.com/dune-149981",
				"https://www.bkmkitap.com/dune-149982",
			}
			for i := range batch.Offers {
				if batch.Offers[i].URL != wantURLs[i] {
					t.Fatalf("lost an earlier page or accepted a repeated page: %+v", batch.Offers)
				}
			}
		})
	}
}

func TestBookstoreFindEnrichesOnlyRelevantListing(t *testing.T) {
	const other = `<div class="ky-product"><a href="/kitap/alakasiz-p-1">Link</a>
<div class="ky-product-title">Alakasız Ürün</div><div class="ky-product-sell-price">10,00 TL</div></div>`
	const wanted = `<div class="ky-product"><a href="/kitap/dune-p-2">Link</a>
<div class="ky-product-title">Dune</div><div class="ky-product-author"><a>Frank Herbert</a></div>
<div class="ky-product-sell-price">516,00 TL</div></div>`
	for _, tc := range []struct {
		name, product, elsewhere, wantISBN string
	}{
		{"matching seller", `<table><tr><th>ISBN:</th><td>9786053754794</td></tr></table>`, "", "9786053754794"},
		{"other seller", `<span itemprop="seller">Diğer Mağaza</span><meta itemprop="isbn" content="9786053754794">`, "", ""},
		{"unrelated recommendation", "", `<aside><article itemscope itemtype="https://schema.org/Book"><meta itemprop="isbn" content="9780804429573"></article></aside>`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			batch, err := NewKitapyurdu().Find(t.Context(), offer.Query{Text: "Dune", Limit: 10},
				func(_ context.Context, req scraper.Request) (scraper.Page, error) {
					calls++
					if calls == 1 {
						return scraper.Page{HTML: other + wanted}, nil
					}
					if calls != 2 || req.URL != "https://www.kitapyurdu.com/kitap/dune-p-2" {
						t.Fatalf("unrelated enrichment: %+v", req)
					}
					return scraper.Page{HTML: `<article itemscope itemtype="https://schema.org/Book"><h1>Dune</h1>` +
						`<link itemprop="url" href="` + req.URL + `">` + tc.product + `</article>` + tc.elsewhere, FinalURL: req.URL}, nil
				})
			if err != nil || calls != 2 || len(batch.Offers) != 2 || batch.Offers[1].ISBN != tc.wantISBN || batch.Offers[1].Price != 51600 {
				t.Fatalf("incorrect enrichment: calls=%d batch=%+v err=%v", calls, batch, err)
			}
		})
	}
}

func TestBookstoreFindOfflineSupplierEvidence(t *testing.T) {
	// Kitapseç-shaped input only; there is no registered or callable Kitapseç route.
	html, err := charmap.Windows1254.NewEncoder().String(`<meta charset="windows-1254"><h1>Dune</h1>
<meta itemprop="availability" content="https://schema.org/InStock">
<p>İthaki Yayınları · Tedarikçiden temin edilir, 3-5 iş günü içinde kargoya verilir.</p>
<table><tr><th>Barkod:</th><td>9786053754794</td></tr></table>`)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := bookstoreDocument(html)
	if err != nil {
		t.Fatal(err)
	}
	o := offer.Offer{}
	bookstoreReadFacts(&o, doc.Selection)
	if o.ISBN != "9786053754794" || o.Availability != "orderable" || !strings.Contains(o.Dispatch, "3-5 iş günü") {
		t.Fatalf("supplier delay lost or immediate stock invented: %+v", o)
	}
}

func TestKitapyurduExtraction(t *testing.T) {
	const page = `<div class="ky-product">
<a href="/kitap/test-kitap-p-123">Link</a><div class="ky-product-title">Test Kitap</div>
<div class="ky-product-author"><a>Test Yazar</a></div><div class="ky-product-publisher"><a>Test Yayınevi</a></div>
<div class="ky-product-sell-price">45,90 TL</div></div>
<div class="ky-product"><a href="/kitap/ikinci/456.html">Link</a><div class="ky-product-title">İkinci Kitap</div>
<div class="ky-product-sell-price">20,00 TL</div></div>`
	for _, limit := range []int{1, 2} {
		batch, err := bookstoreFindHTML(t, NewKitapyurdu(), offer.Query{Text: "Kitap", Limit: limit}, page)
		if err != nil || len(batch.Offers) != limit || (limit == 1 && batch.Complete) {
			t.Fatalf("limit %d: batch=%+v error=%v", limit, batch, err)
		}
		o := batch.Offers[0]
		if o.Title != "Test Kitap" || o.Author != "Test Yazar" || o.Publisher != "Test Yayınevi" || o.Price != 4590 ||
			o.URL != "https://www.kitapyurdu.com/kitap/test-kitap-p-123" {
			t.Fatalf("incorrect card: %+v", o)
		}
		if limit == 2 && batch.Offers[1].Title != "İkinci Kitap" {
			t.Fatalf("lost second edition: %+v", batch)
		}
		bookstoreAssertUnknownCharges(t, o)
	}
}

func TestDRFallback(t *testing.T) {
	for _, tc := range []struct {
		name, html, title, link string
		price                   int64
	}{
		{"primary", `<div class="prd-list-item"><div class="prd-name">DR Test Kitap</div>
<div class="prd-author">DR Yazar</div><div class="prd-publisher">DR Yayınevi</div>
<div class="prd-price">55,90 TL</div><a href="/dr-test-kitap-p-123">link</a></div>`, "DR Test Kitap", "/dr-test-kitap-p-123", 5590},
		{"fallback", `<div class="prd-list-item"></div><div class="product-card"><div class="product-name">Fallback DR Book</div>
<div class="product-price"><del>60,00 TL</del><span class="current-price">30,00 TL</span></div>
<a href="/cart/fallback-p-12">Sepete Ekle</a><a href="/kitap/fallback/roman/urunno=123">link</a></div>`,
			"Fallback DR Book", "/kitap/fallback/roman/urunno=123", 3000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			batch, err := bookstoreFindHTML(t, NewDR(), offer.Query{Text: "Book", Limit: 1}, tc.html)
			if err != nil || len(batch.Offers) != 1 {
				t.Fatalf("Find: batch=%+v error=%v", batch, err)
			}
			o := batch.Offers[0]
			if o.Title != tc.title || o.URL != "https://www.dr.com.tr"+tc.link || o.Price != tc.price {
				t.Fatalf("incorrect card: %+v", o)
			}
			if tc.name == "primary" && (o.Author != "DR Yazar" || o.Publisher != "DR Yayınevi") {
				t.Fatalf("missing card metadata: %+v", o)
			}
			bookstoreAssertUnknownCharges(t, o)
		})
	}
}

func TestPandoraSkipsNonBooks(t *testing.T) {
	const page = `<a href="/kitap/arama-yardim"><h3>Yardım</h3><span>44,00 TL</span></a>
<a href="/kitap/test-pandora-kitap/123"><div><h3>Pandora Test Kitap</h3><span>Pandora Yazar</span><p>Pandora Yayınevi</p>
<div><del><span>99,99 TL</span></del><span>45,99 TL</span></div></div></a>`
	batch, err := bookstoreFindHTML(t, NewPandora(), offer.Query{Text: "Pandora", Limit: 1}, page)
	if err != nil || len(batch.Offers) != 1 {
		t.Fatalf("Find: batch=%+v error=%v", batch, err)
	}
	o := batch.Offers[0]
	if o.Title != "Pandora Test Kitap" || o.Author != "Pandora Yazar" || o.Publisher != "Pandora Yayınevi" ||
		o.Price != 4599 || o.URL != "https://www.pandora.com.tr/kitap/test-pandora-kitap/123" {
		t.Fatalf("incorrect card: %+v", o)
	}
	bookstoreAssertUnknownCharges(t, o)
}

func TestIdefixCartAndFallback(t *testing.T) {
	const page = `<div class="justify-self-start"><h3><span class="font-semibold">İthaki Yayınları</span>
<span class="font-medium">Dune - İthaki Yayınları</span></h3>%s
<a href="/dune-ithaki-yayinlari-p-123456#sortId=1">link</a></div>`
	for _, tc := range []struct {
		name, priceHTML string
		price           int64
	}{
		{"cart price", `<span class="text-secondary-500">Sepette 65,00 TL</span>`, 6500},
		{"regular price", `<div class="min-h-[1.25rem]"><span>85,00 TL</span></div>`, 8500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			batch, err := bookstoreFindHTML(t, NewIdefix(), offer.Query{Text: "Dune", Limit: 1}, strings.Replace(page, "%s", tc.priceHTML, 1))
			if err != nil || len(batch.Offers) != 1 {
				t.Fatalf("Find: batch=%+v error=%v", batch, err)
			}
			o := batch.Offers[0]
			if o.Title != "Dune" || o.Publisher != "İthaki Yayınları" || o.Author != "" || o.Price != tc.price ||
				o.URL != "https://www.idefix.com/dune-ithaki-yayinlari-p-123456" || o.Seller != "" {
				t.Fatalf("incorrect card: %+v", o)
			}
			bookstoreAssertUnknownCharges(t, o)
		})
	}
}

func TestBookstoreFindExplicitEmpty(t *testing.T) {
	for _, tc := range []struct {
		adapter scraper.Adapter
		empty   string
	}{
		{NewKitapyurdu(), "Arama kriterlerinize uygun ürün bulunamadı."},
		{NewDR(), "Aramanıza uygun ürün bulunamadı."},
		{NewPandora(), "Aramanıza uygun kitap bulunamadı."},
		{NewIdefix(), "Aramanıza uygun ürün bulunamadı."},
	} {
		t.Run(tc.adapter.Source().Domain, func(t *testing.T) {
			batch, err := bookstoreFindHTML(t, tc.adapter, offer.Query{Text: "Dune"}, `<main><p>`+tc.empty+`</p></main>`)
			if err != nil || !batch.ConfirmedEmpty || !batch.Complete || len(batch.Offers) != 0 {
				t.Fatalf("incorrect explicit empty: batch=%+v error=%v", batch, err)
			}
			batch, err = bookstoreFindHTML(t, tc.adapter, offer.Query{Text: "Dune"}, `<main><h1>Arama</h1><div>Yeni görünüm</div></main>`)
			bookstoreAssertOutcome(t, err, scraper.LayoutChanged)
			if batch.ConfirmedEmpty || batch.Complete {
				t.Fatalf("layout change became complete: %+v", batch)
			}
		})
	}
}

func bookstoreFindHTML(t *testing.T, adapter scraper.Adapter, q offer.Query, html string) (offer.Batch, error) {
	t.Helper()
	return adapter.Find(t.Context(), q, func(_ context.Context, req scraper.Request) (scraper.Page, error) {
		return scraper.Page{HTML: html, FinalURL: req.URL}, nil
	})
}

func bookstoreFixture(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func bookstoreAssertOutcome(t *testing.T, err error, want scraper.Outcome) {
	t.Helper()
	var actual *scraper.FetchError
	if !errors.As(err, &actual) || actual.Outcome != want {
		t.Fatalf("got %v, want %s", err, want)
	}
}

func bookstoreAssertUnknownCharges(t *testing.T, o offer.Offer) {
	t.Helper()
	if o.Shipping != nil || o.Fees != nil || len(o.Benefits) != 0 {
		t.Fatalf("invented charges/benefits: %+v", o)
	}
}
