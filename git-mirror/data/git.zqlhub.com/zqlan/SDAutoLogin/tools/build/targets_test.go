// The list of builds a release publishes, held as a list.
//
// The matrix is what a release is: nine builds and the six Linux ones without the
// tray. Nothing read it back, so a target could be dropped - the gate would compile
// one fewer and the release would quietly stop shipping a platform its documentation
// still names. The same list is what the packages are made from, so a target that is
// not here is not in any of them.
//
// The second test is the other half of the same question: that the tag the matrix
// builds with is the tag the sources are selected by. A misspelled tag compiles -
// the tray sources are correct Go with or without it - and six "no tray" builds
// come out carrying the tray, which is the largest thing the binary can do
// without.

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// targetKey is one target as a line, so the list can be compared as strings: the
// environment rows matter as much as the platform, since GOARM and GOMIPS decide
// which instruction set and which float ABI the artefact is.
func targetKey(t target) string {
	return fmt.Sprintf("%s/%s/variant=%q/tags=%q/env=%s",
		t.goos, t.goarch, t.variant, t.tags, strings.Join(t.extraEnv, ","))
}

func TestThePublishedMatrixIsTheOneThatWasReviewed(t *testing.T) {
	want := []string{
		`windows/amd64/variant=""/tags=""/env=`,
		`windows/arm64/variant=""/tags=""/env=`,
		`windows/386/variant=""/tags=""/env=`,
		`linux/amd64/variant=""/tags=""/env=`,
		`linux/arm64/variant=""/tags=""/env=`,
		`linux/386/variant=""/tags=""/env=`,
		`linux/arm/variant="armv7"/tags=""/env=GOARM=7`,
		`linux/mips/variant="mips-softfloat"/tags=""/env=GOMIPS=softfloat`,
		`linux/mipsle/variant="mipsle-softfloat"/tags=""/env=GOMIPS=softfloat`,
		`linux/amd64/variant="amd64-notray"/tags="notray"/env=`,
		`linux/arm64/variant="arm64-notray"/tags="notray"/env=`,
		`linux/386/variant="386-notray"/tags="notray"/env=`,
		`linux/arm/variant="armv7-notray"/tags="notray"/env=GOARM=7`,
		`linux/mips/variant="mips-softfloat-notray"/tags="notray"/env=GOMIPS=softfloat`,
		`linux/mipsle/variant="mipsle-softfloat-notray"/tags="notray"/env=GOMIPS=softfloat`,
	}

	got := targets()
	if len(got) != len(want) {
		t.Fatalf("targets() holds %d build(s) and a release publishes %d: %v", len(got), len(want), keys(got))
	}
	for i := range want {
		if targetKey(got[i]) != want[i] {
			t.Errorf("target %d is %s, and the reviewed matrix has %s", i, targetKey(got[i]), want[i])
		}
	}
}

// keys is the list as it is, for a failure that says what the matrix holds rather
// than only how many it holds.
func keys(list []target) []string {
	out := make([]string, len(list))
	for i, tp := range list {
		out[i] = targetKey(tp)
	}
	return out
}

// Every Linux build is made twice, the second without the tray, and no build of
// another system takes the tag: the tag is what selects the stub in
// internal/tray, so a target that carries it on Windows would be built without a
// tray taskbar icon.
func TestOnlyTheSecondLinuxBuildsCarryTheNotrayTag(t *testing.T) {
	for _, tp := range targets() {
		switch {
		case tp.tags == "":
			if tp.goos == "linux" && strings.HasSuffix(tp.variant, "-notray") {
				t.Errorf("%s/%s is named as a build without the tray and is built without the tag", tp.goos, tp.variant)
			}
		case tp.tags == notrayTag:
			if tp.goos != "linux" {
				t.Errorf("%s/%s carries the tag that leaves the tray out, and the tray is not built there anyway", tp.goos, tp.archName())
			}
			if !strings.HasSuffix(tp.variant, "-notray") {
				t.Errorf("%s/%s carries the notray tag and is not named after it, so two builds would be written to one name", tp.goos, tp.archName())
			}
		default:
			t.Errorf("%s/%s carries %q, which is not %q: nothing selects on that tag", tp.goos, tp.archName(), tp.tags, notrayTag)
		}
	}
}

// The tag in the matrix has to be the tag the tray sources are selected by. A
// misspelled one compiles: internal/tray/bus_linux.go and tray_unix.go are the
// real thing, and the stub in tray_other.go is only what makes the package build
// on a system with no tray at all. What goes wrong is silent - the six builds
// called "notray" come out with the tray in them.
//
// So the names are read out of the sources that answer to them: the stub has to
// be selected by the tag, and the real tray has to be excluded by it.
func TestTheTagTheMatrixBuildsWithIsTheTagTheTraySourcesSelectOn(t *testing.T) {
	for _, c := range []struct {
		file string
		// want is the part of the build line that has to be there, with the tag in it.
		want string
	}{
		// The stub is what a build without the tray is left with.
		{"tray_other.go", "|| " + notrayTag},
		// The real tray is what a build without the tray must not get.
		{"tray_unix.go", "&& !" + notrayTag},
		{"tray_windows.go", "&& !" + notrayTag},
	} {
		path := filepath.Join("..", "..", "internal", "tray", c.file)
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		line := buildLine(t, string(src))
		if !strings.Contains(line, c.want) {
			t.Errorf("%s is selected by %q, and the matrix builds with %q: %q is not in it",
				c.file, line, notrayTag, c.want)
		}
	}
}

// buildLine is the //go:build line of a source file, which is the first line a
// constrained file has to have.
func buildLine(t *testing.T, src string) string {
	t.Helper()
	for _, line := range strings.Split(src, "\n") {
		if strings.HasPrefix(line, "//go:build ") {
			return strings.TrimPrefix(line, "//go:build ")
		}
	}
	t.Fatal("the file carries no //go:build line")
	return ""
}
