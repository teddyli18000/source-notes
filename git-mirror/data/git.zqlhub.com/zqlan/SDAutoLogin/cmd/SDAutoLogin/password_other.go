//go:build !windows

package main

import (
	"os"

	"sdautologin/internal/term"
)

// echoOff turns the echo off on the terminal the answers come from and hands back
// the function that turns it back on. It is the name promptPassword calls; the code
// that does it lives in internal/term.
//
// It moved there for a reason worth keeping in view: the tray pulls a cgo backend
// into this package on Darwin and the BSDs, so a cross compiler pointed at those
// systems stops at that dependency and never reads a file here. The terminal code
// was therefore written for those systems and never compiled for them. A package
// with nothing but the standard library in its imports is compiled by
// `GOOS=darwin go build ./internal/term`, and a gate can say so. What stays here is
// the one line the prompt needs, on the platform where this package does build.
func echoOff(stdin *os.File) (restore func(), ok bool) {
	return term.EchoOff(stdin)
}
