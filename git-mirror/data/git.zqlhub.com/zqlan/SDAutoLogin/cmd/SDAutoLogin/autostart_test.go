//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"sdautologin/internal/platform"
)

// TestTheAutostartEntryIsWrittenAgainOnlyWhereItIsNoLongerUsable covers what a start
// does with the entry an earlier run left behind. An entry is written again when it
// starts another program, holds no command that can be read, names a command, or
// passes an argument no build can start from - the starts that fail on their own
// command line, without a word on screen in the Windows build. It is left alone when
// it still starts this program as a tray with arguments this build reads, even when
// this run was started differently: a run given --home for one run, or started by a
// double click, is not a statement about where the settings of the login start
// belong. An option this build does not know at all is the one case reported and left
// alone, since a newer version may have written it; see syncAutostart.
func TestTheAutostartEntryIsWrittenAgainOnlyWhereItIsNoLongerUsable(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Cleanup(func() {
		platform.SetAutostartArguments(nil)
		autostartSet = platform.SetAutostart
	})

	exe, err := os.Executable()
	if err != nil || exe == "" {
		t.Skipf("this program cannot say which file it is: %v", err)
	}
	path := entryPath(t)

	// Every write the sync asks for is counted, so a write that should not have
	// happened is a failure of the test rather than something to be inferred from a
	// file afterwards.
	writes := 0
	autostartSet = func(on bool) bool {
		writes++
		return platform.SetAutostart(on)
	}
	writeEntry := func(args ...string) {
		t.Helper()
		platform.SetAutostartArguments(args)
		if !platform.SetAutostart(true) {
			t.Fatal("an autostart entry could not be written into a home directory of this test's own")
		}
	}

	// No entry: autostart is off. Asking for one is the user's decision, made from
	// the tray or the settings page, so a start writes nothing at all.
	platform.SetAutostartArguments([]string{"--home=/one"})
	syncAutostart()
	if writes != 0 {
		t.Fatalf("a start that found no autostart entry wrote one")
	}
	if platform.AutostartEnabled() {
		t.Fatal("a start that found no autostart entry left one behind")
	}

	// An entry that still says where the settings live, read by a run that was not
	// given --home: a double click, or an option given for one run. The entry is not
	// this run's to rewrite - doing so would drop --home and move the settings of the
	// login start somewhere the user never chose.
	writeEntry("--home=/data")
	before := readEntry(t, path)
	platform.SetAutostartArguments(nil)
	syncAutostart()
	if writes != 0 {
		t.Fatalf("an entry that still starts this program with arguments this build reads was written again (%d writes)", writes)
	}
	if after := readEntry(t, path); after != before {
		t.Errorf("the entry was changed by a run that was not given --home:\n--- before\n%s--- after\n%s", before, after)
	}

	// An option this build does not know: it is what a newer version wrote, and the
	// entry carries no schemaVersion of its own to say so. It is left exactly as it
	// is - writing it from this run would drop the option and the --home beside it,
	// and going back to the newer version would not bring them back - and the start
	// only says so.
	writeEntry("--hom=/data")
	kept := readEntry(t, path)
	platform.SetAutostartArguments([]string{"--home=/data"})
	syncAutostart()
	if writes != 0 {
		t.Fatalf("an entry with an option this build does not know was written again (%d writes), want it left alone", writes)
	}
	if after := readEntry(t, path); after != kept {
		t.Errorf("the entry was changed by a start that does not read its option:\n--- before\n%s--- after\n%s", kept, after)
	}

	// An option that needs a value and was left without one is not read either, and
	// no other build reads it: the entry fails on its own command line, so it is
	// written again.
	writeEntry("--home")
	platform.SetAutostartArguments([]string{"--home=/data"})
	syncAutostart()
	if writes != 1 {
		t.Fatalf("an entry with an option left without a value was written again %d times, want once", writes)
	}
	if entry, present := platform.ReadAutostartEntry(); !present || entry.Program != exe || !slices.Equal(entry.Arguments, []string{"--home=/data"}) {
		t.Errorf("the entry was not written with the command line of this run: %+v (present = %v)", entry, present)
	}

	// An entry that starts another program: the stale path an install somewhere else
	// leaves behind.
	writeEntry("--home=/data")
	body := readEntry(t, path)
	if !strings.Contains(body, exe) {
		t.Fatalf("the entry does not name this program, so it cannot be repointed at another one: %q", body)
	}
	elsewhere := filepath.Join(string(os.PathSeparator), "elsewhere", "SDAutoLogin")
	if err := os.WriteFile(path, []byte(strings.Replace(body, exe, elsewhere, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	syncAutostart()
	if writes != 2 {
		t.Fatalf("an entry that starts another program was written again %d times, want twice in all", writes)
	}
	if entry, present := platform.ReadAutostartEntry(); !present || entry.Program != exe {
		t.Errorf("the entry still does not start this program: %+v (present = %v)", entry, present)
	}

	// The entry this run would write, and then the same run again: nothing is written
	// a second time, so a machine that boots every day is not a machine that has its
	// entry written every day.
	syncAutostart()
	if writes != 2 {
		t.Fatalf("an entry that already starts this program the way this build reads it was written again")
	}
}

// TestTheTrayModeIsTheOneTheDispatchRuns covers what a tray start is: the one
// judgement main dispatches on, and the one the startup sync asks of an autostart
// entry. A line naming a command runs that command and ends, so an entry holding one
// starts at login, does one thing and leaves no window on screen - the failure the
// sync exists to catch, and one it let through while it only asked whether the
// options parsed.
func TestTheTrayModeIsTheOneTheDispatchRuns(t *testing.T) {
	for _, c := range []struct {
		args    []string
		tray    bool
		command string
		badLine bool
	}{
		{args: nil, tray: true},
		{args: []string{"--home=/data"}, tray: true},
		{args: []string{"status"}, command: "status"},
		{args: []string{"config"}, command: "config"},
		{args: []string{"run"}, command: "run"},
		{args: []string{"--version"}, command: "version"},
		{args: []string{"--home=/data", "status"}, command: "status"},
		// A word the tray would not read, left next to a command: refused by the
		// command rather than dropped on the way in.
		{args: []string{"config", "--show"}, command: "config"},
		// An option only a command can honour. A tray run would ignore it, so the
		// line is refused.
		{args: []string{"--json"}},
		// Two shortcuts standing for different commands.
		{args: []string{"-cli", "-test-login"}, badLine: true},
	} {
		opts, rest, err := parseOptions(c.args)
		if err != nil {
			t.Fatalf("parseOptions(%q) = %v, want the options read", c.args, err)
		}
		if got := trayStartable(opts, rest); got != c.tray {
			t.Errorf("trayStartable(%q) = %v, want %v", c.args, got, c.tray)
		}
		// The dispatch main makes of the same line: a command runs that command,
		// and what is left is the tray or a refusal.
		command, _, err := invocation(rest)
		if c.badLine != (err != nil) {
			t.Fatalf("invocation(%q) = %v, want a line that cannot be read: %v", c.args, err, c.badLine)
		}
		if !c.badLine && command != c.command {
			t.Errorf("main would run %q for %q, want %q", command, c.args, c.command)
		}
	}
}

// TestAnEntryThatCannotBeReadOrStartsACommandIsWrittenAgain covers the two failures
// a warning is not enough for, whatever version wrote them: an entry holding no
// command starts nothing, and an entry naming a command starts once and ends.
func TestAnEntryThatCannotBeReadOrStartsACommandIsWrittenAgain(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Cleanup(func() {
		platform.SetAutostartArguments(nil)
		autostartSet = platform.SetAutostart
	})
	exe, err := os.Executable()
	if err != nil || exe == "" {
		t.Skipf("this program cannot say which file it is: %v", err)
	}
	path := entryPath(t)
	writes := 0
	autostartSet = func(on bool) bool {
		writes++
		return platform.SetAutostart(on)
	}

	// An entry that is there and holds no command at all.
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[Desktop Entry]\nType=Application\nName=SDAutoLogin\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	platform.SetAutostartArguments(nil)
	syncAutostart()
	if writes != 1 {
		t.Fatalf("an entry holding no command was written again %d times, want once", writes)
	}
	if entry, present := platform.ReadAutostartEntry(); !present || entry.Program != exe {
		t.Errorf("the entry does not start this program after the sync: %+v (present = %v)", entry, present)
	}

	// An entry that starts the status command: at login it reports once and ends,
	// with no window on screen and no console to report on.
	platform.SetAutostartArguments([]string{"status"})
	if !platform.SetAutostart(true) {
		t.Fatal("an autostart entry could not be written into a home directory of this test's own")
	}
	writes = 0
	platform.SetAutostartArguments([]string{"--home=/data"})
	syncAutostart()
	if writes != 1 {
		t.Fatalf("an entry that starts a command was written again %d times, want once", writes)
	}
	if entry, present := platform.ReadAutostartEntry(); !present || entry.Program != exe || !slices.Equal(entry.Arguments, []string{"--home=/data"}) {
		t.Errorf("the entry does not start the tray after the sync: %+v (present = %v)", entry, present)
	}
}

// entryPath is where the entry that starts this program at login is kept, named here
// so a test can repoint it at another program.
func entryPath(t *testing.T) string {
	t.Helper()
	home := os.Getenv("HOME")
	if home == "" {
		t.Skip("this machine has no home directory to keep an autostart entry in")
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "LaunchAgents", "com.sdautologin.plist")
	}
	return filepath.Join(home, ".config", "autostart", "sdautologin.desktop")
}

// readEntry reads the entry back as it stands, so that a test can say whether
// anything was written to it at all.
func readEntry(t *testing.T, path string) string {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the autostart entry could not be read back: %v", err)
	}
	return string(body)
}
