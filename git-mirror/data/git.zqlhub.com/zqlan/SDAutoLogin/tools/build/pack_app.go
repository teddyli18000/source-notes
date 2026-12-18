// The Linux package that carries the window build.
//
// A release has two kinds of Linux package. The plain one is what it has always
// carried: the build without the tray, linked statically, and the service runs it.
// The -app one is the same program with the webview tag, so it draws the settings
// page in a window of its own - and that build is cgo and links WebKitGTK, which is
// what its dependency line declares and what the plain package has none of.
//
// It is a package of its own rather than a second file inside the plain one, for two
// reasons. A machine that runs the service would otherwise be made to install a web
// view and its whole dependency stack, which it never uses; and the plain packages
// are already published, so touching one of them in place changes the bytes behind a
// name every installed copy has been offered. An alternative build of one program
// gets a name of its own instead.
//
// The two install the same /usr/bin/SDAutoLogin, so the -app package conflicts with
// the plain one and replaces it: a machine has one of the two, and which one it has
// is a choice about what draws the settings page.

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// appPkgSuffix is what the window package adds to the name of the program, in the
// package name and in the file name: sdautologin-app, and
// sdautologin-app_1.3.3-1_amd64.deb for the Debian one.
const appPkgSuffix = "-app"

// pkgVariant is one of the two Linux packages a release carries.
type pkgVariant struct {
	// name is what the package calls itself, and the front of the file name.
	name string
	// window is true for the build that carries a web view: it is the one with a
	// dependency line, and the one that conflicts with the plain package.
	window bool
}

var (
	serviceVariant = pkgVariant{name: pkgName}
	windowVariant  = pkgVariant{name: pkgName + appPkgSuffix, window: true}
)

// The run-time dependency of the window package, as each format spells it, and where
// the names come from:
//
//	deb    libwebkit2gtk-4.1-0 is the package of libwebkit2gtk-4.1.so.0 on Ubuntu
//	       24.04 and Debian 13 - the library this build links, which the dev package
//	       the build needs depends on. GTK 3 is libgtk-3-0, renamed libgtk-3-0t64 by
//	       the 64-bit time_t transition on Ubuntu 24.04 and Debian 13; the two
//	       provide the same libgtk-3.so.0, so the deb asks for either.
//	rpm    the sonames, with the capability rpm generates for every shared library a
//	       package installs. Fedora ships them in webkit2gtk4.1 and gtk3, openSUSE in
//	       libwebkit2gtk-4_1-0 and libgtk-3-0, so a package name would be right on one
//	       family and unresolvable on the other. Both names are written down in
//	       docs/DEPLOYMENT.md, for a reader who wants to install them by hand.
//	pacman webkit2gtk-4.1 and gtk3, the names in Arch's extra repository.
var (
	debWindowDepends    = []string{"libwebkit2gtk-4.1-0", "libgtk-3-0 | libgtk-3-0t64"}
	rpmWindowRequires   = []string{"libwebkit2gtk-4.1.so.0()(64bit)", "libgtk-3.so.0()(64bit)"}
	pacmanWindowDepends = []string{"webkit2gtk-4.1", "gtk3"}
)

// windowPackageTarget is the build a -app package carries, and whether this machine
// made one: the cgo build is not cross compiled here, so it is this machine's own
// architecture or nothing at all.
func windowPackageTarget(root string) (target, bool) {
	if runtime.GOOS != "linux" {
		return target{}, false
	}
	t := target{goos: "linux", goarch: runtime.GOARCH, app: true, tags: webviewTag}
	if _, err := os.Stat(filepath.Join(root, distDir, t.name())); err != nil {
		return target{}, false
	}
	return t, true
}

// noWindowPackage is what a packer says when the window build is not there: the task
// that makes it is named, and no package is written, rather than a package of a file
// that does not exist.
func noWindowPackage(format string) {
	fmt.Printf("  --  no %s package of the window build: %s/ has no %s (run \"go run ./tools/build app\" first)\n",
		format, distDir, appName("linux", "-app-linux-"+runtime.GOARCH))
}
