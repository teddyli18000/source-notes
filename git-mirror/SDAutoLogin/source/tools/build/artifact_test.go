// The tests of the one reading of a package name, which the checksum list and
// the check over the set of packages are both built on: what a name says about
// the format, the architecture and the version of the file it names. A name read
// with another spelling than the one its packer writes would be a file of another
// build, and both callers act on that answer.

package main

import (
	"fmt"
	"testing"
)

// TestANameSaysWhatAPackageIs covers the spelling of every format, including the
// two shapes that are easy to cut at the wrong place: the OpenWrt architecture
// holds an underscore of its own, and the Arch package is named after the
// compression it was packed with.
func TestANameSaysWhatAPackageIs(t *testing.T) {
	for _, c := range []struct {
		name string
		want packageArtifact
	}{
		{"sdautologin_1.3.0-1_amd64.deb", packageArtifact{format: "deb", arch: "amd64", version: "1.3.0-1"}},
		{"sdautologin_1.3.0~alpha.1-1_arm64.deb", packageArtifact{format: "deb", arch: "arm64", version: "1.3.0~alpha.1-1"}},
		{"sdautologin_1.3.0-1_mips_24kc.ipk", packageArtifact{format: "ipk", arch: "mips_24kc", version: "1.3.0-1"}},
		{"sdautologin-1.3.0-1.x86_64.rpm", packageArtifact{format: "rpm", arch: "x86_64", version: "1.3.0-1"}},
		{"sdautologin-1.3.0-0.1.alpha.1.x86_64.rpm", packageArtifact{format: "rpm", arch: "x86_64", version: "1.3.0-0.1.alpha.1"}},
		{"sdautologin-1.3.0-1-x86_64.pkg.tar.gz", packageArtifact{format: "pacman", arch: "x86_64", version: "1.3.0-1"}},
		{"sdautologin-1.3.0alpha.1-1-x86_64.pkg.tar.zst", packageArtifact{format: "pacman", arch: "x86_64", version: "1.3.0alpha.1-1"}},
		{"SDAutoLogin-1.3.0-windows-amd64.zip", packageArtifact{format: "zip", arch: "amd64", version: "1.3.0"}},
		{"SDAutoLogin-1.3.0-alpha.1-windows-arm64.zip", packageArtifact{format: "zip", arch: "arm64", version: "1.3.0-alpha.1"}},
		// The package that carries the window build: the same format and version, and
		// the variant is what keeps it apart from the plain package of that
		// architecture rather than reading as a second copy of it.
		{"sdautologin-app_1.3.0-1_amd64.deb", packageArtifact{format: "deb", arch: "amd64", version: "1.3.0-1", variant: "app"}},
		{"sdautologin-app-1.3.0-1.x86_64.rpm", packageArtifact{format: "rpm", arch: "x86_64", version: "1.3.0-1", variant: "app"}},
		{"sdautologin-app-1.3.0-1-x86_64.pkg.tar.zst", packageArtifact{format: "pacman", arch: "x86_64", version: "1.3.0-1", variant: "app"}},
	} {
		got, ok := artifactOf(c.name)
		if !ok {
			t.Errorf("%s was read as no package at all", c.name)
			continue
		}
		if got != c.want {
			t.Errorf("%s reads as %+v, want %+v", c.name, got, c.want)
		}
	}

	// The files of the directory that are not packages: the list, its signature,
	// and anything else a later step may leave beside them.
	for _, name := range []string{checksumsFile, checksumsFile + ".sig", "notes.txt", "sdautologin_1.3.0-1_amd64.deb.sig"} {
		if got, ok := artifactOf(name); ok {
			t.Errorf("%s was read as a package of %s", name, got.format)
		}
	}
}

// TestTheNameAVersionIsReadFromIsTheOneItIsWrittenWith covers the two halves
// meeting. A name the packers write has to read back as the version the same
// release writes into it, in the spelling of its format: a pre-release is written
// four ways, and a file read as another version would be one this build leaves
// out of its own list.
func TestTheNameAVersionIsReadFromIsTheOneItIsWrittenWith(t *testing.T) {
	for _, tag := range []string{"1.3.0", "1.3.0-alpha.1"} {
		rel, err := parseRelease(tag)
		if err != nil {
			t.Fatalf("%s: %v", tag, err)
		}
		version, release := rel.rpm()
		for _, name := range []string{
			fmt.Sprintf("%s_%s-%s_%s.deb", pkgName, rel.deb(), pkgRelease, "amd64"),
			fmt.Sprintf("%s_%s-%s_%s.ipk", pkgName, rel.deb(), pkgRelease, "mips_24kc"),
			fmt.Sprintf("%s-%s-%s.%s.rpm", pkgName, version, release, "x86_64"),
			fmt.Sprintf("%s-%s-%s-%s.pkg.%s", pkgName, rel.pacman(), pkgRelease, "x86_64", "tar.gz"),
			fmt.Sprintf("%s-%s-windows-%s.zip", progName, rel.tag, "amd64"),
			fmt.Sprintf("%s%s_%s-%s_%s.deb", pkgName, appPkgSuffix, rel.deb(), pkgRelease, "amd64"),
			fmt.Sprintf("%s%s-%s-%s.%s.rpm", pkgName, appPkgSuffix, version, release, "x86_64"),
			fmt.Sprintf("%s%s-%s-%s-%s.pkg.%s", pkgName, appPkgSuffix, rel.pacman(), pkgRelease, "x86_64", "tar.gz"),
		} {
			a, ok := artifactOf(name)
			if !ok {
				t.Errorf("%s: %s was read as no package at all", tag, name)
				continue
			}
			if want := rel.nameVersion(a.format); a.version != want {
				t.Errorf("%s reads as version %q, and the release of %s writes %q", name, a.version, tag, want)
			}
		}
	}
}
