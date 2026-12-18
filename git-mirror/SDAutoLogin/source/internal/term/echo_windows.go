//go:build windows

package term

import "os"

// EchoOff answers that there is no termios here to turn the echo off in. The console
// on this platform is a mode of the console handle rather than a terminal the kernel
// keeps settings for, and the program sets it where the prompt is
// (cmd/SDAutoLogin/password_windows.go). This function exists so the package compiles
// where that code lives: nothing in the program calls it on Windows, and answering
// ok == false is what the caller would do with a terminal it cannot hide anyway.
func EchoOff(*os.File) (restore func(), ok bool) { return nil, false }
