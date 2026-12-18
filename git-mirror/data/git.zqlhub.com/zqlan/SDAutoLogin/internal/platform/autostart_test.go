//go:build !windows

package platform

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// TestTheAutostartCommandIsTheExecutableAndTheArguments covers what an entry
// starts: this program by its full path, an entry running in no particular
// directory, and the arguments this run repeats.
func TestTheAutostartCommandIsTheExecutableAndTheArguments(t *testing.T) {
	t.Cleanup(func() { SetAutostartArguments(nil) })

	exe, err := os.Executable()
	if err != nil || exe == "" {
		t.Skipf("this program cannot name its own executable: %v", err)
	}

	SetAutostartArguments(nil)
	if got, want := autostartCommand(), `"`+exe+`"`; got != want {
		t.Errorf("autostartCommand() = %q, want just the quoted executable %q", got, want)
	}

	const dir = `C:\Users\someone\My Settings`
	SetAutostartArguments([]string{"--home=" + dir})
	got := autostartCommand()
	if !strings.HasPrefix(got, `"`+exe+`" `) {
		t.Errorf("autostartCommand() = %q, want the executable first and quoted", got)
	}
	if want := `"--home=` + dir + `"`; !strings.Contains(got, want) {
		t.Errorf("autostartCommand() = %q, want the argument quoted, as %s", got, want)
	}

	// The list is what the macOS property list needs, where each argument is an
	// element of its own.
	list := autostartArgumentList()
	if len(list) != 1 || list[0] != "--home="+dir {
		t.Errorf("autostartArgumentList() = %q, want the one argument that was set", list)
	}
}

// TestAnArgumentIsQuotedOnlyWhereItNeedsToBe documents the other half of the
// command line: a value with a space has to be quoted or it becomes two arguments,
// and one without is left as it is, since a person reads the entry too.
func TestAnArgumentIsQuotedOnlyWhereItNeedsToBe(t *testing.T) {
	for _, c := range []struct{ arg, want string }{
		{`--home=C:\sda`, `--home=C:\sda`},
		{`--home=C:\a b`, `"--home=C:\a b"`},
		{"--home=C:\\a\tb", "\"--home=C:\\a\tb\""},
	} {
		if got := quoteArgument(c.arg); got != c.want {
			t.Errorf("quoteArgument(%q) = %q, want %q", c.arg, got, c.want)
		}
	}
}

// TestAnArgumentWithAQuoteIsEscaped covers the character that used to end the
// quoting: a value holding one handed the rest of the value to the program that
// starts the entry as another argument, and the backslashes in front of it were
// read as escapes of their own.
func TestAnArgumentWithAQuoteIsEscaped(t *testing.T) {
	for _, c := range []struct{ arg, want string }{
		{`--home=C:\sda`, `--home=C:\sda`},
		{`--home=C:\a b`, `"--home=C:\a b"`},
		{`--home=C:\a"b`, `"--home=C:\a\"b"`},
		{`--home=C:\a\"b`, `"--home=C:\a\\\"b"`},
		{`--home="`, `"--home=\""`},
		{"--home=a\tb", "\"--home=a\tb\""},
		{"", `""`},
	} {
		if got := quoteArgument(c.arg); got != c.want {
			t.Errorf("quoteArgument(%q) = %q, want %q", c.arg, got, c.want)
		}
	}
}

// TestTheDesktopEntryEscapesWhatADesktopParses covers the other command line a
// value goes into. A desktop reads the Exec key with rules of its own: inside a
// quoted argument a quote, a backtick, a dollar sign and a backslash are escaped
// with a backslash, and a percent sign is a field code wherever it stands, so a
// literal one has to be written as two - %i would otherwise arrive as an extra
// icon option and %u as an address of the launcher's own.
func TestTheDesktopEntryEscapesWhatADesktopParses(t *testing.T) {
	t.Cleanup(func() { SetAutostartArguments(nil) })

	for _, c := range []struct{ arg, want string }{
		{`--home=/home/u/.cache`, `--home=/home/u/.cache`},
		{`--home=/home/u/My Settings`, `"--home=/home/u/My Settings"`},
		{`--home=/home/u/a"b`, `"--home=/home/u/a\"b"`},
		{"--home=/home/u/a`b", "\"--home=/home/u/a\\`b\""},
		{`--home=/home/u/a$b`, `"--home=/home/u/a\$b"`},
		{`--home=/home/u/a\b`, `"--home=/home/u/a\\b"`},
		{`--home=/home/u/%i`, `--home=/home/u/%%i`},
		{`--home=/home/u/50%`, `--home=/home/u/50%%`},
		{"", `""`},
	} {
		if got := desktopQuote(c.arg); got != c.want {
			t.Errorf("desktopQuote(%q) = %q, want %q", c.arg, got, c.want)
		}
	}

	exe, err := os.Executable()
	if err != nil || exe == "" {
		t.Skipf("this program cannot name its own executable: %v", err)
	}
	SetAutostartArguments([]string{`--home=/home/u/My Settings`})
	want := desktopQuote(exe) + ` "--home=/home/u/My Settings"`
	if got := desktopCommand(); got != want {
		t.Errorf("desktopCommand() = %q, want %q", got, want)
	}
	if entry := linuxDesktopEntry(); !strings.Contains(entry, "Exec="+want+"\n") {
		t.Errorf("linuxDesktopEntry() = %q, want it to hold Exec=%s", entry, want)
	}
}

// TestAHelperIsLookedForWhereItIsInstalled covers the order a helper program is
// looked for in: the place the system installs it comes before PATH, so a
// directory earlier on PATH does not get to decide which program runs, and a
// system that installs the helper elsewhere is still served by its bare name.
func TestAHelperIsLookedForWhereItIsInstalled(t *testing.T) {
	installed := filepath.Join(t.TempDir(), "notify-send")
	elsewhereDir := t.TempDir()
	elsewhere := filepath.Join(elsewhereDir, "notify-send")
	for _, path := range []string{installed, elsewhere} {
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", elsewhereDir)

	cmd, path := externalCommand([]string{installed, "notify-send"}, "title", "body")
	if cmd == nil || path != installed {
		t.Fatalf("externalCommand chose %q, want the installed path %q", path, installed)
	}
	if want := []string{installed, "title", "body"}; !slices.Equal(cmd.Args, want) {
		t.Errorf("the command was built as %q, want %q", cmd.Args, want)
	}

	cmd, path = externalCommand([]string{filepath.Join(elsewhereDir, "gone"), "notify-send"})
	if cmd == nil || path != elsewhere {
		t.Fatalf("externalCommand chose %q, want the program PATH names (%q)", path, elsewhere)
	}
	if cmd.Args[0] != elsewhere {
		t.Errorf("the command was built with %q, want the resolved path %q", cmd.Args[0], elsewhere)
	}

	if cmd, path := externalCommand([]string{"/nonexistent/helper", "no-such-helper-anywhere"}); cmd != nil {
		t.Errorf("externalCommand = %v (%q), want nothing for a helper that is not installed", cmd, path)
	}
}

// TestABrowserSettingIsRunAsTheProgramItNames covers $BROWSER, which is the
// user's own setting and has to stay usable: a program named on PATH is looked up
// and the path that was resolved is the one that is run, a value holding a path
// has to be an absolute one, and anything else is left to the desktop's own
// handler rather than run.
func TestABrowserSettingIsRunAsTheProgramItNames(t *testing.T) {
	dir := t.TempDir()
	program := filepath.Join(dir, "my-browser")
	handler := filepath.Join(dir, "xdg-open")
	for _, path := range []string{program, handler} {
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)

	const target = "http://127.0.0.1:1/?token=tok"
	cmd, path := browserCommand("my-browser", target)
	if cmd == nil || path != program {
		t.Fatalf("browserCommand chose %q, want the program PATH names (%q)", path, program)
	}
	if want := []string{program, target}; !slices.Equal(cmd.Args, want) {
		t.Errorf("the command was built as %q, want %q", cmd.Args, want)
	}

	if cmd, path := browserCommand(program, target); cmd == nil || path != program {
		t.Errorf("browserCommand(%q) = %q, want the absolute path itself", program, path)
	}

	// A relative path would be resolved against whatever directory this run
	// happens to stand in, so it is not run at all. Neither is anything else that
	// is not a program: an option written after the name, a name that is nowhere,
	// a path that does not exist.
	for _, browser := range []string{"./my-browser", "nowhere/my-browser", "no-such-browser", "my-browser --new-window"} {
		if cmd, path := browserCommand(browser, target); cmd != nil {
			t.Errorf("browserCommand(%q) ran %q, want it left to the desktop's handler", browser, path)
		}
	}

	if runtime.GOOS == "darwin" {
		t.Skip("the launcher of macOS is the one command this branch builds")
	}
	t.Setenv("BROWSER", "my-browser")
	if cmd, path := openCommand(target); cmd == nil || path != program {
		t.Errorf("openCommand chose %q, want $BROWSER (%q)", path, program)
	}
	// A $BROWSER this program cannot run leaves the address to the desktop's own
	// handler, and one that is not set uses it straight away.
	for _, browser := range []string{"./my-browser", ""} {
		t.Setenv("BROWSER", browser)
		cmd, path := openCommand(target)
		if cmd == nil {
			t.Fatalf("openCommand found nothing to open the address with for $BROWSER=%q", browser)
		}
		if filepath.Base(path) == "my-browser" && path != handler {
			t.Errorf("openCommand ran the $BROWSER value it could not use: %q", path)
		}
	}
}

// TestTheAutostartEntryIsWrittenAndFoundAndRemoved covers the round trip the switch in
// the menu depends on: an entry written where the desktop reads it, found again by the
// check the menu is drawn from, and removed when it is turned off. It is written into a
// home directory of this test's own, so nothing of the machine running it is touched.
func TestTheAutostartEntryIsWrittenAndFoundAndRemoved(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	exe, err := os.Executable()
	if err != nil || exe == "" {
		t.Skipf("this program cannot name its own executable: %v", err)
	}
	path := autostartPath()
	if path == "" {
		t.Fatal("a home directory of this test's own was not read as one")
	}
	if AutostartEnabled() {
		t.Fatal("an autostart entry was found before one was written")
	}

	if !SetAutostart(true) {
		t.Fatal("writing an autostart entry into a home directory of this test's own failed")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("no autostart entry was written where the desktop reads it: %v", err)
	}
	// The entry has to start this program: an entry that is there and starts nothing
	// is worse than none, since the switch in the menu reads it as done.
	if runtime.GOOS != "darwin" {
		if !strings.Contains(string(body), "Exec=") || !strings.Contains(string(body), exe) {
			t.Errorf("the desktop entry does not start this program: %q", body)
		}
	}
	if !AutostartEnabled() {
		t.Error("the autostart entry that was just written is not found")
	}

	if !SetAutostart(false) {
		t.Fatal("removing the autostart entry failed")
	}
	if AutostartEnabled() {
		t.Error("the autostart entry is still found after it was removed")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the autostart entry is still on disk after it was removed: %v", err)
	}
	// Turning it off again is not a failure: an entry that is already gone is the
	// state the switch was asked for.
	if !SetAutostart(false) {
		t.Error("turning autostart off a second time failed")
	}
}

// TestWithNoHomeDirectoryThereIsNowhereToPutAnEntry covers the machine that cannot keep
// an entry. A path built without a home directory would be relative, landing the entry
// where the desktop never looks, so nothing is written and nothing is claimed to be
// there.
func TestWithNoHomeDirectoryThereIsNowhereToPutAnEntry(t *testing.T) {
	t.Setenv("HOME", "")

	if got := autostartPath(); got != "" {
		t.Errorf("autostartPath() = %q with no home directory, want nothing", got)
	}
	if AutostartEnabled() {
		t.Error("an autostart entry was found on a machine with no home directory")
	}
	if _, present := ReadAutostartEntry(); present {
		t.Error("an entry was read on a machine with no home directory")
	}
	if SetAutostart(true) {
		t.Error("an autostart entry was reported as written with no home directory to keep it in")
	}
	if SetAutostart(false) {
		t.Error("removing an autostart entry that cannot exist was reported as done")
	}
}

// TestTheEntryOnThisMachineIsReadBack covers the read a start makes before it decides
// whether the entry has to be written again: the program the entry names and the
// arguments it passes, read back the way this platform keeps them, so that an entry
// naming another program can be told from one that still starts this program.
func TestTheEntryOnThisMachineIsReadBack(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Cleanup(func() { SetAutostartArguments(nil) })

	exe, err := os.Executable()
	if err != nil || exe == "" {
		t.Skipf("this program cannot name its own executable: %v", err)
	}
	path := autostartPath()
	if path == "" {
		t.Fatal("a home directory of this test's own was not read as one")
	}

	// Nothing is there, so there is nothing to read: an entry that is absent is a
	// machine where autostart is off, not an entry that has gone stale.
	if _, present := ReadAutostartEntry(); present {
		t.Error("an entry was read from a home directory that holds none")
	}

	// What was written comes back, arguments and all - including the ones a desktop
	// would read as several words unless they were quoted.
	arguments := []string{"--home=/home/u/My Settings", `--note=it's "here" \ %s`}
	SetAutostartArguments(arguments)
	if !SetAutostart(true) {
		t.Fatal("writing an autostart entry into a home directory of this test's own failed")
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatalf("no autostart entry was written where the desktop reads it: %v", err)
	}
	entry, present := ReadAutostartEntry()
	if !present {
		t.Fatal("the entry that was just written is not found")
	}
	if entry.Program != exe {
		t.Errorf("the entry reads back as starting %q, want %q", entry.Program, exe)
	}
	if !slices.Equal(entry.Arguments, arguments) {
		t.Errorf("the entry reads back with the arguments %q, want %q", entry.Arguments, arguments)
	}
	// Reading it back is a read: the file the desktop starts the program from is left
	// as it stands.
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !after.ModTime().Equal(before.ModTime()) || after.Size() != before.Size() {
		t.Error("reading the entry back changed the entry the desktop starts the program from")
	}

	// An entry that starts another program reads back as one.
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), exe) {
		t.Fatalf("the entry does not name this program, so it cannot be repointed at another one: %q", body)
	}
	elsewhere := filepath.Join(string(os.PathSeparator), "elsewhere", "SDAutoLogin")
	if err := os.WriteFile(path, []byte(strings.Replace(string(body), exe, elsewhere, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if entry, present := ReadAutostartEntry(); !present || entry.Program != elsewhere {
		t.Errorf("an entry starting another program read back as %+v (present = %v), want %q", entry, present, elsewhere)
	}

	// An entry that is there and cannot be read is not a command either: it comes
	// back with no program, which is not the program running.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if entry, present := ReadAutostartEntry(); !present || entry.Program != "" {
		t.Errorf("an entry that cannot be read came back as %+v (present = %v), want no program", entry, present)
	}

	// A file that is there and holds no command is not one this program can be
	// started from either.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		"[Desktop Entry]\nType=Application\n",
		"[Desktop Entry]\nExec=\n",
	} {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if entry, present := ReadAutostartEntry(); !present || entry.Program != "" {
			t.Errorf("an entry holding no command (%q) came back as %+v (present = %v), want no program", body, entry, present)
		}
	}
}

// TestTheLaunchAgentIsWellFormedWhateverTheArgumentsHold covers the property list macOS
// reads: it is XML, so a path or an argument holding & or < would make the file invalid,
// leaving an entry that is there and starts nothing. The list is parsed here the way the
// system parses it, so an escape that was dropped is a parse error rather than a detail
// no one notices.
func TestTheLaunchAgentIsWellFormedWhateverTheArgumentsHold(t *testing.T) {
	t.Cleanup(func() { SetAutostartArguments(nil) })
	arguments := []string{"--home", "/tmp/a & b/<settings>", `a "quoted" \ path`, "it's here"}
	SetAutostartArguments(arguments)

	exe, err := os.Executable()
	if err != nil || exe == "" {
		t.Skipf("this program cannot name its own executable: %v", err)
	}

	var plist struct {
		Arguments []string `xml:"dict>array>string"`
	}
	if err := xml.Unmarshal([]byte(macPlist()), &plist); err != nil {
		t.Fatalf("the launch agent is not XML: %v\n%s", err, macPlist())
	}
	if want := append([]string{exe}, arguments...); !slices.Equal(plist.Arguments, want) {
		t.Errorf("the launch agent starts with %q, want %q", plist.Arguments, want)
	}
}

// TestACommandLineIsSplitTheWayItIsWritten covers the other half of the quoting an
// entry is written with: what quoteArgument writes has to come back as the one
// argument it was. A reading that disagreed with the writing would call an entry
// that still starts this program one that does not, and have it written again for
// nothing - which is what happened for every path outside ASCII while the value was
// read through reg.exe. The writing and the reading are the two halves that stayed
// when the registry replaced reg.exe, so this is what pins them together.
func TestACommandLineIsSplitTheWayItIsWritten(t *testing.T) {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		t.Skipf("this program cannot name its own executable: %v", err)
	}
	for _, arg := range []string{
		`--home=C:\Users\someone\My Settings`,
		"--home=/home/u/My Settings",
		`a "quoted" \ path`,
		"--home=100%s of the way",
		"--home=100%",
		"it's here",
		"",
		// A path outside ASCII is the value the console code page used to break on
		// the way back: the entry was read through reg.exe, whose output is written
		// in the OEM page of a console it creates for itself, so this path came back
		// as GBK bytes and never compared equal to the executable. The quoting and
		// the splitting work on bytes and give back the same characters whatever
		// the page of the machine is.
		`--home=C:\Users\张三\设置`,
		// Backslashes are the part of the rule a reading gets wrong: a run of them
		// is itself unless a quote follows, and then half of it is the value and the
		// odd one decides whether the quote is a character or the end of the quoting.
		`a\`,
		`a\\b`,
		`a\"b`,
		`\`,
		// A percent sign and an ampersand are not special in a Windows command line.
		`--home=C:\a & b`,
	} {
		line := executablePath() + " " + quoteArgument(arg)
		if got := splitCommandLine(line); !slices.Equal(got, []string{exe, arg}) {
			t.Errorf("splitCommandLine(%q) = %q, want %q and %q", line, got, exe, arg)
		}
	}
	// A command line that is nothing but the program is what a run without --home
	// writes.
	if got := splitCommandLine(executablePath()); !slices.Equal(got, []string{exe}) {
		t.Errorf("splitCommandLine(%q) = %q, want just the program", executablePath(), got)
	}
	// A command line of another shape is read the way Windows reads it, so an entry
	// that holds one is diagnosed rather than dropped.
	if got := splitCommandLine(`"C:\a b\app.exe" --home C:\data`); !slices.Equal(got, []string{`C:\a b\app.exe`, "--home", `C:\data`}) {
		t.Errorf("splitCommandLine() = %q, want the three words Windows reads", got)
	}
}

// TestTheLaunchAgentIsReadBackAsACommand covers the reading of the property list
// macOS writes: it is a list of strings and the program is the first of them. The
// reading is exercised on the platform the test runs on, since it is XML and knows
// nothing about macOS.
func TestTheLaunchAgentIsReadBackAsACommand(t *testing.T) {
	t.Cleanup(func() { SetAutostartArguments(nil) })
	exe, err := os.Executable()
	if err != nil || exe == "" {
		t.Skipf("this program cannot name its own executable: %v", err)
	}
	arguments := []string{"--home=/tmp/a & b/<settings>", `a "quoted" \ path`}
	SetAutostartArguments(arguments)

	entry, present := readLaunchAgent([]byte(macPlist()))
	if !present {
		t.Fatal("the launch agent this program writes was reported as not being there")
	}
	if entry.Program != exe || !slices.Equal(entry.Arguments, arguments) {
		t.Errorf("the launch agent read back as %+v, want program %q and arguments %q", entry, exe, arguments)
	}
	// A file that is not a property list at all comes back as an entry with no
	// command, which is not the program running.
	if entry, present := readLaunchAgent([]byte("<plist")); !present || entry.Program != "" {
		t.Errorf("a launch agent that cannot be read came back as %+v (present = %v), want no program", entry, present)
	}
	// One that holds no arguments is an entry that starts nothing.
	empty := `<?xml version="1.0"?><plist version="1.0"><dict><key>Label</key><string>com.sdautologin</string></dict></plist>`
	if entry, present := readLaunchAgent([]byte(empty)); !present || entry.Program != "" {
		t.Errorf("a launch agent with no arguments came back as %+v (present = %v), want no program", entry, present)
	}
}

// TestACommandLineRoundTripsWhateverAValueEndsWith covers the pair on the values
// that used to break it. quoteArgument appends the quote that closes the argument,
// so a value ending in backslashes ends with a run standing in front of a quote -
// and the reader takes half of that run as the value and the quote as the end of
// the quoting. "a b\" came back as an argument with a quote on the end of it and
// "a b\\" came back one backslash short. No autostart entry carries such a value
// today (see quoteArgument), and a path is not the only thing an argument could be
// one day, so the table is what holds the two halves together rather than the
// paths that happen to reach them.
func TestACommandLineRoundTripsWhateverAValueEndsWith(t *testing.T) {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		t.Skipf("this program cannot name its own executable: %v", err)
	}
	for _, c := range []struct {
		name   string
		arg    string
		quoted string
	}{
		{"a value ending in one backslash", `a b\`, `"a b\\"`},
		{"a value ending in two", `a b\\`, `"a b\\\\"`},
		{"a value ending in three", `a b\\\`, `"a b\\\\\\"`},
		{"a backslash on its own, which needs no quoting", `\`, `\`},
		{"an ampersand, which a Windows command line does not read", `C:\a & b`, `"C:\a & b"`},
		{"a path outside ASCII", `C:\Users\张三\设置`, `C:\Users\张三\设置`},
		{"nothing at all", ``, `""`},
		{"a percent sign, which is not special either", `--home=100%`, `--home=100%`},
		{"a quote and then a backslash", `a "b\`, `"a \"b\\"`},
	} {
		if got := quoteArgument(c.arg); got != c.quoted {
			t.Errorf("%s: quoteArgument(%q) = %q, want %q", c.name, c.arg, got, c.quoted)
		}
		line := executablePath() + " " + quoteArgument(c.arg)
		if got := splitCommandLine(line); !slices.Equal(got, []string{exe, c.arg}) {
			t.Errorf("%s: splitCommandLine(%q) = %q, want the one argument %q", c.name, line, got, c.arg)
		}
	}
}

// TestTheAutostartSwitchTellsAnEntryItCannotReadFromNone covers the answer the tray
// switch and the settings page are drawn from, on the file this platform keeps the
// entry in. An entry that is there and one that is not are both known; a home
// directory that cannot be looked through is neither, and saying it is "off" is
// what has the entry written again on a machine where it may well be there. The
// unreadable case is built out of a home directory that names a regular file, so
// every path under it fails with "not a directory" rather than "no such file": a
// permission would say the same thing and would be skipped by a test run as root.
func TestTheAutostartSwitchTellsAnEntryItCannotReadFromNone(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path := autostartPath()
	if path == "" {
		t.Fatal("a home directory of this test's own was not read as one")
	}

	if enabled, known := AutostartState(); !known || enabled {
		t.Errorf("a machine with no entry read as (enabled %v, known %v), want (false, true)", enabled, known)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[Desktop Entry]\nExec=/bin/true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if enabled, known := AutostartState(); !known || !enabled {
		t.Errorf("an entry that is there read as (enabled %v, known %v), want (true, true)", enabled, known)
	}
	if !AutostartEnabled() {
		t.Error("an entry that is there was reported as off")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if enabled, known := AutostartState(); !known || enabled {
		t.Errorf("a machine with no entry read as (enabled %v, known %v), want (false, true)", enabled, known)
	}

	blocker := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(blocker, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", blocker)
	if enabled, known := AutostartState(); known {
		t.Errorf("an entry under a home directory that is a file read as (enabled %v, known %v), want unknown", enabled, known)
	}
	if AutostartEnabled() {
		t.Error("an entry that could not be looked at was reported as there")
	}
	// Unknown is not "already off" either: a removal that could not be read back is
	// not a removal that was reported as done.
	if SetAutostart(false) {
		t.Error("removing an entry that could not be looked at was reported as done")
	}
}

// TestEveryValueOfTheDecidingCharactersRoundTrips is the property itself, rather
// than the cases someone thought of: every value up to four characters out of the
// characters the reading is made of - a space, a backslash, a quote, and an
// ordinary character - written by quoteArgument and read back by splitCommandLine
// is the one argument it was. A value that only happens to work on the paths this
// program passes today is what the two halves were before the trailing backslash
// was doubled.
func TestEveryValueOfTheDecidingCharactersRoundTrips(t *testing.T) {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		t.Skipf("this program cannot name its own executable: %v", err)
	}
	const alphabet = "a \\\""
	var values []string
	var build func(prefix string)
	build = func(prefix string) {
		values = append(values, prefix)
		if len(prefix) == 4 {
			return
		}
		for i := 0; i < len(alphabet); i++ {
			build(prefix + string(alphabet[i]))
		}
	}
	build("")

	for _, arg := range values {
		line := executablePath() + " " + quoteArgument(arg)
		if got := splitCommandLine(line); !slices.Equal(got, []string{exe, arg}) {
			t.Fatalf("splitCommandLine(%q) = %q, want the one argument %q", line, got, arg)
		}
	}
}
