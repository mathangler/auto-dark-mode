package main

import (
	"math"
	"time"
)

const (
	deg2rad = math.Pi / 180.0
	rad2deg = 180.0 / math.Pi
	// zenith for official sunrise/sunset (90°50')
	zenith = 90.833333
)

func mod360(v float64) float64 {
	v = math.Mod(v, 360)
	if v < 0 {
		v += 360
	}
	return v
}

func mod24(v float64) float64 {
	v = math.Mod(v, 24)
	if v < 0 {
		v += 24
	}
	return v
}

// solarHourUTC computes the UTC hour (0..24) of sunrise (isRise=true) or
// sunset on day-of-year n at the given location. The second return value is
// false when the sun never rises/sets that day (polar region).
//
// Implements the NOAA "sunrise equation" (Spencer/Almanac) algorithm.
func solarHourUTC(lat, lon, lonHour, n float64, isRise bool) (float64, bool) {
	h, ok, _ := solarHourUTCKind(lat, lon, lonHour, n, isRise)
	return h, ok
}

// solarHourUTCKind is solarHourUTC plus the reason a day has no event:
// "day" when the sun never sets (polar day), "night" when it never rises.
// Both are "no sunrise/sunset" for the formula, but the theme is opposite.
func solarHourUTCKind(lat, lon, lonHour, n float64, isRise bool) (float64, bool, string) {
	// Approximate time of the event in fractional day-of-year.
	t := n
	if isRise {
		t += (6.0 - lonHour) / 24.0
	} else {
		t += (18.0 - lonHour) / 24.0
	}

	m := (0.9856*t - 3.289) * deg2rad // solar mean anomaly (rad)
	// True (ecliptic) longitude of the sun, normalized to 0..360.
	l0 := mod360(0.9856*t - 3.289 + 1.916*math.Sin(m) + 0.020*math.Sin(2*m) + 282.634)
	l0rad := l0 * deg2rad

	// Right ascension, corrected to the same quadrant as the longitude.
	ra := math.Atan(0.91764*math.Tan(l0rad)) * rad2deg
	ra = mod360(ra + (math.Floor(l0/90)-math.Floor(ra/90))*90)

	// Declination.
	sinDec := 0.39782 * math.Sin(l0rad)
	cosDec := math.Cos(math.Asin(sinDec))

	latRad := lat * deg2rad
	cosH := (math.Cos(zenith*deg2rad) - sinDec*math.Sin(latRad)) / (cosDec * math.Cos(latRad))
	if cosH < -1 {
		return 0, false, "day" // sun stays above the horizon all day
	}
	if cosH > 1 {
		return 0, false, "night" // sun stays below the horizon all day
	}
	if math.IsNaN(cosH) {
		return 0, false, ""
	}

	var hDeg float64
	if isRise {
		hDeg = 360 - math.Acos(cosH)*rad2deg
	} else {
		hDeg = math.Acos(cosH) * rad2deg
	}

	// Local mean time (hours), then convert to UT.
	tHours := hDeg/15.0 + ra/15.0 - 0.06571*t - 6.622
	return mod24(tHours - lonHour), true, ""
}

// solarInstant converts a UTC hour-of-day for the solar day of `date` into an
// absolute instant on that local calendar date. The elapsed time is measured
// from local midnight using the UTC clock at midnight, so a DST transition
// inside the local day is handled (the day may be 23 or 25 hours long). It
// deliberately does not use the zone offset at `date`'s time of day: that
// offset can differ from the one in force around the event (the old
// base.Add(utc+offsetAtNoon) arithmetic was one hour off on DST-change days).
func solarInstant(date time.Time, utcHours float64) time.Time {
	loc := date.Location()
	y, m, d := date.Date()
	start := time.Date(y, m, d, 0, 0, 0, 0, loc)
	// Some zones spring forward AT midnight (Chile, Lebanon, Cuba, ...): local
	// 00:00 does not exist and time.Date resolves it to either the previous
	// day's last hour or to 01:00, with the pre/post-transition offset. Walk
	// forward a minute at a time to the first instant whose local date really
	// is the requested one, then use that instant's UTC clock as the anchor.
	// Using the nonexistent-midnight offset made every solar event one hour
	// off on exactly those DST-change days.
	for i := 0; i < 24*60; i++ {
		if sy, sm, sd := start.Date(); sy == y && sm == m && sd == d {
			break
		}
		start = start.Add(time.Minute)
	}
	u := start.UTC()
	utcAtStart := mod24(float64(u.Hour()) + float64(u.Minute())/60 + float64(u.Second())/3600)
	elapsedHours := mod24(utcHours - utcAtStart)
	return start.Add(time.Duration(elapsedHours * float64(time.Hour))).In(loc)
}

// sunTimesPolar is sunTimes plus the polar-day/night indicator. polar is
// "day" when the sun never sets, "night" when it never rises, and "" when
// sunrise and sunset both exist. On a polar day both returned times are zero,
// exactly as on a polar night.
func sunTimesPolar(lat, lon float64, date time.Time) (sunrise, sunset time.Time, polar string) {
	if lat < -90 || lat > 90 || math.IsNaN(lat) || math.IsNaN(lon) || math.IsInf(lon, 0) {
		return time.Time{}, time.Time{}, ""
	}
	n := float64(date.YearDay())
	lonHour := lon / 15.0

	if riseUTC, ok, kind := solarHourUTCKind(lat, lon, lonHour, n, true); ok {
		sunrise = solarInstant(date, riseUTC)
	} else {
		polar = kind
	}
	if setUTC, ok, kind := solarHourUTCKind(lat, lon, lonHour, n, false); ok {
		sunset = solarInstant(date, setUTC)
	} else if polar == "" {
		polar = kind
	}
	if !sunrise.IsZero() && !sunset.IsZero() {
		polar = ""
	}
	return sunrise, sunset, polar
}

// sunTimes returns the sunrise and sunset instants for the local calendar
// date of `date` at the given coordinates, expressed in `date`'s location.
// Both are real instants (not wall-clock arithmetic on local midnight), so
// DST-change days and locations whose solar day crosses local midnight are
// represented correctly. Zero means the event does not occur that day.
func sunTimes(lat, lon float64, date time.Time) (sunrise, sunset time.Time) {
	sunrise, sunset, _ = sunTimesPolar(lat, lon, date)
	return sunrise, sunset
}
