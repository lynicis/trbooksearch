package sites

import (
	"regexp"

	"github.com/PuerkitoBio/goquery"

	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/scraper"
)

const kitapyurduDomain = "kitapyurdu.com"

var kitapyurduProductPath = regexp.MustCompile(`^/kitap/(?:[^/]+-p-[0-9]+|[^/]+/[0-9]+\.html)/?$`)

func NewKitapyurdu() scraper.Adapter {
	return bookstoreAdapter{
		domain: kitapyurduDomain, search: "https://www.kitapyurdu.com/index.php?route=product/search&filter_name={query}",
		wait: ".ky-product", empty: "Arama kriterlerinize uygun ürün bulunamadı.|Arama kriterlerinize uygun ürün bulunamadı",
		parse: kitapyurduSearch,
	}
}

func kitapyurduSearch(doc *goquery.Document) bookstoreRows {
	var rows bookstoreRows
	for _, s := range doc.Find(".ky-product").EachIter() {
		if !bookstoreVisible(s) {
			continue
		}
		rows.seen++
		card := offer.Offer{
			Site: kitapyurduDomain, Title: bookstoreText(s, ".ky-product-title"),
			Author: bookstoreText(s, ".ky-product-author a"), Publisher: bookstoreText(s, ".ky-product-publisher a"),
			URL: bookstoreProductLink(s.Find("a[href]"), kitapyurduDomain, kitapyurduProductPath),
		}
		if o, ok := bookstoreCard(card, s, bookstorePrice(s.Find(".ky-product-sell-price"))); ok {
			rows.offers = append(rows.offers, o)
		}
	}
	return rows
}
