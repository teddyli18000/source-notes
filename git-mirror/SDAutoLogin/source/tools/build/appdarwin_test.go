// The macOS bundle, and the refusal a machine without a Mac or an osxcross toolchain
// gets.
//
// The bundle half of the task needs no SDK, so it is checked here on a Linux machine:
// the layout, the Info.plist and the icon set are the parts a Mac would otherwise be
// the first to find a mistake in, and a Mac is a machine this project's gate does not
// run on.

package main

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"sdautologin/internal/brand"
)

// packTestBundle packs a bundle around a stub binary, on this machine, into a
// directory the test owns.
func packTestBundle(t *testing.T, version string) string {
	t.Helper()
	root := t.TempDir()

	stub := filepath.Join(root, "a-binary")
	if err := os.WriteFile(stub, []byte("stub binary, not a Mach-O file"), 0o755); err != nil {
		t.Fatalf("writing the stub binary: %v", err)
	}

	bundle, err := packDarwinApp(root, version, stub)
	if err != nil {
		t.Fatalf("packing the bundle: %v", err)
	}
	if want := filepath.Join(root, distDir, darwinBundle); bundle != want {
		t.Fatalf("the bundle is %q, and a Mac installs %q", bundle, want)
	}
	return bundle
}

// The three directories a bundle is, the executable under the name the Info.plist
// starts, and an icon set iconutil can read.
func TestTheDarwinBundleIsLaidOutTheWayAMacReadsIt(t *testing.T) {
	bundle := packTestBundle(t, "9.9.9")

	exe := filepath.Join(bundle, "Contents", "MacOS", progName)
	info, err := os.Stat(exe)
	if err != nil {
		t.Fatalf("%s: %v - a bundle without its executable is a folder with an icon", exe, err)
	}
	if info.Mode().Perm()&0o111 == 0 {
		t.Errorf("%s is mode %v, and macOS starts it: it has to be executable", exe, info.Mode())
	}
	if data, err := os.ReadFile(exe); err != nil || len(data) == 0 {
		t.Errorf("the executable in the bundle is %d bytes (%v), and it has to be the binary it was packed around", len(data), err)
	}

	if _, err := os.Stat(filepath.Join(bundle, "Contents", "Info.plist")); err != nil {
		t.Errorf("Contents/Info.plist: %v - without it there is no bundle, only a directory", err)
	}

	iconset := filepath.Join(bundle, "Contents", "Resources", darwinIconsDir)
	entries, err := os.ReadDir(iconset)
	if err != nil {
		t.Fatalf("%s: %v", iconset, err)
	}
	if len(entries) != len(darwinIconNames) {
		t.Errorf("the icon set holds %d file(s), and iconutil wants %d", len(entries), len(darwinIconNames))
	}
	for i, size := range darwinIconSizes {
		data, err := os.ReadFile(filepath.Join(iconset, darwinIconNames[i]))
		if err != nil {
			t.Errorf("%s: %v", darwinIconNames[i], err)
			continue
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Errorf("%s is not a PNG iconutil could read: %v", darwinIconNames[i], err)
			continue
		}
		if b := img.Bounds(); b.Dx() != size || b.Dy() != size {
			t.Errorf("%s is %dx%d, and its name says %d", darwinIconNames[i], b.Dx(), b.Dy(), size)
		}
	}
}

// The plist has to carry the keys macOS asks of a windowed application and the ones a
// person reads. Each of them is one line in darwinInfoPlist, and a key that is dropped
// there is a bundle that misbehaves in a way Finder will not explain.
func TestTheDarwinPlistNamesWhatMacOSAsksFor(t *testing.T) {
	plist := darwinInfoPlist("9.9.9")
	for _, c := range []struct {
		key, want string
		why       string
	}{
		{"CFBundleIdentifier", darwinBundleID, "Gatekeeper and the notarisation ticket key off this, and two bundle identifiers cannot share it"},
		{"CFBundleExecutable", progName, "it is the string macOS starts inside Contents/MacOS, and it has to be the name the binary has there"},
		{"CFBundleName", progName, "it is what the menu bar and the Finder column show"},
		{"CFBundleShortVersionString", "9.9.9", "it is the version in About This Mac, and it has to be the one the release is named after"},
		{"LSMinimumSystemVersion", darwinMinVersion, "without it macOS loads the bundle without checking it can run the binary"},
		{"NSHighResolutionCapable", "<true/>", "without it the window is drawn at 1x on every Retina display"},
	} {
		if !strings.Contains(plist, "<key>"+c.key+"</key>") {
			t.Errorf("the Info.plist does not carry %s, so %s", c.key, c.why)
			continue
		}
		// The value is the element right after the key.
		at := strings.Index(plist, "<key>"+c.key+"</key>")
		if !strings.Contains(plist[at:], c.want) {
			t.Errorf("the value under %s is not %q", c.key, c.want)
		}
	}
	if !strings.HasPrefix(plist, `<?xml version="1.0"`) {
		t.Error("the Info.plist does not start with the XML declaration macOS expects of one")
	}
}

// The ten names and sizes are a table, and the table has to be the one iconutil
// documents: a set that is missing an @2x file is a set a Retina display draws at half
// the size, and iconutil refuses the directory rather than guessing.
func TestTheIconSetIsTheOneIconutilAccepts(t *testing.T) {
	want := []struct {
		name   string
		pixels int
	}{
		{"icon_16x16.png", 16}, {"icon_16x16@2x.png", 32},
		{"icon_32x32.png", 32}, {"icon_32x32@2x.png", 64},
		{"icon_128x128.png", 128}, {"icon_128x128@2x.png", 256},
		{"icon_256x256.png", 256}, {"icon_256x256@2x.png", 512},
		{"icon_512x512.png", 512}, {"icon_512x512@2x.png", 1024},
	}
	if len(darwinIconNames) != len(want) || len(darwinIconSizes) != len(want) {
		t.Fatalf("the icon set is %d names and %d sizes, and iconutil reads %d files: %q / %v",
			len(darwinIconNames), len(darwinIconSizes), len(want), darwinIconNames, darwinIconSizes)
	}
	for i, w := range want {
		if darwinIconNames[i] != w.name || darwinIconSizes[i] != w.pixels {
			t.Errorf("entry %d is %s at %dpx, and iconutil wants %s at %dpx",
				i, darwinIconNames[i], darwinIconSizes[i], w.name, w.pixels)
		}
	}
	// And the drawing code can actually produce the largest one, which is the size a
	// Finder preview asks for.
	if len(brand.PNG(1024, brand.AccentBrand)) == 0 {
		t.Error("the 1024px icon of the set cannot be drawn, so the bundle would be packed without its largest icon")
	}
}

// A machine with no Mac and no osxcross has to be told so in the words of what to do:
// cgo's own answer here is a screen of undefined symbols naming a library that is not
// missing, and it sends a reader to the wrong platform.
func TestAMachineWithoutAMacOrAnOsxcrossToolchainIsToldWhatToDo(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("this is a Mac: it can build the window, which is the other answer of the same function")
	}
	for _, c := range darwinCCTargets {
		if _, err := os.Stat(c.cc); err == nil {
			t.Skip("this machine has " + c.cc + ", so it takes the osxcross route instead of the refusal")
		}
	}

	goarch, env, err := darwinToolchain()
	if err == nil {
		t.Fatalf("a machine with neither a Mac nor an osxcross toolchain was answered %q/%q, so the build would go on and fail in cgo", goarch, env)
	}
	for _, want := range []string{"Mac", "osxcross", "Xcode", darwinBinaryEnv, "SDK"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not mention %q, so a reader has to work out what is missing: %v", want, err)
		}
	}
}

// The task has to be reachable from the listing, or the one command this file exists
// for is a command nobody finds.
func TestTheAppDarwinTaskIsListed(t *testing.T) {
	if _, ok := tasks["app-darwin"]; !ok {
		t.Fatal("the task map holds no app-darwin, so the macOS bundle cannot be made by the command the documentation names")
	}
	listed := false
	for _, name := range taskOrder {
		if name == "app-darwin" {
			listed = true
		}
	}
	if !listed {
		t.Error("taskOrder does not name app-darwin, so the usage listing leaves out the one build a Mac makes")
	}
	if !strings.Contains(tasks["app-darwin"].summary, ".app") {
		t.Errorf("the summary does not say what the task writes: %q", tasks["app-darwin"].summary)
	}
}
