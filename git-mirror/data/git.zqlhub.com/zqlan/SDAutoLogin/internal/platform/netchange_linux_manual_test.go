//go:build linux

package platform

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"
)

// optInEnv is what the test below waits for. It changes this machine's network,
// so it is not something a gate run may do: the packages tested beside this one
// listen on loopback, and taking loopback down under them is a failure that would
// be reported against them.
const optInEnv = "SDAUTOLOGIN_NETWORK_TEST"

// TestNetlinkReportsRealInterfaceChanges asks the question the injected test
// cannot: does the kernel's own notification actually arrive? The injected test
// proves what the program does with a change; this one proves that the
// subscription is one the kernel delivers to, on a real interface.
//
// It is opt-in and it wants a network namespace of its own, where the loopback
// interface starts down and an unprivileged user may still move it:
//
//	SDAUTOLOGIN_NETWORK_TEST=1 unshare -Urn \
//	   go test -run TestNetlinkReportsRealInterfaceChanges -v ./internal/platform/
//
// Three changes, three notifications: up is an interface appearing, down is one
// going away, and either way the address on it comes and goes with it, which is
// the other half of what this subscribes to.
func TestNetlinkReportsRealInterfaceChanges(t *testing.T) {
	if os.Getenv(optInEnv) == "" {
		t.Skipf("%s is not set: this test changes the machine's network, see its comment for how to give it one", optInEnv)
	}
	events, _, stop := openNetworkChanges(context.Background())
	defer stop()
	for _, step := range []struct{ arg, what string }{
		{"up", "an interface coming up"},
		{"down", "an interface going down"},
		{"up", "an interface coming back"},
	} {
		out, err := exec.Command("ip", "link", "set", "dev", "lo", step.arg).CombinedOutput()
		if err != nil {
			t.Fatalf("ip link set lo %s: %v: %s", step.arg, err, out)
		}
		select {
		case <-events:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s was not reported to the subscription in 5s", step.what)
		}
	}
}
