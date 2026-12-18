//go:build webview

package platform

import (
	"errors"
	"runtime"

	"sdautologin/internal/i18n"
	"sdautologin/internal/logging"

	webview "github.com/webview/webview_go"
)

func init() { embeddedOpener = openEmbeddedWindow }

// embeddedAvailable reports whether this build carries a window this program draws
// itself. It does: the webview tag is what links the platform web view in, and the
// answer is a property of the build rather than of the machine, which is why it is
// written here and not probed at run time.
func embeddedAvailable() bool { return true }

// openEmbeddedWindow shows target in a window of this program's own, drawn by the
// platform web view: WebView2 on Windows, WKWebView on macOS, WebKitGTK on Linux.
// Nothing this program depends on outside itself has to be installed for the page
// to appear - except on Windows, where WebView2 is an installation of its own and a
// machine can be healthy without one. That case is asked about before a window is
// created, and it is answered rather than left to the web view: a window over a
// runtime that is not there is a window that never finishes opening.
//
// The window pumps a message loop of its own on a thread of its own: on Windows
// and macOS the tray already owns the main thread's loop, and a second UI thread
// is what lets both exist. Run() does not return until the window is closed, so it
// takes that thread for good and the caller is told as soon as the window exists.
func openEmbeddedWindow(target string) (WindowMode, error) {
	// The two machines a window cannot appear on are answered before one is asked
	// for: Windows without its WebView2 runtime, and a machine with no display
	// server. Both are ordinary machines, and the answer is the browser rather than
	// a window that goes nowhere.
	if blocked := ownWindowBlockedNow(); blocked != ownWindowFine {
		return WindowNone, blocked.err()
	}
	ready := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		w := webview.New(false)
		if w == nil {
			// The web view answered with no window and the runtime was found, so
			// this is a fault and not an ordinary machine: it is said as one, in
			// the program's own words, and the browser path follows either way.
			ready <- errors.New("the platform web view could not be created")
			return
		}
		defer w.Destroy()
		w.SetTitle(i18n.L("dlg.title"))
		w.SetSize(920, 720, webview.HintNone)
		w.Navigate(target)
		ready <- nil
		w.Run()
	}()
	if err := <-ready; err != nil {
		return WindowNone, err
	}
	logging.Log.Info("the settings page is in a window this program draws itself, with no browser involved")
	return WindowEmbedded, nil
}
