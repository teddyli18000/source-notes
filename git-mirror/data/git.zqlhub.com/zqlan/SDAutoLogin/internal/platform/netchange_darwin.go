//go:build darwin

package platform

import (
	"context"
	"errors"
	"sync"
	"syscall"
	"time"

	"sdautologin/internal/logging"
)

// networkChangeReadTimeout is how long one read of the routing socket waits before
// it reports that nothing arrived, for the same reason as on Linux: a read another
// goroutine is parked in cannot be interrupted by closing the descriptor, so the
// read is given a deadline it comes back from, and that deadline is how a stop is
// noticed. It is short so that a stop is short.
//
// macOS routes very few messages to this socket - an interface changing state, an
// address being added or removed, a route being replaced - so the wake-ups the
// deadline costs are wake-ups on an idle socket, not a poll of the network.
const networkChangeReadTimeout = 200 * time.Millisecond

// routeMessageBuffer is the buffer one read of the routing socket uses. A raw
// route socket delivers one message per read, and a truncated one still names its
// type in the first bytes, so the size only has to be a plausible message.
const routeMessageBuffer = 8192

// routeMessageTypeOffset is where rtm_type sits in struct rt_msghdr: unsigned
// short rtm_msglen, then unsigned char rtm_version, then unsigned char rtm_type.
// The two bytes before it are read as one byte each, so this does not depend on
// the byte order of the processor.
const routeMessageTypeOffset = 3

// routeMessageIsChange reports whether a routing message is one this watcher
// should pass on: an address or an interface, which is the pair that can mean this
// machine left one network and joined another.
//
// The other types a route socket delivers are someone else's news - a redirect
// from a router, a destination that stopped answering, a route the kernel
// resolved - and none of them changes the address this machine would log in from.
func routeMessageIsChange(kind byte) bool {
	switch kind {
	case syscall.RTM_NEWADDR, syscall.RTM_DELADDR: // an address was added or removed
		return true
	case syscall.RTM_IFINFO: // an interface came up, went down, or was reconfigured
		return true
	case syscall.RTM_ADD, syscall.RTM_DELETE, syscall.RTM_CHANGE: // the route to somewhere changed
		return true
	}
	return false
}

// openNetworkChanges subscribes to macOS's own report of a network change: the
// routing socket, PF_ROUTE, whose messages carry every interface and address
// change the kernel announces. It is pure Go, opened through syscall, so a build
// with CGO_ENABLED=0 keeps it - which matters here more than on the other
// systems, since the tray on macOS is cgo-only and a program that needs it cannot
// be cross compiled at all.
//
// The routing socket is privileged: a program that is not root is refused the
// socket on current macOS. That refusal is not a fault in this program and not
// something a caller can fix, so it is answered the way each system's own refusal
// is: the periodic source takes its place and the program asks the portal once a
// period. The cost of that is in the comment on networkChangePeriod.
func openNetworkChanges(ctx context.Context) (<-chan struct{}, <-chan struct{}, func()) {
	fd, err := syscall.Socket(syscall.AF_ROUTE, syscall.SOCK_RAW, 0)
	if err != nil {
		logging.Log.Debug("network change notification unavailable, checking the portal periodically instead: routing socket: %v", err)
		return periodicNetworkChanges(networkChangePeriod)(ctx)
	}
	timeout := syscall.NsecToTimeval(networkChangeReadTimeout.Nanoseconds())
	if err := syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &timeout); err != nil {
		_ = syscall.Close(fd)
		logging.Log.Debug("network change notification unavailable, checking the portal periodically instead: routing socket receive timeout: %v", err)
		return periodicNetworkChanges(networkChangePeriod)(ctx)
	}
	events := make(chan struct{}, 1)
	quit := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer close(events)
		// Closed by the goroutine that reads it: see the timeout above for why the
		// stopping goroutine does not close a descriptor out from under a read.
		defer func() { _ = syscall.Close(fd) }()
		report := func() {
			select {
			case events <- struct{}{}:
			default:
			}
		}
		buf := make([]byte, routeMessageBuffer)
		for {
			select {
			case <-ctx.Done():
				return
			case <-quit:
				return
			default:
			}
			n, err := syscall.Read(fd, buf)
			switch {
			case err == nil && n > routeMessageTypeOffset:
				if routeMessageIsChange(buf[routeMessageTypeOffset]) {
					report()
				}
			case err == nil:
				// A read too short to carry a message type: nothing to report.
			case errors.Is(err, syscall.EINTR):
				// A signal arrived while waiting. The loop checks the context before
				// it reads again.
			case errors.Is(err, syscall.EAGAIN), errors.Is(err, syscall.EWOULDBLOCK):
				// The receive timeout: nothing was announced, which is the usual case.
			default:
				// The socket is finished - it cannot be re-opened in place, and a
				// retry here would be a loop of the same failure. Closing the events
				// channel tells the watcher above that the notifications have stopped.
				logging.Log.Debug("network change notification stopped: routing socket read: %v", err)
				return
			}
		}
	}()
	var once sync.Once
	// This source has only changes to report: the tick channel is nil.
	return events, nil, func() {
		once.Do(func() { close(quit) })
		<-done
	}
}
