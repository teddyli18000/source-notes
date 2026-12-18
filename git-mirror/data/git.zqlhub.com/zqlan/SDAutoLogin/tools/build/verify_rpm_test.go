// What "rpm -Kv" has to have said for a package to count as whole, on the two
// releases of rpm the field has: version 4, which prints four digest lines, and
// version 6, which prints two because it dropped SHA1 and MD5.
//
// The samples below are verbatim reports, which is the point of testing the
// judgement this way: the check it replaces compared four fixed strings, so it was
// green while rpm 4 was what the release machine had and red for every package once
// that machine moved to rpm 6 - on packages that were intact. A judgement written
// against one report is a judgement that fails the day the tool changes its mind
// about how much to say, so both reports are here, and the lines are removed from
// them one at a time to show which of them the judgement actually needs.

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// rpmReport6 is what rpm 6.0.1 printed on the machine this was written on, for a
// package the build had just made:
//
//	rpm -Kv dist/packages/sdautologin-1.3.0-0.1.alpha.2.x86_64.rpm
//
// The warning about the transaction lock is on the same output - rpm cannot take one
// outside an installation - and it must not be read as anything about the package.
const rpmReport6 = `error: can't create transaction lock on /var/lib/rpm/.rpm.lock (No such file or directory)
dist/packages/sdautologin-1.3.0-0.1.alpha.2.x86_64.rpm:
    Header SHA256 digest: OK
    Payload SHA256 digest: OK`

// rpmReport4 is the report rpm 4 printed for the same kind of package: the four
// digest lines the check in this file used to require, in the tool's own wording.
// The MD5 line carries no word for the half it covers because it is the payload's
// older digest.
const rpmReport4 = `sdautologin-1.3.0-0.1.alpha.2.x86_64.rpm:
    Header V4 RSA/SHA256 Signature, key ID 4328792c: OK
    Header SHA256 digest: OK
    Header SHA1 digest: OK
    MD5 digest: OK
    Payload SHA256 digest: OK
    V4 RSA/SHA256 Signature, key ID 4328792c: OK`

// withoutLines is report with every line holding any of the words removed, which is
// how a report that said less looks. The digest lines are removed from the real
// reports above rather than written out by hand, so the cases cannot drift away from
// what the tool prints.
func withoutLines(report string, words ...string) string {
	var kept []string
	for _, line := range strings.Split(report, "\n") {
		drop := false
		for _, word := range words {
			if strings.Contains(line, word) {
				drop = true
				break
			}
		}
		if !drop {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}

// TestTheDigestsRpmHasToReport is the judgement on both releases: the two lines rpm
// 6 prints and the four rpm 4 prints both say the package is whole, and every report
// that leaves out either half says it is not.
func TestTheDigestsRpmHasToReport(t *testing.T) {
	for _, c := range []struct {
		what   string
		report string
		wantOK bool
	}{
		{"rpm 6.0.1, as printed on this machine", rpmReport6, true},
		{"rpm 4, all four of its digests", rpmReport4, true},

		// The lines the judgement needs, removed one at a time. A check that looked
		// for the word "OK", or for any one digest, passes every one of these.
		{"rpm 6 without the header digest", withoutLines(rpmReport6, "Header"), false},
		{"rpm 6 without the payload digest", withoutLines(rpmReport6, "Payload"), false},
		{"rpm 6 with neither", withoutLines(rpmReport6, "Header", "Payload"), false},
		{"rpm 4 without either header digest", withoutLines(rpmReport4, "Header SHA"), false},
		{"rpm 4 without the payload's digests", withoutLines(rpmReport4, "Payload SHA256", "MD5 digest"), false},
		{"rpm 4 with one of its two header digests", withoutLines(rpmReport4, "Header SHA256"), true},
		{"rpm 4 with only the payload's older digest named", withoutLines(rpmReport4, "Header SHA", "Payload SHA256"), false},

		// A report whose digest did not check out, and a report that is only
		// signatures: both carry "OK", and neither says the package is whole.
		{"rpm 6 with a payload that did not check out",
			strings.Replace(rpmReport6, "Payload SHA256 digest: OK", "Payload SHA256 digest: NOT OK", 1), false},
		{"rpm 4 with a header that did not check out",
			strings.Replace(rpmReport4, "Header SHA1 digest: OK", "Header SHA1 digest: BAD", 1), false},
		{"signatures that checked out and no digests at all",
			withoutLines(rpmReport4, "digest"), false},
		{"nothing at all", "", false},
	} {
		err := checkRpmDigests(c.report)
		if c.wantOK && err != nil {
			t.Errorf("%s: the report was refused: %v", c.what, err)
		}
		if !c.wantOK && err == nil {
			t.Errorf("%s: the report was accepted, and it says nothing about one half of the package", c.what)
		}
	}
}

// TestTheDigestLinesThisReads pins the shapes of the line itself, including the ones
// that carry "OK" and are not a digest: the judgement is about digest lines, so the
// parser has to tell them from signatures.
func TestTheDigestLinesThisReads(t *testing.T) {
	for _, c := range []struct {
		line    string
		header  bool
		algo    string
		verdict string
		ok      bool
	}{
		{"    Header SHA256 digest: OK", true, "SHA256", "OK", true},
		{"    Payload SHA256 digest: OK", false, "SHA256", "OK", true},
		{"    Header SHA1 digest: OK", true, "SHA1", "OK", true},
		{"    MD5 digest: OK", false, "MD5", "OK", true},
		// Older releases append the digest value in parentheses after the verdict.
		{"    Header SHA1 digest: OK (d2a3419a)", true, "SHA1", "OK", true},
		// A digest line that says something else is still a digest line: the shape is
		// read here and the verdict is judged above, which is what makes a failure
		// impossible to look past.
		{"    Header SHA256 digest: NOT OK", true, "SHA256", "NOT OK", true},
		{"    Header SHA256 digest: BAD", true, "SHA256", "BAD", true},
		{"    Payload SHA256 digest: MISSING KEYS", false, "SHA256", "MISSING KEYS", true},
		{"    Header V4 RSA/SHA256 Signature, key ID 4328792c: OK", false, "", "", false},
		{"    V4 RSA/SHA256 Signature, key ID 4328792c: OK", false, "", "", false},
		{"    Header digest: OK", false, "", "", false},
		{"    Payload SHA256 digest:", false, "", "", false},
		{"dist/packages/sdautologin-1.3.0-0.1.alpha.2.x86_64.rpm:", false, "", "", false},
		{"error: can't create transaction lock on /var/lib/rpm/.rpm.lock (No such file or directory)", false, "", "", false},
	} {
		got, ok := parseRpmDigest(c.line)
		if ok != c.ok {
			t.Errorf("%q: read as a digest = %v, want %v", c.line, ok, c.ok)
			continue
		}
		if !ok {
			continue
		}
		if got.header != c.header || got.algorithm != c.algo || got.verdict != c.verdict {
			t.Errorf("%q: read as header=%v %s %q, want header=%v %s %q",
				c.line, got.header, got.algorithm, got.verdict, c.header, c.algo, c.verdict)
		}
	}
}

// TestTheRpmCheckItselfReadsWhatRpmPrints drives verifyRpm - the check the build
// runs - against a stand-in for the tool. The judgement can be right while the check
// that calls it is not, and that is exactly how the four-string assertion survived:
// it was the wiring that asked for four lines, not a comparison that could have been
// read as anything else. The stand-in answers the three commands the check makes, so
// a report the judgement accepts has to be a package the check accepts.
func TestTheRpmCheckItselfReadsWhatRpmPrints(t *testing.T) {
	if runtime.GOOS == "windows" {
		// The stand-in is a shell script, and this machine has no shell to run it.
		t.Skip("the stand-in for rpm is a shell script")
	}
	for _, c := range []struct {
		what   string
		report string
		wantOK bool
	}{
		{"rpm 6, as printed on this machine", rpmReport6, true},
		{"rpm 4, all four of its digests", rpmReport4, true},
		{"rpm 6 without the header digest", withoutLines(rpmReport6, "Header"), false},
	} {
		t.Run(c.what, func(t *testing.T) {
			dir := t.TempDir()
			files := map[string]string{
				// What "rpm -Kv" prints.
				"report": c.report,
				// What "rpm -qpl" prints: the files the package holds and the
				// directories it names.
				"list": systemdListing(),
				// What "rpm -qp --scripts" prints.
				"scripts": "postinstall\npreuninstall\npostuninstall\n",
			}
			for name, body := range files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			standInRpm(t, dir)
			t.Setenv("RPM_REPORT_FILE", filepath.Join(dir, "report"))
			t.Setenv("RPM_LIST_FILE", filepath.Join(dir, "list"))
			t.Setenv("RPM_SCRIPTS_FILE", filepath.Join(dir, "scripts"))

			unchecked, err := verifyRpm(filepath.Join(dir, "sdautologin-1.3.0-0.1.alpha.2.x86_64.rpm"))
			if c.wantOK {
				if err != nil {
					t.Fatalf("the check refused a package rpm says is whole: %v", err)
				}
				if unchecked != "" {
					t.Fatalf("the check reports the package as not looked at: %s", unchecked)
				}
				return
			}
			if err == nil {
				t.Fatalf("the check accepted a package whose report says nothing about one half of it")
			}
		})
	}
}

// systemdListing is the file list a package of this build prints, from the files the
// check requires, so the stand-in answers with a package that is otherwise whole.
func systemdListing() string {
	var listing strings.Builder
	for _, want := range wantSystemd {
		listing.WriteString("/" + slash(want) + "\n")
	}
	listing.WriteString("/usr/bin\n/usr/share/doc/sdautologin\n")
	return listing.String()
}

// standInRpm writes an rpm in dir that answers from the files the environment names:
// RPM_REPORT_FILE for "rpm -Kv", RPM_LIST_FILE for "rpm -qpl", RPM_SCRIPTS_FILE for
// "rpm -qp --scripts" and RPM_VERSION_FILE for "rpm -qp --qf". RPM_WARNING_FILE, when
// it is set, is written to the standard error before the answer, the way the tool
// warns about the lock it cannot take in a database that belongs to root.
func standInRpm(t *testing.T, dir string) {
	t.Helper()
	script := `#!/bin/sh
if [ -n "$RPM_WARNING_FILE" ]; then
	cat "$RPM_WARNING_FILE" >&2
fi
case "$1" in
-Kv) exec cat "$RPM_REPORT_FILE" ;;
-qpl) exec cat "$RPM_LIST_FILE" ;;
-qp)
	case "$2" in
	--scripts) [ -n "$RPM_SCRIPTS_FILE" ] && exec cat "$RPM_SCRIPTS_FILE" ;;
	--qf) [ -n "$RPM_VERSION_FILE" ] && exec cat "$RPM_VERSION_FILE" ;;
	esac
	;;
esac
echo "the stand-in rpm was asked for $*" >&2
exit 1
`
	path := filepath.Join(dir, "rpm")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// TestAWarningIsNotTheValue is the other half of what broke the check on this
// machine. rpm warns on its standard error about the lock file it cannot create when
// it runs as a user who may not write to its database - which is every user but root,
// on every machine with rpm installed - and the version of a package is what it
// prints on its standard output. A read that folded the two together made the warning
// the version, and the check then failed packages that were whole; this holds the two
// readers apart, since a report (which is judged by everything it says) and a value
// (which is the answer and nothing else) want different things from a tool.
//
// This is the reader's own test, and it drives runToolOut directly: it stays green
// when a caller is put back on runTool, which is exactly the shape the defect had.
// The test after it is the other layer.
func TestAWarningIsNotTheValue(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for a tool is a shell script")
	}
	dir := t.TempDir()
	script := `#!/bin/sh
echo "error: can't create transaction lock on /var/lib/rpm/.rpm.lock (No such file or directory)" >&2
echo "1.3.0-0.1.alpha.2"
`
	if err := os.WriteFile(filepath.Join(dir, "a-tool-that-warns"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	tool, err := lookTool("a-tool-that-warns")
	if err != nil {
		t.Fatal(err)
	}

	// The value is the standard output alone: the warning is not part of the answer.
	value, err := runToolOut(tool)
	if err != nil {
		t.Fatalf("the tool was refused, and it said the value: %v", err)
	}
	if got := strings.TrimSpace(value); got != "1.3.0-0.1.alpha.2" {
		t.Fatalf("the value read as %q, want the version alone", got)
	}

	// What a report reader gets is both streams, because a tool says what it did not
	// like on the same place it says what it did, and a judgement is about all of it.
	report, err := runTool(tool)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(report, "transaction lock") || !strings.Contains(report, "1.3.0-0.1.alpha.2") {
		t.Fatalf("the report lost one of the two streams: %q", report)
	}

	// A tool that fails says why on its standard error, and that is what the error
	// has to carry: the half-printed value is not what a reader can act on.
	failing := `#!/bin/sh
echo "half a value"
echo "error: the package is not readable" >&2
exit 2
`
	if err := os.WriteFile(filepath.Join(dir, "a-tool-that-fails"), []byte(failing), 0o755); err != nil {
		t.Fatal(err)
	}
	failingTool, err := lookTool("a-tool-that-fails")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runToolOut(failingTool); err == nil {
		t.Fatal("a tool that exited with an error was read as one that answered")
	} else if !strings.Contains(err.Error(), "the package is not readable") {
		t.Fatalf("the error does not say what the tool said: %v", err)
	}
}

// TestTheVersionReadItselfTakesTheStandardOutput is the wiring half of the same
// defect, and the half the test above cannot reach: a reader can be right while the
// call site is wrong, and that is what shipped - packageVersionOf asked runTool, which
// folds the two streams together, so the warning about the lock became the version of
// every rpm package on a machine where rpm's database belongs to root. Put that call
// back and the test above stays green; this one drives packageVersionOf itself, against
// a stand-in rpm that answers the way the tool does: the version on its standard
// output, the warning on its standard error.
func TestTheVersionReadItselfTakesTheStandardOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for rpm is a shell script")
	}
	const version = "1.3.0-0.1.alpha.2"
	const warning = "error: can't create transaction lock on /var/lib/rpm/.rpm.lock (No such file or directory)"
	dir := t.TempDir()
	for name, body := range map[string]string{
		"version": version + "\n",
		"warning": warning + "\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	standInRpm(t, dir)
	t.Setenv("RPM_VERSION_FILE", filepath.Join(dir, "version"))
	t.Setenv("RPM_WARNING_FILE", filepath.Join(dir, "warning"))

	got, looked, err := packageVersionOf(filepath.Join(dir, "sdautologin-1.3.0-0.1.alpha.2.x86_64.rpm"), "rpm")
	if err != nil {
		t.Fatalf("the version could not be read: %v", err)
	}
	if !looked {
		t.Fatal("the read says rpm is not on this machine, and the stand-in is on the path")
	}
	if strings.Contains(got, "transaction lock") {
		t.Fatalf("the version read as %q: the warning on the standard error became the answer", got)
	}
	if got != version {
		t.Fatalf("the version read as %q, want %q", got, version)
	}
}
