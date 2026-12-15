//go:build dev

package main

// devBuild is true only for binaries produced by `wails dev` (Wails passes the
// "dev" build tag for them) and for plain tagged development builds. Release
// binaries from `wails build` do not carry it. It must not be inferred from
// the executable name alone: `wails dev` writes <name>-dev.exe, but local
// builds can be renamed freely.
const devBuild = true
