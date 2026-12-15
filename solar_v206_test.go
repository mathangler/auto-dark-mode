package main

import (
	"testing"
	"time"
)

func v206LoadLoc(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("load location %s: %v", name, err)
	}
	return loc
}

// v206ClockNear compares clock minutes with wraparound tolerance.
func v206ClockNear(t *testing.T, label string, got time.Time, wantHour, wantMin, tol int) {
	t.Helper()
	g := got.Hour()*60 + got.Minute()
	w := wantHour*60 + wantMin
	d := (g - w) % 1440
	if d < 0 {
		d += 1440
	}
	if d > 720 {
		d = 1440 - d
	}
	if d > tol {
		t.Errorf("%s: got %s, want %02d:%02d (±%d min)", label, got.Format("2006-01-02 15:04"), wantHour, wantMin, tol)
	}
}

// On DST-change days the old sunTimes used the zone offset at the passed
// time-of-day with base.Add(), which was one hour off whenever that offset
// differed from the offset at local midnight (the noon tests in
// solar_test.go never saw it). The instants must also not depend on what
// time-of-day is passed for the same local date.
func TestV206SunTimesNewYorkDSTDays(t *testing.T) {
	ny := v206LoadLoc(t, "America/New_York")
	lat, lon := 40.7128, -74.0060
	cases := []struct {
		date         time.Time
		riseH, riseM int
		setH, setM   int
		label        string
	}{
		{time.Date(2024, 3, 10, 12, 0, 0, 0, ny), 7, 15, 18, 58, "2024-03-10 spring forward"},
		{time.Date(2024, 11, 3, 12, 0, 0, 0, ny), 6, 30, 16, 49, "2024-11-03 fall back"},
	}
	for _, c := range cases {
		sr, ss := sunTimes(lat, lon, c.date)
		if sr.IsZero() || ss.IsZero() {
			t.Fatalf("%s: zero times", c.label)
		}
		v206ClockNear(t, c.label+" sunrise", sr, c.riseH, c.riseM, 6)
		v206ClockNear(t, c.label+" sunset", ss, c.setH, c.setM, 6)
		// The event must be a real instant on the expected local date, with the
		// offset in force at the event (not the pre-dawn one).
		if sr.Year() != c.date.Year() || sr.Month() != c.date.Month() || sr.Day() != c.date.Day() {
			t.Errorf("%s sunrise date: got %s", c.label, sr.Format(time.RFC3339))
		}
		if ss.Year() != c.date.Year() || ss.Month() != c.date.Month() || ss.Day() != c.date.Day() {
			t.Errorf("%s sunset date: got %s", c.label, ss.Format(time.RFC3339))
		}
		// Same local date queried at any time of day must yield the same instants.
		for _, hour := range []int{0, 1, 3, 5, 12, 23} {
			d := time.Date(c.date.Year(), c.date.Month(), c.date.Day(), hour, 30, 0, 0, ny)
			sr2, ss2 := sunTimes(lat, lon, d)
			if diff := sr2.Sub(sr); diff > 2*time.Minute || diff < -2*time.Minute {
				t.Errorf("%s sunrise at %02d:30 drifted by %v (got %s)", c.label, hour, diff, sr2.Format(time.RFC3339))
			}
			if diff := ss2.Sub(ss); diff > 2*time.Minute || diff < -2*time.Minute {
				t.Errorf("%s sunset at %02d:30 drifted by %v (got %s)", c.label, hour, diff, ss2.Format(time.RFC3339))
			}
		}
	}
}

// Tokyo (UTC+9) is the far-eastern-longitude case where the UTC hour of
// sunrise is late in the previous UTC day. A naive "UTC midnight of the local
// date then .In(loc)" conversion pushes the sunrise instant onto the NEXT
// local date and breaks next-transition ordering; the elapsed-from-local-
// midnight conversion must keep the event on the requested local calendar
// date with the correct clock time.
func TestV206SunTimesTokyoKeepsLocalDate(t *testing.T) {
	tokyo := v206LoadLoc(t, "Asia/Tokyo")
	d := time.Date(2024, 6, 21, 12, 0, 0, 0, tokyo)
	sr, ss := sunTimes(35.6762, 139.6503, d)
	v206ClockNear(t, "Tokyo sunrise", sr, 4, 25, 8)
	v206ClockNear(t, "Tokyo sunset", ss, 19, 0, 8)
	if sr.Day() != 21 || ss.Day() != 21 {
		t.Errorf("Tokyo events must stay on 2024-06-21: sunrise=%s sunset=%s", sr.Format(time.RFC3339), ss.Format(time.RFC3339))
	}
	// Before dawn the next event is today's sunrise, not today's sunset.
	ev := solarNextEvent(35.6762, 139.6503, time.Date(2024, 6, 21, 3, 0, 0, 0, tokyo))
	if ev.Target != "light" {
		t.Errorf("Tokyo 03:00 next target = %q, want light (today's sunrise), got event at %s", ev.Target, ev.At.Format(time.RFC3339))
	}
	if ev.At.Day() != 21 {
		t.Errorf("Tokyo 03:00 next sunrise must be today: %s", ev.At.Format(time.RFC3339))
	}
	v206ClockNear(t, "Tokyo next sunrise", ev.At, 4, 25, 8)
}

// New York coordinates viewed from a Beijing clock: the solar day crosses
// local midnight, so sunrise is in the evening and sunset in the morning.
// Next-event ordering must follow the real instants (dark in the morning,
// light toward the evening), which the old sr>ss clock-time logic only
// approximated for the current theme, not for the next-transition display.
func TestV206SunTimesCrossMidnightNextEvent(t *testing.T) {
	sh := v206LoadLoc(t, "Asia/Shanghai")
	lat, lon := 40.7128, -74.0060
	morning := time.Date(2024, 6, 21, 3, 0, 0, 0, sh)
	ev := solarNextEvent(lat, lon, morning)
	if ev.Target != "dark" {
		t.Errorf("NY from Beijing 03:00: next target = %q, want dark (NY sunset, 08:31 CST)", ev.Target)
	}
	if ev.At.Day() != 21 {
		t.Errorf("NY from Beijing 03:00: next event date = %s", ev.At.Format(time.RFC3339))
	}
	v206ClockNear(t, "NY sunset seen from Beijing", ev.At, 8, 31, 10)

	day := time.Date(2024, 6, 21, 10, 0, 0, 0, sh)
	ev = solarNextEvent(lat, lon, day)
	if ev.Target != "light" {
		t.Errorf("NY from Beijing 10:00: next target = %q, want light (NY sunrise, 17:25 CST)", ev.Target)
	}
	v206ClockNear(t, "NY sunrise seen from Beijing", ev.At, 17, 25, 10)

	// And the current-theme decision in the same wrap case.
	sr, ss := sunTimes(lat, lon, day)
	d, err := solarDesired(sr, ss, "", time.Date(2024, 6, 21, 3, 0, 0, 0, sh))
	if err != nil || d != "light" {
		t.Errorf("solarDesired NY-from-Beijing at 03:00 = %q, %v; want light", d, err)
	}
}

// Polar day has no sunrise/sunset either; it must be light, not the old
// unconditional dark. Polar night stays dark. Both expose the kind so State
// can hide 00:00 clock strings and report Polar instead.
func TestV206PolarDayNight(t *testing.T) {
	const lat, lon = 69.6492, 18.9553 // Tromso
	june := time.Date(2024, 6, 21, 12, 0, 0, 0, time.UTC)
	sr, ss, polar := sunTimesPolar(lat, lon, june)
	if polar != "day" || !sr.IsZero() || !ss.IsZero() {
		t.Fatalf("Tromso Jun 21: sunrise=%v sunset=%v polar=%q, want zero/zero/day", sr, ss, polar)
	}
	if got, err := solarDesired(sr, ss, polar, june); err != nil || got != "light" {
		t.Errorf("polar day desired = %q, %v; want light", got, err)
	}
	dec := time.Date(2024, 12, 21, 12, 0, 0, 0, time.UTC)
	sr, ss, polar = sunTimesPolar(lat, lon, dec)
	if polar != "night" || !sr.IsZero() || !ss.IsZero() {
		t.Fatalf("Tromso Dec 21: sunrise=%v sunset=%v polar=%q, want zero/zero/night", sr, ss, polar)
	}
	if got, err := solarDesired(sr, ss, polar, dec); err != nil || got != "dark" {
		t.Errorf("polar night desired = %q, %v; want dark", got, err)
	}
	// A polar day has no boundary within the today+tomorrow window.
	if ev := solarNextEvent(lat, lon, june); !ev.At.IsZero() {
		t.Errorf("polar day next event = %s (%s), want zero", ev.At.Format(time.RFC3339), ev.Target)
	}
	// Pure polar inputs.
	if got, _ := solarDesired(time.Time{}, time.Time{}, "day", june); got != "light" {
		t.Errorf("solarDesired(day) = %q", got)
	}
	if got, _ := solarDesired(time.Time{}, time.Time{}, "night", dec); got != "dark" {
		t.Errorf("solarDesired(night) = %q", got)
	}
}

// A few zones spring forward at midnight, so local 00:00 does not exist on
// that date (Go returns the previous day's 23:00 or 01:00 with the old/new
// offset). The solar instants must still land at the real local clock times.
// Reference values are to within a few minutes of timeanddate/tutiempo.
func TestV206SunTimesDSTStartingAtMidnight(t *testing.T) {
	cases := []struct {
		name         string
		zone         string
		lat, lon     float64
		y            int
		m            time.Month
		d            int
		riseH, riseM int
		setH, setM   int
		tol          int
	}{
		{"Santiago", "America/Santiago", -33.4489, -70.6693, 2024, 9, 8, 7, 51, 19, 31, 12},
		{"Beirut", "Asia/Beirut", 33.8938, 35.5018, 2024, 3, 31, 6, 28, 18, 58, 12},
		{"Havana", "America/Havana", 23.1136, -82.3666, 2024, 3, 10, 7, 42, 19, 35, 15},
	}
	for _, c := range cases {
		loc := v206LoadLoc(t, c.zone)
		sr, ss := sunTimes(c.lat, c.lon, time.Date(c.y, c.m, c.d, 12, 0, 0, 0, loc))
		if sr.IsZero() || ss.IsZero() {
			t.Fatalf("%s: zero times", c.name)
		}
		v206ClockNear(t, c.name+" sunrise", sr, c.riseH, c.riseM, c.tol)
		v206ClockNear(t, c.name+" sunset", ss, c.setH, c.setM, c.tol)
		if sr.Year() != c.y || sr.Month() != c.m || sr.Day() != c.d {
			t.Errorf("%s sunrise is not on the local date: %s", c.name, sr.Format(time.RFC3339))
		}
		// Same local date asked at any clock time yields the same instants.
		base, _ := sunTimes(c.lat, c.lon, time.Date(c.y, c.m, c.d, 12, 0, 0, 0, loc))
		for _, hour := range []int{1, 3, 12, 23} {
			q, _ := sunTimes(c.lat, c.lon, time.Date(c.y, c.m, c.d, hour, 0, 0, 0, loc))
			if diff := q.Sub(base); diff > 90*time.Second || diff < -90*time.Second {
				t.Errorf("%s sunrise at %02d:00 drifted by %v", c.name, hour, diff)
			}
		}
	}
}
