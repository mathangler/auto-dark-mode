//go:build !autodark_dev

package main

// Release builds: no environment override for the update API, no automatic
// download/install hooks. The dev implementations live in update_dev.go and
// are compiled only with `-tags autodark_dev`.

// updateAPIURL is the hard-coded production release endpoint.
func updateAPIURL() string {
	return updateReleaseAPI
}

// devUpdateURLPolicy never relaxes the URL allowlist in a release build.
func devUpdateURLPolicy() updateURLPolicy {
	return updateURLPolicy{}
}

// maybeAutoUpdate is a no-op in release builds.
func (a *App) maybeAutoUpdate() {}
