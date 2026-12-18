//go:build darwin || freebsd || netbsd || openbsd || dragonfly

package term

import (
	"runtime"
	"syscall"
	"unsafe"
)

// termios is one terminal's settings as the kernel holds them, and it is
// syscall's struct under another name for the reason the Linux file gives: the
// layout of the kernel's struct is what an ioctl reads and writes, so it is not a
// thing to retype.
type termios syscall.Termios

// echoFlag is the bit of the local flags that makes the terminal print what is
// typed into it. Untyped, because Lflag is a uint64 on this family and a uint32 on
// Linux.
const echoFlag = syscall.ECHO

// readTermios asks the kernel for the settings of the terminal behind fd.
//
// This family names the request TIOCGETA rather than TCGETS, and the number is not
// interchangeable between the two: it carries the size of this platform's struct
// termios in its encoding, which is why it is taken from syscall instead of being
// written out. A descriptor that is not a terminal answers ENOTTY, the same as on
// Linux.
func readTermios(fd uintptr) (termios, error) {
	var t termios
	if err := ioctlTermios(fd, syscall.TIOCGETA, &t); err != nil {
		return termios{}, err
	}
	return t, nil
}

// writeTermios makes the kernel enforce t on the terminal behind fd, TIOCSETA.
// The caller still reads the settings back afterwards; a nil error is the request
// being accepted, not the terminal having changed.
func writeTermios(fd uintptr, t termios) error {
	return ioctlTermios(fd, syscall.TIOCSETA, &t)
}

// ioctlTermios is the single syscall above. The pointer travels as a uintptr
// because that is what syscall.Syscall6 takes, and the struct is kept alive past
// the call since the conversion is the last use of it. The errno is returned
// unmapped for the caller to tell ENOTTY from a refusal.
func ioctlTermios(fd, request uintptr, t *termios) error {
	_, _, errno := syscall.Syscall6(syscall.SYS_IOCTL, fd, request, uintptr(unsafe.Pointer(t)), 0, 0, 0)
	runtime.KeepAlive(t)
	if errno != 0 {
		return errno
	}
	return nil
}
