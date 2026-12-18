package platform

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"sdautologin/internal/i18n"
)

// webViewHeader is the vendored header both this program's check and the web view's
// own are read from: whatever it says a runtime looks like is what "this machine has
// no WebView2" has to mean here.
const webViewHeader = "../../vendor/github.com/webview/webview_go/libs/webview/include/webview.h"

// The shapes a machine's registry takes, and what each one is. The first two are
// runtimes this program can start; the rest are the ones that must not be mistaken
// for one, because a window created over a folder that holds no runtime never
// finishes opening and the program never comes back from it.
func TestTheRuntimeFolderIsReadTheWayTheWebViewReadsIt(t *testing.T) {
	cases := []struct {
		what        string
		runtimeRoot string
		want        bool
	}{
		{"a runtime of this year", `C:\Program Files (x86)\Microsoft\EdgeWebView\Application\120.0.2210.91`, true},
		{"the oldest API version the web view was built against", `C:\Program Files (x86)\Microsoft\EdgeWebView\Application\1.0.1150.38`, true},
		{"one build older than that, which it will not use", `C:\Program Files (x86)\Microsoft\EdgeWebView\Application\1.0.1149.0`, false},
		{"a folder that is not named after a version at all", `C:\Program Files (x86)\Microsoft\EdgeWebView\Application\EBWebView`, false},
		{"a version with too few components to compare", `C:\EdgeWebView\120.0`, false},
		{"a version whose build component is not a number", `C:\EdgeWebView\120.0.x.91`, false},
		{"a key left behind by a runtime that was uninstalled", "", false},
		{"a folder path, which is not a runtime", `C:\Program Files\Edge`, false},
	}

	for _, c := range cases {
		if got := webView2RuntimeFolderUsable(c.runtimeRoot); got != c.want {
			t.Errorf("%s: usable = %v, want %v: %q", c.what, got, c.want, c.runtimeRoot)
		}
	}
}

// The file the web view loads out of a runtime's folder, for the instruction sets a
// release is built for. The folder inside a runtime is named after the instruction
// set and not after GOARCH, which is what this pins: a path assembled from GOARCH
// would be a stat against a file that is never there, so every Windows machine would
// be told it has no WebView2.
func TestTheLoaderPathNamesTheFolderOfTheInstructionSet(t *testing.T) {
	const root = `C:\Program Files (x86)\Microsoft\EdgeWebView\Application\120.0.2210.91`

	cases := []struct {
		goarch string
		want   string
	}{
		{"amd64", root + `\EBWebView\x64\EmbeddedBrowserWebView.dll`},
		{"386", root + `\EBWebView\x86\EmbeddedBrowserWebView.dll`},
		{"arm64", root + `\EBWebView\arm64\EmbeddedBrowserWebView.dll`},
	}
	for _, c := range cases {
		if got := webView2LoaderPath(root, c.goarch); got != c.want {
			t.Errorf("%s: path = %q, want %q", c.goarch, got, c.want)
		}
	}

	// An architecture the web view has no folder for is not answered with a guess:
	// the empty result is what the caller reads as "cannot be asked here".
	for _, goarch := range []string{"mips", "riscv64", ""} {
		if got := webView2LoaderPath(root, goarch); got != "" {
			t.Errorf("%s: path = %q, want no path at all", goarch, got)
		}
	}

	// A folder written with the trailing separator is the same folder: a doubled
	// separator would name a file that is not there, and every machine would be
	// called one without a runtime.
	if got, want := webView2LoaderPath(root+`\`, "amd64"), webView2LoaderPath(root, "amd64"); got != want {
		t.Errorf("with a trailing separator the path is %q, and without one it is %q", got, want)
	}
	// No folder at all is not a path to something.
	if got := webView2LoaderPath("", "amd64"); got != "" {
		t.Errorf("an empty folder gives the path %q, and there is nothing to stat there", got)
	}
}

// The registry this program asks is the registry the vendored web view asks. The
// two are the same key, the same value and the same version rule written twice - once
// in C++ this tree does not own and once in webview2.go - so a dependency that moves
// to another key, or bumps the API version it was built against, would otherwise turn
// every Windows machine into "no WebView2" and still pass every test that runs here.
//
// The header is read as text: it is the file the build compiles, and a copy of it
// anywhere else would be a copy that could be wrong.
func TestTheRegistryAndTheVersionAreTheOnesTheVendoredWebViewAsks(t *testing.T) {
	src := readWebViewHeader(t)

	subKey := headerString(t, src, `client_state_reg_sub_key\s*=\s*\n?\s*L"([^"]*)"`)
	guid := headerString(t, src, `stable_release_guid\s*=\s*\n?\s*L"([^"]*)"`)
	// A header literal is C++: its backslashes are escaped, and the key this program
	// opens is the path itself.
	wantKey := unescapeHeader(subKey) + unescapeHeader(guid)
	if webView2ClientStateKey != wantKey {
		t.Errorf("this program asks for %q and the vendored web view asks for %q: one of the two moved",
			webView2ClientStateKey, wantKey)
	}

	value := headerString(t, src, `query_string\(L"([A-Za-z0-9_]+)"\)`)
	if value != webView2RuntimeValue {
		t.Errorf("this program reads the value %q and the vendored web view reads %q",
			webView2RuntimeValue, value)
	}

	wantBuild := headerInteger(t, src, `api_version\s*=\s*(\d+)\s*;`)
	if wantBuild != webView2MinimalAPIBuild {
		t.Errorf("this program wants a runtime of build %d and the vendored web view wants %d: the header moved and this rule did not",
			webView2MinimalAPIBuild, wantBuild)
	}
}

// The folder names inside a runtime come from the same header: they are what the
// path above is assembled from, and the test above would pass with a version of this
// program that looked for its loader under a folder no runtime has.
func TestTheFoldersInsideARuntimeComeFromTheHeader(t *testing.T) {
	src := readWebViewHeader(t)

	archFolders := map[string]string{
		"amd64": "x64",
		"386":   "x86",
		"arm64": "arm64",
	}
	for goarch, folder := range archFolders {
		if got, ok := webView2RuntimeArch(goarch); !ok || got != folder {
			t.Errorf("%s is looked for under %q, and a runtime's folder is %q", goarch, got, folder)
		}
		if !strings.Contains(src, `dll_path += L"`+folder+`";`) {
			t.Errorf("the header builds no folder called %q, and this program looks for its loader there", folder)
		}
	}

	if !strings.Contains(src, `dll_path += L"EBWebView\\";`) {
		t.Error("the header no longer puts the loader under EBWebView, and this program's path still does")
	}
	if !strings.Contains(src, `dll_path += L"\\EmbeddedBrowserWebView.dll";`) {
		t.Error("the header no longer names EmbeddedBrowserWebView.dll, and this program's path still does")
	}
}

// readWebViewHeader is the vendored header, read from the source tree the tests run
// in.
func readWebViewHeader(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(webViewHeader)
	if err != nil {
		t.Fatalf("%s: %v", webViewHeader, err)
	}
	return string(data)
}

// headerString is the first group of a pattern that the header has to hold exactly
// once: a fact the header says twice is a fact this program's copy could be matched
// against the wrong one of.
func headerString(t *testing.T, src, pattern string) string {
	t.Helper()
	re := regexp.MustCompile(pattern)
	found := re.FindAllStringSubmatch(src, -1)
	if len(found) != 1 {
		t.Fatalf("the header holds %d matches of %s, and it says it once", len(found), pattern)
	}
	return found[0][1]
}

// headerInteger is headerString for a number.
func headerInteger(t *testing.T, src, pattern string) int {
	t.Helper()
	text := headerString(t, src, pattern)
	n, err := strconv.Atoi(text)
	if err != nil {
		t.Fatalf("the header's %s is not a number: %q", pattern, text)
	}
	return n
}

// unescapeHeader turns a C++ string literal into the text it spells.
func unescapeHeader(literal string) string {
	return strings.ReplaceAll(literal, `\\`, `\`)
}

// The wording is one line in the table, in both languages, and it is not the key: a
// machine that is told why it got a browser has to be able to read it.
func TestTheWordingForAMachineWithoutWebView2IsASentenceInBothLanguages(t *testing.T) {
	zh, en, ok := i18n.Both("window.noWebView2")
	if !ok {
		t.Fatal("the table holds no window.noWebView2, so the line a machine without WebView2 needs reaches the reader as its key")
	}
	for lang, line := range map[string]string{"zh": zh, "en": en} {
		if strings.TrimSpace(line) == "" {
			t.Errorf("%s: the wording is empty, so the reader is told nothing", lang)
		}
		if strings.Contains(line, "window.noWebView2") {
			t.Errorf("%s: the wording is the key: %q", lang, line)
		}
		if !strings.Contains(line, "WebView2") {
			t.Errorf("%s: the wording does not name WebView2, which is the thing that is missing: %q", lang, line)
		}
	}
	if zh == en {
		t.Errorf("the two languages read the same line, so one of them is not translated: %q", en)
	}
}
