// The two checks above, and the gate, wired where they belong.
//
// Each of the checks in this package is a test of its own: what the signed list
// says, what a package says it is, what the matrix holds. None of them does
// anything unless the task that runs on a release calls it, and that is the
// failure mode this file is for - F-11 was not a wrong check but a check that did
// not exist, and a function nobody calls is indistinguishable from it at the point
// that matters.
//
// So the source of the task is read: it is not a subtle thing to hold - one call
// each, in the function the task map names - and a scan says so where a test that
// runs the whole task would have to pack every format and be signed first.
//
// The reading goes through readBuildSource or, for the workflow, through the same
// rule written by hand in that test: what a guard here looks for is a line of CODE,
// and the comments are not read. Every guard in this file that was found not to bite
// was found the same way - the sentence it looked for was also in the comment beside
// the code, so the scan stayed green with the call gone. V-1 was that in the workflow,
// and the four below were one mutation away from it. A new guard belongs on these
// readers; a naked strings.Contains over a file nobody stripped is the defect, not the
// shortcut.

package main

import (
	"go/scanner"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// readBuildSource returns one file of this package as the compiler sees it: what is
// left when the comments and the blank lines are taken out.
//
// It is the only way a guard in this file reads a source, and the reason is in the
// header above: a comment that quotes the call - "the signed list used to be read
// here: verifySignedList(dir)" - is the exact text a Contains over the whole file is
// looking for, and a guard satisfied by prose is a guard that does not bite. The
// stripping is done by go/scanner rather than by a search for "//", because a "//"
// inside a string literal - a URL, a shell snippet in a Go string - is not a comment
// and cutting the line there would hide code instead of comments.
func readBuildSource(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(name))
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return withoutComments(name, data)
}

// withoutComments is src with every comment replaced by spaces - a block comment
// keeps its newlines, so no two lines are joined into one that was never written -
// and with the lines the compiler sees as empty dropped.
//
// The text is otherwise untouched: the guards match source as it is written, quotes
// and commas included, so it cannot be rebuilt from tokens.
func withoutComments(name string, src []byte) string {
	fset := token.NewFileSet()
	file := fset.AddFile(name, fset.Base(), len(src))
	var s scanner.Scanner
	s.Init(file, src, func(token.Position, string) {}, scanner.ScanComments)
	stripped := append([]byte(nil), src...)
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		if tok != token.COMMENT {
			continue
		}
		off := file.Offset(pos)
		for i := off; i < off+len(lit) && i < len(stripped); i++ {
			if stripped[i] != '\n' {
				stripped[i] = ' '
			}
		}
	}
	var kept []string
	for _, line := range strings.Split(string(stripped), "\n") {
		if strings.TrimSpace(line) != "" {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}

// The reader above is what every guard in this file now depends on, so it is held to
// its own contract rather than trusted: a comment that quotes the call must be gone,
// the code between the comments must survive byte for byte, and a "//" that is part of
// a string literal must not be mistaken for the start of a comment.
func TestTheTextAGuardReadsLeavesTheCommentsOut(t *testing.T) {
	const probe = `package p

// verifySignedList(dir) - a comment that quotes the call the guard looks for
func f() {
	url := "https://example.invalid/a//b" // and the call again: verifySignedList(dir)
	verifySignedList(other)
}

/*
go run ./tools/build test-long
*/
`
	live := withoutComments("probe.go", []byte(probe))
	for _, want := range []string{
		`url := "https://example.invalid/a//b"`,
		"verifySignedList(other)",
		"func f() {",
	} {
		if !strings.Contains(live, want) {
			t.Errorf("withoutComments dropped %q, which is code, so a guard reading it would report a call that is there as missing:\n%s", want, live)
		}
	}
	for _, gone := range []string{"verifySignedList(dir)", "go run ./tools/build test-long", "and the call again"} {
		if strings.Contains(live, gone) {
			t.Errorf("withoutComments kept %q, which is a comment, so a guard reading it can be satisfied by prose:\n%s", gone, live)
		}
	}
	for _, line := range strings.Split(live, "\n") {
		if strings.TrimSpace(line) == "" {
			t.Error("withoutComments kept a blank line")
		}
	}
}

// The verify task has to ask what the signed list says, and has to read the
// version out of every package. These are the two calls F-11 and F-13 are about.
func TestTheVerifyTaskAsksWhatTheSignedListAndThePackagesSay(t *testing.T) {
	src := readBuildSource(t, "verify.go")
	for _, c := range []struct {
		call string
		why  string
	}{
		{"verifySignedList(dir)",
			"the directory would not be held against the signed list, and a file no line names would be published"},
		{"verifyPackageVersions(root, dir)",
			"the version inside a package would not be compared with the one its name carries"},
	} {
		if !strings.Contains(src, c.call) {
			t.Errorf("the verify task does not call %s, so %s", c.call, c.why)
		}
	}
}

// The gate has to format the sources and to vet every published target, which is
// what compiles the test files of a platform this machine is not.
func TestTheGateFormatsAndVetsEveryPublishedTarget(t *testing.T) {
	src := readBuildSource(t, "main.go")
	for _, c := range []struct {
		call string
		why  string
	}{
		{"checkFormatted(root)",
			"a source the formatter would rewrite would reach a release, and the workflow's check would be the first to say so"},
		{`t.env(), "vet", "./..."`,
			"the test files of the other architectures would never be compiled, which is how a linux/386 test file stayed broken with the gate green"},
	} {
		if !strings.Contains(src, c.call) {
			t.Errorf("the gate does not contain %s, so %s", c.call, c.why)
		}
	}
}

// The quiet gate has to stay quiet, and the long gate has to still hold what it skips.
//
// Two lines in main.go undo this arrangement without anything looking wrong: the -short
// coming off one of the two test runs in taskTest puts the measurement's thirty seconds
// back into the gate a change is checked with, and the long gate asking only that its
// test passed - rather than for the line the test logs when it has really measured
// something - turns an emptied test body into a green run. Neither is visible in a diff
// of the gate's output, so both are read here.
func TestTheQuietGateSkipsTheMeasurementTheLongGateHolds(t *testing.T) {
	src := readBuildSource(t, "main.go")
	for _, c := range []struct {
		call string
		why  string
	}{
		{`"test", "-count=1", "-short", archTestPkg`,
			"the 386 run of internal/platform would spend the measurement's thirty seconds again, in the gate a change is checked with"},
		{`"-race", "-count=1", "-short"`,
			"the race run would spend them a second time, which is what made the gate eighty seconds"},
		{`"-count=1", "-v", "-run"`,
			"the long gate would run its tests without their output, and a test that logged no measurement could not be told from one whose body was emptied"},
	} {
		if !strings.Contains(src, c.call) {
			t.Errorf("the gate does not contain %s, so %s", c.call, c.why)
		}
	}
	if len(longTests) == 0 {
		t.Fatal("longTests holds no test, so whatever the quiet gate skips is skipped everywhere")
	}
	for _, lt := range longTests {
		if lt.name == "" || lt.marker == "" {
			t.Errorf("longTests holds %+v: the name or the marker is missing, and the marker is what tells a measurement from an empty test", lt)
		}
	}
}

// The test the long gate names has to be a test this tree holds.
//
// -run matches nothing when a test is renamed, and "no tests to run" is a passing run:
// the marker in taskTestLong catches that, and this says which of the two is wrong.
func TestTheLongGateNamesTestsThisTreeHolds(t *testing.T) {
	root := testRoot(t)
	matches, err := filepath.Glob(filepath.Join(root, "internal", "platform", "*_test.go"))
	if err != nil {
		t.Fatalf("reading internal/platform: %v", err)
	}
	for _, lt := range longTests {
		found := false
		for _, path := range matches {
			// The same reader as the guards above: a comment that writes the test's
			// signature out - "func TestX(t *testing.T) was renamed" - would otherwise
			// hold this green with the test gone, which is the one thing it is for.
			if strings.Contains(readBuildSource(t, path), "func "+lt.name+"(t *testing.T)") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("longTests names %s and internal/platform has no test of that name, so the long gate runs nothing and the quiet gate skips nothing", lt.name)
		}
	}
}

// The release chain has to run the long gate.
//
// test-long is not a convenience for one machine: it is the only run the measurement is
// in, and a tag is packed only after the test job has passed. A job that names the quiet
// gate instead leaves every other check here green and takes the guard off the release
// chain, which is the one thing this arrangement must not do.
//
// The sentence this looks for is also in the workflow's own prose, in the comment at the
// top of the file: "the same tasks: go run ./tools/build test-long, packages, verify
// ...".
// A scan over the whole file was satisfied by that comment, so pointing the step at the
// quiet gate - which is the change this test exists to refuse - left it green, and only
// deleting the comment as well turned it red. That is the failure F-11 was: the check was
// there and did not bite, and it promised "the release chain runs the measurement" while
// delivering "these words appear somewhere in this file". So the lines are read one at a
// time and a line whose first character is # is not read at all.
//
// V-2 was the same lesson one step further in. The guard then asked whether a line
// mentioned the command, so a step that only echoed the words -
// "run: echo go run ./tools/build test-long" - kept it green, and the helper's own
// comment said an echo was not a call while the code accepted one. A mention is not a
// run: the value of a run: has to BE the command, with arguments allowed after it and
// nothing in front, and a line shaped like the command somewhere else - outside a run: |
// script - is not a step at all. The one assertion that stays loose is the other way
// round: any mention of the quiet gate is refused, because a step that names it at all is
// a step this arrangement did not plan for.
func TestTheWorkflowRunsTheGateThatHoldsTheLongMeasurement(t *testing.T) {
	root := testRoot(t)
	data, err := os.ReadFile(filepath.Join(root, ".gitea", "workflows", "ci.yml"))
	if err != nil {
		t.Fatalf("the workflow: %v", err)
	}

	const (
		longGate  = "go run ./tools/build test-long"
		quietGate = "go run ./tools/build test"
	)
	long, steps := 0, 0
	// blockIndent is the indentation of a "run: |" whose script the deeper lines below it
	// are, or -1 when no such block is open. A line outside one is not a script line
	// however much it looks like the command: the file's own steps, the keys beside them
	// and any prose that starts with a dash are all there.
	blockIndent := -1
	for i, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimRight(raw, " \t\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			// A comment is not a step, however exactly it names the command. The same
			// rule as readBuildSource's, in the syntax this file is written in: YAML's
			// comments are # to the end of the line and the workflow writes each of them
			// on a line of its own.
			continue
		}
		// And the other way round, on every line that is not a comment and by the loosest
		// reading there is: a job that names the quiet gate anywhere is not a job that runs
		// the measurement, and "the words are in the file" cannot tell the two apart when
		// both are. Loose on this side is the safe side.
		if runsCommand(trimmed, quietGate) {
			t.Errorf("ci.yml:%d runs the quiet gate (%q), so the thirty-second measurement is off the release chain: %s", i+1, quietGate, trimmed)
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if blockIndent >= 0 {
			if indent > blockIndent {
				// A line of the script a "run: |" opened: the command has to be the line
				// itself, not a word in it.
				if runsTheCommand(trimmed, longGate) {
					long++
				}
				continue
			}
			blockIndent = -1
		}
		command, isStep := strings.CutPrefix(trimmed, "- run:")
		if !isStep {
			command, isStep = strings.CutPrefix(trimmed, "run:")
		}
		if !isStep {
			continue
		}
		steps++
		command = strings.TrimSpace(command)
		if strings.HasPrefix(command, "|") || strings.HasPrefix(command, ">") {
			// The block form, which is how the longer steps are written.
			blockIndent = indent
			continue
		}
		// The one line form, which is how this step is written. The value has to be the
		// command: "echo go run ..." and "env X=1 go run ..." run something else.
		if runsTheCommand(command, longGate) {
			long++
		}
	}
	if steps == 0 {
		t.Fatal("the workflow has no run: line, so this test read no step at all")
	}
	if long == 0 {
		t.Errorf("no step of the workflow runs %q, so the thirty-second measurement is not on the release chain and a tag would be packed with the quiet gate alone", longGate)
	}
}

// runsCommand reports whether s names command anywhere, as a whole word: the name has to
// end where the command does, so that test does not match test-long.
//
// This is the loose reading, and it has exactly one job: refusing a line that mentions
// the quiet gate at all. A step that names it in an echo is still a line this arrangement
// did not plan for, so on that side loose is the safe side. It is NOT the test for whether
// the workflow runs the long gate - runsTheCommand is, because this one is satisfied by a
// mention, which is V-2.
func runsCommand(s, command string) bool {
	for at := strings.Index(s, command); at >= 0; {
		end := at + len(command)
		if end == len(s) || s[end] == ' ' || s[end] == '\t' {
			return true
		}
		next := strings.Index(s[end:], command)
		if next < 0 {
			return false
		}
		at = end + next
	}
	return false
}

// runsTheCommand reports whether the line, or the value of a run:, runs command: the
// command has to be the whole of it, or the whole of it with arguments after it. A step
// that only says the words - "echo go run ...", "env X=1 go run ..." - runs a different
// program with the command as an argument, and it was V-2 that this was not what the
// guard asked.
func runsTheCommand(s, command string) bool {
	rest, ok := strings.CutPrefix(s, command)
	if !ok {
		return false
	}
	return rest == "" || rest[0] == ' ' || rest[0] == '\t'
}
