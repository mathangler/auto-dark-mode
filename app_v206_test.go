package main

import (
	"os"
	"testing"
	"time"
)

// The pure external-change rule: only an Apps value that differs from BOTH
// what this app last wrote/established (expected) and the current scheduled
// target counts as the user changing the theme outside the app.
func TestV206ExternalThemeChangeRule(t *testing.T) {
	cases := []struct {
		name     string
		expected bool
		observed bool
		target   bool
		want     bool
	}{
		{"everything dark", true, true, true, false},
		{"everything light", false, false, false, false},
		{"observed equals expected, target moved on", true, true, false, false},
		{"observed equals expected (light), target dark", false, false, true, false},
		{"observed equals target, expected moved on", true, false, false, false},
		{"observed equals target (dark), expected light", false, true, true, false},
		{"external: expected dark, observed light, target dark", true, false, true, true},
		{"external: expected light, observed dark, target light", false, true, false, true},
	}
	for _, c := range cases {
		if got := externalThemeChangeDetected(c.expected, c.observed, c.target); got != c.want {
			t.Errorf("%s: externalThemeChangeDetected(%v, %v, %v) = %v, want %v", c.name, c.expected, c.observed, c.target, got, c.want)
		}
	}
}

func TestV206PauseInForce(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	if pauseInForce(time.Time{}, now.Add(time.Hour), now) {
		t.Errorf("zero since must mean no pause")
	}
	if !pauseInForce(now.Add(-time.Minute), time.Time{}, now) {
		t.Errorf("zero until must mean indefinite pause")
	}
	if !pauseInForce(now.Add(-time.Hour), now.Add(time.Second), now) {
		t.Errorf("pause should be in force before its boundary")
	}
	if pauseInForce(now.Add(-time.Hour), now, now) {
		t.Errorf("pause must end AT its boundary, not after it")
	}
	if pauseInForce(now.Add(-time.Hour), now.Add(-time.Second), now) {
		t.Errorf("pause should be expired after its boundary")
	}
}

func TestV206PausePlanFingerprint(t *testing.T) {
	base := defaultConfig()
	fp := pausePlanFingerprint(base)
	scheduleMutations := []struct {
		name string
		mut  func(*Config)
	}{
		{"enabled", func(c *Config) { c.Enabled = !c.Enabled }},
		{"manual theme", func(c *Config) { c.ManualTheme = ThemeDark }},
		{"mode", func(c *Config) { c.Mode = ModeFixed }},
		{"dark start", func(c *Config) { c.DarkStart = "18:00" }},
		{"light start", func(c *Config) { c.LightStart = "06:00" }},
		{"location source", func(c *Config) { c.LocationSource = SourceManual }},
		{"city", func(c *Config) { c.City = "Beijing" }},
		{"lat", func(c *Config) { c.Lat = 39.9 }},
		{"lon", func(c *Config) { c.Lon = 116.4 }},
	}
	for _, m := range scheduleMutations {
		c := base
		m.mut(&c)
		if pausePlanFingerprint(c) == fp {
			t.Errorf("%s change must alter the pause plan fingerprint", m.name)
		}
	}
	nonSchedule := []struct {
		name string
		mut  func(*Config)
	}{
		{"lang", func(c *Config) { c.Lang = "zh" }},
		{"close to tray", func(c *Config) { c.CloseToTray = !c.CloseToTray }},
		{"auto update check", func(c *Config) { c.AutoUpdateCheck = !c.AutoUpdateCheck }},
		{"auto start", func(c *Config) { c.AutoStart = !c.AutoStart }},
	}
	for _, m := range nonSchedule {
		c := base
		m.mut(&c)
		if pausePlanFingerprint(c) != fp {
			t.Errorf("%s change must NOT alter the pause plan fingerprint (a language/tray-only save cannot clear a pause)", m.name)
		}
	}
}

func TestV206PausePersistenceLifecycle(t *testing.T) {
	v206ConfigEnv(t)
	a := &App{cfg: defaultConfig()}
	until := time.Now().Add(time.Hour)
	a.enterAutoPauseLocked(until, a.cfg)

	if _, err := os.Stat(autoPausePath()); err != nil {
		t.Fatalf("pause state file was not persisted at %s: %v", autoPausePath(), err)
	}

	// Simulated restart: a fresh App with the same loaded config restores it.
	b := &App{cfg: defaultConfig()}
	b.loadAutoPause()
	b.mu.Lock()
	since, gotUntil := b.pauseSince, b.pauseUntil
	b.mu.Unlock()
	if since.IsZero() {
		t.Fatalf("persisted pause was not restored on reload")
	}
	if d := gotUntil.Sub(until); d > time.Second || d < -time.Second {
		t.Errorf("restored boundary = %s, want ~%s", gotUntil.Format(time.RFC3339), until.Format(time.RFC3339))
	}

	// A pause recorded for a different plan must be ignored (settings edited
	// while the app was closed, or an older leftover).
	c := defaultConfig()
	c.Mode = ModeFixed
	c.DarkStart = "18:00"
	b2 := &App{cfg: c}
	b2.loadAutoPause()
	b2.mu.Lock()
	gotSince := b2.pauseSince
	b2.mu.Unlock()
	if !gotSince.IsZero() {
		t.Errorf("pause for a different plan must be ignored")
	}
	if _, err := os.Stat(autoPausePath()); !os.IsNotExist(err) {
		t.Errorf("ignored pause file should be removed, stat err = %v", err)
	}

	// Indefinite pause (no next boundary, e.g. polar day): empty Until.
	d := &App{cfg: defaultConfig()}
	d.enterAutoPauseLocked(time.Time{}, d.cfg)
	d2 := &App{cfg: defaultConfig()}
	d2.loadAutoPause()
	d2.mu.Lock()
	since2, until2 := d2.pauseSince, d2.pauseUntil
	d2.mu.Unlock()
	if since2.IsZero() || !until2.IsZero() {
		t.Errorf("indefinite pause not restored correctly: since=%v until=%v", since2, until2)
	}

	// An expired boundary is discarded on load.
	e := &App{cfg: defaultConfig()}
	e.enterAutoPauseLocked(time.Now().Add(-time.Minute), e.cfg)
	e2 := &App{cfg: defaultConfig()}
	e2.loadAutoPause()
	e2.mu.Lock()
	since3 := e2.pauseSince
	e2.mu.Unlock()
	if !since3.IsZero() {
		t.Errorf("expired persisted pause must not be restored")
	}
	if _, err := os.Stat(autoPausePath()); !os.IsNotExist(err) {
		t.Errorf("expired pause file should be removed, stat err = %v", err)
	}
}
