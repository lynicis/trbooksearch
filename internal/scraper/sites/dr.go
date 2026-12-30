package sites

import (
	"regexp"

	"github.com/PuerkitoBio/goquery"

	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/scraper"
)

const drDomain = "dr.com.tr"

var drProductPath = regexp.MustCompile(`^(?:/[^/]+-p-[0-9]+|/kitap/(?:[^/]+/)+urunno=[0-9]+)/?$`)

func NewDR() scraper.Adapter {
	return bookstoreAdapter{
		domain: drDomain, search: "https://www.dr.com.tr/search?q={query}&redirect=search&ProductType=Kitap",
		wait:  ".prd-list-item,.product-card",
		empty: "Aramanıza uygun ürün bulunamadı.|Aramanıza uygun ürün bulunamadı|Arama kriterlerinize uygun ürün bulunamadı.",
		parse: drSearch,
	}
}

func drSearch(doc *goquery.Document) bookstoreRows {
	var rows bookstoreRows
	for _, selector := range [...]string{".prd-list-item", ".product-card", ".search-result-item", "[data-product-id]", ".product-item"} {
		var current bookstoreRows
		for _, s := range doc.Find(selector).EachIter() {
			if !bookstoreVisible(s) {
				continue
			}
			current.seen++
			card := offer.Offer{
				Site:      drDomain,
				Title:     bookstoreText(s, ".prd-name,.product-name,.product-title,h3 a,.item-name"),
				Author:    bookstoreText(s, ".prd-author,.product-author,.author-name,.item-author"),
				Publisher: bookstoreText(s, ".prd-publisher,.product-publisher,.publisher-name,.item-publisher"),
				URL:       bookstoreProductLink(s.Find("a[href]"), drDomain, drProductPath),
			}
			price := bookstorePrice(s.Find(".current-price,.sale-price,.prd-price"))
			if price == "" {
				price = bookstorePrice(s.Find(".product-price,.price"))
			}
			if o, ok := bookstoreCard(card, s, price); ok {
				current.offers = append(current.offers, o)
			}
		}
		if len(current.offers) > 0 {
			return current
		}
		rows.seen = max(rows.seen, current.seen)
	}
	return rows
}
