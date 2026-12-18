//go:build windows

package platform

import (
	"fmt"
	"syscall"
	"unsafe"

	"sdautologin/internal/logging"
)

const (
	// Both names are per session, so two users can each run their own copy
	// while one user cannot start the program twice on the same settings
	// directory. The key of that directory is appended to both (see
	// instanceKey): two copies that keep their settings in different
	// directories - two --home directories, say - are two instances with two
	// config.json files, and one of them must not stop the other. What used to
	// be one name for the whole session was the finding this answers: a copy
	// started with --home=B was turned away because a copy with --home=A was
	// running.
	instanceMutexName     = `Local\SDAutoLogin`
	showSettingsEventName = `Local\SDAutoLoginShowSettings`

	errorAlreadyExists = 183

	waitObject0  = 0
	waitInfinite = 0xffffffff
)

// instanceMutex and showSettingsEvent are held for the lifetime of the process.
// The system closes both when it ends, which releases the name and destroys the
// event once it can no longer be used.
var (
	instanceMutex     syscall.Handle
	showSettingsEvent syscall.Handle

	// instanceTaken remembers that this process already owns the name. Asking a
	// second time would report the name as taken, because the mutex this process
	// holds counts as an existing object. One process is one copy of the program,
	// so this is one answer for the whole process rather than one per settings
	// directory.
	instanceTaken bool
)

// AcquireSingleInstance reports whether this is the only running copy for the
// settings directory home. When another copy owns the name of that directory and
// requestSettings is set, that copy is asked for its settings page, so starting
// twice brings up the existing window, not a second tray icon. The second return
// value says what this run could learn about the copy that holds the name (see
// InstanceInfo), which is not much on this platform - see cannotNameHolder.
func AcquireSingleInstance(home string, requestSettings bool) (bool, InstanceInfo) {
	if instanceTaken {
		return true, InstanceInfo{}
	}

	key := instanceKey(home)
	eventName := showSettingsEventName + "-" + key
	mutexName := instanceMutexName + "-" + key

	// The event is created before the mutex: a second copy can only find this
	// process by finding the mutex, so the event is there by the time it does.
	// The other order loses the request from a quick second copy.
	if ev, _, err := procCreateEventW.Call(0, 1, 0, uintptr(unsafe.Pointer(UTF16Ptr(eventName)))); ev != 0 {
		showSettingsEvent = syscall.Handle(ev)
	} else {
		logging.Log.Warn("could not create the settings request event: %v", err)
	}

	h, _, lastErr := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(UTF16Ptr(mutexName))))
	if h == 0 {
		logging.Log.Warn("could not create the instance mutex: %v", lastErr)
		return true, InstanceInfo{}
	}
	if errno, ok := lastErr.(syscall.Errno); ok && uint32(errno) == errorAlreadyExists {
		// The name is taken, and what the kernel answers about the mutex is that
		// it exists - not which process holds it. Unlike the Unix lock file,
		// which is a file its holder can write a pid into, a named mutex cannot
		// be read back that way, and the program keeps no second file beside it
		// to write one into: the settings directory is the only place that would
		// be, and a file the program leaves there outlives the process that wrote
		// it, which is how a message ends up naming a process that ended long
		// ago. So the message names the directory both copies share, and the one
		// thing a reader can do about it, and says the process is not known. See
		// cannotNameHolder.
		if requestSettings {
			requestSettingsPage()
		}
		return false, InstanceInfo{}
	}
	instanceMutex = syscall.Handle(h)
	instanceTaken = true
	return true, InstanceInfo{}
}

// requestSettingsPage hands the request to the copy that is already running. The
// manual reset event stays signalled until that copy looks at it, so the request
// survives until that copy is ready.
func requestSettingsPage() {
	if showSettingsEvent == 0 {
		logging.Log.Warn("the running instance cannot be asked for its settings page")
		return
	}
	logging.Log.Info("asking the running instance to open its settings page")
	procSetEvent.Call(uintptr(showSettingsEvent))
}

// WaitForSettingsRequest calls f for every request a later copy makes. It
// blocks on its own goroutine and returns only if waiting fails.
func WaitForSettingsRequest(f func()) {
	if showSettingsEvent == 0 {
		return
	}
	for {
		r, _, _ := procWaitForSingleObject.Call(uintptr(showSettingsEvent), waitInfinite)
		if uint32(r) != waitObject0 {
			logging.Log.Warn("waiting for a settings request failed: %#x", uint32(r))
			return
		}
		// Clear the request before handling it, otherwise the loop would keep
		// seeing the signalled state.
		procResetEvent.Call(uintptr(showSettingsEvent))
		f()
	}
}

// stopCommand is how a reader puts an end to the copy that is in the way, with the
// pid the message named. It is here for the message that InstanceInfo.Note builds
// on every platform; see cannotNameHolder for why a pid never reaches it on this
// one.
func stopCommand(pid int) string { return fmt.Sprintf("taskkill /PID %d", pid) }

// cannotNameHolder is what the message says instead of a process id: the one
// honest thing this platform can offer about the copy that holds the name.
func cannotNameHolder() string {
	return "the Windows name of the single copy is a kernel mutex, which does not say which process holds it"
}
