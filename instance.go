package main

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Activation constants.
const (
	swShow    = 5
	swRestore = 9
	asfwAny   = uintptr(0xFFFFFFFF) // ASFW_ANY: let any process set the foreground
)

var (
	procAllowSetForegroundWindow = user32.NewProc("AllowSetForegroundWindow")
	procShowWindow               = user32.NewProc("ShowWindow")
	procIsIconic                 = user32.NewProc("IsIconic")
)

// acquireSingleInstance takes a named mutex so only one copy of this tray
// utility runs at a time. Returns false (and does nothing else) if another
// instance is already running. The check is retried briefly: at login another
// instance may be a just-terminating process still holding the mutex.
func acquireSingleInstance() bool {
	name, _ := windows.UTF16PtrFromString("Local\\AutoDarkModeZcode2.Mutex")
	cls, _ := windows.UTF16PtrFromString(trayWindowClass)
	for attempt := 0; attempt < 3; attempt++ {
		m, err := windows.CreateMutex(nil, false, name)
		if err == windows.ERROR_ALREADY_EXISTS {
			windows.CloseHandle(m)
			// A live tray window means the running instance is up and can
			// handle the activation message right now. Bail out immediately
			// instead of sleeping through the retry loop: a second launch
			// from the Start menu or a shortcut must show the hidden window
			// without a multi-second pause. The retry below is only for a
			// mutex held by an instance that is still starting or exiting.
			if hwnd, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(cls))); hwnd != 0 {
				return false
			}
			if attempt < 2 {
				time.Sleep(1500 * time.Millisecond)
				continue
			}
			return false
		}
		if m == 0 {
			// Can't create the mutex; assume single instance is fine.
			return true
		}
		// We own the mutex; keep the handle open for the process lifetime.
		return true
	}
	return false
}

// signalExistingInstance is the second-instance side of the hand-off: it asks
// the already-running instance's tray window to bring its settings window to
// the front. The tray window is created at the very start of the first
// instance (before Wails starts), so this works even while the first instance
// is still loading — the receiver retries until the main window exists.
//
// Keeping the early named mutex (instead of relying only on Wails'
// SingleInstanceLock) avoids the window in which a second process starts
// before Wails' IPC window exists. Wails' built-in lock remains enabled as a
// second layer (see main.go).
func signalExistingInstance() {
	// The user's launch gave *this* process the right to change the foreground
	// window. Pass it on, otherwise the running instance's SetForegroundWindow
	// may only flash its taskbar button.
	procAllowSetForegroundWindow.Call(asfwAny)

	cls, err := windows.UTF16PtrFromString(trayWindowClass)
	if err != nil {
		return
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if hwnd, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(cls))); hwnd != 0 {
			if ok, _, _ := procPostMessageW.Call(hwnd, trayMsgActivate, 0, 0); ok != 0 {
				startupLog("second instance: asked the running instance to show its window")
				return
			}
		}
		if time.Now().After(deadline) {
			startupLog("second instance: running instance did not answer")
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// requestShowWindow shows, restores and foregrounds the settings window. When
// Wails' OnStartup has finished (appReady) the Wails runtime is used — it knows
// how to restore a minimized frameless window and set focus. Before that it
// falls back to Win32 so a second launch during startup still works and never
// touches an unset Wails context.
func requestShowWindow(a *App) {
	if a != nil && appReady.Load() {
		a.ShowWindow()
		return
	}
	activateMainWindowWin32()
}

// activateMainWindowWin32 brings this process's Wails window to the front
// without using any Wails context. Used before OnStartup has completed and by
// the OnSecondInstanceLaunch callback (Wails calls OnStartup on a separate
// goroutine, so that callback must not assume a.ctx is ready). It retries
// briefly because the window may not exist yet when a second launch arrives.
func activateMainWindowWin32() {
	go func() {
		deadline := time.Now().Add(15 * time.Second)
		for {
			if h := findAppWindow(); h != 0 {
				if iconic, _, _ := procIsIconic.Call(h); iconic != 0 {
					procShowWindow.Call(h, swRestore)
				} else {
					procShowWindow.Call(h, swShow)
				}
				procSetForegroundWindow.Call(h)
				return
			}
			if time.Now().After(deadline) {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	}()
}
