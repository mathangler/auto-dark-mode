//go:build autodark_dev

package main

import "testing"

// In an autodark_dev build the update API may be overridden for local
// end-to-end tests, and that override also relaxes the asset URL policy.
func TestDevUpdateAPIOverride(t *testing.T) {
	t.Setenv("AUTODARK_UPDATE_API", "")
	if got := updateAPIURL(); got != updateReleaseAPI {
		t.Fatalf("without override updateAPIURL() = %q, want canonical", got)
	}
	if p := devUpdateURLPolicy(); p.allowInsecure || p.allowAnyHost {
		t.Fatalf("without override the dev policy must equal the release policy, got %+v", p)
	}

	t.Setenv("AUTODARK_UPDATE_API", "http://127.0.0.1:41234/releases/latest")
	if got := updateAPIURL(); got != "http://127.0.0.1:41234/releases/latest" {
		t.Fatalf("with override updateAPIURL() = %q", got)
	}
	if p := devUpdateURLPolicy(); !p.allowInsecure || !p.allowAnyHost {
		t.Fatalf("with override the dev policy must allow local http, got %+v", p)
	}
}
