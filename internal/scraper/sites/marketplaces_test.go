package sites

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/scraper"
)

func TestMarketplaceOffers(t *testing.T) {
	t.Parallel()
	html, err := os.ReadFile("testdata/marketplace_offers.html")
	if err != nil {
		t.Fatal(err)
	}
	query := offer.Query{Text: "Dune"}
	batch, err := marketplaceFixtureFind(t, NewTrendyol(), query, string(html))
	if err != nil || batch.ConfirmedEmpty || len(batch.Offers) != 4 {
		t.Fatalf("expected two merchants and two variants, not tracking or non-book rows: %+v, %v", batch, err)
	}
	a, b, cloth, paper := batch.Offers[0], batch.Offers[1], batch.Offers[2], batch.Offers[3]
	if a.SellerID != "12" || b.SellerID != "34" || a.Seller != "Yayın Dağıtım" || b.Seller != "Sahaf Kitap" ||
		a.ListingID == "" || a.ListingID != b.ListingID ||
		a.URL != "https://www.trendyol.com/ithaki-yayinlari/dune-p-101?merchantId=12" ||
		b.URL != "https://www.trendyol.com/ithaki-yayinlari/dune-p-101?merchantId=34" {
		t.Fatalf("lost seller-scoped identity: %+v / %+v", a, b)
	}
	if a.Price != 14990 || a.Shipping == nil || *a.Shipping != 2490 || a.Fees == nil || *a.Fees != 350 ||
		b.Price != 15990 || b.Shipping != nil || b.Fees != nil ||
		a.Evidence["price"] == "" || a.Evidence["shipping"] == "" || a.Evidence["fees"] == "" {
		t.Fatalf("cart or seller charges mixed into the selling price: %+v / %+v", a, b)
	}
	if len(a.Benefits) != 2 || a.Benefits[0].Discount != 2000 || a.Benefits[0].Verified ||
		a.Benefits[1].Membership != "TrendyolElite" || a.Benefits[1].Verified || len(b.Benefits) != 0 {
		t.Fatalf("cart/member offers treated as unconditional or copied to a different merchant: %+v / %+v", a.Benefits, b.Benefits)
	}
	if cloth.VariantID != "cloth" || cloth.ISBN != "9780441172719" || cloth.Availability != "out-of-stock" ||
		paper.VariantID != "paper" || paper.Availability != "in-stock" || paper.ISBN != "" || paper.DeclaredISBN != "" {
		t.Fatalf("variant identity or ISBN was transferred: %+v / %+v", cloth, paper)
	}
	rows := offer.Compare(offer.Query{ISBN: "9786053754794"}, offer.Buyer{TrendyolElite: true}, batch.Offers)
	if len(rows) != 2 || rows[0].Total == nil || *rows[0].Total != 17830 || rows[1].Total != nil {
		t.Fatalf("conditional charges leaked into final totals: %+v", rows)
	}
}

func TestAmazonLegacyCards(t *testing.T) {
	t.Parallel()
	html := `<div data-component-type="s-search-result" data-asin="605375479X">
		<h2><span>Amazon Test Kitap</span><a href="/dp/605375479X/ref=sr_1_1?smid=S123&amp;qid=12">link</a></h2>
		<div class="a-row a-size-base a-color-secondary"><a class="a-size-base">Test Author</a></div>
		<span class="a-price a-text-price"><span class="a-offscreen">95,00 TL</span></span>
		<span class="a-price"><span class="a-offscreen">75,00 TL</span></span>
	</div>
	<div data-component-type="s-search-result" data-asin="B0SPONSOR">
		<div class="a-color-secondary"><span class="a-text-bold">Sponsorlu</span></div>
		<h2><span>Sponsored Book</span><a href="/dp/B0SPONSOR">link</a></h2>
		<span class="a-price"><span class="a-offscreen">99,00 TL</span></span>
	</div>
	<div data-component-type="s-search-result"><h2><span>No ASIN Book</span></h2>
		<span class="a-price"><span class="a-offscreen">10,00 TL</span></span>
	</div>
	<div data-component-type="s-search-result" data-asin="B0FALL">
		<h2><span>Fallback Price Book</span></h2><a class="a-link-normal s-no-outline" href="dp/B0FALL">link</a>
		<div class="a-row a-size-base a-color-secondary"><span class="a-size-base">–</span><span class="a-size-base">Yazar</span></div>
		<span class="a-price-whole">100.</span><span class="a-price-fraction">50</span>
	</div>`
	batch, err := marketplaceFixtureFind(t, NewAmazon(), offer.Query{Text: "test"}, html)
	if err != nil || len(batch.Offers) != 2 {
		t.Fatalf("expected two organic offers: %+v, %v", batch, err)
	}
	first, second := batch.Offers[0], batch.Offers[1]
	if first.Price != 7500 || first.Author != "Test Author" || first.SellerID != "S123" || first.ISBN != "" ||
		first.URL != "https://www.amazon.com.tr/dp/605375479X?smid=S123" ||
		second.Price != 10050 || second.Author != "Yazar" || second.URL != "https://www.amazon.com.tr/dp/B0FALL" {
		t.Fatalf("lost public selling price or fallback metadata: %+v / %+v", first, second)
	}
	marketplaceAssertUnknown(t, first, second)
	limited, err := marketplaceFixtureFind(t, NewAmazon(), offer.Query{Text: "test", Limit: 1}, html)
	if err != nil || len(limited.Offers) != 1 || limited.Complete || limited.Offers[0].ListingID != first.ListingID {
		t.Fatalf("limit should truncate distinct offers, not duplicate membership rows: %+v, %v", limited, err)
	}
}

func TestTrendyolLegacyCards(t *testing.T) {
	t.Parallel()
	html := `<a class="product-card" href="/brand/test-kitap-p-12345?boutiqueId=1&amp;merchantId=2">
		<span class="product-brand">Test Yayınevi</span><span class="product-name">Test Kitap Adı</span>
		<div class="sale-price">35,50 TL</div>
	</a>
	<a class="product-card" href="/brand/test-kitap-p-999">
		<span class="product-brand">Brand</span><span class="product-name">Test Kitap Fiyat</span>
		<div class="price-section">42,00 TL</div>
	</a>
	<a class="product-card" href="/brand/unrelated-p-111">
		<span class="product-brand">Brand</span><span class="product-name">Alakasız Ürün</span>
		<div class="sale-price">10,00 TL</div>
	</a>
	<a class="product-card" href="/brand/test-p-222"><span class="product-name">Test</span>
		<div class="price-section"><span>Sepette 19,90 TL</span></div>
	</a>
	<a class="product-card" href="/brand/test-p-333" itemscope itemtype="https://schema.org/Book">
		<span class="product-name">Test</span><div itemprop="offers" itemscope itemtype="https://schema.org/Offer">
			<meta itemprop="price" content="1.00"><meta itemprop="priceCurrency" content="USD">
		</div>
	</a>`
	batch, err := marketplaceFixtureFind(t, NewTrendyol(), offer.Query{Text: "python kitap"}, html)
	if err != nil || len(batch.Offers) != 3 || batch.Complete {
		t.Fatalf("expected three usable observations from the book vertical, without query filtering: %+v, %v", batch, err)
	}
	a, b, c := batch.Offers[0], batch.Offers[1], batch.Offers[2]
	if a.Title != "Test Kitap Adı" || a.Publisher != "Test Yayınevi" || a.Price != 3550 || a.SellerID != "2" ||
		a.URL != "https://www.trendyol.com/brand/test-kitap-p-12345?boutiqueId=1&merchantId=2" ||
		b.Price != 4200 || c.Title != "Alakasız Ürün" {
		t.Fatalf("legacy cards lost their public prices or identity: %+v", batch.Offers)
	}
	marketplaceAssertUnknown(t, a, b, c)
}

func TestHepsiburadaLegacyCards(t *testing.T) {
	t.Parallel()
	html := `<article class="productCard-module_article_xyz">
		<div class="title-module_titleText_abc" title="Test Hepsiburada Kitap">Test Hepsiburada</div>
		<a class="productCardLink-module_link" href="/test-kitap-p-HB123?magaza=kitapci">Link</a>
		<div class="price-module_finalPrice_def">89,99</div>
	</article>
	<article class="productCard-module_article_xyz">
		<div class="title-module_titleText_abc">Kitap Frac</div>
		<a class="productCardLink-module_link" href="https://adservice.hepsiburada.com/click?redirect=https%3A%2F%2Fwww.hepsiburada.com%2Ffrac-p-123">Link</a>
		<div class="price-module_finalPrice_def">120,50</div><span class="price-module_finalPriceFraction_ghi">50</span>
	</article>
	<article class="productCard-module_article_xyz">
		<div class="title-module_titleText_abc">Kitap Frac İç</div>
		<a class="productCardLink-module_link" href="/frac-p-124">Link</a>
		<div class="price-module_finalPrice_def">230<span class="price-module_finalPriceFraction_ghi">75</span></div>
	</article>
	<article class="productCard-module_article_xyz">
		<div class="title-module_titleText_abc">Kitap</div>
		<a class="productCardLink-module_link" href="https://adservice.hepsiburada.com/click?redirect=https%3A%2F%2Fexample.com%2Fkitap">Link</a>
		<div class="price-module_finalPrice_def">15,00</div>
	</article>
	<article class="productCard-module_article_xyz" itemscope itemtype="https://schema.org/Product">
		<div class="title-module_titleText_abc">Test Hepsiburada Kitap</div><meta itemprop="category" content="Aksesuar">
		<a class="productCardLink-module_link" href="/dune-p-cover">Link</a><div class="price-module_finalPrice_def">35,00</div>
	</article>`
	batch, err := marketplaceFixtureFind(t, NewHepsiburada(), offer.Query{Text: "kitap"}, html)
	if err != nil || len(batch.Offers) != 3 {
		t.Fatalf("expected three safe book URLs: %+v, %v", batch, err)
	}
	a, b, c := batch.Offers[0], batch.Offers[1], batch.Offers[2]
	if a.Title != "Test Hepsiburada Kitap" || a.Price != 8999 || a.SellerID != "kitapci" ||
		a.URL != "https://www.hepsiburada.com/test-kitap-p-HB123?magaza=kitapci" ||
		b.Price != 12050 || b.URL != "https://www.hepsiburada.com/frac-p-123" || c.Price != 23075 {
		t.Fatalf("lost title, seller link or fractional price: %+v", batch.Offers)
	}
	marketplaceAssertUnknown(t, a, b, c)
}

func TestMarketplacePageOutcomes(t *testing.T) {
	t.Parallel()
	for _, site := range []struct {
		adapter scraper.Adapter
		empty   string
		blocked string
		changed string
	}{
		{NewAmazon(), `<div class="s-no-results">Aramanıza uygun sonuç bulunamadı.</div>`,
			`<h1>Sorry, we just need to make sure you're not a robot.</h1><form><input id="captcha"></form>`,
			`<div class="new-search-results">Dune</div>`},
		{NewTrendyol(), `<section class="no-result">Aramanıza uygun ürün bulunamadı.</section>`,
			`<title>Just a moment...</title><form id="challenge-form"></form>`,
			`<article class="new-product-card">Dune</article>`},
		{NewHepsiburada(), `<section data-test-id="no-result">Aramanıza uygun ürün bulunamadı.</section>`,
			`<title>Access Denied</title>`, `<article class="new-title-module">Dune</article>`},
	} {
		t.Run(site.adapter.Source().Domain, func(t *testing.T) {
			t.Parallel()
			for _, tc := range []struct {
				name, html string
				outcome    scraper.Outcome
			}{
				{"empty", site.empty, scraper.ConfirmedEmpty},
				{"blocked", site.blocked, scraper.Denied},
				{"changed", site.changed, scraper.LayoutChanged},
				{"blank", "", scraper.LayoutChanged},
				{"hidden_empty", `<div style="display: none">` + site.empty + `</div>`, scraper.LayoutChanged},
			} {
				t.Run(tc.name, func(t *testing.T) {
					batch, err := marketplaceFixtureFind(t, site.adapter, offer.Query{Text: "Dune"}, tc.html)
					if tc.outcome == scraper.ConfirmedEmpty {
						if err != nil || !batch.Complete || !batch.ConfirmedEmpty || len(batch.Offers) != 0 {
							t.Fatalf("visible empty state not recognized: %+v, %v", batch, err)
						}
						return
					}
					var failure *scraper.FetchError
					if batch.ConfirmedEmpty || !errors.As(err, &failure) || failure.Outcome != tc.outcome || failure.Retryable {
						t.Fatalf("want terminal %s, got %+v, %v", tc.outcome, batch, err)
					}
				})
			}
		})
	}
}

func TestMarketplacePaginationAndConflictingPrices(t *testing.T) {
	t.Parallel()
	first := `<a class="product-card" href="/brand/dune-p-101?merchantId=12">
		<span class="product-name">Dune</span><div class="sale-price">149,90 TL</div>
	</a><a rel="next" href="?q=Dune&amp;wc=91&amp;pi=2">2</a>`
	second := `<a class="product-card" href="/brand/dune-p-101?merchantId=12">
		<span class="product-name">Dune</span><div class="sale-price">49,90 TL</div>
	</a><a class="product-card" href="/brand/dune-p-101?merchantId=34">
		<span class="product-name">Dune</span><div class="sale-price">159,90 TL</div>
	</a>`
	batch, err := NewTrendyol().Find(t.Context(), offer.Query{Text: "Dune"}, func(_ context.Context, req scraper.Request) (scraper.Page, error) {
		switch req.URL {
		case "https://www.trendyol.com/sr?q=Dune&wc=91":
			return scraper.Page{HTML: first, FinalURL: req.URL}, nil
		case "https://www.trendyol.com/sr?pi=2&q=Dune&wc=91":
			return scraper.Page{HTML: second, FinalURL: req.URL}, nil
		default:
			t.Fatalf("unverified page requested: %s", req.URL)
			return scraper.Page{}, nil
		}
	})
	if err != nil || batch.Complete || len(batch.Offers) != 1 ||
		batch.Offers[0].SellerID != "34" || batch.Offers[0].Price != 15990 {
		t.Fatalf("conflicting selling prices should never replace a verified merchant's quote: %+v, %v", batch, err)
	}
}

func marketplaceFixtureFind(t *testing.T, adapter scraper.Adapter, q offer.Query, html string) (offer.Batch, error) {
	t.Helper()
	calls := 0
	return adapter.Find(t.Context(), q, func(_ context.Context, req scraper.Request) (scraper.Page, error) {
		calls++
		if calls > 1 {
			t.Fatal("parser requested another page after a terminal fixture")
		}
		return scraper.Page{HTML: html, FinalURL: req.URL}, nil
	})
}

func marketplaceAssertUnknown(t *testing.T, offers ...offer.Offer) {
	t.Helper()
	for _, o := range offers {
		if o.Shipping != nil || o.Fees != nil || len(o.Benefits) != 0 || o.Availability != "" || o.Condition != "" {
			t.Fatalf("invented charges, membership, stock or condition: %+v", o)
		}
	}
}
