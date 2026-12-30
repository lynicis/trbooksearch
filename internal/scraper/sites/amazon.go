package sites

import (
	"strings"

	"github.com/PuerkitoBio/goquery"

	"github.com/lynicis/trbooksearch/internal/scraper"
)

func NewAmazon() scraper.Adapter {
	return marketplaceAdapter{
		domain: "amazon.com.tr", search: "https://www.amazon.com.tr/s?k={query}&i=stripbooks",
		cards: `[data-component-type="s-search-result"]`, empty: `.s-no-results`,
		membership: "AmazonPrime", badge: ".a-icon-prime", sellerKeys: []string{"smid", "m"},
		tracking:     []string{"qid", "sr", "keywords", "dib", "dib_tag", "sprefix"},
		bookVertical: true, readCard: amazonMarketplaceCard,
	}
}

func amazonMarketplaceCard(s *goquery.Selection) marketplaceCard {
	asin := strings.TrimSpace(s.AttrOr("data-asin", ""))
	if asin == "" || strings.Contains(strings.ToLower(s.Find(".a-color-secondary .a-text-bold").Text()), "sponsor") {
		return marketplaceCard{skip: true}
	}
	authorInfo := s.Find(".a-row.a-size-base.a-color-secondary")
	author := strings.TrimSpace(authorInfo.Find("a.a-size-base").First().Text())
	if author == "" {
		for _, span := range authorInfo.Find("span.a-size-base").EachIter() {
			text := strings.TrimSpace(span.Text())
			if text != "" && text != "–" && !strings.Contains(text, "|") {
				author = text
				break
			}
		}
	}
	return marketplaceCard{
		title:  marketplaceFirst(s.Find("h2 span").First().Text(), s.Find("h2").First().Text()),
		author: author, listing: asin, price: amazonMarketplacePrice(s),
		href: marketplaceFirst(s.Find("h2 a, a:has(h2)").First().AttrOr("href", ""),
			s.Find("a.a-link-normal.s-no-outline").First().AttrOr("href", "")),
	}
}

func amazonMarketplacePrice(s *goquery.Selection) string {
	price := s.Find(".a-price:not(.a-text-price)").First()
	if text := strings.TrimSpace(price.Find(".a-offscreen").First().Text()); text != "" {
		return text
	}
	if price.Length() == 0 && s.Find(".a-price").Length() == 0 {
		price = s
	}
	whole := strings.TrimRight(strings.TrimSpace(price.Find(".a-price-whole").First().Text()), ".,")
	if whole == "" {
		return ""
	}
	if fraction := strings.TrimSpace(price.Find(".a-price-fraction").First().Text()); fraction != "" {
		return whole + "," + fraction
	}
	return whole
}
