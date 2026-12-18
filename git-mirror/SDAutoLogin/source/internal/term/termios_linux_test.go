//go:build linux

package term

import (
	"fmt"
	"os"
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

// This file drives echoOff against a terminal that really exists. A pty is made
// with the raw calls rather than with a library, because the point of the change it
// guards is that the terminal is reached by ioctl and not through a program: a test
// that started one would be testing the thing that was removed.

// ptyIoctl is the pointer-carrying ioctl the three below need: TIOCSPTLCK wants an
// int and TIOCGPTN an unsigned int, and neither is a termios.
func ptyIoctl(fd uintptr, request uintptr, arg unsafe.Pointer) error {
	_, _, errno := syscall.Syscall6(syscall.SYS_IOCTL, fd, request, uintptr(arg), 0, 0, 0)
	runtime.KeepAlive(arg)
	if errno != 0 {
		return errno
	}
	return nil
}

// openPty returns a master and a slave terminal that belong together, and skips the
// test where this machine has no pty to give: /dev/ptmx missing is a container
// without devpts, which is a statement about the environment and not about echoOff.
func openPty(t *testing.T) (master, slave *os.File) {
	t.Helper()

	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("no pty on this machine: opening /dev/ptmx: %v", err)
	}
	t.Cleanup(func() { master.Close() })

	// A fresh /dev/ptmx is locked; the number of its other end is only usable once
	// it is unlocked, and the number has to be asked for by ioctl because that is
	// the only way to learn it.
	unlock := int32(0)
	if err := ptyIoctl(master.Fd(), syscall.TIOCSPTLCK, unsafe.Pointer(&unlock)); err != nil {
		t.Fatalf("unlocking the pty's slave (TIOCSPTLCK): %v", err)
	}
	var number uint32
	if err := ptyIoctl(master.Fd(), syscall.TIOCGPTN, unsafe.Pointer(&number)); err != nil {
		t.Fatalf("asking the pty for its slave's number (TIOCGPTN): %v", err)
	}

	slave, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", number), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatalf("opening the pty's slave /dev/pts/%d: %v", number, err)
	}
	t.Cleanup(func() { slave.Close() })
	return master, slave
}

// TestEchoOffTurnsTheRealEchoOffAndBack is the finding's own question asked of a
// terminal: after echoOff says ok, is the echo off as the kernel reports it, and
// after restore is it back.
//
// The assertions read the terminal's settings directly instead of through echoOff's
// answer, so ok being true is checked against the terminal rather than against
// itself.
func TestEchoOffTurnsTheRealEchoOffAndBack(t *testing.T) {
	_, slave := openPty(t)

	before, err := readTermios(slave.Fd())
	if err != nil {
		t.Fatalf("reading the pty's settings before anything was changed: %v", err)
	}
	if before.Lflag&echoFlag == 0 {
		// A pty whose echo starts off would make every assertion below pass for the
		// wrong reason: nothing echoOff does could be told from nothing.
		t.Fatalf("the pty starts with ECHO already clear (lflag %#x), so this test cannot tell whether echoOff turned it off", before.Lflag)
	}

	restore, ok := EchoOff(slave)
	if !ok {
		t.Fatal("echoOff answered ok == false for a terminal whose ECHO is set: the caller would print the password in the open over a pty")
	}

	hidden, err := readTermios(slave.Fd())
	if err != nil {
		t.Fatalf("reading the pty's settings after echoOff: %v", err)
	}
	if hidden.Lflag&echoFlag != 0 {
		t.Error("echoOff answered ok == true and the pty still has ECHO set: the answer came from somewhere other than the terminal")
	}

	restore()

	back, err := readTermios(slave.Fd())
	if err != nil {
		t.Fatalf("reading the pty's settings after restore: %v", err)
	}
	if back.Lflag&echoFlag == 0 {
		t.Error("restore left ECHO clear: the terminal is blind for whatever runs next in it")
	}
	if back.Lflag != before.Lflag {
		t.Errorf("restore wrote lflag %#x into the pty, want the %#x it found: the settings go back verbatim", back.Lflag, before.Lflag)
	}
	if back.Iflag != before.Iflag || back.Oflag != before.Oflag || back.Cflag != before.Cflag || back.Cc != before.Cc {
		t.Errorf("restore changed more than the echo: settings were %+v, came back %+v", before, back)
	}
}

// TestReadTermiosAnswersWithTheKernelsState is what makes echoOff's read-back mean
// anything: the reader has to report the terminal, not a copy of what this program
// last asked for.
//
// The bit is therefore flipped here with this test's own ioctl - never through
// writeTermios - and read through readTermios, in both directions. A reader that
// answered with a zero struct, with a cached value, or with the settings this
// package believes it set fails one of the two.
func TestReadTermiosAnswersWithTheKernelsState(t *testing.T) {
	_, slave := openPty(t)

	// ECHO off, by the test's own hand.
	on, err := readTermios(slave.Fd())
	if err != nil {
		t.Fatalf("reading the pty's settings: %v", err)
	}
	if on.Lflag&echoFlag == 0 {
		t.Fatalf("the pty starts with ECHO already clear (lflag %#x)", on.Lflag)
	}
	off := on
	off.Lflag &^= echoFlag
	if err := ptyIoctl(slave.Fd(), syscall.TCSETS, unsafe.Pointer(&off)); err != nil {
		t.Fatalf("clearing ECHO on the pty with the test's own ioctl: %v", err)
	}
	if now, err := readTermios(slave.Fd()); err != nil {
		t.Fatalf("reading the pty's settings after the test cleared ECHO: %v", err)
	} else if now.Lflag&echoFlag != 0 {
		t.Error("readTermios reported ECHO set after the test cleared it on the kernel directly: it is answering from somewhere other than the terminal")
	}

	// And back on, the same way.
	if err := ptyIoctl(slave.Fd(), syscall.TCSETS, unsafe.Pointer(&on)); err != nil {
		t.Fatalf("putting ECHO back on the pty with the test's own ioctl: %v", err)
	}
	if now, err := readTermios(slave.Fd()); err != nil {
		t.Fatalf("reading the pty's settings after the test put ECHO back: %v", err)
	} else if now.Lflag&echoFlag == 0 {
		t.Error("readTermios reported ECHO clear after the test set it on the kernel directly: it is answering from somewhere other than the terminal")
	}
}

// TestEchoOffRefusesWhatIsNotATerminal holds the other half of the contract: a pipe
// is not a terminal, the kernel answers ENOTTY to TCGETS, and the caller is told to
// warn rather than silently reading a password into a place that echoes it.
func TestEchoOffRefusesWhatIsNotATerminal(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()

	if restore, ok := EchoOff(reader); ok || restore != nil {
		t.Errorf("echoOff answered restore != nil or ok == true for a pipe: got %v, %v", restore != nil, ok)
	}

	// The same for a real file, which is the other thing stdin tends to be when this
	// program is run from a script.
	file, err := os.CreateTemp(t.TempDir(), "not-a-terminal")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if restore, ok := EchoOff(file); ok || restore != nil {
		t.Errorf("echoOff answered restore != nil or ok == true for a regular file: got %v, %v", restore != nil, ok)
	}
}

// A terminal can accept the write and go on printing what is typed into it. That is
// the one outcome that used to be undetectable, because the old code asked a
// program on PATH and believed its exit status. The confirmation read is what
// catches it, and this is the only way to reach the branch: no terminal on this
// machine can be made to take the write and keep the echo.
func TestATerminalThatKeptTheEchoIsReportedAsUnhidden(t *testing.T) {
	_, slave := openPty(t)

	before, err := readTermios(slave.Fd())
	if err != nil {
		t.Fatalf("reading the pty's settings before anything was changed: %v", err)
	}
	if before.Lflag&echoFlag == 0 {
		t.Fatalf("the pty starts with ECHO already clear (lflag %#x): this test needs a terminal that had something to put back", before.Lflag)
	}

	swapped := confirmEcho
	confirmEcho = func(fd uintptr) (termios, error) {
		read, err := readTermios(fd)
		read.Lflag |= echoFlag
		return read, err
	}
	defer func() { confirmEcho = swapped }()

	restore, ok := EchoOff(slave)
	if ok || restore != nil {
		t.Fatal("a terminal whose echo was still on was reported as hidden, or came with a restore function: " +
			"the confirmation read did not decide the answer")
	}

	// What the terminal is left in is the other half of that answer. This branch is
	// reached because the read disagrees with the write, so the write may have landed
	// after all; no restore function is handed back with it, which means this is the
	// last chance to put the settings right. A terminal left with the echo off is a
	// shell whose typing nobody can see.
	after, err := readTermios(slave.Fd())
	if err != nil {
		t.Fatalf("reading the pty's settings after echoOff: %v", err)
	}
	if after.Lflag != before.Lflag {
		t.Errorf("the terminal was left with lflag %#x, want the %#x it had before echoOff: the branch that reports the echo as still on did not write the saved settings back", after.Lflag, before.Lflag)
	}
}
