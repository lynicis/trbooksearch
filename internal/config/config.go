package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"gopkg.in/yaml.v3"
)

// Config holds local routing and buyer settings.
type Config struct {
	Firecrawl FirecrawlConfig       `yaml:"firecrawl"`
	Proxy     ProxyConfig           `yaml:"proxy,omitempty"`
	Sites     map[string]SiteConfig `yaml:"sites,omitempty"`
	Loyalty   LoyaltyConfig         `yaml:"loyalty,omitempty"`
	Delivery  DeliveryConfig        `yaml:"delivery,omitempty"`
}

// FirecrawlConfig holds Firecrawl-specific settings.
type FirecrawlConfig struct {
	APIKey string `yaml:"api_key"`
	APIURL string `yaml:"api_url"`
}

// ProxyConfig holds the default proxy settings by environment variable name.
type ProxyConfig struct {
	Enabled bool   `yaml:"enabled"`
	URLEnv  string `yaml:"url_env,omitempty"`
}

// SiteConfig overrides proxy settings for one platform.
type SiteConfig struct {
	Proxy  string `yaml:"proxy,omitempty"`
	URLEnv string `yaml:"url_env,omitempty"`
}

// LoyaltyConfig holds the reader's opted-in memberships.
type LoyaltyConfig struct {
	AmazonPrime        bool `yaml:"amazon_prime,omitempty"`
	HepsiburadaPremium bool `yaml:"hepsiburada_premium,omitempty"`
	TrendyolElite      bool `yaml:"trendyol_elite,omitempty"`
}

// DeliveryConfig describes a destination at city and district granularity.
type DeliveryConfig struct {
	City     string `yaml:"city,omitempty"`
	District string `yaml:"district,omitempty"`
}

// Route is the effective proxy mode and environment variable name for a platform.
type Route struct {
	Mode   string
	URLEnv string
}

const appName = "trbooksearch"

var proxyEnvName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Route validates only the selected site's effective settings and never reads the proxy URL.
func (c Config) Route(site string) (Route, error) {
	override := c.Sites[site]
	mode := override.Proxy
	if mode == "" {
		mode = "disabled"
		if c.Proxy.Enabled {
			mode = "optional"
		}
	}

	urlEnv := override.URLEnv
	if urlEnv == "" && mode != "disabled" {
		urlEnv = c.Proxy.URLEnv
	}
	if urlEnv != "" && !proxyEnvName.MatchString(urlEnv) {
		return Route{}, errors.New("url_env geçerli bir ortam değişkeni adı olmalı")
	}

	switch mode {
	case "disabled":
		return Route{Mode: mode}, nil
	case "required":
		if urlEnv == "" {
			return Route{}, errors.New("zorunlu proxy için url_env belirtilmeli")
		}
	case "optional":
	default:
		return Route{}, errors.New("proxy modu disabled, required veya optional olmalı")
	}
	return Route{Mode: mode, URLEnv: urlEnv}, nil
}

// Load reads the config file from the XDG config directory.
// Returns a zero Config if the file doesn't exist (not an error).
func Load() (Config, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return Config{}, fmt.Errorf("config dir: %w", err)
	}
	return loadFrom(configDir)
}

// loadFrom reads the config file from the given base config directory.
func loadFrom(configDir string) (Config, error) {
	relPath := filepath.Join(appName, "config.yaml")
	path := filepath.Join(configDir, relPath)

	root, err := os.OpenRoot(configDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Config{}, nil // no config dir is fine
		}
		return Config{}, fmt.Errorf("opening config dir: %w", err)
	}
	defer func() { _ = root.Close() }()

	data, err := root.ReadFile(relPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Config{}, nil // no config file is fine
		}
		return Config{}, fmt.Errorf("reading config: %w", err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		// YAML errors may quote secret-bearing values.
		return Config{}, fmt.Errorf("geçersiz YAML yapılandırması: %s", path)
	}

	// Default API URL
	if cfg.Firecrawl.APIURL == "" {
		cfg.Firecrawl.APIURL = "https://api.firecrawl.dev"
	}

	return cfg, nil
}

// ConfigPath returns the expected config file path for display in error messages.
func ConfigPath() string {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "~/.config/" + appName + "/config.yaml"
	}
	return filepath.Join(configDir, appName, "config.yaml")
}

// Save writes the config to the config file, creating the directory if needed.
func Save(cfg Config) error {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return fmt.Errorf("config dir: %w", err)
	}
	return saveTo(cfg, configDir)
}

// saveTo writes the config to the given base config directory.
func saveTo(cfg Config, configDir string) error {
	dir := filepath.Join(configDir, appName)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("creating config dir: %w", err)
	}

	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshaling config: %w", err)
	}

	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, data, 0600); err != nil {
		return fmt.Errorf("writing config: %w", err)
	}

	return nil
}
