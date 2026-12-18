package main

import (
	"fmt"
	"os"
	"os/exec"
)

// The Windows build that carries a window of its own, made from any of the systems a
// release is cut on: mingw-w64 is a complete C and C++ toolchain for windows/amd64, so
// the build needs no Windows machine, and what it links is the web view Windows
// already has a deployment of - WebView2 - rather than a copy of it shipped next to
// the program.
//
// It is a task of its own rather than a row of targets(), for the reason the app task
// is: a cgo build cannot be a release target here, and this one needs a cross compiler
// that a machine may not have. Nothing in the matrix or in the gate depends on it.
const (
	// appWindowsArch is the architecture the cross toolchain targets. mingw-w64 ships
	// a toolchain per architecture, so a second one would be a second prefix rather
	// than a flag, and the 64 bit one is what a Windows reader runs.
	appWindowsArch = "amd64"
	// minGWPrefix is the program name prefix of the mingw-w64 toolchain this build
	// uses, as the distribution's package names it.
	minGWPrefix = "x86_64-w64-mingw32-"
	// minGWPrefixEnv names a toolchain whose programs are called something else, which
	// is what a distribution packaging a versioned prefix hands a user.
	minGWPrefixEnv = "MINGW_PREFIX"
)

// appWindowsBuild is what the Windows window is built from and where it lands: its
// file name, its environment and its arguments. They are made here, away from the
// build itself, so a test can read them without a cross compiler being installed -
// which is the only way this half of the task stays checked on a machine that has one
// and on the machines that do not.
func appWindowsBuild(cc, cxx string) (name string, env []string, args []string) {
	name = appName("windows", "-app-windows-"+appWindowsArch)
	env = []string{
		// cgo is what the vendored web view is made of on every platform it supports:
		// without it the tag below selects a window whose backing library is not
		// compiled in, and the build fails at the link instead.
		"CGO_ENABLED=1",
		"GOOS=windows",
		"GOARCH=" + appWindowsArch,
		"CC=" + cc,
		"CXX=" + cxx,
	}
	args = []string{"-tags", webviewTag}
	return name, env, args
}

// taskAppWindows cross compiles the Windows program that carries a window of its own
// into dist/.
//
// The window itself is WebView2, which Windows installs separately and the program
// loads from there at run time, so this file is the whole of what is shipped. A machine
// that has no runtime is not a machine this build fails on: it falls back to the
// browser, says why, and the line that says it is in internal/platform.
func taskAppWindows(root string) error {
	cc, cxx, err := minGWCompilers()
	if err != nil {
		return err
	}
	name, env, args := appWindowsBuild(cc, cxx)
	if err := buildFor(root, "windows", appWindowsArch, name, true, env, args...); err != nil {
		return err
	}
	fmt.Printf("  runtime: WebView2, which Windows installs separately; nothing is shipped beside the program\n")
	return nil
}

// minGWCompilers is the C and the C++ compiler of a mingw-w64 toolchain, looked for
// before the build rather than during it: the go command's own words name the program
// it could not run, and the reader of that message has to get from a program name to a
// package, while this one starts at the package.
func minGWCompilers() (string, string, error) {
	prefix := os.Getenv(minGWPrefixEnv)
	if prefix == "" {
		prefix = minGWPrefix
	}
	cc, err := exec.LookPath(prefix + "gcc")
	if err != nil {
		return "", "", noMinGWError(prefix+"gcc", minGWPrefixEnv, err)
	}
	cxx, err := exec.LookPath(prefix + "g++")
	if err != nil {
		// The web view is C++, so a toolchain with only a C compiler is no toolchain
		// for this build - named as what it is rather than as a linker fault later.
		return "", "", noMinGWError(prefix+"g++", minGWPrefixEnv, err)
	}
	return cc, cxx, nil
}

// noMinGWError is the one thing a machine without a cross compiler has to be told: the
// package that provides it, and how to name a toolchain called something else.
func noMinGWError(program, env string, err error) error {
	return fmt.Errorf("the Windows build that carries a window needs a mingw-w64 cross compiler, "+
		"and %s is not on PATH: install g++-mingw-w64-x86-64 (Debian, Ubuntu) or mingw-w64-gcc "+
		"(Arch, Fedora), or set %s to the prefix of a toolchain you have: %w",
		program, env, err)
}
