//go:build windows

package platform

import (
	"context"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"

	"sdautologin/internal/logging"
)

// afUnspec asks for changes of every address family. The two notifications this
// subscribes to are per family, and the program has no reason to hear about one
// family and not the other: what it asks the portal is whether it can reach it,
// which does not care whether the address doing it is IPv4 or IPv6.
const afUnspec uint16 = 0

// openNetworkChanges subscribes to Windows' own report of a network change: the
// two notifications iphlpapi offers, one for an interface changing state and one
// for a unicast address being added or removed. Both are needed - a cable being
// plugged in is the first, a lease being renewed with a new address is the second,
// and the program wants to be woken for either.
//
// The callback is called on a system thread, so it does nothing but record the
// change: sending on a full channel or, worse, asking the network anything from
// there would hold up the thread the kernel is waiting on. Cancelling the
// subscription waits for the callbacks already running, which is what makes the
// stop below safe.
func openNetworkChanges(ctx context.Context) (<-chan struct{}, <-chan struct{}, func()) {
	events := make(chan struct{}, 1)
	// The arguments say which interface or which address changed. None of that
	// changes what the caller does next, so the callback records that something
	// happened and nothing else.
	callback := windows.NewCallback(func(_, _, _ uintptr) uintptr {
		select {
		case events <- struct{}{}:
		default:
		}
		return 0
	})
	subscriptions := []struct {
		what string
		call func(uint16, uintptr, unsafe.Pointer, bool, *windows.Handle) error
	}{
		{"interface change", windows.NotifyIpInterfaceChange},
		{"address change", windows.NotifyUnicastIpAddressChange},
	}
	// The callback the runtime compiles for this call is never freed: the runtime
	// keeps every one it makes alive for the life of the process. That is one more
	// reason the subscription is opened once and kept, rather than opened and
	// cancelled around each question the program asks.
	var handles []windows.Handle
	for _, subscription := range subscriptions {
		var handle windows.Handle
		// initialNotification is false: the state now is not a change, and the
		// caller has just looked at the portal for itself.
		if err := subscription.call(afUnspec, callback, nil, false, &handle); err != nil {
			logging.Log.Debug("network change notification: %s unavailable: %v", subscription.what, err)
			continue
		}
		handles = append(handles, handle)
	}
	if len(handles) == 0 {
		logging.Log.Debug("network change notification unavailable, checking the portal periodically instead")
		return periodicNetworkChanges(networkChangePeriod)(ctx)
	}
	var cancelOnce sync.Once
	unsubscribe := func() {
		cancelOnce.Do(func() {
			for _, handle := range handles {
				if err := windows.CancelMibChangeNotify2(handle); err != nil {
					logging.Log.Debug("network change notification: cancelling a subscription: %v", err)
				}
			}
		})
	}
	// One goroutine, so that the subscriptions also end when the context does and
	// nobody calls the stop. It ends through the same cancel the stop uses.
	quit := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-ctx.Done():
		case <-quit:
		}
		unsubscribe()
	}()
	var once sync.Once
	// This source has only changes to report: the tick channel is nil.
	return events, nil, func() {
		once.Do(func() { close(quit) })
		<-done
	}
}
