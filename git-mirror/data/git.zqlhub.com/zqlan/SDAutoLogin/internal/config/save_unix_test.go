//go:build !windows

package config

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// saveLimitChildEnv is how the parent below tells the child which configuration to
// write under a file size limit. It is set on the child's environment alone, so the
// test of that name skips in every ordinary run.
const saveLimitChildEnv = "SDAUTOLOGIN_TEST_SAVE_LIMIT_CONFIG"

// TestASaveThatFailsPartWayThroughLeavesTheOldFileAlone covers the write that fails
// after it has started: the file that is there is never opened, let alone truncated,
// so the configuration written last survives a disk that filled up or a quota ran
// out.
//
// The write that fails happens in a child process. A file size limit is process
// wide, and this test binary keeps a log of its own for the race detector which is
// written under the same limit: a flush of it that lands inside the window fails
// with EFBIG and is reported against this package instead of against the code under
// test - which is what happened as soon as the tests of this package were reordered.
// The child sets the limit for itself, writes, and stops. Everything this test is
// about is still checked here, against the file the child worked on.
func TestASaveThatFailsPartWayThroughLeavesTheOldFileAlone(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Accounts = []Account{{Username: "s1234567", Password: "keep-me", ISPs: []string{""}}}
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(before) < 256 {
		t.Fatalf("the configuration to lose is only %d bytes", len(before))
	}

	// A limit far below the size of the configuration, so the copy the child writes
	// first cannot be finished and nothing may be put in place of the file.
	cmd := exec.Command(os.Args[0], "-test.run=^TestASaveUnderAFileSizeLimit$", "-test.v=true")
	cmd.Env = append(os.Environ(), saveLimitChildEnv+"="+path)
	out, runErr := cmd.CombinedOutput()
	switch {
	case strings.Contains(string(out), "--- SKIP: TestASaveUnderAFileSizeLimit"):
		t.Skipf("this machine will not enforce a write limit: %s", out)
	case runErr != nil:
		t.Fatalf("the write under a file size limit failed in the child process: %v\n%s", runErr, out)
	}

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the configuration that was there is gone: %v", err)
	}
	if string(after) != string(before) {
		t.Errorf("a write that failed part way through changed the file:\n--- before\n%s\n--- after\n%s", before, after)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "config.json" {
			t.Errorf("a write that failed left %s behind", e.Name())
		}
	}
	reloaded, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("the configuration that survived the failed write does not load: %v", err)
	}
	if len(reloaded.Accounts) != 1 || reloaded.Accounts[0].Password != "keep-me" {
		t.Errorf("the surviving configuration is not the one that was written: %+v", reloaded.Accounts)
	}
}

// TestASaveUnderAFileSizeLimit is the child half of the test above: that test starts
// this binary with the configuration to write in the environment, and this half sets
// the file size limit for its own process and makes the write fail under it. Run on
// its own it skips, so it is not a second test of the same property.
func TestASaveUnderAFileSizeLimit(t *testing.T) {
	path := os.Getenv(saveLimitChildEnv)
	if path == "" {
		t.Skip("runs only as the child of TestASaveThatFailsPartWayThroughLeavesTheOldFileAlone")
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	// A process that writes past its file size limit is told with SIGXFSZ; ignored, the
	// write returns EFBIG instead, which is the error the code under test reports.
	signal.Ignore(syscall.SIGXFSZ)
	var old syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &old); err != nil {
		t.Skipf("cannot read the write limit: %v", err)
	}
	// The limit is taken from the field rather than given a type of its own: it is a
	// uint64 on Linux and Darwin and an int64 on FreeBSD and DragonFly, so a named type
	// here is a test file that does not compile on half of them.
	limit := old.Cur
	if limit == 0 || limit > 64 {
		limit = 64
	}
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: limit, Max: old.Max}); err != nil {
		t.Skipf("cannot set the write limit: %v", err)
	}
	cfg.Accounts[0].Password = "a longer secret that does not fit under the limit"
	saveErr := cfg.Save()
	if restoreErr := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &old); restoreErr != nil {
		t.Fatalf("restoring the write limit: %v", restoreErr)
	}
	if saveErr == nil {
		t.Fatalf("the write under a limit of %d bytes returned no error", limit)
	}
	if !errors.Is(saveErr, syscall.EFBIG) {
		t.Logf("the write failed with %v, which is still a failure to check", saveErr)
	}
}

// TestTheDirectoryAroundTheConfigFileIsReportedWhenOthersCanWriteIt covers the part of
// the startup check that the mode of the file cannot see: a file another user can
// replace is a file whose contents are theirs to choose, and no mode of the file itself
// prevents the replacement. The report names the directory and what it allows, and the
// file is left as it is, since it is the directory that is wrong.
func TestTheDirectoryAroundTheConfigFileIsReportedWhenOthersCanWriteIt(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Accounts = []Account{{Username: "s1234567", Password: "topsecret", ISPs: []string{""}}}
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}

	report := cfg.Protect()
	if report == "" {
		t.Fatal("a configuration file in a directory others can write in was not reported")
	}
	if !strings.Contains(report, "0777") {
		t.Errorf("the report does not name the mode it found: %q", report)
	}
	if !strings.Contains(report, dir) {
		t.Errorf("the report does not name the directory that is wrong: %q", report)
	}
	if got := fileMode(t, path); got != 0o600 {
		t.Errorf("the file itself is %04o after Protect, want 0600", got)
	}
}

// TestAConfigFileThatCannotBeLookedAtOrIsALinkIsReported covers the two shapes the check
// has to say something about without touching them. Not being able to look at the file
// is not the same as finding it all right, and a file that is a link is written through
// by whoever put the link there rather than by this program, so neither is passed over
// in silence.
func TestAConfigFileThatCannotBeLookedAtOrIsALinkIsReported(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if report := cfg.Protect(); !strings.Contains(report, "could not be checked") {
		t.Errorf("a configuration file that is not there is reported as %q, want it said that it could not be checked", report)
	}

	target := filepath.Join(dir, "elsewhere.txt")
	if err := os.WriteFile(target, []byte("not the settings\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("cannot make a symbolic link here: %v", err)
	}
	if report := cfg.Protect(); !strings.Contains(report, "symbolic link") {
		t.Errorf("a configuration file that is a symbolic link is reported as %q, want it said that it is one", report)
	}
}
