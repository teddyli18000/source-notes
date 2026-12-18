package platform

import (
	"context"
	"sync"
	"time"
)

// networkChangePeriod is how often a system with no notification of its own is
// asked whether the network changed, and how often a system whose notification
// turned out to be unavailable at run time is asked the same thing.
//
// What it costs is one wake-up per period and, per wake-up, whatever cheap
// question the caller asks before it decides to do nothing. The caller is asking
// whether this machine is still online, and on a link that is up that question is
// an HTTP round trip on a connection that already exists - not a login, and not
// the full check the program used to run on a fixed interval. The period is
// longer than the interval the program would otherwise use for exactly that
// reason: a fallback that fires as often as the thing it replaces has replaced
// nothing.
const networkChangePeriod = 30 * time.Second

// networkChangeSource is one system's notification of a network change. Two channels,
// because the two things a subscription can say are not the same news: changes carries
// one value per real change, ticks the periodic fallback's wake-ups, which say only that
// a period passed and nothing was seen - a caller that took the second for the first
// would ask the portal on a timer it never chose. Either may be nil. The subscription
// must end when the context does even if stop is never called, and stop returns once the
// source has stopped. A source that cannot subscribe at all logs that and hands back a
// periodic source: there is nothing a caller could do with the error.
type networkChangeSource func(ctx context.Context) (changes <-chan struct{}, ticks <-chan struct{}, stop func())

// networkChangeHook is the source WatchNetworkChanges subscribes to. Each system
// provides its own, and it is a variable so that a test can put a source of its
// own in its place: the real notification arrives when an interface goes down or
// an address is handed out, which no test can arrange, and the part that has to
// be right - a reported change reaches the waiter, a stopped watcher leaves no
// goroutine - is the part between this variable and the caller's channel, not the
// system call below it.
//
// The mutex is for the tests that replace it. They run one after another in one
// process, but a watcher started by an earlier test can still be reading this
// variable when the next test writes it, and that is a data race the detector
// would report and a reader would have to explain away.
var (
	networkChangeHookMu sync.Mutex
	networkChangeHook   networkChangeSource = openNetworkChanges
)

// currentNetworkChangeSource reads the hook under the lock that guards it.
func currentNetworkChangeSource() networkChangeSource {
	networkChangeHookMu.Lock()
	defer networkChangeHookMu.Unlock()
	return networkChangeHook
}

// WatchNetworkChanges reports changes of this machine's network - an interface up or
// down, an address added or removed, a route replaced - and is what the program waits on
// instead of polling: off the campus network nothing changes for hours. The first channel
// carries one value per real change, the second the periodic fallback's wake-ups, which
// are not changes (see the check loop in internal/service). Neither channel is closed,
// since a closed one reads as ready forever, and each has its own channel so a change is
// never lost behind a wake-up. The third result stops watching, returns after the
// goroutine has exited, and is safe to call more than once.
func WatchNetworkChanges(ctx context.Context) (changes <-chan struct{}, ticks <-chan struct{}, stop func()) {
	// The caller's context, with this watcher's own cancellation on top of it: the
	// stop below has to end the source's subscription as well as this goroutine,
	// and a caller that only ends its context would otherwise leave the source
	// waiting for a change that nobody is left to hear.
	inner, cancel := context.WithCancel(ctx)
	inChanges, inTicks, stopSource := currentNetworkChangeSource()(inner)
	outChanges := make(chan struct{}, 1)
	outTicks := make(chan struct{}, 1)
	done := make(chan struct{})
	var once sync.Once
	stop = func() {
		once.Do(func() {
			cancel()
			if stopSource != nil {
				stopSource()
			}
			<-done
		})
	}
	// A nil channel is a case that never fires, which is what a source with nothing to
	// say on one of the two hands back.
	relay := func(in <-chan struct{}, out chan<- struct{}) {
		select {
		case out <- struct{}{}:
		default:
			// One value of this kind is already waiting to be picked up, and two are
			// not two pieces of news.
		}
	}
	go func() {
		defer close(done)
		for {
			select {
			case <-inner.Done():
				return
			case _, ok := <-inChanges:
				if !ok {
					// The source gave up - a routing socket that can no longer be read is
					// the case - and that channel has to leave the select: a closed one
					// reads as ready forever. With both gone there is nothing left to wait
					// for but the caller ending it.
					inChanges = nil
					if inTicks == nil {
						<-inner.Done()
						return
					}
					continue
				}
				relay(inChanges, outChanges)
			case _, ok := <-inTicks:
				if !ok {
					inTicks = nil
					if inChanges == nil {
						<-inner.Done()
						return
					}
					continue
				}
				relay(inTicks, outTicks)
			}
		}
	}()
	return outChanges, outTicks, stop
}

// periodicNetworkChanges reports the passage of a period, on the tick channel and
// never on the change channel. It is for the systems with no notification to
// subscribe to, and for the ones whose subscription turned out not to be available
// while the program was running.
//
// What it may not do is pretend that something changed. A wake-up that says "a
// change happened" makes the caller run a round it had not scheduled, and the wait
// it published becomes a lie: a machine with no notification of its own would be
// looked at every period instead of every offCampusCheckSeconds, which is the fixed
// interval this release exists to get rid of, only shorter. What a tick is worth is
// the caller's to decide; what this source contributes is that the program is still
// watching, and is told about a period it would otherwise sleep through.
func periodicNetworkChanges(every time.Duration) networkChangeSource {
	if every <= 0 {
		every = networkChangePeriod
	}
	return func(ctx context.Context) (<-chan struct{}, <-chan struct{}, func()) {
		ticks := make(chan struct{}, 1)
		quit := make(chan struct{})
		done := make(chan struct{})
		go func() {
			defer close(done)
			defer close(ticks)
			ticker := time.NewTicker(every)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-quit:
					return
				case <-ticker.C:
					select {
					case ticks <- struct{}{}:
					default:
					}
				}
			}
		}()
		var once sync.Once
		return nil, ticks, func() {
			once.Do(func() { close(quit) })
			<-done
		}
	}
}
