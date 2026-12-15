package main

import (
	"testing"

	"golang.org/x/sys/windows"
)

// A single failed HICON load must not make the tray invisible: the icon for
// the current theme falls back to the other loaded icon.
func TestPickTrayIcon(t *testing.T) {
	const sun, moon windows.Handle = 11, 22
	cases := []struct {
		name      string
		dark      bool
		sun, moon windows.Handle
		want      windows.Handle
	}{
		{"dark, both loaded", true, sun, moon, moon},
		{"light, both loaded", false, sun, moon, sun},
		{"dark, moon failed", true, sun, 0, sun},
		{"light, sun failed", false, 0, moon, moon},
		{"dark, sun only", true, sun, 0, sun},
		{"light, moon only", false, 0, moon, moon},
		{"neither loaded", true, 0, 0, 0},
		{"neither loaded (light)", false, 0, 0, 0},
	}
	for _, c := range cases {
		if got := pickTrayIcon(c.dark, c.sun, c.moon); got != c.want {
			t.Errorf("%s: pickTrayIcon(%v,%v,%v) = %v, want %v", c.name, c.dark, c.sun, c.moon, got, c.want)
		}
	}
}
