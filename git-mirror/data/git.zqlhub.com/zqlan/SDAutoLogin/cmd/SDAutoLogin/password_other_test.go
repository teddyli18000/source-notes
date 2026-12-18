//go:build !windows

package main

import (
	"os"
	"strings"
	"testing"
)

// TestNothingRunsSttyToHideThePassword closes C-6 at the place the finding lives.
//
// The echo used to be turned off by running `stty` looked up on PATH. Two things
// follow from that, and the second is the one that matters: a program placed ahead
// of the real stty on PATH ran with this program's privileges and stdin, and a stub
// that exited 0 without touching the terminal made the prompt believe the password
// was hidden while it was being typed in the open - promptPassword then printed
// nothing at all and the secret landed in the scrollback. The replacement is an ioctl
// on the terminal itself, so the check below is on the source: the external program
// must not come back.
//
// The terminal code itself is in internal/term now, and that package searches its own
// files for the same three things (and for the ioctl, so deleting it does not pass
// either). What this test guards is the file the prompt calls: it must not grow a
// program of its own, and it must keep handing the terminal over rather than reading
// the answer where it is echoed.
func TestNothingRunsSttyToHideThePassword(t *testing.T) {
	source, err := os.ReadFile("password_other.go")
	if err != nil {
		t.Fatalf("reading the prompt's terminal code: %v", err)
	}
	if len(strings.TrimSpace(string(source))) == 0 {
		// Every search below is a search for absence, and an empty file satisfies all
		// of them.
		t.Fatal("password_other.go is empty, so nothing here was checked")
	}

	for _, gone := range []struct{ what, text string }{
		{"the stty program by name", `"stty"`},
		{"a program started by name", "exec.Command"},
		{"the os/exec import", `"os/exec"`},
	} {
		if strings.Contains(string(source), gone.text) {
			t.Errorf("password_other.go still contains %s (%s): the echo must be set by an ioctl on the terminal, not by a program found on PATH", gone.what, gone.text)
		}
	}

	// And the hand-over itself: a prompt whose file stopped calling the terminal code
	// would hide nothing, and the searches above would still pass.
	if !strings.Contains(string(source), "term.EchoOff(") {
		t.Error("password_other.go does not call term.EchoOff: the prompt would read the password where the terminal echoes it")
	}
}
