//go:build !linux && !windows && !darwin

package platform

import "context"

// openNetworkChanges is the whole story on a system this package has no
// notification for: the periodic wake-up, and this comment saying why.
//
// The systems left here are the BSDs, and a routing socket could be opened on them
// the way it is on macOS - PF_ROUTE is the same on FreeBSD, and freebsd/amd64 is
// compiled by this repository's gate. What is missing is not the socket but a
// system anyone has run the result on: this program publishes Windows and Linux
// builds only, so a subscription written here would be code that no test, no gate
// step and no user has ever executed, in a package that has to keep compiling for a
// system it does not ship on. A periodic wake-up is worse at its job and certain to
// work, which is the better of the two for a system nobody runs.
//
// The cost, spelled out because it is a real one: a machine with no notification is
// looked at once per networkChangePeriod for as long as it is away from the campus
// network, where a system with one is looked at when something happens. That is
// still an improvement on the fixed interval this release replaces - the period is
// longer, and each wake-up asks only whether the portal is reachable before it
// decides to do nothing.
func openNetworkChanges(ctx context.Context) (<-chan struct{}, <-chan struct{}, func()) {
	return periodicNetworkChanges(networkChangePeriod)(ctx)
}
