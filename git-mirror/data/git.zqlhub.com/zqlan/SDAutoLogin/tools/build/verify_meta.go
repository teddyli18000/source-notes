// The version each package says it is, held against the version this build
// writes.
//
// A package carries its version twice: in its file name, which is what the
// checksum list and the update check read, and in the metadata inside it, which
// is what dpkg, rpm and pacman show and what an installed machine compares when
// it decides whether the package it is offered is newer than the one it has. Both
// are written from the same value, so they agree today; nothing checked that, and
// "it cannot disagree" is a property of the packing code, which is exactly what a
// check that reads the packed files is for. The Arch package's own listing is
// compared with its contents already; the metadata is what the manager keeps.
//
// The check is read with the tool of the format, like the rest of the verify
// task: dpkg-deb answers for the deb and the ipk, rpm for the rpm, and bsdtar for
// the Arch package. A machine without one of them is a machine that cannot check
// the format, which the task above already fails over rather than passing quietly.

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"sdautologin/internal/update"
)

// verifyPackageVersions reads the version out of every package in dir and holds
// it against the one this build writes for that format.
//
// The Windows archives are left out on purpose: their version is the name they
// are given, and what is inside one - the program - is compared byte for byte
// with the build in dist by verifyWindows, which is a stronger statement than the
// version string the program reports about itself.
func verifyPackageVersions(root, dir string) error {
	rel, err := packageVersion(root)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	checked := 0
	for _, e := range entries {
		if e.IsDir() || e.Name() == checksumsFile || strings.HasSuffix(e.Name(), update.SignatureSuffix) {
			continue
		}
		a, ok := artifactOf(e.Name())
		// The Windows archives carry their version in the name and are compared with
		// the build in dist by verifyWindows; a window build carries no version in its
		// name at all, and verifyWindowBuild is what holds its bytes to this tree.
		if !ok || a.format == "zip" || a.format == appFormat {
			continue
		}
		want := rel.nameVersion(a.format)
		got, read, err := packageVersionOf(filepath.Join(dir, e.Name()), a.format)
		if err != nil {
			return fmt.Errorf("%s: %w", e.Name(), err)
		}
		if !read {
			// The tool of this format is not here, and the per-format check above has
			// already failed the run over it; saying it again as a second failure would
			// name the same absence twice.
			fmt.Printf("  --  %s: the version inside it was not read back, this machine has no %s\n",
				e.Name(), versionTool(a.format))
			continue
		}
		if got != want {
			return fmt.Errorf("%s says it is version %s and this build writes %s: "+
				"the name of a package and the version inside it agree, or one of them is a package a "+
				"manager and an update check disagree about", e.Name(), got, want)
		}
		checked++
	}
	if checked > 0 {
		fmt.Printf("  ok  %d package(s) name the version they carry inside them (%s)\n",
			checked, strings.Join([]string{rel.nameVersion("deb"), rel.nameVersion("rpm"), rel.nameVersion("pacman")}, ", "))
	}
	return nil
}

// versionTool is the tool that reads one format's metadata, for a message that
// has to name what is missing.
func versionTool(format string) string {
	switch format {
	case "deb", "ipk":
		return "dpkg-deb"
	case "rpm":
		return "rpm"
	case "pacman":
		return "bsdtar"
	}
	return "a tool for " + format
}

// packageVersionOf is the version a package says it is, and whether it could be
// read at all: a format whose tool is not installed answers false rather than an
// error, so the caller can tell "this machine cannot look" from "the package
// says something else".
func packageVersionOf(path, format string) (string, bool, error) {
	switch format {
	case "deb", "ipk":
		tool, err := lookTool("dpkg-deb")
		if err != nil {
			return "", false, nil
		}
		// The version is the whole of the answer, so it is read from the standard
		// output: a warning on the standard error is not a version.
		out, err := runToolOut(tool, "-f", path, "Version")
		if err != nil {
			return "", true, err
		}
		version := strings.TrimSpace(out)
		if version == "" {
			return "", true, fmt.Errorf("%s carries no Version field", filepath.Base(path))
		}
		return version, true, nil
	case "rpm":
		tool, err := lookTool("rpm")
		if err != nil {
			return "", false, nil
		}
		// The release is part of the version a manager compares, so the pair is read
		// as one string, spelled the way this build puts it in the name of the file.
		// The standard output alone: rpm warns about the lock it cannot take in its
		// database, and that warning would otherwise be read as the version.
		out, err := runToolOut(tool, "-qp", "--qf", "%{VERSION}-%{RELEASE}", path)
		if err != nil {
			return "", true, err
		}
		version := strings.TrimSpace(out)
		if version == "" || version == "%{VERSION}-%{RELEASE}" {
			return "", true, fmt.Errorf("%s carries no version in its header", filepath.Base(path))
		}
		return version, true, nil
	case "pacman":
		tool, err := lookTool("bsdtar")
		if err != nil {
			return "", false, nil
		}
		// The metadata is a member of the archive, so the tool that reads the archive
		// is the one that answers, and it answers with the file itself.
		out, err := runTool(tool, "-xOf", path, ".PKGINFO")
		if err != nil {
			return "", true, err
		}
		for _, line := range strings.Split(out, "\n") {
			key, value, ok := strings.Cut(line, "=")
			if !ok || strings.TrimSpace(key) != "pkgver" {
				continue
			}
			version := strings.TrimSpace(value)
			if version == "" {
				return "", true, fmt.Errorf("%s has an empty pkgver", filepath.Base(path))
			}
			return version, true, nil
		}
		return "", true, fmt.Errorf("%s carries no pkgver", filepath.Base(path))
	}
	return "", false, nil
}
