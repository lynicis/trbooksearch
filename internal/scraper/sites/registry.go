package sites

import (
	"net/url"
	"strings"

	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/scraper"
)

// Adapters lists implementations, not permission to contact their sources.
func Adapters() []scraper.Adapter {
	return []scraper.Adapter{
		NewBkmkitap(), NewKitapyurdu(), NewDR(), NewPandora(), NewIdefix(),
		NewAmazon(), NewTrendyol(), NewHepsiburada(),
		NewNadirkitap(), NewLetgo(), NewDolap(), NewGardrops(),
	}
	if firecrawlEnabled {
		scrapers = append(scrapers,
			NewLetgo(limit),
			NewDolap(limit),
			NewGardrops(limit),
			NewDR(limit),
			NewPandora(limit),
		)
	}
	return scrapers
}
