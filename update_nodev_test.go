//go:build !autodark_dev

package main

import (
	"testing"
	"time"
)

// Release builds must ignore the dev-only environment overrides entirely.
func TestReleaseBuildIgnoresUpdateDevEnv(t *testing.T) {
	t.Setenv("AUTODARK_UPDATE_API", "http://127.0.0.1:41234/releases/latest")
	t.Setenv("AUTODARK_UPDATE_AUTODL", "1")
	t.Setenv("AUTODARK_UPDATE_AUTOINSTALL", "1")

	if got := updateAPIURL(); got != updateReleaseAPI {
		t.Fatalf("release build honoured AUTODARK_UPDATE_API: %q", got)
	}
	if p := devUpdateURLPolicy(); p.allowInsecure || p.allowAnyHost {
		t.Fatalf("release build relaxed its URL policy: %+v", p)
	}

	// maybeAutoUpdate must be a no-op in release builds (the dev version
	// would sleep two seconds and then start a download).
	start := time.Now()
	(&App{}).maybeAutoUpdate()
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("release maybeAutoUpdate blocked for %v; dev hooks leaked into the release build", elapsed)
	}
}
