// The tests of the Authenticode half of the task runner: that a build without a
// certificate says so and succeeds, that a build that asked for one and cannot get
// it fails with something readable, and that the password of the certificate file
// never reaches the log.
//
// None of them needs signtool, and none needs a certificate: what signtool is,
// from these tests' point of view, is a program that is handed a command line and
// changes the bytes of the file it names, so a shell script that does exactly that
// is enough to check what the task hands it and what it then writes down.

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// captureStdout runs f with the standard output going into a file, and answers
// what was written there. The task prints with fmt.Print, which reads os.Stdout
// when it is called, so a swap here catches everything it said.
func captureStdout(t *testing.T, f func()) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "stdout")
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()

	previous := os.Stdout
	os.Stdout = out
	defer func() { os.Stdout = previous }()

	f()

	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestCodesignIsQuietWithoutACertificate covers the state almost every build is
// in: no certificate, so nothing is signed, one line is printed and the build is
// not failed. A release of this project is published unsigned today, and a gate
// that went red for the absence of a certificate would be a gate that gets
// commented out.
func TestCodesignIsQuietWithoutACertificate(t *testing.T) {
	root := t.TempDir()
	t.Setenv(signingCertEnv, "")
	t.Setenv(signingCertPasswordEnv, "")
	t.Setenv(signingTimestampEnv, "")

	var err error
	out := captureStdout(t, func() { err = taskCodesign(root) })

	if err != nil {
		t.Fatalf("a build with no certificate configured failed: %v", err)
	}
	if !strings.Contains(out, noCertificateNotice) {
		t.Errorf("the build said nothing about the certificate it does not have: %q", out)
	}
	if strings.Contains(out, "signtool") {
		t.Errorf("a build with no certificate looked for signtool: %q", out)
	}
}

// TestCodesignFailsReadablyWithoutSigntool covers a machine that has a
// certificate and no Windows SDK: the failure has to say what to install and
// where the tool lands, since the directory carries the SDK version in its name
// and cannot simply be guessed.
func TestCodesignFailsReadablyWithoutSigntool(t *testing.T) {
	if runtime.GOOS == "windows" {
		// The stand-in below is a shell script, and the PATH is emptied either way;
		// what is being tested here is the message, not the platform.
		t.Skip("the stand-in for a missing tool is a shell script")
	}
	root := t.TempDir()
	cert := filepath.Join(t.TempDir(), "release.pfx")
	if err := os.WriteFile(cert, []byte("not really a certificate\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(signingCertEnv, cert)
	// An empty directory on the PATH: whatever this machine has installed is not
	// reachable, which is the state of a machine without the Windows SDK.
	t.Setenv("PATH", t.TempDir())

	err := taskCodesign(root)
	if err == nil {
		t.Fatal("a certificate with no signtool to use it was accepted")
	}
	for _, want := range []string{"signtool", "Windows SDK", signingCertEnv} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not mention %q: %v", want, err)
		}
	}
}

// TestCodesignNamesACertificateThatIsNotThere covers the other half of a
// misconfiguration: the tool is there and the path is wrong.
func TestCodesignNamesACertificateThatIsNotThere(t *testing.T) {
	standInSigntool(t, t.TempDir())
	root := t.TempDir()
	missing := filepath.Join(t.TempDir(), "no-such-certificate.pfx")
	t.Setenv(signingCertEnv, missing)

	err := taskCodesign(root)
	if err == nil {
		t.Fatal("a certificate path that names nothing was accepted")
	}
	for _, want := range []string{signingCertEnv, missing} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not mention %q: %v", want, err)
		}
	}
}

// TestThePasswordOfTheCertificateIsNotPrinted is the assertion the whole
// environment-variable arrangement exists for: signtool is given the password,
// and the log says only that one was provided.
//
// Both halves matter. A password that never reaches signtool is a signature that
// was never made, and one that reaches the log is in every build log, in every
// pasted failure report and in whatever reads them.
func TestThePasswordOfTheCertificateIsNotPrinted(t *testing.T) {
	const password = "correct-horse-battery-staple-4f9a"
	dir := t.TempDir()
	argsFile := standInSigntool(t, dir)

	root := t.TempDir()
	cert := filepath.Join(t.TempDir(), "release.pfx")
	if err := os.WriteFile(cert, []byte("not really a certificate\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, distDir), 0o755); err != nil {
		t.Fatal(err)
	}
	// An executable to sign. The task hands it to signtool and never reads it, so
	// what it holds does not matter: only that there is one, since a certificate
	// with nothing to sign is a mistake the task refuses.
	exe := filepath.Join(root, distDir, appName("windows", "-windows-amd64"))
	if err := os.WriteFile(exe, []byte("a windows build\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv(signingCertEnv, cert)
	t.Setenv(signingCertPasswordEnv, password)

	var err error
	out := captureStdout(t, func() { err = taskCodesign(root) })
	if err != nil {
		t.Fatalf("signing a build with a certificate failed: %v", err)
	}

	if strings.Contains(out, password) {
		t.Errorf("the password reached the log:\n%s", out)
	}
	if !strings.Contains(out, "/p ***") {
		t.Errorf("the log does not show that a password was passed to signtool:\n%s", out)
	}
	if !strings.Contains(out, "not printed") {
		t.Errorf("the log does not say the password was left out of it:\n%s", out)
	}

	// The tool did get it: signtool has no other way to be told, so a password
	// that is not on the command line is a signature that was not made.
	recorded := readRecordedArgs(t, argsFile)
	if !strings.Contains(recorded, password) {
		t.Errorf("signtool was not given the password: %q", recorded)
	}
	if !strings.Contains(recorded, "/fd sha256") || !strings.Contains(recorded, "/tr "+defaultTimestampURL) {
		t.Errorf("signtool was not asked for an SHA-256 signature with a timestamp: %q", recorded)
	}
}

// TestTheSignedBuildIsWhatTheArchivesAndTheListDescribe covers the part of
// signing that is easy to get wrong and impossible to see in a build log: the
// archives are packed from the build before the signature, so signing the build
// leaves every archive holding a program that is not the one in dist/, and every
// digest in the manifests and the checksum list describing bytes that are no
// longer there.
func TestTheSignedBuildIsWhatTheArchivesAndTheListDescribe(t *testing.T) {
	dir := t.TempDir()
	standInSigntool(t, dir)
	const version = "1.2.3"
	root := standInTree(t, version)

	// The archives as the packing task leaves them: packed from the unsigned
	// builds, described by manifests and a checksum list.
	if err := packStandInBuild(root, version); err != nil {
		t.Fatal(err)
	}
	for _, b := range windowsBuildSet() {
		name := archiveName(version, b)
		archive := filepath.Join(root, distDir, pkgDir, name)
		built, err := os.ReadFile(filepath.Join(root, distDir, b.name()))
		if err != nil {
			t.Fatal(err)
		}
		// The archives and the builds agree before signing, which is why nothing
		// gets repacked until the builds change.
		if err := programInArchive(archive, built); err != nil {
			t.Fatalf("%s does not hold the build that was packed: %v", name, err)
		}
		if strings.Contains(string(built), standInSignature) {
			t.Fatalf("%s was signed before the task was run", b.name())
		}
	}

	cert := filepath.Join(t.TempDir(), "release.pfx")
	if err := os.WriteFile(cert, []byte("not really a certificate\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(signingCertEnv, cert)
	t.Setenv(signingCertPasswordEnv, "")

	out := captureStdout(t, func() {
		if err := taskCodesign(root); err != nil {
			t.Fatalf("signing failed: %v", err)
		}
	})
	if !strings.Contains(out, "repacked around the signed build") {
		t.Errorf("no archive was repacked around the signed build:\n%s", out)
	}

	// The archive holds the program that is in dist/, byte for byte, which is the
	// rule the verify task reads the archive by and the installer installs by.
	for _, b := range windowsBuildSet() {
		name := archiveName(version, b)
		archive := filepath.Join(root, distDir, pkgDir, name)
		built, err := os.ReadFile(filepath.Join(root, distDir, b.name()))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(built), standInSignature) {
			t.Fatalf("%s was not signed, so nothing was repacked", b.name())
		}
		if err := programInArchive(archive, built); err != nil {
			t.Errorf("%s does not hold the signed build: %v", name, err)
		}
		data, err := os.ReadFile(archive)
		if err != nil {
			t.Fatal(err)
		}
		if err := verifyManifests(root, name, sha256Hex(data), b.archName()); err != nil {
			t.Errorf("%s is not the file the manifests point at: %v", name, err)
		}
		if got := checksumOf(t, root, name); got != sha256Hex(data) {
			t.Errorf("%s is listed as %q and is %q", name, got, sha256Hex(data))
		}
	}
}

// TestTheCodesignTaskIsListed covers the way a task is reached: a function in the
// package is not one, and a task the listing does not name is one nobody runs by
// accident and finds out about.
func TestTheCodesignTaskIsListed(t *testing.T) {
	if _, ok := tasks["codesign"]; !ok {
		t.Fatal("the task map has no codesign, so the task cannot be run")
	}
	listed := false
	for _, name := range taskOrder {
		if name == "codesign" {
			listed = true
		}
	}
	if !listed {
		t.Error("taskOrder does not name codesign, so the usage listing leaves it out")
	}
	if !strings.Contains(tasks["codesign"].summary, "sign") {
		t.Errorf("the summary does not say what it is: %q", tasks["codesign"].summary)
	}
}

// TestTheSigningOfTheWindowsBuildsIsWrittenDown covers the documents that go with
// the task: whoever holds the certificate has to find out how to use it, and
// whoever is refused by Windows has to find out what that has to do with it.
func TestTheSigningOfTheWindowsBuildsIsWrittenDown(t *testing.T) {
	root := testRoot(t)
	for _, c := range []struct {
		file string
		want []string
	}{
		{"docs/DEPLOYMENT.md", []string{
			"## Signing the Windows binaries",
			"SDAUTOLOGIN_SIGNING_CERT",
			"signtool sign",
			"signtool verify",
			"/tr",
			"Smart App Control",
			"go run ./tools/build codesign",
		}},
		{"docs/DEPLOYMENT.zh-CN.md", []string{
			"## 签名 Windows 二进制",
			"SDAUTOLOGIN_SIGNING_CERT",
			"signtool sign",
			"signtool verify",
			"Smart App Control",
			"go run ./tools/build codesign",
		}},
		{"README.md", []string{"DEPLOYMENT.md#signing-the-windows-binaries"}},
	} {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(c.file)))
		if err != nil {
			t.Fatalf("%s: %v", c.file, err)
		}
		for _, want := range c.want {
			if !strings.Contains(string(data), want) {
				t.Errorf("%s does not mention %q", c.file, want)
			}
		}
	}
}

// standInSignature is what the stand-in signtool appends to the file it was asked
// to sign, standing for the bytes a signature adds.
const standInSignature = "AUTHENTICODE-SIGNATURE"

// standInSigntool writes a signtool into dir that records its command line in the
// file SIGNTOOL_ARGS_FILE names and appends standInSignature to the file it was
// asked to sign, the way a real signature changes the bytes of the program. It
// answers with the path of that record.
func standInSigntool(t *testing.T, dir string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for signtool is a shell script")
	}
	record := filepath.Join(t.TempDir(), "args")
	t.Setenv("SIGNTOOL_ARGS_FILE", record)
	script := `#!/bin/sh
if [ -n "$SIGNTOOL_ARGS_FILE" ]; then
	printf '%s\n' "$*" >> "$SIGNTOOL_ARGS_FILE"
fi
for last; do :; done
if [ -f "$last" ]; then
	printf '` + standInSignature + `' >> "$last"
fi
exit 0
`
	if err := os.WriteFile(filepath.Join(dir, "signtool"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return record
}

// readRecordedArgs is every command line the stand-in was given.
func readRecordedArgs(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the stand-in signtool was never run: %v", err)
	}
	return string(data)
}

// standInTree is a tree the signing task can work in: the two strings it reads the
// release out of, the two documents a Windows archive carries, and the three
// builds it signs.
func standInTree(t *testing.T, version string) string {
	t.Helper()
	root := t.TempDir()
	payload := filepath.Join(root, "internal", "app")
	if err := os.MkdirAll(payload, 0o755); err != nil {
		t.Fatal(err)
	}
	source := "package app\n\nconst Version = \"" + version + "\"\n" +
		"const Repo = \"https://example.test/sdautologin\"\n"
	if err := os.WriteFile(filepath.Join(payload, "payload.go"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"LICENSE":   "MIT\n",
		"README.md": "# Campus Auto Login\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dist := filepath.Join(root, distDir)
	if err := os.MkdirAll(dist, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, b := range windowsBuildSet() {
		body := "the " + b.archName() + " build, before the signature\n"
		if err := os.WriteFile(filepath.Join(dist, b.name()), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// packStandInBuild packs the archives of that tree and writes what the packing
// task writes beside them: the two manifests and the checksum list.
func packStandInBuild(root, version string) error {
	repo, err := appRepo(root)
	if err != nil {
		return err
	}
	builds := windowsBuildSet()
	for i := range builds {
		b := &builds[i]
		data, err := windowsZip(root, b.target)
		if err != nil {
			return err
		}
		b.archive = archiveName(version, *b)
		b.digest = strings.ToUpper(sha256Hex(data))
		if err := writePackage(root, b.archive, data); err != nil {
			return err
		}
	}
	if err := writeScoopManifest(root, version, repo, builds); err != nil {
		return err
	}
	if err := writeWingetManifests(root, version, repo, builds); err != nil {
		return err
	}
	return writeChecksums(root)
}

// checksumOf is the digest the checksum list carries for one file.
func checksumOf(t *testing.T, root, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, distDir, pkgDir, checksumsFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		sum, file, ok := strings.Cut(line, "  ")
		if ok && file == name {
			return sum
		}
	}
	t.Fatalf("%s is not in %s:\n%s", name, checksumsFile, data)
	return ""
}
