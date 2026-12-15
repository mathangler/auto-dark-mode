package main

import (
	"strings"
	"testing"
)

// Development binaries (wails dev's <name>-dev.exe, the wails CLI itself) must
// never be registered in the Run key. Release executables are <name>.exe and
// must not be excluded.
func TestIsDevExecutable(t *testing.T) {
	cases := map[string]bool{
		"autodark.exe":      false,
		"AutoDarkMode.exe":  false,
		"autodark.exe.bak":  false,
		"autodark-dev.exe":  true,
		"Autodark-DEV.EXE":  true,
		"wails.exe":         true,
		"mywails.exe":       false,
		"autodark-dev2.exe": false,
	}
	for base, want := range cases {
		if got := isDevExecutable(base); got != want {
			t.Errorf("isDevExecutable(%q) = %v, want %v", base, got, want)
		}
	}
}

// The Run value must quote the path: the installer's default directory
// ("Auto Dark Mode") contains a space, and an unquoted command line would be
// split at that space by the shell at login.
func TestAutoStartCommandQuotesPath(t *testing.T) {
	exe := `C:\Users\A B\AppData\Local\Programs\Auto Dark Mode\autodark.exe`
	got := autoStartCommand(exe)
	want := `"` + exe + `"`
	if got != want {
		t.Fatalf("autoStartCommand(%q) = %q, want %q", exe, got, want)
	}
	if !strings.HasPrefix(got, `"`) || !strings.HasSuffix(got, `"`) {
		t.Fatalf("autoStartCommand did not quote the path: %q", got)
	}
}
