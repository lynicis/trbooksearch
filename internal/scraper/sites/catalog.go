package sites

import (
	"slices"
	"time"

	"github.com/lynicis/trbooksearch/internal/scraper"
)

const (
	bookstore   = "bookstore"
	marketplace = "marketplace"
	secondHand  = "second-hand"
)

// Evidence comes from the 2026-12-30 source feasibility study and its recorded robots responses.
var assessedAt = time.Date(2026, time.December, 30, 0, 0, 0, 0, time.UTC)

var sourceCatalog = [...]scraper.Source{
	{
		Domain: "bkmkitap.com", Name: "BKM Kitap", Category: bookstore,
		Support: scraper.Partial, CheckedAt: assessedAt,
		Evidence: "https://www.bkmkitap.com/robots.txt: Content-Signal search=yes; /arama engellenmiyor. " +
			"Yalnızca okuyucunun başlattığı herkese açık arama ve ürün bilgisi. " +
			"Kargo ücreti ve tüm sonuç sayfaları doğrulanmadı. " +
			"Bulut, toplu toplama ve ticari yeniden dağıtım için izin doğrulanmadı.",
		Hosts: []string{"www.bkmkitap.com"}, Permitted: true, Implemented: true,
		HTTP: true, Render: true, MaxConcurrent: 1,
	},
	{
		Domain: "kitapyurdu.com", Name: "Kitapyurdu", Category: bookstore,
		Support: scraper.Experimental, CheckedAt: assessedAt,
		Evidence: "robots.txt isteği güvenlik kontrolüne takıldı; izinli arama yolu doğrulanmadı.",
		Hosts:    []string{"www.kitapyurdu.com"}, Permitted: true, Implemented: true, HTTP: true,
	},
	{
		Domain: "dr.com.tr", Name: "D&R", Category: bookstore,
		Support: scraper.Experimental, CheckedAt: assessedAt,
		Evidence: "robots.txt, /search? yolunu dışlıyor; yetkili katalog erişimi doğrulanmadı.",
		Hosts:    []string{"www.dr.com.tr"}, Permitted: true, Implemented: true, HTTP: true,
	},
	{
		Domain: "pandora.com.tr", Name: "Pandora", Category: bookstore,
		Support: scraper.Experimental, CheckedAt: assessedAt,
		Evidence: "robots.txt hem /Arama/ hem /arama/ yollarını dışlıyor; yetkili katalog erişimi doğrulanmadı.",
		Hosts:    []string{"www.pandora.com.tr"}, Permitted: true, Implemented: true, HTTP: true,
	},
	{
		Domain: "idefix.com", Name: "İdefix", Category: bookstore,
		Support: scraper.Experimental, CheckedAt: assessedAt,
		Evidence: "robots.txt sorgu yollarını kısıtlıyor; arama isteği 200 döndü ama sonuç ve sorgu görünmüyordu. " +
			"İzinli yol doğrulanmadı.",
		Hosts: []string{"www.idefix.com"}, Permitted: true, Implemented: true, HTTP: true,
	},
	{
		Domain: "amazon.com.tr", Name: "Amazon TR", Category: marketplace,
		Support: scraper.Experimental, CheckedAt: assessedAt,
		Evidence: "robots.txt bazı asistan tarayıcılarını dışlıyor; bu kullanım için Creators API izni ve Türkiye kapsamı doğrulanmadı.",
		Hosts:    []string{"www.amazon.com.tr"}, Permitted: true, Implemented: true, HTTP: true,
	},
	{
		Domain: "trendyol.com", Name: "Trendyol", Category: marketplace,
		Support: scraper.Experimental, CheckedAt: assessedAt,
		Evidence: "robots.txt, arama sorgusunu dışlıyor. Satıcı API'si genel katalog arama izni sağlamıyor.",
		Hosts:    []string{"www.trendyol.com"}, Permitted: true, Implemented: true, HTTP: true,
	},
	{
		Domain: "hepsiburada.com", Name: "Hepsiburada", Category: marketplace,
		Support: scraper.Experimental, CheckedAt: assessedAt,
		Evidence: "robots.txt isteği güvenlik sayfası döndürdü; genel arama için yetkili erişim doğrulanmadı.",
		Hosts:    []string{"www.hepsiburada.com"}, Permitted: true, Implemented: true, HTTP: true,
	},
	{
		Domain: "nadirkitap.com", Name: "NadirKitap", Category: secondHand,
		Support: scraper.Experimental, CheckedAt: assessedAt,
		Evidence: "robots.txt isteği güvenlik kontrolüne takıldı; izinli ilan akışı doğrulanmadı.",
		Hosts:    []string{"www.nadirkitap.com"}, Permitted: true, Implemented: true, HTTP: true,
	},
	{
		Domain: "letgo.com", Name: "Letgo", Category: secondHand,
		Support: scraper.Experimental, CheckedAt: assessedAt,
		Evidence: "robots.txt, bu /arama? sorgusunu dışlıyor; yetkili erişim doğrulanmadı.",
		Hosts:    []string{"www.letgo.com"}, Permitted: true, Implemented: true, Render: true,
	},
	{
		Domain: "dolap.com", Name: "Dolap", Category: secondHand,
		Support: scraper.Experimental, CheckedAt: assessedAt,
		Evidence: "robots.txt isteğine erişim reddedildi; izinli ilan araması doğrulanmadı.",
		Hosts:    []string{"dolap.com"}, Permitted: true, Implemented: true, Render: true,
	},
	{
		Domain: "gardrops.com", Name: "Gardrops", Category: secondHand,
		Support: scraper.Experimental, CheckedAt: assessedAt,
		Evidence: "robots.txt isteği güvenlik kontrolüne takıldı; izinli ilan akışı ve kitaba ait teklifler doğrulanmadı.",
		Hosts:    []string{"www.gardrops.com"}, Permitted: true, Implemented: true, Render: true,
	},
	{
		Domain: "kitapsec.com", Name: "Kitapseç", Category: bookstore,
		Support: scraper.Restricted, CheckedAt: assessedAt,
		Evidence: "Arama sonuçları ölçüldü; Üyelik ve Kullanım Sözleşmesi otomatik veri toplama için önceden yazılı izin istiyor.",
	},
	{
		Domain: "n11.com", Name: "n11", Category: marketplace,
		Support: scraper.Restricted, CheckedAt: assessedAt,
		Evidence: "Herkese açık sonuçlar gözlendi; Kullanım Sözleşmesi madde 4.9.7 önceden izin istiyor.",
	},
	{
		Domain: "pazarama.com", Name: "Pazarama", Category: marketplace,
		Support: scraper.Restricted, CheckedAt: assessedAt,
		Evidence: "robots.txt, /arama ve /search yollarını dışlıyor; Üyelik Sözleşmesi madde 3.24(h) otomatik erişimi kısıtlıyor.",
	},
	{
		Domain: "ciceksepeti.com", Name: "ÇiçekSepeti", Category: marketplace,
		Support: scraper.Restricted, CheckedAt: assessedAt,
		Evidence: "Herkese açık sonuçlar gözlendi; Üyelik Sözleşmesi madde 4.10 otomatik erişim için izin istiyor.",
	},
	{
		Domain: "kitapambari.com", Name: "Kitap Ambarı", Category: bookstore,
		Support: scraper.Unavailable, CheckedAt: assessedAt,
		Evidence: "robots.txt isteği 20 saniye içinde yanıtlanmadı; çalışan arama yolu ve koşullar doğrulanmadı.",
	},
	{
		Domain: "ilknokta.com", Name: "İlknokta", Category: bookstore,
		Support: scraper.Unavailable, CheckedAt: assessedAt,
		Evidence: "Her iki alan adında TLS sertifikası ana makine adıyla eşleşmedi; güvenli arama yolu doğrulanmadı.",
	},
	{
		Domain: "kidega.com", Name: "Kidega", Category: bookstore,
		Support: scraper.Inactive, CheckedAt: assessedAt,
		Evidence: "Ana sayfada yalnızca “Coming soon” duyurusu görüldü; çalışan mağaza veya arama yoktu.",
	},
	{
		Domain: "kitantik.com", Name: "Kitantik", Category: secondHand,
		Support: scraper.Restricted, CheckedAt: assessedAt,
		Evidence: "robots.txt, /search/ yolunu dışlıyor; yetkili ilan akışı doğrulanmadı.",
	},
	{
		Domain: "sahibinden.com", Name: "Sahibinden", Category: secondHand,
		Support: scraper.Restricted, CheckedAt: assessedAt,
		Evidence: "Güvenlik ve oturum açma engelleri gözlendi; Kullanım Koşulları veri toplamayı kısıtlıyor.",
	},
}

// Catalog returns a snapshot of all assessed sources, including excluded sites.
func Catalog() []scraper.Source {
	sources := slices.Clone(sourceCatalog[:])
	for i := range sources {
		sources[i].Hosts = slices.Clone(sources[i].Hosts)
	}
	return sources
}

// Lookup returns an independent snapshot of a source by its canonical domain.
func Lookup(domain string) (scraper.Source, bool) {
	for _, s := range sourceCatalog {
		if s.Domain == domain {
			s.Hosts = slices.Clone(s.Hosts)
			return s, true
		}
	}
	return scraper.Source{}, false
}
