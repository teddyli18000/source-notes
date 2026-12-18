// The two window builds as a release carries them: the name each is read by, the
// copy staged beside the packages, and the file it is held against.
//
// The point of the file they are tested with is one sentence long: a file a release
// carries is a file a reader has to be able to check, so the two builds that carry a
// window travel under the same SHA256SUMS and the same signature as the packages do.
// The tests here hold each step of that: the name is read as one of this build's
// artifacts, the list names it beside the packages, the copy beside the packages is
// the one in dist/, and a copy that changes after the list was signed takes the
// signature with it.

package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sdautologin/internal/update"
)

// The names are read the one way this package reads names, and the platform field
// holds the system as well: the Linux and the Windows build of one architecture are
// two files of one release, and the check that a release carries one artifact per
// format and architecture would otherwise call them a duplicate.
func TestAWindowBuildsNameIsReadAsOneOfThisBuildsArtifacts(t *testing.T) {
	for _, c := range []struct {
		name   string
		arch   string
		listed bool
	}{
		{appName("linux", "-app-linux-amd64"), "linux-amd64", true},
		{appName("windows", "-app-windows-amd64"), "windows-amd64", true},
		{appName("darwin", "-app-darwin-arm64"), "darwin-arm64", true},
		// Not names this build writes: a Windows program without its .exe, a system
		// that has no web view, a package of another format.
		{"SDAutoLogin-app-windows-amd64", "", false},
		{"SDAutoLogin-app-plan9-amd64", "", false},
		{"SDAutoLogin-app-", "", false},
		{appName("linux", ""), "", false},
	} {
		a, ok := artifactOf(c.name)
		if ok != c.listed {
			t.Errorf("artifactOf(%q) = %v, want listed %v", c.name, ok, c.listed)
			continue
		}
		if !ok {
			continue
		}
		if a.format != appFormat {
			t.Errorf("artifactOf(%q).format = %q, want %q", c.name, a.format, appFormat)
		}
		if a.arch != c.arch {
			t.Errorf("artifactOf(%q).arch = %q, want %q: the check over one artifact per format and architecture keys on this",
				c.name, a.arch, c.arch)
		}
		// The name carries no version, so nothing compares one out of it; the bytes are
		// held against the build in dist by verifyWindowBuild instead.
		if got := (releaseVersion{tag: "1.2.3"}).nameVersion(a.format); got != "" {
			t.Errorf("nameVersion(%q) = %q, and a window build's name holds no version", a.format, got)
		}
	}
}

// goldenWindowRoot is a tree that names the version it builds and holds the two
// window builds in dist/, where the tasks write them.
func goldenWindowRoot(t *testing.T) (root string, builds []windowBuild) {
	t.Helper()
	root = versionRoot(t, goldenVersion)
	builds = localWindowBuilds()
	for _, b := range builds {
		path := filepath.Join(root, distDir, b.name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(b.name+" built here\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, distDir, pkgDir), 0o755); err != nil {
		t.Fatal(err)
	}
	return root, builds
}

// The list a release carries names both kinds of file: the packages and the window
// builds. A list that named only the packages is the state this change ends - two
// files on the release page that nobody can check - and it is the state a quiet
// "describe what is in the directory" would fall back into, so it is read here.
func TestTheChecksumsListNamesTheWindowBuildsAndThePackages(t *testing.T) {
	root, builds := goldenWindowRoot(t)
	pkg := "sdautologin_" + goldenVersion + "-" + pkgRelease + "_amd64.deb"
	if err := os.WriteFile(filepath.Join(root, distDir, pkgDir, pkg), []byte("a package\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := stageWindowBuilds(root); err != nil {
		t.Fatalf("staging the window builds beside the packages: %v", err)
	}

	list := checksums(t, root)
	names := []string{pkg}
	for _, b := range builds {
		names = append(names, b.name)
	}
	for _, name := range names {
		if !strings.Contains(list, "  "+name+"\n") {
			t.Errorf("%s is not in the list a release carries, so a reader who downloads it has nothing to check it against:\n%s",
				name, list)
		}
	}
}

// The copy a release carries is the file in dist/, taken there before the list is
// written - not appended to it afterwards. Staging twice writes nothing the second
// time, which is what keeps the check that packs everything twice quiet, and it is
// what keeps a list that has already been signed from being written again.
func TestTheWindowBuildsAreStagedBesideThePackagesOnce(t *testing.T) {
	root, builds := goldenWindowRoot(t)

	changed, err := stageWindowBuilds(root)
	if err != nil {
		t.Fatalf("staging: %v", err)
	}
	if !changed {
		t.Error("the first staging wrote nothing, and the packages directory was empty")
	}
	for _, b := range builds {
		staged, err := os.ReadFile(filepath.Join(root, distDir, pkgDir, b.name))
		if err != nil {
			t.Fatalf("%s was not staged: %v", b.name, err)
		}
		built, err := os.ReadFile(filepath.Join(root, distDir, b.name))
		if err != nil {
			t.Fatal(err)
		}
		if string(staged) != string(built) {
			t.Errorf("%s beside the packages is not the build in %s/", b.name, distDir)
		}
	}

	changed, err = stageWindowBuilds(root)
	if err != nil {
		t.Fatalf("staging twice: %v", err)
	}
	if changed {
		t.Error("staging twice wrote the copies again, so a list written after the first would be written again - and a list written again after it was signed is a release nobody can update from")
	}
}

// A tree with no window build is refused, and the refusal says which file and which
// task: a release short one of them is a release whose download is a dead end on the
// platform it was built for, and a list that quietly omitted it would be harder to
// notice than a file that is not there.
func TestAPackWithNoWindowBuildIsRefusedAndSaysWhichOne(t *testing.T) {
	root, builds := goldenWindowRoot(t)
	if len(builds) == 0 {
		t.Fatal("this machine's release carries no window build, so there is nothing to remove")
	}
	missing := builds[len(builds)-1]
	if err := os.Remove(filepath.Join(root, distDir, missing.name)); err != nil {
		t.Fatal(err)
	}

	err := requireWindowBuilds(root)
	if err == nil {
		t.Fatalf("a tree with no %s was accepted", missing.name)
	}
	for _, want := range []string{missing.name, "go run ./tools/build " + missing.task} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not mention %q, so a reader has to guess what to run: %v", want, err)
		}
	}
}

// The staged copy is held against the build in dist/, which is the statement the
// Windows archives are held to. A digest in the signed list says the file is the one
// the list was written over; only the comparison says the file is the one this tree
// built.
func TestVerifyHoldsTheStagedWindowBuildToTheBuildInDist(t *testing.T) {
	root, builds := goldenWindowRoot(t)
	if _, err := stageWindowBuilds(root); err != nil {
		t.Fatal(err)
	}
	staged := filepath.Join(root, distDir, pkgDir, builds[0].name)

	if _, err := verifyWindowBuild(root, staged); err != nil {
		t.Errorf("the copy beside the packages was refused although it is the build in %s/: %v", distDir, err)
	}

	// The copy a hand replaced, and the copy that was staged before the build was
	// signed again: both are files of the right name with other bytes.
	if err := os.WriteFile(staged, []byte("something else\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyWindowBuild(root, staged); err == nil {
		t.Error("a copy beside the packages that is not the build in dist/ was accepted")
	}

	// And a copy with no build behind it at all: the tree was unpacked somewhere the
	// build was not, or the task that makes it was never run.
	if err := os.WriteFile(staged, []byte(builds[0].name+" built here\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, distDir, builds[0].name)); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyWindowBuild(root, staged); err == nil {
		t.Error("a copy with no build in dist/ to hold it against was accepted")
	}
}

// The order the signature depends on, at the one place this change could break it:
// a window build staged after the list was signed would change the list, and
// writeChecksums drops the signature made over the list it replaces. That refusal is
// the property being held here - the release then carries no signature rather than
// one over other bytes, and the publish step refuses to attach it.
func TestAWindowBuildStagedAfterSigningTakesTheSignatureWithIt(t *testing.T) {
	root, builds := goldenWindowRoot(t)
	dir := filepath.Join(root, distDir, pkgDir)
	if _, err := stageWindowBuilds(root); err != nil {
		t.Fatal(err)
	}
	checksums(t, root)
	// The signature sign would have written over that list, made with a key of the
	// test's own.
	signed := mustRead(t, filepath.Join(dir, checksumsFile))
	sigPath := filepath.Join(dir, checksumsFile+update.SignatureSuffix)
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sigPath, []byte(update.Sign(priv, signed)), 0o644); err != nil {
		t.Fatal(err)
	}

	// The build changes, as signing the Windows exe changes it, and is staged again.
	if err := os.WriteFile(filepath.Join(root, distDir, builds[0].name), []byte(builds[0].name+" signed\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	changed, err := stageWindowBuilds(root)
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("a build with other bytes was staged as no change")
	}
	checksums(t, root)

	if _, err := os.Stat(sigPath); !os.IsNotExist(err) {
		t.Errorf("the signature of the list before is still there, and the list it signs is not the one on disk: %v", err)
	}
}
