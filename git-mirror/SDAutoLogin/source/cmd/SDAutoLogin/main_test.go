package main

import (
	"os"
	"path/filepath"
	"testing"

	"sdautologin/internal/config"
)

// TestTheCopyAnUpdateMovedAsideSurvivesAConfigurationThatCannotBeRead covers the
// one thing the copy is kept for. A release that turns out not to understand the
// configuration on this machine is the release worth going back from, and the
// program that was there before it stays on disk only until something removes it:
// that removal happens once the configuration has been read, so a run that cannot
// read it leaves the copy alone - and a run that can read it does not.
func TestTheCopyAnUpdateMovedAsideSurvivesAConfigurationThatCannotBeRead(t *testing.T) {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		t.Skipf("this program cannot say which file it is: %v", err)
	}
	// The copy an update moves aside sits next to the program, named after it.
	leftover := exe + ".old"
	if err := os.WriteFile(leftover, []byte("the program the update replaced\n"), 0o600); err != nil {
		t.Skipf("the copy cannot be kept next to this program: %v", err)
	}
	t.Cleanup(func() { os.Remove(leftover) })

	appDir := t.TempDir()
	path := filepath.Join(appDir, "config.json")
	// A configuration of a shape this build cannot read, which is what a release
	// that landed badly meets on the machine it was installed into.
	if err := os.WriteFile(path, []byte("{\n  \"schema\": 99,\n  this is not JSON\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := loadForCLI(appDir, options{}); ok {
		t.Fatal("a configuration that cannot be read was reported as read")
	}
	if _, err := os.Stat(leftover); err != nil {
		t.Errorf("a run that could not read its configuration removed the copy the update moved aside: %v", err)
	}

	// The same run with a configuration it can read: the copy is what this run no
	// longer needs, so it is removed rather than left beside the program for good.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := config.LoadConfig(path); err != nil {
		t.Fatalf("a configuration of this build's own could not be written: %v", err)
	}
	if _, ok := loadForCLI(appDir, options{}); !ok {
		t.Fatal("a configuration this build can read was refused")
	}
	if _, err := os.Stat(leftover); !os.IsNotExist(err) {
		t.Errorf("the copy the update moved aside is still there after a run read its configuration: %v", err)
	}
}
