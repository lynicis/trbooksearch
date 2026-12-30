package sites

import (
	"github.com/PuerkitoBio/goquery"

	"github.com/lynicis/trbooksearch/internal/scraper"
)

func NewTrendyol() scraper.Adapter {
	return marketplaceAdapter{
		domain: "trendyol.com", search: "https://www.trendyol.com/sr?q={query}&wc=91",
		cards: "a.product-card", empty: ".no-result, .no-results",
		membership: "TrendyolElite", badge: ".elite-badge", sellerKeys: []string{"merchantId"},
		bookVertical: true, readCard: trendyolMarketplaceCard,
	}
}

func trendyolMarketplaceCard(card *goquery.Selection) marketplaceCard {
	return marketplaceCard{
		title:     card.Find("span.product-name").First().Text(),
		publisher: card.Find("span.product-brand").First().Text(),
		href:      card.AttrOr("href", ""),
		price: marketplaceFirst(card.Find("div.sale-price").First().Text(),
			card.Find("div.price-section").First().Text()),
	}
}
