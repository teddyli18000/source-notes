//go:build (linux && !386) || darwin

package platform

import (
	"encoding/binary"
	"syscall"
	"unsafe"
)

// socketPeerUID asks the kernel for the uid of the process at the other end of a
// connected unix socket, the one answer about a peer that it cannot make up. The
// two systems write the uid second either way - Linux struct ucred {pid_t pid;
// uid_t uid; gid_t gid;}, macOS struct xucred {u_int version; uid_t cr_uid;
// short cr_ngroups; gid_t cr_groups[16]} - so it is read at offset 4 in both.
//
// This is the one-syscall form, getsockopt(2) with its own syscall number. The
// 32-bit x86 kernel has no such number - it reaches every socket call through
// socketcall(2) instead - so that architecture has its own file, and one call
// cannot be written for both.
func socketPeerUID(fd uintptr) (uint32, bool) {
	level, option := peerCredLevelOption()
	buf := make([]byte, 128)
	size := uint32(len(buf))
	_, _, errno := syscall.Syscall6(syscall.SYS_GETSOCKOPT, fd, level, option,
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0)
	if errno != 0 || size < 8 {
		return 0, false
	}
	return binary.NativeEndian.Uint32(buf[4:8]), true
}
