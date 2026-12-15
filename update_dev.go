//go:build autodark_dev

package main

import (
	"os"
	"strings"
	"time"
)

// Everything in this file exists ONLY in builds made with `-tags autodark_dev`.
// Release builds do not contain the API override or the automatic
// download/install test hooks at all (see update_nodev.go).

// updateAPIURL allows a local mirror during development/tests.
//
//	AUTODARK_UPDATE_API=http://127.0.0.1:PORT/releases/latest
//
// When it is set, devUpdateURLPolicy also allows http and arbitrary hosts for
// asset URLs, so the fake release can serve its installer from the same local
// server. Without it a dev build behaves exactly like a release build.
func updateAPIURL() string {
	if v := strings.TrimSpace(os.Getenv("AUTODARK_UPDATE_API")); v != "" {
		return v
	}
	return updateReleaseAPI
}

// devUpdateURLPolicy relaxes the URL allowlist only when a dev build was
// explicitly pointed at a local test API.
func devUpdateURLPolicy() updateURLPolicy {
	if strings.TrimSpace(os.Getenv("AUTODARK_UPDATE_API")) != "" {
		return updateURLPolicy{allowInsecure: true, allowAnyHost: true}
	}
	return updateURLPolicy{}
}

// maybeAutoUpdate implements the dev-only end-to-end test hooks:
//
//	AUTODARK_UPDATE_AUTODL=1       auto-download an available update
//	AUTODARK_UPDATE_AUTOINSTALL=1  (with AUTODL=1) auto-install once ready
//
// The old v2.0.3-v2.0.5 behaviour is preserved: wait two seconds after the
// check, start the download, then poll for `ready` for up to five minutes and
// call InstallUpdate.
func (a *App) maybeAutoUpdate() {
	if os.Getenv("AUTODARK_UPDATE_AUTODL") != "1" {
		return
	}
	time.Sleep(2 * time.Second)
	_ = a.DownloadUpdate()
	if os.Getenv("AUTODARK_UPDATE_AUTOINSTALL") == "1" {
		go func() {
			for i := 0; i < 300; i++ {
				time.Sleep(time.Second)
				if a.GetUpdateInfo().State == "ready" {
					_ = a.InstallUpdate()
					return
				}
			}
		}()
	}
}
