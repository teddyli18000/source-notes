// The macOS build of the window, and the .app bundle a Mac user double clicks.
//
// Unlike the other two platforms this one cannot be made on the machine that builds
// the release: the window there is WKWebView, a framework of the operating system, so
// cgo needs the macOS SDK and a compiler that targets it, and a Linux distribution
// ships neither. The build is therefore a task that says so in the words of what to do
// about it, rather than one that lets cgo answer with a screen of link errors.
//
// What it does do here is everything that does not need the SDK: the bundle layout, the
// Info.plist, and the icon set the .icns is made from. All three are ordinary files, so
// they are made and tested on this machine, and the one step that is a Mac's own -
// iconutil - is printed for whoever runs it there.

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"sdautologin/internal/brand"
)

const (
	// darwinBundle is the directory a Mac user drags into Applications.
	darwinBundle = progName + ".app"
	// darwinBundleID is the identity macOS gives the bundle: Gatekeeper, the
	// notarisation ticket and the signing certificate's team all hang off it, so it is
	// written here once and not derived from anything that could move. The convention
	// is the reverse of a domain the project answers for, plus the program.
	darwinBundleID = "com.zqlhub.sdautologin"
	// darwinMinVersion is the oldest macOS the binary can start on, and it is the Go
	// toolchain's own floor rather than a guess: a darwin binary of this toolchain
	// carries LC_BUILD_VERSION minos 12.0.0 in its Mach-O header - see it with
	// "otool -l" on a Mac, or with any Mach-O reader anywhere. A newer toolchain
	// raises this, and this is the line the bundle would say so on.
	darwinMinVersion = "12.0"
	// darwinBinaryEnv names a binary to pack instead of building one: on a machine that
	// cannot compile for darwin it is how the bundle's layout is checked, and on a Mac
	// it is how a binary that was signed elsewhere is packed again.
	darwinBinaryEnv = "DARWIN_BINARY"
	// darwinIconsDir and darwinIconName are where the icon set goes and what the
	// bundle's Info.plist calls the .icns made from it.
	darwinIconsDir = "icon.iconset"
	darwinIconName = "icon"
)

// darwinIconSizes is the set iconutil accepts: every entry is the pixel size of one
// file in the iconset, in the order and under the names the tool documents. The @2x
// half of the table is what a Retina display picks, and it is the same file size as the
// next entry up - which is why the set cannot be made by scaling one image, and why
// brand.PNG is asked for each size instead.
var darwinIconSizes = []int{16, 32, 32, 64, 128, 256, 256, 512, 512, 1024}

// darwinIconNames are the file names of that set, one per entry of darwinIconSizes.
var darwinIconNames = []string{
	"icon_16x16.png", "icon_16x16@2x.png",
	"icon_32x32.png", "icon_32x32@2x.png",
	"icon_128x128.png", "icon_128x128@2x.png",
	"icon_256x256.png", "icon_256x256@2x.png",
	"icon_512x512.png", "icon_512x512@2x.png",
}

// darwinCCTargets are the compilers an osxcross install puts on PATH, in the order
// this task looks for them: the arm64 one first, since that is what a Mac sold today
// runs, then the x86_64 one.
var darwinCCTargets = []struct {
	cc, cxx, goarch string
}{
	{"oa64-clang", "oa64-clang++", "arm64"},
	{"o64-clang", "o64-clang++", "amd64"},
}

// taskAppDarwin builds the window for macOS and packs it into a .app bundle.
//
// It is one command on a Mac, one command with an osxcross toolchain on Linux, and a
// readable refusal everywhere else - see darwinToolchain.
func taskAppDarwin(root string) error {
	version, err := appVersion(root)
	if err != nil {
		return err
	}

	binary := os.Getenv(darwinBinaryEnv)
	if binary != "" {
		// A binary was handed over: nothing to compile, and nothing to say about
		// compilers either.
		fmt.Println("  packing " + binary + ", which " + darwinBinaryEnv + " named, without building one")
		if _, err := os.Stat(binary); err != nil {
			return fmt.Errorf("%s names %q and there is no such file: %w", darwinBinaryEnv, binary, err)
		}
	} else {
		goarch, env, err := darwinToolchain()
		if err != nil {
			return err
		}
		name := appName("darwin", "-darwin-"+goarch)
		binary = filepath.Join(root, distDir, name)
		if err := buildFor(root, "darwin", goarch, name, true, env, "-tags", webviewTag); err != nil {
			return err
		}
		fmt.Println("  runtime: WKWebView, which macOS carries; nothing is shipped beside the program")
	}

	bundle, err := packDarwinApp(root, version, binary)
	if err != nil {
		return err
	}
	// A bundle is a directory, so the size describe prints for one would be a lie about a
	// program whose real weight is the binary inside it. The path is what a reader wants
	// here anyway.
	shown, relErr := filepath.Rel(root, bundle)
	if relErr != nil {
		shown = bundle
	}
	fmt.Println("  -> " + shown + "/")

	// The one step that needs a Mac. iconutil is asked for rather than assumed, so the
	// same command finishes the bundle on the machine that has it and prints the
	// command on the one that does not.
	//
	// An .app whose .icns is missing still starts: macOS draws the generic application
	// icon, which is what a Finder window shows until the step above is run.
	iconset := filepath.Join(bundle, "Contents", "Resources", darwinIconsDir)
	icns := filepath.Join(bundle, "Contents", "Resources", darwinIconName+".icns")
	if _, err := exec.LookPath("iconutil"); err != nil {
		fmt.Printf(`
  the icon is a set of PNGs, not yet an .icns: this machine has no iconutil.
  on a Mac, finish it with:

      iconutil -c icns %q -o %q

  docs/APP-WINDOW.md carries the same command beside the rest of the macOS steps.
`, iconset, icns)
	} else if _, err := runTool("iconutil", "-c", "icns", iconset, "-o", icns); err != nil {
		return fmt.Errorf("iconutil could not make the .icns from %s: %w", iconset, err)
	} else {
		fmt.Println("  icon: " + icns)
	}
	fmt.Println("  unsigned: macOS refuses the first launch of a downloaded bundle until it is " +
		"signed and notarized - see docs/APP-WINDOW.md")
	return nil
}

// darwinToolchain is the compiler this machine would build the window with, or the
// reason there is none.
//
// The refusal is the point of the function. cgo without a darwin compiler does not say
// "you need a Mac": it says "gcc: error: unrecognized command line option '-framework'"
// and then a page of undefined symbols, which sends a reader looking for a missing
// library instead of a missing platform. Every way forward is named here, in the order
// they cost.
func darwinToolchain() (goarch string, env []string, err error) {
	if runtime.GOOS == "darwin" {
		// The host's own toolchain: the Xcode command line tools, which the go command
		// finds by itself.
		return runtime.GOARCH, []string{"CGO_ENABLED=1", "GOOS=darwin", "GOARCH=" + runtime.GOARCH}, nil
	}
	for _, t := range darwinCCTargets {
		cc, ccErr := exec.LookPath(t.cc)
		if ccErr != nil {
			continue
		}
		cxx, cxxErr := exec.LookPath(t.cxx)
		if cxxErr != nil {
			return "", nil, fmt.Errorf("found %s but not %s: an osxcross install has to carry both, and the web view is C++", t.cc, t.cxx)
		}
		return t.goarch, []string{
			"CGO_ENABLED=1", "GOOS=darwin", "GOARCH=" + t.goarch,
			"CC=" + cc, "CXX=" + cxx,
		}, nil
	}
	return "", nil, fmt.Errorf(`the macOS build needs a Mac or an osxcross toolchain, and this is %s/%s with neither: the window is cgo, and cgo for darwin needs the macOS SDK (WKWebView is a framework of the system) plus a compiler that targets it, and no Linux distribution ships those

  on a Mac:         install the Xcode command line tools (xcode-select --install), then   go run ./tools/build app-darwin
  with osxcross:    put oa64-clang/oa64-clang++ (arm64) or o64-clang/o64-clang++ (amd64) on PATH, together with the macOS SDK they were built against, then run the same command
  on this machine:  %s=<path to a binary built elsewhere> go run ./tools/build app-darwin - packs the .app bundle around that binary, which is how this bundle's layout is checked where the window cannot be compiled`,
		runtime.GOOS, runtime.GOARCH, darwinBinaryEnv)
}

// packDarwinApp writes the bundle around a binary: the layout, the Info.plist and the
// icon set. It is the half of a macOS release that needs no SDK, so it runs - and is
// tested - wherever Go does.
func packDarwinApp(root, version, binary string) (string, error) {
	bundle := filepath.Join(root, distDir, darwinBundle)
	contents := filepath.Join(bundle, "Contents")
	macOS := filepath.Join(contents, "MacOS")
	resources := filepath.Join(contents, "Resources")

	// A bundle is written whole and not merged into: a file left behind by an earlier
	// version of the layout would sit inside the thing a user drags to Applications.
	if err := os.RemoveAll(bundle); err != nil {
		return "", err
	}
	for _, dir := range []string{macOS, resources} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
	}

	// The executable keeps the program's name inside the bundle: CFBundleExecutable in
	// the Info.plist is what macOS starts, and the two have to be the same string.
	if err := copyExecutable(binary, filepath.Join(macOS, progName)); err != nil {
		return "", err
	}

	if err := os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(darwinInfoPlist(version)), 0o644); err != nil {
		return "", err
	}

	iconset := filepath.Join(resources, darwinIconsDir)
	if err := os.MkdirAll(iconset, 0o755); err != nil {
		return "", err
	}
	for i, size := range darwinIconSizes {
		png := brand.PNG(size, brand.AccentBrand)
		if len(png) == 0 {
			return "", fmt.Errorf("the %dpx icon could not be drawn", size)
		}
		if err := os.WriteFile(filepath.Join(iconset, darwinIconNames[i]), png, 0o644); err != nil {
			return "", err
		}
	}
	return bundle, nil
}

// copyExecutable writes src to dst as a program a Mac will run.
//
// It is copied rather than moved: the binary in dist/ is the thing the checksum list
// and the signature are over, and a bundle that swallowed it would leave those looking
// at a file that is gone.
func copyExecutable(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return fmt.Errorf("the binary to pack cannot be read: %w", err)
	}
	if len(data) == 0 {
		return errors.New("the binary to pack is empty")
	}
	if err := os.WriteFile(dst, data, 0o755); err != nil {
		return err
	}
	// WriteFile honours the umask, and the executable bit is the whole point here.
	return os.Chmod(dst, 0o755)
}

// darwinInfoPlist is the bundle's Info.plist for a version.
//
// The keys are the ones that make the directory a bundle (CFBundlePackageType, and an
// executable that exists under the name CFBundleExecutable names), the ones macOS asks
// of a windowed program (LSMinimumSystemVersion, NSHighResolutionCapable) and the ones
// a person reads in Finder and in About This Mac (CFBundleName,
// CFBundleShortVersionString). CFBundleVersion carries the same string: this project's
// version is a release tag, and a Mac that shows one number in two places is a Mac that
// shows the same number twice.
//
// LSUIElement keeps the program out of the Dock, where it would sit as a second icon
// beside the one the menu bar already has, with no window of its own to raise: it is a
// tray program that can be asked to open a window, not a window with a tray.
func darwinInfoPlist(version string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleIdentifier</key>
	<string>` + darwinBundleID + `</string>
	<key>CFBundleExecutable</key>
	<string>` + progName + `</string>
	<key>CFBundleName</key>
	<string>` + progName + `</string>
	<key>CFBundleDisplayName</key>
	<string>` + progName + `</string>
	<key>CFBundlePackageType</key>
	<string>APPL</string>
	<key>CFBundleIconFile</key>
	<string>` + darwinIconName + `</string>
	<key>CFBundleShortVersionString</key>
	<string>` + version + `</string>
	<key>CFBundleVersion</key>
	<string>` + version + `</string>
	<key>LSMinimumSystemVersion</key>
	<string>` + darwinMinVersion + `</string>
	<key>NSHighResolutionCapable</key>
	<true/>
	<key>LSUIElement</key>
	<true/>
</dict>
</plist>
`
}
