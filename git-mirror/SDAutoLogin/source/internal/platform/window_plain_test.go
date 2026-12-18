//go:build !webview

package platform

import (
	"errors"
	"testing"
)

// TestABuildWithoutAWebViewDrawsNoWindowOfItsOwn is the answer the ordinary build
// gives, and it is the build's and not the machine's: a Linux desktop with a display
// and no webview tag draws nothing, so a click on the tray icon opens the browser
// exactly as it did before this program could draw a window at all.
//
// The last part is the mutation guard: an embeddedAvailable that said true here -
// or one that said false in window_webview.go, which the other half of this pair
// holds - fails this test.
func TestABuildWithoutAWebViewDrawsNoWindowOfItsOwn(t *testing.T) {
	if embeddedAvailable() {
		t.Fatal("a build without the webview tag says it carries a window of its own")
	}

	machines := []struct {
		what    string
		goos    string
		getenv  func(string) string
		missing bool
	}{
		{"a Linux desktop", "linux", desktopEnv, false},
		{"a Windows with its runtime", "windows", desktopEnv, false},
		{"a Mac", "darwin", headlessEnv, false},
	}
	for _, c := range machines {
		prefer, why := ownWindowPreferred(c.goos, c.getenv, c.missing)
		if prefer {
			t.Errorf("%s: a build with no window asks for one", c.what)
		}
		if why != "" {
			// The machine has nothing to explain: there was no window to draw, so the
			// page opens where it always opened, and the log stays as quiet as it was.
			t.Errorf("%s: a build with no window explains itself in the log: %q", c.what, why)
		}
	}

	// The same answer from the function the tray really calls, on this machine.
	if OwnWindowPreferred() {
		t.Error("the tray would ask for a window this build does not carry")
	}

	// And a caller that asks for one anyway is told the build has none, rather than
	// handed a browser under the name of a window.
	if _, err := OpenOwnWindowMode("http://127.0.0.1:8088/"); !errors.Is(err, errNoOwnWindow) {
		t.Errorf("OpenOwnWindowMode = %v, want errNoOwnWindow: this build carries no window", err)
	}
}
