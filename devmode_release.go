//go:build !dev

package main

// devBuild is true only for `wails dev` / `-tags dev` builds, see
// devmode_dev.go. Production builds (`wails build`) and tests compile this
// file.
const devBuild = false
