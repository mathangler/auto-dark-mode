package main

import (
	"os"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

// DWM system backdrop probing (v2.0.0 Liquid Glass shell).
//
// Wails already asks DWM for an Acrylic backdrop when WindowIsTranslucent is
// set (options.Windows.BackdropType), but it cannot tell us whether the
// material actually took effect: Windows 10, Windows 11 builds before the
// backdrop attribute existed, and "transparency effects = off" all silently
// yield nothing. The UI must then paint an opaque time-of-day gradient
// instead of showing a black window, so this file re-applies the attribute
// and reports the real result to the frontend via State.Backdrop.

const (
	dwmwaUseImmersiveDarkMode   = 20
	dwmwaWindowCornerPreference = 33
	dwmwaSystemBackdropType     = 38
)

// appWindowClassName is the Win32 window class of this app's main (Wails)
// window. Wails' default class "wailsWindow" is shared by every Wails v2
// application on the machine, so looking a window up by class alone could
// hand us (and let us modify with DWM/SetWindowPos) another app's window. A
// unique class plus a PID check in findAppWindow makes that impossible.
const appWindowClassName = "AutoDarkModeWailsWindow"

var (
	backdropUser32 = syscall.NewLazyDLL("user32.dll")
	backdropDwmapi = syscall.NewLazyDLL("dwmapi.dll")
	backdropKern32 = syscall.NewLazyDLL("kernel32.dll")

	procFindWindowW              = backdropUser32.NewProc("FindWindowW")
	procDwmSetWindowAttribute    = backdropDwmapi.NewProc("DwmSetWindowAttribute")
	procSetWindowPos             = backdropUser32.NewProc("SetWindowPos")
	procGetWindowThreadProcessId = backdropUser32.NewProc("GetWindowThreadProcessId")

	// Availability probes for the Acrylic material. All are best-effort: an
	// unexpected API failure simply leaves the DwmSetWindowAttribute result in
	// charge.
	procSystemParametersInfoW = backdropUser32.NewProc("SystemParametersInfoW")
	procGetSystemPowerStatus  = backdropKern32.NewProc("GetSystemPowerStatus")
)

const (
	hwndNotTopmost = ^uintptr(0) - 1 // HWND_NOTOPMOST (-2)
	swpNoSize      = 0x0001
	swpNoMove      = 0x0002
	swpNoActivate  = 0x0010

	smRemoteSession    = 0x1000 // SM_REMOTESESSION
	spiGetHighContrast = 0x0042 // SPI_GETHIGHCONTRAST
	highContrastOn     = 0x00000001
)

// highContrastW is HIGHCONTRASTW (cbSize, dwFlags, lpszDefaultScheme).
type highContrastW struct {
	cbSize            uint32
	dwFlags           uint32
	lpszDefaultScheme *uint16
}

// systemPowerStatusW is SYSTEM_POWER_STATUS. SystemStatusFlag is 1 while
// Windows' battery saver is on — battery saver suspends transparency effects
// without touching the EnableTransparency registry value.
type systemPowerStatusW struct {
	ACLineStatus        byte
	BatteryFlag         byte
	BatteryLifePercent  byte
	SystemStatusFlag    byte
	BatteryLifeTime     uint32
	BatteryFullLifeTime uint32
}

var (
	backdropMu   sync.RWMutex
	backdropKind = "none"
	backdropHwnd uintptr
)

// currentBackdrop reports "acrylic" or "none" for the UI.
func currentBackdrop() string {
	backdropMu.RLock()
	defer backdropMu.RUnlock()
	return backdropKind
}

func setBackdrop(kind string) {
	backdropMu.Lock()
	backdropKind = kind
	backdropMu.Unlock()
}

// backdropAllowed reports whether the Acrylic material can be expected to be
// painted. Remote sessions, high-contrast themes and battery saver suppress
// DWM materials even though DwmSetWindowAttribute still returns S_OK and the
// EnableTransparency registry value may still be 1. In those cases reporting
// "acrylic" would leave the UI transparent without any material behind it.
func backdropAllowed(transparency, remoteSession, highContrast, batterySaver bool) bool {
	return transparency && !remoteSession && !highContrast && !batterySaver
}

func remoteSessionActive() bool {
	r, _, _ := procGetSystemMetrics.Call(smRemoteSession)
	return r != 0
}

func highContrastActive() bool {
	var hc highContrastW
	hc.cbSize = uint32(unsafe.Sizeof(hc))
	r, _, _ := procSystemParametersInfoW.Call(spiGetHighContrast,
		uintptr(unsafe.Sizeof(hc)), uintptr(unsafe.Pointer(&hc)), 0)
	return r != 0 && hc.dwFlags&highContrastOn != 0
}

func batterySaverActive() bool {
	var ps systemPowerStatusW
	r, _, _ := procGetSystemPowerStatus.Call(uintptr(unsafe.Pointer(&ps)))
	return r != 0 && ps.SystemStatusFlag != 0
}

// probeWindowBackdrop waits for the Wails window to exist, applies the
// Acrylic backdrop, records whether it worked and pushes the result to the UI.
func probeWindowBackdrop(a *App) {
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if h := findAppWindow(); h != 0 {
			backdropMu.Lock()
			backdropHwnd = h
			backdropMu.Unlock()

			// Never let the settings window sit above other applications:
			// a stray WS_EX_TOPMOST (from a debugging tool, or an older build)
			// makes clicks outside appear to do nothing — the user then has to
			// minimize before another window becomes usable.
			procSetWindowPos.Call(h, hwndNotTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)

			// Rounded corners (Win11); harmless elsewhere.
			corner := int32(2) // DWMWCP_ROUND
			procDwmSetWindowAttribute.Call(h, dwmwaWindowCornerPreference,
				uintptr(unsafe.Pointer(&corner)), unsafe.Sizeof(corner))

			transparency := transparencyEnabled()
			remote := remoteSessionActive()
			highContrast := highContrastActive()
			batterySaver := batterySaverActive()

			kind := "none"
			if backdropAllowed(transparency, remote, highContrast, batterySaver) {
				bd := int32(3) // DWMSBT_TRANSIENTWINDOW (Acrylic)
				hr, _, _ := procDwmSetWindowAttribute.Call(h, dwmwaSystemBackdropType,
					uintptr(unsafe.Pointer(&bd)), unsafe.Sizeof(bd))
				if hr == 0 {
					kind = "acrylic"
				}
			}
			setBackdrop(kind)
			applyBackdropTheme(currentThemeIsDark())
			diagLog("ui: backdrop=%s transparency=%v remote=%v highContrast=%v batterySaver=%v",
				kind, transparency, remote, highContrast, batterySaver)
			a.emitState()
			return
		}
		time.Sleep(120 * time.Millisecond)
	}
	setBackdrop("none")
	diagLog("ui: backdrop probe timed out (window not found) -> gradient fallback")
	a.emitState()
}

// applyBackdropTheme keeps the DWM frame in sync with the light/dark switch.
func applyBackdropTheme(dark bool) {
	backdropMu.RLock()
	h := backdropHwnd
	backdropMu.RUnlock()
	if h == 0 {
		return
	}
	v := int32(0)
	if dark {
		v = 1
	}
	procDwmSetWindowAttribute.Call(h, dwmwaUseImmersiveDarkMode,
		uintptr(unsafe.Pointer(&v)), unsafe.Sizeof(v))
}

// findAppWindow returns this process's Wails main window. The unique class is
// tried first; the generic Wails class is only a fallback for the unlikely
// case where the WindowClassName option was not applied. Either way the window
// must belong to the current process, so another Wails application can never
// be picked up.
func findAppWindow() uintptr {
	pid := uint32(os.Getpid())
	for _, cls := range []string{appWindowClassName, "wailsWindow"} {
		for _, h := range findWindowsOfClass(cls) {
			var owner uint32
			procGetWindowThreadProcessId.Call(h, uintptr(unsafe.Pointer(&owner)))
			if owner == pid {
				return h
			}
		}
	}
	return 0
}

// transparencyEnabled mirrors Settings > Personalization > Colors >
// Transparency effects. When it is off, DWM refuses to draw any material.
func transparencyEnabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("EnableTransparency")
	if err != nil {
		return true
	}
	return v != 0
}
