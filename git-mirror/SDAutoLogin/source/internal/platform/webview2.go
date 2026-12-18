package platform

import (
	"errors"
	"strconv"
	"strings"

	"sdautologin/internal/i18n"
	"sdautologin/internal/logging"
)

// This file is the machine-facing half of "the page is in a window of this
// program's own": what a build with a web view asks about the machine before it
// tries, and what it says when the answer is no.
//
// It carries no build constraint, unlike the code that uses it, and that is
// deliberate: WebView2 is a runtime Windows installs separately, the build that
// links it is made by a cross compiler, and a rule written into a windows-only file
// is a rule no test on the machine that makes that build can reach. Nothing here
// touches a platform API - the registry is read next door, in webview2_windows.go -
// so the rule itself is testable wherever Go runs.

// errNoWebView2 is what a build with a web view returns when this machine has no
// WebView2 runtime to draw with. It is a value of its own rather than a sentence,
// for two reasons: the sentence belongs to the wording table, which is what makes it
// the same sentence in both languages; and the caller has to tell this case from a
// window that failed for another reason. The first is ordinary on a healthy machine
// and is answered with a browser, the second is a fault.
var errNoWebView2 = errors.New("this machine has no usable WebView2 runtime")

// noteNoWebView2 says why the window of this program's own did not happen, in the
// reader's language, in the log and on the console.
//
// One call does both. Every line this program logs reaches stderr as well as the log
// file (internal/logging), so a reader who started the program from a terminal sees
// it without opening the log, and a reader who was clicking in the tray finds it in
// logs/app.log afterwards. It is a warning and not an error: the page opens either
// way, in a browser.
func noteNoWebView2() {
	logging.Log.Warn("%s", i18n.L("window.noWebView2"))
}

// Where an installed WebView2 runtime records itself. The key and the value are not
// this program's invention: they are the ones the vendored web view reads (its
// mswebview2::find_installed_client), and a test holds this file's copy to that
// header. A dependency that starts looking somewhere else then fails the gate,
// instead of quietly turning every machine into "no WebView2".
const (
	// webView2ClientStateKey is the per-runtime key, read through the 32 bit view of
	// the registry on a 64 bit system, whose GUID is the stable release channel's.
	webView2ClientStateKey = `SOFTWARE\Microsoft\EdgeUpdate\ClientState\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
	// webView2RuntimeValue is the folder the runtime was installed into. Its last
	// path component is the version the web view compares against its own, so this
	// value is where the version the web view acts on actually lives.
	webView2RuntimeValue = "EBWebView"
	// webView2MinimalAPIBuild is the third component of the oldest runtime version the
	// web view will use. It is the API version the vendored header was built against,
	// which is the number it compares with; a test holds the two to each other.
	webView2MinimalAPIBuild = 1150
)

// webView2RuntimeFolderUsable reports whether the folder an installed runtime left
// in the registry is one this program can start.
//
// It is the check the vendored web view makes, in this program's words: a runtime's
// folder is named after the runtime's own version, and a runtime older than the API
// the web view was built against is not one it will use. A folder that is not named
// after a version at all is not a runtime either - an uninstalled one leaves its key
// behind, and that leftover is what this answers false for.
func webView2RuntimeFolderUsable(runtimeRoot string) bool {
	build, ok := webView2BuildNumber(lastPathComponent(runtimeRoot))
	return ok && build >= webView2MinimalAPIBuild
}

// lastPathComponent is the last component of a Windows path, the way the vendored
// header takes it: everything after the last backslash.
func lastPathComponent(path string) string {
	if i := strings.LastIndexByte(path, '\\'); i >= 0 {
		return path[i+1:]
	}
	return path
}

// webView2BuildNumber is the third component of a version, which is the one the web
// view compares: "120.0.2210.91" is build 2210. A string that is not a version at
// all answers with ok false, which is the answer the header reaches as well - it
// reads an unparsable component as zero.
func webView2BuildNumber(version string) (int, bool) {
	parts := strings.Split(version, ".")
	if len(parts) < 3 {
		return 0, false
	}
	build, err := strconv.Atoi(parts[2])
	if err != nil || build < 0 {
		return 0, false
	}
	return build, true
}

// webView2LoaderPath is the file inside an installed runtime's folder that the
// vendored web view loads, for this program's instruction set. The folder inside a
// runtime is named after the instruction set rather than after GOARCH, and an empty
// result means this program was built for one the web view does not support.
//
// The path is checked on the file system as well as in the registry because the two
// can disagree, and disagreeing is worse than a browser: a window created over a
// runtime folder that is no longer there never finishes opening, and a program
// waiting for that window never comes back.
func webView2LoaderPath(runtimeRoot, goarch string) string {
	arch, ok := webView2RuntimeArch(goarch)
	if !ok || runtimeRoot == "" {
		return ""
	}
	// The separator is added only when the folder does not already end with one,
	// which is what the header does: a registry value ending in a backslash names the
	// same folder, and a doubled separator names a file that is not there - so this
	// program would call a working runtime missing.
	separator := ""
	if !strings.HasSuffix(runtimeRoot, `\`) {
		separator = `\`
	}
	return runtimeRoot + separator + `EBWebView\` + arch + `\EmbeddedBrowserWebView.dll`
}

// webView2RuntimeArch is the folder name of one instruction set inside a runtime's
// folder.
func webView2RuntimeArch(goarch string) (string, bool) {
	switch goarch {
	case "amd64":
		return "x64", true
	case "386":
		return "x86", true
	case "arm64":
		return "arm64", true
	}
	return "", false
}
