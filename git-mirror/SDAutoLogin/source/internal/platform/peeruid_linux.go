//go:build linux

package platform

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
)

// TCPPeerUIDAvailable reports whether the user at the other end of a TCP
// connection can be named on this system. Linux keeps a table of every socket in
// the network namespace, with the uid that owns it, so the question has an answer
// here.
//
// What it answers is a question about this machine only, and only about a peer
// that is this machine's own: two sockets here, on a loopback address, are the
// case it settles. A connection whose other end is another address is another
// machine's business - the uid of whatever process forwards it is not the uid of
// the account behind it - so a caller has to ask that first and serve the
// connection when the peer is not a local one. See peerIsThisUser in internal/app.
func TCPPeerUIDAvailable() bool { return true }

// TCPPeerUID asks the kernel who the process at the other end of a connected TCP socket
// runs as. Not SO_PEERCRED, which answers only for a unix socket: a loopback connection
// between two sockets of one process reports uid -1 on TCP, so a check reading it would
// refuse every connection, its own included. The answer is /proc/net/tcp (tcp6 for IPv6):
// the row whose local address is this side's peer and whose remote address is this side's
// own, both read from the socket. A closed socket keeps such a pair as TIME_WAIT for a
// minute and reports uid 0, an account the caller serves, so the state column has to say
// the connection is live (see procNetUID); no row, or not TCP, is refused.
func TCPPeerUID(conn net.Conn) (uint32, bool) {
	tcp, ok := conn.(*net.TCPConn)
	if !ok {
		return 0, false
	}
	peerHost, peerPort, err := net.SplitHostPort(tcp.RemoteAddr().String())
	if err != nil {
		return 0, false
	}
	localHost, localPort, err := net.SplitHostPort(tcp.LocalAddr().String())
	if err != nil {
		return 0, false
	}
	peerIP, localIP := net.ParseIP(peerHost), net.ParseIP(localHost)
	if peerIP == nil || localIP == nil {
		return 0, false
	}
	peerNumber, err := strconv.Atoi(peerPort)
	if err != nil {
		return 0, false
	}
	localNumber, err := strconv.Atoi(localPort)
	if err != nil {
		return 0, false
	}

	// The row is in the IPv4 table or in the IPv6 one, and which one it is depends
	// on the socket rather than on the address as it is written: a socket bound to
	// every interface reports an IPv4 client as an addr:port pair that is IPv4 in
	// name and lives in the IPv6 table. Both spellings are tried for that reason.
	for _, table := range []struct {
		path string
		wide bool
	}{
		{"/proc/net/tcp", false},
		{"/proc/net/tcp6", true},
	} {
		wantLocal := procNetAddr(peerIP, peerNumber, table.wide)
		wantRemote := procNetAddr(localIP, localNumber, table.wide)
		if wantLocal == "" || wantRemote == "" {
			continue
		}
		if uid, ok := procNetUID(table.path, wantLocal, wantRemote); ok {
			return uid, true
		}
	}
	return 0, false
}

// procNetUID reads the uid of the connection in path whose local and remote
// addresses are the two given. The columns are the ones the kernel writes: the
// address pair second and third, the state fourth, the uid eighth. A file that
// cannot be read, a line that does not parse and a row that is not there are all
// answered false, since none of them names a user.
//
// Only a row whose state is ESTABLISHED is an answer. The pair alone is not the
// connection: a socket that has closed stays in the table for a minute or so as
// TIME_WAIT, with the same pair, and its uid reads 0 - the account the caller
// serves - so a lookup that took the first row with the pair would name the closed
// socket's row and let the process behind the live one through. The state is what
// tells the two apart.
//
// A table that holds two established rows for one pair is answered false as well:
// two rows cannot both be the connection being asked about, and taking the first
// would be the guess this check exists to replace.
func procNetUID(path, wantLocal, wantRemote string) (uint32, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	// tcpStateEstablished is the "st" column of a live TCP connection. The other
	// states the table holds are not answers: TIME_WAIT is a socket that is gone.
	const tcpStateEstablished = "01"
	var (
		uid   uint32
		found bool
	)
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 8 || fields[1] != wantLocal || fields[2] != wantRemote {
			continue
		}
		if fields[3] != tcpStateEstablished {
			continue
		}
		parsed, err := strconv.ParseUint(fields[7], 10, 32)
		if err != nil {
			return 0, false
		}
		if found && uint32(parsed) != uid {
			return 0, false
		}
		uid, found = uint32(parsed), true
	}
	return uid, found
}

// procNetAddr writes an address the way /proc/net/tcp does: the bytes of the
// address word by word in host byte order, most significant byte last, then the
// port. An IPv4 address is one word; wide asks for the four-word spelling of the
// IPv6 table, where even an IPv4 address is written in its mapped form. An address
// that cannot be written that way is answered with "".
func procNetAddr(ip net.IP, port int, wide bool) string {
	raw := ip.To4()
	if wide {
		raw = ip.To16()
	}
	if raw == nil {
		return ""
	}
	var b strings.Builder
	for i := 0; i < len(raw); i += 4 {
		fmt.Fprintf(&b, "%02X%02X%02X%02X", raw[i+3], raw[i+2], raw[i+1], raw[i])
	}
	fmt.Fprintf(&b, ":%04X", port)
	return b.String()
}
