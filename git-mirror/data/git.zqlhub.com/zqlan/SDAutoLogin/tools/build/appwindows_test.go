package main

import (
	"slices"
	"strings"
	"testing"
)

// The task, wired: a build nobody can find in the listing is a build nobody makes, and
// the summary is the whole of what a reader is told about it before running it.
func TestTheAppWindowsTaskIsWired(t *testing.T) {
	if _, ok := tasks["app-windows"]; !ok {
		t.Fatal("the task map holds no app-windows, so the Windows window cannot be cross compiled here")
	}
	listed := false
	for _, name := range taskOrder {
		if name == "app-windows" {
			listed = true
		}
	}
	if !listed {
		t.Error("taskOrder does not name app-windows, so the usage listing leaves out the one build a Linux machine can make for Windows")
	}
	if !strings.Contains(tasks["app-windows"].summary, "WebView2") {
		t.Errorf("the summary does not say what is inside the build: %q", tasks["app-windows"].summary)
	}
}

// What the build is made of: a cgo build for windows/amd64, by the cross compiler, with
// the tag that selects the window.
//
// Each of them missing produces a build that compiles, runs, and is the browser build
// under another name, so they are read back here rather than left to the task to get
// right on the day.
func TestTheWindowsWindowIsBuiltWithCgoTheTagAndTheCrossCompiler(t *testing.T) {
	const (
		cc  = "/usr/bin/x86_64-w64-mingw32-gcc"
		cxx = "/usr/bin/x86_64-w64-mingw32-g++"
	)

	name, env, args := appWindowsBuild(cc, cxx)
	if want := progName + "-app-windows-amd64.exe"; name != want {
		t.Errorf("the build is written as %q, want %q", name, want)
	}

	wantEnv := []string{
		"CGO_ENABLED=1",
		"GOOS=windows",
		"GOARCH=amd64",
		"CC=" + cc,
		"CXX=" + cxx,
	}
	if !slices.Equal(env, wantEnv) {
		t.Errorf("the environment is %q, and the build this task describes is %q", env, wantEnv)
	}

	if want := []string{"-tags", webviewTag}; !slices.Equal(args, want) {
		t.Errorf("the arguments are %q, want %q: the tag is what selects internal/platform/window_webview.go", args, want)
	}
}

// A machine without a cross compiler is told which package provides one, in the words
// of the distributions that have it, rather than left with the go command's own
// message about a program it could not run.
func TestAMachineWithNoCrossCompilerIsToldWhatToInstall(t *testing.T) {
	t.Setenv(minGWPrefixEnv, "no-such-toolchain-in-this-repository-")

	_, _, err := minGWCompilers()
	if err == nil {
		t.Fatal("a toolchain prefix that names nothing was answered with a compiler")
	}
	for _, want := range []string{"mingw", minGWPrefixEnv, "g++-mingw-w64-x86-64", "no-such-toolchain-in-this-repository-gcc"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the failure does not mention %q, so a reader has to guess: %v", want, err)
		}
	}
}

// The task and the two things it says about the machine, in the same shape as a
// package's other tasks: the file it writes is the name a release would carry, and the
// two compilers are looked for before anything is built.
func TestTheTaskNamesItsArtefactAndItsToolchain(t *testing.T) {
	if name := appName("windows", "-app-windows-"+appWindowsArch); !strings.HasSuffix(name, ".exe") {
		t.Errorf("the artefact is %q, and a Windows program ends in .exe", name)
	}
	if appWindowsArch != "amd64" {
		t.Errorf("the cross toolchain targets %q, and the release matrix publishes windows/amd64", appWindowsArch)
	}
	if minGWPrefix != "x86_64-w64-mingw32-" {
		t.Errorf("the toolchain prefix is %q, and that is not the one mingw-w64 installs", minGWPrefix)
	}
}
