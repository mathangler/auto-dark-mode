package main

import (
	"fmt"
	"sync"
	"time"
)

// Visual watchdog (1.3.0) — closes the hole left after the 3-minute healing
// window: if the shell relapses into a stale theme AFTER the window closes,
// nothing previously could heal it (unchanged-value broadcasts are ignored)
// and the user had to click the tray manually.
//
// After every AUTOMATIC real theme transition (wake apply or scheduler tick)
// one session runs:
//   +45s / +2m   reinforce poke  (no registry touch — pure delivery)
//   +1m/+3m/+8m/+15m  pixel sample of the taskbar:
//     confidently wrong  -> flip heal (the only thing that re-syncs a stale
//     shell cache; invisible when the bar is already showing the wrong color)
//     correct/uncertain -> reinforce poke only (a watchdog NEVER flashes on
//     an ambiguous reading — no false positives)
//
// A new real transition inside a running session restarts the session's
// clock (the generation check also wakes the sleeps within a second), so the
// newest transition always gets the full 15-minute coverage instead of
// inheriting the tail of an older session.
//
// Honest boundary: the relapse itself is Windows-side and cannot be
// prevented with certainty; the pokes lower its odds, and the samples guarantee
// any relapse is healed at the next sample point without manual action.

var (
	visualWatchMu        sync.Mutex
	visualWatchScheduled bool
	visualWatchGen       uint64
)

// sampleTaskbarLumaForWatchdog is a variable so tests can inject a sample
// without touching the real desktop taskbar.
var sampleTaskbarLumaForWatchdog = sampleTaskbarLuma

type watchStep struct {
	// offset from the session start (cumulative)
	offset time.Duration
	poke   bool
	sample bool
	label  string
}

var visualWatchPlan = []watchStep{
	{45 * time.Second, true, false, "+45s poke"},
	{60 * time.Second, false, true, "+1m sample"},
	{120 * time.Second, true, false, "+2m poke"},
	{180 * time.Second, false, true, "+3m sample"},
	{480 * time.Second, false, true, "+8m sample"},
	{900 * time.Second, false, true, "+15m sample"},
}

// armVisualWatchdog starts one watchdog session. If a session is already
// running it is re-armed (its clock restarts from the newest transition) so
// the new transition gets full coverage. A session re-reads the CURRENT
// desired theme at every step, so it stays valid across config changes.
func (a *App) armVisualWatchdog(cause string) {
	visualWatchMu.Lock()
	visualWatchGen++
	gen := visualWatchGen
	if visualWatchScheduled {
		visualWatchMu.Unlock()
		diagLog("watchdog: already armed (cause=%s, gen=%d) -> extend coverage: restart in 45s", cause, gen)
		return
	}
	visualWatchScheduled = true
	visualWatchMu.Unlock()
	diagLog("watchdog: armed (%s): pokes at +45s/+2m, samples at +1m/+3m/+8m/+15m", cause)

	go a.runVisualWatchdog(gen)
}

func visualWatchdogGeneration() uint64 {
	visualWatchMu.Lock()
	defer visualWatchMu.Unlock()
	return visualWatchGen
}

// sleepWatchdog waits up to d of real runtime. It returns false early (within
// about a second) when the watchdog generation changes, i.e. a newer real
// transition asked for a fresh session. Chunking keeps the wait sleep-aware:
// each chunk goes through sleepForRuntime.
func sleepWatchdog(d time.Duration, gen uint64) bool {
	for d > 0 {
		step := d
		if step > time.Second {
			step = time.Second
		}
		sleepForRuntime(step)
		d -= step
		if visualWatchdogGeneration() != gen {
			return false
		}
	}
	return true
}

// runVisualWatchdog owns one session generation. The scheduled flag has a
// single exit path: it is only cleared under visualWatchMu when this
// generation is still the current one; otherwise the session restarts with
// the newest generation (a transition arrived while it was finishing).
func (a *App) runVisualWatchdog(gen uint64) {
	for {
		aborted := false
		restarted := false
		prev := time.Duration(0)
		for _, s := range visualWatchPlan {
			if !sleepWatchdog(s.offset-prev, gen) {
				restarted = true
				break
			}
			prev = s.offset
			if s.poke {
				diagLog("watchdog[%s]: reinforce poke", s.label)
				broadcastThemeChange()
				pokeTaskbar()
			}
			if s.sample {
				if !a.watchdogSample(s.label) {
					diagLog("watchdog: session aborted at %s", s.label)
					aborted = true
					break
				}
			}
		}
		visualWatchMu.Lock()
		// Any newer generation means a real transition asked for fresh
		// coverage; restart even if this old session was just about to abort
		// (otherwise a request arriving between watchdogSample() returning and
		// this lock would be marked scheduled=true while its only goroutine
		// exits, leaving no watchdog at all).
		if !restarted && visualWatchGen != gen {
			restarted = true
		}
		if restarted {
			gen = visualWatchGen
			visualWatchMu.Unlock()
			diagLog("watchdog: new real transition during session -> restarting 15m coverage (gen=%d)", gen)
			continue
		}
		visualWatchScheduled = false
		visualWatchMu.Unlock()
		if aborted {
			diagLog("watchdog: session aborted before completion")
			return
		}
		diagLog("watchdog: session complete (all sample points passed)")
		return
	}
}

// visualMismatchDecision is the pure watchdog decision: it reports a mismatch
// ONLY when the reading is confidently the OPPOSITE of the target theme —
// target dark + confidently light bar, or target light + confidently dark bar.
// Anything in the ambiguous band, and any reading that agrees with the target,
// returns false. (The old code required "confident" to mean the reading agreed
// with the target and then ANDed it with looksDark != targetDark, so it could
// never be true: the flip branch was dead.)
func visualMismatchDecision(med float64, targetDark bool) (mismatch bool, confident bool) {
	switch {
	case targetDark && med >= pixelConfidentLight:
		return true, true
	case !targetDark && med <= pixelConfidentDark:
		return true, true
	case med <= pixelConfidentDark || med >= pixelConfidentLight:
		return false, true
	default:
		return false, false
	}
}

// confidentVisualMismatch reports whether the taskbar is CONFIDENTLY showing
// the opposite of the target theme. Anything else (correct, ambiguous
// mid-tone reading, or an unavailable sample) returns false — the watchdog
// only ever spends a flip on a certain mismatch, so it can never cause a
// false flash.
func confidentVisualMismatch(targetDark bool) (mismatch bool, detail string) {
	med, dump, ok := sampleTaskbarLumaForWatchdog()
	if !ok {
		return false, "sample unavailable (" + dump + ")"
	}
	mismatch, confident := visualMismatchDecision(med, targetDark)
	detail = fmt.Sprintf("median=%.0f lumas=[%s] targetDark=%v confident=%v mismatch=%v", med, dump, targetDark, confident, mismatch)
	return mismatch, detail
}

// watchdogSample runs one sample point. Returns false to abort the session
// (the user took control, the theme is externally paused, or there is nothing
// to watch anymore).
func (a *App) watchdogSample(at string) (continueSession bool) {
	themeOpMu.Lock()
	cfg := a.GetConfig()
	if flipActive() {
		diagLog("watchdog[%s]: sample skipped (flip in flight)", at)
		themeOpMu.Unlock()
		return true
	}
	if cfg.ManualTheme != ThemeAuto {
		diagLog("watchdog[%s]: abort (user override %q)", at, cfg.ManualTheme)
		themeOpMu.Unlock()
		return false
	}
	if !cfg.Enabled {
		diagLog("watchdog[%s]: abort (auto switching disabled)", at)
		themeOpMu.Unlock()
		return false
	}
	// An external manual change puts auto in a pause until the next boundary:
	// no automatic heal may write the theme back while that is in force.
	if paused, _ := a.pauseGateLocked(time.Now()); paused {
		diagLog("watchdog[%s]: abort (external theme change pause active)", at)
		themeOpMu.Unlock()
		return false
	}
	t, err := a.desiredTheme(cfg, time.Now())
	if err != nil || t == "" {
		diagLog("watchdog[%s]: abort (desiredTheme unavailable: %v)", at, err)
		themeOpMu.Unlock()
		return false
	}
	targetDark := t == "dark"
	if !currentThemeMatches(targetDark) {
		// Registry itself is wrong (Apps or system side) — the 30s tick owns
		// that case; the next sample re-checks the visual state after it lands.
		diagLog("watchdog[%s]: registry mismatch, deferred to tick [%s]", at, themeSnapshot())
		themeOpMu.Unlock()
		return true
	}
	mismatch, detail := confidentVisualMismatch(targetDark)
	if mismatch {
		diagLog("watchdog[%s]: CONFIDENT VISUAL MISMATCH -> heal: %s", at, detail)
		a.flipHealTheme(targetDark)
		themeOpMu.Unlock()
		return true
	}
	diagLog("watchdog[%s]: not confidently wrong -> reinforce: %s", at, detail)
	themeOpMu.Unlock()
	broadcastThemeChange()
	pokeTaskbar()
	return true
}
