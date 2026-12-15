package main

import "testing"

// The Acrylic material is suppressed by factors that do not show up in the
// DwmSetWindowAttribute return value or in EnableTransparency. Reporting
// "acrylic" in those situations leaves a transparent window with no material.
func TestBackdropAllowed(t *testing.T) {
	cases := []struct {
		name         string
		transparency bool
		remote       bool
		highContrast bool
		batterySaver bool
		want         bool
	}{
		{"all clear", true, false, false, false, true},
		{"transparency effects off", false, false, false, false, false},
		{"remote desktop session", true, true, false, false, false},
		{"high contrast theme", true, false, true, false, false},
		{"battery saver on", true, false, false, true, false},
		{"everything off", false, true, true, true, false},
	}
	for _, c := range cases {
		if got := backdropAllowed(c.transparency, c.remote, c.highContrast, c.batterySaver); got != c.want {
			t.Errorf("%s: backdropAllowed(%v,%v,%v,%v) = %v, want %v",
				c.name, c.transparency, c.remote, c.highContrast, c.batterySaver, got, c.want)
		}
	}
}
