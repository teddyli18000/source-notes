package platform

import (
	"errors"
	"fmt"
	"testing"
)

// TestAReadOfTheAutostartEntryHasThreeAnswers covers the classification both
// platforms share: an entry that is there, no entry at all, and an entry that
// could not be looked at. The third answer is why the state is not a bool. A
// registry a policy closed, or a file under a directory that is not one, reads
// like "off" when it is a single bool: the tray switch is drawn unchecked over an
// entry that is there, and the settings page and /api/status say false about
// something that was never read.
func TestAReadOfTheAutostartEntryHasThreeAnswers(t *testing.T) {
	for _, c := range []struct {
		name    string
		err     error
		enabled bool
		known   bool
	}{
		{"an entry that is there", nil, true, true},
		{"an entry of a type this program does not write", errNotCommandLine, true, true},
		{"no entry at all", errEntryAbsent, false, true},
		{"no entry at all, wrapped on the way out", fmt.Errorf("reading the autostart entry: %w", errEntryAbsent), false, true},
		{"an entry that could not be looked at", errors.New("access is denied"), false, false},
	} {
		enabled, known := autostartStateOf(c.err)
		if enabled != c.enabled || known != c.known {
			t.Errorf("%s: autostartStateOf(%v) = (enabled %v, known %v), want (%v, %v)",
				c.name, c.err, enabled, known, c.enabled, c.known)
		}
	}
}
