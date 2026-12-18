// The two window builds on the release chain.
//
// tools/build/webview_test.go and appwindows_test.go hold the two tasks: a task that
// builds the right thing is worth nothing if the workflow that cuts a release never
// calls it, and F-11 in this repository was exactly that - a check that existed and
// was not wired. So the workflow is read here, the way wiring_test.go reads it:
// comments are not code, and a line that only mentions a command is not a step that
// runs one.
//
// Four things are held: the two tasks run, what they need is installed before they
// run, the tests the tag selects run before the builds, and the two files are attached
// to the release from the place they are built in.
//
// The attaching is the one a change is most likely to get wrong, because dist/packages
// looks like the obvious place to put a file a release carries - and a file there that
// the signed list does not name makes verify refuse the directory, which is the fault
// F-11 was fixed with. The order of the tagged tests and the builds is the cheapest of
// the four to lose and the slowest to notice: a package that stops compiling with the
// webview tag is found here rather than after two cgo builds, fifteen packages and a
// signature, and nothing else in the tree compiles that tag at all.

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// workflowStep is one step of the workflow: the name it is given, where it starts,
// and the lines of the script it runs.
//
// A script line is a whole command: a line continued with a backslash is joined with
// the line after it, so an apt-get install written over three lines is one string
// here. Comments are dropped - a line whose first non-space character is a "#", which
// is how this workflow writes them - so a guard cannot be satisfied by prose that
// names the command it looks for.
type workflowStep struct {
	// name is the step's own name, line where "- name:" is written.
	name string
	line int
	// job is the job the step belongs to, read from the two-space key above it: a
	// step outside the job that installed its dependencies is a step that fails on a
	// machine rather than on the code, and the ordering checks below are only worth
	// something within one job.
	job    string
	script []string
}

// workflowSteps reads the workflow into the steps it is made of.
func workflowSteps(t *testing.T) []workflowStep {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(testRoot(t), ".gitea", "workflows", "ci.yml"))
	if err != nil {
		t.Fatalf("the workflow: %v", err)
	}

	var steps []workflowStep
	// job is the job the lines are in. A job is a key at two spaces of indentation -
	// the keys inside it are at four or more, and the ones beside "jobs:" are at none
	// - which is the shape this workflow is written in and the only shape read here.
	job := ""
	// open is the indentation of the "run: |" whose script is being read, or -1 when
	// no block is open: a line outside one is a key of the step, not a command.
	open := -1
	var block []string
	flush := func() {
		if len(steps) > 0 && len(block) > 0 {
			steps[len(steps)-1].script = append(steps[len(steps)-1].script, joinContinuations(block)...)
		}
		block = nil
	}

	for i, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimRight(raw, " \t\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if open >= 0 {
			if indent > open {
				if !strings.HasPrefix(trimmed, "#") {
					block = append(block, trimmed)
				}
				continue
			}
			flush()
			open = -1
		}
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		if indent == 2 {
			if name, ok := strings.CutSuffix(trimmed, ":"); ok && name != "" && !strings.ContainsAny(name, " \t") {
				job = name
				continue
			}
		}
		if name, ok := strings.CutPrefix(trimmed, "- name:"); ok {
			steps = append(steps, workflowStep{name: strings.TrimSpace(name), line: i + 1, job: job})
			continue
		}
		value, ok := strings.CutPrefix(trimmed, "run:")
		if !ok || len(steps) == 0 {
			continue
		}
		value = strings.TrimSpace(value)
		if strings.HasPrefix(value, "|") || strings.HasPrefix(value, ">") {
			open = indent
			continue
		}
		if value != "" {
			steps[len(steps)-1].script = append(steps[len(steps)-1].script, value)
		}
	}
	flush()
	if len(steps) == 0 {
		t.Fatal("the workflow yielded no step, so this file read nothing")
	}
	return steps
}

// joinContinuations turns the lines of a script block into whole commands: a line
// that ends with a backslash is joined with the line after it, which is how the
// apt-get install of this workflow is written.
func joinContinuations(lines []string) []string {
	var out []string
	var current string
	for _, line := range lines {
		if strings.HasSuffix(line, "\\") {
			current += strings.TrimSuffix(line, "\\") + " "
			continue
		}
		out = append(out, strings.TrimSpace(current+line))
		current = ""
	}
	if current != "" {
		out = append(out, strings.TrimSpace(current))
	}
	return out
}

// stepRunning returns the first step whose script runs command as a command of its
// own, and whether it found one. The reading is wiring_test.go's: the value of a line
// has to be the command, so "echo go run ./tools/build app" runs something else.
func stepRunning(steps []workflowStep, command string) (workflowStep, bool) {
	for _, st := range steps {
		for _, line := range st.script {
			if runsTheCommand(line, command) {
				return st, true
			}
		}
	}
	return workflowStep{}, false
}

// lastInstallBefore returns the last apt-get install that runs before line, with the
// step it is in and the command as one string: an install written over three lines is
// one argument of one command, and a guard that read the first line alone would miss
// the package named on the third.
func lastInstallBefore(steps []workflowStep, line int) (workflowStep, string, bool) {
	var step workflowStep
	command := ""
	for _, st := range steps {
		if st.line > line {
			continue
		}
		for _, l := range st.script {
			if strings.HasPrefix(l, "apt-get install") {
				step, command = st, l
			}
		}
	}
	return step, command, command != ""
}

// stepRunningTaggedTests returns the step that runs the tests the webview tag selects,
// with the line it was found on.
//
// The reading is looser than runsTheCommand because the command is written with an
// environment prefix - "CGO_ENABLED=1 go test -tags webview ..." - which is a command
// with an assignment in front of it, not something runsTheCommand takes. What is held
// is everything that matters: the tag, both packages, and cgo on.
func stepRunningTaggedTests(steps []workflowStep) (workflowStep, string, bool) {
	for _, st := range steps {
		for _, l := range st.script {
			if !strings.HasPrefix(l, "CGO_ENABLED=1 ") || !strings.Contains(l, "go test") {
				continue
			}
			if !strings.Contains(l, "-tags webview") {
				continue
			}
			if strings.Contains(l, "./internal/tray/") && strings.Contains(l, "./internal/platform/") {
				return st, l, true
			}
		}
	}
	return workflowStep{}, "", false
}

// The two tasks have to run, in one step, before anything is packed: a release that
// cannot make one of the two window builds has to stop before the packages are
// signed, not after.
func TestTheWorkflowBuildsBothWindowBuilds(t *testing.T) {
	steps := workflowSteps(t)

	app, ok := stepRunning(steps, "go run ./tools/build app")
	if !ok {
		t.Fatal("no step runs \"go run ./tools/build app\", so the Linux window is not part of a release")
	}
	windows, ok := stepRunning(steps, "go run ./tools/build app-windows")
	if !ok {
		t.Fatal("no step runs \"go run ./tools/build app-windows\", so the Windows window is not part of a release")
	}
	if app.line != windows.line {
		t.Errorf("the two window builds are made by two steps (%d and %d), and one of them can then be built without the other: they are released together",
			app.line, windows.line)
	}

	packed, ok := stepRunning(steps, "go run ./tools/build packages")
	if !ok {
		t.Fatal("no step runs \"go run ./tools/build packages\": this test cannot say whether the window builds come before the packages")
	}
	if app.line > packed.line {
		t.Errorf("the window builds are made in the step at line %d, after the packages are packed at line %d: a release that cannot make one of them would be signed first and fail after",
			app.line, packed.line)
	}
}

// The two builds need what the image does not carry: the development packages of
// WebKitGTK 4.1 and GTK 3, and the mingw cross compiler for the Windows one. An
// install that loses one of them turns the step into a cgo error nobody can read,
// which is why the names are read here rather than left to the day it happens.
func TestTheWorkflowInstallsWhatTheTwoWindowBuildsNeed(t *testing.T) {
	steps := workflowSteps(t)
	builds, ok := stepRunning(steps, "go run ./tools/build app")
	if !ok {
		t.Fatal("no step runs \"go run ./tools/build app\"")
	}

	// The last install before the builds: the step that builds them is the one whose
	// dependencies matter, and an install somewhere below it would be too late - in
	// another job it would not be reached at all, which is what the job check says.
	installStep, found, ok := lastInstallBefore(steps, builds.line)
	if !ok {
		t.Fatalf("no apt-get install runs before the window builds (step at line %d), so the image is asked to build cgo against headers it may not have", builds.line)
	}
	if installStep.job != builds.job {
		t.Fatalf("the install at line %d is in job %q and the builds are in job %q, and a job does not inherit another job's packages",
			installStep.line, installStep.job, builds.job)
	}
	foundAt := installStep.line
	for _, pkg := range []string{"pkg-config", "libgtk-3-dev", "libwebkit2gtk-4.1-dev", "g++-mingw-w64-x86-64"} {
		if !strings.Contains(found, pkg) {
			t.Errorf("the install before the window builds (step at line %d) does not name %s, so the step would fail inside cgo with pkg-config's own words:\n%s",
				foundAt, pkg, found)
		}
	}
	if !strings.Contains(found, "g++ ") && !strings.HasSuffix(found, "g++") {
		t.Errorf("the install does not name a C++ compiler for the host, and the vendored web view is compiled as C++:\n%s", found)
	}
}

// The tests the webview tag selects have to run, and to run before the builds.
//
// window_webview.go and window_plain.go are two halves of one decision, and so are
// openpage_webview_test.go and openpage_plain_test.go: each file is compiled only under
// one of the two tags. The gate the test job runs carries no tag, so the tagged half of
// every such pair is compiled and executed nowhere unless a step asks for it - the two
// halves could disagree about what this program does on a machine with no display, and
// every run would stay green while the release shipped a build it had never tested.
//
// The order is held as well. Before the builds, a package that no longer compiles with
// the tag fails one step after the install; after them it fails behind two cgo builds,
// fifteen packages and a signature, which is the configuration this step exists to
// avoid. And it has to be in the job that installed the headers and the runtime: the
// test binary links WebKitGTK and loads it when it starts.
func TestTheWorkflowRunsTheTestsTheWebViewTagSelects(t *testing.T) {
	steps := workflowSteps(t)
	tagged, command, ok := stepRunningTaggedTests(steps)
	if !ok {
		t.Fatal("no step runs \"CGO_ENABLED=1 go test -tags webview ./internal/tray/ ./internal/platform/\": the files the webview tag selects are then executed nowhere, and the release ships a build nothing has tested")
	}

	builds, ok := stepRunning(steps, "go run ./tools/build app")
	if !ok {
		t.Fatal("no step runs \"go run ./tools/build app\": this test cannot say whether the tagged tests come before the builds")
	}
	if tagged.job != builds.job {
		t.Errorf("the tagged tests run in job %q (line %d) and the window builds in job %q, so the tests do not see the toolchain and the packages that job installs",
			tagged.job, tagged.line, builds.job)
	}
	if tagged.line > builds.line {
		t.Errorf("the tagged tests run at line %d, after the window builds at line %d: a package that stops compiling with the webview tag is then found behind two cgo builds, fifteen packages and a signature",
			tagged.line, builds.line)
	}

	installStep, _, ok := lastInstallBefore(steps, tagged.line)
	if !ok {
		t.Fatalf("the tagged tests at line %d run before any apt-get install, so the headers and the runtime they link are not there: %s", tagged.line, command)
	}
	if installStep.line > tagged.line {
		t.Errorf("the tagged tests at line %d run before the install at line %d", tagged.line, installStep.line)
	}
}

// The parser above is what every guard in this file reads, so it is held to its own
// contract: it has to see the jobs as well as the steps, since a step attributed to no
// job - or to the job above the one it is in - makes the ordering checks pass by
// accident.
func TestTheWorkflowParserSeesTheJobsAndTheirSteps(t *testing.T) {
	steps := workflowSteps(t)
	if len(steps) < 10 {
		t.Fatalf("the workflow yielded %d step(s), and it has more than that: the parser lost the shape of the file", len(steps))
	}
	jobs := map[string]int{}
	for _, st := range steps {
		if st.job == "" {
			t.Errorf("the step at line %d (%q) is in no job: the parser did not see the two-space key above it", st.line, st.name)
			continue
		}
		jobs[st.job]++
	}
	for _, want := range []string{"test", "packages"} {
		if jobs[want] == 0 {
			t.Errorf("no step is attributed to the job %q, and this file has one: %v", want, jobs)
		}
	}
	if len(jobs) < 5 {
		t.Errorf("the parser found %d job(s) (%v), and this workflow has five", len(jobs), jobs)
	}
}

// The release carries exactly what the signed list names: one list, one directory,
// and no second source of names in the workflow.
//
// The window builds are in that list because the packages task stages them beside
// the packages before the list is written (tools/build/windowbuilds.go). A step that
// named them here as well would be a second answer to "what does this release
// carry", and two answers can disagree: the one that is not signed is the one a
// reader cannot check, which is what the two window builds were until this list
// named them.
func TestTheReleaseAttachesExactlyWhatTheSignedListNames(t *testing.T) {
	steps := workflowSteps(t)

	// The step that publishes is the one that talks to the release API.
	var publish workflowStep
	found := false
	for _, st := range steps {
		for _, line := range st.script {
			if strings.Contains(line, "/api/v1/repos/$REPO/releases") {
				publish, found = st, true
			}
		}
	}
	if !found {
		t.Fatal("no step reaches the releases API, so nothing here says what a release carries")
	}
	script := strings.Join(publish.script, "\n")

	// One loop, its names from the list, its paths in the one directory.
	if !strings.Contains(script, "for name in $listed SHA256SUMS SHA256SUMS.sig") {
		t.Error("the step that publishes does not walk $listed, SHA256SUMS and SHA256SUMS.sig, so the set of files no longer comes from the signed list")
	}
	if !strings.Contains(script, "dist/packages/$name") {
		t.Error("the step that publishes does not build its paths under dist/packages, where the list and the files it names are")
	}
	if strings.Contains(script, "dist/packages/*") {
		t.Error("the step that publishes globs dist/packages, which attaches a file no line of SHA256SUMS names: that is the fault F-11 was, and the names are read out of the list instead")
	}

	// No second list of names, and no path outside the directory the list describes.
	// Both were how the two window builds travelled before: attached under names the
	// signature did not cover.
	if strings.Contains(script, "window_builds") {
		t.Error("the step that publishes carries a list of names beside the signed one (window_builds), so a file can be attached that SHA256SUMS does not name")
	}
	if strings.Contains(script, "dist/$name") {
		t.Error("the step that publishes adds a path of the form dist/$name: a file outside dist/packages is outside the directory the list describes, and nothing checks it")
	}
}

// Nothing may write the checksum list after the step that signs it for the last time.
//
// This is the order the release's signature rests on, and the one this repository has
// burnt itself on: the list is written by the tasks that pack, so a pack that runs
// after the last sign replaces the bytes a signature was made over. writeChecksums
// drops the signature when the list changes, which is what stops a release carrying a
// pair that does not match - and what turns a late pack into a release with no
// signature at all. Both end at the publish step, which refuses to attach them; what
// is held here is that the workflow is written so that neither is reached.
//
// verify runs after a pack and is covered by the same rule rather than by an
// exception: it packs everything again to see whether it comes out the same, so a run
// that changed the list would drop the signature, and the publish step would refuse
// to attach the result.
func TestNothingWritesTheChecksumListAfterItIsSignedForTheLastTime(t *testing.T) {
	steps := workflowSteps(t)

	// The tasks that write SHA256SUMS: every one of them packs, or repacks around a
	// signed build.
	writes := []string{
		"go run ./tools/build packages",
		"go run ./tools/build windows",
		"go run ./tools/build openwrt",
		"go run ./tools/build deb",
		"go run ./tools/build rpm",
		"go run ./tools/build pacman",
		"go run ./tools/build codesign",
	}

	sign, ok := stepRunning(steps, "go run ./tools/build sign")
	if !ok {
		t.Fatal("no step runs \"go run ./tools/build sign\", so a release is never signed and this test cannot say what order it is in")
	}
	// The last sign step: the file has two, one before the Windows binaries are signed
	// and one after, and it is the second that the publish step reads.
	lastSign := sign
	for _, st := range steps {
		for _, line := range st.script {
			if runsTheCommand(line, "go run ./tools/build sign") && st.line > lastSign.line {
				lastSign = st
			}
		}
	}

	// Every step that runs one of them, not the first: a second pack is the shape this
	// fault takes, and looking only for the first would pass a workflow that packs
	// early and then again after the signature.
	for _, command := range writes {
		for _, st := range steps {
			for _, line := range st.script {
				if !runsTheCommand(line, command) {
					continue
				}
				if st.line > lastSign.line {
					t.Errorf("%q runs in the step at line %d (%q), after the list is signed for the last time at line %d (%q): the list it writes is not the one the signature covers",
						command, st.line, st.name, lastSign.line, lastSign.name)
				}
			}
		}
	}
}
