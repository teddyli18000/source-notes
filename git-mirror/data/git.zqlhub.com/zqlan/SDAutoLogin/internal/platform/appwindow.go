package platform

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"sdautologin/internal/i18n"
	"sdautologin/internal/logging"
)

// WindowMode says how the settings page ended up being shown.
type WindowMode int

const (
	// WindowNone means nothing was opened: neither a window of its own nor the
	// default browser would start.
	WindowNone WindowMode = iota
	// WindowOwn means a browser of the Chromium family was started with --app,
	// so the page is in a window with none of the browser chrome around it.
	WindowOwn
	// WindowTab means the page is a tab in whatever the system opens for a URL,
	// since no browser that can open a window of its own was there, or the one
	// that was there would not start.
	WindowTab
	// WindowEmbedded means the page is in a window this program drew itself,
	// with the platform web view behind it. No browser has to be installed. Only
	// a build carrying the webview tag can reach this.
	WindowEmbedded
)

// embeddedOpener is set by a build that carries a web view, through the webview
// build tag. It is nil in every other build, and that nil is what keeps the
// program free of cgo by default: CGO_ENABLED=0 cross compilation for three
// Windows architectures and MIPS depends on this file staying pure Go.
var embeddedOpener func(target string) (WindowMode, error)

// OpenAppWindowMode opens target and says how it ended up being shown. Which
// Chromium family member is installed cannot be known, so the usual ones are
// tried in turn. When none of them is there, or the one that is there will not
// start, the default browser is the fallback and the mode says so: a reader is
// told a window of its own did not happen, rather than left to find out from the
// window that did open.
func OpenAppWindowMode(target string) (WindowMode, error) {
	return openAppWindowMode(
		target,
		embeddedOpener,
		appBrowserCandidates(runtime.GOOS, os.Getenv),
		isFile,
		exec.LookPath,
		startDetached,
		OpenExternal,
	)
}

// openAppWindowMode is OpenAppWindowMode over the machine it is handed, so the three
// things a reader can be looking at can be read back without a window or a browser
// being involved: the page in a window of this program's own, the browser it fell
// back to, and the line that says why it fell back.
//
// opener is nil in a build carrying no web view, which is the ordinary build: the
// browser path is then the whole of it.
func openAppWindowMode(
	target string,
	opener func(string) (WindowMode, error),
	candidates []string,
	isFile func(string) bool,
	lookPath func(string) (string, error),
	start func(name string, args ...string) error,
	external func(string) error,
) (WindowMode, error) {
	// A build with a web view asks it first, since that needs nothing installed
	// on the machine. Falling back to a browser is not a failure: it is the only
	// way this program showed the page before there was a web view in it.
	if opener != nil {
		mode, err := opener(target)
		if err == nil {
			return mode, nil
		}
		if errors.Is(err, errNoWebView2) {
			// A machine that is merely missing its web view is not a machine
			// with a fault: the page opens in a browser, exactly as it did
			// before this program could draw a window at all. So the reader is
			// told that one fact, in their own language, instead of the fault
			// line below - and the browser that opens next is the answer to it.
			noteNoWebView2()
		} else {
			// The same row of the wording table the tray's click path uses: it is the
			// same event - the window this program draws itself did not open - and a
			// reader whose --app run fell back to a browser is told it in the interface
			// language, with the program's own words for the fault in it.
			logging.Log.Warn("%s", i18n.Lf("window.openFailed", err))
		}
	}
	return openAppWindow(target, candidates, isFile, lookPath, start, external)
}

// startDetached starts name with args and collects it when it ends. The browser
// outlives this program, but something still has to collect it: an uncollected
// child stays a zombie for as long as the tray runs, and this can happen more
// than once.
func startDetached(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// openAppWindow is OpenAppWindowMode over the machine it is handed, so the three
// outcomes can be told apart without a browser being installed.
func openAppWindow(
	target string,
	candidates []string,
	isFile func(string) bool,
	lookPath func(string) (string, error),
	start func(name string, args ...string) error,
	external func(string) error,
) (WindowMode, error) {
	browser := findAppBrowser(candidates, isFile, lookPath)
	if browser == "" {
		// A warning and not a note: the window the reader was promised did not
		// happen, and only the log can say why.
		logging.Log.Warn("no browser that can open a window of its own was found on this machine, so the settings page is a tab in the default browser, where it works as well; Chrome, Edge, Chromium or Brave opens it in a window of its own")
		if err := external(target); err != nil {
			return WindowNone, err
		}
		return WindowTab, nil
	}

	name, args := appWindowCommand(runtime.GOOS, browser, target)
	if err := start(name, args...); err != nil {
		logging.Log.Warn("starting %s: %v, so the settings page is a tab in the default browser, where it works as well", browser, err)
		if err := external(target); err != nil {
			return WindowNone, err
		}
		return WindowTab, nil
	}
	logging.Log.Info("settings page opened in %s, in a window of its own", browser)
	return WindowOwn, nil
}

// darwinLauncher is the program macOS starts a bundle with. It is named by its
// path rather than left to PATH, since it is the one helper here that is always
// in the same place and a name would let a directory earlier on PATH decide
// which program runs.
const darwinLauncher = "/usr/bin/open"

// appWindowCommand is how a browser is asked for a window of its own. macOS
// cannot start a browser bundle with that flag directly, so the launcher is
// asked to start the bundle and to pass the flag on to it.
func appWindowCommand(goos, browser, target string) (string, []string) {
	if goos == "darwin" {
		return darwinLauncher, []string{"-na", browser, "--args", "--app=" + target}
	}
	return browser, []string{"--app=" + target}
}

// appBrowserCandidates lists the browsers that can open a window of their own,
// most preferred first. A candidate is an absolute path on the systems that
// install into a known place, or a bare name to be looked up on PATH.
func appBrowserCandidates(goos string, getenv func(string) string) []string {
	switch goos {
	case "windows":
		var bases []string
		for _, name := range []string{"ProgramFiles", "ProgramFiles(x86)", "LOCALAPPDATA"} {
			if base := getenv(name); base != "" {
				bases = append(bases, base)
			}
		}
		// Chrome first, then Edge, which ships with every Windows that has
		// not been stripped of it.
		var out []string
		for _, rel := range []string{
			filepath.Join("Google", "Chrome", "Application", "chrome.exe"),
			filepath.Join("Microsoft", "Edge", "Application", "msedge.exe"),
		} {
			for _, base := range bases {
				out = append(out, filepath.Join(base, rel))
			}
		}
		return out
	case "darwin":
		return []string{
			"/Applications/Google Chrome.app",
			"/Applications/Microsoft Edge.app",
			"/Applications/Chromium.app",
			"/Applications/Brave Browser.app",
		}
	default:
		// The names the distributions put on PATH, in the order to try them.
		// A name that is missing is skipped.
		return []string{
			"google-chrome",
			"google-chrome-stable",
			"chromium",
			"chromium-browser",
			"microsoft-edge",
			"microsoft-edge-stable",
			"brave-browser",
		}
	}
}

// findAppBrowser returns the first candidate that is there: an absolute path is
// looked for on the file system, anything else on PATH. An empty result means
// none of them is installed.
func findAppBrowser(candidates []string, isFile func(string) bool, lookPath func(string) (string, error)) string {
	for _, candidate := range candidates {
		if filepath.IsAbs(candidate) {
			if isFile(candidate) {
				return candidate
			}
			continue
		}
		if found, err := lookPath(candidate); err == nil {
			return found
		}
	}
	return ""
}

// isFile reports whether path names a file that is there.
func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
