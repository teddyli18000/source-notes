// The webview half of the gate: that it is wired, that it says what it could not
// cover, and that the answer a machine gives is the same answer twice.

package main

import (
	"bytes"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

// The step has to be called from the gate and its verdict has to be printed, or the
// whole file is a function nobody runs - the failure mode wiring_test.go exists for.
//
// It is read as source, not run: running it here would spend the seconds the gate
// spends and would still not say whether the gate calls it.
func TestTheQuietGateRunsTheWebviewTaggedTestsAndSaysWhatItSkipped(t *testing.T) {
	src := readBuildSource(t, "main.go")
	for _, c := range []struct {
		want string
		why  string
	}{
		{"report.webviewTests(root)",
			"the tests behind the webview tag would not be run by the gate at all, which is the gap this step exists to close"},
		{"report.summary(os.Stdout)",
			"a run that skipped a step would end green with nothing on screen saying what it did not cover"},
	} {
		if !strings.Contains(src, c.want) {
			t.Errorf("the gate does not contain %s, so %s", c.want, c.why)
		}
	}

	// And what the step runs: cgo on, the tag, and the two packages that hold files
	// behind it. A step that ran ./... with cgo off would be the gate it replaces.
	step := readBuildSource(t, "webviewgate.go")
	for _, c := range []struct {
		want string
		why  string
	}{
		{"CGO_ENABLED=1", "the window is cgo, so a run without it does not compile the files the tag selects"},
		{"\"-tags\", webviewTag", "the tag is what selects them, so a run without it compiles and tests the plain half a second time"},
	} {
		if !strings.Contains(step, c.want) {
			t.Errorf("the webview step does not contain %s, so %s", c.want, c.why)
		}
	}
	if want := []string{"./internal/tray/", "./internal/platform/"}; !reflect.DeepEqual(webviewTestPkgs, want) {
		t.Errorf("the step tests %q, and the two packages with files behind the tag are %q", webviewTestPkgs, want)
	}
}

// A machine without the development packages has to be told what to install, in the
// words of a package name: "pkg-config cannot find webkit2gtk-4.1" is a sentence a
// reader has to translate before they can act on it.
//
// The machine is made to look like one without them by pointing pkg-config's search
// path at an empty directory, which is what a machine with no GTK 3 or WebKitGTK
// development package looks like to it.
func TestAMachineWithoutTheDevelopmentPackagesIsToldWhatToInstall(t *testing.T) {
	if _, err := exec.LookPath("pkg-config"); err != nil {
		t.Skip("pkg-config is not installed here, so this machine cannot be made to look like one without the modules")
	}
	t.Setenv("PKG_CONFIG_LIBDIR", t.TempDir())

	why := webviewTestSkips()
	if len(why) == 0 {
		t.Fatal("a pkg-config search path with nothing in it was answered as a machine that can run the webview tests")
	}
	joined := strings.Join(why, " | ")
	for _, want := range []string{"gtk+-3.0", "webkit2gtk-4.1", "libgtk-3-dev", "libwebkit2gtk-4.1-dev", "vendor/PATCHES.md"} {
		if !strings.Contains(joined, want) {
			t.Errorf("the reason a machine cannot run the step does not mention %q, so a reader has to work out what to install: %q",
				want, joined)
		}
	}
}

// A skip that is only counted, or only printed, is a skip somebody misses. Both
// happen: the line where it happens, and the count at the end.
func TestASkipIsSaidWhereItHappensAndCountedAtTheEnd(t *testing.T) {
	var said bytes.Buffer
	report := &gateReport{out: &said}
	report.skip("the webview-tagged tests", []string{"no pkg-config"})

	if got := said.String(); !strings.Contains(got, "skip:") ||
		!strings.Contains(got, "the webview-tagged tests") || !strings.Contains(got, "no pkg-config") {
		t.Errorf("the skip line is %q, and it has to say what was skipped and why", got)
	}

	var summary bytes.Buffer
	report.summary(&summary)
	for _, want := range []string{"1 step(s) skipped", "the webview-tagged tests"} {
		if !strings.Contains(summary.String(), want) {
			t.Errorf("the summary is %q, and it has to count what the run did not cover (%q is not in it)", summary.String(), want)
		}
	}

	// And a run that skipped nothing says that too: a count a reader has to ask for is
	// a count they do not read, and "0" is the answer that makes the nonzero one mean
	// something.
	var quiet bytes.Buffer
	(&gateReport{}).summary(&quiet)
	if !strings.Contains(quiet.String(), "0 step(s) skipped") {
		t.Errorf("a run that covered everything ends with %q, and it has to say nothing was skipped", quiet.String())
	}
}

// The answer has to be a fact about the machine and not about the moment: a gate that
// skipped must not become a gate that failed, or one that ran, on the next run of the
// same checkout. Two questions in a row stand in for two runs here, since every input
// is the environment and nothing in this file reads a clock, a load average or the
// tree.
func TestTheSameMachineGivesTheSameAnswerTwice(t *testing.T) {
	first, second := webviewTestSkips(), webviewTestSkips()
	if !reflect.DeepEqual(first, second) {
		t.Errorf("the machine answered %q and then %q, so the gate's verdict depends on when it ran rather than on the machine", first, second)
	}
}
