//go:build windows

package platform

import (
	"errors"
	"syscall"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// TestAReadOfTheRunValueBecomesOneOfThreeAnswers covers the registry half of the
// three-state answer. The read is the only part of it that differs by platform, so
// what it has to get right is which failures mean "there is no entry" and which
// mean "the entry could not be looked at". The second kind cannot be produced on
// demand on a machine that is behaving, so the failure is injected here: the
// mapping is what decides, and anything it passed through unchanged is what the
// shared classification reports as unknown.
func TestAReadOfTheRunValueBecomesOneOfThreeAnswers(t *testing.T) {
	for _, c := range []struct {
		name    string
		err     error
		want    error
		enabled bool
		known   bool
	}{
		{"an entry that is there", nil, nil, true, true},
		{"no key, or no value in it", registry.ErrNotExist, errEntryAbsent, false, true},
		{"a value of a type this program does not write", errNotCommandLine, errNotCommandLine, true, true},
		{"a key that could not be opened", syscall.ERROR_ACCESS_DENIED, syscall.ERROR_ACCESS_DENIED, false, false},
	} {
		normalised := normaliseRunError(c.err)
		if c.want == nil {
			if normalised != nil {
				t.Errorf("%s: normaliseRunError(%v) = %v, want nil", c.name, c.err, normalised)
			}
		} else if !errors.Is(normalised, c.want) {
			t.Errorf("%s: normaliseRunError(%v) = %v, want %v", c.name, c.err, normalised, c.want)
		}
		enabled, known := autostartStateOf(normalised)
		if enabled != c.enabled || known != c.known {
			t.Errorf("%s: the state read as (enabled %v, known %v), want (%v, %v)",
				c.name, enabled, known, c.enabled, c.known)
		}
	}
}

// TestTheRunEntryOnThisMachineReadsBack puts the same answers through the registry
// of the machine running the test: the value removed reads as absent, a value
// written reads as there, and ReadAutostartEntry reads the command back out of it.
// What the value held before is written back afterwards, so the autostart switch of
// whoever runs this survives the test. A registry that cannot be read at all is
// left alone rather than written into, since what is there would never be put back.
func TestTheRunEntryOnThisMachineReadsBack(t *testing.T) {
	previous, previousErr := readRunValue()
	switch {
	case previousErr == nil:
		t.Cleanup(func() { _ = applyRunValue(true, previous) })
	case errors.Is(previousErr, registry.ErrNotExist):
		t.Cleanup(func() { _ = applyRunValue(false, "") })
	default:
		t.Skipf("the Run value of this machine cannot be read: %v", previousErr)
	}

	if err := applyRunValue(false, ""); err != nil && !errors.Is(err, registry.ErrNotExist) {
		t.Skipf("the Run value of this machine cannot be removed: %v", err)
	}
	if enabled, known := AutostartState(); !known || enabled {
		t.Errorf("no Run value read as (enabled %v, known %v), want (false, true)", enabled, known)
	}
	if AutostartEnabled() {
		t.Error("an entry that is not there was reported as there")
	}

	const command = `"C:\Program Files\SDAutoLogin\SDAutoLogin.exe" --home=C:\Users\张三\设置`
	if err := applyRunValue(true, command); err != nil {
		t.Skipf("the Run value of this machine cannot be written: %v", err)
	}
	if enabled, known := AutostartState(); !known || !enabled {
		t.Errorf("a Run value that is there read as (enabled %v, known %v), want (true, true)", enabled, known)
	}
	entry, present := ReadAutostartEntry()
	if want := `C:\Program Files\SDAutoLogin\SDAutoLogin.exe`; !present || entry.Program != want {
		t.Errorf("the entry read back as %+v (present %v), want the program %q", entry, present, want)
	}
}
