package cmd

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/lynicis/trbooksearch/internal/cache"
	"github.com/lynicis/trbooksearch/internal/config"
	"github.com/lynicis/trbooksearch/internal/engine"
	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/scraper"
	"github.com/lynicis/trbooksearch/internal/scraper/sites"
	"github.com/lynicis/trbooksearch/internal/tui"
)

const (
	bloodInstallURL = "https://bloodbrowser.context.dev/docs/install"
	doctorTime      = "02.01.2006 15:04"
	dateOnly        = "02.01.2006"
)

// doctorQuery is the approved validation retrieval: one reader-initiated public
// search per enabled source, never a catalog crawl. Refresh bypasses cache reads.
var doctorQuery = offer.Query{Text: "Dune", Limit: 3, MinRelevance: 0.3, Refresh: true}

var (
	doctorSites     string
	doctorFirecrawl bool
)

var doctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: "Kaynak ve erişim durumunu denetle",
	Long: `Her kaynağın destek düzeyini, kanıtını ve son denetim kaydını raporlar.
İzinli ve hazır kaynaklarda önbelleği atlayarak tek bir doğrulama araması yapar.
Kısıtlı kaynaklara asla istek gönderilmez; ücretli bulut çağrısı yalnızca
--firecrawl onayıyla ve bulut için uygun kaynaklarda yapılır.`,
	Args: cobra.NoArgs,
	RunE: runDoctor,
}

func init() {
	f := doctorCmd.Flags()
	f.StringVar(&doctorSites, "sites", "", "Sadece belirtilen siteleri raporla ve doğrula (virgülle ayır)")
	f.BoolVar(&doctorFirecrawl, "firecrawl", false, "Uygun kaynaklarda son seçenek olarak ücretli Firecrawl kullanımına izin ver")
	rootCmd.AddCommand(doctorCmd)
}

func runDoctor(cmd *cobra.Command, args []string) error {
	sources, err := selectSources(doctorSites, "")
	if err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("yapılandırma okunamadı; config.yaml dosyasını kontrol edin")
	}
	explicit := strings.TrimSpace(doctorSites) != ""
	probes := probeAdapters(sources, explicit, sites.Adapters())
	store := openCache(cmd)
	if store != nil {
		defer func() { _ = store.Close() }()
	}
	var fetch scraper.FetchFunc
	var proxyMu sync.Mutex
	proxyChecks := make(map[string]string)
	if len(probes) > 0 {
		router := scraper.NewRouter(cfg, doctorFirecrawl)
		defer func() { _ = router.Close() }()
		router.ProxyResult = func(site, method string, outcome scraper.Outcome, authRejected bool) {
			line := proxyProbeLine(method, outcome, authRejected)
			proxyMu.Lock()
			proxyChecks[site] = line
			proxyMu.Unlock()
		}
		fetch = router.Fetch
	}
	ctx := cmd.Context()
	events := runProbes(ctx, probes, fetch, store, buyerFor(cfg))
	if err := ctx.Err(); err != nil {
		return err
	}
	saved := savedChecks(ctx, store, sources)
	_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%s\n%s\n",
		doctorSources(sources, events, saved, explicit),
		doctorAccess(cfg, sources, proxyChecks, doctorFirecrawl, explicit, bloodStatus()))
	return nil
}

// probeAdapters keeps only sources the current policy allows contacting:
// experiments need explicit --sites selection and restrictions are never probed.
func probeAdapters(sources []scraper.Source, explicit bool, adapters []scraper.Adapter) []scraper.Adapter {
	byDomain := make(map[string]scraper.Adapter, len(adapters))
	for _, a := range adapters {
		byDomain[a.Source().Domain] = a
	}
	var probes []scraper.Adapter
	for _, s := range sources {
		if a := byDomain[s.Domain]; a != nil && s.Eligible(explicit) {
			probes = append(probes, a)
		}
	}
	return probes
}

func runProbes(ctx context.Context, probes []scraper.Adapter, fetch scraper.FetchFunc, store *cache.Store, buyer offer.Buyer) map[string]engine.Event {
	events := make(map[string]engine.Event, len(probes))
	if len(probes) == 0 {
		return events
	}
	// The engine records sanitized checks itself when the store is present.
	for ev := range engine.New(probes, fetch, store, buyer).Search(ctx, doctorQuery) {
		events[ev.Site] = ev
	}
	return events
}

func savedChecks(ctx context.Context, store *cache.Store, sources []scraper.Source) map[string]cache.Check {
	saved := map[string]cache.Check{}
	if store == nil {
		return saved
	}
	for _, s := range sources {
		if check, err := store.Last(ctx, s.Domain); err == nil {
			saved[s.Domain] = check
		}
	}
	return saved
}

func doctorSources(sources []scraper.Source, events map[string]engine.Event, saved map[string]cache.Check, explicit bool) string {
	var b strings.Builder
	b.WriteString("Kaynaklar:")
	for _, s := range sources {
		fmt.Fprintf(&b, "\n  %s — %s · %s", s.Domain, s.Name, categoryLabel(s.Category))
		fmt.Fprintf(&b, "\n    Destek: %s (değerlendirme: %s)", supportLabel(s.Support), s.CheckedAt.Format(dateOnly))
		if ev, ok := events[s.Domain]; ok {
			b.WriteString("\n    Bu deneme: " + probeLine(ev))
			if ev.Warning != "" {
				b.WriteString("\n    Uyarı: " + ev.Warning)
			}
		} else {
			fmt.Fprintf(&b, "\n    Canlı deneme yok: %s", noProbeReason(s, explicit))
			if check, ok := saved[s.Domain]; ok {
				fmt.Fprintf(&b, "\n    Son kayıt: %s · %s · %s",
					tui.OutcomeName(check.Outcome), methodLabel(check.Method), check.CheckedAt.Format(doctorTime))
			}
		}
		if s.Evidence != "" {
			b.WriteString("\n    Kanıt: " + s.Evidence)
		}
	}
	if len(events) == 0 {
		reason := ""
		if !slices.ContainsFunc(sources, func(s scraper.Source) bool { return s.Eligible(explicit) }) {
			reason = ": izinli ve hazır kaynak yok"
		}
		b.WriteString("\nCanlı doğrulama yapılmadı" + reason + ".")
	}
	return b.String()
}

func probeLine(ev engine.Event) string {
	line := fmt.Sprintf("%s · %s · %s · %s",
		tui.OutcomeName(ev.Outcome), methodLabel(ev.Method), formatDuration(ev.Duration), ev.CheckedAt.Format(doctorTime))
	if ev.Reason != "" {
		line += " — " + ev.Reason
	}
	return line
}

func noProbeReason(s scraper.Source, explicit bool) string {
	switch s.Support {
	case scraper.Restricted:
		return "kısıtlı; izin gerekli"
	case scraper.Unavailable:
		return "çalışan erişim yolu doğrulanmadı"
	case scraper.Inactive:
		return "etkin mağaza yok"
	case scraper.Experimental:
		if !explicit {
			return "deneysel; --sites ile açıkça seçilmeli"
		}
		return "deneysel"
	}
	switch {
	case !s.Permitted:
		return "kısıtlı; izin gerekli"
	case !s.Implemented:
		return "çalışan uyarlama yok"
	}
	return "hazır uyarlama yok"
}

func supportLabel(s scraper.Support) string {
	switch s {
	case scraper.Supported:
		return "desteklenen"
	case scraper.Partial:
		return "kısmi"
	case scraper.Experimental:
		return "deneysel"
	case scraper.Restricted:
		return "kısıtlı"
	case scraper.Unavailable:
		return "erişilemez"
	case scraper.Inactive:
		return "etkin değil"
	}
	return "bilinmiyor"
}

func categoryLabel(c string) string {
	switch c {
	case "bookstore":
		return "kitapçı"
	case "marketplace":
		return "pazaryeri"
	case "second-hand":
		return "ikinci el"
	}
	return c
}

func methodLabel(m string) string {
	if m == "" {
		return "yöntem bilinmiyor"
	}
	return m
}

func formatDuration(d time.Duration) string {
	seconds := fmt.Sprintf("%.2f", d.Seconds())
	if d >= time.Minute {
		seconds = fmt.Sprintf("%.1f", d.Seconds())
	}
	return strings.Replace(seconds, ".", ",", 1) + " sn"
}

func doctorAccess(cfg config.Config, sources []scraper.Source, proxyChecks map[string]string, cloudConsent, explicit bool, browser string) string {
	const notTested = "Canlı proxy: denenmedi."
	lines := []string{"Erişim:", "  " + browserLine(browser)}
	if cfg.Proxy.Enabled {
		defaults := config.Config{Proxy: cfg.Proxy}
		route, err := defaults.Route("")
		if err != nil {
			lines = append(lines, "  Genel proxy: geçersiz yapılandırma — "+err.Error())
		} else {
			lines = append(lines, "  Genel proxy: isteğe bağlı — "+proxyEnvStatus(route.URLEnv))
		}
	} else {
		lines = append(lines, "  Genel proxy: kapalı.")
	}
	inheritedTested := false
	for _, s := range sources {
		check := proxyChecks[s.Domain]
		override := cfg.Sites[s.Domain]
		if override.Proxy == "" && override.URLEnv == "" {
			if check != "" {
				inheritedTested = true
				lines = append(lines, "  "+s.Domain+": "+check)
			}
			continue
		}
		route, err := cfg.Route(s.Domain)
		if err != nil {
			lines = append(lines, "  "+s.Domain+": geçersiz proxy yapılandırması — "+err.Error()+" · "+notTested)
			continue
		}
		if check == "" {
			check = notTested
		}
		switch route.Mode {
		case "disabled":
			lines = append(lines, "  "+s.Domain+": proxy kapalı.")
		case "required":
			lines = append(lines, "  "+s.Domain+": zorunlu proxy — "+proxyEnvStatus(route.URLEnv)+" · "+check)
		default:
			lines = append(lines, "  "+s.Domain+": isteğe bağlı proxy — "+proxyEnvStatus(route.URLEnv)+" · "+check)
		}
	}
	if cfg.Proxy.Enabled && !inheritedTested {
		lines = append(lines, "  Genel proxy — "+notTested)
	}

	cloud := 0
	for _, s := range sources {
		if s.Cloud && s.Eligible(explicit) {
			cloud++
		}
	}
	var cloudLine string
	switch {
	case strings.TrimSpace(cfg.Firecrawl.APIKey) == "":
		cloudLine = "Firecrawl: API anahtarı tanımlı değil; ücretli çağrı yapılmadı."
	case !cloudConsent:
		cloudLine = "Firecrawl: anahtar tanımlı; --firecrawl onayı yok, ücretli çağrı yapılmadı."
	case cloud == 0:
		cloudLine = "Firecrawl: onay verildi; bulut için uygun izinli kaynak yok, ücretli çağrı yapılmadı."
	default:
		cloudLine = fmt.Sprintf("Firecrawl: onay verildi; %d uygun kaynak, gerektiğinde son seçenek olarak kullanılır.", cloud)
	}
	return strings.Join(append(lines, "  "+cloudLine), "\n")
}

func proxyProbeLine(method string, outcome scraper.Outcome, authRejected bool) string {
	status := "erişim başarılı"
	switch {
	case authRejected:
		status = "kimlik doğrulaması reddedildi"
	case outcome != "":
		status = tui.OutcomeName(outcome)
	}
	return "Canlı proxy: " + status + " · " + method
}

// proxyEnvStatus uses the router's URL validation without displaying the address.
func proxyEnvStatus(name string) string {
	if name == "" {
		return "adres değişkeni belirtilmemiş"
	}
	raw := os.Getenv(name)
	if raw == "" {
		return name + " tanımlı değil"
	}
	scheme, credentials := scraper.ProxyURLStatus(raw)
	if scheme == "" {
		return name + ": geçersiz proxy adresi"
	}
	credential := "kimlik bilgisi yok"
	if credentials {
		credential = "kimlik bilgisi tanımlı"
	}
	return name + ": " + scheme + " (" + credential + ")"
}

func bloodStatus() string {
	// shortcut: mirrors blood_process_other.go's build tags; update if Blood adds Windows support.
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		return "unsupported"
	}
	if _, err := exec.LookPath("blood-browser"); err != nil {
		return "missing"
	}
	return "ok"
}

func browserLine(status string) string {
	switch status {
	case "ok":
		return "Yerel tarayıcı: Blood Browser kurulu."
	case "missing":
		return "Yerel tarayıcı: Blood Browser bulunamadı — kurulum: " + bloodInstallURL + " (HTTP kaynakları etkilenmez)."
	default:
		return "Yerel tarayıcı: Blood 0.1.8 bu sistemde yerel hizmet sunmuyor; sayfa oluşturma kullanılamaz."
	}
}
