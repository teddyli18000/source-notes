// The vendored web view as this tree needs it, and the build that uses it.
//
// Two lines under vendor/ are local instead of upstream, both in the one module: the
// cgo directive of the vendored webview_go names webkit2gtk-4.1 where the release asks
// for 4.0, because no distribution from Ubuntu 24.04 on ships 4.0 at all; and the
// vendored WebView2 header names eventtoken.h where upstream spells it the way the
// Windows SDK does, because mingw-w64 - the cross compiler the Windows window is built
// with - installs the lower-case name and every build host this project uses outside
// Windows has a case-sensitive file system.
//
// Nothing in the compiler sees either difference: no build of the release matrix
// carries the webview tag, so the patched lines are not reached by the cross builds,
// the "no tray" builds or the gate. A "go mod vendor" puts the upstream lines back -
// and deletes the note that explains them - and the next tag would be as green as this
// one.
//
// So the lines are read here, on every run of the gate.
//
// One of them lives in a cgo preamble, inside a Go block comment. This test therefore
// reads it raw, not through readBuildSource, which exists for the guards over this
// package's own sources and strips comments - exactly where the line being asked about
// would go.
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	// webviewSource is the vendored file the first local patch is in.
	webviewSource = "../../vendor/github.com/webview/webview_go/webview.go"
	// webview2Source is the vendored file the second one is in.
	webview2Source = "../../vendor/github.com/webview/webview_go/libs/mswebview2/include/WebView2.h"
	// webviewPatches is the note that says the lines above are not upstream's, why,
	// and when they go. It is written by hand inside a directory a command
	// regenerates, so nothing but this file keeps it from disappearing.
	webviewPatches = "../../vendor/PATCHES.md"
)

// The directive has to name webkit2gtk-4.1, and must not name 4.0 as well: a line
// carrying both is an experiment, and pkg-config would fail the build on any system
// that has only one of them - which is every system from Ubuntu 24.04 on.
func TestTheVendoredWebViewAsksForTheWebKitGTKThatDistributionsShip(t *testing.T) {
	src, err := os.ReadFile(filepath.FromSlash(webviewSource))
	if err != nil {
		t.Fatalf("%s: %v", webviewSource, err)
	}
	line := cgoPkgConfigLine(t, string(src))
	for _, want := range []string{"gtk+-3.0", "webkit2gtk-4.1"} {
		if !strings.Contains(line, want) {
			t.Errorf("the vendored cgo directive is %q and does not name %s, so the window does not build on the distributions this tree is used on: see vendor/PATCHES.md",
				line, want)
		}
	}
	if strings.Contains(line, "webkit2gtk-4.0") {
		t.Errorf("the vendored cgo directive is %q, which still names webkit2gtk-4.0: Ubuntu 24.04 and Debian 13 ship no such package, so this is a go mod vendor that undid the local patch - re-apply it as vendor/PATCHES.md says",
			line)
	}
}

// The event-token header, under the name mingw-w64 installs it.
//
// The Windows SDK spells it EventToken.h and the vendored WebView2 headers use that
// spelling. mingw-w64 - the cross compiler the Windows window is built with - installs
// eventtoken.h and no other spelling of it, and every file system this project builds
// on outside Windows is case sensitive: the cross build stops inside vendor/, at this
// include, with a file that is not missing on Windows at all.
//
// So the capital is the one thing that has to be spelt lower here, and it is the same
// kind of line as the pkg-config one above: a local deviation that "go mod vendor"
// reverts without a word, in a build the gate does not make.
func TestTheVendoredWebView2AsksForTheEventTokenHeaderMinGWHas(t *testing.T) {
	src, err := os.ReadFile(filepath.FromSlash(webview2Source))
	if err != nil {
		t.Fatalf("%s: %v", webview2Source, err)
	}
	text := string(src)
	if strings.Contains(text, "\"EventToken.h\"") {
		t.Errorf("the vendored WebView2.h includes \"EventToken.h\", with the capital the Windows SDK uses: mingw-w64 installs eventtoken.h, so a cross build of the Windows window stops at that include on every case-sensitive build host - re-apply the local patch as vendor/PATCHES.md says, because this is a go mod vendor that undid it")
	}
	if !strings.Contains(text, "\"eventtoken.h\"") {
		t.Errorf("the vendored WebView2.h does not include eventtoken.h at all, so this is not the header the local patch describes: the cross build of the Windows window has nothing to find there")
	}
}

// cgoPkgConfigLine returns the one cgo directive that asks pkg-config for the GTK
// backend's modules.
//
// It is found by its shape and required to be unique: a second directive naming
// pkg-config would be a second patch, and a test that read the first of two would
// pass over the line the linker actually fails on.
func cgoPkgConfigLine(t *testing.T, src string) string {
	t.Helper()
	var found []string
	for _, line := range strings.Split(src, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#cgo") && strings.Contains(line, "pkg-config:") {
			found = append(found, line)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%s carries %d cgo pkg-config directives, and the GTK backend has exactly one: %q",
			filepath.Base(webviewSource), len(found), found)
	}
	return found[0]
}

// The patch is a deviation from what go mod vendor writes, and the only place that
// is said is a hand-written file inside the directory the command regenerates. A
// regeneration deletes it, which this test reports as loudly as the reverted line
// above: the note is what stops the next patch from being applied blind, and what
// says when the whole thing can go.
func TestTheLocalPatchIsDescribedNextToIt(t *testing.T) {
	data, err := os.ReadFile(filepath.FromSlash(webviewPatches))
	if err != nil {
		t.Fatalf("%s: %v - the directory holds a patched dependency, and a go mod vendor deletes this file, so it has to be restored from git together with the patch",
			webviewPatches, err)
	}
	text := string(data)
	for _, c := range []struct {
		want string
		why  string
	}{
		{"github.com/webview/webview_go",
			"the note would not say which of the vendored modules is the one that deviates"},
		{"webkit2gtk-4.1",
			"the note would not name the module the patch asks for, which is the whole content of the patch"},
		{"go mod vendor",
			"nothing would say that regenerating the directory undoes the patch"},
		{"upstream",
			"nothing would say that the patch is meant to be deleted once upstream carries it, which is the only reason it is acceptable to keep"},
	} {
		if !strings.Contains(text, c.want) {
			t.Errorf("%s does not mention %q, so %s", webviewPatches, c.want, c.why)
		}
	}
}

// The app task, wired: a task nobody lists is a task nobody runs, and a build of the
// window that leaves cgo off or the tag out is the browser build under another name -
// it compiles, it runs, and it silently does something other than the file says.
//
// The build itself is not made here: it needs a C toolchain, the WebKitGTK and GTK 3
// development packages and, on Windows, mingw, so a gate that ran it would fail on
// machines with nothing to fix. What is held is what the sources say.
func TestTheAppTaskBuildsThisPlatformWithCgoAndTheWebViewTag(t *testing.T) {
	if _, ok := tasks["app"]; !ok {
		t.Fatal("the task map has no app, so the one build that carries a window cannot be made")
	}
	listed := false
	for _, name := range taskOrder {
		if name == "app" {
			listed = true
		}
	}
	if !listed {
		t.Error("taskOrder does not name app, so the usage listing leaves the build that carries a window out, where nobody looks for it")
	}

	src := readBuildSource(t, "main.go")
	for _, c := range []struct {
		want string
		why  string
	}{
		{"CGO_ENABLED=1",
			"the vendored web view is cgo on every platform it supports, and a build without it is the browser path under a different file name"},
		{"\"-tags\", webviewTag",
			"the tag is what selects internal/platform/window_webview.go, so a build without it carries no window and says nothing"},
	} {
		if !strings.Contains(src, c.want) {
			t.Errorf("the app task does not contain %s, so %s", c.want, c.why)
		}
	}
}
