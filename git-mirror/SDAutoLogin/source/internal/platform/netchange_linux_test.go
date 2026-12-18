//go:build linux

package platform

import (
	"bytes"
	"context"
	"errors"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// stopWithin is how long a stop may take. A read that is blocked in the runtime's
// poller is woken by closing the file, so the answer is the delay of one wake-up
// rather than the remainder of a receive timeout: measured in the tens of
// microseconds, and given a hundred times that here.
const stopWithin = 100 * time.Millisecond

// The subscription this system really uses, opened on a socket the kernel provides.
//
// What a change does to the waiter is the injected test's question; this one is
// whether the socket can be opened, whether stopping it returns, and whether the
// goroutine that reads it is gone afterwards. A stop that had to wait for a read
// that never comes back would hang a program on its way out - and this read has no
// deadline to fall out of, so the wake-up a stop performs is the only thing that
// ends it, and how long it takes is worth an assertion of its own.
func TestLinuxNetworkChangesSubscribesAndStops(t *testing.T) {
	baseline := goroutineBaseline()
	events, ticks, stop := openNetworkChanges(context.Background())
	if events == nil {
		t.Fatal("the netlink source handed back no channel")
	}
	if ticks != nil {
		t.Errorf("the netlink source handed back a tick channel: a real subscription has nothing to report that is not a change")
	}
	stopped := make(chan struct{})
	start := time.Now()
	go func() {
		defer close(stopped)
		stop()
	}()
	select {
	case <-stopped:
		elapsed := time.Since(start)
		t.Logf("stop returned in %s", elapsed)
		if elapsed > stopWithin {
			t.Fatalf("stopping the netlink subscription took %s: the read is supposed to be woken by the close, within %s",
				elapsed, stopWithin)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stopping the netlink subscription did not return in 5s")
	}
	waitForGoroutinesAtMost(t, baseline)
}

// Ending the context ends the subscription, whether or not anyone calls the stop:
// the read is blocked, so it cannot notice a context by itself, and the file being
// closed for it is the only thing that ends it. A caller that gives up on watching
// is exactly the caller that would otherwise leave a goroutine parked forever.
func TestLinuxNetworkChangesEndsWithItsContext(t *testing.T) {
	baseline := goroutineBaseline()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events, _, stop := openNetworkChanges(ctx)
	if events == nil {
		t.Fatal("the netlink source handed back no channel")
	}
	cancel()
	waitForGoroutinesAtMost(t, baseline)
	stop()
}

// idleArmWindow is how long each of the measurement's two arms watches the process.
//
// The two arms are the same process under the same load, one with nothing
// subscribed and one with a subscription that has nothing to report, so the thirty
// seconds this test has always cost a gate run are now spent twice over rather than
// once: fifteen in each. They are not spent more cheaply than that because the
// quantity being judged is a difference between two arms, and the noise in that
// difference - the runtime's own work landing in the arms in unequal amounts - does
// not shrink with the window the way the cost a bad read accumulates does. A shorter
// arm measures the same noise against less signal.
const idleArmWindow = 15 * time.Second

// idleSlice is one piece of an arm. The arms are interleaved slice by slice rather
// than measured as two contiguous blocks, because the noise this test has to
// survive is not a constant that would cancel out: it is bursty. A scheduling stall
// or a garbage collection lasts a fraction of a second, so alternating slices puts
// the same bursts into both arms, while two long blocks would hand a whole burst to
// whichever arm it happened to fall in.
const idleSlice = 3 * time.Second

// What the subscribed arm may spend over the quiet one. The number comes from
// measurement on this machine rather than from rounding up a guess, and what is
// measured is not the cost of either arm but the difference between them: nineteen
// runs of an idle subscription - one alone, seven with the host carrying other work at
// load 9-18, eleven under artificial load - put that difference between -0.6ms and
// +4.8ms. Forcing the collector's share out of both arms before the watch starts took
// the systematic part of it down, from 1.8-4.3ms to 0.7-2.6ms in the matched runs.
// Twenty-five milliseconds is five times the widest of those and about a sixth of a
// percent of one core: it is a ceiling on cost that is not a wake-up - a goroutine of
// the source's own, a read that spins - and not the ceiling a wake-up has to pass,
// because a wake-up is counted rather than weighed (see below).
//
// The difference is the coarse instrument, and deliberately not the only one. The
// sharp one is the count of wake-ups that found nothing (wakesWithNothing): an idle
// subscription must score zero of them, whatever else the host is doing, and one is a
// failure. It is sharp because it counts the thing itself instead of its cost - a
// read a timer wakes costs whatever the timer's wake-up happens to cost on the
// machine it is running on, and the count does not care - while a difference of
// processor times has to be separated from that machine's background by arithmetic
// which gets harder exactly as the machine gets busier.
//
// It is sharp about shapes too, and it had to be taught that. What is counted is
// every ending of a read that produced no datagram, whatever number the read came back
// with, because that is the fact the assertion is about; how the socket spells it is
// the socket's business. The 100ms receive timeout this file used to have - the read
// this assertion exists for - came back from syscall.Read as minus one and an EAGAIN,
// not as a zero-length read, and a predicate written against zero scored that
// regression at nothing at all while the same regression on the os.File path scores a
// hundred and forty. Both are counted now. A wake-up once a second scores fifteen,
// which the ceiling above would not have caught - and could not: fifteen wake-ups in
// an arm are worth about two milliseconds, and two milliseconds is inside a busy
// machine's background.
//
// /proc/self/stat's tick count is reported rather than judged, because at this size it
// is not merely imprecise: its unit is a hundredth of a second, the truncation at each
// end of the subtraction leaves a difference of one when neither arm did anything,
// and it is accounted in scheduler samples rather than measured - in the run that put
// the 100ms read back, 27.7ms on the fine clock arrived as one tick against the quiet
// arm's two. It is carried into the failure message as corroboration, and the fine
// clock and the wake count are what decide.
const idleSubscriptionTimeAllowed = 25 * time.Millisecond

// armCost is one piece of an arm: how long the process was watched for, what it spent
// while it was watched, and how many times the subscription in it was woken with
// nothing to report. The watched time is carried so that the two arms can be read as
// totalling the same amount of observation - a slice that was starved of the processor
// for longer than it asked for would otherwise pay more of the runtime's background
// than its twin and be charged to the subscription - and so that a run which somehow
// did not is visible in the log rather than silent. The wake-ups are carried here
// rather than in a variable of their own so that they are judged by the same
// subtraction as everything else: the quiet arm has no subscription, so what is left
// over is the number of wake-ups the subscription caused.
type armCost struct {
	watched time.Duration
	ticks   int64
	clock   time.Duration
	wakes   int64
}

func (a armCost) plus(b armCost) armCost {
	return armCost{
		watched: a.watched + b.watched,
		ticks:   a.ticks + b.ticks,
		clock:   a.clock + b.clock,
		wakes:   a.wakes + b.wakes,
	}
}

func (a armCost) minus(b armCost) armCost {
	return armCost{
		watched: a.watched - b.watched,
		ticks:   a.ticks - b.ticks,
		clock:   a.clock - b.clock,
		wakes:   a.wakes - b.wakes,
	}
}

// processCost asks the process what it has spent so far.
func processCost(t *testing.T) armCost {
	t.Helper()
	ticks, err := processCPUTicks()
	if err != nil {
		t.Fatalf("processor time: %v", err)
	}
	clock, err := processCPUTime()
	if err != nil {
		t.Fatalf("processor time: %v", err)
	}
	return armCost{ticks: ticks, clock: clock}
}

// oneSlice is one piece of an arm: the process is asked what it spent, left alone
// for d with the subscription in the state the arm is about, and asked again.
//
// Opening and stopping happen outside the measured span, because what an arm is
// asked for is what a subscription costs while it sits there, not what it costs to
// put in place and take away. In the quiet arm there is no subscription at all.
func oneSlice(t *testing.T, d time.Duration, subscribe bool) (spent armCost, delivered bool) {
	t.Helper()
	var stop func()
	var events <-chan struct{}
	if subscribe {
		changes, ticks, s := openNetworkChanges(context.Background())
		if ticks != nil || changes == nil {
			t.Fatalf("the netlink source answered (%v, %v) mid-measurement, and it answered with a subscription a moment before",
				changes, ticks)
		}
		events, stop = changes, s
	}
	// Setting up the subscription leaves garbage behind - a read buffer, a file, a
	// goroutine's stack - and collecting it is the garbage collector's work, not the
	// subscription's. Forced here, in both arms, it is paid before the watch starts
	// instead of being charged to whichever arm the collector happened to run in.
	runtime.GC()
	before := processCost(t)
	wakesBefore := wakesWithNothing.Load()
	start := time.Now()
	time.Sleep(d)
	watched := time.Since(start)
	wakes := wakesWithNothing.Load() - wakesBefore
	// The change channel holds one value and nothing here reads it, so an entry in it
	// is the record that a change arrived while this slice was running.
	delivered = events != nil && len(events) > 0
	after := processCost(t)
	if stop != nil {
		stop()
	}
	spent = after.minus(before)
	spent.watched = watched
	spent.wakes = wakes
	return spent, delivered
}

// A subscription with nothing to report must cost nothing: no timer, no wake-up, no
// processor time. That is the reason this file reads the socket blocking instead of
// with a receive timeout, and it is a property a test can check, because the
// process can be asked what it spent.
//
// Nothing is read from the change channel while either arm runs - it is looked at for
// a length, to say whether a change was delivered, and never drained - because what a
// change costs is the caller's work on the other side, not the read.
//
// The quantity judged is the difference between the arms, not either arm alone. The
// process has costs of its own that have nothing to do with this file - the
// scheduler, the garbage collector, the race detector's bookkeeping - and they are
// not constants: on a host at load 13.8 thirty seconds of a subscription that was
// doing nothing measured 10.65ms against a ceiling of ten, while the same test run
// alone passed three times out of three. A ceiling on one arm's processor time
// cannot separate that background from a wake-up; the difference between two arms
// measured in the same process seconds apart on the same load cannot see the
// background at all, because both arms pay it.
//
// The instruments are /proc/self/stat's utime+stime - the whole process, coarse but
// the number the review asked for - the sum of the threads'
// /proc/self/task/<tid>/schedstat on-CPU nanoseconds, which is the same quantity
// without the clock-tick quantization, and wakesWithNothing, which is the same
// question asked as a count instead of as a cost. A goroutine parked in the poller
// shows up in none of them; a goroutine that wakes ten times a second to be told
// nothing happened shows up in all three.
func TestLinuxNetworkChangesCostsNothingWhileTheNetworkIsQuiet(t *testing.T) {
	// Thirty seconds, and the gate a change is checked with used to pay it twice over -
	// once through the linux/386 run of this package and once through the race
	// detector's - so a change to the check loop waited a minute to be told anything.
	// It is skipped there and run where its answer is wanted instead: "go run
	// ./tools/build test-long" - the gate CI and a release run - executes this test
	// without -short and fails when the measurement below is not in its output, so a
	// version of this function that no longer measures anything is a red gate rather
	// than a green one.
	//
	// The window is deliberately not shortened for the quiet gate. What is judged is a
	// difference between two arms, and a shorter arm measures the same noise against
	// less signal (see idleArmWindow): a fast run of it would be a slower way of
	// learning nothing.
	if testing.Short() {
		t.Skip("the measurement costs 30s, and the quiet gate is not the one a release waits for: go run ./tools/build test-long runs it")
	}

	// Whether this system has netlink at all is asked once, by a subscription that is
	// opened and stopped before any measuring starts: the arms open their own.
	events, ticks, stop := openNetworkChanges(context.Background())
	if ticks != nil {
		t.Skip("netlink is not available here, so what would be measured is the periodic source")
	}
	if events == nil {
		t.Fatal("the netlink source handed back no channel")
	}
	stop()

	pairs := int(idleArmWindow / idleSlice)
	var quiet, subscribed armCost
	changed := 0
	for pair := 0; pair < pairs; pair++ {
		quietly, _ := oneSlice(t, idleSlice, false)
		busy, delivered := oneSlice(t, idleSlice, true)
		if delivered {
			// A change arrived while this pair ran, so the subscription was woken to
			// deliver it - work it is supposed to do, and work that is not this program's.
			// The pair is still counted, because dropping it would be a way for a machine
			// with a busy network to make this measurement disappear; it is reported
			// instead, so that a difference that is larger than an idle subscription's is
			// not read as one.
			changed++
		}
		quiet = quiet.plus(quietly)
		subscribed = subscribed.plus(busy)
	}
	extra := subscribed.minus(quiet)
	t.Logf("%s watched in each of two arms (%d of %d pairs saw a change arrive): %d clock ticks and %s of processor time with nothing subscribed, %d ticks and %s with a subscription, a difference of %d ticks and %s, and %d wake-ups that found nothing",
		idleArmWindow, changed, pairs,
		quiet.ticks, quiet.clock, subscribed.ticks, subscribed.clock, extra.ticks, extra.clock, extra.wakes)
	if extra.wakes != 0 {
		t.Errorf("a subscription with nothing to report was woken to find nothing %d times in %s of watching: the read is supposed to be parked in the poller, woken by a change and by nothing else",
			extra.wakes, subscribed.watched)
	}
	if extra.clock > idleSubscriptionTimeAllowed {
		t.Errorf("a subscription with nothing to report spent %s more of processor time than the same process spent with no subscription over the same %s of watching (%d clock ticks more on the coarse clock): a read that is woken to find nothing has been put back",
			extra.clock, subscribed.watched, extra.ticks)
	}
}

// processCPUTicks is the utime+stime of every thread in this process, in clock
// ticks, as /proc/self/stat reports them.
//
// The fields are counted by hand after the command name, which is the one field
// that can contain a space and a closing parenthesis: everything up to and
// including the last ')' is skipped, and utime and stime are the 11th and 12th
// fields after it (fields 14 and 15 of stat).
func processCPUTicks() (int64, error) {
	raw, err := os.ReadFile("/proc/self/stat")
	if err != nil {
		return 0, err
	}
	end := bytes.LastIndexByte(raw, ')')
	if end < 0 || end+2 > len(raw) {
		return 0, errors.New("no command name in /proc/self/stat")
	}
	fields := strings.Fields(string(raw[end+2:]))
	var total int64
	for _, i := range []int{11, 12} {
		if i >= len(fields) {
			return 0, errors.New("too few fields in /proc/self/stat")
		}
		v, err := strconv.ParseInt(fields[i], 10, 64)
		if err != nil {
			return 0, err
		}
		total += v
	}
	return total, nil
}

// processCPUTime is the same quantity at the resolution the scheduler keeps it in:
// the sum of the threads' on-CPU nanoseconds from /proc/self/task/<tid>/schedstat.
// /proc/self/schedstat would name only the thread that reads it, and which of this
// process's threads does the waking is up to the scheduler, so every thread is
// summed and a thread that exited in the window is simply absent.
func processCPUTime() (time.Duration, error) {
	tasks, err := os.ReadDir("/proc/self/task")
	if err != nil {
		return 0, err
	}
	var total time.Duration
	for _, task := range tasks {
		raw, err := os.ReadFile("/proc/self/task/" + task.Name() + "/schedstat")
		if err != nil {
			// The thread exited between the readdir and the read: its time is gone
			// with it, and it is not this measurement's to account for.
			continue
		}
		fields := strings.Fields(string(raw))
		if len(fields) == 0 {
			continue
		}
		ns, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil {
			return 0, err
		}
		total += time.Duration(ns)
	}
	return total, nil
}
