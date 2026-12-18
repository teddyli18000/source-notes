// The half of the tree that only exists behind the webview tag, and the bookkeeping
// that says when the gate could not look at it.
//
// Every step of taskTest before this one compiles with CGO_ENABLED=0 and without
// tags, so the files the tag selects - internal/platform/window_webview.go and the
// test beside it, internal/tray's opener - are never compiled by the gate and never
// run by it. A change that breaks one of them leaves everything the gate looks at
// green, and the fault is found by whoever builds the window next, which on this
// project means a reviewer or a release rather than the change that caused it.
//
// The step cannot be unconditional. It needs cgo, a C compiler, a C++ compiler (the
// web view is C++) and the GTK 3 and WebKitGTK development packages, and a machine
// that builds the router images has no use for any of them. So the machine is asked
// first, and a machine that cannot run the step says so - on stderr where it happens,
// and again in the gate's summary - instead of returning quietly and letting a green
// gate pass for a gate that covered everything.
package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// webviewTestPkgs are the packages that hold files behind the tag. They are named
// rather than reached through ./... because ./... would also run every package that
// has nothing behind the tag a second time, for no answer.
var webviewTestPkgs = []string{"./internal/tray/", "./internal/platform/"}

// pkgConfigInstall names the development package a module of the Linux window comes
// from, as Debian and Ubuntu spell it, so a skip says what to install rather than
// what pkg-config calls the module. The modules are appPkgConfig's, which is what the
// app build asks for - one list, so a machine that can build the window is exactly a
// machine that can test what is behind the tag.
var pkgConfigInstall = map[string]string{
	"gtk+-3.0":       "libgtk-3-dev",
	"webkit2gtk-4.1": "libwebkit2gtk-4.1-dev",
}

// gateReport is what the gate could not run, kept so the run can say it at the end.
type gateReport struct {
	skipped []string
	// out is where a skip is written as it happens; nil means os.Stderr.
	out io.Writer
}

// skip notes a step the gate did not run, with every reason it did not.
//
// It is written twice on purpose: here, so a reader of a log sees it where it
// happened, and in summary, so a green run cannot be mistaken for a run that checked
// everything. A silent skip is the failure this whole file exists to prevent.
func (r *gateReport) skip(step string, why []string) {
	r.skipped = append(r.skipped, step)
	fmt.Fprintf(r.outOrStderr(), "  skip: %s did not run: %s\n", step, strings.Join(why, "; "))
}

func (r *gateReport) outOrStderr() io.Writer {
	if r.out != nil {
		return r.out
	}
	return os.Stderr
}

// summary is the line that says whether this run covered everything. It is printed on
// every run, including the one that skipped nothing: a count a reader has to ask for
// is a count they do not read.
func (r *gateReport) summary(out io.Writer) {
	if len(r.skipped) == 0 {
		fmt.Fprintln(out, "  summary: 0 step(s) skipped")
		return
	}
	fmt.Fprintf(out, "  summary: %d step(s) skipped: %s\n", len(r.skipped), strings.Join(r.skipped, "; "))
}

// webviewTests runs the tests of the packages that have files behind the webview tag,
// or says why this machine cannot.
func (r *gateReport) webviewTests(root string) error {
	const step = "the webview-tagged tests of internal/tray and internal/platform"
	if why := webviewTestSkips(); len(why) > 0 {
		r.skip(step, why)
		return nil
	}
	// -count=1, as every other test run in this gate: an answer out of the cache is
	// not an answer to "what does this code do now".
	//
	// -short, as the other two runs of the gate carry, and for the reason they carry
	// it: internal/platform holds a measurement of thirty seconds that does not depend
	// on the tag, and taskTestLong is where it is wanted. The tests behind the tag do
	// not use testing.Short() at all, so nothing this step is for is lost by it.
	args := append([]string{"test", "-count=1", "-short", "-tags", webviewTag}, webviewTestPkgs...)
	if err := runGo(root, []string{"CGO_ENABLED=1"}, args...); err != nil {
		return fmt.Errorf("%s do not pass: %w", step, err)
	}
	return nil
}

// webviewTestSkips is everything this machine lacks to run the webview-tagged tests,
// in the words of what to install, and empty when it can run them.
//
// Every input is a fact about the machine - a compiler on PATH, what CC and CXX name,
// a pkg-config module - and none of them is a fact about timing, load or the
// checkout. So the same machine answers the same way twice: a gate that skipped does
// not become a gate that failed, or one that ran, on the next run.
func webviewTestSkips() []string {
	var why []string
	if _, err := lookCompiler("CC", "cc", "gcc", "clang"); err != nil {
		why = append(why, "no C compiler: "+err.Error()+
			" - the window is cgo, so it needs one: install gcc (or set CC)")
	}
	if _, err := lookCompiler("CXX", "c++", "g++", "clang++"); err != nil {
		why = append(why, "no C++ compiler: "+err.Error()+
			" - the web view is C++, so it needs one: install g++ (or set CXX)")
	}
	if _, err := exec.LookPath("pkg-config"); err != nil {
		why = append(why, "no pkg-config: "+err.Error()+
			" - install pkg-config (pkgconf on Arch), which is what asks for the two libraries")
		return why
	}
	for _, module := range appPkgConfig {
		if pkgConfigHas(module) {
			continue
		}
		why = append(why, fmt.Sprintf("no %s development package (pkg-config cannot find %q): "+
			"install %s - vendor/PATCHES.md says why the module has this name",
			module, module, pkgConfigInstall[module]))
	}
	return why
}

// lookCompiler finds a compiler: the one env names, or the first of names on PATH.
// The environment wins because that is what cgo does with CC and CXX, and a skip that
// named a compiler the build would not use would be a skip about the wrong machine.
func lookCompiler(env string, names ...string) (string, error) {
	if v := os.Getenv(env); v != "" {
		if path, err := exec.LookPath(v); err == nil {
			return path, nil
		}
		return "", fmt.Errorf("%s is set to %q, which is not on PATH", env, v)
	}
	for _, name := range names {
		if path, err := exec.LookPath(name); err == nil {
			return path, nil
		}
	}
	return "", fmt.Errorf("none of %s is on PATH", strings.Join(names, ", "))
}

// pkgConfigHas is whether pkg-config knows one module. Its own message is kept out of
// the gate's output: the skip line says what is missing in the words of a package
// name, which is what a reader has to act on.
func pkgConfigHas(module string) bool {
	cmd := exec.Command("pkg-config", "--exists", module)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	return cmd.Run() == nil
}
