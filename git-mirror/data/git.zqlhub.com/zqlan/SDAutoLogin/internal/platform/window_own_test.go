package platform

import (
	"errors"
	"strings"
	"testing"

	"sdautologin/internal/i18n"
)

// The environment of the machines below, as os.Getenv would report it. Each one is
// a whole environment: what a function here does not name is empty, which is what a
// machine with no display looks like from inside the program.
func envOf(pairs map[string]string) func(string) string {
	return func(name string) string { return pairs[name] }
}

var (
	// desktopEnv is a session with an X display: what the tray of a Linux desktop
	// runs in.
	desktopEnv = envOf(map[string]string{"DISPLAY": ":0"})
	// waylandEnv is the same desktop under Wayland, where there is no DISPLAY at all.
	waylandEnv = envOf(map[string]string{"WAYLAND_DISPLAY": "wayland-0"})
	// headlessEnv is a server or a container: no X, no Wayland.
	headlessEnv = envOf(map[string]string{})
)

// TestAMachineThatCannotShowAWindowIsFoundBeforeOneIsAskedFor is the rule a tray
// click depends on: a window nothing can put on a screen is not a page a reader can
// read, so the machine is asked about before the window is, and a machine that
// cannot show one answers the same way as a build that has none - with a browser.
func TestAMachineThatCannotShowAWindowIsFoundBeforeOneIsAskedFor(t *testing.T) {
	cases := []struct {
		what    string
		goos    string
		getenv  func(string) string
		missing bool
		want    ownWindowBlock
	}{
		{"a Linux desktop with X", "linux", desktopEnv, false, ownWindowFine},
		{"a Linux desktop with Wayland", "linux", waylandEnv, false, ownWindowFine},
		{"a Linux with neither, which is a server or a container", "linux", headlessEnv, false, ownWindowNoDisplay},
		{"a Windows with its WebView2 runtime", "windows", headlessEnv, false, ownWindowFine},
		{"a Windows without one", "windows", desktopEnv, true, ownWindowNoWebView2},
		{"a Mac, where the window server comes with the system", "darwin", headlessEnv, false, ownWindowFine},
		// Windows is asked about its registry and not about its environment: a
		// Windows whose environment names no DISPLAY is every Windows there is, and
		// calling all of them headless is how the window would never be drawn there.
		{"a Windows whose environment names no display", "windows", envOf(nil), false, ownWindowFine},
		// The other way round: the WebView2 answer cannot decide a Linux machine,
		// which links its web view and has no runtime to install.
		{"a Linux with the Windows answer", "linux", desktopEnv, true, ownWindowFine},
	}

	for _, c := range cases {
		if got := ownWindowBlockedOn(c.goos, c.getenv, c.missing); got != c.want {
			t.Errorf("%s: blocked = %d, want %d", c.what, got, c.want)
		}
	}
}

// TestAWindowThatCannotBeShownSaysWhyInOneLine is the other half: the reason is the
// line a reader gets on stderr and in the log, so it has to be a sentence in the
// reader's own language rather than a value of the program's own, while the error
// the caller has to be able to tell apart stays English.
//
// Both reasons are one row of the wording table each, and this test reads the row
// back rather than comparing against a string of its own: the wording can move, and
// what may not move is that the line the reader gets is the table's row for the
// reason, in both languages, and not the key.
func TestAWindowThatCannotBeShownSaysWhyInOneLine(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.LangAuto) })

	// Nothing in the way: no line and no error, which is what makes the error usable
	// as a guard.
	if line := ownWindowFine.line(); line != "" {
		t.Errorf("a machine that can show the window is given the line %q", line)
	}
	if err := ownWindowFine.err(); err != nil {
		t.Errorf("a machine that can show the window is answered with %v", err)
	}

	reasons := []struct {
		what  string
		block ownWindowBlock
		key   string
		err   error
	}{
		{"a machine with no display", ownWindowNoDisplay, "window.noDisplay", errNoDisplay},
		{"a Windows without its WebView2 runtime", ownWindowNoWebView2, "window.noWebView2", errNoWebView2},
	}
	for _, r := range reasons {
		if !errors.Is(r.block.err(), r.err) {
			t.Errorf("%s: answered with %v, want %v", r.what, r.block.err(), r.err)
		}
		said := map[i18n.Lang]string{}
		for _, lang := range []i18n.Lang{i18n.LangZH, i18n.LangEN} {
			i18n.SetLang(lang)
			want := i18n.L(r.key)
			got := r.block.line()
			if got != want {
				t.Errorf("%s, %s: the line is %q, want the wording table's %q", r.what, lang, got, want)
			}
			if strings.Contains(got, r.key) {
				t.Errorf("%s, %s: the reader is given the key instead of the wording: %q", r.what, lang, got)
			}
			if strings.TrimSpace(got) == "" {
				t.Errorf("%s, %s: the reader is told nothing", r.what, lang)
			}
			said[lang] = got
		}
		if said[i18n.LangZH] == said[i18n.LangEN] {
			t.Errorf("%s: both languages give the same line (%q), so one of them is not translated", r.what, said[i18n.LangEN])
		}
	}

	// A machine with no display names both variables in both languages, since setting
	// one of the two is what a reader would have to do.
	for _, lang := range []i18n.Lang{i18n.LangZH, i18n.LangEN} {
		i18n.SetLang(lang)
		for _, name := range []string{"DISPLAY", "WAYLAND_DISPLAY"} {
			if line := ownWindowNoDisplay.line(); !strings.Contains(line, name) {
				t.Errorf("%s: the line for a machine with no display does not name %s: %q", lang, name, line)
			}
		}
	}

	// The English row of the no-display line is the sentence the opener's own error
	// carries: one fact, said once. It is written twice - once for the reader, once for
	// the chain of blame a caller compares against - and this holds the two together so
	// a log that shows both lines shows one reason rather than two.
	_, en, ok := i18n.Both("window.noDisplay")
	if !ok {
		t.Fatal("the wording table holds no window.noDisplay")
	}
	if en != errNoDisplay.Error() {
		t.Errorf("the table says %q and errNoDisplay says %q: the same fact, written twice and drifting", en, errNoDisplay.Error())
	}
}
