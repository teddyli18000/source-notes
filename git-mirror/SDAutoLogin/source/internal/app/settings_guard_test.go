package app

import (
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"sdautologin/internal/platform"
)

// fakeConn is a net.Conn with no socket behind it: only the address at the other
// end matters to the check, which is what lets a forwarder be exercised on a
// machine where no such forwarder is running.
type fakeConn struct{ remote, local net.Addr }

func (c fakeConn) Read([]byte) (int, error)         { return 0, io.EOF }
func (c fakeConn) Write(b []byte) (int, error)      { return len(b), nil }
func (c fakeConn) Close() error                     { return nil }
func (c fakeConn) LocalAddr() net.Addr              { return c.local }
func (c fakeConn) RemoteAddr() net.Addr             { return c.remote }
func (c fakeConn) SetDeadline(time.Time) error      { return nil }
func (c fakeConn) SetReadDeadline(time.Time) error  { return nil }
func (c fakeConn) SetWriteDeadline(time.Time) error { return nil }

// peerAddr is an address written the way a test names it, zones and brackets
// included. It resolves nothing: every address used here is an IP literal.
func peerAddr(t *testing.T, addr string) net.Addr {
	t.Helper()

	parsed, err := net.ResolveTCPAddr("tcp", addr)
	if err != nil {
		t.Fatalf("building the address %q: %v", addr, err)
	}
	return parsed
}

// TestPeerIsLocalAddress covers what counts as this machine's own address: the
// loopback address, its IPv6 form, and the mapped form a dual-stack listener
// reports for an IPv4 client. Everything else - a wildcard, another machine's
// address, a link-local address with a zone - is not.
func TestPeerIsLocalAddress(t *testing.T) {
	for _, c := range []struct {
		addr string
		want bool
	}{
		{"127.0.0.1:1", true},
		{"127.1.2.3:1", true},
		{"[::1]:1", true},
		{"[::ffff:127.0.0.1]:1", true},
		{"0.0.0.0:1", false},
		{"[::]:1", false},
		{"172.17.0.1:1", false},
		{"[2001:db8::10]:1", false},
		{"[fe80::1%eth0]:1", false},
	} {
		if got := peerIsLocalAddress(peerAddr(t, c.addr)); got != c.want {
			t.Errorf("peerIsLocalAddress(%s) = %v, want %v", c.addr, got, c.want)
		}
	}
	if peerIsLocalAddress(nil) {
		t.Error("no address at all is not this machine's loopback address")
	}
}

// TestWhichPeerUIDsAreServed covers the decision a peer's uid is put through.
// This user's own uid is served, and so is root's: root reads the configuration
// file and the log without the page, so refusing it gains nothing, and every
// forwarder this page is reached through runs as root - a Windows browser
// reaching a listener inside WSL2 arrives from 127.0.0.1 with uid 0, which is
// measured, and docker-proxy and sshd are the same shape. Another account's uid
// is not served, which is what the check is for.
func TestWhichPeerUIDsAreServed(t *testing.T) {
	ours := peerUIDWanted.Load()

	cases := []struct {
		name string
		uid  uint32
		want bool
	}{
		{"this user", ours, true},
		{"root, which every forwarder on this machine runs as", 0, true},
	}
	if os.Getuid() >= 0 {
		// The two neighbours of this user's uid are the cases the check is for, and they
		// are asked only where there is a uid to step away from. A platform whose
		// os.Getuid answers -1 (Windows) stores 4294967295 into the uint32, and +1 wraps
		// around to 0 - root, which is served on purpose - so the case would assert the
		// opposite of what it means. Such a platform cannot name the user at the other end
		// of a connection either (platform.TCPPeerUIDAvailable is false there), so
		// peerUIDAllowed is never reached with a peer's uid and the two cases have no
		// subject at all.
		neighbours := []struct {
			name string
			uid  uint32
			want bool
		}{
			{"another account here", ours + 1, false},
			{"the account before ours", ours - 1, false},
		}
		cases = append(cases, neighbours...)
	}

	for _, c := range cases {
		if got := peerUIDAllowed(c.uid); got != c.want {
			t.Errorf("%s (uid %d): served = %v, want %v", c.name, c.uid, got, c.want)
		}
	}
}

// TestAPeerThatIsNotOnThisMachineIsServed covers the forwarders this page is
// reached through. A connection that arrives from another address is not one an
// account here made: WSL2's localhost forwarding, `docker run -p 127.0.0.1:PORT`
// and `ssh -L` all present the browser that way, and the process that forwards it
// runs as root or as a service account, so its uid says nothing about the person
// behind it. Such a connection is served, and the session token is what stands in
// front of the page - the same position a system with no uid to read is in.
//
// The three loopback cases at the end are the other side of the same rule: there
// the uid is asked for, and a fake socket has no user behind it, so it is refused.
// A real connection of this user is covered by TestAConnectionFromAnotherUserIsRefused.
func TestAPeerThatIsNotOnThisMachineIsServed(t *testing.T) {
	if !platform.TCPPeerUIDAvailable() {
		t.Skip("this platform cannot name the user at the other end of a TCP connection, so this check is not in force")
	}
	for _, c := range []struct {
		name   string
		remote string
		want   bool
	}{
		{"docker-proxy", "172.17.0.1:1234", true},
		{"WSL2's localhost forwarding", "172.29.240.1:51234", true},
		{"a host on another machine", "192.0.2.10:4096", true},
		{"another machine over IPv6", "[2001:db8::10]:1234", true},
		{"a process of another user here", "127.0.0.1:1234", false},
		{"the same, over IPv6", "[::1]:1234", false},
		{"the same, written as a mapped address", "[::ffff:127.0.0.1]:1234", false},
	} {
		conn := fakeConn{remote: peerAddr(t, c.remote), local: peerAddr(t, "127.0.0.1:8088")}
		if got := peerIsThisUser(conn); got != c.want {
			t.Errorf("%s (%s): served = %v, want %v", c.name, c.remote, got, c.want)
		}
	}
}

// These are the three guards in front of the settings page that do not depend on
// the session token alone: the request has to come from this page's own origin,
// the document carries the token because the cookie cannot, and a connection to a
// loopback listener has to come from this user.

// sessionRequest builds a request that carries the session and the header a
// change has to carry, so that the only thing a test varies is the header under
// test.
func sessionRequest(t *testing.T, method, url, session string) *http.Request {
	t.Helper()

	req, err := http.NewRequest(method, url, strings.NewReader(`{"action":"check"}`))
	if err != nil {
		t.Fatalf("building %s %s: %v", method, url, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
	req.Header.Set("X-Auth-Token", session)
	return req
}

// answer sends one request on a connection of its own and returns the status it
// was answered with.
func answer(t *testing.T, req *http.Request) int {
	t.Helper()

	// A pooled connection would answer with a connection the server accepted
	// before a test changed what it expects, so every request is made on a fresh
	// one.
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", req.Method, req.URL, err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

// TestARequestThatDidNotComeFromThePageIsRefused covers the guard in front of
// every handler. A browser does not keep one port of 127.0.0.1 apart from
// another, so a page served on any other port of the loopback address is the same
// site, is handed this server's cookie by the browser, and can drive every
// endpoint the page can. What it can neither be nor fake is the page's own
// origin, and the browser says which origin a request came from.
func TestARequestThatDidNotComeFromThePageIsRefused(t *testing.T) {
	server, url := startedServer(t, "127.0.0.1:0")
	base := pageAddress(url)

	for _, c := range []struct {
		name string
		site string
		mode string
		want int
	}{
		{"the page's own request", "same-origin", "cors", http.StatusOK},
		{"a request from another port of the loopback address", "same-site", "cors", http.StatusForbidden},
		{"a request from another site", "cross-site", "cors", http.StatusForbidden},
		{"a navigation the browser made because it was asked to", "none", "navigate", http.StatusOK},
		{"a navigation another page caused", "same-site", "navigate", http.StatusForbidden},
		{"a caller that says nothing about itself", "", "", http.StatusOK},
	} {
		req := sessionRequest(t, http.MethodGet, base+"/api/status", server.session)
		if c.site != "" {
			req.Header.Set("Sec-Fetch-Site", c.site)
		}
		if c.mode != "" {
			req.Header.Set("Sec-Fetch-Mode", c.mode)
		}
		if got := answer(t, req); got != c.want {
			t.Errorf("%s: status %d, want %d", c.name, got, c.want)
		}
	}
}

// TestTheAddressOpensTheWayABrowserOpensIt covers the one request this server
// causes to be made itself. A browser handed an address navigates to it without a
// page behind the request, so it sends Sec-Fetch-Site: none and
// Sec-Fetch-Mode: navigate; the exchange for a session has to go through, or the
// page cannot be opened at all.
func TestTheAddressOpensTheWayABrowserOpensIt(t *testing.T) {
	_, url := startedServer(t, "127.0.0.1:0")

	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Sec-Fetch-Site", "none")
	req.Header.Set("Sec-Fetch-Mode", "navigate")
	req.Header.Set("Sec-Fetch-Dest", "document")

	client := &http.Client{
		Transport:     &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("opening the address the way a browser does: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("opening the address: status %d, want the redirect that exchanges it for a session", resp.StatusCode)
	}
	if len(resp.Cookies()) != 1 {
		t.Fatalf("cookies = %v, want the session the address was exchanged for", resp.Cookies())
	}
}

// TestARequestFromAnotherOriginIsRefused covers the second half of that guard: a
// request that names an origin at all has to name this server. Every write the
// page makes carries one, so a port that is not this one, a name this server does
// not answer to, another scheme and the opaque "null" are all refused, while the
// page's own address and port go through.
func TestARequestFromAnotherOriginIsRefused(t *testing.T) {
	server, url := startedServer(t, "127.0.0.1:0")
	base := pageAddress(url)

	host, port, err := net.SplitHostPort(strings.TrimPrefix(base, "http://"))
	if err != nil {
		t.Fatalf("the page address %q has no host:port in it: %v", base, err)
	}
	number, err := strconv.Atoi(port)
	if err != nil {
		t.Fatalf("the page port %q is not a number: %v", port, err)
	}
	anotherPort := net.JoinHostPort(host, strconv.Itoa(number+1))

	for _, c := range []struct {
		name   string
		origin string
		want   int
	}{
		{"the page's own origin", base, http.StatusOK},
		{"another port of the loopback address", "http://" + anotherPort, http.StatusForbidden},
		{"a name this server does not answer to", "http://" + net.JoinHostPort("127.0.0.1.evil", port), http.StatusForbidden},
		{"the opaque origin", "null", http.StatusForbidden},
		{"another scheme", "https://" + net.JoinHostPort(host, port), http.StatusForbidden},
	} {
		req := sessionRequest(t, http.MethodGet, base+"/api/status", server.session)
		req.Header.Set("Origin", c.origin)
		if got := answer(t, req); got != c.want {
			t.Errorf("%s (%s): status %d, want %d", c.name, c.origin, got, c.want)
		}
	}

	// The write the page makes: same origin and token, which is what a save is.
	for _, c := range []struct {
		name   string
		origin string
		want   int
	}{
		{"a save from the page", base, http.StatusOK},
		{"a save from another port", "http://" + anotherPort, http.StatusForbidden},
	} {
		req := sessionRequest(t, http.MethodPost, base+"/api/action", server.session)
		req.Header.Set("Origin", c.origin)
		if got := answer(t, req); got != c.want {
			t.Errorf("%s: status %d, want %d", c.name, got, c.want)
		}
	}
}

// TestTheSessionIsServedInTheDocumentAndNotInAReadableCookie covers the exchange
// itself. A cookie a script can read is a cookie every page served from any port
// of 127.0.0.1 can read, so the session is HttpOnly and the token the page
// repeats in X-Auth-Token is served to it inside the document instead.
func TestTheSessionIsServedInTheDocumentAndNotInAReadableCookie(t *testing.T) {
	server, url := startedServer(t, "127.0.0.1:0")

	client := browser(t)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	exchange, err := client.Get(url)
	if err != nil {
		t.Fatalf("opening the address: %v", err)
	}
	defer exchange.Body.Close()
	if exchange.StatusCode != http.StatusSeeOther {
		t.Fatalf("opening the address: status %d, want the redirect that carries the session", exchange.StatusCode)
	}
	cookies := exchange.Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies = %v, want exactly one", cookies)
	}
	if !cookies[0].HttpOnly {
		t.Error("the session cookie is not HttpOnly: a page served from another port of 127.0.0.1 can read it and drive the settings with it")
	}

	// The page the browser is left on has to carry the token, or the script has
	// nothing to put in the header of the requests that change something.
	client.CheckRedirect = nil
	page, err := client.Get(pageAddress(url) + "/")
	if err != nil {
		t.Fatalf("opening the page: %v", err)
	}
	defer page.Body.Close()
	if page.StatusCode != http.StatusOK {
		t.Fatalf("opening the page: status %d, want 200", page.StatusCode)
	}
	body, err := io.ReadAll(page.Body)
	if err != nil {
		t.Fatalf("reading the page: %v", err)
	}
	want := `<meta name="sdauth" content="` + server.session + `">`
	if !strings.Contains(string(body), want) {
		t.Error("the page was served without its session in it, so the script has no token for X-Auth-Token")
	}
	if got := page.Header.Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Errorf("Content-Type = %q, want text/html; charset=utf-8", got)
	}
}

// TestThePageReadsTheSessionFromTheDocument is the other side of the exchange: a
// page that reads the cookie gets nothing back out of an HttpOnly one, so it has
// to read the meta tag. Either half changing alone fails here.
func TestThePageReadsTheSessionFromTheDocument(t *testing.T) {
	script := pageScript(t)

	if strings.Contains(script, "document.cookie") {
		t.Error("app.js reads document.cookie, which a browser answers with nothing once the cookie is HttpOnly, so every save would be refused")
	}
	if !strings.Contains(script, `meta[name="sdauth"]`) {
		t.Error("app.js does not read the meta tag the page is served with, so it has no token to send")
	}
}

// TestAConnectionFromAnotherUserIsRefused covers the listener with a real socket.
// A loopback address belongs to no user, so every account on this machine can
// connect to it; the kernel is the only one that can say who did. The uid the
// check expects is moved to another one for the second half, since every process a
// test can start here runs as the same user.
//
// The connection is made to 127.0.0.1, so its peer is a loopback address, which is
// the case where the uid is asked for. A peer forwarded in from elsewhere is the
// other case, covered by TestAPeerThatIsNotOnThisMachineIsServed.
func TestAConnectionFromAnotherUserIsRefused(t *testing.T) {
	if !platform.TCPPeerUIDAvailable() {
		t.Skip("this platform cannot name the user at the other end of a TCP connection, so there is no check to exercise")
	}
	if os.Getuid() == 0 {
		// Root is served on purpose (peerUIDAllowed: every forwarder this page is
		// reached through runs as root), and a process running as root connects as
		// root, so "another user" is not something this process can be. The decision
		// itself is covered by TestWhichPeerUIDsAreServed, which needs no socket and
		// therefore runs wherever the suite does, root included.
		t.Skip("this test runs as root, and root is deliberately served: a connection from another user cannot be made from here")
	}

	_, url := startedServer(t, "127.0.0.1:0")
	base := pageAddress(url)

	// Without a cookie: the 403 of the session check is the answer of a
	// connection this user's, which is what makes the refusal below the
	// connection's and not the session's.
	req, err := http.NewRequest(http.MethodGet, base+"/api/status", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := answer(t, req); got != http.StatusForbidden {
		t.Fatalf("a connection from this user was not served: status %d, want 403 from the session check", got)
	}

	peerUIDWanted.Store(uint32(os.Getuid()) + 1)
	t.Cleanup(func() { peerUIDWanted.Store(uint32(os.Getuid())) })

	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Get(base + "/api/status")
	if err == nil {
		resp.Body.Close()
		t.Fatalf("a connection from another uid was answered: status %d", resp.StatusCode)
	}
}
