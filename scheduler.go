package main

import (
	"errors"
	"time"
)

// minOfDay returns minutes since midnight for a time.
func minOfDay(t time.Time) int {
	return t.Hour()*60 + t.Minute()
}

// parseClock parses "HH:MM" into minutes since midnight.
func parseClock(s string) int {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return -1
	}
	return t.Hour()*60 + t.Minute()
}

func fixedDesired(cfg Config, now time.Time) (string, error) {
	d := parseClock(cfg.DarkStart)
	l := parseClock(cfg.LightStart)
	if d < 0 || l < 0 {
		return "", errors.New("invalid fixed times")
	}
	cur := minOfDay(now)
	if d == l {
		return "", errors.New("dark and light start are the same")
	}
	if d < l {
		// dark during the day span [d, l)
		if cur >= d && cur < l {
			return "dark", nil
		}
		return "light", nil
	}
	// crosses midnight: dark overnight
	if cur >= d || cur < l {
		return "dark", nil
	}
	return "light", nil
}

// solarDesired decides the theme from sunrise/sunset clock times. polar is
// "day" or "night" on days with no sunrise/sunset at all: a polar day must be
// light (the old code returned dark for both, treating the midnight sun as
// permanent night). A zero sunrise/sunset without a polar indicator is an
// invalid/unavailable calculation and falls back to dark.
func solarDesired(sunrise, sunset time.Time, polar string, now time.Time) (string, error) {
	switch polar {
	case "day":
		return "light", nil
	case "night":
		return "dark", nil
	}
	if sunrise.IsZero() || sunset.IsZero() {
		return "dark", nil
	}
	cur := minOfDay(now)
	sr := minOfDay(sunrise)
	ss := minOfDay(sunset)
	if sr <= ss {
		if cur >= sr && cur < ss {
			return "light", nil
		}
		return "dark", nil
	}
	// Sunrise is later in the (local) day than sunset — this happens whenever
	// the selected location's solar day crosses local midnight (e.g. New York
	// seen from a Beijing clock: rise 17:25, set 08:31). Daylight then runs
	// from sunrise to midnight and from midnight to sunset; the old code
	// treated this as permanent night, so such a location stayed dark all day.
	if cur >= sr || cur < ss {
		return "light", nil
	}
	return "dark", nil
}

// desiredTheme computes whether the current time should be dark or light from
// an explicit config snapshot. cfg is a value, never read from a.cfg here:
// callers may hold no lock at all, and every read of the shared App config
// must go through a snapshot taken under a.mu.
func (a *App) desiredTheme(cfg Config, now time.Time) (string, error) {
	switch cfg.Mode {
	case ModeFixed:
		return fixedDesired(cfg, now)
	case ModeSolar:
		loc := a.currentLocation()
		if loc.Error != "" {
			if loc.pending {
				return "", errLocationPending
			}
			return "", errors.New(loc.Error)
		}
		sr, ss, polar := sunTimesPolar(loc.Lat, loc.Lon, now)
		return solarDesired(sr, ss, polar, now)
	}
	return "", nil
}

// transitionEvent is one scheduled theme boundary together with the theme it
// switches to. NextTarget is derived from the event itself (fixed: darkStart
// -> dark, lightStart -> light; solar: sunrise -> light, sunset -> dark), not
// by inverting the current theme.
type transitionEvent struct {
	At     time.Time
	Target string
}

// fixedNextEvent returns the next darkStart/lightStart boundary after now.
// Candidates are built with time.Date on the wall clock, so a fixed "07:00"
// still means 07:00 local time on a DST-change day (base.Add(7h) from midnight
// used to display 08:00 on the spring-forward day).
func fixedNextEvent(cfg Config, now time.Time) transitionEvent {
	loc := now.Location()
	var events []transitionEvent
	for _, d := range []time.Time{now, now.AddDate(0, 0, 1)} {
		if h, m := parseClockHMS(cfg.DarkStart); h >= 0 {
			events = append(events, transitionEvent{
				At:     time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, loc),
				Target: "dark",
			})
		}
		if h, m := parseClockHMS(cfg.LightStart); h >= 0 {
			events = append(events, transitionEvent{
				At:     time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, loc),
				Target: "light",
			})
		}
	}
	return earliestFutureEvent(events, now)
}

// solarNextEvent returns the next sunrise/sunset instant after now for the
// given coordinates, with the theme that follows from it. Today's and
// tomorrow's local dates are considered; zero (no event in that window) is
// returned during polar day/night.
func solarNextEvent(lat, lon float64, now time.Time) transitionEvent {
	var events []transitionEvent
	for _, d := range []time.Time{now, now.AddDate(0, 0, 1)} {
		sr, ss := sunTimes(lat, lon, d)
		if !sr.IsZero() {
			events = append(events, transitionEvent{At: sr, Target: "light"})
		}
		if !ss.IsZero() {
			events = append(events, transitionEvent{At: ss, Target: "dark"})
		}
	}
	return earliestFutureEvent(events, now)
}

// nextThemeEvent returns the next scheduled boundary and the theme it switches
// to. It accepts a config snapshot (no unlocked a.cfg read).
func (a *App) nextThemeEvent(cfg Config, now time.Time) (time.Time, string) {
	switch cfg.Mode {
	case ModeSolar:
		loc := a.currentLocation()
		if loc.Error != "" {
			return time.Time{}, ""
		}
		ev := solarNextEvent(loc.Lat, loc.Lon, now)
		return ev.At, ev.Target
	default: // fixed
		ev := fixedNextEvent(cfg, now)
		return ev.At, ev.Target
	}
}

func parseClockHMS(s string) (int, int) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return -1, -1
	}
	return t.Hour(), t.Minute()
}

func earliestFuture(times []time.Time, now time.Time) time.Time {
	var best time.Time
	for _, t := range times {
		if t.After(now) && (best.IsZero() || t.Before(best)) {
			best = t
		}
	}
	return best
}

func earliestFutureEvent(events []transitionEvent, now time.Time) transitionEvent {
	var best transitionEvent
	for _, ev := range events {
		if ev.At.After(now) && (best.At.IsZero() || ev.At.Before(best.At)) {
			best = ev
		}
	}
	return best
}
