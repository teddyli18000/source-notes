package app

import (
	"sync"
	"testing"
)

// The configuration a caller gets from Config is read after the lock is released,
// so the arrangement only works if an installed configuration is never changed in
// place. This pins that: a reader holding the pointer it got before a write still
// sees what it saw, and the write it did not see is in the pointer Config returns
// afterwards.
func TestAConfigurationHandedOutIsNeverChangedUnderTheReader(t *testing.T) {
	state, _ := lockState(t, "s1234567")

	before := state.Config()
	intervalBefore := before.CheckIntervalSeconds
	accountsBefore := len(before.Accounts)

	var wg sync.WaitGroup
	stop := make(chan struct{})
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				// What a reader does: take the pointer, then read fields from it
				// with no lock held.
				cfg := state.Config()
				if cfg.CheckIntervalSeconds != intervalBefore && cfg.CheckIntervalSeconds != 42 {
					t.Errorf("a reader saw an interval nobody installed: %d", cfg.CheckIntervalSeconds)
					return
				}
				if len(cfg.Accounts) != accountsBefore && len(cfg.Accounts) != 0 {
					t.Errorf("a reader saw an account list nobody installed: %d", len(cfg.Accounts))
					return
				}
			}
		}()
	}

	for i := 0; i < 20; i++ {
		next := state.Config().Clone()
		next.CheckIntervalSeconds = 42
		next.Accounts = nil
		if err := state.updateLocked(next); err != nil {
			t.Fatal(err)
		}
		next = state.Config().Clone()
		next.CheckIntervalSeconds = intervalBefore
		next.Accounts = accountsNamed("s1234567")
		if err := state.updateLocked(next); err != nil {
			t.Fatal(err)
		}
	}
	close(stop)
	wg.Wait()

	if before.CheckIntervalSeconds != intervalBefore {
		t.Errorf("the configuration handed out before the writes now reads %d, and it read %d",
			before.CheckIntervalSeconds, intervalBefore)
	}
	if len(state.Config().Accounts) != accountsBefore {
		t.Errorf("the running configuration ends with %d account(s), and it started with %d",
			len(state.Config().Accounts), accountsBefore)
	}
}
