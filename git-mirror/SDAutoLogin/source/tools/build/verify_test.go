// The tests of the checks on what the packaging wrote that need no external
// tool: the pair a release carries, the checksum list and the signature over it.
// Every other check in verify.go runs a tool of the format it reads, which a
// machine running the tests does not have to have.

package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sdautologin/internal/update"
)

// signedList writes a checksum list and a signature over it with a key of the
// test's own making, and returns the directory and the key.
func signedList(t *testing.T) (dir string, pub ed25519.PublicKey) {
	t.Helper()

	dir = t.TempDir()
	line := sha256Hex([]byte("package\n")) + "  sdautologin_1.2.3-1_amd64.deb\n"
	sums := filepath.Join(dir, checksumsFile)
	if err := os.WriteFile(sums, []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sums+update.SignatureSuffix, []byte(update.Sign(priv, []byte(line))), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, pub
}

// TestASignedListChecksOut is the state sign leaves behind: the list and the
// signature over it, made with the key the build carries.
func TestASignedListChecksOut(t *testing.T) {
	dir, pub := signedList(t)
	if err := verifyChecksumsSignature(dir, pub); err != nil {
		t.Errorf("a list signed with the key of this build was refused: %v", err)
	}
}

// TestAListWrittenAgainAfterSigningIsRefused covers the order the release runs
// in. A list that changed after it was signed is one nothing accepts, so a run
// that finds that pair says so here rather than publishing a release nobody can
// update from.
func TestAListWrittenAgainAfterSigningIsRefused(t *testing.T) {
	dir, pub := signedList(t)
	sums := filepath.Join(dir, checksumsFile)
	// A list that gained a line after it was signed: the shape a package packed
	// after the signing step leaves behind.
	changed := string(mustRead(t, sums)) + sha256Hex([]byte("late\n")) + "  late.deb\n"
	if err := os.WriteFile(sums, []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}
	err := verifyChecksumsSignature(dir, pub)
	if err == nil {
		t.Fatal("a list written again after it was signed was accepted")
	}
	if !strings.Contains(err.Error(), "written again after it was signed") {
		t.Errorf("the refusal does not name what is wrong: %v", err)
	}
}

// TestASignatureFromAnotherKeyIsRefused covers a release signed by a key this
// build does not carry, which is the shape a rotation leaves behind.
func TestASignatureFromAnotherKeyIsRefused(t *testing.T) {
	dir, _ := signedList(t)
	_, other, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyChecksumsSignature(dir, other.Public().(ed25519.PublicKey)); err == nil {
		t.Error("a signature made with another key was accepted")
	}
}

// TestASignatureWithNoKeyToCheckIt covers a build that carries no key of its
// own reading a signed release: the signature cannot be judged, and judging it
// by skipping the check is how whatever the server handed over gets installed.
func TestASignatureWithNoKeyToCheckIt(t *testing.T) {
	dir, _ := signedList(t)
	err := verifyChecksumsSignature(dir, nil)
	if err == nil {
		t.Fatal("a signed list was accepted by a build carrying no key")
	}
	if !strings.Contains(err.Error(), "carries no key") {
		t.Errorf("the refusal does not name what is wrong: %v", err)
	}
}

// TestAnUnsignedListIsRefused covers the quality gate itself: a set of packages
// nothing has signed is not a release this project puts out, so a run that finds
// one fails. The signature is a step of the release before this check for the
// same reason, and the two are one gate: sign, then check what was written.
func TestAnUnsignedListIsRefused(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, checksumsFile), []byte("whatever\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		pub  ed25519.PublicKey
	}{
		{"a build carrying no key", nil},
		{"a build carrying a key", ed25519.PublicKey(make([]byte, ed25519.PublicKeySize))},
	} {
		err := verifyChecksumsSignature(dir, c.pub)
		if err == nil {
			t.Fatalf("%s: a list with no signature was accepted", c.name)
		}
		if !strings.Contains(err.Error(), "not signed") || !strings.Contains(err.Error(), "run sign") {
			t.Errorf("%s: the refusal does not say what is missing: %v", c.name, err)
		}
	}
}

// TestASignatureWithoutItsList covers a half-copied release: the signature is
// there and the file it signs is not, so there is nothing it could be checked
// against.
func TestASignatureWithoutItsList(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, checksumsFile+update.SignatureSuffix), []byte("signature\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := verifyChecksumsSignature(dir, ed25519.PublicKey(make([]byte, ed25519.PublicKeySize))); err == nil {
		t.Error("a signature with no list beside it was accepted")
	}
}

// TestVerifyRefusesATreeNothingWasSignedIn covers the gate at the task level: a
// run over a directory that holds no signature fails, rather than walking the
// packages, finding none it can read back and saying so about the machine.
func TestVerifyRefusesATreeNothingWasSignedIn(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, distDir, pkgDir), 0o755); err != nil {
		t.Fatal(err)
	}
	err := taskVerify(root)
	if err == nil {
		t.Fatal("verify accepted a tree with no signed package set")
	}
	if !strings.Contains(err.Error(), "not signed") {
		t.Errorf("error = %q, and it does not say the packages are unsigned", err)
	}
}

// TestTheKeyTheBuildCarries covers the key read once at the top of verify: this
// build carries one, and the reading of it is not an error to be passed over.
func TestTheKeyTheBuildCarries(t *testing.T) {
	pub, err := buildKey()
	if err != nil {
		t.Fatalf("the build carries no key that can be read: %v", err)
	}
	if len(pub) != ed25519.PublicKeySize {
		t.Errorf("the key is %d bytes, want %d", len(pub), ed25519.PublicKeySize)
	}
}

// TestASignatureThatCannotBeRead covers the read that is not a missing file: a
// directory where the signature belongs is a broken release, and the error is
// carried out rather than turned into a pass.
func TestASignatureThatCannotBeRead(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, checksumsFile), []byte("whatever\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, checksumsFile+update.SignatureSuffix), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := verifyChecksumsSignature(dir, nil); err == nil {
		t.Fatal("a signature that could not be read was accepted")
	}
}

// TestVerifyRefusesTwoVersionsInOneDirectory covers the invariant the per-format
// checks cannot see, at the task level: a release carries one package per format
// and architecture. An older package left beside the new one is what that looks
// like in practice, and the list describing both is one every installed copy
// refuses to update from — internal/update says "names two archives for" — while
// packing reported success. The refusal names both files and both versions.
func TestVerifyRefusesTwoVersionsInOneDirectory(t *testing.T) {
	root := versionRoot(t, "1.3.0")
	dir := filepath.Join(root, distDir, pkgDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"sdautologin_1.2.0-1_amd64.deb", "sdautologin_1.3.0-1_amd64.deb"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	err := taskVerify(root)
	want := "sdautologin_1.2.0-1_amd64.deb is a deb at version 1.2.0-1 and sdautologin_1.3.0-1_amd64.deb is one at version 1.3.0-1, both for amd64: a release carries one package per format and architecture"
	if err == nil {
		t.Fatalf("verify accepted two versions in one directory, want %q", want)
	}
	if err.Error() != want {
		t.Errorf("verify refused with\n%q\nwant\n%q", err.Error(), want)
	}
}

// TestVerifyRefusesTwoPackagesOfOneVersionForOnePlatform covers the other shape of
// the same fault: the Arch package is named after the compression it was packed
// with, so a directory that held a .gz and now holds a .zst carries two of one
// version for one platform, and a list naming both is one no reader chooses from.
func TestVerifyRefusesTwoPackagesOfOneVersionForOnePlatform(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{
		"sdautologin-1.3.0-1-x86_64.pkg.tar.gz",
		"sdautologin-1.3.0-1-x86_64.pkg.tar.zst",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	err := verifyOnePackagePerFormat(dir)
	want := "sdautologin-1.3.0-1-x86_64.pkg.tar.gz and sdautologin-1.3.0-1-x86_64.pkg.tar.zst are both pacman at version 1.3.0-1 for x86_64: a release carries one package per format and architecture"
	if err == nil {
		t.Fatalf("two packages of one version for one platform were accepted, want %q", want)
	}
	if err.Error() != want {
		t.Errorf("the refusal reads\n%q\nwant\n%q", err.Error(), want)
	}
}

// TestVerifyAcceptsOnePackagePerFormat covers the set a release carries: one
// package per format and architecture, all five formats of one build. Nothing is
// refused, which is what a release directory packed from one tree holds.
func TestVerifyAcceptsOnePackagePerFormat(t *testing.T) {
	root := versionRoot(t, "1.3.0")
	dir := filepath.Join(root, distDir, pkgDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"sdautologin_1.3.0-1_amd64.deb",
		"sdautologin_1.3.0-1_arm64.deb",
		"sdautologin_1.3.0-1_mips_24kc.ipk",
		pkgName + "-1.3.0-1.x86_64.rpm",
		"sdautologin-1.3.0-1-x86_64.pkg.tar.gz",
		"SDAutoLogin-1.3.0-windows-amd64.zip",
		"SDAutoLogin-1.3.0-windows-arm64.zip",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if err := verifyOnePackagePerFormat(dir); err != nil {
		t.Errorf("a release of one build was refused: %v", err)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// zipOfWindowsArchive writes the entries in the order given, so which member of
// the archive comes first is the test's decision and not a map's.
func zipOfWindowsArchive(t *testing.T, entries [][2]string) []byte {
	t.Helper()

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		w, err := zw.Create(e[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// writeArchive puts an archive where programInArchive can open it by name.
func writeArchive(t *testing.T, data []byte) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), progName+"-1.2.3-windows-amd64.zip")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// The member the release check compares with the build is chosen by the installer's
// own rule, update.ProgramMember, so the two cannot come apart: the file a release
// is checked against is the file a machine puts in place.
//
// The same archive goes to both entry points — the installer's UnpackProgram and
// the release check's programInArchive — and they have to reach one verdict about
// which member is the program. A check that picked its own member, as the exact
// top-level name did, can pass over one member while the installer takes another;
// the shape below with two such members is where that showed.
func TestTheReleaseCheckAndTheInstallerPickTheSameMember(t *testing.T) {
	program := []byte("the program")
	for _, c := range []struct {
		name    string
		entries [][2]string
		// accepted is what both sides have to say about the archive.
		accepted bool
		// names are the members a refusal has to name.
		names []string
	}{
		{
			name:     "the program at the top, as the build writes it",
			entries:  [][2]string{{"LICENSE", "licence text"}, {"SDAutoLogin.exe", "the program"}},
			accepted: true,
		},
		{
			name:     "the program one directory down, as a zip of the directory writes it",
			entries:  [][2]string{{"LICENSE", "licence text"}, {"SDAutoLogin-1.2.3/sub/SDAutoLogin.exe", "the program"}},
			accepted: true,
		},
		{
			name:     "the program one directory down, spelled in lower case",
			entries:  [][2]string{{"sub/sdautologin.exe", "the program"}},
			accepted: true,
		},
		{
			name:     "two members both named for the program",
			entries:  [][2]string{{"SDAutoLogin.exe", "the program"}, {"sub/sdautologin.exe", "another file"}},
			accepted: false,
			names:    []string{"SDAutoLogin.exe", "sub/sdautologin.exe"},
		},
		{
			name:     "two members both named for the program, the other one first",
			entries:  [][2]string{{"sub/sdautologin.exe", "another file"}, {"SDAutoLogin.exe", "the program"}},
			accepted: false,
			names:    []string{"SDAutoLogin.exe", "sub/sdautologin.exe"},
		},
		{
			name:     "no member named for the program",
			entries:  [][2]string{{"LICENSE", "licence text"}},
			accepted: false,
			names:    []string{progName + ".exe"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			archive := zipOfWindowsArchive(t, c.entries)
			checked := programInArchive(writeArchive(t, archive), program)
			installed, installErr := update.UnpackProgram(archive)

			if c.accepted != (checked == nil) || c.accepted != (installErr == nil) {
				t.Fatalf("the release check said %v and the installer said %v over one archive, and both were to %s it",
					checked, installErr, map[bool]string{true: "accept", false: "refuse"}[c.accepted])
			}
			if c.accepted {
				if !bytes.Equal(installed, program) {
					t.Errorf("the installer reads %q", installed)
				}
				return
			}
			for _, name := range c.names {
				if !strings.Contains(checked.Error(), name) {
					t.Errorf("the refusal reads %q, and it does not name %s", checked, name)
				}
			}
		})
	}
}

// The check compares the bytes of the member the installer installs, not those of
// some other member with the same name: the only member here sits one directory
// down and is not the build, and the refusal names that path.
func TestTheReleaseCheckComparesTheMemberTheInstallerInstalls(t *testing.T) {
	archive := zipOfWindowsArchive(t, [][2]string{{"sub/sdautologin.exe", "not the build"}})
	err := programInArchive(writeArchive(t, archive), []byte("the program"))
	if err == nil {
		t.Fatal("an archive holding another file as the program was accepted")
	}
	if !strings.Contains(err.Error(), "sub/sdautologin.exe") || !strings.Contains(err.Error(), "is not the build in dist/") {
		t.Errorf("the refusal reads %q, and it does not say which member is not the build", err)
	}
	installed, installErr := update.UnpackProgram(archive)
	if installErr != nil {
		t.Fatalf("the installer refused the archive the check refused over its bytes: %v", installErr)
	}
	if string(installed) != "not the build" {
		t.Errorf("the installer reads %q, and the check read another member", installed)
	}
}
