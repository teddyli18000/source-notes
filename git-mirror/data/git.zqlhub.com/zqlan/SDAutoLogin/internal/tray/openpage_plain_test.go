//go:build !webview

package tray

import (
	"strings"
	"testing"

	"sdautologin/internal/platform"
)

// TestABuildWithoutAWebViewKeepsTheBrowserForAClick reads the click path of the
// build this test is compiled into, with the question the tray really asks:
// platform.OwnWindowPreferred, which answers for the build tag and for the machine.
//
// The ordinary build carries no window, so a click shows the page in the browser
// exactly as it did before there was one - and the build that carries a window is
// the other half of this pair, in openpage_webview_test.go.
func TestABuildWithoutAWebViewKeepsTheBrowserForAClick(t *testing.T) {
	if platform.OwnWindowPreferred() {
		t.Fatal("a build without the webview tag would ask for a window it does not carry")
	}

	stub := &stubPages{}
	if _, mode, err := openSettingsPage(false, stub.realPreference(stub.openers())); err != nil {
		t.Fatalf("openSettingsPage: %v", err)
	} else if mode != platform.WindowNone {
		t.Errorf("mode = %d, want WindowNone", mode)
	}
	if got := strings.Join(stub.calls, ","); got != "browser" {
		t.Errorf("a click on this build took %q, want the default browser", got)
	}
}
