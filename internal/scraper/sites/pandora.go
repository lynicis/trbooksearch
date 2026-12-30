package sites

import (
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/scraper"
)

const pandoraDomain = "pandora.com.tr"

var pandoraProductPath = regexp.MustCompile(`^/kitap/[^/]+/[0-9]+/?$`)

func NewPandora() scraper.Adapter {
	return bookstoreAdapter{
		domain: pandoraDomain, search: "https://www.pandora.com.tr/Arama/Keyword?sozcuk={query}",
		wait:  `a[href*="/kitap/"] h3`,
		empty: "Aramanıza uygun kitap bulunamadı.|Aramanıza uygun kitap bulunamadı|Aramanıza uygun ürün bulunamadı.",
		parse: pandoraSearch,
	}
}

func pandoraSearch(doc *goquery.Document) bookstoreRows {
	var rows bookstoreRows
	for _, s := range doc.Find(`a[href*="/kitap/"]`).EachIter() {
		link := bookstoreProductURL(pandoraDomain, s.AttrOr("href", ""), pandoraProductPath)
		heading := s.Find("h3").First()
		if heading.Length() == 0 || link == "" || !bookstoreVisible(s) {
			continue
		}
		rows.seen++
		card := offer.Offer{
			Site: pandoraDomain, URL: link, Title: strings.TrimSpace(heading.Text()),
			Author:    strings.TrimSpace(heading.NextFiltered("span").Text()),
			Publisher: bookstoreText(heading.Parent(), "p"),
		}
		prices := s.Find("span").FilterFunction(func(_ int, span *goquery.Selection) bool {
			text := strings.TrimSpace(span.Text())
			return strings.HasSuffix(text, "TL") || strings.HasSuffix(text, "TRY") || strings.Contains(text, "₺")
		})
		if o, ok := bookstoreCard(card, s, bookstorePrice(prices)); ok {
			rows.offers = append(rows.offers, o)
		}
	}
	return rows
}
