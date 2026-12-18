//go:build linux || darwin

package platform

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// TestTheDirectoryProbeTellsWhatCanBeWritten covers the question the fallback
// rests on. The probe has to be right about three shapes: a directory of its
// own, something that is not a directory, and a path that is not there.
func TestTheDirectoryProbeTellsWhatCanBeWritten(t *testing.T) {
	dir := t.TempDir()
	if !dirIsWritable(dir) {
		t.Errorf("dirIsWritable(%s) = false, want true for a directory of its own", dir)
	}

	file := filepath.Join(dir, "a-file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if dirIsWritable(file) {
		t.Errorf("dirIsWritable(%s) = true, want false for something that is not a directory", file)
	}
	if dirIsWritable(filepath.Join(dir, "gone", "deeper")) {
		t.Error("dirIsWritable() = true for a directory that is not there, want false")
	}
}

// loserAgainst runs acquireInstance as the copy that loses: the test takes the
// lock first, in a directory of its own, and the copy under test finds it held.
// It returns what that copy published and whether it called itself the single
// one.
func loserAgainst(t *testing.T, sock string, wait time.Duration) (listener net.Listener, ours bool) {
	t.Helper()

	saved := settingsConnectWait
	settingsConnectWait = wait
	t.Cleanup(func() { settingsConnectWait = saved })

	home := filepath.Join(t.TempDir(), "settings")
	lock := filepath.Join(t.TempDir(), lockFileName(home))
	// The test stands in for the copy that got there first, and writes what that
	// copy writes: its own process id, so the copy that loses reads a description
	// back instead of waiting for one that never comes.
	if err := os.WriteFile(lock, []byte(fmt.Sprintf(holderLine, os.Getpid())), 0o600); err != nil {
		t.Fatal(err)
	}
	held, err := os.OpenFile(lock, os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if err := syscall.Flock(int(held.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatalf("the test could not take the lock: %v", err)
	}

	got, gotListener, other, gotOurs := acquireInstance(lock, sock, true)
	if got != nil {
		_ = got.Close()
	}
	if gotOurs {
		t.Fatal("a copy that found the lock held called itself the single one")
	}
	if other.PID != os.Getpid() {
		t.Errorf("the copy that lost read pid %d back from the lock file, want the pid the test wrote in (%d)", other.PID, os.Getpid())
	}
	return gotListener, gotOurs
}

// TestTheLosingCopyDoesNotBindTheSocket covers the order a single copy is decided
// in. The copy that lost used to make the socket before it knew it had lost, so
// with a winner that had none it answered its own request for the settings page
// and then exited: the reader asked for the window and nothing opened.
func TestTheLosingCopyDoesNotBindTheSocket(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, socketFileName(filepath.Join(dir, "settings")))

	listener, ours := loserAgainst(t, sock, 50*time.Millisecond)
	if ours {
		t.Fatal("a copy that lost the lock called itself the single one")
	}
	if listener != nil {
		t.Fatal("a copy that lost the lock published a socket of its own")
	}
	if _, err := os.Stat(sock); !os.IsNotExist(err) {
		t.Errorf("a copy that lost the lock left a socket behind: %v", err)
	}
}

// TestTheLosingCopyLeavesTheWinnersSocketAlone covers the other half of binding
// first: the recovery from a bind that failed is to unlink the name and make it
// again, so a copy that bound before it knew it had lost could take the address
// away from a winner whose dial was refused for a moment. The winner would then
// be listening where no later copy can find it.
func TestTheLosingCopyLeavesTheWinnersSocketAlone(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, socketFileName(filepath.Join(dir, "settings")))

	winner, err := listenSettingsSocket(sock)
	if err != nil {
		t.Fatalf("listenSettingsSocket: %v", err)
	}
	t.Cleanup(func() { _ = winner.Close() })
	asked := make(chan struct{}, 1)
	go serveSettingsRequests(winner, func() { asked <- struct{}{} })

	listener, ours := loserAgainst(t, sock, 500*time.Millisecond)
	if ours || listener != nil {
		t.Fatal("a copy that lost the lock published a socket of its own")
	}
	// The request reached the winner, and the winner is still the one a later
	// copy talks to.
	select {
	case <-asked:
	case <-time.After(2 * time.Second):
		t.Fatal("the request never reached the copy that holds the lock")
	}
	if _, err := os.Stat(sock); err != nil {
		t.Fatalf("the winner's socket is gone: %v", err)
	}
	probe, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatalf("the winner's address no longer takes a connection: %v", err)
	}
	_ = probe.Close()
}

// TestTheRequestWaitsForASocketThatIsNotThereYet covers the window the order
// opens: the winner takes the lock a few instructions before it binds, so a copy
// that lost may look before there is anything to find. The request waits that
// moment out rather than being lost to it.
func TestTheRequestWaitsForASocketThatIsNotThereYet(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, socketFileName(filepath.Join(dir, "settings")))

	asked := make(chan struct{}, 1)
	go func() {
		// The winner, arriving at its bind a moment later.
		time.Sleep(80 * time.Millisecond)
		listener, err := listenSettingsSocket(sock)
		if err != nil {
			return
		}
		defer listener.Close()
		serveSettingsRequests(listener, func() { asked <- struct{}{} })
	}()

	listener, ours := loserAgainst(t, sock, 2*time.Second)
	if ours || listener != nil {
		t.Fatal("a copy that lost the lock published a socket of its own")
	}
	select {
	case <-asked:
	case <-time.After(3 * time.Second):
		t.Fatal("the request was lost to the moment before the socket was bound")
	}
}

// TestASecondCopyCanAskTheRunningOneForItsPage covers the whole path with the
// lock held by a copy that also listens, which is the ordinary state of a running
// program.
func TestASecondCopyCanAskTheRunningOneForItsPage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.sock")
	listener, err := listenSettingsSocket(path)
	if err != nil {
		t.Fatalf("listenSettingsSocket: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	asked := make(chan struct{}, 2)
	go serveSettingsRequests(listener, func() { asked <- struct{}{} })

	// A copy probes the socket before it knows whether anyone answers it, so a
	// connection that carries nothing must not open a page.
	probe, err := net.Dial("unix", path)
	if err != nil {
		t.Fatalf("probe dial: %v", err)
	}
	_ = probe.Close()
	select {
	case <-asked:
		t.Fatal("a connection that carried nothing opened the page")
	case <-time.After(100 * time.Millisecond):
	}

	requestSettingsPage(path)

	select {
	case <-asked:
	case <-time.After(2 * time.Second):
		t.Fatal("the request did not reach the copy that was listening")
	}
}

func TestListenSettingsSocketKeepsALiveOneAndReplacesADeadOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.sock")

	// A file that nothing answers is what a crash leaves behind: it is replaced
	// so that this copy can be the one a later one talks to.
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatalf("writing the leftover file: %v", err)
	}
	listener, err := listenSettingsSocket(path)
	if err != nil {
		t.Fatalf("listenSettingsSocket over a leftover file: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	// A second call must not take the address away from the copy serving it.
	if stolen, err := listenSettingsSocket(path); err == nil {
		_ = stolen.Close()
		t.Fatal("the address of a copy that is listening was taken")
	}

	// The original listener is still the one that works.
	asked := make(chan struct{}, 1)
	go serveSettingsRequests(listener, func() { asked <- struct{}{} })
	requestSettingsPage(path)
	select {
	case <-asked:
	case <-time.After(2 * time.Second):
		t.Fatal("the original listener no longer answers")
	}
}

// A unit with PrivateTmp=yes gives the service a /tmp of its own, so the lock it
// takes and the lock a copy started by hand takes are two different files and
// both copies run. StateDirectory= is the one directory they both see, and the
// unit asks for it, so it wins over the temporary directory when it is there.
func TestTheStateDirectoryWinsOverTheTemporaryOne(t *testing.T) {
	state := t.TempDir()
	t.Setenv("STATE_DIRECTORY", state)

	// The directory is chosen once for the life of the process, so the choice made
	// by an earlier run of this test - or by any test before it - is cleared here
	// and asked for again. Without that the answer to both questions below is
	// whatever directory was picked first, and a repeated run of the suite fails
	// on a decision this test never got to watch being made.
	instanceDirOnce = sync.Once{}
	instanceDirPath = ""
	t.Cleanup(func() {
		instanceDirOnce = sync.Once{}
		instanceDirPath = ""
	})

	if got := stateDirectory(); got != state {
		t.Errorf("stateDirectory() = %q, want %q", got, state)
	}
	if got := instanceDir(); got != state {
		t.Errorf("instanceDir() = %q, want the state directory %q", got, state)
	}
	home := filepath.Join(state, "settings")
	if got := filepath.Dir(lockPath(home)); got != state {
		t.Errorf("the lock is in %q, want it under %q", lockPath(home), state)
	}
	if got := filepath.Dir(socketPath(home)); got != state {
		t.Errorf("the socket is in %q, want it under %q", socketPath(home), state)
	}
}

// A run systemd did not start has no state directory, and the temporary
// directory is what it has always used.
func TestNoStateDirectoryFallsBackToTheTemporaryOne(t *testing.T) {
	t.Setenv("STATE_DIRECTORY", "")
	if got := stateDirectory(); got != "" {
		t.Errorf("stateDirectory() = %q, want empty when systemd named none", got)
	}
}

// systemd hands over a list when a unit names more than one directory, and a
// directory that cannot be written is no use for a lock file.
func TestTheStateDirectoryTakesTheFirstOneItCanWrite(t *testing.T) {
	state := t.TempDir()
	t.Setenv("STATE_DIRECTORY", "/proc/nonexistent:"+state+":/also/not/here")
	if got := stateDirectory(); got != state {
		t.Errorf("stateDirectory() = %q, want the first writable one %q", got, state)
	}
}

// The lock and the socket used to live in a directory every account on the
// machine can write to, so any of them could put a lock file at the name first,
// hold it, and leave every copy started afterwards believing another copy was
// already running - with the sticky bit keeping the owner from clearing it. The
// tests below cover where the names are put instead, and what is refused at
// them.

// TestTheSessionRuntimeDirectoryComesBeforeTheUsersOwnDirectories covers the
// order the candidate directories are tried in: the one the session keeps for
// this user alone, then the user's own, and nothing shared at all.
func TestTheSessionRuntimeDirectoryComesBeforeTheUsersOwnDirectories(t *testing.T) {
	session := t.TempDir()
	cache := t.TempDir()
	config := t.TempDir()
	t.Setenv("STATE_DIRECTORY", "")
	t.Setenv("XDG_RUNTIME_DIR", session)
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("XDG_CONFIG_HOME", config)

	want := []string{session, cache, config}
	if got := instanceDirCandidates(); !slices.Equal(got, want) {
		t.Errorf("instanceDirCandidates() = %q, want %q", got, want)
	}
}

// TestADirectoryAnyoneCanWriteInIsPassedOver covers what the directory is asked
// for: a name in it has to be one this user alone can have put there, so a
// directory the group or anyone else may write into is no better than /tmp was.
func TestADirectoryAnyoneCanWriteInIsPassedOver(t *testing.T) {
	shared := t.TempDir()
	if err := os.Chmod(shared, 0o777); err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	config := t.TempDir()
	t.Setenv("STATE_DIRECTORY", "")
	t.Setenv("XDG_RUNTIME_DIR", shared)
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("XDG_CONFIG_HOME", config)

	got := instanceDirCandidates()
	if slices.Contains(got, shared) {
		t.Errorf("instanceDirCandidates() = %q, want the world writable %q left out", got, shared)
	}
	if len(got) == 0 || got[0] != cache {
		t.Errorf("instanceDirCandidates() = %q, want %q first", got, cache)
	}
}

// TestTheUsersOwnCacheDirectoryIsMadeWhenItIsNotThereYet covers the run that no
// session started: no XDG_RUNTIME_DIR to use, and a home directory that has
// never had an XDG program in it. The name still has to land in a directory of
// this user's own, so one is made rather than the lock falling through to a
// shared directory.
func TestTheUsersOwnCacheDirectoryIsMadeWhenItIsNotThereYet(t *testing.T) {
	home := t.TempDir()
	cache := filepath.Join(home, "cache")
	t.Setenv("STATE_DIRECTORY", "")
	// A relative value is not a path this run can put a name in.
	t.Setenv("XDG_RUNTIME_DIR", "relative")
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", home)

	got := instanceDirCandidates()
	if len(got) == 0 || got[0] != cache {
		t.Fatalf("instanceDirCandidates() = %q, want %q first", got, cache)
	}
	if !privateDir(cache, false) {
		t.Errorf("%s was not made a directory only this user can write to", cache)
	}
}

// TestNoUsableDirectoryRefusesToStart covers the failure the lock was allowed to
// have before: with nowhere to take the lock, a copy ran anyway and could not
// tell itself from a second one. It refuses now, which is the one answer that
// keeps two copies off the same config.json.
func TestNoUsableDirectoryRefusesToStart(t *testing.T) {
	for _, name := range []string{"STATE_DIRECTORY", "XDG_RUNTIME_DIR", "XDG_CACHE_HOME", "XDG_CONFIG_HOME"} {
		t.Setenv(name, "")
	}
	// A home that is not there and cannot be made, so neither the cache nor the
	// config directory is any use.
	t.Setenv("HOME", "/proc/sdautologin-no-such-home")
	t.Cleanup(func() {
		instanceTaken = false
		instanceLock = nil
		settingsListener = nil
	})

	if got := instanceDirCandidates(); len(got) != 0 {
		t.Fatalf("instanceDirCandidates() = %q, want none", got)
	}
	home := t.TempDir()
	if held, other := AcquireSingleInstance(home, false); held {
		t.Error("a copy started although there was no directory to take the lock in")
	} else {
		// Nothing was asked and nothing was answered, so the message must not
		// claim a second copy is running: there may be none, and a reader sent
		// looking for one is kept from the directory that is the problem.
		if !other.Undecided {
			t.Error("a run that could not take the name at all described another copy")
		}
		if note := other.Note(home); strings.Contains(note, "another instance is already running") {
			t.Errorf("the message claims another copy is running although the question was never asked:\n%s", note)
		} else if !strings.Contains(note, home) {
			t.Errorf("the message does not name the settings directory:\n%s", note)
		}
	}
}

// TestALockFileThatIsASymbolicLinkIsNotFollowed covers the file the lock is taken
// on: the name has to be a file this program made, not a link that points the run
// at a file of someone else's choosing. The file at the other end is held here,
// so a run that followed the link would take its answer from a lock another
// process holds and report another instance.
func TestALockFileThatIsASymbolicLinkIsNotFollowed(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "somebody-elses-file")
	if err := os.WriteFile(target, []byte("not a lock file"), 0o600); err != nil {
		t.Fatal(err)
	}
	held, err := os.OpenFile(target, os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if err := syscall.Flock(int(held.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}

	link := filepath.Join(dir, lockFileName(filepath.Join(dir, "settings")))
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	lock, listener, _, ours := acquireInstance(link, filepath.Join(dir, socketFileName(filepath.Join(dir, "settings"))), false)
	if lock != nil {
		_ = lock.Close()
	}
	if listener != nil {
		_ = listener.Close()
	}
	if !ours {
		t.Error("the run followed the link: it reported another instance from the lock held at the other end of it")
	}
	if lock != nil {
		t.Error("a lock file that is a symbolic link was opened")
	}
	info, err := os.Lstat(link)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the symbolic link at %s is gone: %v", link, err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "not a lock file" {
		t.Errorf("the file at the other end of the link was written to: %q, %v", data, err)
	}
}

// TestALockFileAnyoneCanWriteIsRefused covers the other half of what the lock
// name is checked for, and the name that is not a file at all.
func TestALockFileAnyoneCanWriteIsRefused(t *testing.T) {
	dir := t.TempDir()

	open := filepath.Join(dir, "open-lock")
	if err := os.WriteFile(open, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	// The umask may have taken the write bits off at creation, and they are the
	// whole point of the case, so they are put back by hand.
	if err := os.Chmod(open, 0o666); err != nil {
		t.Fatal(err)
	}
	if f, err := openLockFile(open); err == nil {
		_ = f.Close()
		t.Error("a lock file the group and everyone else may write was accepted")
	}

	if err := os.Mkdir(filepath.Join(dir, "a-directory"), 0o700); err != nil {
		t.Fatal(err)
	}
	if f, err := openLockFile(filepath.Join(dir, "a-directory")); err == nil {
		_ = f.Close()
		t.Error("a directory at the lock name was accepted as a lock file")
	}

	good := filepath.Join(dir, lockFileName(filepath.Join(dir, "settings")))
	f, err := openLockFile(good)
	if err != nil {
		t.Fatalf("openLockFile(%s) = %v, want the lock file this program makes", good, err)
	}
	_ = f.Close()
}

// TestASocketNameThatIsASymbolicLinkIsRefused covers the other rendezvous name.
// Everything done with the socket name - probing it, unlinking it, binding over
// it - would be done to whatever a link at the name points at.
func TestASocketNameThatIsASymbolicLinkIsRefused(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "somebody-elses-file")
	if err := os.WriteFile(target, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, socketFileName(filepath.Join(dir, "settings")))
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	if listener, err := listenSettingsSocket(link); err == nil {
		_ = listener.Close()
		t.Error("a symbolic link was bound over")
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "keep me" {
		t.Errorf("the file at the other end of the link was changed: %q, %v", data, err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the symbolic link at %s is gone: %v", link, err)
	}
}

// TestTheSettingsSocketIsMadePrivate covers the mode of the socket itself. bind
// makes it with the session umask alone, so with a umask of 0 - put in place here
// so that the check means something - the socket used to come out world
// writable.
func TestTheSettingsSocketIsMadePrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), socketFileName(filepath.Join(t.TempDir(), "settings")))
	old := syscall.Umask(0)
	defer syscall.Umask(old)

	listener, err := listenSettingsSocket(path)
	if err != nil {
		t.Fatalf("listenSettingsSocket: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("the settings socket was made %o, want 600", got)
	}
}

// TestAConnectionFromAnotherUserIsRefused covers the check on the process at the
// other end of a settings connection. A test runs as one user, so the kernel is
// asked for that user's connections either way; naming another uid is the same
// decision the code makes about a connection from another account, and the
// request that goes through once the right uid is named again shows that it was
// the uid and nothing else that turned the first one away.
func TestAConnectionFromAnotherUserIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), socketFileName(filepath.Join(t.TempDir(), "settings")))
	listener, err := listenSettingsSocket(path)
	if err != nil {
		t.Fatalf("listenSettingsSocket: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	asked := make(chan struct{}, 2)
	go serveSettingsRequests(listener, func() { asked <- struct{}{} })

	mine := settingsPeerUID.Load()
	t.Cleanup(func() { settingsPeerUID.Store(mine) })
	settingsPeerUID.Store(mine + 1)

	requestSettingsPage(path)
	select {
	case <-asked:
		t.Fatal("a request from another user opened the settings page")
	case <-time.After(200 * time.Millisecond):
	}

	settingsPeerUID.Store(mine)
	requestSettingsPage(path)
	select {
	case <-asked:
	case <-time.After(2 * time.Second):
		t.Fatal("the request from this user did not reach the listener")
	}
}

// runningCopy is a child of this test binary that holds the single instance for
// one settings directory: a real second copy of the program, in a process of its
// own, which is the only way to see the lock - and the pid written into it - work
// across processes. A test holding the lock itself would only be testing that a
// descriptor it took blocks a second descriptor in the same process.
type runningCopy struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	output *bufio.Reader
	// complaints is where the child's stderr goes, so a child that dies before it
	// holds anything can say why.
	complaints *strings.Builder
}

// startRunningCopy starts the copy for home and waits until it says it holds the
// name. Both the test and the child work in the directory the test named in
// STATE_DIRECTORY, which the child inherits.
func startRunningCopy(t *testing.T, home string) *runningCopy {
	t.Helper()

	c := &runningCopy{complaints: &strings.Builder{}}
	c.cmd = exec.Command(os.Args[0], "-test.run=TestTheCopyThatHoldsTheLockForAnotherProcess")
	c.cmd.Env = append(os.Environ(), holdingForHome+"="+home)
	out, err := c.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	c.output = bufio.NewReader(out)
	c.cmd.Stderr = c.complaints
	if c.stdin, err = c.cmd.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	if err := c.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.stop)

	line, err := c.output.ReadString('\n')
	if strings.TrimSpace(line) != "holding" {
		t.Fatalf("the copy that was to hold the name for %s said %q: %v (%s)", home, line, err, c.complaints.String())
	}
	return c
}

// stop ends the copy, which is also when the lock it holds goes away.
func (c *runningCopy) stop() {
	// Closing the pipe lets the copy end by itself; the kill is only there so
	// that a copy that is stuck cannot hold the test up.
	_ = c.stdin.Close()
	_ = c.cmd.Process.Kill()
	_ = c.cmd.Wait()
}

// pid is the process this copy is, which is the pid its lock file has to carry.
func (c *runningCopy) pid() int { return c.cmd.Process.Pid }

// resetInstance gives the answered name back, so that the next test in this
// process can ask again. The lock itself is released when the descriptor is
// closed, which is what this does.
func resetInstance(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		instanceTaken = false
		if instanceLock != nil {
			_ = instanceLock.Close()
		}
		instanceLock = nil
		settingsListener = nil
	})
}

// TestASecondCopyOnTheSameDirectoryIsRefusedAndNamesTheCopyInTheWay covers the
// lock across processes, which is what it is for: the copy that wins takes it,
// and a copy that starts beside it on the same settings directory has to find it
// taken and step aside. What it is told is the finding this answers: not "another
// instance is running", but which process, which directory, and how to stop it.
func TestASecondCopyOnTheSameDirectoryIsRefusedAndNamesTheCopyInTheWay(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("STATE_DIRECTORY", dir)
	resetInstance(t)

	home := filepath.Join(dir, "settings")
	running := startRunningCopy(t, home)

	held, other := AcquireSingleInstance(home, false)
	if held {
		t.Fatalf("a copy started although another process was holding the name of %s", home)
	}
	// The pid is the child's, read back from the lock file across processes: the
	// whole point of writing it there.
	if other.PID != running.pid() {
		t.Errorf("the copy that lost read pid %d from the lock file, want %d (the copy that holds it)", other.PID, running.pid())
	}
	note := other.Note(home)
	for _, want := range []string{
		fmt.Sprintf("pid %d", running.pid()),
		home,
		filepath.Join(home, "config.json"),
		fmt.Sprintf("kill %d", running.pid()),
		"tray icon",
	} {
		if !strings.Contains(note, want) {
			t.Errorf("the message does not name %q:\n%s", want, note)
		}
	}
}

// TestACopyOnAnotherDirectoryIsNotStopped covers the finding itself. Two copies
// of the program with two --home directories keep two config.json files, two
// sessions of the portal and two tray icons; neither is the other's second start.
// The names used to be the same for the whole session and the machine, so a copy
// on one directory was refused because a copy on an unrelated one was running -
// a defect, not a wording problem: the finding was "the message is unhelpful",
// and what it was hiding was that the running copy had nothing to do with this
// one.
func TestACopyOnAnotherDirectoryIsNotStopped(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("STATE_DIRECTORY", dir)
	resetInstance(t)

	one := filepath.Join(dir, "one")
	two := filepath.Join(dir, "two")
	if lockFileName(one) == lockFileName(two) {
		t.Fatal("two settings directories share one lock name, so one copy would stop the other")
	}
	running := startRunningCopy(t, one)

	held, other := AcquireSingleInstance(two, false)
	if !held {
		t.Fatalf("a copy that keeps its settings in %s was stopped by the copy working on %s: %s", two, one, other.Note(two))
	}
	// Two names on disk, one per directory, and this copy is the one the second
	// directory belongs to.
	for _, home := range []string{one, two} {
		if _, err := os.Stat(filepath.Join(dir, lockFileName(home))); err != nil {
			t.Errorf("no lock file was made for %s: %v", home, err)
		}
	}
	// And from the outside: a copy that starts now on either directory is turned
	// away by the copy that holds it - the child by the running copy of the test,
	// this directory by this process - and each is told which process that is.
	if said := startRefusedCopy(t, two); !strings.Contains(said, fmt.Sprintf("pid %d", os.Getpid())) || !strings.Contains(said, two) {
		t.Errorf("a copy turned away from %s was not told which process holds it and where it keeps its settings:\n%s", two, said)
	}
	if said := startRefusedCopy(t, one); !strings.Contains(said, fmt.Sprintf("pid %d", running.pid())) || !strings.Contains(said, one) {
		t.Errorf("a copy turned away from %s was not told which process holds it and where it keeps its settings:\n%s", one, said)
	}
}

// startRefusedCopy starts the copy for home, which is expected to be turned away,
// and hands back what it said. The child runs the same test as startRunningCopy:
// it is a copy of the program in a process of its own, and what it prints on the
// way out is the message a reader of the program would get.
func startRefusedCopy(t *testing.T, home string) string {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=TestTheCopyThatHoldsTheLockForAnotherProcess")
	cmd.Env = append(os.Environ(), holdingForHome+"="+home)
	var complaints strings.Builder
	// Its standard input is closed at once, so a copy that does hold the name
	// ends by itself instead of waiting for this test to say something.
	cmd.Stdout = io.Discard
	cmd.Stderr = &complaints
	if err := cmd.Run(); err == nil {
		t.Errorf("the copy for %s was not turned away; it held the name", home)
	}
	return complaints.String()
}

// holdingForHome is the environment variable that turns the test below into the
// copy a test starts, and names the settings directory it holds the name for.
const holdingForHome = "SDAUTOLOGIN_TEST_HOLDING_HOME"

// TestTheCopyThatHoldsTheLockForAnotherProcess is not a test of its own: it is
// the copy that the tests above start, which takes the name for one settings
// directory and says so, so that they can watch a second copy meet a copy running
// in another process.
func TestTheCopyThatHoldsTheLockForAnotherProcess(t *testing.T) {
	home := os.Getenv(holdingForHome)
	if home == "" {
		t.Skip("the copy that a test starts, not a test of its own")
	}
	if held, other := AcquireSingleInstance(home, false); !held {
		// The message a reader of the program would get, on the channel it is
		// printed to, so a test can read it back.
		fmt.Fprintln(os.Stderr, other.Note(home))
		t.Fatalf("the copy could not take the name for %s", home)
	}
	fmt.Println("holding")
	// Hold it until the test that started us is done: the lock goes away with
	// the process, so it has to stay alive for as long as the test needs it.
	_, _ = io.Copy(io.Discard, os.Stdin)
}

// TestThePidIsReadBackFromTheLockFile covers the description on its own, in one
// process: what the copy that holds the name writes, and what a copy that loses
// makes of it.
func TestThePidIsReadBackFromTheLockFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, lockFileName(t.TempDir()))
	f, err := openLockFile(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })

	// An older version left the file empty, and a person may have written
	// something else into it: neither is a description.
	if info, ok := readHolder(f); ok {
		t.Errorf("an empty lock file was read as a description of pid %d", info.PID)
	}
	for _, text := range []string{"", "\n", "not a pid", "pid=", "pid=0", "pid=-4", "pid=abc"} {
		if pid, ok := parseHolder(text); ok {
			t.Errorf("parseHolder(%q) = %d, true, want no pid", text, pid)
		}
	}

	publishHolder(f)
	info, ok := readHolder(f)
	if !ok {
		t.Fatal("the process id this run wrote into the lock file could not be read back")
	}
	if info.PID != os.Getpid() {
		t.Errorf("the lock file describes pid %d, want this process (%d)", info.PID, os.Getpid())
	}
	if note := info.Note(dir); !strings.Contains(note, fmt.Sprintf("pid %d", os.Getpid())) {
		t.Errorf("the message does not name the process it is about:\n%s", note)
	}
}

// TestAPidThatIsGoneIsNotBelieved covers the file a copy that ended leaves behind:
// the lock goes away with the process, the file stays, and the pid in it names
// nothing. A message built from that pid would send the reader after a process
// that has not existed since - the one thing a message about "who is running"
// must not do.
func TestAPidThatIsGoneIsNotBelieved(t *testing.T) {
	dir := t.TempDir()
	f, err := openLockFile(filepath.Join(dir, lockFileName(t.TempDir())))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	// A pid above the kernel's own limit (PID_MAX_LIMIT, 4M on Linux) names no
	// process, and no process can appear at it while this test runs.
	const gone = 999999999
	if _, err := f.WriteAt([]byte(fmt.Sprintf(holderLine, gone)), 0); err != nil {
		t.Fatal(err)
	}
	if processAlive(gone) {
		t.Fatalf("pid %d is a running process on this machine, so this test cannot say what a dead one looks like", gone)
	}

	saved := instanceReadWait
	instanceReadWait = 60 * time.Millisecond
	t.Cleanup(func() { instanceReadWait = saved })

	if info := describeHolder(f); info.PID != 0 {
		t.Errorf("the copy that lost read pid %d out of a file whose holder had ended, want no pid", info.PID)
	}
	note := InstanceInfo{}.Note(dir)
	if !strings.Contains(note, dir) || !strings.Contains(note, "tray icon") {
		t.Errorf("the message without a pid does not say where the copy is and what to do:\n%s", note)
	}
	if strings.Contains(note, fmt.Sprintf("%d", gone)) {
		t.Errorf("the message names the pid of a process that ended:\n%s", note)
	}
}

// TestTheDescriptionIsWaitedFor covers the moment between the winner taking the
// lock and writing its pid into it: a copy that arrives in that instant must not
// give up on the name of the process that just beat it.
func TestTheDescriptionIsWaitedFor(t *testing.T) {
	dir := t.TempDir()
	f, err := openLockFile(filepath.Join(dir, lockFileName(t.TempDir())))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}

	// The copy that won, writing its pid a moment after taking the lock.
	go func() {
		time.Sleep(50 * time.Millisecond)
		publishHolder(f)
	}()

	info := describeHolder(f)
	if info.PID != os.Getpid() {
		t.Errorf("the copy that lost read pid %d, want the pid written a moment later (%d)", info.PID, os.Getpid())
	}
}

// TestTheKeyIsOneDirectorySpelledAnyWay covers what the key is derived from. Two
// runs of one directory have to agree on it even when they were started
// differently - ./sda beside /home/u/sda, or a link beside what it points at -
// because a disagreement means two copies running on one config.json, which is
// the state the name exists to prevent.
func TestTheKeyIsOneDirectorySpelledAnyWay(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings")
	if err := os.Mkdir(settings, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link-to-settings")
	if err := os.Symlink(settings, link); err != nil {
		t.Fatal(err)
	}

	if instanceKey(settings) != instanceKey(link) {
		t.Errorf("a link and the directory it points at got keys %q and %q", instanceKey(link), instanceKey(settings))
	}
	if instanceKey(settings) == instanceKey(filepath.Join(dir, "elsewhere")) {
		t.Error("two different directories got one key, so one copy would stop the other")
	}
	if len(instanceKey(settings)) != instanceKeyLength {
		t.Errorf("the key is %q, want %d characters", instanceKey(settings), instanceKeyLength)
	}

	t.Chdir(dir)
	if instanceKey("settings") != instanceKey(settings) {
		t.Errorf("a relative path got key %q, want the key of %q", instanceKey("settings"), settings)
	}
}

// TestWaitingWithNoSocketReturnsAtOnce covers the shape every platform has to
// have: a run that never published a socket has nothing to wait on, and the tray
// asks it to wait on every start.
func TestWaitingWithNoSocketReturnsAtOnce(t *testing.T) {
	saved := settingsListener
	settingsListener = nil
	t.Cleanup(func() { settingsListener = saved })

	done := make(chan struct{})
	go func() {
		WaitForSettingsRequest(func() {})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Error("WaitForSettingsRequest blocked with no socket to listen on")
	}
}

// TestTheSharedTemporaryDirectoryIsNeverUsed covers the finding itself: the
// rendezvous names used to live in os.TempDir(), which every account on the
// machine can write to, so any of them could put a lock file there first and hold
// it. The candidate directories are asked here with a temporary directory of our
// own standing in for the shared one, and none of them may be it.
func TestTheSharedTemporaryDirectoryIsNeverUsed(t *testing.T) {
	shared := t.TempDir()
	if err := os.Chmod(shared, 0o1777); err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	config := t.TempDir()
	t.Setenv("TMPDIR", shared)
	t.Setenv("STATE_DIRECTORY", "")
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("XDG_CONFIG_HOME", config)

	if got := os.TempDir(); got != shared {
		t.Fatalf("os.TempDir() = %q, want the directory this test set up (%q)", got, shared)
	}
	got := instanceDirCandidates()
	if slices.Contains(got, shared) {
		t.Errorf("instanceDirCandidates() = %q, want the shared temporary directory left out", got)
	}
	if len(got) == 0 || got[0] != cache {
		t.Errorf("instanceDirCandidates() = %q, want %q first", got, cache)
	}
}
