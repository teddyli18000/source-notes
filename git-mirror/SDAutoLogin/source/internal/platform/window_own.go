package platform

import (
	"errors"
	"os"
	"runtime"

	"sdautologin/internal/i18n"
	"sdautologin/internal/logging"
)

// This file is the half of "the page is in a window of this program's own" that a
// tray click asks about: whether a click should ask for that window at all, and,
// when it should not, the one line that says why. It carries no build constraint,
// unlike the two files that answer embeddedAvailable, so the rule can be tested on
// every machine - including the one that cross compiles the Windows build and never
// runs it.

// ownWindowBlock is why a window of this program's own cannot be shown on a machine.
type ownWindowBlock int

const (
	// ownWindowFine is a machine a window can be drawn on.
	ownWindowFine ownWindowBlock = iota
	// ownWindowNoDisplay is a machine with no display server for the window to
	// appear on: a Linux with neither an X nor a Wayland session, which is a server
	// or a container. The tray cannot be on such a machine either, but a program is
	// not started only by a desktop, and a window nothing can show is not a page the
	// reader can read.
	ownWindowNoDisplay
	// ownWindowNoWebView2 is a Windows without the runtime its web view needs:
	// WebView2 is an installation of its own, so a machine every other program works
	// on can have none of it.
	ownWindowNoWebView2
)

// ownWindowBlockedOn says whether the machine described by the three facts can show
// a window this program draws itself. It is over facts rather than over the machine
// it runs on, so every one of them can be read back in a test: the system whose
// window is missing, the environment that says whether there is a display, and the
// answer the registry gives on Windows.
func ownWindowBlockedOn(goos string, getenv func(string) string, webView2Missing bool) ownWindowBlock {
	switch goos {
	case "windows":
		if webView2Missing {
			return ownWindowNoWebView2
		}
	case "linux":
		// Either display server is enough: WebKitGTK draws on X11 and on Wayland,
		// and which one the session uses is the session's business.
		if getenv("DISPLAY") == "" && getenv("WAYLAND_DISPLAY") == "" {
			return ownWindowNoDisplay
		}
	}
	// macOS always has the window server, since a Mac without a session cannot run
	// the tray either: there is no answer to ask for, so nothing is claimed about it
	// here. The window is still asked for, and a machine that says no says so
	// through the error the window itself returns.
	return ownWindowFine
}

// ownWindowBlockedNow asks the machine this program is running on.
func ownWindowBlockedNow() ownWindowBlock {
	return ownWindowBlockedOn(runtime.GOOS, os.Getenv, webView2RuntimeMissing())
}

// errNoDisplay is what a window of this program's own answers on a machine with no
// display server. It is a value of its own so the caller can tell it from a window
// that failed for another reason, the same way errNoWebView2 is.
var errNoDisplay = errors.New("there is no display to draw a window on: neither DISPLAY nor WAYLAND_DISPLAY is set")

// errNoOwnWindow is what a build that carries no window of its own answers when one
// is asked for. It is a fault of the calling code and not of the machine: a build
// without the webview tag has no window to open, and asking it for one means the
// caller did not ask embeddedAvailable first.
var errNoOwnWindow = errors.New("this build carries no window of its own")

// err is what the window of this program's own answers for this reason: nil when
// there is nothing in the way, which is what makes it usable as a guard.
func (b ownWindowBlock) err() error {
	switch b {
	case ownWindowNoDisplay:
		return errNoDisplay
	case ownWindowNoWebView2:
		return errNoWebView2
	}
	return nil
}

// line is the one line a reader gets when a window of this program's own did not
// happen for this reason, and "" when none of them is in the way.
//
// Both reasons are rows of the wording table, in both languages: the line reaches the
// reader on stderr as well as in the log, and the reader is the one who has to be told
// why the page went to a browser instead. What stays English is the error the opener
// answers with (errNoDisplay, errNoWebView2): that is the program's own chain of blame
// and not a sentence for a reader. The two rows and the two errors say one fact each,
// and a test holds the English row of each to its error.
func (b ownWindowBlock) line() string {
	switch b {
	case ownWindowNoDisplay:
		return i18n.L("window.noDisplay")
	case ownWindowNoWebView2:
		return i18n.L("window.noWebView2")
	}
	return ""
}

// ownWindowPreferred answers both halves of what a tray click asks: whether the
// settings page should be shown in a window this program draws itself, and, when it
// should not, the line for the log that says why.
//
// A build that carries no such window answers no with no line at all. That is the
// ordinary build, and it behaves exactly as it did before there was a window to
// draw: a click opens the browser, which is not something a reader needs told.
func ownWindowPreferred(goos string, getenv func(string) string, webView2Missing bool) (bool, string) {
	if !embeddedAvailable() {
		return false, ""
	}
	if blocked := ownWindowBlockedOn(goos, getenv, webView2Missing); blocked != ownWindowFine {
		return false, blocked.line()
	}
	return true, ""
}

// OwnWindowPreferred reports whether a click on the tray icon should show the
// settings page in a window this program draws itself, and, when the machine cannot
// show one, says why in the log.
//
// The build decides the first half rather than a probe at run time: a build carrying
// the webview tag is one where the window exists, and one without it is the build
// that stays free of cgo. The machine decides the second half, because a window that
// cannot appear is a page the reader never sees, and a browser tab is the page they
// were going to get anyway.
func OwnWindowPreferred() bool {
	prefer, why := ownWindowPreferred(runtime.GOOS, os.Getenv, webView2RuntimeMissing())
	if why != "" {
		logging.Log.Warn("%s", why)
	}
	return prefer
}

// OpenOwnWindowMode shows target in a window this program draws itself, and says
// that it is there. It is what a click on the tray icon asks for in a build that has
// one; a build that has not is told so rather than given a browser under another
// name, since which way the page is shown is the caller's to decide, and the caller
// is the one that can tell the reader.
func OpenOwnWindowMode(target string) (WindowMode, error) {
	if embeddedOpener == nil {
		return WindowNone, errNoOwnWindow
	}
	return embeddedOpener(target)
}
