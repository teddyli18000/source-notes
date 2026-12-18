package platform

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
)

// instanceKeyLength is how many hex characters of the hash name a settings
// directory. Eight bytes is a name no two directories on one machine will share
// by accident, and it keeps the rendezvous names short enough for a unix socket
// path and for a kernel object name on Windows.
const instanceKeyLength = 16

// instanceKey is the part of the rendezvous names that keeps two copies of the
// program apart: one program, one user, one settings directory. Two runs that
// keep their settings in different directories - two --home directories, say -
// are two copies of the program and must not stop each other, while two runs on
// the same directory are the second copy the names exist to catch. Before this,
// the names did not depend on the directory at all, so a copy started with
// --home=B was refused because a copy with --home=A happened to be running, and
// all it was told was that "another instance" was there.
//
// The key is a hash and not the directory itself: the name has to stay short
// enough for a unix socket path (108 bytes on Linux, and a socket path here is
// one directory plus one name), a path may hold characters that neither a socket
// name nor a kernel object name takes, and the name of the lock is not a place to
// publish where a user keeps their files.
func instanceKey(home string) string {
	dir := home
	if abs, err := filepath.Abs(home); err == nil {
		dir = abs
	}
	// Two spellings of one directory are one directory: --home=./sda and
	// --home=/home/u/sda are the same config.json, and a symbolic link at one of
	// them is the directory it points at. Both are best effort - a path that
	// cannot be resolved is used as it came - because the alternative is refusing
	// to start over a name that could not be worked out.
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	dir = filepath.Clean(dir)
	if runtime.GOOS == "windows" {
		// Windows does not tell C:\Data from c:\data apart, and two runs that
		// disagree about the capitals still write one config.json.
		dir = strings.ToLower(dir)
	}
	sum := sha256.Sum256([]byte(dir))
	return hex.EncodeToString(sum[:])[:instanceKeyLength]
}

// InstanceInfo is what a copy of the program that lost the single instance name
// knows about the copy that holds it.
//
// Only the process is in here, and not the directory: since the rendezvous names
// carry the key of the settings directory, the copy that holds the name for this
// run's directory is by construction the one using that same directory, so the
// message needs no second copy of a path this run already resolved.
type InstanceInfo struct {
	// PID is the process id of the running copy, or 0 when this platform cannot
	// tell which process holds the name. See cannotNameHolder for the reason
	// each platform gives in that case.
	PID int

	// Undecided says the question was never answered: the name could not be
	// taken or looked at at all - no directory only this user can write to was
	// found for it, or every one that was found refused the name. There is not
	// necessarily another copy in that state, so the message must not claim one.
	Undecided bool
}

// Note is the sentence a copy that lost the name says to its reader: which copy
// is in the way, which directory it keeps its settings in, and what to do about
// it. home is the settings directory this run resolved, which is the running
// copy's directory as well - see InstanceInfo.
//
// The directory is what makes the message worth printing. "another instance is
// already running" told a reader nothing: not which copy, not where its settings
// were, not what to close. A reader who started a second copy on purpose, with
// another --home, has to be able to see that the two are the same directory after
// all, and a reader who did not has to be able to find the one that is running.
func (i InstanceInfo) Note(home string) string {
	if i.Undecided {
		// The run that could not ask the question at all: saying "another
		// instance is already running" here sends the reader looking for a
		// copy that may not exist, and keeps it from the one thing that is
		// wrong - the directory the name is kept in.
		return fmt.Sprintf("this run could not take the name that keeps two copies apart for %s: no directory only this user can write to was found for it, or every one of them refused the name, so this run stops rather than possibly run beside a second copy of itself; the log names the directories that were tried", home)
	}
	at := fmt.Sprintf("settings in %s (config %s)", home, filepath.Join(home, "config.json"))
	if i.PID > 0 {
		return fmt.Sprintf("another instance is already running: pid %d, %s; close it from its tray icon, or stop it with %s, and start this copy again",
			i.PID, at, stopCommand(i.PID))
	}
	return fmt.Sprintf("another instance is already running: %s; %s, so close it from its tray icon and start this copy again",
		at, cannotNameHolder())
}
