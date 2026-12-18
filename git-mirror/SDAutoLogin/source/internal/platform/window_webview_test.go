//go:build webview

package platform

import (
	"errors"
	"runtime"
	"strings"
	"testing"

	"sdautologin/internal/i18n"
)

// TestABuildWithAWebViewAsksForItsOwnWindowWhenTheMachineCanShowIt is the other half
// of the pair window_plain_test.go completes: with the webview tag the window is
// there, so a click on the tray icon asks for it - and asks for the browser only on a
// machine that cannot show it, which is what the rest of this test is about.
//
// It fails if embeddedAvailable in window_webview.go is changed to false, which is
// the mutation this pair of tests exists for: the build that carries a window would
// then open a browser for every click and no test would notice.
func TestABuildWithAWebViewAsksForItsOwnWindowWhenTheMachineCanShowIt(t *testing.T) {
	if !embeddedAvailable() {
		t.Fatal("a build carrying the webview tag says it draws no window of its own")
	}

	cases := []struct {
		what     string
		goos     string
		getenv   func(string) string
		missing  bool
		want     bool
		wantLine func() string
	}{
		{"a Linux desktop with X", "linux", desktopEnv, false, true, nil},
		{"a Linux desktop with Wayland", "linux", waylandEnv, false, true, nil},
		{"a Mac", "darwin", headlessEnv, false, true, nil},
		// The two machines the window cannot be drawn on. Each answers with the line
		// the log keeps, which is why the answer is read back here as well.
		{"a Linux with no display", "linux", headlessEnv, false, false, func() string { return i18n.L("window.noDisplay") }},
		{"a Windows without WebView2", "windows", desktopEnv, true, false, func() string { return i18n.L("window.noWebView2") }},
	}

	for _, c := range cases {
		prefer, why := ownWindowPreferred(c.goos, c.getenv, c.missing)
		if prefer != c.want {
			t.Errorf("%s: owns the window = %v, want %v", c.what, prefer, c.want)
		}
		switch {
		case c.wantLine == nil && why != "":
			t.Errorf("%s: the log is given a line although nothing is in the way: %q", c.what, why)
		case c.wantLine != nil && why != c.wantLine():
			t.Errorf("%s: the line is %q, want %q", c.what, why, c.wantLine())
		}
	}
}

// TestAWindowOfItsOwnIsNotAskedForOnAMachineThatCannotShowOne covers the guard inside
// the opener itself. The tray asks before it asks for the window, but --app goes to
// the opener by the same door openAppWindowMode always used, and a window created
// over a machine with no display never appears and never returns.
//
// Linux only: a machine with no display is a fact about the environment there, while
// the Windows answer is the registry's and cannot be taken away from a test.
func TestAWindowOfItsOwnIsNotAskedForOnAMachineThatCannotShowOne(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only a Linux machine has its display named in the environment, which is what this takes away")
	}
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")

	if _, err := OpenOwnWindowMode("http://127.0.0.1:8088/"); !errors.Is(err, errNoDisplay) {
		t.Fatalf("OpenOwnWindowMode = %v, want errNoDisplay: no window was asked for and none can appear", err)
	}

	// And the line that reaches the reader is the same reason, in the language that is
	// set, since a window that did not happen is otherwise something they have to
	// explain to themselves.
	t.Cleanup(func() { i18n.SetLang(i18n.LangAuto) })
	for _, lang := range []i18n.Lang{i18n.LangZH, i18n.LangEN} {
		i18n.SetLang(lang)
		console := captureStderr(t, func() {
			if OwnWindowPreferred() {
				t.Error("a machine with no display is still asked for a window")
			}
		})
		if want := i18n.L("window.noDisplay"); !strings.Contains(console, want) {
			t.Errorf("%s: the console does not carry the line %q: %q", lang, want, console)
		}
	}
}
