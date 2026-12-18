//go:build linux && 386

package platform

import (
	"encoding/binary"
	"syscall"
	"unsafe"
)

// socketPeerUID asks the kernel for the uid of the process at the other end of a
// connected unix socket: the same question the other architectures ask with
// getsockopt(2) of their own, which 32-bit x86 does not have.
//
// There, every socket call is one entry point, socketcall(2), with the number of
// the call it stands for and a pointer to the arguments. The numbers are the
// kernel's own - getsockopt is 15 among them - and they are unrelated to the
// syscall numbers of the other architectures, so they are written out rather than
// borrowed from a constant that exists only elsewhere. The argument words are
// uintptr because that is the width the kernel reads in this form: 32 bits.
//
// Getting this wrong is not quiet: a call the kernel does not recognise answers
// ENOSYS, and this returns false, which the caller treats as a peer it cannot
// name and refuses. That is why the build is checked per architecture: the
// release carries a 386 program, and a file that only compiles on the machine
// doing the building would ship it broken.
func socketPeerUID(fd uintptr) (uint32, bool) {
	level, option := peerCredLevelOption()
	buf := make([]byte, 128)
	size := uint32(len(buf))
	args := [5]uintptr{fd, level, option, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size))}
	const getsockopt = 15
	_, _, errno := syscall.Syscall(syscall.SYS_SOCKETCALL, getsockopt, uintptr(unsafe.Pointer(&args[0])), 0)
	if errno != 0 || size < 8 {
		return 0, false
	}
	return binary.NativeEndian.Uint32(buf[4:8]), true
}
