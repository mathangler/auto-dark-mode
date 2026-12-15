package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// App is the Wails application backend.
type App struct {
	ctx          context.Context
	mu           sync.Mutex
	cfg          Config
	resolved     LocationResult
	resolvedOnce bool
	lastError    string
	// lastErrorSource names the subsystem that owns lastError (errSrc*
	// below). A success only clears its own source: a location success must
	// not wipe a failed auto-start, and vice versa.
	lastErrorSource string
	stopCh          chan struct{}

	// Sleep/resume detection: the unbiased interrupt counter
	// (QueryUnbiasedInterruptTime) only advances while the machine is actually
	// running — unlike the wall clock, which keeps running through sleep — so
	// a wall gap far larger than the runtime gap between two scheduler ticks
	// means the machine slept in between. (GetTickCount64 was used here
	// before, but its count is biased and includes sleep time, so this
	// comparison never fired and the theme was applied the instant the
	// machine woke, before the shell could process the broadcast — the root
	// cause of the stuck taskbar.) wakeDeadline keeps the scheduler re-poking
	// the shell for a short while after a resume so a taskbar that missed the
	// wake-time notification catches up.
	tickWall     time.Time
	tickCount    uint64
	wakeDeadline time.Time
	// healingWas mirrors the previous tick's healing-window state so the
	// moment the window CLOSES (the old "recovery cliff": registry matches,
	// broadcasts stop, an unrepainted shell stayed stuck forever) can fire
	// one final targeted poke with the queued PostMessage path.
	healingWas bool
	// resolvedAt stamps the last auto-location resolve attempt; locRetrying
	// prevents stacking background retries. A location error previously
	// latched for the whole process lifetime, leaving auto mode unable to
	// apply anything (another "stuck forever" path).
	resolvedAt  time.Time
	locRetrying bool
	// locDetecting is true while an explicit DetectLocation binding is in
	// flight for the current epoch. Background probes are not started during
	// it, and its result is the only one allowed to apply for this epoch.
	locDetecting bool
	// locEpoch is bumped when an explicit Detect starts or the location
	// settings change. Background/explicit results captured under an older
	// epoch are discarded (state, jump watchdog, cache write) so a slow old
	// probe can never overwrite a newer explicit fix.
	locEpoch uint64
	// locJumpPending holds a rejected-but-plausible new fix awaiting a
	// confirming second probe (travel case); see locationJumpLimit.
	locJumpPending *LocationResult
	// External-change pause. pauseSince is zero when no pause is recorded.
	// pauseUntil is the next planned boundary at which the pause expires;
	// zero means "until the user explicitly resumes". Guarded by a.mu.
	pauseSince time.Time
	pauseUntil time.Time
}

// Error sources for the single LastError slot shown by the UI. Clearing a
// source only clears it when it is the current owner.
const (
	errSrcLocation  = "location"
	errSrcApply     = "apply"
	errSrcAutostart = "autostart"
	errSrcSchedule  = "schedule"
)

// errLocationPending is returned internally while the first automatic
// location probe is still running and there is nothing cached to answer with.
// It is NOT an error: tick must not put it into LastError, and State keeps
// LastError empty while a probe is in progress.
var errLocationPending = errors.New("location probe in progress")

// autoPauseFile is the persisted external-change pause (auto_pause.json,
// next to config.json). It is deliberately a separate small state file, not
// fields in Config: Config is round-tripped as a whole by the settings UI, so
// pause state must not travel through that path. Until zero means the pause
// lasts until an explicit user resume (no next boundary, e.g. polar day/night).
// Plan is a fingerprint of the schedule settings at pause time; if the plan
// differs when the file is loaded (settings edited while the app was closed),
// the pause is ignored.
type autoPauseFile struct {
	Since time.Time `json:"since"`
	Until time.Time `json:"until,omitempty"`
	Plan  string    `json:"plan,omitempty"`
}

func autoPausePath() string {
	return filepath.Join(filepath.Dir(configPath()), "auto_pause.json")
}

// pausePlanFingerprint identifies the schedule configuration a pause was
// recorded against. It includes everything that defines "the next boundary"
// plus the enabled/manual-theme switches: any of those changed while the app
// was not running means the pause no longer applies.
func pausePlanFingerprint(cfg Config) string {
	return fmt.Sprintf("%v|%s|%s|%s|%s|%s|%s|%v|%v",
		cfg.Enabled, cfg.ManualTheme, cfg.Mode, cfg.DarkStart, cfg.LightStart,
		cfg.LocationSource, cfg.City, cfg.Lat, cfg.Lon)
}

// pauseInForce reports whether a recorded pause is active at now. since zero
// means no pause; until zero means indefinite.
func pauseInForce(since, until, now time.Time) bool {
	if since.IsZero() {
		return false
	}
	if until.IsZero() {
		return true
	}
	return now.Before(until)
}

// externalThemeChangeDetected is the pure external-change rule: the Apps
// theme currently observed is neither what this app last wrote/established
// (expected) nor what the schedule wants right now (target). If observed
// equals the target the scheduled state is already reached (e.g. the boundary
// passed while we were not looking), and if it equals expected nothing has
// departed from our own last write. Only a value different from BOTH counts
// as the user changing the theme outside the app. The system-side
// (taskbar/Start) value is intentionally not part of this rule: it is not
// owned by this heuristic and a mismatch there is repaired by applying the
// target (Apps still equals expected, so it is not a user change).
func externalThemeChangeDetected(expectedDark, observedDark, targetDark bool) bool {
	return observedDark != expectedDark && observedDark != targetDark
}

// applyAutoStart serializes Run-key updates between startup, SetAutoStart and
// SaveConfig (each may run on a different goroutine).
var autoStartMu sync.Mutex

func (a *App) applyAutoStart(enabled bool) error {
	autoStartMu.Lock()
	defer autoStartMu.Unlock()
	return a.setAutoStart(enabled)
}

// State is a snapshot pushed to the frontend for display.
type State struct {
	Enabled        bool           `json:"enabled"`
	Mode           Mode           `json:"mode"`
	CurrentTheme   string         `json:"currentTheme"`
	DesiredTheme   string         `json:"desiredTheme"`
	ManualTheme    ManualTheme    `json:"manualTheme"`
	NextTransition string         `json:"nextTransition"`
	Location       LocationResult `json:"location"`
	Sunrise        string         `json:"sunrise,omitempty"`
	Sunset         string         `json:"sunset,omitempty"`
	DarkStart      string         `json:"darkStart,omitempty"`
	LightStart     string         `json:"lightStart,omitempty"`
	AutoStart      bool           `json:"autoStart"`
	CloseToTray    bool           `json:"closeToTray"`
	Lang           string         `json:"lang"`
	LastError      string         `json:"lastError,omitempty"`
	// AutoPaused is true while an external (manual, outside this app) theme
	// change is being respected until the next scheduled boundary. PauseUntil
	// is that boundary, formatted like NextTransition.
	AutoPaused bool   `json:"autoPaused"`
	PauseUntil string `json:"pauseUntil,omitempty"`
	// NextTarget is the theme ("dark"/"light") of the next scheduled
	// transition; empty when the schedule is not currently in charge.
	NextTarget string `json:"nextTarget,omitempty"`
	// Polar is "day" or "night" when the sun neither rises nor sets at the
	// selected location on this date (sunrise/sunset are then empty).
	Polar string `json:"polar,omitempty"`
	// Backdrop is "acrylic" when the DWM system backdrop is actually painting
	// behind the translucent window, "none" when the UI must paint its own
	// opaque gradient (Windows 10, transparency effects off, old builds).
	Backdrop string `json:"backdrop"`
	// Update is the latest known updater state (see update.go).
	Update UpdateInfo `json:"update"`
}

// NewApp creates the application struct.
func NewApp() *App {
	return &App{}
}

// startup loads persisted config and starts the scheduler loop.
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	cfg, loadErr := loadConfig()
	a.mu.Lock()
	a.cfg = cfg
	a.stopCh = make(chan struct{})
	a.resolvedOnce = false
	a.mu.Unlock()
	if loadErr != nil {
		// The config file is unreadable or invalid: it was NOT overwritten.
		// A byte-for-byte backup is attempted at config.json.bak; the app runs
		// on safe defaults for this session and the damaged original stays in
		// place until the user explicitly saves new settings.
		diagLog("config: load failed (%v) -> running on safe defaults; original kept at %s, backup %s", loadErr, configPath(), configBackupPath())
		startupLog("config load failed (running on defaults): " + loadErr.Error())
	} else {
		// Respect a persisted external-change pause from the previous run.
		// Only load it when the config itself loaded cleanly: with defaults on
		// a damaged config, an old pause refers to settings we no longer have.
		a.loadAutoPause()
	}
	diagLog("startup: version=%s mode=%s enabled=%v manual=%s darkStart=%s lightStart=%s",
		Version, cfg.Mode, cfg.Enabled, cfg.ManualTheme, cfg.DarkStart, cfg.LightStart)

	// Keep the auto-start Run entry pointing at the current binary (fixes a
	// stale path after the exe was moved/rebuilt) and tidy up if disabled.
	if cfg.AutoStart {
		if err := a.applyAutoStart(true); err != nil {
			a.setLastError(errSrcAutostart, fmt.Sprintf("%s: %v", T(effectiveLang(cfg), "err.autostartFailed"), err))
		}
	} else {
		// No Run key/entry to remove is not an error.
		_ = a.applyAutoStart(false)
	}
	startupLog("startup ok, exe=" + exePath())

	// Verify the DWM Acrylic backdrop once the window exists (the result is
	// pushed to the UI through State.Backdrop).
	go probeWindowBackdrop(a)
	// Quiet update check: first pass shortly after startup, then periodic.
	go a.autoCheckUpdates()

	// NEVER run the first tick synchronously here: OnStartup executes on the
	// Wails main loop, which also serves the window assets and the JS
	// bindings — anything slow in this function freezes the whole UI (the
	// ~30s black-window bug). The tick itself is now fast (location resolves
	// in the background), but keep it off the critical path regardless.
	go a.runLoop()
	go a.tick() // apply immediately on startup

	// At login the shell may still be starting, so follow up with the slower
	// re-broadcast tail when the app is managing the theme.
	if cfg.Enabled || cfg.ManualTheme != ThemeAuto {
		healShellAfterResume()
	}
}

// shutdown stops the scheduler loop.
func (a *App) shutdown(ctx context.Context) {
	select {
	case <-a.stopCh:
	default:
		close(a.stopCh)
	}
}

// runLoop checks the schedule periodically.
func (a *App) runLoop() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-a.stopCh:
			return
		case <-ticker.C:
			a.tick()
		}
	}
}

// wakeHealWindow is how long after a theme change or a resume the scheduler
// keeps re-broadcasting the current theme every tick, even when the registry
// already matches. The shell may be busy resuming and miss the first few
// notifications; these slow retries over a few minutes cover that.
const wakeHealWindow = 3 * time.Minute

// locationRetry is how often a FAILED auto-location resolve is retried, in
// the background: resolveLocation can take tens of seconds (GPS probe plus
// two HTTP geolocation services), so the retry must never run on the
// scheduler's path.
const locationRetry = 10 * time.Minute

// locationRefresh is the cadence for refreshing a SUCCESSFUL cache. The
// first draft reused locationRetry (10min) here and produced a 24/7 probe
// every ~10.5 minutes — 63 GPS subprocess spawns in a single day (observed).
// Real locations change rarely; 6 hours bounds it to ~4 probes/day.
const locationRefresh = 6 * time.Hour

// Coordinate-jump protection: a single bad fix (observed: Windows Location
// handing back coordinates ~10° west — roughly 1000 km off — for over two
// hours)
// silently moves the sunrise/sunset boundary by ~50 minutes. A jump beyond
// locationJumpLimit degrees is rejected and the old coordinates are kept;
// the retry runs at the locationRetry cadence, and a second probe agreeing
// with the rejected fix within locationJumpConfirm degrees accepts both
// (the machine really moved — travel).
const (
	locationJumpLimit   = 2.0 // degrees (~200 km)
	locationJumpConfirm = 0.5 // degrees
)

// tick applies the theme that should be active right now.
func (a *App) tick() {
	a.mu.Lock()
	now := time.Now()
	lastWall := a.tickWall
	lastCount := a.tickCount
	a.tickWall = now
	a.tickCount = unbiasedInterruptMs()

	// Resume from sleep/hibernate: the wall clock advanced far past the
	// runtime counter, which only moves while the machine is actually
	// running. Detected here in the scheduler, so it works even when the tray
	// window receives no WM_POWERBROADCAST.
	wallGap := now.Sub(lastWall)
	runtimeGap := time.Duration(a.tickCount-lastCount) * time.Millisecond
	resumed := !lastWall.IsZero() && resumeDetected(wallGap, runtimeGap)
	if resumed {
		a.wakeDeadline = now.Add(wakeHealWindow)
	}
	a.mu.Unlock()

	if resumed {
		diagLog("tick: RESUME detected (wallGap=%s runtimeGap=%s) -> arm wake apply, NO registry write now [%s]",
			wallGap.Round(time.Second), runtimeGap.Round(time.Second), themeSnapshot())
		// Do NOT write the theme right now. The shell is still coming up and
		// can drop the broadcast that accompanies a real registry transition
		// — leaving the taskbar on the old theme, which nothing later can fix
		// (broadcasts with unchanged values are ignored). Instead, wait for
		// the shell to settle and apply the target theme once; the wake's
		// only real transition then happens where the shell can hear it.
		a.scheduleWakeApply()
		return
	}

	// A burst of overdue ticker deadlines fires back-to-back the instant the
	// machine resumes (Go timers whose deadline passed during sleep all run
	// immediately). The FIRST tick of the burst takes the branch above; the
	// SECOND one has a tiny wall gap, is correctly read as "not a resume" —
	// and would then take this normal path, applying the theme at wake+0.5s.
	// That is exactly what wakeApplyDelay exists to prevent: the shell is
	// still coming up (proven: poke found ZERO taskbar windows at wake+5s),
	// so the real transition broadcast lands nowhere, and the later wake
	// apply then sees "no transition" and never arms the safety-net flip —
	// the taskbar stays stuck while only unchanged-value broadcasts fly.
	// (app.log 2026-09-23 00:37:03, forensic build.) While the wake apply is
	// still pending, every tick defers to it; once it has run, the registry
	// already matches and ticks degrade to harmless re-broadcasts.
	wakeApplyMu.Lock()
	wakePending := wakeApplyScheduled
	wakeApplyMu.Unlock()
	if wakePending {
		diagLog("tick: deferred, wake apply pending [%s]", themeSnapshot())
		return
	}

	// All theme decisions are serialized by themeOpMu and re-read the config
	// inside it: a tick that started before the user's manual choice can no
	// longer write its old automatic target after that choice was applied.
	themeOpMu.Lock()
	emit := a.tickDecisionLocked(now)
	themeOpMu.Unlock()
	if emit {
		a.emitState()
	}
}

// tickDecisionLocked reconciles the theme with the schedule. The caller must
// hold themeOpMu. It returns whether the frontend state should be re-emitted.
func (a *App) tickDecisionLocked(now time.Time) bool {
	cfg := a.GetConfig()
	auto := cfg.ManualTheme == ThemeAuto
	target := string(cfg.ManualTheme)
	emit := false

	if auto {
		if !cfg.Enabled {
			return false
		}
		// External (outside the app) Apps theme change -> pause until the next
		// planned boundary; do not write anything while the pause is in force.
		paused, cleared := a.pauseGateLocked(now)
		if paused {
			diagLog("tick: auto paused after external theme change -> no write")
			return false
		}
		if cleared {
			emit = true
		}
		t, err := a.desiredTheme(cfg, now)
		if err != nil {
			if errors.Is(err, errLocationPending) {
				// Still probing: not an error, nothing to apply yet.
				diagLog("tick: location pending -> nothing applied yet")
				return emit
			}
			diagLog("tick: desiredTheme error, nothing applied: %v", err)
			if cfg.Mode == ModeSolar {
				a.setLastError(errSrcLocation, err.Error())
			} else {
				a.setLastError(errSrcSchedule, err.Error())
			}
			return true
		}
		a.clearLastError(errSrcLocation)
		target = t
	}
	if target == "" {
		return emit
	}
	if flipDark, active := flipTarget(); active {
		if flipDark == (target == "dark") {
			diagLog("tick: skip, flip heal in flight toward the same target [%s]", themeSnapshot())
			// A flip heal is mid-flight: its registry value is intentionally
			// the opposite theme right now. Let it converge on the same target.
			return emit
		}
		// The in-flight flip targets a theme the schedule no longer wants
		// (the plan/override changed during its 3s dwell). Do not defer for
		// the remaining ~30s: fall through to applyTheme, which bumps themeGen
		// and writes all three keys under the write lock; the stale flip then
		// aborts before step1 or skips its step2.
		diagLog("tick: preempting flip toward dark=%v, current target=%s [%s]", flipDark, target, themeSnapshot())
	}
	if auto && a.detectExternalThemeChangeLocked(cfg, target, now) {
		diagLog("tick: external theme change -> automatic switching paused until the next planned boundary")
		return true
	}
	dark := target == "dark"
	a.mu.Lock()
	healing := now.Before(a.wakeDeadline)
	cliff := a.healingWas && !healing
	a.healingWas = healing
	a.mu.Unlock()
	if !currentThemeMatches(dark) {
		diagLog("tick: mismatch -> applyTheme dark=%v [%s]", dark, themeSnapshot())
		if err := applyTheme(dark); err != nil {
			diagLog("tick: applyTheme FAILED: %v", err)
			a.setLastError(errSrcApply, fmt.Sprintf("%s: %v", T(a.lang(), "err.applyFailed"), err))
		} else {
			a.clearLastError(errSrcApply)
			// A real theme switch just happened. applyTheme already started the
			// 2/5/10/20/40s re-broadcast tail; also open the slower per-tick
			// re-broadcast window so the taskbar/Explorer get more chances to
			// repaint even if they were busy (e.g. right after waking up).
			a.markWakeHealing()
			// Start the visual watchdog: this transition can still be undone
			// by a stale shell repaint minutes later — pokes at +45s/+2m,
			// samples at +1m/+3m/+8m/+15m (see watchdog.go).
			a.armVisualWatchdog("tick real transition")
		}
		return true
	}
	// Apps and the system side both already match the target. This is the
	// settled baseline for external-change detection (in particular on the
	// first tick after startup, when no expected value exists yet).
	a.clearLastError(errSrcApply)
	noteExpectedTheme(dark)
	if healing {
		// Just resumed or switched and the registry already matches: the shell
		// may still be catching up, so poke it again instead of doing nothing.
		// (A stuck shell ignores unchanged-value broadcasts; healing that case
		// is the user's single-click force apply — the automatic flip was
		// removed because it also fired on healthy shells, flashing every
		// theme-changing wake for nothing.)
		diagLog("tick: healing window, registry matches -> re-broadcast [%s]", themeSnapshot())
		broadcastThemeChange()
		// The plain broadcast has NO queued fallback (SendMessageTimeout with
		// SMTO_ABORTIFHUNG silently drops for a hung taskbar), so pair it
		// with the targeted poke, whose PostMessage survives a hung shell.
		go pokeTaskbar()
		return true
	} else if cliff {
		// End of the healing window: this is the last automatic chance to
		// reach a shell that never repainted — after this the registry
		// matches, nothing more is scheduled, and an unchanged broadcast
		// would be ignored forever. One final queued-capable poke closes
		// that cliff.
		diagLog("tick: healing window ENDED -> final targeted poke [%s]", themeSnapshot())
		go pokeTaskbar()
	}
	return emit
}

// pauseGateLocked reports whether the external-change pause is in force. An
// expired pause is cleared here and cleared=true is returned so the caller
// can emit state and resume the schedule. The caller must hold themeOpMu and
// must only call this for the automatic (enabled, ManualTheme==auto) path.
func (a *App) pauseGateLocked(now time.Time) (paused, cleared bool) {
	a.mu.Lock()
	since, until := a.pauseSince, a.pauseUntil
	a.mu.Unlock()
	if since.IsZero() {
		return false, false
	}
	if pauseInForce(since, until, now) {
		return true, false
	}
	diagLog("auto-pause: boundary reached (%s) -> resuming the schedule", until.Format("2006-01-02 15:04"))
	a.clearAutoPauseLocked()
	return false, true
}

// clearAutoPauseLocked forgets any recorded external-change pause and removes
// its file. It also forgets the expected-theme baseline: after an explicit
// user action (or after the pause reached its boundary) the registry's current
// value must be treated as the new normal, otherwise the very next tick could
// mistake the value the user explicitly chose - or the boundary target that is
// about to be applied - for another external change and pause again.
// The caller must hold themeOpMu.
func (a *App) clearAutoPauseLocked() {
	a.mu.Lock()
	had := !a.pauseSince.IsZero()
	a.pauseSince = time.Time{}
	a.pauseUntil = time.Time{}
	a.mu.Unlock()
	invalidateExpectedTheme()
	if !had {
		return
	}
	if err := os.Remove(autoPausePath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		diagLog("auto-pause: could not remove %s: %v", autoPausePath(), err)
	}
	diagLog("auto-pause: cleared -> automatic theme writes resume")
}

// enterAutoPauseLocked records an external-change pause until `until` (zero
// means until an explicit user resume) and persists it to auto_pause.json.
// The caller must hold themeOpMu. cfg is the plan the boundary was computed
// from; its fingerprint is stored so a pause is ignored if the plan changed
// while the app was closed.
func (a *App) enterAutoPauseLocked(until time.Time, cfg Config) {
	now := time.Now()
	a.mu.Lock()
	a.pauseSince = now
	a.pauseUntil = until
	a.mu.Unlock()
	rec := autoPauseFile{Since: now, Until: until, Plan: pausePlanFingerprint(cfg)}
	if data, err := json.MarshalIndent(rec, "", "  "); err != nil {
		diagLog("auto-pause: could not encode state: %v", err)
	} else if err := writeFileAtomic(autoPausePath(), data, 0o644); err != nil {
		diagLog("auto-pause: could not persist state to %s: %v (pause is still in force for this run)", autoPausePath(), err)
	}
	if until.IsZero() {
		diagLog("auto-pause: ENTER (external theme change; no next boundary -> paused until explicit resume)")
	} else {
		diagLog("auto-pause: ENTER (external theme change; paused until %s)", until.Format("2006-01-02 15:04"))
	}
}

// loadAutoPause restores a persisted pause at startup. It is called only when
// the config loaded cleanly. A pause recorded against a different plan, or one
// whose boundary already passed while the app was closed, is discarded.
func (a *App) loadAutoPause() {
	data, err := os.ReadFile(autoPausePath())
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			diagLog("auto-pause: could not read %s: %v", autoPausePath(), err)
		}
		return
	}
	var rec autoPauseFile
	if err := json.Unmarshal(data, &rec); err != nil {
		diagLog("auto-pause: ignoring unreadable state file %s: %v", autoPausePath(), err)
		return
	}
	if rec.Since.IsZero() {
		_ = os.Remove(autoPausePath())
		return
	}
	cfg := a.GetConfig()
	if rec.Plan != pausePlanFingerprint(cfg) {
		diagLog("auto-pause: persisted pause ignored (schedule plan changed since it was recorded)")
		_ = os.Remove(autoPausePath())
		return
	}
	if !pauseInForce(rec.Since, rec.Until, time.Now()) {
		diagLog("auto-pause: persisted pause already expired -> removed")
		_ = os.Remove(autoPausePath())
		return
	}
	a.mu.Lock()
	a.pauseSince = rec.Since
	a.pauseUntil = rec.Until
	a.mu.Unlock()
	if rec.Until.IsZero() {
		diagLog("auto-pause: restored persisted pause (until explicit resume)")
	} else {
		diagLog("auto-pause: restored persisted pause (until %s)", rec.Until.Format("2006-01-02 15:04"))
	}
}

// detectExternalThemeChangeLocked compares the Apps theme currently in the
// registry with the value this app last wrote/established (expected) and with
// the target the schedule wants now. If the observed value differs from BOTH,
// the user changed the theme outside the app: pause until the next planned
// boundary and report true (the caller must not write). Own writes update the
// expected value under themeWriteMu; a flip only touches the system side while
// Apps keeps its expected value and tick skips entirely while a flip runs.
// With no baseline yet (first tick after startup, or right after an explicit
// user action invalidated it) nothing is flagged: the current registry value
// becomes the baseline once the target is applied/matched.
// The caller must hold themeOpMu.
func (a *App) detectExternalThemeChangeLocked(cfg Config, target string, now time.Time) bool {
	if target != "dark" && target != "light" {
		return false
	}
	expected, ok := expectedAppsTheme()
	if !ok {
		return false
	}
	observed, ok := readAppsTheme()
	if !ok {
		return false // unreadable registry: never guess that the user changed it
	}
	targetDark := target == "dark"
	if !externalThemeChangeDetected(expected, observed, targetDark) {
		return false
	}
	// Pause until the next planned boundary. No boundary (e.g. polar
	// day/night) means the pause lasts until an explicit user resume.
	until, _ := a.nextThemeEvent(cfg, now)
	diagLog("auto-pause: external Apps theme change detected (expectedDark=%v observedDark=%v targetDark=%v)", expected, observed, targetDark)
	a.enterAutoPauseLocked(until, cfg)
	return true
}

// wakeApplyDelay is how long after a resume the theme is applied. The shell
// needs a few seconds after a hard resume before it reliably processes theme
// broadcasts; a real registry transition broadcast before then is what leaves
// the taskbar stuck on the old theme.
const wakeApplyDelay = 8 * time.Second

// Coalescing for the delayed wake apply: the burst of wake signals (power
// events, away-mode transitions, scheduler detection) must produce exactly
// one apply. First schedule wins — later signals don't push the apply back.
var (
	wakeApplyMu        sync.Mutex
	wakeApplyScheduled bool
)

// scheduleWakeApply applies the target theme once, wakeApplyDelay after the
// resume, when the shell is ready again. If the theme changed while the
// machine slept, this is the wake's single real registry transition — sent
// to a shell that can actually hear it, so the taskbar follows and the stuck
// state never forms. If the theme didn't change, the apply is a harmless
// unchanged-value write + broadcast. The wait itself is sleep-aware: a
// plain sleep here would have its timer expire during a subsequent sleep and
// fire the instant the machine wakes, defeating the delay.
func (a *App) scheduleWakeApply() {
	wakeApplyMu.Lock()
	if wakeApplyScheduled {
		wakeApplyMu.Unlock()
		diagLog("wake apply: already armed (coalesced)")
		return
	}
	wakeApplyScheduled = true
	wakeApplyMu.Unlock()
	diagLog("wake apply: armed, fires in %s [%s]", wakeApplyDelay, themeSnapshot())

	go func() {
		// Single exit point for the coalescing flag: it must drop after the
		// apply no matter how this goroutine ends, because ticks defer to it
		// while it is set — a stuck flag would freeze all future applies.
		defer func() {
			wakeApplyMu.Lock()
			wakeApplyScheduled = false
			wakeApplyMu.Unlock()
		}()
		sleepForRuntime(wakeApplyDelay)
		diagLog("wake apply: %s elapsed -> running applyWakeTheme", wakeApplyDelay)
		a.applyWakeTheme()
	}()
}

// applyWakeTheme performs the delayed wake-time apply: the theme the override
// or the schedule calls for right now. Skipped while a user-initiated flip
// heal is in flight (its registry value is intentionally the opposite theme).
// When the apply is a REAL transition — the theme changed across the sleep —
// the taskbar may still have missed its broadcast on a busy resume, so a
// one-shot taskbar-side heal is scheduled as a safety net.
func (a *App) applyWakeTheme() {
	themeOpMu.Lock()
	cfg := a.GetConfig()
	auto := cfg.ManualTheme == ThemeAuto
	target := string(cfg.ManualTheme)
	now := time.Now()
	if auto {
		if !cfg.Enabled {
			diagLog("wake apply: auto disabled -> skip")
			themeOpMu.Unlock()
			return
		}
		if paused, _ := a.pauseGateLocked(now); paused {
			diagLog("wake apply: external theme change pause active -> skip")
			themeOpMu.Unlock()
			return
		}
		t, err := a.desiredTheme(cfg, now)
		if err != nil {
			if errors.Is(err, errLocationPending) {
				diagLog("wake apply: location still pending -> skip")
				themeOpMu.Unlock()
				return
			}
			diagLog("wake apply: desiredTheme error -> skip: %v", err)
			if cfg.Mode == ModeSolar {
				a.setLastError(errSrcLocation, err.Error())
			} else {
				a.setLastError(errSrcSchedule, err.Error())
			}
			themeOpMu.Unlock()
			a.emitState()
			return
		}
		a.clearLastError(errSrcLocation)
		target = t
	}
	if target == "" {
		diagLog("wake apply: skip (no target)")
		themeOpMu.Unlock()
		return
	}
	if flipDark, active := flipTarget(); active {
		if flipDark == (target == "dark") {
			diagLog("wake apply: skip (flip heal in flight toward the same target %v)", flipDark)
			themeOpMu.Unlock()
			return
		}
		diagLog("wake apply: preempting flip toward dark=%v, current target=%s", flipDark, target)
	}
	// A wake apply must not overwrite a theme the user changed by hand while
	// the machine was resuming (the 8s delay gives plenty of time for that).
	if auto && a.detectExternalThemeChangeLocked(cfg, target, now) {
		diagLog("wake apply: external theme change -> paused, no write")
		themeOpMu.Unlock()
		a.emitState()
		return
	}
	dark := target == "dark"
	before := currentThemeIsDark()
	diagLog("wake apply: target=%s before=%v [%s]", target, before, themeSnapshot())
	if err := applyTheme(dark); err != nil {
		diagLog("wake apply: applyTheme FAILED: %v", err)
		a.setLastError(errSrcApply, fmt.Sprintf("%s: %v", T(a.lang(), "err.applyFailed"), err))
	} else if before != dark {
		a.clearLastError(errSrcApply)
		// The wake's theme transition just landed. Normally the shell heard
		// it; if it didn't, only a real value flip can force the taskbar back
		// in sync, and the manual two-click remedy proves that works once the
		// shell is interactive again.
		diagLog("wake apply: applied dark=%v REAL transition -> schedule stuck heal (+%s) [%s]", dark, stuckHealDelay, themeSnapshot())
		a.scheduleStuckHeal(dark)
		a.armVisualWatchdog("wake real transition")
	} else {
		a.clearLastError(errSrcApply)
		diagLog("wake apply: applied dark=%v no transition [%s]", dark, themeSnapshot())
	}
	themeOpMu.Unlock()
	a.emitState()
}

// stuckHealDelay is how long after the delayed wake apply the safety-net
// taskbar-side flip runs. It must be well past the resume itself: flips in
// the first seconds after wake are processed by a shell that is not ready
// and were observed to leave the taskbar just as stuck as before. ~45s is
// comfortably inside the window in which the manual force-dark-then-light
// sequence was observed to heal.
const stuckHealDelay = 45 * time.Second

// Coalescing for the stuck-heal: one wake, one heal.
var (
	stuckHealMu        sync.Mutex
	stuckHealScheduled bool
)

// scheduleStuckHeal queues the one-shot taskbar-side flip for a wake whose
// theme actually changed across the sleep — the only situation where the
// taskbar can be left on the old theme with nothing able to correct it.
// The flip touches only the system-side theme values, so applications never
// repaint to the opposite theme while it runs; on a shell that DID hear the
// wake-time transition, the only cost is the taskbar briefly switching and
// switching back.
func (a *App) scheduleStuckHeal(dark bool) {
	stuckHealMu.Lock()
	if stuckHealScheduled {
		stuckHealMu.Unlock()
		diagLog("stuck heal: already armed (coalesced)")
		return
	}
	stuckHealScheduled = true
	stuckHealMu.Unlock()
	diagLog("stuck heal: armed, fires in %s (target dark=%v)", stuckHealDelay, dark)

	go func() {
		sleepForRuntime(stuckHealDelay)
		stuckHealMu.Lock()
		stuckHealScheduled = false
		stuckHealMu.Unlock()
		a.runStuckHeal(dark)
	}()
}

// runStuckHeal performs the delayed flip, but only if the situation still
// calls for it: the registry still holds the theme the wake applied (a user
// override or a later scheduled transition cancels it) and no other flip is
// in flight.
func (a *App) runStuckHeal(dark bool) {
	themeOpMu.Lock()
	defer themeOpMu.Unlock()
	if flipActive() {
		diagLog("stuck heal: CANCELLED (another flip in flight)")
		return
	}
	if currentThemeIsDark() != dark {
		diagLog("stuck heal: CANCELLED (registry moved to [%s], expected dark=%v)", themeSnapshot(), dark)
		return
	}
	cfg := a.GetConfig()
	target := string(cfg.ManualTheme)
	now := time.Now()
	if target != "auto" {
		if (target == "dark") != dark {
			diagLog("stuck heal: CANCELLED (user forced %q since the wake)", target)
			return // the user forced a different theme since the wake
		}
	} else if !cfg.Enabled {
		diagLog("stuck heal: CANCELLED (auto switching disabled)")
		return // auto with switching disabled: nothing calls for a heal
	} else if paused, _ := a.pauseGateLocked(now); paused {
		diagLog("stuck heal: CANCELLED (external theme change pause active)")
		return // a user's manual theme change is being respected: no automatic heal
	} else if t, err := a.desiredTheme(cfg, now); err != nil || t == "" || (t == "dark") != dark {
		diagLog("stuck heal: CANCELLED (schedule moved on since the wake)")
		return // the schedule moved on since the wake
	}
	// A-segment pixel gate: the flip's intermediate dark state is invisible
	// to us, so previously it fired even when the taskbar was already
	// correct (the light->dark->light flash on every theme-changing wake).
	// Sample the bar first; skip the registry round trip entirely when it
	// already shows the target, reinforcing delivery instead.
	if needs, detail := taskbarNeedsFlip(dark); !needs {
		diagLog("stuck heal: pixel gate PASSED (%s) -> reinforce without flip", detail)
		broadcastThemeChange()
		go pokeTaskbar()
		healShellAfterResume()
		go syncTrayIcon(dark)
		return
	} else {
		diagLog("stuck heal: pixel gate (%s)", detail)
	}
	diagLog("stuck heal: gates passed -> flipHealTheme dark=%v [%s]", dark, themeSnapshot())
	a.flipHealTheme(dark)
}

// markWakeHealing arms the short "re-poke the shell" window after a resume or
// theme switch, so the scheduler keeps broadcasting even when the theme already
// matches. Called from the tray's power-event path and after theme changes.
func (a *App) markWakeHealing() {
	a.mu.Lock()
	a.wakeDeadline = time.Now().Add(wakeHealWindow)
	a.mu.Unlock()
	diagLog("healing window: armed for %s (per-tick re-broadcast)", wakeHealWindow)
}

// resumeDetected reports whether the wall-clock gap and the runtime gap
// (unbiased interrupt time, which freezes during sleep/hibernate) across two
// scheduler ticks indicate the machine slept in between. Any 30+ seconds of
// wall time with no matching runtime is a sleep; a long but proportional gap
// (e.g. the scheduler was merely blocked) is NOT a resume.
func resumeDetected(wallGap, runtimeGap time.Duration) bool {
	return wallGap-runtimeGap > 30*time.Second
}

// currentLocation returns the active resolved location, caching "auto" results.
//
// NEVER resolves the auto path synchronously: the GPS+IP chain can take tens
// of seconds, this function holds a.mu, and it is reached from the startup
// tick on the Wails main loop — a sync resolve there starved the AssetServer
// and every binding, i.e. the "window black / UI unresponsive for ~30s" bug.
// Instead: answer from the in-memory value (seeded from the disk cache) and
// kick a background resolve whenever one is due.
func (a *App) currentLocation() LocationResult {
	a.mu.Lock()
	cfg := a.cfg
	lang := effectiveLang(cfg)
	switch cfg.LocationSource {
	case SourceManual:
		a.mu.Unlock()
		return LocationResult{Lat: cfg.Lat, Lon: cfg.Lon, Source: "manual", Name: "Manual"}
	case SourceCity:
		a.mu.Unlock()
		if c, ok := cityByName(cfg.City); ok {
			return LocationResult{Lat: c.Lat, Lon: c.Lon, Source: "city", Name: c.Name, NameZh: c.NameZh}
		}
		return LocationResult{Error: T(lang, "err.unknownCity")}
	default: // auto
		if !a.resolvedOnce {
			a.resolvedOnce = true
			if c, ok := loadLocationCache(); ok {
				a.resolved = c.LocationResult
				a.resolvedAt = c.At
				diagLog("location: loaded disk cache source=%s at=%s lat=%.2f lon=%.2f",
					c.Source, c.At.Format("2006-01-02 15:04"), c.Lat, c.Lon)
			}
		}
		// Decide if a background resolve is due. Rules:
		//   - never attempted yet          -> cold start, must probe
		//   - last attempt failed          -> retry at locationRetry cadence
		//   - cache older than the cadence -> refresh (a failed refresh KEEPS
		//     the good cached coordinates and only postpones the next try)
		//
		// A FAILED first attempt also has Source == "" (the error result carries
		// no source), so "Source is empty" alone must not mean cold start: the
		// old if/else-if chain hit the cold-start branch forever and retried on
		// every currentLocation call (tick + emitState + GetState) instead of
		// waiting locationRetry. Error is checked first here.
		due := false
		switch {
		case a.resolved.Error != "":
			due = a.resolvedAt.IsZero() || time.Since(a.resolvedAt) >= locationRetry
		case a.resolved.Source == "":
			due = true
		case a.resolvedAt.IsZero():
			due = true
		default:
			due = time.Since(a.resolvedAt) >= locationRefresh
		}
		// Guard with locRetrying like every other branch: without it each
		// currentLocation call during a probe spawned ANOTHER background
		// resolve (observed: 3× "background resolve done" in 0.4s — tick +
		// emitState + GetState all raced into the gap). An explicit
		// DetectLocation in flight (locDetecting) suppresses background starts
		// too; its epoch bump makes any older probe's result stale.
		if due && !a.locRetrying && !a.locDetecting {
			reason := "stale cache refresh"
			if a.resolved.Error != "" {
				reason = "previous resolve failed"
			} else if a.resolved.Source == "" {
				reason = "cold start"
			}
			a.locRetrying = true
			prevGood := a.resolved.Source != "" && a.resolved.Error == ""
			epoch := a.locEpoch
			// A fresh attempt replaces the stale location-sourced error on
			// screen; failures of other subsystems (autostart, apply) are kept.
			if a.lastErrorSource == errSrcLocation {
				a.lastError = ""
				a.lastErrorSource = ""
			}
			go func(epoch uint64, cfg Config, prevGood bool, reason string) {
				diagLog("location: background resolve start (%s)", reason)
				r := a.resolveLocation(cfg)
				a.mu.Lock()
				if a.locEpoch != epoch {
					// The location settings changed or an explicit Detect
					// started while this probe was in flight: its result must
					// not touch state, the jump watchdog, or the disk cache.
					a.mu.Unlock()
					diagLog("location: background resolve discarded (stale epoch)")
					return
				}
				now := time.Now()
				a.resolvedAt = now
				a.locRetrying = false
				// Success + a healthy previous fix: apply the jump guard.
				adopt := true
				if r.Error == "" && prevGood && a.resolved.Source != "" && a.resolved.Error == "" {
					if d := coordJumpDegrees(a.resolved, r); d > locationJumpLimit {
						if a.locJumpPending != nil && coordJumpDegrees(*a.locJumpPending, r) <= locationJumpConfirm {
							diagLog("location: coordinate jump %.2f deg CONFIRMED by second fix -> adopting (prev=%.2f,%.2f new=%.2f,%.2f)",
								d, a.resolved.Lat, a.resolved.Lon, r.Lat, r.Lon)
							a.locJumpPending = nil
						} else {
							adopt = false
							p := r
							a.locJumpPending = &p
							// Make the confirming probe come in locationRetry
							// (not the full refresh interval).
							a.resolvedAt = now.Add(locationRetry - locationRefresh)
							diagLog("location: coordinate jump %.2f deg REJECTED (prev=%.2f,%.2f new=%.2f,%.2f) -> keeping old coords, confirm probe in %s",
								d, a.resolved.Lat, a.resolved.Lon, r.Lat, r.Lon, locationRetry)
						}
					} else {
						a.locJumpPending = nil
					}
				}
				if adopt && (r.Error == "" || !prevGood) {
					a.resolved = r
					if r.Error == "" {
						// Saving inside a.mu orders the cache write with the
						// epoch bump (SaveConfig / explicit Detect), so a slow
						// stale probe can never overwrite a newer cache after
						// it has been superseded.
						saveLocationCache(r)
					}
				}
				res := a.resolved
				a.mu.Unlock()
				switch {
				case r.Error != "":
					diagLog("location: background resolve failed (kept good cache=%v): %s [kept lat=%.2f lon=%.2f]",
						prevGood, r.Error, res.Lat, res.Lon)
				case !adopt:
					// the rejection was already logged under the mutex
				default:
					diagLog("location: background resolve done source=%s lat=%.2f lon=%.2f",
						res.Source, res.Lat, res.Lon)
				}
				// Only the owning source is cleared/set: a failed autostart or
				// apply error must survive a successful location fix.
				if r.Error == "" && adopt {
					a.clearLastError(errSrcLocation)
				} else if r.Error != "" && !prevGood {
					a.setLastError(errSrcLocation, r.Error)
				}
				// Push the new coordinates to the open settings window.
				a.emitState()
			}(epoch, cfg, prevGood, reason)
		}
		res := a.resolved
		a.mu.Unlock()
		if res.Source == "" && res.Error == "" {
			// Cold start, probe still running: report "no decision yet"
			// (the internal pending flag, not LastError) rather than silently
			// computing from 0,0 — the registry keeps the last theme until the
			// probe lands, and the next tick (or the emitState above) picks
			// the result up. The same text is kept in Error for the location
			// panel, but pending tells tick/state it is NOT a failure.
			return LocationResult{Error: T(lang, "err.noLocation"), pending: true}
		}
		return res
	}
}

// lang returns the effective display language for the current config.
func (a *App) lang() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return effectiveLang(a.cfg)
}

// --- Wails bindings ---

// GetConfig returns a copy of the current config.
func (a *App) GetConfig() Config {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

// SaveConfig validates and persists the settings-form fields (schedule,
// location, update-check), then re-applies. Immediate bindings (enabled,
// manualTheme, lang, autoStart, closeToTray) belong to their own setters and
// can also change from the tray; a stale form snapshot must not overwrite them.
func (a *App) SaveConfig(cfg Config) error {
	// The decision lock orders this explicit change with any tick/wake/heal
	// decision: a tick that started before it either finishes first (the
	// change's own tick then applies the new plan) or re-reads the new config.
	themeOpMu.Lock()
	a.mu.Lock()
	merged := a.cfg
	merged.Mode = cfg.Mode
	merged.DarkStart = cfg.DarkStart
	merged.LightStart = cfg.LightStart
	merged.LocationSource = cfg.LocationSource
	merged.Lat = cfg.Lat
	merged.Lon = cfg.Lon
	merged.City = cfg.City
	merged.AutoUpdateCheck = cfg.AutoUpdateCheck
	cfg, err := normalizeConfig(merged)
	if err != nil {
		a.mu.Unlock()
		themeOpMu.Unlock()
		return err
	}
	prev := a.cfg
	scheduleChanged := scheduleConfigChanged(prev, cfg)
	locChanged := prev.LocationSource != cfg.LocationSource ||
		prev.Lat != cfg.Lat || prev.Lon != cfg.Lon || prev.City != cfg.City
	// Persist BEFORE publishing. If the atomic write fails, memory is still
	// exactly the old config and the error is returned: no half-applied save.
	if err := cfg.save(); err != nil {
		a.mu.Unlock()
		themeOpMu.Unlock()
		return err
	}
	a.cfg = cfg
	if locChanged {
		// A new source/coordinate set invalidates any probe in flight and the
		// old jump-confirm state; "auto" starts fresh from the disk cache.
		a.locEpoch++
		a.resolvedOnce = false
		a.resolved = LocationResult{}
		a.locJumpPending = nil
		a.locRetrying = false
		a.locDetecting = false
		if a.lastErrorSource == errSrcLocation {
			a.lastError = ""
			a.lastErrorSource = ""
		}
	}
	a.mu.Unlock()

	if scheduleChanged {
		// A schedule/location/enabled/manual-theme change is an explicit user
		// action: discard an external-change pause and forget the expected
		// baseline so the new plan applies now instead of being mistaken for
		// another external change. Non-schedule saves (language, close-to-tray,
		// update check) leave a pause in force.
		a.clearAutoPauseLocked()
	}
	// The new config passed validation, so an old "invalid fixed times" error
	// is no longer current. Other sources (autostart, apply, location) are not
	// cleared here: each is cleared only by its own subsystem's success.
	a.clearLastError(errSrcSchedule)
	themeOpMu.Unlock()
	diagLog("config saved: mode=%s enabled=%v manual=%s darkStart=%s lightStart=%s",
		cfg.Mode, cfg.Enabled, cfg.ManualTheme, cfg.DarkStart, cfg.LightStart)
	// AutoStart is owned by SetAutoStart; SaveConfig never changes it.
	a.tick()
	a.emitState()
	return nil
}

// scheduleConfigChanged reports whether an explicit SaveConfig touched
// anything that defines what the schedule should do. Only such a change may
// clear an external-change pause; saving the language or a tray preference
// must not silently resume automatic switching.
func scheduleConfigChanged(prev, next Config) bool {
	return prev.Enabled != next.Enabled ||
		prev.ManualTheme != next.ManualTheme ||
		prev.Mode != next.Mode ||
		prev.DarkStart != next.DarkStart ||
		prev.LightStart != next.LightStart ||
		prev.LocationSource != next.LocationSource ||
		prev.City != next.City ||
		prev.Lat != next.Lat ||
		prev.Lon != next.Lon
}

// GetLang returns the effective display language ("en" or "zh").
func (a *App) GetLang() string {
	return effectiveLang(a.GetConfig())
}

// SetLang changes the UI language. "" follows the system, otherwise "en"/"zh".
func (a *App) SetLang(lang string) error {
	if lang != "" && lang != "en" && lang != "zh" {
		return fmt.Errorf(T(effectiveLang(a.GetConfig()), "err.invalidLang"), lang)
	}
	a.mu.Lock()
	cfg := a.cfg
	cfg.Lang = lang
	if err := cfg.save(); err != nil {
		a.mu.Unlock()
		return err
	}
	a.cfg = cfg
	a.mu.Unlock()
	a.emitState()
	return nil
}

// SetEnabled toggles automatic switching on/off.
func (a *App) SetEnabled(enabled bool) error {
	themeOpMu.Lock()
	a.mu.Lock()
	cfg := a.cfg
	cfg.Enabled = enabled
	if err := cfg.save(); err != nil {
		a.mu.Unlock()
		themeOpMu.Unlock()
		return err
	}
	a.cfg = cfg
	a.mu.Unlock()
	diagLog("user: enabled -> %v", enabled)
	// Re-enabling automatic switching is an explicit user action: honour it
	// immediately by clearing any external-change pause (and the expected
	// baseline so the target is not immediately flagged as external again).
	if enabled {
		a.clearAutoPauseLocked()
	}
	themeOpMu.Unlock()
	a.tick()
	a.emitState()
	return nil
}

// SetCloseTray persists the close-to-tray preference immediately.
func (a *App) SetCloseTray(enabled bool) error {
	a.mu.Lock()
	cfg := a.cfg
	cfg.CloseToTray = enabled
	if err := cfg.save(); err != nil {
		a.mu.Unlock()
		return err
	}
	a.cfg = cfg
	a.mu.Unlock()
	a.emitState()
	return nil
}

// SetAutoStart persists and applies the launch-at-login preference immediately.
func (a *App) SetAutoStart(enabled bool) error {
	// Apply the Run entry first: if the registry write fails the preference is
	// left untouched and the real error is returned (and recorded for the UI).
	// a.mu is held across registry + save so concurrent SetAutoStart calls
	// cannot swap the registry value and the saved preference out of order.
	a.mu.Lock()
	prev := a.cfg
	if err := a.applyAutoStart(enabled); err != nil {
		a.mu.Unlock()
		a.setLastError(errSrcAutostart, fmt.Sprintf("%s: %v", T(effectiveLang(a.GetConfig()), "err.autostartFailed"), err))
		a.emitState()
		return err
	}
	cfg := prev
	cfg.AutoStart = enabled
	if err := cfg.save(); err != nil {
		a.mu.Unlock()
		// the Run entry was changed but could not be recorded: put the previous
		// preference back so disk, memory and registry agree again
		_ = a.applyAutoStart(prev.AutoStart)
		return err
	}
	a.cfg = cfg
	a.mu.Unlock()
	a.clearLastError(errSrcAutostart)
	a.emitState()
	return nil
}

// SetManualTheme forces dark/light, or "auto" to resume the schedule.
// SetManualTheme is the settings-UI entry point. Unlike the tray's "force"
// items it must never run a flip heal: clicking the theme that is already
// active used to write the opposite theme for 3s (the taskbar visibly turned
// white) and its late step-2 write also swallowed a following "automatic"
// click. A UI click that matches the current theme only re-delivers.
func (a *App) SetManualTheme(theme string) error {
	return a.setManualTheme(theme, false)
}

// setManualTheme is shared with the tray. forceHeal=true keeps the tray's
// "Force dark/light" semantics: an explicit heal of a stuck shell, which is
// allowed to do the real 3s flip even when the registry already matches.
func (a *App) setManualTheme(theme string, forceHeal bool) error {
	if theme != "auto" && theme != "dark" && theme != "light" {
		return fmt.Errorf(T(a.lang(), "err.invalidTheme"), theme)
	}
	themeOpMu.Lock()
	a.mu.Lock()
	cfg := a.cfg
	cfg.ManualTheme = ManualTheme(theme)
	if err := cfg.save(); err != nil {
		a.mu.Unlock()
		themeOpMu.Unlock()
		return err
	}
	a.cfg = cfg
	a.mu.Unlock()
	diagLog("user: manualTheme -> %s (forceHeal=%v) [%s]", theme, forceHeal, themeSnapshot())
	// Every explicit theme pick (including "automatic") ends an external-change
	// pause: the user has just told us what they want. This also invalidates
	// the expected Apps baseline so the next automatic check treats the current
	// registry value as the new normal rather than another external change.
	a.clearAutoPauseLocked()
	a.applyManualTheme(forceHeal)
	themeOpMu.Unlock()
	return nil
}

// applyManualTheme applies the active manual theme (or the schedule in auto)
// without flipping unless a heal was explicitly requested. The caller must
// hold themeOpMu (it is only called from setManualTheme, after a successful
// save).
func (a *App) applyManualTheme(forceHeal bool) {
	cfg := a.GetConfig()
	target := string(cfg.ManualTheme)
	if cfg.ManualTheme == ThemeAuto {
		target = ""
		if cfg.Enabled {
			if t, err := a.desiredTheme(cfg, time.Now()); err == nil {
				target = t
			}
		}
	}
	if target == "" {
		if forceHeal {
			a.flipHealTheme(currentThemeIsDark())
		} else {
			// Automatic is selected but there is no target to enforce (auto
			// switching is off, or the schedule cannot be computed yet). The
			// settings-UI click must not fall through to reapplyCurrentTheme,
			// which would flip the system side for 3s even though the registry
			// already matches — the old "no flash on a matching click" promise
			// was broken in exactly this branch. Re-deliver only.
			diagLog("ui: automatic selected but no target to enforce -> re-broadcast only")
			refreshImmersiveColorPolicyState()
			broadcastThemeChange()
			go pokeTaskbar()
		}
		a.emitState()
		return
	}
	dark := target == "dark"
	if currentThemeMatches(dark) {
		if forceHeal {
			a.flipHealTheme(dark)
		} else {
			// Already correct: refresh the shell's delivery only. No registry
			// write, so nothing can flash and no late write can race.
			diagLog("ui: target already active dark=%v -> re-broadcast only", dark)
			refreshImmersiveColorPolicyState()
			broadcastThemeChange()
			go pokeTaskbar()
		}
	} else {
		if err := applyTheme(dark); err != nil {
			diagLog("ui: applyTheme FAILED: %v", err)
			a.setLastError(errSrcApply, fmt.Sprintf("%s: %v", T(effectiveLang(cfg), "err.applyFailed"), err))
		} else {
			a.clearLastError(errSrcApply)
		}
	}
	a.emitState()
}

// forceApplyTheme re-applies the active theme at user request (tray menu or
// settings UI) so a shell that missed an earlier notification gets healed.
// "auto" recomputes from the schedule. When the registry already matches the
// target, applyThemeHealed runs the flip-style heal — the shell provably
// ignores broadcasts whose values did not change, and the flip is the one
// known way to force its cache back in sync (the manual "dark then light"
// two-click sequence, automated into one click).
func (a *App) forceApplyTheme() {
	themeOpMu.Lock()
	cfg := a.GetConfig()
	// An explicit force re-apply is a user action: end any external-change
	// pause and apply now (the caller's target is authoritative).
	a.clearAutoPauseLocked()
	switch cfg.ManualTheme {
	case "dark":
		_ = a.applyThemeHealed(true)
	case "light":
		_ = a.applyThemeHealed(false)
	default: // auto: recalculate from the schedule
		if cfg.Enabled {
			if t, err := a.desiredTheme(cfg, time.Now()); err == nil && t != "" {
				_ = a.applyThemeHealed(t == "dark")
			} else {
				_ = a.reapplyCurrentTheme()
			}
		} else {
			_ = a.reapplyCurrentTheme()
		}
	}
	themeOpMu.Unlock()
	a.emitState()
}

// DetectLocation re-runs location resolution and returns the result, emitting
// progress events so the UI can show each stage (permission → position → IP).
func (a *App) DetectLocation() LocationResult {
	a.mu.Lock()
	a.resolvedOnce = true
	// Explicit detection starts a new epoch: any older background probe is
	// stale from this instant on and its result (state and disk cache) must be
	// discarded. locRetrying is reset because the old flag belongs to that
	// stale probe; locDetecting keeps background starts off while we run.
	a.locEpoch++
	epoch := a.locEpoch
	a.locRetrying = false
	a.locDetecting = true
	// A fresh explicit fix wins outright; a pending jump confirmation from
	// before must not later "confirm" an unrelated fix by coincidence.
	a.locJumpPending = nil
	lang := effectiveLang(a.cfg)
	// A new probe supersedes a stale location-sourced error on screen.
	if a.lastErrorSource == errSrcLocation {
		a.lastError = ""
		a.lastErrorSource = ""
	}
	a.mu.Unlock()
	ctx := context.Background()

	// Request permission first, with clear feedback at every step.
	a.emitLocating("permission")
	allowed, gpsErr := gpsRequestAccess(ctx)
	if gpsErr == nil {
		if allowed {
			a.emitLocating("getting")
			if gps, err := gpsGetPosition(ctx); err == nil {
				return a.finishDetect(gps, epoch)
			}
			a.emitLocating("ipFallback")
		} else {
			a.emitLocating("ipDenied")
		}
	} else {
		a.emitLocating("ipFallback")
	}
	if ip, ipErr := locateByIP(ctx); ipErr == nil {
		return a.finishDetect(ip, epoch)
	}
	return a.finishDetect(LocationResult{Error: T(lang, "err.noLocation")}, epoch)
}

// finishDetect publishes the result of an explicit DetectLocation. It holds
// themeOpMu (decision lock) around the state change + pause clear so the
// successful detection is ordered with tick decisions. Rules:
//   - a result from an older epoch (another Detect started, or the location
//     settings were saved meanwhile) is discarded entirely: state, jump
//     watchdog, cache and pause are untouched;
//   - success replaces the fix, persists it (under a.mu, so the cache write is
//     ordered with epoch bumps) and ends an external-change pause;
//   - failure NEVER replaces/clears an existing good fix: auto keeps using
//     the old coordinates and a background retry is scheduled in locationRetry
//     (by moving resolvedAt so the cache looks "almost due" rather than
//     immediately stale). With no good fix, the error result is adopted and
//     the next tick surfaces it as LastError.
func (a *App) finishDetect(loc LocationResult, epoch uint64) LocationResult {
	themeOpMu.Lock()
	a.mu.Lock()
	if a.locEpoch != epoch || !a.locDetecting {
		a.mu.Unlock()
		themeOpMu.Unlock()
		diagLog("location: explicit detect result discarded (stale epoch)")
		return loc
	}
	now := time.Now()
	a.locDetecting = false
	prevGood := a.resolved.Source != "" && a.resolved.Error == ""
	if loc.Error == "" {
		a.resolved = loc
		a.resolvedAt = now
		a.locJumpPending = nil // an explicit user-triggered detect wins outright
		a.resolvedOnce = true
		saveLocationCache(loc)
	} else if prevGood {
		// Keep the good fix. Make the stale-cache refresh due in ~locationRetry
		// (resolvedAt is later than now by refresh-retry, so time.Since reaches
		// locationRefresh after locationRetry).
		a.resolvedAt = now.Add(locationRetry - locationRefresh)
	} else {
		a.resolved = loc
		a.resolvedAt = now
		a.locJumpPending = nil
	}
	a.mu.Unlock()
	if loc.Error == "" {
		// Explicit successful detection is a user action that redefines the
		// location: end an external-change pause and reset the expected
		// baseline (ordered with tick decisions by themeOpMu).
		a.clearAutoPauseLocked()
		a.clearLastError(errSrcLocation)
	}
	themeOpMu.Unlock()
	diagLog("location: manual detect source=%s lat=%.2f lon=%.2f err=%q keptGood=%v",
		loc.Source, loc.Lat, loc.Lon, loc.Error, prevGood)
	a.emitState()
	return loc
}

// emitLocating pushes a location-progress stage to the frontend.
func (a *App) emitLocating(stage string) {
	if a.ctx == nil {
		return
	}
	runtime.EventsEmit(a.ctx, "locating", map[string]string{"stage": stage})
}

// GetCities returns the built-in city picker table.
func (a *App) GetCities() []City {
	return cities
}

// GetState builds the current display snapshot.
func (a *App) GetState() State {
	return a.buildState()
}

func (a *App) buildState() State {
	a.mu.Lock()
	cfg := a.cfg
	le := a.lastError
	leSrc := a.lastErrorSource
	pauseSince, pauseUntil := a.pauseSince, a.pauseUntil
	a.mu.Unlock()

	now := time.Now()
	st := State{
		Enabled:      cfg.Enabled,
		Mode:         cfg.Mode,
		CurrentTheme: themeLabel(currentThemeIsDark()),
		ManualTheme:  cfg.ManualTheme,
		DarkStart:    cfg.DarkStart,
		LightStart:   cfg.LightStart,
		AutoStart:    cfg.AutoStart,
		CloseToTray:  cfg.CloseToTray,
		Lang:         effectiveLang(cfg),
		Location:     a.currentLocation(),
		LastError:    le,
		Backdrop:     currentBackdrop(),
		Update:       a.GetUpdateInfo(),
	}
	// AutoPaused/PauseUntil describe an effective external-change pause only:
	// it is not meaningful while auto switching is off or a manual override is
	// selected, and an expired boundary is treated as no longer paused even if
	// a tick has not cleared the record yet.
	paused := cfg.Enabled && cfg.ManualTheme == ThemeAuto && pauseInForce(pauseSince, pauseUntil, now)
	st.AutoPaused = paused
	if paused && !pauseUntil.IsZero() {
		st.PauseUntil = pauseUntil.Format("2006-01-02 15:04")
	}
	// LastError semantics: only errors that are still current. A location
	// probe still in progress is not an error; a stored location-sourced error
	// is shown only while the current desired-theme computation really fails
	// (below), and is suppressed when it resolves. Other sources (autostart,
	// apply) are never derived here and stay until their own subsystem clears
	// or replaces them.
	if leSrc == errSrcLocation {
		st.LastError = ""
	}
	if target, err := a.desiredTheme(cfg, now); err != nil {
		// Only the schedule's own errors are "current" here. A location/job
		// error from the schedule must not clobber an autostart/apply error,
		// and it is irrelevant while auto switching is disabled or manually
		// overridden.
		if !errors.Is(err, errLocationPending) && cfg.Enabled && cfg.ManualTheme == ThemeAuto &&
			(leSrc == "" || leSrc == errSrcLocation || leSrc == errSrcSchedule) {
			st.LastError = err.Error()
		}
	} else {
		st.DesiredTheme = target
	}
	// The next transition/target is meaningful only while the schedule is
	// actually in charge: auto enabled, no manual override, not paused by an
	// external theme change. NextTarget comes from the event itself.
	if cfg.Enabled && cfg.ManualTheme == ThemeAuto && !paused {
		if n, nextTarget := a.nextThemeEvent(cfg, now); !n.IsZero() {
			st.NextTransition = n.Format("2006-01-02 15:04")
			st.NextTarget = nextTarget
		}
	}
	if cfg.Mode == ModeSolar && st.Location.Error == "" {
		sr, ss, polar := sunTimesPolar(st.Location.Lat, st.Location.Lon, now)
		if polar != "" {
			// No sunrise/sunset at all (polar day or night): expose the kind
			// and leave the time strings empty instead of showing 00:00.
			st.Polar = polar
		} else {
			st.Sunrise = sr.Format("15:04")
			st.Sunset = ss.Format("15:04")
		}
	}
	return st
}

func themeLabel(dark bool) string {
	if dark {
		return "dark"
	}
	return "light"
}

// emitState pushes a fresh State snapshot to the frontend.
func (a *App) emitState() {
	if a.ctx == nil {
		return
	}
	runtime.EventsEmit(a.ctx, "state", a.buildState())
}

// setLastError records the current error and the subsystem that owns it, so a
// success in another subsystem cannot silently clear it (and this source's
// success can).
func (a *App) setLastError(source, msg string) {
	a.mu.Lock()
	a.lastError = msg
	a.lastErrorSource = source
	a.mu.Unlock()
}

// clearLastError clears the error only when it belongs to `source`. A location
// success therefore cannot wipe a failed auto-start (or vice versa).
func (a *App) clearLastError(source string) {
	a.mu.Lock()
	if a.lastErrorSource == source {
		a.lastError = ""
		a.lastErrorSource = ""
	}
	a.mu.Unlock()
}

// ShowWindow brings the settings window to the front (used by the tray).
func (a *App) ShowWindow() {
	if a.ctx == nil {
		return
	}
	runtime.WindowShow(a.ctx)
}
