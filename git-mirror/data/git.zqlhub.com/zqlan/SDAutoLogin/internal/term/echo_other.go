//go:build !windows

package term

import (
	"os"
	"os/signal"
	"syscall"
)

// confirmEcho is the second read, the one that decides whether the echo is off now.
// It is a variable so a test can answer it the way a terminal that took the write
// and kept printing would - the branch no ordinary terminal here can be made to
// take, and the branch that was wrong before: the answer used to be the exit status
// of a program on PATH. The confirmation read is what stops "the write returned no
// error" from counting as "the echo is off".
var confirmEcho = readTermios

// EchoOff turns the echo off on the terminal the answers come from and returns the
// function that turns it back on. The setting is the terminal's, so a run that died
// with it off would leave the shell blind. ok is false when stdin is not a terminal,
// and the caller then reads with the echo on.
//
// The setting is read from the kernel and written back to it, and then read a second
// time. That second read is the point: "the echo is off" is answered by the terminal
// rather than by a call having returned no error, so a terminal that took the write
// and kept printing what is typed answers ok == false and gets the same warning
// branch a pipe gets. Nothing here starts a program, so there is no program on PATH
// to be replaced by one that only says it turned the echo off.
func EchoOff(stdin *os.File) (restore func(), ok bool) {
	fd := stdin.Fd()
	saved, err := readTermios(fd)
	if err != nil {
		// Not a terminal - ENOTTY - or a terminal this platform cannot read: there is
		// no echo setting here to turn off, and the answer is the warning branch.
		return nil, false
	}
	off := saved
	off.Lflag &^= echoFlag
	if err := writeTermios(fd, off); err != nil {
		return nil, false
	}
	back, err := confirmEcho(fd)
	if err != nil {
		// The write may have landed and the read of it may not. The saved settings go
		// back before the answer is given: ok == false tells the caller to print the
		// password in the open, and that warning must not be printed with the echo
		// already off.
		_ = writeTermios(fd, saved)
		return nil, false
	}
	if back.Lflag&echoFlag != 0 {
		// The terminal says the echo is still on, and the settings this program found
		// are written back before the answer is given, for the reason the failed read
		// above gives: this branch is reached because the read disagrees with the write,
		// so the write may have landed after all. Nothing handed back here restores
		// anything - the caller is told to warn and reads the answer in the open - so a
		// terminal left with the echo off would stay that way, and the shell after this
		// prompt would be one whose typing nobody can see.
		_ = writeTermios(fd, saved)
		return nil, false
	}

	// A signal that ends the process would leave the terminal blind, so the echo is put
	// back first and the signal is then sent to this process again, which ends the run
	// the way it would have with the echo on. SIGQUIT is part of the list: Ctrl+\ ends a
	// Go program with a stack dump of every goroutine, and a terminal left without its
	// echo is worse than the dump on its own.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT)
	done := make(chan struct{})
	go func() {
		select {
		case sig := <-signals:
			_ = writeTermios(fd, saved)
			signal.Reset(sig)
			if s, isSignal := sig.(syscall.Signal); isSignal {
				_ = syscall.Kill(syscall.Getpid(), s)
			}
		case <-done:
		}
	}()

	return func() {
		signal.Stop(signals)
		close(done)
		// Verbatim: the settings this terminal had before the echo was cleared, not the
		// ones it has now with the bit put back.
		_ = writeTermios(fd, saved)
	}, true
}
