package platform

import (
	"context"
	"runtime"
	"sync"
	"testing"
	"time"
)

// installNetworkChangeSource puts src in the place of the system's own
// notification, for the length of one test, and returns the function that puts
// the real one back.
//
// The lock is the one the watcher reads the hook under: a watcher started by an
// earlier test and not stopped yet would otherwise be reading a variable this call
// writes, which is a data race and not a finding a reader should have to reason
// about.
func installNetworkChangeSource(t *testing.T, src networkChangeSource) func() {
	t.Helper()
	networkChangeHookMu.Lock()
	previous := networkChangeHook
	networkChangeHook = src
	networkChangeHookMu.Unlock()
	return func() {
		networkChangeHookMu.Lock()
		networkChangeHook = previous
		networkChangeHookMu.Unlock()
	}
}

// fakeNetworkChangeSource is a source a test moves by hand. It has the shape every
// source in this package has - a goroutine that ends when the context ends or when
// it is stopped, and a stop that returns only after that goroutine is gone - so a
// watcher that failed to stop its source is a goroutine the leak test below sees,
// not a piece of test scaffolding that always looks clean.
//
// push is how a test reports a change. A watcher that is not reading at the moment
// one is pushed loses nothing worth keeping: the channel holds one value, which is
// the same rule the real sources keep.
func fakeNetworkChangeSource() (source networkChangeSource, push func()) {
	events := make(chan struct{}, 1)
	source = func(ctx context.Context) (<-chan struct{}, <-chan struct{}, func()) {
		quit := make(chan struct{})
		done := make(chan struct{})
		go func() {
			defer close(done)
			select {
			case <-ctx.Done():
			case <-quit:
			}
		}()
		var once sync.Once
		// This source has only changes to report, so its tick channel is nil.
		return events, nil, func() {
			once.Do(func() { close(quit) })
			<-done
		}
	}
	push = func() {
		select {
		case events <- struct{}{}:
		default:
		}
	}
	return source, push
}

// fakeNetworkSourceWithTicks is a source that reports both kinds, which is what a
// platform whose subscription failed at run time looks like: the changes it can
// still see, and the periods that pass anyway.
func fakeNetworkSourceWithTicks() (source networkChangeSource, pushChange, pushTick func()) {
	changes := make(chan struct{}, 1)
	ticks := make(chan struct{}, 1)
	source = func(ctx context.Context) (<-chan struct{}, <-chan struct{}, func()) {
		quit := make(chan struct{})
		done := make(chan struct{})
		go func() {
			defer close(done)
			select {
			case <-ctx.Done():
			case <-quit:
			}
		}()
		var once sync.Once
		return changes, ticks, func() {
			once.Do(func() { close(quit) })
			<-done
		}
	}
	pushChange = func() {
		select {
		case changes <- struct{}{}:
		default:
		}
	}
	pushTick = func() {
		select {
		case ticks <- struct{}{}:
		default:
		}
	}
	return source, pushChange, pushTick
}

// goroutineBaseline is how many goroutines are running before a test starts the
// ones it is about to count. A short pause first, since the count includes
// goroutines an earlier test left on their way out.
func goroutineBaseline() int {
	time.Sleep(20 * time.Millisecond)
	return runtime.NumGoroutine()
}

// waitForGoroutinesAtMost fails the test when more than want goroutines are still
// running. It waits, because a goroutine that has been told to stop still has to
// be scheduled to return: the assertion is that nothing is left behind, not that
// it left within the same instant.
func waitForGoroutinesAtMost(t *testing.T, want int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if got := runtime.NumGoroutine(); got <= want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d goroutines are still running 5s after every watcher was stopped, %d before any was started",
				runtime.NumGoroutine(), want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// The seam this package exists to have: a test reports a network change and the
// waiter on the other side of WatchNetworkChanges wakes up. Nothing here touches
// the network, which is the point - the real notification arrives when an
// interface goes down, and no test can arrange that.
func TestWatchNetworkChangesReportsTheChangeASourceInjected(t *testing.T) {
	source, push := fakeNetworkChangeSource()
	defer installNetworkChangeSource(t, source)()

	changes, ticks, stop := WatchNetworkChanges(context.Background())
	defer stop()

	select {
	case <-changes:
		t.Fatal("a change was reported before one was injected")
	case <-ticks:
		t.Fatal("a wake-up was reported by a source that has no tick channel")
	case <-time.After(50 * time.Millisecond):
	}

	push()

	select {
	case <-changes:
	case <-time.After(5 * time.Second):
		t.Fatal("the change injected through the source never reached the waiter")
	}
}

// A watcher that is stopped takes its goroutine and its source's goroutine with
// it, and stopping it twice is one stop. The count is of the whole process, since
// a goroutine that outlived its watcher is not attributable to one watcher once
// there are twenty of them.
func TestWatchNetworkChangesLeavesNoGoroutineBehind(t *testing.T) {
	baseline := goroutineBaseline()
	for i := 0; i < 20; i++ {
		source, push := fakeNetworkChangeSource()
		restore := installNetworkChangeSource(t, source)
		changes, _, stop := WatchNetworkChanges(context.Background())
		push()
		select {
		case <-changes:
		case <-time.After(5 * time.Second):
			t.Fatal("the change injected through the source never reached the waiter")
		}
		stop()
		// A second stop is what a deferred stop and an explicit one add up to.
		stop()
		restore()
	}
	waitForGoroutinesAtMost(t, baseline)
}

// A caller that ends its context stops watching too, whether or not it also calls
// the stop: a watcher has to end when the context it was given ends, or a caller
// that only cancels leaves a goroutine that nothing can reach.
func TestWatchNetworkChangesEndsWithItsContext(t *testing.T) {
	baseline := goroutineBaseline()
	source, _ := fakeNetworkChangeSource()
	defer installNetworkChangeSource(t, source)()

	ctx, cancel := context.WithCancel(context.Background())
	_, _, stop := WatchNetworkChanges(ctx)
	defer stop()
	cancel()
	waitForGoroutinesAtMost(t, baseline)
}

// A source that has given up - a netlink socket taken away, an invalid descriptor -
// closes its channel, and a closed channel reads as ready forever. The watcher must
// not pass that on as a change: a caller selecting over the channel would spin, and
// the program would ask the portal whether it is online as fast as the processor
// allows.
func TestWatchNetworkChangesStaysQuietWhenTheSourceGivesUp(t *testing.T) {
	givenUp := make(chan struct{})
	close(givenUp)
	defer installNetworkChangeSource(t, func(context.Context) (<-chan struct{}, <-chan struct{}, func()) {
		return givenUp, givenUp, func() {}
	})()

	changes, ticks, stop := WatchNetworkChanges(context.Background())
	defer stop()

	select {
	case <-changes:
		t.Fatal("a source that closed its channel was reported as a network change")
	case <-ticks:
		t.Fatal("a source that closed its channel was reported as a wake-up")
	case <-time.After(100 * time.Millisecond):
	}
}

// The systems with no notification of their own are given the periodic source, and
// this is that source on the system running the test: it reports the passage of
// time, it is stopped promptly, and it leaves nothing behind.
func TestPeriodicNetworkChangesReportsThePassageOfTime(t *testing.T) {
	baseline := goroutineBaseline()
	changes, ticks, stop := periodicNetworkChanges(5 * time.Millisecond)(context.Background())
	if changes != nil {
		t.Fatal("the periodic source handed back a change channel: it has nothing to report that is a change")
	}

	select {
	case <-ticks:
	case <-time.After(5 * time.Second):
		t.Fatal("the periodic source reported nothing in 5s at a 5ms period")
	}

	stop()
	waitForGoroutinesAtMost(t, baseline)
}

// The two kinds are kept apart all the way out to the caller: a platform with no
// notification of its own must never look like one that saw a change, or the wait
// the check loop published is not the wait it keeps.
func TestAPeriodicSourceIsNotReportedAsAChange(t *testing.T) {
	defer installNetworkChangeSource(t, periodicNetworkChanges(5*time.Millisecond))()

	changes, ticks, stop := WatchNetworkChanges(context.Background())
	defer stop()

	gotTick := false
	deadline := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(deadline) {
		select {
		case <-changes:
			t.Fatal("the periodic source was reported as a change of the network")
		case <-ticks:
			gotTick = true
		case <-time.After(10 * time.Millisecond):
		}
	}
	if !gotTick {
		t.Fatal("the periodic source's wake-ups never reached the caller at 5ms, so nothing was reported at all")
	}
}

// A wake-up waiting to be picked up does not swallow a change that arrives behind
// it: the two have a channel each, which is the whole reason this contract has two.
func TestAChangeIsNotLostBehindAPendingWakeUp(t *testing.T) {
	source, pushChange, pushTick := fakeNetworkSourceWithTicks()
	defer installNetworkChangeSource(t, source)()

	changes, ticks, stop := WatchNetworkChanges(context.Background())
	defer stop()

	// The wake-up goes first and is not read, so its channel is full when the change
	// arrives.
	pushTick()
	time.Sleep(20 * time.Millisecond)
	pushChange()

	select {
	case <-changes:
	case <-time.After(5 * time.Second):
		t.Fatal("the change was lost behind a wake-up that was already waiting")
	}
	select {
	case <-ticks:
	case <-time.After(5 * time.Second):
		t.Fatal("the wake-up never reached the caller")
	}
}
