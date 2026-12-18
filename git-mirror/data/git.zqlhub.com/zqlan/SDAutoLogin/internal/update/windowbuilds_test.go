// The signed list of a release that carries the two window builds.
//
// writeChecksums leaves SHA256SUMS and its signature out and writes a line for every
// other file in the release directory (tools/build/pack.go), so a release that carries
// the Linux and the Windows window build beside its packages has seventeen lines: the
// fifteen packages a release has always had, and the two files nothing installs
// (tools/build/windowbuilds.go).
//
// The update path asks that list two things, and both of them go by the name of a
// file: which file is the archive of this platform (archiveIn), and which version the
// list is of (versionIn). The two window builds are names like any other, and one of
// them carries a platform in it - "SDAutoLogin-app-linux-amd64" is a suffix away from
// the archive of linux/amd64. What keeps them out of the answer is that an archive's
// name ends in "-<goos>-<goarch>.zip" and nothing else's does, which is a property of
// the names, so it is checked here against the names a release really writes rather
// than against a map written to be easy to read.
package update

import (
	"fmt"
	"strings"
	"testing"
)

// releaseCarryingWindowBuilds is the names of one release's signed list, in the shape
// a release has them: the fifteen packages and the two window builds beside them.
func releaseCarryingWindowBuilds(version string) []string {
	return []string{
		// The plain archives. They are the only names an update installs, and the
		// only ones with a version in front of a platform.
		"SDAutoLogin-" + version + "-windows-amd64.zip",
		"SDAutoLogin-" + version + "-windows-arm64.zip",
		"SDAutoLogin-" + version + "-windows-386.zip",
		// The packages of the three managers: what a check reads and reports, and
		// what a package manager installs.
		"sdautologin_" + version + "-1_amd64.deb",
		"sdautologin_" + version + "-1_arm64.deb",
		"sdautologin_" + version + "-1_armhf.deb",
		"sdautologin_" + version + "-1_i386.deb",
		"sdautologin_" + version + "-1_mips_24kc.ipk",
		"sdautologin_" + version + "-1_mipsel_24kc.ipk",
		"sdautologin-" + version + "-1.x86_64.rpm",
		"sdautologin-" + version + "-1.aarch64.rpm",
		"sdautologin-" + version + "-1.armv7hl.rpm",
		"sdautologin-" + version + "-1.i686.rpm",
		"sdautologin-" + version + "-1-x86_64.pkg.tar.xz",
		"sdautologin-" + version + "-1-aarch64.pkg.tar.xz",
		// The two window builds: part of the release, installed by nothing, and
		// named without a version - the names a reader's download links have.
		"SDAutoLogin-app-linux-amd64",
		"SDAutoLogin-app-windows-amd64.exe",
	}
}

// checksumList writes names the way sha256sum writes them: a digest, two spaces and a
// name. The digests are this test's own and only have to be hexadecimal and distinct;
// what the list is parsed for is its names.
func checksumList(names []string) []byte {
	var b strings.Builder
	for i, name := range names {
		fmt.Fprintf(&b, "%064x  %s\n", i+1, name)
	}
	return []byte(b.String())
}

// TestAReleaseCarryingTheWindowBuildsStillNamesTheArchiveToInstall is the question the
// update path asks of that list, over the names a release really writes.
//
// It fails if a window build's name starts being read as an archive. The platform of
// one of them is in its name, so "SDAutoLogin-app-linux-amd64" is one suffix away from
// being the archive of linux/amd64, and "SDAutoLogin-app-windows-amd64.zip" - which a
// release must never publish - would be read as the Windows archive and would stop
// every Windows copy from updating with a version it cannot parse. That is what these
// assertions hold: the suffix is the whole of the rule.
func TestAReleaseCarryingTheWindowBuildsStillNamesTheArchiveToInstall(t *testing.T) {
	const version = "1.3.3"
	wantArchive := "SDAutoLogin-" + version + "-windows-amd64.zip"

	for _, c := range []struct {
		what  string
		extra []string
	}{
		// The seventeen lines writeChecksums writes for this release.
		{"the lines of a release", nil},
		// Not a shape a release has: the list and its signature are attached beside
		// it and are not lines in it. A document that names them anyway is read to
		// the same answer rather than to one of its two extra names.
		{"a list that names SHA256SUMS and its signature too", []string{"SHA256SUMS", "SHA256SUMS" + SignatureSuffix}},
	} {
		t.Run(c.what, func(t *testing.T) {
			names := append(releaseCarryingWindowBuilds(version), c.extra...)
			if got, want := len(names), 17+len(c.extra); got != want {
				t.Fatalf("the list has %d names and this test is about the %d a release writes", got, want)
			}
			list, err := ParseChecksums(checksumList(names))
			if err != nil {
				t.Fatalf("ParseChecksums: %v", err)
			}
			// The list read here is the one with the window builds in it: a fixture
			// that lost them would make every assertion below true for the wrong
			// reason. They are counted by the one thing that makes them what they are
			// - the "app-" in front of a platform, which no package is named with -
			// and not by their exact strings, so a run in which one of them was given
			// a different ending still reaches the assertions below rather than
			// stopping here.
			builds := 0
			for name := range list {
				if strings.HasPrefix(name, progName+"-app-") {
					builds++
				}
			}
			if builds != 2 {
				t.Fatalf("the list this test reads has %d window builds in it, and a release carries two", builds)
			}

			name, ver, err := archiveIn(list, "windows", "amd64")
			if err != nil {
				t.Fatalf("archiveIn(windows/amd64) = %v, and the list names %s", err, wantArchive)
			}
			if name != wantArchive {
				t.Errorf("archiveIn(windows/amd64) = %q, want %q", name, wantArchive)
			}
			if ver.Tag() != version {
				t.Errorf("the version in %q is %q, want %s", name, ver.Tag(), version)
			}

			// The other archive of the release, so the answer is one name per platform
			// rather than one name that happens to be there.
			if name, _, err := archiveIn(list, "windows", "arm64"); err != nil {
				t.Errorf("archiveIn(windows/arm64) = %v", err)
			} else if want := "SDAutoLogin-" + version + "-windows-arm64.zip"; name != want {
				t.Errorf("archiveIn(windows/arm64) = %q, want %q", name, want)
			}

			v, err := versionIn(list)
			if err != nil {
				t.Fatalf("versionIn: %v", err)
			}
			if v.Tag() != version {
				t.Errorf("versionIn = %q, want %s", v.Tag(), version)
			}

			// A platform whose window build is in the list and whose archive is not.
			// The answer is "no archive", which is what sends a Linux reader to the
			// package manager, and it is the window build that must not be taken for
			// one: this is the assertion the name in the pair is about.
			for _, platform := range [][2]string{{"linux", "amd64"}, {"linux", "arm64"}} {
				if name, _, err := archiveIn(list, platform[0], platform[1]); err == nil {
					t.Errorf("archiveIn(%s/%s) = %q, and this release has no archive for that platform", platform[0], platform[1], name)
				} else if !strings.Contains(err.Error(), "names no archive") {
					t.Errorf("archiveIn(%s/%s) = %v", platform[0], platform[1], err)
				}
			}
		})
	}
}
