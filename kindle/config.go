package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type Config struct {
	LanURL           string  `json:"lan_url"`
	RemoteURL        string  `json:"remote_url"`
	Token            string  `json:"token"`
	DeviceName       string  `json:"device_name"`
	FontPath         string  `json:"font_path"`
	FontSize         float64 `json:"font_size"`
	LineHeight       float64 `json:"line_height"`
	FullRefreshEvery int     `json:"full_refresh_every"`
	Brightness       int     `json:"brightness"`
	CacheDir         string  `json:"cache_dir"`
	CacheMaxMB       int     `json:"cache_max_mb"`
}

func defaultConfig(baseDir string) Config {
	return Config{
		LanURL:           "http://192.168.31.200:27200",
		RemoteURL:        "https://nasfinecycle.tailbb4459.ts.net:9443",
		DeviceName:       "Kindle Paperwhite 1",
		FontSize:         28,
		LineHeight:       1.55,
		FullRefreshEvery: 6,
		Brightness:       -1,
		CacheDir:         filepath.Join(baseDir, "cache"),
		CacheMaxMB:       80,
	}
}

func loadConfig(path string) Config {
	cfg := defaultConfig(filepath.Dir(path))
	b, err := os.ReadFile(path)
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(b, &cfg)
	if cfg.DeviceName == "" {
		cfg.DeviceName = "Kindle Paperwhite 1"
	}
	if cfg.FontSize < 16 || cfg.FontSize > 64 {
		cfg.FontSize = 28
	}
	if cfg.LineHeight < 1.1 || cfg.LineHeight > 2.5 {
		cfg.LineHeight = 1.55
	}
	if cfg.FullRefreshEvery <= 0 {
		cfg.FullRefreshEvery = 6
	}
	if cfg.CacheDir == "" {
		cfg.CacheDir = filepath.Join(filepath.Dir(path), "cache")
	}
	if cfg.CacheMaxMB <= 0 {
		cfg.CacheMaxMB = 80
	}
	return cfg
}

func saveConfig(path string, cfg Config) error {
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}
