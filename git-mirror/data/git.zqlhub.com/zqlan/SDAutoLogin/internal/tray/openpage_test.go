package tray

import (
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"sdautologin/internal/i18n"
	"sdautologin/internal/platform"
)

// stubPages is the three ways the settings page can be shown, with a recorder on
// each, so which one a click takes can be read back without a window, a browser or a
// server being involved.
type stubPages struct {
	// calls are the openers that were used, in the order they were used.
	calls []string
	// ownErr is what the window this program draws itself answers: an ordinary
	// window unless a test gives it a fault to answer with.
	ownErr error
	// prefer is this stub's answer to whether a window is wanted, and asked counts
	// the asking, so a test can tell a click from an explicit request.
	prefer bool
	asked  int
}

func (s *stubPages) openers() pageOpeners {
	const target = "http://127.0.0.1:8088/?token=tok"
	return pageOpeners{
		ownWindow: func() (string, platform.WindowMode, error) {
			s.calls = append(s.calls, "ownWindow")
			if s.ownErr != nil {
				return target, platform.WindowNone, s.ownErr
			}
			return target, platform.WindowEmbedded, nil
		},
		appWindow: func() (string, platform.WindowMode, error) {
			s.calls = append(s.calls, "appWindow")
			return target, platform.WindowOwn, nil
		},
		browser: func() (string, error) {
			s.calls = append(s.calls, "browser")
			return target, nil
		},
		ownWindowPreferred: func() bool {
			s.asked++
			return s.prefer
		},
	}
}

// realPreference puts the question the tray really asks back into a set of stub
// openers: platform.OwnWindowPreferred, which the build tag and this machine answer.
// It is how a test reads the click path of the build it is compiled into, with the
// window and the browser still stubbed out.
func (s *stubPages) realPreference(o pageOpeners) pageOpeners {
	o.ownWindowPreferred = platform.OwnWindowPreferred
	return o
}

// TestAClickShowsThePageInTheWindowThisProgramDraws is the behaviour this task is
// about: a click on the icon opens the window, and nothing else is started.
func TestAClickShowsThePageInTheWindowThisProgramDraws(t *testing.T) {
	stub := &stubPages{prefer: true}

	url, mode, err := openSettingsPage(false, stub.openers())
	if err != nil {
		t.Fatalf("openSettingsPage: %v", err)
	}
	if got := strings.Join(stub.calls, ","); got != "ownWindow" {
		t.Errorf("a click took %q, want the window this program draws itself", got)
	}
	if mode != platform.WindowEmbedded {
		t.Errorf("mode = %d, want WindowEmbedded", mode)
	}
	if url == "" {
		t.Error("no address came back, so the caller cannot report a failure")
	}
	if stub.asked != 1 {
		t.Errorf("the click asked whether a window is wanted %d times, want once", stub.asked)
	}
}

// TestAClickWithNoWindowToDrawShowsThePageInTheBrowser is the other half, and the
// branch a build without the webview tag takes on every click: the page opens in the
// default browser, and no window is even asked for.
func TestAClickWithNoWindowToDrawShowsThePageInTheBrowser(t *testing.T) {
	stub := &stubPages{prefer: false}

	if _, mode, err := openSettingsPage(false, stub.openers()); err != nil {
		t.Fatalf("openSettingsPage: %v", err)
	} else if mode != platform.WindowNone {
		t.Errorf("mode = %d, want WindowNone: nobody asked for a window", mode)
	}
	if got := strings.Join(stub.calls, ","); got != "browser" {
		t.Errorf("a click took %q, want the default browser", got)
	}
}

// TestAWindowThatWillNotOpenStillShowsThePageInTheBrowser covers the fault: the
// window this program draws itself is asked for and does not come back. The page is
// still shown, and the log is what says which window did not happen - in the
// interface language, since the same line is what reaches stderr, and with the
// program's own words for the fault kept inside it.
func TestAWindowThatWillNotOpenStillShowsThePageInTheBrowser(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.LangAuto) })

	failure := errors.New("the platform web view could not be created")
	said := map[i18n.Lang]string{}
	for _, lang := range []i18n.Lang{i18n.LangZH, i18n.LangEN} {
		i18n.SetLang(lang)
		stub := &stubPages{prefer: true, ownErr: failure}

		var mode platform.WindowMode
		var err error
		console := captureStderr(t, func() {
			_, mode, err = openSettingsPage(false, stub.openers())
		})
		if err != nil {
			t.Fatalf("%s: openSettingsPage: %v", lang, err)
		}
		if got := strings.Join(stub.calls, ","); got != "ownWindow,browser" {
			t.Errorf("%s: a click took %q, want the window and then the browser", lang, got)
		}
		if mode != platform.WindowNone {
			t.Errorf("%s: mode = %d, want WindowNone: nobody asked for a window and no window opened", lang, mode)
		}
		want := i18n.Lf("window.openFailed", failure)
		if !strings.Contains(console, want) {
			t.Errorf("%s: the console does not carry the line %q: %q", lang, want, console)
		}
		if !strings.Contains(console, failure.Error()) {
			t.Errorf("%s: the line dropped the program's own words for the fault (%q): %q", lang, failure, console)
		}
		if strings.Contains(console, "window.openFailed") {
			t.Errorf("%s: the reader is given the key instead of the wording: %q", lang, console)
		}
		said[lang] = want
	}
	if said[i18n.LangZH] == said[i18n.LangEN] {
		t.Errorf("both languages give the same line (%q), so one of them is not translated", said[i18n.LangEN])
	}
}

// TestAppAsksForAWindowOfItsOwnAsItAlwaysDid holds the second promise of the task:
// --app keeps its meaning. It is an explicit request for a window, so the click
// path's own preference is not consulted at all, and the request goes the way it
// went before - platform.OpenAppWindowMode, which tries the window this program
// draws itself and then a browser that can open one.
func TestAppAsksForAWindowOfItsOwnAsItAlwaysDid(t *testing.T) {
	for _, prefer := range []bool{true, false} {
		stub := &stubPages{prefer: prefer}

		_, mode, err := openSettingsPage(true, stub.openers())
		if err != nil {
			t.Fatalf("openSettingsPage(--app): %v", err)
		}
		if got := strings.Join(stub.calls, ","); got != "appWindow" {
			t.Errorf("prefer=%v: --app took %q, want the window it asked for", prefer, got)
		}
		if mode != platform.WindowOwn {
			t.Errorf("prefer=%v: mode = %d, want WindowOwn", prefer, mode)
		}
		if stub.asked != 0 {
			t.Errorf("prefer=%v: --app asked whether a window is wanted, which is not its question", prefer)
		}
	}
}

// captureStderr runs f with the process's stderr sent into a pipe and returns what it
// wrote. Every line this program logs reaches stderr as well as the log file
// (internal/logging), so this is the copy a reader of a terminal sees.
func captureStderr(t *testing.T, f func()) string {
	t.Helper()
	reader, pipe, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	saved := os.Stderr
	os.Stderr = pipe
	f()
	os.Stderr = saved
	if err := pipe.Close(); err != nil {
		t.Fatalf("closing the pipe: %v", err)
	}
	out, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("reading the pipe: %v", err)
	}
	return string(out)
}
