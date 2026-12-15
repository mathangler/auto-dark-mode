# Auto Dark Mode

A lightweight Windows app that switches the system between dark and light mode — on a fixed
schedule, or at real sunrise/sunset computed from your location. System shell, taskbar and
most apps follow. Built with **Go + Wails v2** and a vanilla **JS/CSS** front end; the only
runtime dependency is the WebView2 runtime that ships with Windows 10/11.

## Quick start

1. Run `autodark.exe` (portable) or `autodark-amd64-installer.exe` (per-user install, no admin prompt; default `%LOCALAPPDATA%\Programs\Auto Dark Mode`).
2. Leave **Auto switching** on. Pick **Location**: Auto (Windows location, then IP), Manual coordinates, or City; pick **Schedule**: Sunrise/sunset or Fixed times. Changes save automatically.
3. To override, use **General → Theme override** (kept until you choose *Follow schedule*) or the tray menu. Closing the window hides it to the tray; use tray **Quit** to exit.
4. Updates are checked after startup and every 6 hours while **Check for updates automatically** is on; the About card also has a manual **Check for updates** button.

中文快速上手与完整说明见 [`README.zh-CN.md`](README.zh-CN.md)。

## Features

- **System-wide switching** — writes `AppsUseLightTheme` / `SystemUsesLightTheme` under
  `HKCU\Software\Microsoft\Windows\CurrentVersion\Themes\Personalize` and notifies the shell
  so the taskbar, Start menu, Explorer and most apps switch live.
- **Two schedules** — *Sunrise / sunset* from your coordinates (daily times, handles DST and
  polar day/night) or *Fixed times* (dark from one time to another).
- **Location resolution** — Auto (Windows Location API, falling back to IP geolocation),
  manual latitude/longitude, or a built-in searchable city list. Auto is throttled and cached;
  a large single-fix jump is rejected until a second agreeing fix arrives.
- **Respects manual changes** — if something outside this app changes the Windows theme while
  automatic switching is on, the app **pauses switching until the next scheduled boundary**
  and shows that state, instead of immediately overwriting your choice. It resumes on its own
  at the boundary (or when you explicitly change settings / resume).
- **System tray** — Open Settings / Enabled / Force Dark / Force Light / Automatic / Quit. A
  second launch brings the hidden settings window back to the front.
- **Auto-start with Windows** (optional), **minimize to tray on close** (default on), and a
  real **Quit** path from tray and updater.
- **Bilingual (中文 / English)** — follows the system UI language, with a manual override;
  covers the settings window, tray menu and status messages.
- **Liquid Glass UI** — a frameless Acrylic window on Windows 11 with restrained translucent
  cards, a sun/moon arc for the current position in the day (or night), and live state for
  auto / manual override / paused. Without Acrylic (Windows 10, transparency off, remote
  session, high-contrast mode, battery saver) it falls back to an opaque gradient.
- **Verified automatic updates** — checks the newest GitHub release, downloads only the exact
  installer asset for your architecture over HTTPS from GitHub hosts, verifies its size and
  SHA-256 digest, then installs silently per-user and relaunches. See *Updates* below.
- **Diagnostics you can open** — app.log (rotating) records wake, theme writes, broadcasts,
  flips, pixel-gate decisions and updater steps; the About card has **Open log folder**.

## Installation

Two distribution forms are supported:

- **Portable**: `autodark.exe` — copy it anywhere and run it. Nothing is installed; no
  Start-Menu or uninstall entry is created. On first run it creates its config/logs under
  `%APPDATA%\AutoDarkMode`.
- **Installer (NSIS)**: `autodark-amd64-installer.exe` — a per-user install with **no
  administrator (UAC) prompt**. It installs to `%LOCALAPPDATA%\Programs\Auto Dark Mode` by
  default, creates Start Menu and desktop shortcuts, checks/installs the WebView2 runtime if
  missing, and adds an uninstaller. Pick the installer language on startup (English /
  简体中文; remembered for the uninstaller). If the app is running, the installer offers to
  close it first.

**Upgrading old installs.** Installers from v2.0.0 through v2.0.5 did not record the install
directory in the uninstall key. v2.0.6 recovers it from `DisplayIcon` and reuses the same
folder; after installing it records `InstallLocation` for future updates. Builds **v1.3.0
and earlier were machine-wide** (Program Files); the v2.0.0+ installer is per-user and does
not remove that old copy, so uninstall the old entry from *Settings → Apps* first if both
are present. Uninstalling removes the program files, shortcuts and the auto-start entry;
your `%APPDATA%\AutoDarkMode` config and logs are left in place (delete that folder if you
want them gone).

## Updates

**Automatic updates** can be switched off in General. Without the setting, **Check for
updates** in the About card still works manually. Checks run about 10 seconds after startup
and then every 6 hours while the setting is on; failures in the automatic check stay quiet.

- The app looks up the latest GitHub release, accepts only the asset named
  `autodark-<architecture>-installer.exe` (for Windows x64: `autodark-amd64-installer.exe`),
  and only downloads from HTTPS GitHub hosts (`github.com`, `api.github.com`,
  `objects.githubusercontent.com`, `release-assets.githubusercontent.com`); every redirect
  is checked against the same allow-list.
- Before installing, the download is checked against the **size** and **SHA-256 digest**
  published in the GitHub release API, both while it is downloaded and again immediately
  before the installer starts. A release whose asset has no usable `sha256` digest is
  **refused** (the app tells you to update manually from the Release page instead).
- **There is no Authenticode signature** on the binaries. The trust chain for in-app updates
  is GitHub's HTTPS transport plus the digest returned by the GitHub release API; see
  [`docs/PRIVACY.md`](docs/PRIVACY.md) for the full trust model.
- The installer runs silently (`/S`) in its default per-user mode after the app's helper
  script has started it; the app then quits (bypassing close-to-tray). The helper records
  the installer exit code in `%TEMP%\autodark-update.result` and logs to
  `%TEMP%\autodark-update.log`; on the next start the app reads that result and reports a
  failed install. Windows system proxy/PAC settings are not used by the downloader (only the
  standard `HTTP(S)_PROXY` environment variables are honoured by Go's HTTP client).
- **A portable copy that installs an update becomes a per-user installed copy**: the updater
  runs the NSIS installer, so the new version lands under
  `%LOCALAPPDATA%\Programs\Auto Dark Mode` and is launched from its Start Menu shortcut when
  present. The old portable file is not deleted.
- Known release-pipeline limits (unchanged in v2.0.6): a push to `main` lets CI create or
  update the release tag matching `version.go`; re-running for the same version overwrites
  the assets with `--clobber`, and the auto-generated release notes still say "per-machine
  install" even though the installer is per-user. See [`docs/DESIGN.md`](docs/DESIGN.md) §8.

## Privacy

- **No telemetry, no accounts, no cloud sync.** Settings and logs stay under
  `%APPDATA%\AutoDarkMode`; the diagnostic log includes the resolved latitude/longitude
  (used for troubleshooting), as well as the executable path and Windows theme state. You
  can open, inspect and delete it, or turn location resolution to Manual/City to avoid the
  location network call. Details: [`docs/PRIVACY.md`](docs/PRIVACY.md) (Chinese).
- **Network calls**: Windows Location API (through Windows; permission prompt on first use),
  `http://ip-api.com` for IP-based fallback (plain HTTP — your public IP is sent; when it
  fails, `https://ipinfo.io` is tried), and GitHub (`api.github.com` / `github.com` and
  asset CDNs) for update checks and downloads. No other network connections are made by the
  app. Manual coordinates/city need no network.
- Sunrise/sunset uses the NOAA solar algorithm; validated against known values for New York
  (see `solar_test.go`).

## Configuration & logs

- Config: `%APPDATA%\AutoDarkMode\config.json` (written atomically; an unreadable config is
  backed up rather than silently overwritten — see DESIGN §6).
- Location cache: `%APPDATA%\AutoDarkMode\location_cache.json`.
- Logs: `%APPDATA%\AutoDarkMode\app.log` (rotates at 1 MB; current file plus `.1` and `.2` are kept — three files in all) and `startup.log`; the About
  card's **Open log folder** opens this directory. The full event catalogue, a healthy-wake
  baseline and a symptom→signature troubleshooting playbook are in
  [`docs/LOGGING.md`](docs/LOGGING.md); read that first if the sleep/wake taskbar problem ever
  reappears.
- Tray and auto-start: the Run entry is `HKCU\Software\Microsoft\Windows\CurrentVersion\Run\AutoDarkMode`
  (written quoted because the default install path contains spaces). Installer language and
  uninstall data live under `HKCU\Software\AutoDarkMode` and `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall`.

## Known limitations

- GPS/location depends on Windows location permission and hardware; it falls back to IP, and
  offline with no cached fix/sunrise data, auto mode cannot compute a schedule — the app
  points you to Manual or City.
- IP geolocation needs network and is only city-level accurate. The city table is a static
  built-in list (about 190 cities, Chinese + English names).
- The sun arc/schedule uses your chosen location's local solar day; a location whose solar
  day crosses your clock's midnight is handled, but times are still shown in your Windows
  local clock.
- Acrylic transparency requires Windows 11 with transparency effects on and is disabled for
  remote sessions, high-contrast mode and battery saver (sampled at startup; changing these
  while the app is running needs a restart to re-evaluate). See DESIGN §4 for the fallback.
- The in-app updater does not support Windows system proxy/PAC settings and has no
  Authenticode signature; releases without a published SHA-256 asset digest cannot be
  updated in-app. Some backend updater error strings (digest/asset validation, download
  and installer failures) are currently Chinese-only; interface labels and states are
  bilingual. See DESIGN §4.10.

The historical "sleep/wake taskbar stuck" bug and its root causes have been moved to
[`docs/POSTMORTEM.md`](docs/POSTMORTEM.md) (Chinese). Fixed items through v2.0.6 are listed
in [`docs/VERSIONING.md`](docs/VERSIONING.md) §5.

## Documentation

| Document | Contents |
|---|---|
| [`docs/DESIGN.md`](docs/DESIGN.md) | Architecture, theme state machine/reliability, updater, UI design system, usage, config schema, build/release, limitations (Chinese) |
| [`docs/PRIVACY.md`](docs/PRIVACY.md) | Data, network endpoints, logs, update trust model |
| [`docs/LOGGING.md`](docs/LOGGING.md) | Diagnostic log events and troubleshooting playbook |
| [`docs/VERSIONING.md`](docs/VERSIONING.md) | SemVer rules, sync list, version history |
| [`docs/POSTMORTEM.md`](docs/POSTMORTEM.md) | Historical sleep/wake taskbar postmortem |
| [`README.zh-CN.md`](README.zh-CN.md) | Chinese README (mirrors this file) |

## Build & Release (developer notes)

Versioning is SemVer. **Every new exe build requires a bump first**: run
`build\bump-version.ps1 -Patch|-Minor|-Major` (default at least `-Patch`). The script is
transactional and syncs `version.go`, `wails.json`, `frontend/package.json`,
`frontend/package-lock.json`, the version line at the top of `docs/DESIGN.md`, and (soft
targets) `wails_tools.nsh` plus the deprecated `build/windows/versioninfo.json`; it does not
edit the history table — append a row to VERSIONING §5 yourself. exe version resources are
built by Wails from `wails.json → build/windows/info.json` (template) — do **not** add a
second `.syso` at the repository root.

```bash
wails build            # portable single exe -> build/bin/autodark.exe
wails build -nsis      # NSIS installer -> build/bin/autodark-amd64-installer.exe
build.bat              # portable + installer
build.bat portable     # only portable
build.bat installer    # only installer
wails dev              # hot reload during development (dev build; updater test hooks off)
go test ./... -count=1 # Go tests
```

CI (`.github/workflows/build-and-release.yml`) runs vet + tests, builds both forms, uploads
artifacts and creates/updates the GitHub Release whose tag matches `version.go`. It is
unchanged in v2.0.6; see DESIGN §8 for its known limits and the manual release notes.
