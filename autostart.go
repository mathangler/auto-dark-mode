package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows/registry"
)

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

// autoStartValueName is the value written under runKey.
const autoStartValueName = "AutoDarkMode"

// exePath returns the full path of the running executable.
func exePath() string {
	p, err := os.Executable()
	if err != nil {
		return ""
	}
	return p
}

// startupLog appends a timestamped line to a log under the app's config
// directory, so boot behaviour (e.g. auto-start) can be verified after login.
func startupLog(msg string) {
	base, err := os.UserConfigDir()
	if err != nil {
		base = "."
	}
	p := filepath.Join(base, "AutoDarkMode", "startup.log")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), msg)
}

// isDevExecutable recognises development binaries by name. It complements the
// build-tag devBuild flag: `wails dev` builds <name>-dev.exe, and the `wails`
// CLI itself is wails.exe. Release executables are <name>.exe (e.g.
// autodark.exe) and are never matched here.
func isDevExecutable(base string) bool {
	b := strings.ToLower(base)
	return b == "wails.exe" || strings.HasSuffix(b, "-dev.exe")
}

// autoStartCommand formats the Run value. The path is always quoted: the
// installer's default directory ("Auto Dark Mode") contains spaces, and an
// unquoted value would be split by the shell at login.
func autoStartCommand(exe string) string {
	return `"` + exe + `"`
}

// setAutoStart registers (or unregisters) the app to launch at login.
func (a *App) setAutoStart(enabled bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	// A development binary lives in a temporary/build directory and is removed
	// or replaced by the next rebuild; registering it would leave a broken Run
	// entry (and would hijack the installed app's entry on a developer
	// machine). Only ever register a real release binary.
	if devBuild || isDevExecutable(filepath.Base(exe)) {
		diagLog("autostart: skipped for development binary %s", exe)
		return nil
	}
	name := autoStartValueName
	if !enabled {
		k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
		if err != nil {
			// No Run key at all means there is no entry to remove. This used
			// to be reported as an error and surfaced as a failed toggle.
			if errors.Is(err, registry.ErrNotExist) {
				return nil
			}
			return err
		}
		defer k.Close()
		if err := k.DeleteValue(name); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(name, autoStartCommand(exe))
}
