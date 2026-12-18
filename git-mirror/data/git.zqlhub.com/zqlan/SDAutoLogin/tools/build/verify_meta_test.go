// The version inside a package, held against the version its name carries.
//
// A package says what it is twice - in the name of the file and in the metadata a
// manager reads - and a machine compares the metadata when it decides whether the
// package it is offered is newer than the one it has. Both are written from one
// value today, which is why this check is a net rather than a fix: it is the only
// place that reads a package back and could tell if they ever stopped agreeing.
//
// The deb and the ipk are the same container and dpkg-deb reads both, so the test
// builds one of each with the layout the packing code writes and asks for the two
// answers it has to give.

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// writePackageForTest writes one package whose control file carries
// controlVersion, under the name this build would give it, and returns the name.
func writePackageForTest(t *testing.T, root, dir, controlVersion, suffix, arch string) string {
	t.Helper()
	rel, err := packageVersion(root)
	if err != nil {
		t.Fatalf("the version of this tree: %v", err)
	}
	entries := []pkgEntry{{name: "./usr/bin/" + progName, mode: 0o755, data: []byte("the program")}}
	data, err := debLayout(debFiles{
		entries:  entries,
		control:  debControl(serviceVariant, controlVersion, arch, "https://example.invalid/repo", entries),
		checksum: true,
	})
	if err != nil {
		t.Fatalf("packing: %v", err)
	}
	name := fmt.Sprintf("%s_%s-%s_%s.%s", pkgName, rel.deb(), pkgRelease, arch, suffix)
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestAPackageWhoseControlFileCarriesAnotherVersionFailsTheVerification(t *testing.T) {
	if _, err := lookTool("dpkg-deb"); err != nil {
		t.Skip("this machine has no dpkg-deb, so no container can be read back here")
	}
	root := repoDirectory(t)
	rel, err := packageVersion(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"deb", "ipk"} {
		t.Run(suffix, func(t *testing.T) {
			dir := t.TempDir()
			// The name is the one this build writes; the control file says the version
			// before it, which is what a package from an earlier build looks like.
			name := writePackageForTest(t, root, dir, rel.deb()+"9", suffix, "amd64")

			err := verifyPackageVersions(root, dir)
			if err == nil {
				t.Fatalf("%s says it is another version inside and was accepted", name)
			}
			for _, want := range []string{name, rel.deb() + "9", rel.deb() + "-" + pkgRelease} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the refusal reads %q, and it does not name %q", err, want)
				}
			}
		})
	}
}

// The other direction: a package the manager and the file name agree about is
// accepted. Without this, a check that refused everything would pass the test
// above.
func TestAPackageThatNamesTheVersionItCarriesIsAccepted(t *testing.T) {
	if _, err := lookTool("dpkg-deb"); err != nil {
		t.Skip("this machine has no dpkg-deb, so no container can be read back here")
	}
	root := repoDirectory(t)
	rel, err := packageVersion(root)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	writePackageForTest(t, root, dir, rel.deb(), "deb", "amd64")
	writePackageForTest(t, root, dir, rel.deb(), "ipk", "amd64")

	if err := verifyPackageVersions(root, dir); err != nil {
		t.Fatalf("a package that names the version it carries was refused: %v", err)
	}
}

// repoDirectory is the checkout these tests run in: the package directory is two down
// from it, and the version of a tree is read from its tag.
func repoDirectory(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// TestTheDebVersionReadItselfTakesTheStandardOutput is the deb half of the wiring
// TestTheVersionReadItselfTakesTheStandardOutput holds for rpm: the version of a
// package is what its tool prints on the standard output, and a warning the tool
// prints on the standard error is not part of it.
//
// dpkg-deb has never been reported warning where rpm does, and this is therefore a
// test of a shape rather than of a defect that happened: the deb and the ipk are read
// by the same line of packageVersionOf, and a reader that keeps the two streams apart
// is worth nothing if the branch that needs it does not ask for it. The stand-in
// answers the way a dpkg-deb that warns would, and the version it is asked for has to
// come back alone.
func TestTheDebVersionReadItselfTakesTheStandardOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		// The stand-in is a shell script, and this machine has no shell to run it.
		t.Skip("the stand-in for dpkg-deb is a shell script")
	}
	const version = "1.3.0~alpha.2-1"
	const warning = "dpkg-deb: warning: ignoring unsupported control member 'X-Test'"
	// The deb and the ipk are one container read by one tool, and packageVersionOf
	// answers both from the same branch: both names are asked for here so that a
	// second branch, if one is ever added, cannot be left without this.
	for _, format := range []string{"deb", "ipk"} {
		t.Run(format, func(t *testing.T) {
			dir := t.TempDir()
			for name, body := range map[string]string{
				"version": version + "\n",
				"warning": warning + "\n",
			} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			standInDpkgDeb(t, dir)
			t.Setenv("DPKG_DEB_VERSION_FILE", filepath.Join(dir, "version"))
			t.Setenv("DPKG_DEB_WARNING_FILE", filepath.Join(dir, "warning"))

			got, looked, err := packageVersionOf(
				filepath.Join(dir, pkgName+"_1.3.0~alpha.2-1_amd64."+format), format)
			if err != nil {
				t.Fatalf("the version could not be read: %v", err)
			}
			if !looked {
				t.Fatal("the read says dpkg-deb is not on this machine, and the stand-in is on the path")
			}
			if strings.Contains(got, "warning") {
				t.Fatalf("the version read as %q: the warning on the standard error became the answer", got)
			}
			if got != version {
				t.Fatalf("the version read as %q, want %q", got, version)
			}
		})
	}
}

// standInDpkgDeb writes a dpkg-deb in dir that answers "-f ... Version" from
// DPKG_DEB_VERSION_FILE, and writes DPKG_DEB_WARNING_FILE to the standard error
// first when it is set - the way a tool that has something to warn about behaves.
func standInDpkgDeb(t *testing.T, dir string) {
	t.Helper()
	script := `#!/bin/sh
if [ -n "$DPKG_DEB_WARNING_FILE" ]; then
	cat "$DPKG_DEB_WARNING_FILE" >&2
fi
case "$1" in
-f) [ -n "$DPKG_DEB_VERSION_FILE" ] && exec cat "$DPKG_DEB_VERSION_FILE" ;;
esac
echo "the stand-in dpkg-deb was asked for $*" >&2
exit 1
`
	path := filepath.Join(dir, "dpkg-deb")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}
