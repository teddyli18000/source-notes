package app

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"sdautologin/internal/config"
	"sdautologin/internal/logging"
)

// These are the checks on the one lock every writer of the configuration takes.
// What a writer changes is three things at once - config.json, the in-memory
// configuration the page is drawn from, and the check loop that signs in - and
// each of them is read by somebody else, so the three have to change together.

// lockState is a shared state on a file of its own, with the accounts given.
func lockState(t *testing.T, names ...string) (*AppState, string) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "config.json")
	cfg, err := config.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Accounts = accountsNamed(names...)
	// A portal that refuses the connection at once, so a restarted loop costs no
	// test time: these checks are about the configuration, not the network.
	cfg.PortalBaseURL = "http://127.0.0.1:1/"
	cfg.EportalURL = "http://127.0.0.1:1/eportal/"
	cfg.HTTPTimeoutSeconds = 2
	cfg.CheckIntervalSeconds = 3600
	cfg.AutoLogin = false
	cfg.CheckInternet = false
	cfg.CheckForUpdates = false
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	return New(cfg), path
}

// accountsNamed is one entry per name, each with a password, so a save keeps it.
func accountsNamed(names ...string) []config.Account {
	out := make([]config.Account, 0, len(names))
	for _, name := range names {
		out = append(out, config.Account{Username: name, Password: "p@ss"})
	}
	return out
}

// namesOf is the account list of a configuration as one string.
func namesOf(cfg *config.Config) string {
	names := make([]string, 0, len(cfg.Accounts))
	for _, entry := range cfg.Accounts {
		names = append(names, entry.Username)
	}
	return strings.Join(names, ",")
}

// editOf is a copy of the running configuration with its account list replaced,
// which is what every caller of Update hands it.
func editOf(state *AppState, names ...string) *config.Config {
	next := state.Config().Clone()
	next.Accounts = accountsNamed(names...)
	return next
}

// TestTwoSavesAtOnceLeaveOneConfiguration covers two writers that both go
// through Update - the settings page in two tabs, the page and a click on the
// tray menu. Update writes the file and only then swaps the in-memory
// configuration; without one lock across the two, the file can end up naming one
// account and the page another, and the next start reads back what the page never
// showed.
func TestTwoSavesAtOnceLeaveOneConfiguration(t *testing.T) {
	state, path := lockState(t, "seed")

	const rounds = 200
	for i := 0; i < rounds; i++ {
		alice, bob := editOf(state, "alice"), editOf(state, "bob")
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); _ = state.Update(alice) }()
		go func() { defer wg.Done(); _ = state.Update(bob) }()
		wg.Wait()

		onDisk, err := config.LoadConfig(path)
		if err != nil {
			t.Fatalf("round %d: reading the file the saves wrote: %v", i, err)
		}
		if got, want := namesOf(onDisk), namesOf(state.Config()); got != want {
			t.Fatalf("round %d: the file names %q and the settings page is drawn from %q, so the next start reads a configuration this run never showed", i, got, want)
		}
	}
}

// TestABlockOnTheWriteLockHoldsBothWriters is the other half of the check above,
// and the deterministic one: while the lock is held by somebody else, neither
// Update nor Reload may get into the file. A writer that reads or writes outside
// the lock gets through here even though the two are only rarely concurrent.
func TestABlockOnTheWriteLockHoldsBothWriters(t *testing.T) {
	state, _ := lockState(t, "seed")

	state.writeMu.Lock()
	results := make(chan string, 2)
	go func() {
		if err := state.Update(editOf(state, "alice")); err != nil {
			results <- "Update: " + err.Error()
			return
		}
		results <- ""
	}()
	go func() {
		if _, err := state.Reload(); err != nil {
			results <- "Reload: " + err.Error()
			return
		}
		results <- ""
	}()

	// Neither may finish while the lock is held. A short window is enough: what
	// is being checked is that they wait at all, not how long they would take.
	deadline := time.After(150 * time.Millisecond)
	for i := 0; i < 2; i++ {
		select {
		case <-results:
			t.Fatal("a writer finished while another held the write lock, so it did not take it")
		case <-deadline:
			i = 2
		}
	}
	state.writeMu.Unlock()

	for i := 0; i < 2; i++ {
		<-results
	}
}

// TestAReloadReadsTheFileAfterItTakesTheLock is the deterministic half of the
// check below: a reload that reads the file before taking the write lock brings
// back text that a save has already replaced, and then writes that text back over
// the save. The change made while the lock is held is the one a command line
// --save makes from another process.
func TestAReloadReadsTheFileAfterItTakesTheLock(t *testing.T) {
	state, path := lockState(t, "alice")

	state.writeMu.Lock()
	reloaded := make(chan string, 1)
	go func() {
		next, err := state.Reload()
		if err != nil {
			reloaded <- "error: " + err.Error()
			return
		}
		reloaded <- namesOf(next)
	}()

	// Long enough for a reload that reads outside the lock to have read the file
	// as it was before the change below.
	time.Sleep(100 * time.Millisecond)
	other, err := config.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	other.Accounts = accountsNamed("bob")
	if err := other.Save(); err != nil {
		t.Fatal(err)
	}
	state.writeMu.Unlock()

	got := <-reloaded
	if got != "bob" {
		t.Errorf("the reload came back with %q, want the file as it stood when the reload read it under the lock (%q)", got, "bob")
	}
	if want := namesOf(state.Config()); want != "bob" {
		t.Errorf("the running configuration names %q, want %q: the reload wrote back the text it had read before the change", want, "bob")
	}
}

// TestAReloadDoesNotPutTheOldTextBack is the same property under real
// concurrency: a reload and a save, both through the state, with the file and the
// in-memory configuration agreeing afterwards however the two interleave.
func TestAReloadDoesNotPutTheOldTextBack(t *testing.T) {
	state, path := lockState(t, "seed")

	const rounds = 100
	for i := 0; i < rounds; i++ {
		saved := editOf(state, "bob")
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); _ = state.Update(saved) }()
		go func() { defer wg.Done(); _, _ = state.Reload() }()
		wg.Wait()

		onDisk, err := config.LoadConfig(path)
		if err != nil {
			t.Fatalf("round %d: reading the file: %v", i, err)
		}
		if got, want := namesOf(onDisk), namesOf(state.Config()); got != want {
			t.Fatalf("round %d: the file names %q and the settings page is drawn from %q", i, got, want)
		}
	}
}

// TestTheLoopIsRestartedOnTheConfigurationTheStateHolds covers the third holder
// of the configuration. Update swaps the in-memory one and restarts the loop on
// the same value, and a reader sees the loop's value in the settings it starts
// with: a restart that lands after another writer's swap leaves the program
// signing in as one account while the page shows another.
func TestTheLoopIsRestartedOnTheConfigurationTheStateHolds(t *testing.T) {
	logDir := t.TempDir()
	logging.Log.Init(logDir, true)
	t.Cleanup(logging.Log.CloseFile)

	state, _ := lockState(t, "seed")
	// A running program, so Update takes the path it takes in one.
	state.started = true
	defer state.Stop()

	const rounds = 20
	for i := 0; i < rounds; i++ {
		alice, bob := editOf(state, "alice"), editOf(state, "bob")
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); _ = state.Update(alice) }()
		go func() { defer wg.Done(); _ = state.Update(bob) }()
		wg.Wait()

		want := namesOf(state.Config())
		if got := lastRestartedOn(t, logging.Log.Path()); got != want {
			t.Fatalf("round %d: the page is drawn from %q and the check loop was last started on %q", i, want, got)
		}
	}
}

// lastRestartedOn reads the account list out of the last "restarting the check
// loop on new settings" line, which is the settings the loop is running with.
func lastRestartedOn(t *testing.T, path string) string {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the log: %v", err)
	}
	lines := strings.Split(string(data), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if !strings.Contains(lines[i], "restarting the check loop on new settings:") {
			continue
		}
		for _, name := range []string{"alice", "bob", "seed"} {
			if strings.Contains(lines[i], `accounts="`+name) {
				return name
			}
		}
		return "?"
	}
	t.Fatal("the log holds no restart of the check loop, so this check read nothing")
	return ""
}
