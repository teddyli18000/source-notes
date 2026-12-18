// What a file name in dist/packages says about the package it names. Every
// packer names its files after the release it packs, so the name is the record
// of which build a file belongs to: writing the checksum list reads it to leave
// out what an earlier build left behind, and the check over the list reads it to
// see that one package per format and architecture is there. One reading of the
// names serves both, so the two cannot disagree about which file is which.

package main

import "strings"

// packageArtifact is one package file as its name describes it.
type packageArtifact struct {
	// format is what reads the file: deb, ipk, rpm, pacman or zip.
	format string
	// arch is the architecture as that format spells it, which is the one part of
	// the name no other part holds.
	arch string
	// version is the version between the program name and the architecture, in the
	// spelling of its format: the five formats disagree about how a pre-release is
	// written, so a version is compared with the one that format writes.
	version string
	// variant is "" for the package a release has always carried and "app" for the
	// one that carries the window build. It is part of what a file is, not part of
	// its name only: the two install the same program, so the check that a release
	// carries one artifact per format and architecture would otherwise call them a
	// duplicate of each other.
	variant string
}

// artifactOf reads one out of a file name, and reports false for a name of no
// format this build writes: the checksum list and its signature are not packages,
// and neither is a file a later format leaves here.
func artifactOf(name string) (packageArtifact, bool) {
	// cut is where the architecture starts: the Debian forms put the version and
	// the architecture around one underscore, while the version of the others holds
	// hyphens of its own. The OpenWrt architecture is spelled mips_24kc, which holds
	// the separator the Debian version is cut at, so those two need the first one.
	switch {
	// The -app package comes first: its name begins with the plain one, so a reading
	// that tried the plain prefix first would cut "app_1.3.3-1" into a version.
	case strings.HasSuffix(name, ".deb"):
		if a, ok := cutArtifact(name, "deb", pkgName+appPkgSuffix+"_", ".deb", "_", strings.Index, "app"); ok {
			return a, true
		}
		return cutArtifact(name, "deb", pkgName+"_", ".deb", "_", strings.Index, "")
	case strings.HasSuffix(name, ".ipk"):
		return cutArtifact(name, "ipk", pkgName+"_", ".ipk", "_", strings.Index, "")
	case strings.HasSuffix(name, ".rpm"):
		if a, ok := cutArtifact(name, "rpm", pkgName+appPkgSuffix+"-", ".rpm", ".", strings.LastIndex, "app"); ok {
			return a, true
		}
		return cutArtifact(name, "rpm", pkgName+"-", ".rpm", ".", strings.LastIndex, "")
	case strings.Contains(name, ".pkg.tar"):
		if a, ok := cutArtifact(name, "pacman", pkgName+appPkgSuffix+"-", ".pkg.tar", "-", strings.LastIndex, "app"); ok {
			return a, true
		}
		return cutArtifact(name, "pacman", pkgName+"-", ".pkg.tar", "-", strings.LastIndex, "")
	case strings.HasSuffix(name, ".zip"):
		return cutArtifact(name, "zip", progName+"-", ".zip", "-windows-", strings.LastIndex, "")
	case strings.HasPrefix(name, progName+"-"+appInfix):
		// A window build is not a package: it is the same program with the webview
		// tag and cgo, and a release carries it beside the packages (windowbuilds.go).
		// It is read here as well, because the checksum list and the check that holds
		// the directory against it both go by this one reading of the names.
		return cutAppArtifact(name)
	}
	return packageArtifact{}, false
}

// appInfix is what stands between the program name and the platform in the name of
// a window build. There is no version in that name: it is the name a release has
// always carried for this file, and a download address people already have.
const appInfix = "app-"

// appFormat is what artifactOf reports for one of those files. It is not a format a
// package manager reads: it says the name belongs to a file this build made and a
// release carries, which is what the list of digests and the checks over it need to
// know about it.
const appFormat = "app"

// cutAppArtifact reads a window build's name: SDAutoLogin-app-linux-amd64, and
// SDAutoLogin-app-windows-amd64.exe for the one platform whose program ends in .exe.
//
// The architecture field holds the system as well, and it has to: the Linux and the
// Windows build of one architecture are two files of a release, and the check that
// holds a release to one artifact per format and architecture keys on this field.
// Two entries reading "amd64" would make them look like two packages of one
// platform, which is a fault of the release.
func cutAppArtifact(name string) (packageArtifact, bool) {
	a := packageArtifact{format: appFormat}
	rest, ok := strings.CutPrefix(name, progName+"-"+appInfix)
	if !ok {
		return a, false
	}
	if withoutExe, ok := strings.CutSuffix(rest, ".exe"); ok {
		rest = withoutExe
	} else if strings.HasPrefix(rest, "windows-") {
		// A Windows program is named with .exe by every task here, so this is not one
		// of them and it is not this build's file.
		return packageArtifact{}, false
	}
	at := strings.LastIndexByte(rest, '-')
	if at <= 0 || at == len(rest)-1 {
		return packageArtifact{}, false
	}
	system, arch := rest[:at], rest[at+1:]
	switch system {
	case "linux", "windows", "darwin":
	default:
		return packageArtifact{}, false
	}
	a.arch = system + "-" + arch
	return a, true
}

// cutArtifact cuts one name into its parts. head is what the packer writes in
// front of the version, tail what follows the architecture, and sep what it puts
// between the version and the architecture, found from the side cut names.
func cutArtifact(name, format, head, tail, sep string, cut func(string, string) int, variant string) (packageArtifact, bool) {
	a := packageArtifact{format: format, variant: variant}
	if !strings.HasPrefix(name, head) {
		return a, false
	}
	rest := strings.TrimPrefix(name, head)
	// The tail is looked for rather than trimmed, since the Arch package ends in
	// one of the filters it was compressed with: ".pkg.tar.gz" or ".pkg.tar.zst".
	end := strings.Index(rest, tail)
	if end <= 0 {
		return a, false
	}
	rest = rest[:end]
	at := cut(rest, sep)
	if at <= 0 || at+len(sep) >= len(rest) {
		return a, false
	}
	a.version, a.arch = rest[:at], rest[at+len(sep):]
	return a, true
}

// nameVersion is the version a format writes into the name of the file it packs.
// The packers take it from the release, and it is read back here for the same
// reason the tag is read in one place: a list of names is only as good as the
// spelling it is compared with.
func (v releaseVersion) nameVersion(format string) string {
	switch format {
	case "deb", "ipk":
		return v.deb() + "-" + pkgRelease
	case "pacman":
		return v.pacman() + "-" + pkgRelease
	case "rpm":
		version, release := v.rpm()
		return version + "-" + release
	case "zip":
		return v.tag
	case appFormat:
		// A window build's name carries no version, so there is nothing here to hold
		// against the one this build writes. What holds its bytes to this build is
		// verifyWindowBuild, which compares the staged copy with the file the task
		// wrote in dist/ - a stronger statement than the version in a name.
		return ""
	}
	return ""
}
