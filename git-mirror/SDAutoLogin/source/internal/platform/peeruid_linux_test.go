//go:build linux

package platform

import (
	"os"
	"path/filepath"
	"testing"
)

// The pair both tests below ask about, written the way the kernel writes it in
// /proc/net/tcp: this side listening at 127.0.0.1:8080 (1F90), the peer at
// 127.0.0.1:40001 (9C41).
const (
	peerLocal  = "0100007F:9C41"
	peerRemote = "0100007F:1F90"
)

// procNetTable writes a table shaped like /proc/net/tcp: the header the kernel
// writes, then the rows given. The reader is a function of the file, so a table
// holding each state can be put in front of it without a socket to arrange.
func procNetTable(t *testing.T, rows ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tcp")
	body := "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n"
	for _, row := range rows {
		body += row + "\n"
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A live connection, and the row a socket that has closed leaves behind: same
// pair, state 06 (TIME_WAIT), and the uid the kernel reports for it is 0.
const (
	establishedRow = "   1: " + peerLocal + " " + peerRemote + " 01 00000000:00000000 00:00000000 00000000  1000        0 12345"
	timeWaitRow    = "   0: " + peerLocal + " " + peerRemote + " 06 00000000:00000000 03:00000000 00000000     0        0 0"
)

// TestAClosedSocketInTheTableDoesNotNameThePeer is the finding's own question.
//
// A socket that has closed stays in the table for a minute or so as TIME_WAIT,
// with the address pair the connection had, and its uid reads 0 - which is an
// account the settings page is served to. A lookup that took the row with the
// pair, whatever state it was in, would answer with that row; the live connection
// is the one that has to answer, and its uid is not 0.
func TestAClosedSocketInTheTableDoesNotNameThePeer(t *testing.T) {
	for _, tc := range []struct {
		name string
		rows []string
	}{
		{"the closed socket's row first, as a busy table writes them", []string{timeWaitRow, establishedRow}},
		{"the live row first", []string{establishedRow, timeWaitRow}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			uid, ok := procNetUID(procNetTable(t, tc.rows...), peerLocal, peerRemote)
			if !ok || uid != 1000 {
				t.Fatalf("procNetUID answered uid %d, ok %v; want the live connection's 1000: 0 is the closed socket's row, and an account this program serves", uid, ok)
			}
		})
	}

	// The closed row on its own names nobody. Refusing the question is the other
	// answer the caller can act on, and the one it turns into a refusal of the peer.
	if uid, ok := procNetUID(procNetTable(t, timeWaitRow), peerLocal, peerRemote); ok {
		t.Fatalf("a closed socket's row answered uid %d, want the question refused", uid)
	}
}

// TestTwoLiveRowsForOnePairAreRefused covers the table that holds two established
// rows for one pair with different uids. They cannot both be the connection being
// asked about, and the first one is not more likely than the second, so neither is
// the answer.
func TestTwoLiveRowsForOnePairAreRefused(t *testing.T) {
	second := "   2: " + peerLocal + " " + peerRemote + " 01 00000000:00000000 00:00000000 00000000     0        0 54321"
	if uid, ok := procNetUID(procNetTable(t, establishedRow, second), peerLocal, peerRemote); ok {
		t.Fatalf("two established rows with different uids answered uid %d, want the question refused", uid)
	}
}
