//go:build webview

package tray

import (
	"runtime"
	"strings"
	"testing"

	"sdautologin/internal/platform"
)

// TestABuildWithAWebViewOpensItsOwnWindowForAClick reads the click path of the build
// this test is compiled into, with the question the tray really asks:
// platform.OwnWindowPreferred. That answer is the build's and the machine's, so the
// machine is given what the build needs to be able to draw its window.
//
// It fails if embeddedAvailable in internal/platform is changed to false, since the
// click would then open a browser in a build that carries a window.
func TestABuildWithAWebViewOpensItsOwnWindowForAClick(t *testing.T) {
	if runtime.GOOS == "windows" {
		// Whether this machine has a WebView2 runtime is a property of the machine and
		// not of the build, so the Windows answer is pinned in internal/platform, where
		// it is asked of the registry the web view reads.
		t.Skip("a Windows build answers about the machine's WebView2, which this test cannot promise")
	}
	if runtime.GOOS == "linux" {
		// The display a drawable window needs. The machine that compiles and tests this
		// build is a CI job with no session of its own, and the question is about the
		// build, not about that machine's screen.
		t.Setenv("DISPLAY", ":0")
		t.Setenv("WAYLAND_DISPLAY", "")
	}
	if !platform.OwnWindowPreferred() {
		t.Fatal("a build carrying the webview tag would open a browser although the machine can show its window")
	}

	stub := &stubPages{prefer: false} // its own answer is not used: the real one is
	_, mode, err := openSettingsPage(false, stub.realPreference(stub.openers()))
	if err != nil {
		t.Fatalf("openSettingsPage: %v", err)
	}
	if got := strings.Join(stub.calls, ","); got != "ownWindow" {
		t.Errorf("a click on this build took %q, want the window this program draws itself", got)
	}
	if mode != platform.WindowEmbedded {
		t.Errorf("mode = %d, want WindowEmbedded", mode)
	}
}

// TestAWebViewBuildOnAMachineWithNoDisplayFallsBackToTheBrowser is the branch the task
// requires to be reachable: the build has the window, the machine cannot show it, and
// the page goes to the browser with one line that says why.
//
// Linux only: taking the display away is a change to the environment, and no other
// system this build is made for names its display there.
func TestAWebViewBuildOnAMachineWithNoDisplayFallsBackToTheBrowser(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only a Linux machine has its display named in the environment, which is what this takes away")
	}
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")

	stub := &stubPages{}
	var mode platform.WindowMode
	var err error
	console := captureStderr(t, func() {
		_, mode, err = openSettingsPage(false, stub.realPreference(stub.openers()))
	})
	if err != nil {
		t.Fatalf("openSettingsPage: %v", err)
	}
	if got := strings.Join(stub.calls, ","); got != "browser" {
		t.Errorf("a click with nowhere to draw took %q, want the default browser", got)
	}
	if mode != platform.WindowNone {
		t.Errorf("mode = %d, want WindowNone", mode)
	}
	// The line that says why, so a reader whose click opened a browser is not left to
	// work out which window did not happen.
	for _, want := range []string{"DISPLAY", "WAYLAND_DISPLAY"} {
		if !strings.Contains(console, want) {
			t.Errorf("the console does not name %s as why the window did not happen: %q", want, console)
		}
	}
}
