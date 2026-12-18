//go:build linux

package platform

import (
	"context"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"syscall"

	"sdautologin/internal/logging"
)

// The netlink multicast groups this subscribes to, from linux/rtnetlink.h. The
// syscall package has the message types these groups deliver but not the groups
// themselves.
const (
	rtmgrpLink      uint32 = 0x0001 // interfaces: up, down, added, removed
	rtmgrpIPv4Addrs uint32 = 0x0010 // IPv4 addresses: added, removed
	rtmgrpIPv6Addrs uint32 = 0x0100 // the same, IPv6
)

// netlinkReadBuffer is the buffer one read of the notification socket uses. A
// read that returns a truncated datagram is fine - what matters is that something
// arrived - and the size is what keeps ENOBUFS rare: it is above the largest
// netlink datagram the kernel builds for these groups in practice.
const netlinkReadBuffer = 1 << 16

// wakesWithNothing counts the reads of the notification socket's goroutine that ended
// with no datagram and left the subscription running: a wake-up that found nothing to
// report.
//
// The count is of every shape that end comes in, and the shape depends on how the
// socket is read: through the os.File below it is a read of zero bytes, and through a
// plain syscall.Read - which is how this file read the socket until it learned to
// block in the poller - a receive timeout comes back as -1 with EAGAIN. A predicate
// written against zero counts the first and misses the second, so the test is on the
// count being at most zero; whatever the number, the fact it records is one fact,
// which is that something other than a datagram ended the wait.
//
// The blocking read below cannot produce one - that is the design, and it is why a
// machine that sits on a router for weeks costs this program nothing while the
// network is still - so in a working program this stays at zero for the life of the
// process. It is here because "the read is parked and nothing wakes it" is a claim
// about cost that a test otherwise has to make indirectly, by weighing this
// process's processor time against a loaded machine's own background; a count of the
// thing itself is neither noisy nor hostage to what else the host is doing. Whatever
// a wake-up is called - a receive timeout, a deadline, a timer beside the read - a
// timer that wakes this read is counted here.
var wakesWithNothing atomic.Int64

// openNetworkChanges subscribes to Linux's own report of a network change: this network
// namespace's netlink routing socket, opened with syscall and read through an os.File, so
// a CGO_ENABLED=0 build (every release) gets the same notifications. The read blocks, and
// that is the point: a program on a router for weeks must cost it nothing while the
// network is still - a 100ms receive timeout cost ten wake-ups a second (3.6 CPU-seconds
// an hour, measured) and bought only a faster stop. Blocking is safe because the os.File
// read waits in the runtime's poller, so Close wakes it and internal/poll holds the
// descriptor until the read returns; no netlink at all means the periodic source.
func openNetworkChanges(ctx context.Context) (<-chan struct{}, <-chan struct{}, func()) {
	fd, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, syscall.NETLINK_ROUTE)
	if err != nil {
		logging.Log.Debug("network change notification unavailable, checking the portal periodically instead: netlink socket: %v", err)
		return periodicNetworkChanges(networkChangePeriod)(ctx)
	}
	// The groups are the ones that can mean this machine left the network it was on
	// or joined another: an interface changing state, and an address appearing or
	// disappearing. Routes are deliberately not subscribed to here - a route on its
	// own is not a network the program could log in over, since the address it would
	// log in from has not changed - and a change that arrives on this socket carries
	// the addresses with it anyway.
	groups := rtmgrpLink | rtmgrpIPv4Addrs | rtmgrpIPv6Addrs
	if err := syscall.Bind(fd, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK, Groups: groups}); err != nil {
		_ = syscall.Close(fd)
		logging.Log.Debug("network change notification unavailable, checking the portal periodically instead: netlink bind: %v", err)
		return periodicNetworkChanges(networkChangePeriod)(ctx)
	}
	// Non-blocking, so that the runtime waits for the socket rather than a thread
	// blocking in read(2), and wrapped in a file so that the wait is a goroutine the
	// poller can wake. os.NewFile reads the descriptor's own flags and hands it to
	// the poller only when it finds O_NONBLOCK set, which is why this call comes
	// first.
	if err := syscall.SetNonblock(fd, true); err != nil {
		_ = syscall.Close(fd)
		logging.Log.Debug("network change notification unavailable, checking the portal periodically instead: netlink non-blocking mode: %v", err)
		return periodicNetworkChanges(networkChangePeriod)(ctx)
	}
	// A file for the descriptor that is already open: this cannot fail for a
	// descriptor above zero, and if it somehow did, the periodic source would be
	// what takes the subscription's place, exactly as above.
	socket := os.NewFile(uintptr(fd), "netlink-route")
	if socket == nil {
		_ = syscall.Close(fd)
		logging.Log.Debug("network change notification unavailable, checking the portal periodically instead: netlink descriptor")
		return periodicNetworkChanges(networkChangePeriod)(ctx)
	}
	events := make(chan struct{}, 1)
	done := make(chan struct{})
	// The read no longer comes back on its own, so ending the context has to end it:
	// a caller that gives up on watching without calling the stop below must not
	// leave this goroutine parked in a read forever. Closing the file is what wakes
	// it, here and in the stop.
	stopOnContext := context.AfterFunc(ctx, func() { _ = socket.Close() })
	go func() {
		defer close(done)
		defer close(events)
		// Closed here as well, so a read that ends for a reason of the socket's own -
		// the family torn out from under the process - leaves no descriptor behind. A
		// second close of a pollable file reports an error rather than misbehaving, so
		// the two callers can both close it.
		defer func() { _ = socket.Close() }()
		report := func() {
			select {
			case events <- struct{}{}:
			default:
			}
		}
		buf := make([]byte, netlinkReadBuffer)
		for {
			// This returns when a datagram arrives, and, when none does, only when the
			// file is closed out from under it. The wait itself is the runtime's: the
			// goroutine is parked in the poller, so an idle subscription costs no
			// wake-up, no timer and no processor time. A read interrupted by a signal
			// is retried inside os.File, so EINTR is not a case here.
			n, err := socket.Read(buf)
			if n <= 0 && !errors.Is(err, os.ErrClosed) && !errors.Is(err, syscall.ENOBUFS) {
				// Nothing arrived and the subscription is still running, which the
				// blocking read above has no way to produce: something else ended this
				// wait, and there was nothing to report when it did.
				//
				// The test is on the count being at most zero rather than on its being
				// zero, because what is counted is the fact and not one call's spelling of
				// it: this read reports a wait it did not fill as zero bytes, and a plain
				// syscall read whose receive timeout expired reports -1, which is how this
				// file read the socket before it learned to block in the poller. Both are
				// one wake-up that found nothing, and a predicate written against zero
				// scored the older shape as nothing at all. ENOBUFS is the one empty read
				// that is not this - the kernel dropped messages, so changes happened - and
				// a closed file is the ordinary way out.
				wakesWithNothing.Add(1)
			}
			switch {
			case err == nil && n > 0:
				// A datagram from one of the groups. The message itself says which
				// interface and which address, and none of that changes what the
				// caller does next: ask the portal whether it can still be reached.
				report()
			case err == nil:
				// A read that returned nothing: nothing to report.
			case errors.Is(err, os.ErrClosed):
				// The file was closed by the stop, or by the context: the ordinary way
				// out, and not a fault to report.
				return
			case errors.Is(err, syscall.ENOBUFS):
				// The kernel dropped messages because this socket's receive buffer was
				// full, so changes happened and were not read. That is one more change
				// than the caller expected, not one fewer.
				report()
			default:
				// Anything else is this descriptor being finished - a socket family
				// torn down under the process, an invalid descriptor - and there is no
				// recovering a netlink subscription in place. Closing the events
				// channel tells the watcher above that the notifications have stopped;
				// the caller's own timer, if it keeps one, is what remains.
				logging.Log.Debug("network change notification stopped: netlink read: %v", err)
				return
			}
		}
	}()
	var once sync.Once
	// This source has only changes to report: the tick channel is nil.
	return events, nil, func() {
		once.Do(func() {
			// The close is the wake-up: the read is parked in the poller and has no
			// deadline of its own to fall out of. The goroutine is then waited for, so
			// that a caller which stops on its way out and counts goroutines sees them
			// gone, and a second stop finds this done rather than closing again.
			stopOnContext()
			_ = socket.Close()
		})
		<-done
	}
}
