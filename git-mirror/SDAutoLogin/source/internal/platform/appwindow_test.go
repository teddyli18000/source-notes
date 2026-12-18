package platform

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"sdautologin/internal/i18n"
)

func TestAppWindowCommandAsksTheBrowserForAWindowOfItsOwn(t *testing.T) {
	const target = "http://127.0.0.1:8088/?token=tok"

	cases := []struct {
		goos     string
		browser  string
		wantName string
		wantArgs []string
	}{
		{
			"windows",
			`C:\Program Files\Google\Chrome\Application\chrome.exe`,
			`C:\Program Files\Google\Chrome\Application\chrome.exe`,
			[]string{"--app=" + target},
		},
		{
			"linux",
			"/usr/bin/chromium",
			"/usr/bin/chromium",
			[]string{"--app=" + target},
		},
		{
			// macOS starts the bundle through the launcher and passes the flag
			// on, bringing up the same kind of window.
			"darwin",
			"/Applications/Google Chrome.app",
			// The launcher by its path: a bare name is one a directory earlier
			// on PATH could answer with a program of its own.
			"/usr/bin/open",
			[]string{"-na", "/Applications/Google Chrome.app", "--args", "--app=" + target},
		},
	}

	for _, c := range cases {
		name, args := appWindowCommand(c.goos, c.browser, target)
		if name != c.wantName {
			t.Errorf("%s: command = %q, want %q", c.goos, name, c.wantName)
		}
		if !slices.Equal(args, c.wantArgs) {
			t.Errorf("%s: arguments = %q, want %q", c.goos, args, c.wantArgs)
		}
	}
}

func TestFindAppBrowserTakesTheFirstOneThatIsThere(t *testing.T) {
	// The path has to be absolute for the system the tests run on, since that
	// decides whether a candidate is looked for on the file system or on PATH.
	installed := filepath.Join(t.TempDir(), "chrome")
	candidates := []string{installed, "chromium", "microsoft-edge"}

	isFile := func(present ...string) func(string) bool {
		return func(path string) bool { return slices.Contains(present, path) }
	}
	onPath := func(present ...string) func(string) (string, error) {
		return func(name string) (string, error) {
			if slices.Contains(present, name) {
				return "/usr/bin/" + name, nil
			}
			return "", errors.New("not found")
		}
	}

	cases := []struct {
		what string
		file func(string) bool
		path func(string) (string, error)
		want string
	}{
		{"none of them is installed", isFile(), onPath(), ""},
		{"the first one is installed", isFile(installed), onPath(), installed},
		{"only the second one is installed", isFile(), onPath("chromium"), "/usr/bin/chromium"},
		{"only the last one is installed", isFile(), onPath("microsoft-edge"), "/usr/bin/microsoft-edge"},
		{
			// The candidate list decides, whatever order they turn up in.
			"several are installed",
			isFile(installed),
			onPath("chromium", "microsoft-edge"),
			installed,
		},
		{
			"a path is not looked for on PATH",
			isFile(),
			onPath(installed),
			"",
		},
	}

	for _, c := range cases {
		if got := findAppBrowser(candidates, c.file, c.path); got != c.want {
			t.Errorf("%s: findAppBrowser = %q, want %q", c.what, got, c.want)
		}
	}
}

func TestAppBrowserCandidatesFollowTheSystem(t *testing.T) {
	chromeRel := filepath.Join("Google", "Chrome", "Application", "chrome.exe")
	edgeRel := filepath.Join("Microsoft", "Edge", "Application", "msedge.exe")
	programFiles := `C:\Program Files`
	programFilesX86 := `C:\Program Files (x86)`

	env := func(name string) string {
		switch name {
		case "ProgramFiles":
			return programFiles
		case "ProgramFiles(x86)":
			return programFilesX86
		}
		return ""
	}

	windows := appBrowserCandidates("windows", env)
	want := []string{
		filepath.Join(programFiles, chromeRel),
		filepath.Join(programFilesX86, chromeRel),
		filepath.Join(programFiles, edgeRel),
		filepath.Join(programFilesX86, edgeRel),
	}
	if !slices.Equal(windows, want) {
		t.Errorf("windows candidates = %q, want %q", windows, want)
	}

	// Without the environment there is no directory to look in, so no path is
	// built out of empty parts.
	if got := appBrowserCandidates("windows", func(string) string { return "" }); len(got) != 0 {
		t.Errorf("windows candidates without an environment = %q, want none", got)
	}

	darwin := appBrowserCandidates("darwin", env)
	for _, want := range []string{"/Applications/Google Chrome.app", "/Applications/Microsoft Edge.app"} {
		if !slices.Contains(darwin, want) {
			t.Errorf("darwin candidates = %q, want %q among them", darwin, want)
		}
	}
	for _, c := range darwin {
		if filepath.Ext(c) != ".app" {
			t.Errorf("darwin candidate %q is not an application bundle", c)
		}
	}

	linux := appBrowserCandidates("linux", env)
	for _, want := range []string{"google-chrome", "chromium", "microsoft-edge"} {
		if !slices.Contains(linux, want) {
			t.Errorf("linux candidates = %q, want %q among them", linux, want)
		}
	}
	// These are looked up on PATH, so a path here would be skipped by the file
	// system branch of findAppBrowser and quietly never found.
	for _, c := range linux {
		if filepath.IsAbs(c) {
			t.Errorf("linux candidate %q is a path, want a name to look up on PATH", c)
		}
	}
}

// A browser of the Chromium family that is there is started with --app, and that
// is the one outcome that is a window of its own.
func TestOpenAppWindowModeOpensAWindowOfItsOwn(t *testing.T) {
	const target = "http://127.0.0.1:8088/?token=tok"
	browser := filepath.Join(t.TempDir(), "chrome")
	var started []string

	mode, err := openAppWindow(target,
		[]string{browser},
		func(path string) bool { return path == browser },
		func(string) (string, error) { return "", errors.New("not found") },
		func(name string, args ...string) error {
			started = append(append(started, name), args...)
			return nil
		},
		func(string) error {
			t.Error("the default browser was opened although the window opened")
			return nil
		},
	)
	if err != nil {
		t.Fatalf("openAppWindow: %v", err)
	}
	if mode != WindowOwn {
		t.Errorf("mode = %d, want WindowOwn", mode)
	}
	// The command itself is pinned to the system in
	// TestAppWindowCommandAsksTheBrowserForAWindowOfItsOwn; what this test is
	// about is that the browser that was found is the one that was started, and
	// that it was asked for the window of its own.
	name, args := appWindowCommand(runtime.GOOS, browser, target)
	if want := append([]string{name}, args...); !slices.Equal(started, want) {
		t.Errorf("started %q, want %q", started, want)
	}
}

// No browser of the Chromium family is the machine nobody installed Chrome on.
// The page still opens, and the mode says it is a tab rather than a window, which
// is what the reader is told.
func TestOpenAppWindowModeFallsBackToATabWithoutAWindowBrowser(t *testing.T) {
	const target = "http://127.0.0.1:8088/"
	var opened []string

	mode, err := openAppWindow(target,
		[]string{"google-chrome", "chromium", "microsoft-edge"},
		func(string) bool { return false },
		func(string) (string, error) { return "", errors.New("not found") },
		func(string, ...string) error {
			t.Error("a browser was started although none was found")
			return nil
		},
		func(got string) error {
			opened = append(opened, got)
			return nil
		},
	)
	if err != nil {
		t.Fatalf("openAppWindow: %v", err)
	}
	if mode != WindowTab {
		t.Errorf("mode = %d, want WindowTab", mode)
	}
	if !slices.Equal(opened, []string{target}) {
		t.Errorf("the default browser was handed %q, want %q", opened, target)
	}
}

// A browser that is there but will not start is the other way to a tab: the page
// is still shown, and the mode still says which one it got.
func TestOpenAppWindowModeFallsBackToATabWhenTheBrowserWillNotStart(t *testing.T) {
	const target = "http://127.0.0.1:8088/"
	browser := "/usr/bin/chromium"
	var opened []string

	mode, err := openAppWindow(target,
		[]string{browser},
		func(path string) bool { return path == browser },
		func(string) (string, error) { return "", errors.New("not found") },
		func(string, ...string) error { return errors.New("permission denied") },
		func(got string) error {
			opened = append(opened, got)
			return nil
		},
	)
	if err != nil {
		t.Fatalf("openAppWindow: %v", err)
	}
	if mode != WindowTab {
		t.Errorf("mode = %d, want WindowTab", mode)
	}
	if !slices.Equal(opened, []string{target}) {
		t.Errorf("the default browser was handed %q, want %q", opened, target)
	}
}

// Nothing opened is the third outcome, and the error the caller is given is the
// one the default browser failed with: it is the only thing left to report.
func TestOpenAppWindowModeOpensNothingWhenTheDefaultBrowserFails(t *testing.T) {
	failure := errors.New("no program opens a URL on this machine")

	mode, err := openAppWindow("http://127.0.0.1:8088/",
		[]string{"chromium"},
		func(string) bool { return false },
		func(string) (string, error) { return "", errors.New("not found") },
		func(string, ...string) error {
			t.Error("a browser was started although none was found")
			return nil
		},
		func(string) error { return failure },
	)
	if !errors.Is(err, failure) {
		t.Fatalf("err = %v, want %v", err, failure)
	}
	if mode != WindowNone {
		t.Errorf("mode = %d, want WindowNone", mode)
	}
}

// The machine the Windows build was written for: one with no WebView2 runtime on it.
// That is not a fault - a machine that never installed the runtime is a machine every
// other program works on - so what is pinned here is both halves of the answer: the
// page goes to the browser, and the one line a reader gets says which installation is
// missing rather than that something went wrong.
//
// The line is read back from stderr, which is where the log writes as well
// (internal/logging), in both languages: the wording is a row of the table, not a
// string in the code, and a machine set to Chinese has to be told this in Chinese.
func TestAMachineWithNoWebView2IsToldWhyAndGetsTheBrowser(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.LangAuto) })

	const target = "http://127.0.0.1:8088/?token=tok"
	said := map[i18n.Lang]string{}

	for _, lang := range []i18n.Lang{i18n.LangZH, i18n.LangEN} {
		i18n.SetLang(lang)

		var opened string
		var mode WindowMode
		var err error
		console := captureStderr(t, func() {
			mode, err = openAppWindowMode(target,
				// The build that carries a web view, on the machine that has none.
				func(string) (WindowMode, error) { return WindowNone, errNoWebView2 },
				// No browser that opens a window of its own, so the fallback is the
				// default browser - the same path as before there was a window.
				nil,
				func(string) bool { return false },
				func(string) (string, error) { return "", errors.New("not found") },
				func(string, ...string) error {
					t.Error("a browser was started although none was found")
					return nil
				},
				func(url string) error { opened = url; return nil },
			)
		})

		if err != nil {
			t.Fatalf("%s: the browser path failed: %v", lang, err)
		}
		if mode != WindowTab {
			t.Errorf("%s: mode = %d, want WindowTab: the page has to land in the browser", lang, mode)
		}
		if opened != target {
			t.Errorf("%s: the browser was asked for %q, want %q", lang, opened, target)
		}

		want := i18n.L("window.noWebView2")
		if !strings.Contains(console, want) {
			t.Errorf("%s: the console does not carry the line that says why: %q", lang, console)
		}
		if strings.Contains(console, "window.noWebView2") {
			t.Errorf("%s: the reader was given the key instead of the wording: %q", lang, console)
		}
		said[lang] = console
	}

	if said[i18n.LangZH] == said[i18n.LangEN] {
		t.Errorf("both languages print the same console text, so the line is not translated")
	}
}

// The other half of the same question: a window that failed for a reason that is not
// the missing runtime keeps the fault line. A machine with a broken web view is not a
// machine to tell "install WebView2" - it has one.
func TestAWindowThatFailedForAnotherReasonKeepsTheFaultLine(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.LangAuto) })
	i18n.SetLang(i18n.LangEN)

	failure := errors.New("the window could not be created")
	var mode WindowMode
	var err error
	console := captureStderr(t, func() {
		mode, err = openAppWindowMode("http://127.0.0.1:8088/",
			func(string) (WindowMode, error) { return WindowNone, failure },
			nil,
			func(string) bool { return false },
			func(string) (string, error) { return "", errors.New("not found") },
			func(string, ...string) error { return nil },
			func(string) error { return nil },
		)
	})
	if err != nil {
		t.Fatalf("the browser path failed: %v", err)
	}
	if mode != WindowTab {
		t.Errorf("mode = %d, want WindowTab: the page still has to land in the browser", mode)
	}
	if strings.Contains(console, i18n.L("window.noWebView2")) {
		t.Errorf("a window that failed for another reason is reported as a missing WebView2: %q", console)
	}
	if !strings.Contains(console, "could not be opened") {
		t.Errorf("the fault line is gone from the console: %q", console)
	}
}

// captureStderr runs f with the process's stderr sent into a pipe and returns what it
// wrote. It is how a line is read back the way a reader sees it: everything this
// program logs goes there as well as to the log file, which is why one line is the
// whole of what a console shows and a log keeps.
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
