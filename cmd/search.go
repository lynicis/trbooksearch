package cmd

import (
	"context"
	"fmt"
	"math"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"

	"github.com/lynicis/trbooksearch/internal/cache"
	"github.com/lynicis/trbooksearch/internal/config"
	"github.com/lynicis/trbooksearch/internal/engine"
	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/scraper"
	"github.com/lynicis/trbooksearch/internal/scraper/sites"
	"github.com/lynicis/trbooksearch/internal/tui"
)

var (
	flagISBN, flagFlat, flagFirecrawl, flagRefresh                                 bool
	flagLimit                                                                      int
	flagSites, flagExclude, flagAuthor, flagPublisher, flagFormat, flagCollectible string
	flagMinRelevance                                                               float64
)

var searchCmd = &cobra.Command{
	Use:   "search [kitap adı veya ISBN]",
	Short: "Kitap ara ve fiyatları karşılaştır",
	Long:  "İzinli kaynaklarda ara. Yalnızca aynı baskı ve durumdaki, tüm ücretleri doğrulanmış teklifleri karşılaştır.",
	Args:  cobra.MinimumNArgs(1),
	RunE:  runSearch,
}

func init() {
	f := searchCmd.Flags()
	f.BoolVar(&flagISBN, "isbn", false, "ISBN ile ara")
	f.BoolVar(&flagFlat, "flat", false, "Grup başlıklarını gizle")
	f.IntVar(&flagLimit, "limit", 10, "Site başına en fazla sonuç sayısı")
	f.StringVar(&flagSites, "sites", "", "Sadece belirtilen sitelerde ara (virgülle ayır)")
	f.StringVar(&flagExclude, "exclude", "", "Belirtilen siteleri hariç tut (virgülle ayır)")
	f.BoolVar(&flagFirecrawl, "firecrawl", false, "İzinli sitelerde son seçenek olarak ücretli Firecrawl kullanımına izin ver")
	f.StringVar(&flagAuthor, "author", "", "Yazar adına göre filtrele")
	f.StringVar(&flagPublisher, "publisher", "", "Yayınevi adına göre filtrele")
	f.Float64Var(&flagMinRelevance, "min-relevance", 0.3, "En düşük alaka düzeyi (0–1)")
	f.BoolVar(&flagRefresh, "refresh", false, "Önbellekteki sonuçları yeniden doğrula")
	f.StringVar(&flagFormat, "format", "", "Kitap türü: physical, set, ebook, audio (varsayılan: tek basılı kitap)")
	f.StringVar(&flagCollectible, "collectible", "any", "Nüsha: any, ordinary, signed, first-print, collectible")
	rootCmd.AddCommand(searchCmd)
}

func searchQuery(args []string) (offer.Query, error) {
	q := offer.Query{Text: strings.TrimSpace(strings.Join(args, " ")), Author: flagAuthor, Publisher: flagPublisher, Limit: flagLimit, MinRelevance: flagMinRelevance, Refresh: flagRefresh, Format: flagFormat, Collectible: flagCollectible}
	if q.Text == "" || q.Limit < 1 || math.IsNaN(q.MinRelevance) || q.MinRelevance < 0 || q.MinRelevance > 1 {
		return q, fmt.Errorf("arama metni gerekli; --limit pozitif, --min-relevance 0–1 arasında olmalı")
	}
	switch q.Format {
	case "", "physical", "set", "ebook", "audio":
	default:
		return q, fmt.Errorf("geçersiz --format: physical, set, ebook veya audio seçin")
	}
	switch q.Collectible {
	case "any", "ordinary", "signed", "first-print", "collectible":
	default:
		return q, fmt.Errorf("geçersiz --collectible: any, ordinary, signed, first-print veya collectible seçin")
	}
	if flagISBN {
		isbn, err := offer.NormalizeISBN(q.Text)
		if err != nil {
			return q, fmt.Errorf("geçersiz ISBN: numarayı ve kontrol basamağını doğrulayın")
		}
		q.ISBN = isbn
	}
	return q, nil
}

func selectSources(include, exclude string) ([]scraper.Source, error) {
	filters := [2]map[string]bool{{}, {}}
	for i, s := range []string{include, exclude} {
		if s == "" {
			continue
		}
		for part := range strings.SplitSeq(s, ",") {
			domain := strings.ToLower(strings.TrimSpace(part))
			if _, ok := sites.Lookup(domain); !ok {
				return nil, fmt.Errorf("bilinmeyen site: %q; liste için doctor komutunu kullanın", domain)
			}
			filters[i][domain] = true
		}
	}
	var selected []scraper.Source
	for _, s := range sites.Catalog() {
		if (include == "" || filters[0][s.Domain]) && !filters[1][s.Domain] {
			selected = append(selected, s)
		}
	}
	if len(selected) == 0 {
		return nil, fmt.Errorf("hiçbir site seçilmedi, filtreleri kontrol edin")
	}
	return selected, nil
}

func buyerFor(cfg config.Config) offer.Buyer {
	return offer.Buyer{AmazonPrime: cfg.Loyalty.AmazonPrime, HepsiburadaPremium: cfg.Loyalty.HepsiburadaPremium, TrendyolElite: cfg.Loyalty.TrendyolElite, City: cfg.Delivery.City, District: cfg.Delivery.District}
}

func openCache(cmd *cobra.Command) *cache.Store {
	store, err := cache.Open("")
	if err != nil {
		cmd.PrintErrln("Önbellek açılamadı; canlı arama devam edecek.")
		return nil
	}
	return store
}

func runSearch(cmd *cobra.Command, args []string) error {
	q, err := searchQuery(args)
	if err != nil {
		return err
	}
	selected, err := selectSources(flagSites, flagExclude)
	if err != nil {
		return err
	}
	byDomain := make(map[string]scraper.Adapter)
	for _, a := range sites.Adapters() {
		byDomain[a.Source().Domain] = a
	}
	var active []scraper.Adapter
	var skipped []string
	for _, s := range selected {
		if a := byDomain[s.Domain]; a != nil && s.Eligible(flagSites != "") {
			active = append(active, a)
		} else if flagSites != "" {
			skipped = append(skipped, s.Domain+": "+s.Evidence)
		}
	}
	if len(active) == 0 {
		why := "Kapsam ve izinler için doctor komutunu kullanın."
		if len(skipped) > 0 {
			why = strings.Join(skipped, "; ")
		}
		return fmt.Errorf("aranabilecek izinli kaynak yok. %s", why)
	}
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("yapılandırma okunamadı; config.yaml dosyasını kontrol edin")
	}
	store := openCache(cmd)
	if store != nil {
		defer func() { _ = store.Close() }()
	}
	router := scraper.NewRouter(cfg, flagFirecrawl)
	defer func() { _ = router.Close() }()
	ctx, cancel := context.WithCancel(cmd.Context())
	stream := engine.New(active, router.Fetch, store, buyerFor(cfg)).Search(ctx, q)
	model := tui.NewModel(stream, len(active), flagFlat, skipped...)
	_, err = tea.NewProgram(model, tea.WithContext(ctx)).Run()
	cancel()
	for range stream {
	} // Join workers before closing the browser and SQLite.
	return err
}
