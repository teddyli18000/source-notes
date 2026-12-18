package tray

import (
	"sdautologin/internal/i18n"
	"sdautologin/internal/logging"
	"sdautologin/internal/platform"
)

// This file decides which way a click on the tray icon shows the settings page, for
// both trays: the Windows one in tray_windows.go and the Linux / macOS one in
// tray_unix.go. It carries no build constraint for two reasons: the decision is the
// same on both, and a file that is not tied to a platform or to a window is one a
// test can read back on the machine the CI job runs on.

// pageOpeners are the three ways the settings page can be shown, so which one a
// click takes can be read back without a browser, a window or a server being
// involved.
type pageOpeners struct {
	// ownWindow draws the page in a window of this program's own. Only a build
	// carrying the webview tag has one, and only a machine with a web view to draw
	// with can show it.
	ownWindow func() (string, platform.WindowMode, error)
	// appWindow is a browser window with none of the browser around it: what --app
	// asks for, which is a request of its own and is answered as it always was.
	appWindow func() (string, platform.WindowMode, error)
	// browser is the default browser, a tab in it, which is where a click sent the
	// page before this program could draw a window.
	browser func() (string, error)
	// ownWindowPreferred answers whether a click should ask for the window of this
	// program's own. It is a field rather than a call because that answer depends on
	// the build tag and on the machine, and a click path has to be readable without
	// either: see platform.OwnWindowPreferred for the real one.
	ownWindowPreferred func() bool
}

// openSettingsPage shows the settings page the way a click asks for it, and answers
// the address, where the page ended up, and what went wrong.
//
// A click asks for the window this program draws itself when this build has one and
// the machine can show it, and for the browser otherwise: the browser is the page
// the reader got before there was a window to draw, so falling back to it is not a
// failure, it is the ordinary path of every build that carries no window. appWindow
// is --app, which is a request for a window and keeps the meaning it always had -
// see the first branch below.
func openSettingsPage(appWindow bool, o pageOpeners) (string, platform.WindowMode, error) {
	if appWindow {
		// --app was asked for by name, so it goes the way it always did:
		// platform.OpenAppWindowMode tries the window this program draws itself
		// first and then a browser that can open a window of its own. Nothing about
		// that path changed here.
		return o.appWindow()
	}
	if !o.ownWindowPreferred() {
		// The plain browser, which is where every build before this one sent the
		// page. Whichever reason kept the window from happening, the log already
		// holds it - see platform.OwnWindowPreferred - and a reader who clicked
		// wants the page, not the explanation.
		url, err := o.browser()
		return url, platform.WindowNone, err
	}
	url, mode, err := o.ownWindow()
	if err == nil {
		return url, mode, nil
	}
	// The window this program draws itself did not open, so the page goes where it
	// went before there was one. The mode is WindowNone and not WindowTab: nobody
	// asked for a window, so a reader is not told about the one they are not
	// getting - the log is where the fault belongs, and it already has it.
	//
	// The line is a row of the wording table, in the interface language, because it
	// reaches stderr as well as the log and the reader whose click opened a browser is
	// the one being told which window did not happen. The program's own words for the
	// fault go into it unchanged, so nothing about the reason is lost in translating
	// the frame around it.
	logging.Log.Warn("%s", i18n.Lf("window.openFailed", err))
	browserURL, browserErr := o.browser()
	return browserURL, platform.WindowNone, browserErr
}
