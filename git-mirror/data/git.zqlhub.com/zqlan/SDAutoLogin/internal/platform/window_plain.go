//go:build !webview

package platform

// embeddedAvailable reports whether this build carries a window this program draws
// itself, and this one does not: the webview tag is what links the platform web view
// in. Leaving it out is what keeps the ordinary build free of cgo, which is what lets
// one machine build the Windows binaries for six instruction sets and the MIPS
// package without a cross compiler for either.
func embeddedAvailable() bool { return false }
