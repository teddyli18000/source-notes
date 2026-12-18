//go:build !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly

package term

import "errors"

// termios here is a shape rather than the kernel's. The platforms that reach this
// file - Windows, plan9, js, wasip1, aix, solaris, illumos - either have no termios
// of the kind the other two files share or reach it through a library this program
// does not carry, and inventing a layout for them would be a claim that this program
// can read their terminals when it cannot. Lflag exists so the code that hides the
// answer compiles unchanged against this file; no value of this type ever reaches a
// terminal, because readTermios below never returns one. Windows is here for that
// reason too: its console mode is set where the prompt is, in cmd/SDAutoLogin, and
// this package only has to compile there.
type termios struct {
	Lflag uint32
}

// echoFlag is the bit EchoOff clears where a real termios exists. Zero is the honest
// value on these platforms: nothing here can clear an echo bit, so there is no bit to
// name, and the mask EchoOff applies changes nothing.
const echoFlag = 0

// errNoTermios is what both functions below answer with, on every call.
var errNoTermios = errors.New("no termios on this platform")

// readTermios always fails. A terminal this program does not know how to read is one
// it does not claim to be able to hide, so EchoOff answers ok == false and
// promptPassword warns that the password will be visible instead of pretending
// otherwise.
func readTermios(uintptr) (termios, error) { return termios{}, errNoTermios }

// writeTermios always fails, for the same reason: there are no settings of this
// platform's to hand back to it.
func writeTermios(uintptr, termios) error { return errNoTermios }
