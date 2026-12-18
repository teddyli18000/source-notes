//go:build windows

package platform

import "net"

// TCPPeerUIDAvailable reports whether the user at the other end of a TCP
// connection can be named on this system. Windows has nothing that answers the
// question - there is no SO_PEERCRED, and the standard library exposes no
// equivalent of GetExtendedTcpTable with an owner - so the answer is no, and the
// caller serves the connection instead of refusing it: refusing what cannot be
// checked would refuse every connection to the settings page on Windows.
func TCPPeerUIDAvailable() bool { return false }

// TCPPeerUID cannot tell who is at the other end of a TCP connection on Windows,
// and says so by returning false. See TCPPeerUIDAvailable: a caller must ask that
// first, since "cannot tell" is a refusal on the systems that can tell.
func TCPPeerUID(net.Conn) (uint32, bool) { return 0, false }
