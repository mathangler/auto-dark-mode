package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"
)

// Mode selects how the app decides when to switch themes.
type Mode string

const (
	ModeFixed Mode = "fixed" // user-supplied times
	ModeSolar Mode = "solar" // sunrise/sunset from location
)

// LocationSource is how the app obtains its coordinates.
type LocationSource string

const (
	SourceAuto   LocationSource = "auto"   // GPS, then IP geolocation
	SourceManual LocationSource = "manual" // lat/lon typed by the user
	SourceCity   LocationSource = "city"   // picked from the built-in table
)

// ManualTheme holds a user override. "auto" means follow the schedule.
type ManualTheme string

const (
	ThemeAuto  ManualTheme = "auto"
	ThemeDark  ManualTheme = "dark"
	ThemeLight ManualTheme = "light"
)

// Config is the persisted application settings.
type Config struct {
	Enabled    bool   `json:"enabled"`
	Mode       Mode   `json:"mode"`
	DarkStart  string `json:"darkStart,omitempty"`  // "HH:MM", fixed mode
	LightStart string `json:"lightStart,omitempty"` // "HH:MM", fixed mode

	LocationSource LocationSource `json:"locationSource"`
	// Lat/Lon must round-trip a legitimate 0 (equator / prime meridian), so
	// they are not omitempty: a missing value means "no fix", 0 is data.
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
	City string  `json:"city,omitempty"`

	AutoStart   bool        `json:"autoStart"`
	ManualTheme ManualTheme `json:"manualTheme"`

	// Lang is "en", "zh", or "" to follow the system UI language.
	Lang string `json:"lang"`
	// CloseToTray hides the window to the tray instead of quitting on close.
	CloseToTray bool `json:"closeToTray"`
	// AutoUpdateCheck quietly asks GitHub for a newer release at startup and
	// every few hours.
	AutoUpdateCheck bool `json:"autoUpdateCheck"`

	// Resolved location cache (not persisted directly; recalc each session).
	resolvedLat    float64
	resolvedLon    float64
	resolvedSource string
	resolvedName   string
	lastTransition time.Time
}

func defaultConfig() Config {
	return Config{
		Enabled:         true,
		Mode:            ModeSolar,
		DarkStart:       "19:00",
		LightStart:      "07:00",
		LocationSource:  SourceAuto,
		ManualTheme:     ThemeAuto,
		CloseToTray:     true,
		AutoUpdateCheck: true,
	}
}

func configPath() string {
	base, err := os.UserConfigDir()
	if err != nil {
		base = "."
	}
	return filepath.Join(base, "AutoDarkMode", "config.json")
}

// configBackupPath is where a config that failed to parse/validate is copied
// before the app runs on safe defaults. The original file is left untouched.
func configBackupPath() string {
	return configPath() + ".bak"
}

// loadConfig reads and validates the persisted config.
//
//   - Missing file: defaults, nil error (first run).
//   - Unreadable/parse/validation failure: defaults + error. The caller must
//     NOT overwrite the file: the original stays in place and a byte-for-byte
//     copy is written to config.json.bak so it can be recovered by hand.
//     The app runs on safe defaults for this session and leaves the damaged
//     file alone until the user explicitly saves new settings.
//   - Valid file: normalized config (legacy enum values / missing fields get
//     their defaults) and nil error.
func loadConfig() (Config, error) {
	def := defaultConfig()
	data, err := os.ReadFile(configPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return def, nil
		}
		return def, err
	}
	tmp := defaultConfig()
	if err := json.Unmarshal(data, &tmp); err != nil {
		_ = backupConfigFile(data)
		return def, fmt.Errorf("parse config: %w", err)
	}
	// Explicit empty strings from older/hand-edited files fall back to the
	// defaults before validation (missing keys already did through tmp).
	if tmp.DarkStart == "" {
		tmp.DarkStart = def.DarkStart
	}
	if tmp.LightStart == "" {
		tmp.LightStart = def.LightStart
	}
	cfg, err := normalizeConfig(tmp)
	if err != nil {
		_ = backupConfigFile(data)
		return def, fmt.Errorf("invalid config: %w", err)
	}
	return cfg, nil
}

// backupConfigFile copies a damaged/unreadable config to config.json.bak. The
// original file is never modified here. Best effort: a failure to write the
// backup must not make the app refuse to start.
func backupConfigFile(data []byte) error {
	return writeFileAtomic(configBackupPath(), data, 0o644)
}

// validateConfig is normalizeConfig's validation part, useful for tests and
// for callers that only need to know whether a config is acceptable.
func validateConfig(c Config) error {
	if math.IsNaN(c.Lat) || math.IsInf(c.Lat, 0) || c.Lat < -90 || c.Lat > 90 {
		return fmt.Errorf("invalid latitude %v: must be a finite number between -90 and 90", c.Lat)
	}
	if math.IsNaN(c.Lon) || math.IsInf(c.Lon, 0) || c.Lon < -180 || c.Lon > 180 {
		return fmt.Errorf("invalid longitude %v: must be a finite number between -180 and 180", c.Lon)
	}
	if !validClockValue(c.DarkStart) {
		return fmt.Errorf("invalid dark start time %q: expected HH:MM", c.DarkStart)
	}
	if !validClockValue(c.LightStart) {
		return fmt.Errorf("invalid light start time %q: expected HH:MM", c.LightStart)
	}
	if c.Mode == ModeFixed && c.DarkStart == c.LightStart {
		return errors.New("dark and light start times must differ in fixed mode")
	}
	return nil
}

// validClockValue accepts exactly "HH:MM" (00:00..23:59). time.Parse's "15:04"
// is stricter than the frontend's <input type=time> output needs; this keeps
// hand-edited values like "7:00" or "25:00" from reaching the scheduler.
func validClockValue(s string) bool {
	if len(s) != 5 || s[2] != ':' {
		return false
	}
	for _, c := range []byte{s[0], s[1], s[3], s[4]} {
		if c < '0' || c > '9' {
			return false
		}
	}
	h := int(s[0]-'0')*10 + int(s[1]-'0')
	m := int(s[3]-'0')*10 + int(s[4]-'0')
	return h <= 23 && m <= 59
}

// normalizeConfig coerces every enum-like field to a known value and validates
// the values that would otherwise make the schedule silently wrong. Configs
// can arrive from a hand-edited file or from an older/newer UI, and an unknown
// value used to break the schedule silently (e.g. mode "auto" made the app
// treat the plan as neither solar nor fixed). Invalid coordinates/times now
// fail loudly in SaveConfig (and make loadConfig keep the damaged file + use
// safe defaults) instead of turning into a permanently dark schedule.
func normalizeConfig(c Config) (Config, error) {
	if c.Mode != ModeFixed {
		c.Mode = ModeSolar
	}
	switch c.LocationSource {
	case SourceManual, SourceCity:
	default:
		c.LocationSource = SourceAuto
	}
	switch c.ManualTheme {
	case ThemeDark, ThemeLight:
	default:
		c.ManualTheme = ThemeAuto
	}
	if c.DarkStart == "" {
		c.DarkStart = "19:00"
	}
	if c.LightStart == "" {
		c.LightStart = "07:00"
	}
	if err := validateConfig(c); err != nil {
		return c, err
	}
	return c, nil
}

// writeFileAtomic writes data to path via a same-directory temporary file,
// Sync, and Rename. A crash or power loss therefore leaves either the old file
// or the complete new one, never a truncated JSON document.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Chmod(name, perm); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

func (c *Config) save() error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(configPath(), data, 0o644)
}
