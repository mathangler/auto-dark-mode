package main

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// v206ConfigEnv points os.UserConfigDir (AppData on Windows) at a throw-away
// directory so tests never touch the real user config. It returns the temp
// root; configPath() lands in <root>\AutoDarkMode\config.json.
func v206ConfigEnv(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("AppData", dir)
	return dir
}

func v206WriteConfig(t *testing.T, data []byte) {
	t.Helper()
	p := configPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir config dir: %v", err)
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

func TestV206ValidateConfigRanges(t *testing.T) {
	good := []Config{
		defaultConfig(),
		func() Config { c := defaultConfig(); c.Lat, c.Lon = 0, 0; return c }(),
		func() Config { c := defaultConfig(); c.Lat, c.Lon = 90, 180; return c }(),
		func() Config { c := defaultConfig(); c.Lat, c.Lon = -90, -180; return c }(),
		func() Config {
			c := defaultConfig()
			c.Mode = ModeFixed
			c.DarkStart, c.LightStart = "00:00", "23:59"
			return c
		}(),
		func() Config { c := defaultConfig(); c.DarkStart, c.LightStart = "07:00", "07:00"; return c }(), // equal is harmless in solar mode
	}
	for i, cfg := range good {
		if err := validateConfig(cfg); err != nil {
			t.Errorf("good config #%d rejected: %v", i, err)
		}
	}

	bad := []struct {
		name string
		mut  func(*Config)
	}{
		{"lat NaN", func(c *Config) { c.Lat = math.NaN() }},
		{"lat +Inf", func(c *Config) { c.Lat = math.Inf(1) }},
		{"lat -Inf", func(c *Config) { c.Lat = math.Inf(-1) }},
		{"lat above 90", func(c *Config) { c.Lat = 90.0001 }},
		{"lat below -90", func(c *Config) { c.Lat = -90.0001 }},
		{"lon NaN", func(c *Config) { c.Lon = math.NaN() }},
		{"lon +Inf", func(c *Config) { c.Lon = math.Inf(1) }},
		{"lon above 180", func(c *Config) { c.Lon = 180.0001 }},
		{"lon below -180", func(c *Config) { c.Lon = -180.0001 }},
		{"darkStart single-digit hour", func(c *Config) { c.DarkStart = "7:00" }},
		{"darkStart 24:00", func(c *Config) { c.DarkStart = "24:00" }},
		{"darkStart 19:60", func(c *Config) { c.DarkStart = "19:60" }},
		{"darkStart missing colon", func(c *Config) { c.DarkStart = "1900" }},
		{"lightStart junk", func(c *Config) { c.LightStart = "abc" }},
		{"lightStart trailing seconds", func(c *Config) { c.LightStart = "07:00:00" }},
		{"fixed equal times", func(c *Config) { c.Mode = ModeFixed; c.DarkStart, c.LightStart = "19:00", "19:00" }},
	}
	for _, c := range bad {
		cfg := defaultConfig()
		c.mut(&cfg)
		if err := validateConfig(cfg); err == nil {
			t.Errorf("%s: validateConfig accepted invalid config %+v", c.name, cfg)
		}
	}
}

func TestV206NormalizeConfigLegacyAndZero(t *testing.T) {
	c := defaultConfig()
	c.Mode = "auto" // legacy/unknown values were healed to solar before
	c.LocationSource = "somewhere"
	c.ManualTheme = "unknown"
	c.DarkStart = ""
	c.LightStart = ""
	c.Lat, c.Lon = 0, 0
	n, err := normalizeConfig(c)
	if err != nil {
		t.Fatalf("normalizeConfig(legacy): %v", err)
	}
	if n.Mode != ModeSolar || n.LocationSource != SourceAuto || n.ManualTheme != ThemeAuto {
		t.Errorf("legacy enums not normalized: mode=%q source=%q manual=%q", n.Mode, n.LocationSource, n.ManualTheme)
	}
	if n.DarkStart != "19:00" || n.LightStart != "07:00" {
		t.Errorf("empty times not defaulted: %q %q", n.DarkStart, n.LightStart)
	}
	if n.Lat != 0 || n.Lon != 0 {
		t.Errorf("legitimate zero coordinates must survive: lat=%v lon=%v", n.Lat, n.Lon)
	}
}

func TestV206AtomicWriteReplacesAndLeavesNoTemp(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.json")
	if err := writeFileAtomic(p, []byte("one"), 0o644); err != nil {
		t.Fatalf("write one: %v", err)
	}
	if err := writeFileAtomic(p, []byte("two"), 0o644); err != nil {
		t.Fatalf("write two: %v", err)
	}
	got, err := os.ReadFile(p)
	if err != nil || string(got) != "two" {
		t.Fatalf("after replace: %q, %v; want two", got, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "config.json" {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("temp file left behind or extra files: %v", names)
	}
}

func TestV206ConfigSaveLoadRoundTripZeroLatLon(t *testing.T) {
	v206ConfigEnv(t)
	cfg := defaultConfig()
	cfg.Enabled = false
	cfg.Mode = ModeFixed
	cfg.DarkStart = "06:30"
	cfg.LightStart = "22:15"
	cfg.LocationSource = SourceManual
	cfg.Lat, cfg.Lon = 0, 0 // legal zero must round-trip (no omitempty)
	cfg.City = ""
	cfg.Lang = "zh"
	cfg.ManualTheme = ThemeDark
	cfg.AutoStart = true
	cfg.CloseToTray = false
	cfg.AutoUpdateCheck = false
	if err := cfg.save(); err != nil {
		t.Fatalf("save: %v", err)
	}
	raw, err := os.ReadFile(configPath())
	if err != nil {
		t.Fatalf("read raw: %v", err)
	}
	if !strings.Contains(string(raw), `"lat": 0`) || !strings.Contains(string(raw), `"lon": 0`) {
		t.Errorf("zero lat/lon were omitted from JSON: %s", raw)
	}
	loaded, err := loadConfig()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !reflect.DeepEqual(loaded, cfg) {
		t.Errorf("round-trip mismatch:\n got %+v\nwant %+v", loaded, cfg)
	}
}

func TestV206LoadConfigMissingUsesDefaults(t *testing.T) {
	v206ConfigEnv(t)
	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("missing config should not be an error: %v", err)
	}
	if !reflect.DeepEqual(cfg, defaultConfig()) {
		t.Errorf("missing config: got %+v, want defaults", cfg)
	}
}

func TestV206LoadConfigCorruptKeepsOriginalAndBackup(t *testing.T) {
	v206ConfigEnv(t)
	bad := []byte(`{"enabled": true, "mode": "solar", `)
	v206WriteConfig(t, bad)

	cfg, err := loadConfig()
	if err == nil {
		t.Fatalf("corrupt config should return an error")
	}
	if !reflect.DeepEqual(cfg, defaultConfig()) {
		t.Errorf("corrupt config should run on safe defaults, got %+v", cfg)
	}
	got, rerr := os.ReadFile(configPath())
	if rerr != nil || string(got) != string(bad) {
		t.Errorf("original corrupt file must be left untouched: got %q, err %v", got, rerr)
	}
	bak, berr := os.ReadFile(configBackupPath())
	if berr != nil || string(bak) != string(bad) {
		t.Errorf("backup %s must hold the original bytes: got %q, err %v", configBackupPath(), bak, berr)
	}
	// A second load must not overwrite the original with defaults either.
	_, _ = loadConfig()
	got, _ = os.ReadFile(configPath())
	if string(got) != string(bad) {
		t.Errorf("loading again overwrote the corrupt original: %q", got)
	}
}

func TestV206LoadConfigInvalidValueKeepsOriginal(t *testing.T) {
	v206ConfigEnv(t)
	bad := []byte(`{"enabled":false,"mode":"fixed","darkStart":"7:00","lightStart":"07:00","lat":999}`)
	v206WriteConfig(t, bad)
	cfg, err := loadConfig()
	if err == nil {
		t.Fatalf("invalid config (lat 999 / 7:00 time) should be rejected")
	}
	if !reflect.DeepEqual(cfg, defaultConfig()) {
		t.Errorf("invalid config should run on safe defaults")
	}
	got, _ := os.ReadFile(configPath())
	if string(got) != string(bad) {
		t.Errorf("invalid original must be kept, got %q", got)
	}
	bak, berr := os.ReadFile(configBackupPath())
	if berr != nil || string(bak) != string(bad) {
		t.Errorf("backup missing/mismatched for invalid config: %q, %v", bak, berr)
	}
}
