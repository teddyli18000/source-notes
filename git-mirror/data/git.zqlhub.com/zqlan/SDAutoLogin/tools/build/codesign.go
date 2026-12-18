// The Authenticode half of a Windows release: the program and the archives it is
// published in are signed with a code-signing certificate when one is configured,
// and nothing at all happens when one is not.
//
// It is a task of its own rather than a step inside packing, and the reason is the
// verify task. verify packs everything a second time to see whether the release
// comes out the same, and packing builds the program again: the second build is
// the build before a signature was put on it, so a tree that signed as it packed
// would fail that comparison. Signing therefore runs after verify and before
// `sign`, which puts this project's own signature on the checksum list, and both
// signatures end up on one release. They answer different questions: the ed25519
// signature says the package came from whoever holds the project key, and this one
// says the executable was signed by the holder of a commercial certificate that
// Windows itself can check.
//
// A release that is signed this way is not byte-for-byte reproducible, and cannot
// be: an Authenticode signature carries a timestamp, whose countersignature from
// the time server is different every time. That is why the comparison above is
// what it is and why it runs first.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

const (
	// signingCertEnv names the certificate to sign with: the path of a .pfx that
	// was exported from wherever the certificate authority left it. It is a path
	// and not a secret, so it can live in a shell profile; the certificate file
	// itself is a secret of the machine and stays out of the checkout.
	signingCertEnv = "SDAUTOLOGIN_SIGNING_CERT"
	// signingCertPasswordEnv names the password of that file. A password in the
	// environment is a password in the process list only for the moment the tool
	// runs; one on a command line typed by hand is in the shell history for good,
	// and one in the repository is in every copy of the tree.
	signingCertPasswordEnv = "SDAUTOLOGIN_SIGNING_CERT_PASSWORD"
	// signingTimestampEnv names the RFC 3161 time server. A machine that cannot
	// reach the default one sets its own: the timestamp is what keeps the
	// signature good after the certificate expires, so a signed build without one
	// stops being accepted the day the certificate does.
	signingTimestampEnv = "SDAUTOLOGIN_SIGNING_TIMESTAMP"
	// defaultTimestampURL is the DigiCert time server, which every signtool since
	// the Windows SDK 8.1 can speak to (/tr is the RFC 3161 option and /t is the
	// older Authenticode one). Sectigo and GlobalSign run equivalents.
	defaultTimestampURL = "http://timestamp.digicert.com"
	// signToolName is what the Windows SDK installs. It is looked up on the PATH
	// rather than spelled out, since the directory it lands in carries the SDK
	// version in its name.
	signToolName = "signtool"
	// noCertificateNotice is what a release prints when nothing is configured: one
	// line, and a successful exit. Most builds are made without a certificate -
	// every developer machine, and the workflow that packs a tag - and a gate that
	// went red for the absence of something it does not need would be turned off
	// rather than filled in.
	noCertificateNotice = "codesign skipped: no certificate configured"
)

// codesignCommand is one signtool invocation: which tool, which certificate, the
// timestamp server and, when the certificate file has one, the password.
type codesignCommand struct {
	// tool is the signtool that was found on the PATH.
	tool string
	// cert is the path of the .pfx, made absolute, so the path means the same
	// thing to signtool as it does to the line that prints it.
	cert string
	// password is the password of the .pfx, empty when the file has none.
	password string
	// timestampURL is the RFC 3161 server.
	timestampURL string
}

// args is what signtool is run with for one file. The password is on this command
// line because there is nowhere else for it to be: signtool takes it as /p and
// reads no file and no standard input for it. It is passed to the process
// directly, never through a shell, so it is not re-parsed by anything; what keeps
// it out of the log is printable below, and what keeps it out of a typed command
// line is the environment variable it comes from.
func (c codesignCommand) args(file string) []string {
	args := []string{"sign", "/fd", "sha256", "/tr", c.timestampURL, "/td", "sha256", "/f", c.cert}
	if c.password != "" {
		args = append(args, "/p", c.password)
	}
	return append(args, file)
}

// printable is the command line as it is written to the log: everything signtool
// is given, with the password standing in as three stars, so a reader can see that
// one was provided and cannot see which.
func (c codesignCommand) printable(file string) string {
	args := c.args(file)
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "/p" {
			args[i+1] = "***"
			break
		}
	}
	return signToolName + " " + quoteArgs(args)
}

// sign runs signtool over one file.
func (c codesignCommand) sign(root, file string) error {
	fmt.Printf("  %s\n", c.printable(file))
	cmd := exec.Command(c.tool, c.args(file)...)
	cmd.Dir = root
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("signtool could not sign %s: %w", describe(root, file), err)
	}
	fmt.Printf("  -> signed %s\n", describe(root, file))
	return nil
}

// taskCodesign signs the Windows builds in dist/ and the archives they are
// published in, with the certificate the environment names.
//
// With no certificate it says so in one line and succeeds: the release of a
// project that has not bought one is a release that ships unsigned, and that is
// how it has always been.
func taskCodesign(root string) error {
	cert := strings.TrimSpace(os.Getenv(signingCertEnv))
	if cert == "" {
		fmt.Println(noCertificateNotice)
		fmt.Printf("  set %s to a .pfx and the Windows builds are signed; nothing else changes\n", signingCertEnv)
		return nil
	}

	tool, err := exec.LookPath(signToolName)
	if err != nil {
		return fmt.Errorf("signtool is not on the PATH, and %s names a certificate to sign with.\n"+
			"signtool is part of the Windows SDK: install it (\"Windows SDK\" with \"Signing Tools for Desktop Apps\", "+
			"or the SDK build tools), then put its directory on the PATH - it is\n"+
			"  C:\\Program Files (x86)\\Windows Kits\\10\\bin\\<sdk version>\\x64\n"+
			"for the 64-bit Windows SDK, and the x86 one next to it signs 32-bit builds just as well.\n"+
			"To build without signing, unset %s; to sign, export the certificate from the store "+
			"the authority left it in as a .pfx and name that file", signingCertEnv, signingCertEnv)
	}

	c := codesignCommand{
		tool:         tool,
		cert:         cert,
		password:     os.Getenv(signingCertPasswordEnv),
		timestampURL: timestampURL(),
	}
	// A relative path means what it says against the repository, which is where
	// signtool is run from, so it is made absolute here rather than left to two
	// readings of the same string.
	if !filepath.IsAbs(c.cert) {
		c.cert = filepath.Join(root, c.cert)
	}
	if info, err := os.Stat(c.cert); err != nil {
		return fmt.Errorf("%s names the certificate %s, and there is no such file: %w\n"+
			"the file is the .pfx exported from the store the certificate authority left it in",
			signingCertEnv, c.cert, err)
	} else if info.IsDir() {
		return fmt.Errorf("%s names the directory %s, and the certificate is a .pfx file inside it",
			signingCertEnv, c.cert)
	}
	if c.password != "" {
		fmt.Printf("  password: provided in %s, not printed\n", signingCertPasswordEnv)
	}

	builds, err := signBuilds(root, c)
	if err != nil {
		return err
	}
	if len(builds) == 0 {
		return fmt.Errorf("there is no Windows build in %s/ to sign: run `all` (or `packages`) first", distDir)
	}
	return c.archives(root, builds)
}

// timestampURL is the RFC 3161 server, the default one unless the environment
// names another.
func timestampURL() string {
	if url := strings.TrimSpace(os.Getenv(signingTimestampEnv)); url != "" {
		return url
	}
	return defaultTimestampURL
}

// signBuilds signs every Windows executable in dist/, and answers with the builds
// it signed, since the archives have to be repacked from exactly those.
//
// An executable is signed where it lies and is not rebuilt afterwards: the bytes
// an archive carries have to be the bytes in dist/, which the verify task compares
// and the installer relies on.
func signBuilds(root string, c codesignCommand) ([]target, error) {
	exes, err := filepath.Glob(filepath.Join(root, distDir, "*.exe"))
	if err != nil {
		return nil, err
	}
	sort.Strings(exes)

	var signed []target
	for _, exe := range exes {
		if err := c.sign(root, exe); err != nil {
			return nil, err
		}
		// An executable in dist/ that no target of the matrix names is the console
		// variant of a Windows host, or something a hand left there. Signing it is
		// still right; it just belongs to no archive.
		if t, ok := windowsTargetOf(filepath.Base(exe)); ok {
			signed = append(signed, t)
		}
	}
	return signed, nil
}

// windowsTargetOf is the build a file name in dist/ stands for, if it is one of
// the Windows builds of the matrix.
func windowsTargetOf(name string) (target, bool) {
	for _, t := range targets() {
		if t.goos == "windows" && t.name() == name {
			return t, true
		}
	}
	return target{}, false
}

// archives puts the signed builds into the Windows archives that were packed from
// the unsigned ones, and writes down what the release now sums to.
//
// It is not optional bookkeeping. An archive is packed from the build in dist/,
// so once that build is signed the archive holds the build before the signature:
// verify would find a member that is not the program in dist, the manifests would
// name a digest no archive has, and the checksum list would describe bytes that are
// not there. The three are written again here, from the archives that are now on
// the disk, which is the same rule the packing task follows.
func (c codesignCommand) archives(root string, builds []target) error {
	dir := filepath.Join(root, distDir, pkgDir)
	if _, err := os.Stat(dir); err != nil {
		fmt.Printf("  no archive is packed yet: run `packages`, then this again, to sign the archives too\n")
		return nil
	}
	version, err := appVersion(root)
	if err != nil {
		return err
	}

	repacked := 0
	for _, b := range builds {
		name := archiveName(version, windowsBuild{target: b})
		archive := filepath.Join(dir, name)
		built := filepath.Join(root, distDir, b.name())
		want, err := os.ReadFile(built)
		if err != nil {
			return fmt.Errorf("%s: %w", describe(root, built), err)
		}
		if _, err := os.Stat(archive); err != nil {
			if os.IsNotExist(err) {
				fmt.Printf("  --  %s: no such archive, so there is nothing to put the signed build into\n", name)
				continue
			}
			return err
		}
		// The archive is read with the rule the installer itself reads by: the
		// member it would install, held against the build that was written.
		if err := programInArchive(archive, want); err == nil {
			fmt.Printf("  --  %s holds the signed build already\n", name)
			continue
		}
		data, err := windowsZip(root, b)
		if err != nil {
			return err
		}
		if err := os.WriteFile(archive, data, 0o644); err != nil {
			return err
		}
		fmt.Printf("  -> %s (repacked around the signed build)\n", describe(root, archive))
		repacked++
	}
	// The window build is signed where it lies, like the builds of the matrix, and the
	// copy a release carries is the one beside the packages: it was staged there
	// before anything was signed, so it is staged again from the signed file. Without
	// this a release would carry an unsigned copy of the program while the list
	// described the signed one - two files of one name, and neither of them the one
	// the signature names.
	staged, err := restageWindowBuilds(root)
	if err != nil {
		return err
	}
	if repacked == 0 && !staged {
		return nil
	}
	// The digests that were written from the unsigned archives are not the digests
	// of these, and a manifest that points at a file no download matches is worse
	// than no manifest at all. The checksum list comes last, and its signature with
	// it: writeChecksums removes a signature made over the list it replaces, and
	// `sign` has to run after this either way.
	if repacked > 0 {
		if err := refreshWindowsDigests(root, version); err != nil {
			return err
		}
	}
	return writeChecksums(root)
}

// refreshWindowsDigests writes the Scoop and winget manifests again, with the
// digests of the archives that are now on the disk.
func refreshWindowsDigests(root, version string) error {
	repo, err := appRepo(root)
	if err != nil {
		return err
	}
	dir := filepath.Join(root, distDir, pkgDir)
	builds := windowsBuildSet()
	for i := range builds {
		name := archiveName(version, builds[i])
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			if os.IsNotExist(err) {
				return fmt.Errorf("%s is not there: the three archives are packed together, so run `packages` before signing",
					name)
			}
			return err
		}
		builds[i].archive = name
		builds[i].digest = strings.ToUpper(sha256Hex(data))
	}
	if err := writeScoopManifest(root, version, repo, builds); err != nil {
		return err
	}
	return writeWingetManifests(root, version, repo, builds)
}
