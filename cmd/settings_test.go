package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/lynicis/trbooksearch/internal/config"
)

func TestSetAPIKeyPreservesSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("APPDATA", home)
	const secret = "test-proxy-password"
	t.Setenv("TEST_PROXY_URL", "http://test-user:"+secret+"@proxy.invalid:8080")
	t.Setenv("TEST_SITE_PROXY", "socks5://test-user:"+secret+"@proxy.invalid:1080")

	path := config.ConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	const yaml = `firecrawl:
  api_key: old-key
  api_url: https://provider.invalid
proxy:
  enabled: true
  url_env: TEST_PROXY_URL
sites:
  direct.example:
    proxy: disabled
  required.example:
    proxy: required
    url_env: TEST_SITE_PROXY
loyalty:
  amazon_prime: true
  hepsiburada_premium: true
  trendyol_elite: true
delivery:
  city: İstanbul
  district: Kadıköy
`
	if err := os.WriteFile(path, []byte(yaml), 0600); err != nil {
		t.Fatal(err)
	}
	if err := runSetAPIKey(setAPIKeyCmd, []string{"new-key"}); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Firecrawl.APIKey != "new-key" || cfg.Firecrawl.APIURL != "https://provider.invalid" {
		t.Error("set-api-key did not update the key while preserving the provider URL")
	}
	if !cfg.Loyalty.AmazonPrime || !cfg.Loyalty.HepsiburadaPremium || !cfg.Loyalty.TrendyolElite {
		t.Error("set-api-key lost loyalty settings")
	}
	if cfg.Delivery.City != "İstanbul" || cfg.Delivery.District != "Kadıköy" {
		t.Errorf("set-api-key did not preserve delivery settings: %+v", cfg.Delivery)
	}
	for site, want := range map[string]config.Route{
		"direct.example":   {Mode: "disabled"},
		"required.example": {Mode: "required", URLEnv: "TEST_SITE_PROXY"},
		"other.example":    {Mode: "optional", URLEnv: "TEST_PROXY_URL"},
	} {
		got, err := cfg.Route(site)
		if err != nil || got != want {
			t.Errorf("Route(%q) = %+v, %v; want %+v, nil", site, got, err, want)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte(secret)) {
		t.Error("saved YAML contains resolved proxy credentials")
	}
}
