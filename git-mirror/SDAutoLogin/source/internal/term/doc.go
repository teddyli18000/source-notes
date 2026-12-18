// Package term holds the one thing this program does to a terminal: it turns the
// echo off while a password is typed and puts the settings back afterwards. It is a
// package of its own because of where it has to be compiled: the tray pulls a cgo
// backend into cmd/SDAutoLogin on Darwin and the BSDs, so nothing in that package is
// reached by a cross compiler pointed at those systems, and the terminal code was
// therefore written and never compiled for them. This package imports nothing but
// the standard library and reaches a terminal through an ioctl, so
// `GOOS=darwin go build ./internal/term` and the same for the BSDs build it and read
// it - which is what a gate can be pointed at.
//
// The split by system is in the termios files: Linux names its request TCGETS, the
// BSD family names it TIOCGETA, and the systems that have neither get an answer of
// "no termios here" rather than a guess. echo_other.go is the business of hiding the
// answer, and it is the same on every system that has a termios; Windows keeps its
// own console mode in cmd/SDAutoLogin and does not come here.
package term
