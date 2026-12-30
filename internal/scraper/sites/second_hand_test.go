package sites

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/scraper"
)

func TestSecondHandCopies(t *testing.T) {
	t.Parallel()
	const firstURL = "https://www.nadirkitap.com/dune-kitap49314167.html"
	html := secondHandFixture(t, "nadirkitap")
	batch, err := secondHandFindHTML(t, NewNadirkitap(), offer.Query{Text: "Dune"}, html)
	if err != nil || len(batch.Offers) != 3 || batch.Complete {
		t.Fatalf("expected distinct open copies, not the duplicate, sale or set: %+v %v", batch, err)
	}
	a, b, c := batch.Offers[0], batch.Offers[1], batch.Offers[2]
	if a.ListingID != "49314167" || b.ListingID != "49314168" || a.Seller != "Örnek Sahaf" ||
		a.SellerID != "12345" || b.SellerID != a.SellerID || a.URL != firstURL || a.CheckedAt.IsZero() {
		t.Fatalf("copy identity lost: %+v / %+v", a, b)
	}
	if a.Price != 5000 || a.RawCondition != "Yeni" || a.Condition != "new" || a.Publisher != "İthaki Yayınları / 2020" ||
		a.ISBN != "9786053754794" || a.Availability != "in-stock" {
		t.Fatalf("declared copy evidence lost: %+v", a)
	}
	if a.Shipping != nil || a.ShippingReason == "" || a.Fees != nil || b.Condition != "" || b.RawCondition != "" ||
		b.Availability != "" || b.Shipping == nil || *b.Shipping != 1500 || b.ISBN != "" || b.Fees != nil {
		t.Fatalf("unknown facts inferred or explicit shipment lost: %+v / %+v", a, b)
	}
	if c.Collectible != "signed" || c.Condition != "worn" || c.RawCondition != "Hasarlı" ||
		c.Shipping == nil || *c.Shipping != 2500 {
		t.Fatalf("damage, signature or inline shipment lost: %+v", c)
	}

	limited, err := secondHandFindHTML(t, NewNadirkitap(), offer.Query{Text: "Dune", Limit: 1}, html)
	if err != nil || len(limited.Offers) != 1 || limited.Complete || limited.Offers[0].URL != firstURL {
		t.Fatalf("limit should keep first copy without claiming full coverage: %+v %v", limited, err)
	}
	sets, err := secondHandFindHTML(t, NewNadirkitap(), offer.Query{Text: "Dune", Format: "set"}, html)
	if err != nil || len(sets.Offers) != 1 || !sets.Offers[0].Set || sets.Offers[0].Format != "set" ||
		sets.Offers[0].Shipping == nil || *sets.Offers[0].Shipping != 0 {
		t.Fatalf("a verified set should be available only in set mode: %+v %v", sets, err)
	}
}

func TestLetgoLegacyCards(t *testing.T) {
	t.Parallel()
	batch, err := secondHandFindHTML(t, NewLetgo(), offer.Query{Text: "Test Kitap"}, secondHandFixture(t, "letgo"))
	if err != nil || len(batch.Offers) != 2 {
		t.Fatalf("expected two described cards: %+v %v", batch, err)
	}
	a, b := batch.Offers[0], batch.Offers[1]
	if a.Title != "Test Kitap Letgo" || a.Price != 2500 || a.URL != "https://www.letgo.com/ilan/test-kitap-123" ||
		a.Seller != "" || a.SellerID != "" || a.Condition != "" || a.Shipping != nil || a.Fees != nil ||
		b.Title != "Fallback Kitap Title" || b.Price != 1500 || b.ListingID != "1666201847" {
		t.Fatalf("incorrect body title, image fallback or seller evidence: %+v / %+v", a, b)
	}
}

func TestDolapLegacyCards(t *testing.T) {
	t.Parallel()
	batch, err := secondHandFindHTML(t, NewDolap(), offer.Query{Text: "Test Kitap"}, secondHandFixture(t, "dolap"))
	if err != nil || len(batch.Offers) != 2 {
		t.Fatalf("expected two book cards, not fashion: %+v %v", batch, err)
	}
	a, b := batch.Offers[0], batch.Offers[1]
	if a.Title != "Test Kitap Dolap" || a.Price != 1850 || a.ListingID != "123" || a.Seller != "DolapSeller" ||
		a.RawCondition != "İkinci El" || a.Condition != "" || a.Shipping != nil || a.Fees != nil ||
		b.Title != "Dolap Test Kitap" || b.URL != "https://www.dolap.com/dolap-test-kitap" ||
		b.RawCondition != "Sıfır / Yeni" || b.Condition != "new" {
		t.Fatalf("incorrect listing, category or badge: %+v / %+v", a, b)
	}
}

func TestGardropsLegacyCards(t *testing.T) {
	t.Parallel()
	batch, err := secondHandFindHTML(t, NewGardrops(), offer.Query{Text: "Kitap"}, secondHandFixture(t, "gardrops"))
	if err != nil || len(batch.Offers) != 2 {
		t.Fatalf("expected two described books, not a URL slug by itself: %+v %v", batch, err)
	}
	a, b := batch.Offers[0], batch.Offers[1]
	if a.Title != "Harry Potter Kitap" || a.Price != 4000 || a.ListingID != "12345" || a.SellerID != "67890" ||
		a.Seller != "" || a.Shipping == nil || *a.Shipping != 0 || a.Fees != nil || a.FeesReason == "" ||
		b.Title != "Fallback Gardrops Kitap" || b.Price != 2000 || b.Shipping != nil {
		t.Fatalf("incorrect card title, href IDs or missing charges: %+v / %+v", a, b)
	}
}

func TestNadirkitapConditionAndChargeEvidence(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ raw, want string }{
		{"Yeni", "new"}, {"Yeni gibi", "like-new"}, {"Çok İyi", "very-good"}, {"İyi", "good"},
		{"Kabul Edilebilir", "acceptable"}, {"Yıpranmış", "worn"}, {"Yeni değil", ""}, {"İkinci El", ""},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			const card = `<div class="productsListHover"><a class="nadirBook" href="/kitap/123.html">İlk Baskı Kitap</a>
<a class="price">35,25 TL</a><span class="text-nadir">CONDITION</span><span>500 TL üzeri ücretsiz kargo</span>
<span>Kargo alıcıya ait</span><span hidden>Kargo Bedava</span></div>`
			batch, err := secondHandFindHTML(t, NewNadirkitap(), offer.Query{}, strings.Replace(card, "CONDITION", tc.raw, 1))
			if err != nil || len(batch.Offers) != 1 {
				t.Fatalf("Find: %+v %v", batch, err)
			}
			o := batch.Offers[0]
			if o.Condition != tc.want || o.RawCondition != tc.raw || o.Collectible != "first-print" || o.Shipping != nil ||
				o.Price != 3525 || o.Publisher != "" {
				t.Fatalf("condition or conditional shipping mislabeled: %+v", o)
			}
		})
	}
}

func TestNadirkitapGuessedFreightRemoved(t *testing.T) {
	t.Parallel()
	const card = `<div class="productsListHover"><a class="nadirBook" href="/kitap/777.html">Eski Davranış</a>
<a class="price">12,50 TL</a><span>kargo</span></div>`
	batch, err := secondHandFindHTML(t, NewNadirkitap(), offer.Query{}, card)
	if err != nil || len(batch.Offers) != 1 {
		t.Fatalf("Find: %+v %v", batch, err)
	}
	if o := batch.Offers[0]; o.Shipping != nil || o.ShippingReason == "" {
		t.Fatalf("a bare kargo mention must not become a guessed freight: %+v", o)
	}
}

func TestSecondHandPageOutcomes(t *testing.T) {
	t.Parallel()
	for _, a := range []scraper.Adapter{NewNadirkitap(), NewLetgo(), NewDolap(), NewGardrops()} {
		t.Run(a.Source().Domain, func(t *testing.T) {
			empty := `<main><p>Aramanıza uygun sonuç bulunamadı.</p></main>`
			batch, err := secondHandFindHTML(t, a, offer.Query{Text: "Dune"}, empty)
			if err != nil || !batch.ConfirmedEmpty || !batch.Complete || len(batch.Offers) != 0 {
				t.Fatalf("visible explicit empty: %+v, %v", batch, err)
			}
			for _, tc := range []struct {
				name, html string
				outcome    scraper.Outcome
			}{
				{"blocked", `<title>Access Denied</title>` + empty, scraper.Denied},
				{"hidden empty", `<main hidden><p>Aramanıza uygun sonuç bulunamadı.</p></main>`, scraper.LayoutChanged},
				{"blank", "", scraper.LayoutChanged},
				{"changed markup", `<main><p>Arama</p></main>`, scraper.LayoutChanged},
			} {
				t.Run(tc.name, func(t *testing.T) {
					batch, err := secondHandFindHTML(t, a, offer.Query{Text: "Dune"}, tc.html)
					var fe *scraper.FetchError
					if !errors.As(err, &fe) || fe.Outcome != tc.outcome || batch.ConfirmedEmpty || batch.Complete {
						t.Fatalf("unverified search claimed empty, or wrong outcome: %+v, %v", batch, err)
					}
				})
			}
		})
	}
}

func TestNadirkitapISBNRouteAndVerifiedCharges(t *testing.T) {
	t.Parallel()
	const html = `<div class="productsListHover"><a class="nadirBook" href="/kitap123.html">Örnek Kitap</a>
<a class="price">28 TL</a><span>Kargo Bedava</span><span>ISBN: 605375479X</span>
<meta itemprop="sku" content="9780306406157"></div>`
	batch, err := NewNadirkitap().Find(t.Context(), offer.Query{Text: "farklı", ISBN: "9786053754794"},
		func(_ context.Context, req scraper.Request) (scraper.Page, error) {
			u, err := url.Parse(req.URL)
			if err != nil || u.Hostname() != "www.nadirkitap.com" || u.Path != "/kitapara_sonuc.php" ||
				u.Query().Get("kelime") != "9786053754794" || u.Query().Get("kategori") != "kitap" {
				t.Fatalf("incorrect ISBN search route: %s", req.URL)
			}
			return scraper.Page{HTML: html, FinalURL: req.URL}, nil
		})
	if err != nil || len(batch.Offers) != 1 {
		t.Fatalf("Find: %+v %v", batch, err)
	}
	o := batch.Offers[0]
	if o.ISBN != "9786053754794" || o.DeclaredISBN != "605375479X" || o.Shipping == nil || *o.Shipping != 0 ||
		o.Fees != nil || o.Price != 2800 {
		t.Fatalf("missing explicitly observed terms: %+v", o)
	}
}

func secondHandFindHTML(t *testing.T, a scraper.Adapter, q offer.Query, html string) (offer.Batch, error) {
	t.Helper()
	return a.Find(t.Context(), q, func(_ context.Context, req scraper.Request) (scraper.Page, error) {
		return scraper.Page{HTML: html, FinalURL: req.URL}, nil
	})
}

func secondHandFixture(t *testing.T, site string) string {
	t.Helper()
	data, err := os.ReadFile("testdata/second_hand.html")
	if err != nil {
		t.Fatal(err)
	}
	_, contents, ok := strings.Cut(string(data), "<!-- "+site+" -->")
	if !ok {
		t.Fatalf("missing fixture for %s", site)
	}
	html, _, _ := strings.Cut(contents, "<!-- ")
	return html
}
