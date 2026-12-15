package main

import (
	"context"
	"embed"
	"sync/atomic"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	woptions "github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed all:frontend/dist
var assets embed.FS

// forceExit is set when the user quits from the tray/menu or the updater,
// letting OnBeforeClose allow a full shutdown even when "close to tray" is
// enabled. It is atomic because it is written from binding goroutines.
var forceExit atomic.Bool

// appReady is set by the OnStartup wrapper once app.startup has loaded the
// config and stored the Wails context. The tray is created before wails.Run,
// so before this point its menu must not act on app (GetConfig would return a
// zero Config and runtime calls would see a nil ctx) and power notifications
// must not arm a wake apply from that zero Config. Reading appReady with
// Load() also establishes a happens-before edge for app.ctx and app.cfg
// written by app.startup.
var appReady atomic.Bool

// requestQuit is the single "really exit" path. Close-to-tray is bypassed by
// setting forceExit before asking Wails to quit. Used by the tray menu and by
// the updater (whose runtime.Quit used to be swallowed by OnBeforeClose while
// close-to-tray was on, leaving the installer to taskkill the app).
func (a *App) requestQuit() {
	forceExit.Store(true)
	if a.ctx != nil {
		runtime.Quit(a.ctx)
	}
}

func main() {
	startupLog("booting, exe=" + exePath())
	// Only allow one instance — a tray utility must not be duplicated.
	if !acquireSingleInstance() {
		// Another copy is already running. Ask it to bring its window to the
		// front instead of exiting silently (the window may be hidden to the
		// tray, so the user would otherwise see nothing at all).
		startupLog("single-instance mutex already held; signalling the running instance")
		signalExistingInstance()
		return
	}

	// Create an instance of the app structure
	app := NewApp()

	// Run the system tray on its own goroutine. It owns a hidden window and
	// its own message loop, so it coexists with Wails' main loop.
	go trayRun(app)

	// Create application with options.
	//
	// v2.0.0 "Liquid Glass" shell: the window is frameless and translucent so
	// the DWM Acrylic system backdrop can show through, with our own title bar
	// drawn in HTML. Wails keeps WS_THICKFRAME (edge resizing) and, with
	// DisableFramelessWindowDecorations=false, the Windows 11 rounded corners
	// and drop shadow. Dragging goes through WM_NCLBUTTONDOWN/HTCAPTION, so
	// native Aero Snap (drag to an edge / to the top) keeps working.
	//
	// The Acrylic backdrop only exists on Windows 11 with transparency effects
	// on; probeWindowBackdrop() verifies it actually took effect and the
	// frontend falls back to an opaque time-of-day gradient when it did not.
	err := wails.Run(&options.App{
		Title:     "Auto Dark Mode",
		Width:     980,
		Height:    700,
		MinWidth:  820,
		MinHeight: 560,
		Frameless: true,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 0, G: 0, B: 0, A: 0},
		// Wails' built-in single-instance handling is a second layer behind
		// our early named mutex. A second launch that somehow gets past the
		// mutex is caught by Wails and this callback surfaces the window. It
		// only uses Win32 until appReady: Wails invokes OnStartup on its own
		// goroutine, so the Wails context cannot be assumed here.
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "AutoDarkModeZcode2",
			OnSecondInstanceLaunch: func(_ options.SecondInstanceData) {
				requestShowWindow(app)
			},
		},
		Windows: &woptions.Options{
			WebviewIsTransparent:              true,
			WindowIsTranslucent:               true,
			BackdropType:                      woptions.Acrylic,
			DisableFramelessWindowDecorations: false,
			// Unique class for our main window: Wails' default "wailsWindow"
			// is shared by every Wails v2 app, and backdrop.go must never pick
			// up (and apply DWM attributes to) another app's window.
			WindowClassName: appWindowClassName,
		},
		OnStartup: func(ctx context.Context) {
			app.startup(ctx)
			// startup has now stored ctx, loaded the config and created
			// stopCh. Only now may the tray menu act on app and power events
			// be processed; this also publishes those writes to other
			// goroutines through the atomic.
			appReady.Store(true)
			ensureTrayIcon()
		},
		OnShutdown: func(ctx context.Context) {
			// Shutdown has begun: from here on the tray must not start new
			// work against an app that is being torn down.
			appReady.Store(false)
			app.shutdown(ctx)
		},
		OnBeforeClose: func(ctx context.Context) bool {
			// A real quit from the tray must be allowed to shut down fully.
			if forceExit.Load() {
				return false
			}
			// Close-to-tray: cancel the close and hide the window instead.
			if app.GetConfig().CloseToTray {
				runtime.WindowHide(ctx)
				return true
			}
			return false
		},
		Bind: []interface{}{
			app,
		},
	})

	if err != nil {
		println("Error:", err.Error())
	}
	startupLog("exited")
}
