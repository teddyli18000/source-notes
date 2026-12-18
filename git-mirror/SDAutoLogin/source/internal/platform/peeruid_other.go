//go:build !linux && !windows

package platform

import "net"

// TCPPeerUIDAvailable reports whether the user at the other end of a TCP
// connection can be named on this system. It cannot: the peer credentials of
// these systems (Darwin's LOCAL_PEERCRED, the BSDs' getpeereid) are a property of
// a unix domain socket, and neither they nor the standard library say anything
// about the owner of a TCP connection. The answer is therefore no, and the caller
// serves the connection instead of refusing it - refusing what cannot be checked
// would refuse every connection to the settings page here.
func TCPPeerUIDAvailable() bool { return false }

// TCPPeerUID cannot tell who is at the other end of a TCP connection, and says so
// by returning false. See TCPPeerUIDAvailable: a caller must ask that first,
// since "cannot tell" is a refusal on the systems that can tell.
func TCPPeerUID(net.Conn) (uint32, bool) { return 0, false }
