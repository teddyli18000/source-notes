// The signed list as the definition of what a release carries.
//
// The failure this holds is the one that shipped nothing wrong but published more
// than the signature covered: the digest check every reader makes is against a
// line of the list, and a file with no line was attached to the release anyway.
// The refusal has to name the file, because removing it or packing it again is
// the decision that follows.

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFile puts one file in dir and returns its name.
func writeFile(t *testing.T, dir, name, body string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return name
}

// writeSignedList writes SHA256SUMS over the files named, in the spelling the
// sha256sum tool writes, which is what the sign task produces.
func writeSignedList(t *testing.T, dir string, names ...string) {
	t.Helper()
	var b strings.Builder
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		fmt.Fprintf(&b, "%s  %s\n", sha256Hex(data), name)
	}
	if err := os.WriteFile(filepath.Join(dir, checksumsFile), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The assertion this file exists for: a file that no line of the signed list names
// fails the check, and the refusal names it.
func TestAFileTheSignedListDoesNotNameFailsTheVerification(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "sdautologin_1.2.3-1_amd64.deb", "the package")
	writeFile(t, dir, "notes.txt", "a note nobody meant to publish")
	writeSignedList(t, dir, "sdautologin_1.2.3-1_amd64.deb")

	err := verifySignedList(dir)
	if err == nil {
		t.Fatal("a directory holding a file the signed list does not name was accepted")
	}
	if !strings.Contains(err.Error(), "notes.txt") {
		t.Errorf("the refusal reads %q, and it does not name the file that is not in the list", err)
	}
	// The file that is listed is not the problem, and naming it would send whoever
	// reads the failure to the wrong file.
	if strings.Contains(err.Error(), "sdautologin_1.2.3-1_amd64.deb") {
		t.Errorf("the refusal names the package that is in the list: %q", err)
	}
}

// A package written again after the list was signed is still "named" by it, so the
// digests have to be compared as well: without that, the list would be a list of
// file names, and the digest a reader checks would be one no gate ever compared
// with the bytes.
func TestAFileWhoseBytesAreNotTheDigestTheListCarriesFailsTheVerification(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "sdautologin_1.2.3-1_amd64.deb", "the package")
	writeSignedList(t, dir, "sdautologin_1.2.3-1_amd64.deb")
	// The same name, other bytes: what an earlier build's package looks like when it
	// is put back, or what a package looks like after it was packed again.
	writeFile(t, dir, "sdautologin_1.2.3-1_amd64.deb", "another package")

	err := verifySignedList(dir)
	if err == nil {
		t.Fatal("a file whose digest is not the one the list carries was accepted")
	}
	for _, want := range []string{"sdautologin_1.2.3-1_amd64.deb", sha256Hex([]byte("the package"))} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal reads %q, and it does not name %s", err, want)
		}
	}
}

// A list that names a file which is not there is the other direction, and it is
// the one a reader hits: the release page cannot be checked because something it
// promised is missing.
func TestAListedFileThatIsNotThereFailsTheVerification(t *testing.T) {
	dir := t.TempDir()
	present := writeFile(t, dir, "sdautologin_1.2.3-1_amd64.deb", "the package")
	// Both names are in the list, so the other direction - a file here that no line
	// names - has nothing to say, and the file that is not there is what is left.
	list := fmt.Sprintf("%s  %s\n%s  %s\n", sha256Hex([]byte("the package")), present,
		sha256Hex([]byte("gone")), "sdautologin_1.2.3-1_arm64.deb")
	if err := os.WriteFile(filepath.Join(dir, checksumsFile), []byte(list), 0o644); err != nil {
		t.Fatal(err)
	}

	err := verifySignedList(dir)
	if err == nil {
		t.Fatal("a list naming a file that is not there was accepted")
	}
	if !strings.Contains(err.Error(), "sdautologin_1.2.3-1_arm64.deb") {
		t.Errorf("the refusal reads %q, and it does not name the file it could not find", err)
	}
}

// The other direction of the same test: a directory the list describes exactly is
// accepted, with the two files that are not packages in it - the signature, and
// the list itself, which cannot name itself.
func TestADirectoryTheSignedListDescribesIsAccepted(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "sdautologin_1.2.3-1_amd64.deb", "the package")
	writeFile(t, dir, "SDAutoLogin-1.2.3-windows-amd64.zip", "the archive")
	writeSignedList(t, dir, "sdautologin_1.2.3-1_amd64.deb", "SDAutoLogin-1.2.3-windows-amd64.zip")
	writeFile(t, dir, checksumsFile+".sig", "a signature")
	// The manifests are a directory, which no release attaches; it is written from
	// the archives rather than shipped beside them.
	if err := os.MkdirAll(filepath.Join(dir, "manifests", "scoop"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "manifests", "scoop"), "sdautologin.json", "{}")

	if err := verifySignedList(dir); err != nil {
		t.Fatalf("a directory the signed list describes was refused: %v", err)
	}
}
