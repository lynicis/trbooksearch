package sites

import (
	"strings"

	"github.com/PuerkitoBio/goquery"

	"github.com/lynicis/trbooksearch/internal/scraper"
)

func NewHepsiburada() scraper.Adapter {
	return marketplaceAdapter{
		domain: "hepsiburada.com", search: "https://www.hepsiburada.com/ara?q={query}",
		cards: `[class*="productCard-module_article"]`, empty: `[data-test-id="no-result"], [class*="noResult-module"]`,
		membership: "HepsiburadaPremium", badge: `.premium-badge, [class*="premiumBadge"]`,
		sellerKeys: []string{"merchantId", "magaza"}, readCard: hepsiburadaMarketplaceCard,
	}
}

func hepsiburadaMarketplaceCard(card *goquery.Selection) marketplaceCard {
	title := card.Find(`[class*="title-module_titleText"]`).First()
	price := card.Find(`div[class*="price-module_finalPrice"]`).First()
	const fractionSelector = `span[class*="price-module_finalPriceFraction"]`
	fraction := strings.TrimSpace(card.Find(fractionSelector).First().Text())
	value := strings.TrimSpace(price.Text())
	if value != "" && fraction != "" {
		digits := strings.TrimLeft(fraction, ",.")
		switch {
		case price.Find(fractionSelector).Length() != 0 && strings.HasSuffix(value, fraction):
			// Concatenated DOM text may omit the decimal separator.
			whole := strings.TrimRight(strings.TrimSpace(strings.TrimSuffix(value, fraction)), ",.")
			value = whole + "," + digits
		case strings.HasSuffix(value, ","+digits), strings.HasSuffix(value, "."+digits):
			// The integer element already contains the fraction.
		default:
			value = strings.TrimRight(value, ",.") + "," + digits
		}
	}
	return marketplaceCard{
		title: marketplaceFirst(title.AttrOr("title", ""), title.Text()),
		href:  card.Find(`a[class*="productCardLink-module"]`).First().AttrOr("href", ""),
		price: value,
	}
}
