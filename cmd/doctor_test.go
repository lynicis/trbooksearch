package cmd

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lynicis/trbooksearch/internal/cache"
	"github.com/lynicis/trbooksearch/internal/config"
	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/scraper"
	"github.com/lynicis/trbooksearch/internal/scraper/sites"
	"github.com/lynicis/trbooksearch/internal/tui"
)

// doctorAdapter is a controlled stand-in for a site adapter; it never opens sockets.
type doctorAdapter struct {
	source scraper.Source
	find   func(context.Context, offer.Query, scraper.FetchFunc) (offer.Batch, error)
}

func (d doctorAdapter) Source() scraper.Source { return d.source }
func (d doctorAdapter) Find(ctx context.Context, q offer.Query, fetch scraper.FetchFunc) (offer.Batch, error) {
	return d.find(ctx, q, fetch)
}

func doctorSource(domain string, support scraper.Support) scraper.Source {
	return scraper.Source{
		Domain: domain, Name: domain, Category: "bookstore", Support: support,
		Hosts: []string{domain}, Permitted: support != scraper.Restricted, Implemented: true,
		HTTP: true, Evidence: "denetim kanıtı", CheckedAt: time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC),
	}
}

func TestDoctor(t *testing.T) {
	checked := time.Date(2026, 12, 30, 21, 5, 0, 0, time.UTC)
	zero := int64(0)
	batch := offer.Batch{CheckedAt: checked, Complete: true, Offers: []offer.Offer{{
		Site: "healthy.example", URL: "https://healthy.example/dune", ListingID: "dune", Title: "Dune",
		Author: "Frank Herbert", ISBN: "9786053754794", Format: "physical", Condition: "new",
		Collectible: "ordinary", Availability: "in-stock", Price: 51600, Shipping: &zero, Fees: &zero,
		CheckedAt: checked, Evidence: map[string]string{"isbn": "isbn"},
	}}}

	var mu sync.Mutex
	var requests []scraper.Request
	fetch := func(_ context.Context, r scraper.Request) (scraper.Page, error) {
		mu.Lock()
		requests = append(requests, r)
		mu.Unlock()
		switch r.Source.Domain {
		case "healthy.example":
			return scraper.Page{Method: "http", HTML: "<html><body>results</body></html>"}, nil
		case "offline.example":
			return scraper.Page{}, &scraper.FetchError{Outcome: scraper.Failed, Err: errors.New("dial secret-token-1")}
		case "bloodless.example":
			return scraper.Page{Method: "blood"}, scraper.ErrBrowserMissing
		case "broken.example":
			return scraper.Page{Method: "http", HTML: "<div>çöp</div>"}, nil
		}
		return scraper.Page{}, errors.New("beklenmeyen kaynak: " + r.Source.Domain)
	}
	failing := func(domain string, support scraper.Support, classify func(error) error) doctorAdapter {
		return doctorAdapter{doctorSource(domain, support), func(ctx context.Context, _ offer.Query, f scraper.FetchFunc) (offer.Batch, error) {
			_, err := f(ctx, scraper.Request{URL: "https://" + domain + "/search?q=dune"})
			if classify == nil {
				return offer.Batch{}, err
			}
			return offer.Batch{}, classify(err)
		}}
	}
	probes := []scraper.Adapter{
		doctorAdapter{doctorSource("healthy.example", scraper.Partial), func(ctx context.Context, _ offer.Query, f scraper.FetchFunc) (offer.Batch, error) {
			if _, err := f(ctx, scraper.Request{URL: "https://healthy.example/search?q=dune"}); err != nil {
				return offer.Batch{}, err
			}
			return batch, nil
		}},
		failing("offline.example", scraper.Supported, nil),
		failing("bloodless.example", scraper.Supported, nil),
		failing("broken.example", scraper.Supported, func(error) error {
			return &scraper.FetchError{Outcome: scraper.LayoutChanged, Err: errors.New("markup secret-2")}
		}),
	}

	sources := make([]scraper.Source, 0, len(probes)+2)
	for _, p := range probes {
		sources = append(sources, p.Source())
	}
	restricted, _ := sites.Lookup("kitapyurdu.com")
	cloud := doctorSource("cloud.example", scraper.Supported)
	cloud.Cloud = true
	sources = append(sources, restricted, cloud)

	ctx := context.Background()
	events := runProbes(ctx, probes, fetch, nil, offer.Buyer{})
	if len(events) != 4 {
		t.Fatalf("probed events: %d", len(events))
	}

	store, err := cache.Open(filepath.Join(t.TempDir(), "evidence.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	recorded := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	if err := store.Record(ctx, cache.Check{Site: "kitapyurdu.com", Method: "http", Outcome: scraper.Denied, CheckedAt: recorded, SupportCheckedAt: restricted.CheckedAt, Duration: 2 * time.Second}); err != nil {
		t.Fatal(err)
	}
	saved := savedChecks(ctx, store, sources)
	if _, ok := saved["kitapyurdu.com"]; !ok {
		t.Fatal("saved check missing")
	}

	t.Setenv("DOCTOR_PROXY_URL", "socks5://user:secret-pass@proxy.example:1080")
	cfg := config.Config{
		Firecrawl: config.FirecrawlConfig{APIKey: "test-key-123", APIURL: "https://api.firecrawl.dev"},
		Sites:     map[string]config.SiteConfig{"kitapyurdu.com": {Proxy: "required", URLEnv: "DOCTOR_PROXY_URL"}},
	}
	report := doctorSources(sources, events, saved, false) + "\n" + doctorAccess(cfg, sources, false, false, "missing")

	// Support level is an assessment; this run's outcome is separate evidence.
	for _, want := range []string{
		"Destek: kısmi", "Destek: kısıtlı",
		"Bu deneme: sonuç · http · ", " sn · ",
		tui.OutcomeName(scraper.LayoutChanged), tui.OutcomeName(scraper.MissingConfig), "Bağlantı başarısız.",
		"Canlı deneme yok: kısıtlı; izin gerekli",
		"Canlı deneme yok: hazır uyarlama yok",
		"Son kayıt: erişim reddedildi · http · " + recorded.Format(doctorTime),
		"zorunlu proxy — DOCTOR_PROXY_URL: socks5://proxy.example:1080 (kimlik bilgisi tanımlı)",
		"--firecrawl onayı yok, ücretli çağrı yapılmadı",
		"Blood Browser bulunamadı", bloodInstallURL, "Kanıt:",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("report missing %q\n%s", want, report)
		}
	}
	for _, secret := range []string{"secret-token-1", "markup secret-2", "secret-pass", "test-key-123", "user:secret"} {
		if strings.Contains(report, secret) {
			t.Errorf("report leaked %q", secret)
		}
	}

	// Explicit paid-provider consent changes the report, never the call count here.
	if consent := doctorAccess(cfg, sources, true, false, "ok"); !strings.Contains(consent, "onay verildi; 1 uygun kaynak") {
		t.Errorf("cloud consent line: %s", consent)
	}

	// Zero unapproved calls: every request targeted its own permitted host over HTTPS.
	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 4 {
		t.Fatalf("requests: %d", len(requests))
	}
	for _, r := range requests {
		if !strings.HasPrefix(r.URL, "https://"+r.Source.Domain+"/") {
			t.Errorf("unapproved destination %q for %s", r.URL, r.Source.Domain)
		}
	}
}

func TestProbeAdapters(t *testing.T) {
	partial := doctorAdapter{doctorSource("partial.example", scraper.Partial), nil}
	experimental := doctorAdapter{doctorSource("lab.example", scraper.Experimental), nil}
	trapped := doctorAdapter{doctorSource("denied.example", scraper.Restricted), func(context.Context, offer.Query, scraper.FetchFunc) (offer.Batch, error) {
		t.Error("restricted source probed")
		return offer.Batch{}, nil
	}}
	adapters := []scraper.Adapter{partial, experimental, trapped}
	sources := []scraper.Source{partial.Source(), experimental.Source(), trapped.Source()}

	if got := probeAdapters(sources, false, adapters); len(got) != 1 || got[0].Source().Domain != "partial.example" {
		t.Fatalf("implicit probes: %v", got)
	}
	if got := probeAdapters(sources, true, adapters); len(got) != 2 {
		t.Fatalf("explicit probes: %v", got)
	}

	// Current catalog: only BKM Kitap is enabled; restrictions are never contacted.
	all, err := selectSources("", "")
	if err != nil {
		t.Fatal(err)
	}
	got := probeAdapters(all, false, sites.Adapters())
	if len(got) != 1 || got[0].Source().Domain != "bkmkitap.com" {
		t.Fatalf("default catalog probes: %v", got)
	}
}

func TestRunDoctorOffline(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("LocalAppData", filepath.Join(home, "AppData"))

	var stdout, stderr bytes.Buffer
	rootCmd.SetOut(&stdout)
	rootCmd.SetErr(&stderr)
	t.Cleanup(func() { rootCmd.SetArgs(nil) })

	// No configuration and zero eligible sources: report only, no network, no stderr.
	rootCmd.SetArgs([]string{"doctor", "--sites", "kidega.com"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("doctor: %v", err)
	}
	out := stdout.String()
	for _, want := range []string{
		"Destek: etkin değil",
		"Canlı deneme yok: etkin mağaza yok",
		"Canlı doğrulama yapılmadı: izinli ve hazır kaynak yok.",
		"Genel proxy: kapalı.",
		"Firecrawl:",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor output missing %q\n%s", want, out)
		}
	}
	if stderr.Len() > 0 {
		t.Errorf("unexpected stderr: %q", stderr.String())
	}

	// Unknown sites are rejected before any probe.
	rootCmd.SetArgs([]string{"doctor", "--sites", "missing.invalid"})
	if err := rootCmd.Execute(); err == nil || !strings.Contains(err.Error(), "bilinmeyen site") {
		t.Fatalf("unknown site: %v", err)
	}
}

func TestDoctorCmd_Flags(t *testing.T) {
	for name, typ := range map[string]string{"sites": "string", "firecrawl": "bool"} {
		flag := doctorCmd.Flags().Lookup(name)
		if flag == nil {
			t.Fatalf("flag --%s not found on doctor command", name)
		}
		if flag.Value.Type() != typ {
			t.Errorf("flag --%s type = %q, want %q", name, flag.Value.Type(), typ)
		}
	}
}

func TestRootCmd_HasDoctorCommand(t *testing.T) {
	for _, c := range rootCmd.Commands() {
		if c.Name() == "doctor" {
			return
		}
	}
	t.Error("rootCmd does not have a 'doctor' subcommand")
}

func TestDoctorCmd_NoArgs(t *testing.T) {
	rootCmd.SetOut(new(bytes.Buffer))
	rootCmd.SetErr(new(bytes.Buffer))
	t.Cleanup(func() { rootCmd.SetArgs(nil) })
	rootCmd.SetArgs([]string{"doctor", "fazla"})
	if err := rootCmd.Execute(); err == nil {
		t.Error("expected error for extra arguments")
	}
}
