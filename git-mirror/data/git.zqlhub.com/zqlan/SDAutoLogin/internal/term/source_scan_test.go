//go:build linux

package term

import (
	"os"
	"strings"
	"testing"
)

// TestNothingInThisPackageHidesThePasswordWithAProgram closes C-6 where the code that
// would do it now lives. The echo used to be turned off by running `stty` looked up
// on PATH: a program placed ahead of the real one ran with this program's privileges
// and stdin, and a stub that exited 0 without touching the terminal made the prompt
// believe the password was hidden while it was being typed in the open. The
// replacement is an ioctl on the terminal itself, so the check below is on the
// source: the external program must not come back.
//
// The files are read from the directory rather than named one by one, so a new file
// in this package is covered by the search the day it is added.
func TestNothingInThisPackageHidesThePasswordWithAProgram(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("reading the package directory: %v", err)
	}

	files := 0
	forbidden := []struct{ what, text string }{
		{"the stty program by name", `"stty"`},
		{"a program started by name", "exec.Command"},
		{"the os/exec import", `"os/exec"`},
	}
	// The ioctl is looked for as well: the three searches above also pass if the
	// terminal code was simply deleted, and a prompt that never touches the terminal
	// hides nothing at all.
	lookFor := []string{"readTermios(", "writeTermios("}
	found := make(map[string]bool, len(lookFor))

	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		files++
		source, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("reading %s: %v", name, err)
		}
		for _, gone := range forbidden {
			if strings.Contains(string(source), gone.text) {
				t.Errorf("%s contains %s (%s): the echo must be set by an ioctl on the terminal, not by a program found on PATH", name, gone.what, gone.text)
			}
		}
		for _, there := range lookFor {
			if strings.Contains(string(source), there) {
				found[there] = true
			}
		}
	}

	if files == 0 {
		t.Fatal("no source file was read, so nothing here was checked")
	}
	for _, there := range lookFor {
		if !found[there] {
			t.Errorf("no file in the package calls %s: the echo is no longer read from or written to the terminal", there)
		}
	}
}
