package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// Config holds the application configuration.
type Config struct {
	Firecrawl FirecrawlConfig `yaml:"firecrawl"`
}

// FirecrawlConfig holds Firecrawl-specific settings.
type FirecrawlConfig struct {
	APIKey string `yaml:"api_key"`
	APIURL string `yaml:"api_url"`
}

const appName = "trbooksearch"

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
	defer root.Close()

	data, err := root.ReadFile(relPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Config{}, nil // no config file is fine
		}
		return Config{}, fmt.Errorf("reading config: %w", err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parsing config %s: %w", path, err)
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
