package main

import (
	"testing"
	"time"
)

func TestV206FixedNextEventDSTWallClock(t *testing.T) {
	ny := v206LoadLoc(t, "America/New_York")
	cfg := defaultConfig()
	cfg.Mode = ModeFixed
	cfg.DarkStart = "19:00"
	cfg.LightStart = "07:00"
	cases := []struct {
		name       string
		now        time.Time
		want       time.Time
		wantTarget string
	}{
		{
			"day before spring-forward, 23:00 EST",
			time.Date(2024, 3, 9, 23, 0, 0, 0, ny),
			time.Date(2024, 3, 10, 7, 0, 0, 0, ny), // 07:00 EDT, not 08:00
			"light",
		},
		{
			"spring-forward morning, 06:00 EST",
			time.Date(2024, 3, 10, 6, 0, 0, 0, ny),
			time.Date(2024, 3, 10, 7, 0, 0, 0, ny),
			"light",
		},
		{
			"spring-forward noon, 12:00 EDT",
			time.Date(2024, 3, 10, 12, 0, 0, 0, ny),
			time.Date(2024, 3, 10, 19, 0, 0, 0, ny),
			"dark",
		},
		{
			"day before fall-back, 23:00 EDT",
			time.Date(2024, 11, 2, 23, 0, 0, 0, ny),
			time.Date(2024, 11, 3, 7, 0, 0, 0, ny), // 07:00 EST, not 06:00
			"light",
		},
		{
			"fall-back noon, 12:00 EST",
			time.Date(2024, 11, 3, 12, 0, 0, 0, ny),
			time.Date(2024, 11, 3, 19, 0, 0, 0, ny),
			"dark",
		},
	}
	for _, c := range cases {
		ev := fixedNextEvent(cfg, c.now)
		if !ev.At.Equal(c.want) {
			t.Errorf("%s: next event = %s, want %s", c.name, ev.At.Format(time.RFC3339), c.want.Format(time.RFC3339))
		}
		if ev.Target != c.wantTarget {
			t.Errorf("%s: next target = %q, want %q", c.name, ev.Target, c.wantTarget)
		}
		if ev.At.Hour() != c.want.Hour() {
			t.Errorf("%s: wall clock hour = %d, want %d", c.name, ev.At.Hour(), c.want.Hour())
		}
	}
}

// NextTarget must be the theme the boundary switches TO, derived from the
// event, not by inverting the current theme. This covers a fixed schedule
// that crosses midnight (dark starts 22:00, light starts 06:00).
func TestV206FixedNextEventTargetCrossesMidnight(t *testing.T) {
	ny := v206LoadLoc(t, "America/New_York")
	cfg := defaultConfig()
	cfg.Mode = ModeFixed
	cfg.DarkStart = "22:00"
	cfg.LightStart = "06:00"

	ev := fixedNextEvent(cfg, time.Date(2024, 6, 21, 23, 0, 0, 0, ny))
	if ev.Target != "light" || !ev.At.Equal(time.Date(2024, 6, 22, 6, 0, 0, 0, ny)) {
		t.Errorf("23:00 next = %s -> %q, want 2024-06-22 06:00 light", ev.At.Format(time.RFC3339), ev.Target)
	}
	ev = fixedNextEvent(cfg, time.Date(2024, 6, 22, 5, 0, 0, 0, ny))
	if ev.Target != "light" || !ev.At.Equal(time.Date(2024, 6, 22, 6, 0, 0, 0, ny)) {
		t.Errorf("05:00 next = %s -> %q, want 2024-06-22 06:00 light", ev.At.Format(time.RFC3339), ev.Target)
	}
	ev = fixedNextEvent(cfg, time.Date(2024, 6, 22, 6, 0, 0, 0, ny))
	if ev.Target != "dark" || !ev.At.Equal(time.Date(2024, 6, 22, 22, 0, 0, 0, ny)) {
		t.Errorf("06:00 next = %s -> %q, want 2024-06-22 22:00 dark", ev.At.Format(time.RFC3339), ev.Target)
	}
}

func v206At(day, h, m int) time.Time {
	return time.Date(2024, 6, day, h, m, 0, 0, time.UTC)
}

func TestV206SolarDesiredBoundariesAndWrap(t *testing.T) {
	// Normal day: sunrise 06:30, sunset 18:00.
	sr, ss := v206At(21, 6, 30), v206At(21, 18, 0)
	cases := []struct {
		name string
		now  time.Time
		want string
	}{
		{"just before sunrise", v206At(21, 6, 29), "dark"},
		{"at sunrise", v206At(21, 6, 30), "light"},
		{"midday", v206At(21, 12, 0), "light"},
		{"just before sunset", v206At(21, 17, 59), "light"},
		{"at sunset", v206At(21, 18, 0), "dark"},
		{"after sunset", v206At(21, 23, 59), "dark"},
	}
	for _, c := range cases {
		if got, err := solarDesired(sr, ss, "", c.now); err != nil || got != c.want {
			t.Errorf("%s: solarDesired = %q, %v; want %q", c.name, got, err, c.want)
		}
	}
	// Wrapped solar day (location's solar day crosses the system clock's
	// midnight): sunrise 17:25, sunset 08:31.
	wsr, wss := v206At(21, 17, 25), v206At(21, 8, 31)
	for _, c := range []struct {
		name string
		now  time.Time
		want string
	}{
		{"wrap 03:00", v206At(21, 3, 0), "light"},
		{"wrap 08:30", v206At(21, 8, 30), "light"},
		{"wrap 08:31", v206At(21, 8, 31), "dark"},
		{"wrap 12:00", v206At(21, 12, 0), "dark"},
		{"wrap 17:25", v206At(21, 17, 25), "light"},
		{"wrap 23:59", v206At(21, 23, 59), "light"},
	} {
		if got, err := solarDesired(wsr, wss, "", c.now); err != nil || got != c.want {
			t.Errorf("%s: solarDesired = %q, %v; want %q", c.name, got, err, c.want)
		}
	}
	// Zero times with no polar indicator (invalid/unavailable calculation)
	// keep the conservative dark fallback.
	if got, _ := solarDesired(time.Time{}, time.Time{}, "", v206At(21, 12, 0)); got != "dark" {
		t.Errorf("zero times without polar kind: got %q, want dark", got)
	}
	// A zero on only one side must not panic and must fall back to dark
	// rather than reading minOfDay(zero time) as 00:00 daylight.
	if got, _ := solarDesired(sr, time.Time{}, "", v206At(21, 7, 0)); got != "dark" {
		t.Errorf("half-zero times: got %q, want dark", got)
	}
}
