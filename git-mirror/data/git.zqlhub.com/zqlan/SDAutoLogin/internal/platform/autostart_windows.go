//go:build windows

package platform

import (
	"errors"

	"golang.org/x/sys/windows/registry"

	"sdautologin/internal/logging"
)

const (
	// winRunKey is the key the per-user Run entries live under, in HKCU.
	winRunKey = `Software\Microsoft\Windows\CurrentVersion\Run`
	// winRunValue is the name this program writes its entry as, and the only one
	// it reads.
	winRunValue = "SDAutoLogin"
)

// AutostartState reports whether the HKCU Run entry is there, and whether that
// could be found out at all. A registry that cannot be read - a policy, a profile
// being rebuilt - is not a machine where autostart is off: reporting it as off
// draws the tray switch unchecked over an entry that is there, and has the entry
// written again from a read that never happened.
func AutostartState() (enabled, known bool) {
	_, err := readRunValue()
	return autostartStateOf(normaliseRunError(err))
}

// AutostartEnabled reports whether the HKCU Run entry exists, which is the answer
// to the only question a switch drawn from it asks. Whether a false is an entry
// that is not there or one that could not be looked at is AutostartState.
func AutostartEnabled() bool {
	enabled, _ := AutostartState()
	return enabled
}

// normaliseRunError turns the registry's "no such key or value" into
// errEntryAbsent, so the shared classification can tell an entry that is missing
// from one that could not be looked at. Every other failure, and the value of a
// type this program does not write, is left as it is.
func normaliseRunError(err error) error {
	if errors.Is(err, registry.ErrNotExist) {
		return errEntryAbsent
	}
	return err
}

// ReadAutostartEntry returns the HKCU Run entry and whether one is there at all:
// the program it starts and the arguments it passes, read back the way a Windows
// command line is read. What the caller asks of it is whether that is still an
// entry this program can be started from, so a value that is not a command line
// this program writes - another type, or something the split cannot read - comes
// back with no program, which is not the program running.
func ReadAutostartEntry() (AutostartEntry, bool) {
	command, err := readRunValue()
	err = normaliseRunError(err)
	switch {
	case err == nil:
		args := splitCommandLine(command)
		if len(args) == 0 {
			return AutostartEntry{}, true
		}
		return AutostartEntry{Program: args[0], Arguments: args[1:]}, true
	case errors.Is(err, errEntryAbsent):
		// No key, or no value in it: autostart is off, which is not something a
		// start writes.
		return AutostartEntry{}, false
	case errors.Is(err, errNotCommandLine):
		return AutostartEntry{}, true
	default:
		// The key could not be opened at all: a policy, a profile being rebuilt.
		// Nothing is claimed about an entry that could not be looked at: false is
		// "no entry this program can be started from", not "no entry", and the one
		// caller reads it that way - a start writes nothing at all when no entry is
		// present, so an unreadable key is not written over either. Where the
		// difference between absent and unreadable matters, AutostartState is the
		// answer to ask for.
		return AutostartEntry{}, false
	}
}

// readRunValue reads the value this program writes, through the registry itself.
//
// reg.exe is not run for it, and that is the point. reg writes its answer on
// stdout in the console code page of the process it becomes - 936 on a Chinese
// Windows, which is the OEM page a GUI program with no console gives a console
// program it starts - so a value holding a character outside ASCII came back as
// GBK bytes. The program compared those bytes with the executable this run is,
// they never matched, and every start wrote the entry again from the arguments of
// that start: a start from a shortcut with no --home dropped the --home the entry
// held, and the login start that followed read the default directory instead.
//
// The registry hands over the value in UTF-16 and the conversion to UTF-8 happens
// here, so the characters that come back are the characters that were written,
// whatever console this process happens to have.
func readRunValue() (string, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, winRunKey, registry.QUERY_VALUE)
	if err != nil {
		return "", err
	}
	defer key.Close()
	value, kind, err := key.GetStringValue(winRunValue)
	if err != nil {
		return "", err
	}
	if kind != registry.SZ {
		// Only the type this program writes is a command line it wrote; an
		// expandable string or anything else is not read back as one.
		return "", errNotCommandLine
	}
	return value, nil
}

// SetAutostart adds or removes the HKCU Run entry, holding the command this run
// was started with (see SetAutostartArguments). Writing it through the registry
// also keeps what is written and what is read back the same characters: the value
// goes in and comes out as UTF-16 converted here, rather than through a console
// whose code page decides how the bytes are spelled.
func SetAutostart(on bool) bool {
	command := autostartCommand()
	if on && command == "" {
		logging.Log.Warn("this program cannot name its own executable, so no autostart entry was written")
		return false
	}
	if err := applyRunValue(on, command); err != nil {
		// Deleting a value that is already gone fails, as does adding one that is
		// already there, so the resulting state is what decides, not the error -
		// but only a state that could be read decides anything. An entry that could
		// not be looked at is not one that already said what was asked of it, and
		// reporting the write as done would leave the switch claiming a state that
		// nothing confirmed.
		if enabled, known := AutostartState(); known && enabled == on {
			logging.Log.Debug("the autostart entry of %s already said what was asked of it", winRunKey)
			return true
		}
		logging.Log.Warn("updating autostart entry: %v", err)
		return false
	}
	if on {
		// The command line is what an entry that starts the wrong directory or
		// the wrong program is diagnosed from, and it never carries a password.
		logging.Log.Debug("autostart entry written: %s\\%s = %s", winRunKey, winRunValue, command)
	} else {
		logging.Log.Debug("autostart entry removed from %s", winRunKey)
	}
	return true
}

// applyRunValue writes or deletes the Run value. Adding one creates the key in the
// case of a profile that has none at all; removing one only opens it, since there
// is nothing to remove from a key that is not there.
func applyRunValue(on bool, command string) error {
	var (
		key registry.Key
		err error
	)
	if on {
		// Adding a value to a key that is not there yet is the case of a profile
		// with no Run key at all, and the entry is what the user asked for.
		key, _, err = registry.CreateKey(registry.CURRENT_USER, winRunKey, registry.SET_VALUE)
	} else {
		key, err = registry.OpenKey(registry.CURRENT_USER, winRunKey, registry.SET_VALUE)
	}
	if err != nil {
		return err
	}
	defer key.Close()
	if on {
		return key.SetStringValue(winRunValue, command)
	}
	return key.DeleteValue(winRunValue)
}
