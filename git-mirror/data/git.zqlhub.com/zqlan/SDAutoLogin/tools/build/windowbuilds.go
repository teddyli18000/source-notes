// The two builds that carry a window of their own, staged beside the packages.
//
// They are not packages: no package manager installs them, no format of this build
// names them, and internal/update never reads them - it picks the archive whose name
// ends in "-<goos>-<goarch>.zip" (archiveIn) and reads the release version out of
// names ending in .zip (versionIn), and neither of these names does. What they are is
// part of the release all the same, and a file a release carries is a file a reader
// has to be able to check: so they are copied next to the packages before the
// checksum list is written, and they travel under the signature with everything else.
//
// The order this file exists for is the one that makes the signature mean something.
// packages stages them and then writes the list; sign writes the same list again, in
// a process of its own, from the directory as it stands; codesign stages them a second
// time after it has signed the Windows one, and the list is written again for the last
// time by sign. A copy staged after the list was signed would be a file the signature
// does not describe, which is the fault a release must not have - so nothing stages
// them after the last sign, and the workflow keeps that order too.

package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// windowBuild is one of the files: the name a release carries it under, and the task
// that makes it, so that every message about a missing one can name the command that
// would have written it.
type windowBuild struct {
	name string
	task string
}

// windowBuilds are the window builds a release carries, for a machine of this
// platform.
//
// The one for this machine is always there: "app" builds it with the tag and cgo,
// and it is the file a reader on this platform downloads. The Windows one is
// required where this project can make it - the mingw cross compiler it needs is the
// Linux one this repository documents - and a release cut on Linux carries both, so
// both are required there. On Windows the native build is already the Windows one,
// and on macOS there is no cross compiler at all; neither platform cuts the release
// the workflow publishes, and requiring a file neither can make would be a release
// that cannot be packed at all.
// localWindowBuilds is what this machine's release carries, which is what the tasks
// stage and check.
func localWindowBuilds() []windowBuild {
	return windowBuilds(runtime.GOOS, runtime.GOARCH)
}

func windowBuilds(goos, goarch string) []windowBuild {
	builds := []windowBuild{
		{appName(goos, "-app-"+goos+"-"+goarch), "app"},
	}
	if goos == "linux" {
		builds = append(builds, windowBuild{
			appName("windows", "-app-windows-"+appWindowsArch),
			"app-windows",
		})
	}
	return builds
}

// requireWindowBuilds fails when a window build this release carries is not in dist/,
// naming the file and the task that makes it.
//
// It is a failure and not a quiet "the list describes what is here". A release short
// one of these files is a release whose download is a dead end on the platform the
// file was built for, and a list that quietly omits it is exactly the state this
// change exists to end: a file a release carries that nobody can check. A missing
// file named at the task that writes it is read in one line.
func requireWindowBuilds(root string) error {
	for _, b := range localWindowBuilds() {
		path := filepath.Join(root, distDir, b.name)
		if _, err := os.Stat(path); err != nil {
			return fmt.Errorf("%s is a file this release carries, and there is no such build in %s/: %w\n"+
				"it is packed like the packages are, so it is made first: run \"go run ./tools/build %s\", then this again",
				b.name, distDir, err, b.task)
		}
	}
	return nil
}

// stageWindowBuilds copies the window builds of this release into dist/packages,
// where the checksum list and its signature are written, and reports whether it wrote
// anything.
//
// The copy is what makes the list and the signature describe them with no second
// mechanism: the list is written from the files of that one directory, the check that
// holds the directory against the list reads the same files, and "sha256sum -c" run
// where the list is finds them there. Whether anything was written is answered for
// the one caller that needs it - codesign, whose re-staging must not be paid for by a
// list written again when nothing changed.
func stageWindowBuilds(root string) (bool, error) {
	changed := false
	for _, b := range localWindowBuilds() {
		wrote, err := stageWindowBuild(root, b.name)
		if err != nil {
			return false, err
		}
		changed = changed || wrote
	}
	return changed, nil
}

// restageWindowBuilds copies whatever window build is in dist/, for a caller that
// signs one and has to put the signed file where the release carries it: a tree with
// no window build in it has nothing to stage, which is not a fault here - codesign
// runs on trees that were never built for a window.
func restageWindowBuilds(root string) (bool, error) {
	changed := false
	for _, b := range localWindowBuilds() {
		if _, err := os.Stat(filepath.Join(root, distDir, b.name)); err != nil {
			continue
		}
		wrote, err := stageWindowBuild(root, b.name)
		if err != nil {
			return false, err
		}
		changed = changed || wrote
	}
	return changed, nil
}

// stageWindowBuild writes one window build into the packages directory, and says
// whether the copy there is now different from what it was. The mode is 0755, since
// this is a program: the packages beside it are data a manager unpacks.
func stageWindowBuild(root, name string) (bool, error) {
	from := filepath.Join(root, distDir, name)
	want, err := os.ReadFile(from)
	if err != nil {
		return false, fmt.Errorf("%s: %w", describe(root, from), err)
	}
	dir := filepath.Join(root, distDir, pkgDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	to := filepath.Join(dir, name)
	if have, err := os.ReadFile(to); err == nil && bytes.Equal(have, want) {
		return false, nil
	}
	if err := os.WriteFile(to, want, 0o755); err != nil {
		return false, err
	}
	fmt.Printf("  -> %s (the window build, beside the packages and under the same list)\n", describe(root, to))
	return true, nil
}

// isWindowBuild reports whether a file name in the release directory is one of these
// builds, read the one way this package reads names.
func isWindowBuild(name string) bool {
	a, ok := artifactOf(name)
	return ok && a.format == appFormat
}

// verifyWindowBuild holds one window build in the release directory against the file
// this build made in dist/, and is what the verify task asks about it.
//
// A digest in the signed list says the file is the one the list was written over; it
// cannot say the file is the one this tree built, because the list is written from
// whatever is in the directory. The comparison with dist/ is the same statement the
// Windows archives are held to - an archive carries the build in dist/, and verify
// reads the member out and compares it - so the two kinds of file a release carries
// are checked the same way.
//
// It answers the form the per-format checks answer in: a note for a machine that
// cannot look, and an error for a file that is wrong. Nothing here needs a tool, so
// the note is never used.
func verifyWindowBuild(root, path string) (string, error) {
	name := filepath.Base(path)
	built := filepath.Join(root, distDir, name)
	want, err := os.ReadFile(built)
	if err != nil {
		return "", fmt.Errorf("%s is in %s/ and there is no %s in %s/ to hold it against: "+
			"a release carries the build this tree made, so build it first (go run ./tools/build %s), "+
			"then pack and verify again: %w",
			name, pkgDir, name, distDir, taskForWindowBuild(name), err)
	}
	have, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if !bytes.Equal(have, want) {
		return "", fmt.Errorf("%s in %s/ is %s and the build in %s/ is %s: "+
			"the file a release carries is the one this tree built, so run packages again",
			name, pkgDir, sha256Hex(have), distDir, sha256Hex(want))
	}
	fmt.Printf("  ok  %s is the window build in %s/\n", name, distDir)
	return "", nil
}

// taskForWindowBuild names the task that writes one of these files, for a message
// that has to say what to run. A name of no window build gets the pair.
func taskForWindowBuild(name string) string {
	for _, b := range localWindowBuilds() {
		if b.name == name {
			return b.task
		}
	}
	return "app"
}
