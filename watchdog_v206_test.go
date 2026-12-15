package main

import (
	"testing"
	"time"
)

// The old confidentVisualMismatch required "confident" to mean the reading
// AGREED with the target and then ANDed it with looksDark != targetDark, so it
// could never be true and the flip branch was dead. The watchdog may flip only
// for a reading that is confidently the OPPOSITE of the target; an ambiguous
// band, an agreeing reading, and an unavailable sample must all return false.
func TestV206VisualMismatchDecision(t *testing.T) {
	cases := []struct {
		name       string
		med        float64
		targetDark bool
		mismatch   bool
		confident  bool
	}{
		{"target dark, confidently dark", pixelConfidentDark, true, false, true},
		{"target dark, below dark threshold", 40, true, false, true},
		{"target dark, ambiguous just above dark", pixelConfidentDark + 0.5, true, false, false},
		{"target dark, ambiguous mid", 140, true, false, false},
		{"target dark, ambiguous below light", pixelConfidentLight - 0.5, true, false, false},
		{"target dark, confidently light at threshold", pixelConfidentLight, true, true, true},
		{"target dark, confidently light", 250, true, true, true},
		{"target light, confidently dark", pixelConfidentDark, false, true, true},
		{"target light, below dark threshold", 40, false, true, true},
		{"target light, ambiguous just above dark", pixelConfidentDark + 0.5, false, false, false},
		{"target light, ambiguous mid", 140, false, false, false},
		{"target light, ambiguous below light", pixelConfidentLight - 0.5, false, false, false},
		{"target light, confidently light at threshold", pixelConfidentLight, false, false, true},
		{"target light, confidently light", 250, false, false, true},
	}
	for _, c := range cases {
		mismatch, confident := visualMismatchDecision(c.med, c.targetDark)
		if mismatch != c.mismatch || confident != c.confident {
			t.Errorf("%s: visualMismatchDecision(%.1f, %v) = (mismatch=%v, confident=%v), want (%v, %v)",
				c.name, c.med, c.targetDark, mismatch, confident, c.mismatch, c.confident)
		}
	}
}

// confidentVisualMismatch must actually flip (mismatch=true) for a confident
// opposite reading — this is the branch watchdogSample uses to call
// flipHealTheme(targetDark) — and must never do so for an unavailable sample.
func TestV206ConfidentVisualMismatchWithSampler(t *testing.T) {
	old := sampleTaskbarLumaForWatchdog
	defer func() { sampleTaskbarLumaForWatchdog = old }()

	stub := func(med float64, ok bool) {
		sampleTaskbarLumaForWatchdog = func() (float64, string, bool) {
			return med, "stub", ok
		}
	}
	cases := []struct {
		name       string
		med        float64
		ok         bool
		targetDark bool
		want       bool
	}{
		{"target dark, bar confidently light -> flip", 200, true, true, true},
		{"target dark, bar dark -> no flip", 60, true, true, false},
		{"target dark, ambiguous -> no flip", 140, true, true, false},
		{"target light, bar confidently dark -> flip", 60, true, false, true},
		{"target light, bar light -> no flip", 200, true, false, false},
		{"target light, ambiguous -> no flip", 140, true, false, false},
		{"sample unavailable, target dark -> no flip", 0, false, true, false},
		{"sample unavailable, target light -> no flip", 0, false, false, false},
	}
	for _, c := range cases {
		stub(c.med, c.ok)
		got, detail := confidentVisualMismatch(c.targetDark)
		if got != c.want {
			t.Errorf("%s: confidentVisualMismatch(%v) = %v, want %v (detail: %s)", c.name, c.targetDark, got, c.want, detail)
		}
	}
	stub(0, false)
	if _, detail := confidentVisualMismatch(true); detail == "" {
		t.Errorf("unavailable sample should still produce a diagnostic detail string")
	}
}

// A newly armed generation must interrupt the watchdog's sleep promptly so a
// real transition inside a 15-minute session restarts full coverage instead of
// inheriting the old session's tail.
func TestV206WatchdogGenerationChangeDetected(t *testing.T) {
	visualWatchMu.Lock()
	oldGen := visualWatchGen
	visualWatchGen++
	gen := visualWatchGen
	visualWatchMu.Unlock()
	defer func() {
		visualWatchMu.Lock()
		visualWatchGen = oldGen
		visualWatchMu.Unlock()
	}()

	if got := visualWatchdogGeneration(); got != gen {
		t.Fatalf("generation = %d, want %d", got, gen)
	}
	// A full finite wait completes when the generation is unchanged.
	if !sleepWatchdog(0, gen) {
		t.Errorf("zero-length wait should report completed")
	}
	// Bump the generation and confirm a short wait returns early (false).
	visualWatchMu.Lock()
	visualWatchGen++
	visualWatchMu.Unlock()
	if sleepWatchdog(50*time.Millisecond, gen) {
		t.Errorf("wait should have been interrupted by a newer generation")
	}
}
