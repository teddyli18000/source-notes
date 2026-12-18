//go:build linux

package term

import (
	"runtime"
	"syscall"
	"unsafe"
)

// termios is one terminal's settings as the kernel holds them: the input, output,
// control and local flags, the line discipline, and the control characters. It is
// syscall's own struct under another name rather than a copy of the fields, so its
// layout is the kernel's by construction - a hand-written struct whose padding
// drifted would be read as flags that are not there and written back as settings
// nobody asked for.
type termios syscall.Termios

// echoFlag is the bit of the local flags that makes the terminal print what is
// typed into it. It is deliberately left untyped: the field it is masked against
// is a uint32 here and a uint64 on the BSD family, and the name has to fit both.
const echoFlag = syscall.ECHO

// readTermios asks the kernel for the settings of the terminal behind fd.
//
// The question goes to the terminal itself, TCGETS on its own descriptor. No
// program in between can answer it, and the answer is the state the kernel is
// enforcing rather than a helper's report of it. A descriptor that is not a
// terminal answers ENOTTY, which is how a caller tells "there is no echo here to
// turn off" from "the terminal was here and refused".
func readTermios(fd uintptr) (termios, error) {
	var t termios
	if err := ioctlTermios(fd, syscall.TCGETS, &t); err != nil {
		return termios{}, err
	}
	return t, nil
}

// writeTermios makes the kernel enforce t on the terminal behind fd, TCSETS.
//
// A request the kernel accepted is not the same as a terminal that changed: the
// caller is expected to read the settings back rather than to take this error
// being nil as the answer.
func writeTermios(fd uintptr, t termios) error {
	return ioctlTermios(fd, syscall.TCSETS, &t)
}

// ioctlTermios is the one syscall the two functions above reduce to. Both requests
// take a pointer to the struct and the ioctl ABI carries it in a word, so a
// uintptr is the only way through syscall.Syscall6; the struct is kept alive past
// the call because nothing after the conversion refers to it any more. The errno
// is returned unmapped - ENOTTY means one thing to the caller and the rest mean
// another.
func ioctlTermios(fd, request uintptr, t *termios) error {
	_, _, errno := syscall.Syscall6(syscall.SYS_IOCTL, fd, request, uintptr(unsafe.Pointer(t)), 0, 0, 0)
	runtime.KeepAlive(t)
	if errno != 0 {
		return errno
	}
	return nil
}
