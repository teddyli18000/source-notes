// Command build is the task runner for this repository. Every build flag lives
// here, so the wrapper scripts and the CMake targets repeat no command line of
// their own. It uses the standard library only, so it builds offline the same
// way on Windows, Linux and macOS.
//
//	go run ./tools/build            list the tasks
//	go run ./tools/build build      build for this platform
package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	// progName is the program name, and the name of every file the build writes
	// and of every package it makes.
	progName = "SDAutoLogin"
	// mainPkg is the entry point package. Everything else is a library under
	// internal/, so the build has to name it explicitly.
	mainPkg = "./cmd/SDAutoLogin"
	// distDir holds everything the build produces, keeping executables out of the
	// repository root.
	distDir = "dist"
	// The generated resources belong to the winres package, next to the files they
	// are made from: the linker picks up a .syso only from a package being built,
	// so these are not under distDir.
	iconPath  = "winres/icon.ico"
	resPrefix = "winres/rsrc"
	resConfig = "winres/winres.json"
	// winresVersion is pinned so regenerating the resources is reproducible.
	winresVersion = "github.com/tc-hib/go-winres@v0.3.3"

	// versionVar and commitVar are the variables the linker writes the release
	// into. The path has to be the full one of the package holding them, and -X
	// cannot set a constant.
	versionVar = "sdautologin/internal/app.Version"
	commitVar  = "sdautologin/internal/app.Commit"
	// updaterVersionVar is the same version written where the updater can read
	// it: the updater holds a release against the version of the running program,
	// and it cannot read internal/app, which is the package that imports it. A
	// build that is not linked with this refuses to install anything, so a -X
	// that names nothing is a program that does not update itself rather than one
	// that updates without checking.
	updaterVersionVar = "sdautologin/internal/update.BuildVersion"

	// notrayTag is the build tag of the builds that leave the tray out. Every
	// package is built from one: a router, a container or a server has no desktop
	// session to put an icon in.
	notrayTag = "notray"

	// webviewTag is the build tag of the one build that carries a window of its
	// own: it is what selects internal/platform/window_webview.go, and the vendored
	// web view that file links against needs cgo on every platform it supports. No
	// build of the matrix takes it - a cgo build cannot be cross compiled here, and
	// on Linux it is dynamically linked - so it is the "app" task that does.
	webviewTag = "webview"
)

type task struct {
	summary string
	run     func(root string) error
}

// taskOrder keeps the listing stable, a map is not ordered.
var taskOrder = []string{"build", "console", "app", "app-windows", "app-darwin", "all", "packages", "verify", "codesign", "windows", "openwrt", "deb", "rpm", "pacman", "icon", "resources", "version", "keygen", "sign", "taggate", "test", "test-long", "run", "clean"}

var tasks = map[string]task{
	"build":       {"build for this platform into dist/", taskBuild},
	"console":     {"build the console variant of this platform into dist/", taskConsole},
	"app":         {"build the window of this platform into dist/, with cgo and the webview tag", taskApp},
	"app-windows": {"cross compile the Windows window with mingw-w64 into dist/, WebView2 inside", taskAppWindows},
	"app-darwin":  {"build the macOS window on a Mac or with osxcross, and pack dist/SDAutoLogin.app", taskAppDarwin},
	"all":         {"cross compile the Windows and Linux builds into dist/", taskAll},
	"packages":    {"pack every format into dist/packages/", taskPackages},
	"verify":      {"check every package with its own tool, and pack again", taskVerify},
	"codesign":    {"sign the Windows builds and their archives, if a certificate is configured", taskCodesign},
	"windows":     {"pack the Windows builds and their install manifests", taskWindows},
	"openwrt":     {"pack the MIPS builds for OpenWrt into dist/packages/", taskOpenwrt},
	"deb":         {"pack the Debian packages into dist/packages/", taskDeb},
	"rpm":         {"pack the RPM packages into dist/packages/", taskRpm},
	"pacman":      {"pack the Arch packages into dist/packages/", taskPacman},
	"icon":        {"redraw winres/icon.ico from the drawing code", taskIcon},
	"resources":   {"regenerate the Windows resource file with go-winres", taskResources},
	"version":     {"print the version this tree builds, as every format spells it", taskVersion},
	"keygen":      {"make the key the releases are signed with", taskKeygen},
	"sign":        {"sign the checksum list of the packages just built", taskSign},
	"taggate":     {"check that the tag names the tip of main, before anything is signed", taskTagGate},
	"test":        {"the quiet gate: format, vet and build every published target, the systems outside the matrix and the 386 tests, test under the race detector, then the webview-tagged tests where this machine can build them", taskTest},
	"test-long":   {"the whole gate and the tests it skips: the idle subscription measurement, which costs 30s; this is the one CI and a release run", taskTestLong},
	"run":         {"build and start the program", taskRun},
	"clean":       {"remove the built executables, keeping settings and logs", taskClean},
}

// taskPackages packs every format a release publishes. Each format builds the
// binaries it wants, and one another format already built comes out of the
// toolchain cache. The list is spelled out: the task map holds this function.
func taskPackages(root string) error {
	// The window builds first, and required: a release carries them, so a directory
	// packed without them is a release short two downloads for a machine with no
	// browser - and one that says so here is read in a line rather than found by a
	// reader on another platform. They are staged into dist/packages before anything
	// is packed, so that the list written at the end describes them from the same
	// directory as the packages and nothing has to be appended to it afterwards: a
	// list written again after it was signed is a release carrying a signature over
	// bytes that are no longer there.
	if err := requireWindowBuilds(root); err != nil {
		return err
	}
	if _, err := stageWindowBuilds(root); err != nil {
		return err
	}

	formats := []struct {
		name string
		run  func(string) error
	}{
		{"windows", taskWindows},
		{"openwrt", taskOpenwrt},
		{"deb", taskDeb},
		{"rpm", taskRpm},
		{"pacman", taskPacman},
	}
	for _, f := range formats {
		fmt.Printf("-- %s\n", f.name)
		if err := f.run(root); err != nil {
			return err
		}
	}
	// The digests of everything written here go next to it, as the one file that
	// says what a release contains.
	return writeChecksums(root)
}

func main() {
	root, err := repoRoot()
	if err != nil {
		fmt.Fprintln(os.Stderr, "build:", err)
		os.Exit(1)
	}

	name := ""
	if len(os.Args) > 1 {
		name = os.Args[1]
	}
	if name == "" || name == "help" || name == "-h" || name == "--help" {
		usage()
		return
	}
	t, ok := tasks[name]
	if !ok {
		fmt.Fprintf(os.Stderr, "build: unknown task %q\n\n", name)
		usage()
		os.Exit(2)
	}

	fmt.Printf("== %s: %s\n", name, t.summary)
	if err := t.run(root); err != nil {
		fmt.Fprintf(os.Stderr, "== %s failed: %v\n", name, err)
		os.Exit(1)
	}
	fmt.Printf("== %s done\n", name)
}

func usage() {
	fmt.Print("Usage: go run ./tools/build [task]\n\nTasks:\n")
	for _, name := range taskOrder {
		// Wide enough for the longest name in the list, which is "app-windows": a name
		// that is longer than the column pushes its own summary out of line.
		fmt.Printf("  %-12s %s\n", name, tasks[name].summary)
	}
	fmt.Print("\nPaths:\n" +
		"  output   " + distDir + "/\n" +
		"  packages " + distDir + "/" + pkgDir + "/\n" +
		"  icon     " + iconPath + "\n" +
		"  resource " + resPrefix + "_<platform>.syso\n")
}

// repoRoot walks up from the working directory until it finds go.mod, so the
// tasks also work from a build directory such as the one CMake creates.
func repoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no go.mod found above %s", dir)
		}
		dir = parent
	}
}

// appName is the file name of the executable for a target system, where suffix
// distinguishes the variants of one platform.
func appName(goos, suffix string) string {
	name := progName + suffix
	if goos == "windows" {
		name += ".exe"
	}
	return name
}

func taskBuild(root string) error {
	return buildFor(root, runtime.GOOS, runtime.GOARCH, appName(runtime.GOOS, ""), true, nil)
}

func taskConsole(root string) error {
	// Without -H=windowsgui the program keeps the console it was started from,
	// as a script or a service wants. On the other systems the executable is a
	// console program either way, so this is the same build.
	return buildFor(root, runtime.GOOS, runtime.GOARCH, appName(runtime.GOOS, "-console"), false, nil)
}

// appPkgConfig is what the Linux window asks pkg-config for, in the order the
// vendored cgo directive asks for it. The second name is the locally patched one -
// see vendor/PATCHES.md - and the pair is used by the check below and by its failure
// message, so the two cannot drift apart.
var appPkgConfig = []string{"gtk+-3.0", "webkit2gtk-4.1"}

// appRuntimeDeps are the packages a Linux user has to have for the app build to
// start. They are read off a build made here and not guessed: ldd of it lists
// libwebkit2gtk-4.1.so.0 and libgtk-3.so.0, and dpkg -S names these packages for
// them. The GTK 3 runtime of Ubuntu 24.04 and later is libgtk-3-0t64 - the 64-bit
// time_t transition - and provides the same libgtk-3.so.0, so a package of this
// build wants "libgtk-3-0 | libgtk-3-0t64" and both are named here.
var appRuntimeDeps = []string{"libwebkit2gtk-4.1-0", "libgtk-3-0"}

// taskApp builds the one build that carries a window of its own: the same program
// with the webview tag, which is what selects internal/platform/window_webview.go,
// and with cgo on, which the vendored web view needs on every platform it supports.
//
// It is a task and not a row of targets(), and the difference matters to what a
// release is: a cgo build cannot be cross compiled from here - Windows wants
// x86_64-w64-mingw32-g++, macOS a Mac - and on Linux it is dynamically linked, so
// every package made from it would carry runtime dependencies the static builds
// behind "packages" declare none of. So what a release publishes is unchanged, and
// this is the build someone makes who wants the page in a window of its own instead
// of in a browser.
func taskApp(root string) error {
	goos, goarch := runtime.GOOS, runtime.GOARCH
	switch goos {
	case "linux", "windows", "darwin":
	default:
		return fmt.Errorf("no web view on %s: the vendored webview_go implements linux, darwin and windows", goos)
	}
	if goos == "linux" {
		// Asked here rather than left to cgo, because the go command's own message
		// names the pkg-config module and not the package that provides it:
		// "Package webkit2gtk-4.1 was not found" sends a reader looking for a
		// webkit2gtk-4.1 package, and there is no such package - it is
		// libwebkit2gtk-4.1-dev. The patch in vendor/PATCHES.md is why 4.1 is the
		// name at all, and a system that has only 4.0 fails here rather than in cgo.
		if err := checkPkgConfig(root, appPkgConfig); err != nil {
			return err
		}
	}
	name := appName(goos, "-app-"+goos+"-"+goarch)
	env := []string{"CGO_ENABLED=1", "GOOS=" + goos, "GOARCH=" + goarch}
	if err := buildFor(root, goos, goarch, name, true, env, "-tags", webviewTag); err != nil {
		return err
	}
	if goos == "linux" {
		fmt.Printf("  runtime: %s\n", strings.Join(appRuntimeDeps, ", "))
	}
	return nil
}

// checkPkgConfig fails readably when pkg-config cannot find the modules a build
// links against: what is missing is a development package, and saying so costs one
// command where the alternative is a reader decoding a pkg-config search path.
func checkPkgConfig(root string, modules []string) error {
	args := append([]string{"--exists"}, modules...)
	cmd := exec.Command("pkg-config", args...)
	cmd.Dir = root
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("pkg-config cannot find %s: install libwebkit2gtk-4.1-dev, "+
			"libgtk-3-dev and pkg-config, which are what the window links against "+
			"(vendor/PATCHES.md says why it is 4.1): %v %s",
			strings.Join(modules, " "), err, strings.TrimSpace(out.String()))
	}
	return nil
}

// target is one of the builds this repository publishes.
type target struct {
	goos, goarch string
	// variant is how the file name spells the architecture where GOARCH is not
	// precise enough on its own.
	variant string
	// extraEnv goes into the environment on top of GOOS and GOARCH: arm does not
	// say which instruction set it is for, and mips does not say whether the board
	// has a floating point unit.
	extraEnv []string
	// tags are the build tags to build with, empty for none.
	tags string
	// app marks the build that carries a window of its own. It is not a row of
	// targets(): a cgo build is not cross compiled here, so the window build is the
	// one this machine made, and a package that carries it is made for this
	// machine's architecture only. See pack_app.go.
	app bool
}

// archName is the architecture as the file name spells it.
func (t target) archName() string {
	if t.variant != "" {
		return t.variant
	}
	return t.goarch
}

// name is the file name this target is built to, inside dist/. The window build has
// "app" in its name: a release carries it beside the plain build of the same
// machine, and the name is the only thing that tells the two apart.
func (t target) name() string {
	if t.app {
		return appName(t.goos, "-app-"+t.goos+"-"+t.archName())
	}
	return appName(t.goos, "-"+t.goos+"-"+t.archName())
}

// env is the environment this target is built in, on top of the process one.
func (t target) env() []string {
	return append([]string{"GOOS=" + t.goos, "GOARCH=" + t.goarch, "CGO_ENABLED=0"}, t.extraEnv...)
}

// buildArgs are what go build needs for this target beyond the arguments
// buildFor always passes.
func (t target) buildArgs() []string {
	if t.tags == "" {
		return nil
	}
	return []string{"-tags", t.tags}
}

func buildTarget(root string, t target) error {
	return buildFor(root, t.goos, t.goarch, t.name(), true, t.env(), t.buildArgs()...)
}

// targets is every build this repository publishes: the Windows one to double
// click, the Linux one for a server and its command line, and the small ones a
// router or an embedded board has room for, the 64 bit builds first. Each Linux
// build is made twice, the second without the tray, by far the largest thing
// the binary can do without.
func targets() []target {
	base := []target{
		{goos: "windows", goarch: "amd64"},
		{goos: "windows", goarch: "arm64"},
		{goos: "windows", goarch: "386"},
		{goos: "linux", goarch: "amd64"},
		{goos: "linux", goarch: "arm64"},
		{goos: "linux", goarch: "386"},
		{goos: "linux", goarch: "arm", variant: "armv7", extraEnv: []string{"GOARM=7"}},
		// Most routers have no floating point unit, so these are softfloat
		// builds. Both byte orders are here because the boards are: Atheros
		// (ath79, ar71xx) is big endian, MediaTek (ramips, mt76x8) little endian.
		{goos: "linux", goarch: "mips", variant: "mips-softfloat", extraEnv: []string{"GOMIPS=softfloat"}},
		{goos: "linux", goarch: "mipsle", variant: "mipsle-softfloat", extraEnv: []string{"GOMIPS=softfloat"}},
	}

	all := make([]target, 0, 2*len(base))
	all = append(all, base...)
	for _, t := range base {
		if t.goos != "linux" {
			continue
		}
		t.variant = t.archName() + "-notray"
		t.tags = notrayTag
		all = append(all, t)
	}
	return all
}

// platformCheck is one system outside the release matrix, and the packages that are
// compiled for it.
//
// Packages and not the program: what lives behind a platform constraint is the
// platform's own code, and both entries below are where a build that failed for two
// passes lived. A build of ./cmd/SDAutoLogin for darwin would also need cgo, for the
// vendored tray backend, and would fail for a reason that is not a fault in the
// sources.
type platformCheck struct {
	goos, goarch string
	packages     []string
}

// outsideTheMatrix are the systems the program says it runs on and publishes no
// build for.
//
// README names three of them and the release matrix has two: macOS is a system the
// tray runs on, and nothing compiled it. That is how a call into a syscall only Linux
// has survived for two passes in a file selected by `!windows`: the gate asked
// targets(), and targets() has no darwin in it.
//
// darwin is the system the README names. freebsd stands for the rest of the
// `!windows` branch, which is where that fault lived and where the getxattr path is
// the same on every BSD, so one of them is built rather than all four.
//
// The two packages are the two places a platform's own code had no compiler looking
// at it: internal/config, whose access-list check was in a `!windows` file, and
// internal/term, whose terminal settings were in `cmd` - a package no cross compiler
// reaches for darwin, because the tray backend it also holds needs cgo.
var outsideTheMatrix = []platformCheck{
	{"darwin", "arm64", []string{"./internal/config", "./internal/term"}},
	{"freebsd", "amd64", []string{"./internal/config", "./internal/term"}},
}

// env is the environment one of them is compiled in: the environment a target of the
// matrix is compiled in, minus the tags, since a package has no tray to leave out.
func (p platformCheck) env() []string {
	return []string{"CGO_ENABLED=0", "GOOS=" + p.goos, "GOARCH=" + p.goarch}
}

// taskAll builds every target of the matrix into dist/.
func taskAll(root string) error {
	for _, t := range targets() {
		if err := buildTarget(root, t); err != nil {
			return err
		}
	}
	// The macOS tray needs cgo, so it cannot be cross compiled from here.
	if runtime.GOOS == "darwin" {
		return buildFor(root, "darwin", runtime.GOARCH, appName("darwin", "-darwin-"+runtime.GOARCH), true, nil)
	}
	fmt.Println("  note: the macOS build needs cgo, build it on macOS")
	return nil
}

// ldflagsFor is what the linker needs to write the release into the program:
// the version from the git tag the checkout is at, and the commit it was built
// from. The version is read here, since a program cannot read the tag it was
// built at.
func ldflagsFor(root string, gui bool, goos string) (string, error) {
	version, err := appVersion(root)
	if err != nil {
		return "", err
	}

	flags := "-s -w"
	if gui && goos == "windows" {
		flags += " -H=windowsgui"
	}
	flags += " -X " + versionVar + "=" + version
	flags += " -X " + updaterVersionVar + "=" + version
	if commit := appCommit(root); commit != "" {
		flags += " -X " + commitVar + "=" + commit
	}
	return flags, nil
}

// buildFor builds one target into dist/. moreArgs are extra arguments for go
// build, such as a build tag.
func buildFor(root, goos, goarch, name string, gui bool, env []string, moreArgs ...string) error {
	flags, err := ldflagsFor(root, gui, goos)
	if err != nil {
		return err
	}
	out := filepath.Join(root, distDir, name)
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	args := append([]string{"build", "-trimpath", "-buildvcs=false", "-ldflags", flags}, moreArgs...)
	args = append(args, "-o", out, mainPkg)
	if err := runGo(root, env, args...); err != nil {
		return err
	}
	fmt.Printf("  -> %s\n", describe(root, out))
	return nil
}

func taskIcon(root string) error {
	// The generator carries a build tag that keeps it out of the normal build,
	// so it is run by file name.
	return runGo(root, nil, "run", "tools/icogen/main.go", iconPath)
}

// winresEnv is the environment the resource generator runs in.
//
// go-winres is not a dependency of the program: it is not in go.mod, not in
// go.sum and not in vendor/, so this is the one task that reaches the network
// for a tool. What it downloads is asked of the checksum database, and the two
// settings that turn that verification off are cleared here, so a proxy or a
// mirror cannot answer with a module that is not the one the version names.
// GOFLAGS carries the module mode, since the vendor directory of this module
// cannot resolve a tool that is not in it.
func winresEnv() []string {
	return []string{
		"GOFLAGS=-mod=mod",
		"GOSUMDB=sum.golang.org",
		"GONOSUMDB=",
		"GOPRIVATE=",
	}
}

func taskResources(root string) error {
	// It writes one rsrc_windows_<arch>.syso per architecture, and the version
	// goes on the command line so that winres.json holds no number to go stale.
	// The generated files are committed and no release step runs this task, so a
	// release is built from what the repository holds; run it only when the
	// resources are meant to change.
	version, err := appVersion(root)
	if err != nil {
		return err
	}
	return runGo(root, winresEnv(), "run", winresVersion, "make",
		"--in", resConfig, "--out", resPrefix, "--arch", "amd64,arm64,386",
		"--file-version", version, "--product-version", version)
}

// taskVersion prints the version of the tree and the spelling each format is
// named with, one per line as name=value. A caller that has to know the name of
// a package asks here rather than working the version out a second time: the
// spellings differ per format, and that rule copied into a workflow is a copy
// that goes stale the next time one of them changes.
func taskVersion(root string) error {
	report, err := versionReport(root)
	if err != nil {
		return err
	}
	fmt.Print(report)
	return nil
}

// versionReport is the text of that task. The workflow reads the deb= line out
// of it to find the package it expects, so the shape is a contract and a test
// holds it.
func versionReport(root string) (string, error) {
	rel, err := packageVersion(root)
	if err != nil {
		return "", err
	}
	version, release := rel.rpm()
	return fmt.Sprintf("tag=%s\ndeb=%s\npacman=%s\nrpm=%s-%s\n",
		rel.tag, rel.deb(), rel.pacman(), version, release), nil
}

// archTestPkg is the package whose 386 build has code of its own: the peer
// credentials of a unix socket, read through socketcall(2) on that architecture,
// which is what the gate's one executed test step is about.
const archTestPkg = "./internal/platform"

func taskTest(root string) error {
	// report keeps what this gate could not run. It is printed at the end, because a
	// green run that skipped a step is a different thing from a green run that did
	// not: see webviewgate.go.
	report := &gateReport{}

	// gofmt first, since it is the cheapest and it is a property of the whole tree: the
	// version of a release is read out of the sources, and a file the formatter would
	// rewrite is a file two people are about to disagree about. The workflow has always
	// run this on a tag; a branch was checked by hand, which meant a machine that had
	// not run it found out at the tag. It is here so both entry points ask the same
	// question, and "gofmt -l prints and exits 0" is why the list decides, not the exit
	// code.
	if err := checkFormatted(root); err != nil {
		return err
	}
	if err := runGo(root, nil, "vet", "./..."); err != nil {
		return err
	}
	// Every source file is type checked for every target this repository publishes,
	// which is more than the one build below does: a build leaves out the test files,
	// and a test file is where a platform's own behaviour is written down. vet compiles
	// them, so a test that names something only some architecture has - a termios field,
	// a socket constant, a file type - is found here rather than on the machine it was
	// written for. The Windows sources are the case that cost this project a real
	// defect: a directory was checked for privacy by reading its mode bits, which every
	// NTFS directory reports as 0777, so the check passed a directory every account
	// could read. That one compiled and linked; vet said nothing and nothing ran it,
	// which is a gap a Windows runner closes and this cannot.
	//
	// CGO is off because there is no C toolchain for another platform here, and one is
	// not needed: the whole program is pure Go once the platform's files are selected.
	// macOS is left out on purpose: the vendored systray backend there is cgo only, so
	// it cannot be type checked from Linux.
	//
	// To run the Windows tests by hand, from a Linux checkout:
	//   CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go test -c -o x.exe ./internal/config/
	// then run x.exe on a Windows machine in a directory it can write to
	// (Go refuses to start an executable found by a relative name, so invoke it
	// as .\x.exe from the directory that holds it).
	for _, t := range targets() {
		if err := runGo(root, t.env(), "vet", "./..."); err != nil {
			return fmt.Errorf("%s/%s does not vet, or one of its test files does not compile: %w",
				t.goos, t.archName(), err)
		}
	}
	// Every target this repository publishes is compiled here, not only the one
	// this machine runs. `go build ./...` compiles the host's architecture and says
	// nothing about the other eight, and the difference has already cost this
	// project a release: linux/386 did not compile for two passes, because the
	// 32-bit x86 kernel has no SYS_GETSOCKOPT and reaches every socket call
	// through socketcall(2). Every gate above passed, and the next tag would have
	// stopped at that artefact without saying why.
	//
	// The output goes to the null device: the question here is whether the sources
	// compile for each target, and the task that writes the files is `packages`.
	for _, t := range targets() {
		args := append([]string{"build", "-o", os.DevNull}, t.buildArgs()...)
		if err := runGo(root, t.env(), append(args, "./cmd/SDAutoLogin")...); err != nil {
			return fmt.Errorf("%s/%s does not build: %w", t.goos, t.archName(), err)
		}
	}

	// The systems the program says it runs on and ships no build for, which is a
	// different list from the one above and was not checked at all: see
	// outsideTheMatrix for what that cost. It runs after the matrix, so a fault in
	// what a release ships is reported before a fault in what it merely supports, and
	// before the race test, which is the slowest step here.
	//
	// A failure names the system and the package, because "does not compile" without
	// either is the message this step replaces: the fault it was written for was
	// invisible for two passes, and a run that said only that would have sent whoever
	// read it to the wrong platform.
	for _, p := range outsideTheMatrix {
		for _, pkg := range p.packages {
			if err := runGo(root, p.env(), "build", "-o", os.DevNull, pkg); err != nil {
				return fmt.Errorf("%s/%s does not build: %s: %w", p.goos, p.goarch,
					strings.TrimPrefix(pkg, "./"), err)
			}
		}
	}

	// The one architecture whose own code no host test reaches, and whose build says
	// nothing about whether it works. 32-bit x86 has no getsockopt(2) - every socket
	// call goes through socketcall(2) - so internal/platform has a file of its own for
	// it, and the difference between the right field of that answer and the wrong one
	// is a machine that refuses every connection or one that signs every connection
	// out. A build catches neither: reading the process id instead of the uid compiles.
	//
	// So the tests are run, not compiled: -count=1, since a cached answer is not an
	// answer to "what does this binary do now". The binary is 32-bit x86 and this runs
	// it through the kernel's IA32 emulation, which is what Linux has carried for
	// years and what the machine this was written on does ("GOARCH=386 go test
	// ./internal/platform/" answers ok there); a host without it fails here with the
	// kernel's own words rather than passing quietly.
	//
	// -short, because a test of this package measures the cost of an idle netlink
	// subscription over two fifteen-second arms, and this is one of the two runs that
	// used to pay those thirty seconds: the other is the race run at the end. Neither
	// of them is where that answer is wanted - see taskTestLong, which runs it once,
	// on the host, and fails when its measurement is missing from the output - and
	// thirty seconds twice is most of what this gate cost a change to the check loop.
	if err := runGo(root, []string{"CGO_ENABLED=0", "GOOS=linux", "GOARCH=386"},
		"test", "-count=1", "-short", archTestPkg); err != nil {
		return fmt.Errorf("linux/386 does not pass its tests: %s: %w",
			strings.TrimPrefix(archTestPkg, "./"), err)
	}

	// Under the race detector, which needs cgo and a C compiler. A field the
	// check loop reads while a restart writes it passes a plain run and shows up
	// only here, and the settings page reaches that path from two tabs at once.
	// -count=1 is not about caching the answers: it is what stops the go command
	// passing -test.testlogfile, and that file is written by the testing package
	// while a test in internal/config holds RLIMIT_FSIZE down to 64 bytes to make
	// a write fail. The two meet and the log write fails with EFBIG, at random,
	// only on the runs the go command decided were cacheable.
	//
	// -short for the same reason as the 386 run above: the one measurement that
	// spends thirty seconds of a wall clock is run by taskTestLong, not here twice.
	if err := runGo(root, nil, "test", "-race", "-count=1", "-short", "./..."); err != nil {
		return err
	}

	// The half of the tree that only exists behind the webview tag, which nothing
	// above compiles: every other step here builds with CGO_ENABLED=0 and no tags, so
	// the window and the tray's opener behind the tag can break without anything this
	// gate looks at changing. webviewgate.go holds the step, what the machine has to
	// have for it, and what a machine that cannot run it says instead.
	if err := report.webviewTests(root); err != nil {
		return err
	}

	// Last, and on every run: what this gate did not cover.
	report.summary(os.Stdout)
	return nil
}

// longTest is a test the quiet gate skips through testing.Short(), and the line that
// test prints when it has really measured something.
//
// The marker is not decoration. A run that starts a test cannot tell a test that
// asserted something from one whose body was emptied - both report PASS - and the
// thirty seconds a mutation like that saves are worth less than the guard that would be
// gone without a word. So this gate asks for the line, and a test that printed no
// measurement is a red gate however it exited.
//
// A test that skips under -short belongs in this list, or the long gate does not run
// it: the skip is what takes it out of the quiet gate, and this table is the only place
// that puts it back.
var longTests = []struct {
	name   string
	marker string
}{
	{
		// The cost of an idle netlink subscription, measured as the difference between
		// two arms of the same process: see internal/platform/netchange_linux_test.go.
		name:   "TestLinuxNetworkChangesCostsNothingWhileTheNetworkIsQuiet",
		marker: "watched in each of two arms",
	},
}

// taskTestLong is the gate CI and a release run: everything the quiet gate runs, and
// then the tests it skips.
//
// The split is about one measurement in internal/platform - thirty seconds of wall
// clock, and the gate used to pay it twice over, once through the linux/386 run of the
// package and once through the race run - which was most of a gate of about eighty
// seconds. A change to the check loop therefore waited a minute before it was told
// anything, and that is the price that gets a guard deleted rather than paid.
//
// Nothing is weakened by the split: this task is the quiet gate plus what it skipped,
// run without -short, with the thresholds the measurement has always had. What is new
// is that the measurement has to be in the output, so the guard cannot be emptied out
// while the gate stays green.
func taskTestLong(root string) error {
	if err := taskTest(root); err != nil {
		return err
	}
	return runLongTests(root)
}

// runLongTests runs what the quiet gate skipped - one verbose run of the package that
// holds them - and holds each of them against its marker.
func runLongTests(root string) error {
	names := make([]string, len(longTests))
	for i, lt := range longTests {
		names[i] = lt.name
	}
	args := []string{"test", "-count=1", "-v", "-run", "^(" + strings.Join(names, "|") + ")$", archTestPkg}
	fmt.Printf("  %s\n", quoteArgs(args))

	cmd := exec.Command("go", args...)
	cmd.Dir = root
	var out bytes.Buffer
	cmd.Stdout = io.MultiWriter(os.Stdout, &out)
	cmd.Stderr = io.MultiWriter(os.Stderr, &out)
	runErr := cmd.Run()
	// A failing test is reported as what it is, and before the markers are read: the
	// lines above say whether it failed at the measurement or before it.
	if runErr != nil {
		return fmt.Errorf("the tests the quiet gate skips do not pass without it: %w", runErr)
	}
	printed := out.String()
	for _, lt := range longTests {
		if !strings.Contains(printed, lt.marker) {
			return fmt.Errorf("%s printed no measurement of %q: it did not run, it skipped, or its body no longer measures anything, so the guard it stands for is gone",
				lt.name, lt.marker)
		}
	}
	fmt.Printf("  %d long test(s) ran, each with the measurement it is held to\n", len(longTests))
	return nil
}

// checkFormatted fails when gofmt would change a source file.
//
// The list is what decides: gofmt -l prints what it would change and still exits 0,
// so an exit code says nothing about the tree. The directories are named rather than
// the whole tree, since vendor/ is not this project's to format and the tools that
// are is a directory of its own.
func checkFormatted(root string) error {
	fmt.Println("  gofmt -l cmd internal tools")
	cmd := exec.Command("gofmt", "-l", "cmd", "internal", "tools")
	cmd.Dir = root
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("gofmt could not be run: %w: %s", err, strings.TrimSpace(out.String()))
	}
	if files := strings.TrimSpace(out.String()); files != "" {
		return fmt.Errorf("gofmt would change these files:\n%s", files)
	}
	return nil
}

func taskRun(root string) error {
	if err := taskBuild(root); err != nil {
		return err
	}
	exe := filepath.Join(root, distDir, appName(runtime.GOOS, ""))
	cmd := exec.Command(exe)
	cmd.Dir = root
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

// taskClean removes the built executables. The settings and the log live next to
// the executable, so they are left alone: cleaning a build must not throw away an
// account.
func taskClean(root string) error {
	dir := filepath.Join(root, distDir)
	matches, err := filepath.Glob(filepath.Join(dir, "SDAutoLogin*"))
	if err != nil {
		return err
	}
	removed := 0
	for _, m := range matches {
		if info, err := os.Stat(m); err != nil || info.IsDir() {
			continue
		}
		if err := os.Remove(m); err != nil {
			return err
		}
		removed++
	}
	fmt.Printf("  removed %d executable(s) from %s\n", removed, describe(root, dir))

	// The packages are made from those executables, so they go with them: one left
	// behind would describe the build before this one.
	packages := filepath.Join(dir, pkgDir)
	if _, err := os.Stat(packages); err == nil {
		shown := describe(root, packages)
		if err := os.RemoveAll(packages); err != nil {
			return err
		}
		fmt.Printf("  removed %s\n", shown)
	}
	return nil
}

// runGo runs the go tool from the repository root. Cross compiling is expressed
// in the environment, which go reads as the target platform.
func runGo(root string, env []string, args ...string) error {
	cmd := exec.Command("go", args...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	fmt.Printf("  %s\n", strings.TrimSpace(strings.Join(env, " ")+" go "+quoteArgs(args)))
	return cmd.Run()
}

// quoteArgs renders a command line the way it would be typed, so a flag that
// carries spaces is readable and can be copied.
func quoteArgs(args []string) string {
	parts := make([]string, len(args))
	for i, a := range args {
		if strings.ContainsAny(a, " \t") {
			a = `"` + a + `"`
		}
		parts[i] = a
	}
	return strings.Join(parts, " ")
}

// describe renders a path relative to the repository when it is inside it, plus
// the size of the file.
func describe(root, path string) string {
	shown := path
	if rel, err := filepath.Rel(root, path); err == nil {
		shown = rel
	}
	info, err := os.Stat(path)
	if err != nil {
		return shown
	}
	return fmt.Sprintf("%s (%.1f MiB)", shown, float64(info.Size())/(1<<20))
}
