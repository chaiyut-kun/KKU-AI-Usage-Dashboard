package config

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/viper"
)

// Config is the top-level configuration structure.
type Config struct {
	Listen   string   `mapstructure:"listen"`
	Upstream Upstream `mapstructure:"upstream"`
	Capture  Capture  `mapstructure:"capture"`
	Storage  Storage  `mapstructure:"storage"`
}

type Upstream struct {
	BaseURL string `mapstructure:"base_url"`
	// APIKey is optional — clients can send their own key.
	// Set via config or KKU_API_KEY env var to have the proxy inject it.
	APIKey string `mapstructure:"api_key"`
}

type Capture struct {
	Usage   bool `mapstructure:"usage"`
	Quota   bool `mapstructure:"quota"`
	Latency bool `mapstructure:"latency"`
}

type Storage struct {
	SQLite SQLiteConfig `mapstructure:"sqlite"`
}

type SQLiteConfig struct {
	Path string `mapstructure:"path"`
}

// Load reads configuration from cfgFile (or ./config.yaml if empty).
func Load(cfgFile string) (*Config, error) {
	home, _ := os.UserHomeDir()
	defaultDB := filepath.Join(home, ".local", "share", "kku-usage.db")

	v := viper.New()
	v.SetDefault("listen", ":8080")
	v.SetDefault("upstream.base_url", "https://gen.ai.kku.ac.th/api/v1")
	v.SetDefault("upstream.api_key", "")
	v.SetDefault("capture.usage", true)
	v.SetDefault("capture.quota", true)
	v.SetDefault("capture.latency", true)
	v.SetDefault("storage.sqlite.path", defaultDB)

	if cfgFile != "" {
		v.SetConfigFile(cfgFile)
	} else {
		v.SetConfigName("config")
		v.SetConfigType("yaml")
		v.AddConfigPath(".")
		v.AddConfigPath(filepath.Join(home, ".config", "kku-proxy"))
	}

	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	// Explicit env override for API key
	if key := os.Getenv("KKU_API_KEY"); key != "" {
		v.Set("upstream.api_key", key)
	}

	if err := v.ReadInConfig(); err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			return nil, err
		}
	}

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, err
	}

	// Expand ~ in SQLite path
	if strings.HasPrefix(cfg.Storage.SQLite.Path, "~/") {
		cfg.Storage.SQLite.Path = filepath.Join(home, cfg.Storage.SQLite.Path[2:])
	}

	return &cfg, nil
}
