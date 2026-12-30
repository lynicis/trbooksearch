package sites

import (
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/scraper"
)

const idefixDomain = "idefix.com"

var idefixProductPath = regexp.MustCompile(`^/[^/]+-p-[0-9]+/?$`)

func NewIdefix() scraper.Adapter {
	return bookstoreAdapter{
		domain: idefixDomain, search: "https://www.idefix.com/arama?q={query}&kategori=3307",
		wait: "div.justify-self-start", empty: "Aramanıza uygun ürün bulunamadı.|Aramanıza uygun ürün bulunamadı",
		parse: idefixSearch,
	}
}

func idefixSearch(doc *goquery.Document) bookstoreRows {
	var rows bookstoreRows
	for _, s := range doc.Find("div.justify-self-start").EachIter() {
		link := bookstoreProductLink(s.Find("a[href]"), idefixDomain, idefixProductPath)
		if link == "" || !bookstoreVisible(s) {
			continue
		}
		rows.seen++
		publisher := bookstoreText(s, "h3 span.font-semibold")
		title := bookstoreText(s, "h3 span.font-medium")
		if publisher != "" {
			title = strings.TrimSuffix(title, " - "+publisher)
		}
		card := offer.Offer{Site: idefixDomain, URL: link, Title: title, Publisher: publisher}
		var cartPrice string
		for _, label := range s.Find("span.text-secondary-500").EachIter() {
			if !bookstoreVisible(label) {
				continue
			}
			if text, ok := strings.CutPrefix(strings.TrimSpace(label.Text()), "Sepette "); ok {
				if amount, err := offer.ParseTRY(text); err == nil && amount > 0 {
					cartPrice = text
					break
				}
			}
		}
		price := cartPrice
		if price == "" {
			price = bookstorePrice(s.Find(`div[class~="min-h-[1.25rem]"] > span`))
		}
		if o, ok := bookstoreCard(card, s, price); ok {
			if cartPrice != "" {
				bookstoreRecord(&o, "price", "Sepette "+cartPrice)
			}
			rows.offers = append(rows.offers, o)
		}
	}
	return rows
}
