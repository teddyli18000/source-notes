//go:build linux || darwin

package platform

import (
	"os"
	"syscall"
	"testing"
)

// socketPeerUID is the answer the single instance socket is guarded by, so it has
// to be shown to read something rather than to fail quietly: a function that
// always answered false would refuse every peer and pass any test that only
// checks refusals.
//
// A socket pair is connected the moment it exists, and both ends belong to this
// process, so the peer's uid is this process's uid. It is a connected unix socket,
// which is the shape the caller has.
func TestSocketPeerUIDNamesThisProcessAtTheOtherEnd(t *testing.T) {
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Skipf("this machine will not make a unix socket pair: %v", err)
	}
	defer syscall.Close(fds[0])
	defer syscall.Close(fds[1])

	uid, ok := socketPeerUID(uintptr(fds[0]))
	if !ok {
		t.Fatalf("the kernel would not name the user at the other end of a socket this process made; " +
			"the check would refuse every copy of itself")
	}
	if want := uint32(os.Getuid()); uid != want {
		t.Errorf("peer uid = %d, want %d (this process owns both ends)", uid, want)
	}
}
