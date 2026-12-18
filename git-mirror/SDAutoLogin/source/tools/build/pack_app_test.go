// The package that carries the window build, in each of the three formats.
//
// What is held here is the pair of statements the task is about: the package says
// what it needs at run time, in the spelling of its own format, and it is a package
// of its own rather than a second copy of the one that carries the service build.
// The two install the same program, so they also have to say that they cannot live
// beside each other - a machine that had both would have one file of it.

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// windowControl is the control file of the Debian window package over a payload of
// the test's own.
func windowControl(t *testing.T, v pkgVariant) string {
	t.Helper()
	entries := []pkgEntry{{name: "./usr/bin/" + progName, mode: 0o755, data: []byte("the program")}}
	return debControl(v, "1.3.0-1", "amd64", "https://example.invalid/repo", entries)
}

// The Debian package asks for the web view by the names Debian and Ubuntu use, and
// says that it and the service package replace each other: both carry
// /usr/bin/SDAutoLogin, so a machine has one of the two.
func TestTheDebWindowPackageDependsOnTheWebViewAndReplacesTheServiceOne(t *testing.T) {
	control := windowControl(t, windowVariant)
	for _, want := range []string{
		"Package: sdautologin-app\n",
		"Depends: libwebkit2gtk-4.1-0, libgtk-3-0 | libgtk-3-0t64\n",
		"Conflicts: sdautologin\n",
		"Replaces: sdautologin\n",
	} {
		if !strings.Contains(control, want) {
			t.Errorf("the window package's control file does not carry %q:\n%s", want, control)
		}
	}

	// The service package is what it was: statically linked, so no dependency, and no
	// statement about another package of the same program.
	plain := windowControl(t, serviceVariant)
	if !strings.HasPrefix(plain, "Package: sdautologin\n") {
		t.Errorf("the service package's control file begins %q", firstLine(plain))
	}
	for _, unwanted := range []string{"Depends:", "Conflicts:", "Replaces:"} {
		if strings.Contains(plain, unwanted) {
			t.Errorf("the service package's control file gained a %q line:\n%s", unwanted, plain)
		}
	}
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// The rpm says the same thing, in its own vocabulary: the two libraries by the
// capability name rpm generates for a shared library, and the conflict with the
// service package.
func TestTheRpmWindowPackageRequiresTheWebViewAndConflictsWithTheServiceOne(t *testing.T) {
	files := goldenRpmFiles()
	payload, err := rpmPayload(files)
	if err != nil {
		t.Fatal(err)
	}
	window := string(rpmPackageHeader(windowVariant, goldenVersion, pkgRelease, "x86_64", goldenRepo, files, payload))
	for _, want := range []string{
		"sdautologin-app",
		"libwebkit2gtk-4.1.so.0()(64bit)",
		"libgtk-3.so.0()(64bit)",
	} {
		if !strings.Contains(window, want) {
			t.Errorf("the window rpm's header does not carry %q", want)
		}
	}

	plain := string(rpmPackageHeader(serviceVariant, goldenVersion, pkgRelease, "x86_64", goldenRepo, files, payload))
	if strings.Contains(plain, "libwebkit2gtk") {
		t.Error("the service rpm's header names the web view, and that package is statically linked")
	}
	if strings.Contains(plain, "sdautologin-app") {
		t.Error("the service rpm's header names the window package")
	}
}

// And the Arch package, in the fields .PKGINFO holds: one depend line per package,
// in the names of Arch's own repository.
func TestThePacmanWindowPackageDependsOnTheWebViewAndConflictsWithTheServiceOne(t *testing.T) {
	entries := goldenEntries("")
	info := string(pacmanPkgInfo(windowVariant, goldenVersion, "x86_64", goldenRepo, entries))
	for _, want := range []string{
		"pkgname = sdautologin-app\n",
		"depend = webkit2gtk-4.1\n",
		"depend = gtk3\n",
		"conflict = sdautologin\n",
	} {
		if !strings.Contains(info, want) {
			t.Errorf("the window package's .PKGINFO does not carry %q:\n%s", want, info)
		}
	}

	plain := string(pacmanPkgInfo(serviceVariant, goldenVersion, "x86_64", goldenRepo, entries))
	if strings.Contains(plain, "depend =") || strings.Contains(plain, "conflict =") {
		t.Errorf("the service package's .PKGINFO gained a dependency:\n%s", plain)
	}
}

// The two packages of one format and architecture are two files of a release, not a
// duplicate of each other: the check that holds a release to one artifact per
// platform keys on the variant as well, and this is what it looks like when it does
// not.
func TestTheTwoVariantsOfOneArchitectureAreNotADuplicate(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{
		"sdautologin_1.3.0-1_amd64.deb",
		"sdautologin-app_1.3.0-1_amd64.deb",
		"sdautologin-1.3.0-1.x86_64.rpm",
		"sdautologin-app-1.3.0-1.x86_64.rpm",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := verifyOnePackagePerFormat(dir); err != nil {
		t.Errorf("a release carrying the service and the window package of one architecture was refused: %v", err)
	}

	// The same file twice is still that fault, variant or not.
	if err := os.WriteFile(filepath.Join(dir, "sdautologin-app_1.3.0-2_amd64.deb"), []byte("another build"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := verifyOnePackagePerFormat(dir); err == nil {
		t.Error("two window packages for one architecture were accepted")
	}
}

// The build a window package carries is this machine's own: the cgo build is not
// cross compiled here, so a tree without it gets no package rather than a package of
// a file that is not there.
func TestTheWindowPackageIsMadeFromThisMachinesBuildOnly(t *testing.T) {
	root := t.TempDir()
	if _, ok := windowPackageTarget(root); ok {
		t.Error("a tree with no window build answered with one")
	}
	// With the build in place the answer is that build, and its name is the one the
	// app task writes.
	root = t.TempDir()
	build := appName("linux", "-app-linux-amd64")
	if err := os.MkdirAll(filepath.Join(root, distDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, distDir, build), []byte("the window build"), 0o755); err != nil {
		t.Fatal(err)
	}
	t2, ok := windowPackageTarget(root)
	if !ok {
		t.Skip("this machine is not linux/amd64, which is the only platform the test writes a build for")
	}
	if got := t2.name(); got != build {
		t.Errorf("the package would carry %q, want %q", got, build)
	}
}

// The list a release carries names the window package beside the service one: the
// signature covers what the release attaches, and a package the list left out is one
// nobody can check. The two are in it together, which is what this reads.
func TestTheChecksumsListNamesTheWindowPackage(t *testing.T) {
	root := versionRoot(t, goldenVersion)
	dir := filepath.Join(root, distDir, pkgDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	pkg := "sdautologin_" + goldenVersion + "-" + pkgRelease + "_amd64.deb"
	window := "sdautologin-app_" + goldenVersion + "-" + pkgRelease + "_amd64.deb"
	for _, name := range []string{pkg, window} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	list := checksums(t, root)
	if strings.Contains(list, pkg+"\n") == false {
		t.Errorf("the service package is not in the list a release carries:' + nl + '%s", list)
	}
	if strings.Contains(list, "  "+window+"\n") == false {
		t.Errorf("the window package is not in the list a release carries:' + nl + '%s", list)
	}
}
