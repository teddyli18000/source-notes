package app

import (
	"crypto/x509"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"sdautologin/internal/config"
	"sdautologin/internal/logging"
)

// tlsPortal is a TLS server with a certificate a test can have this machine trust,
// recording what was asked of it, so a test can tell "the question was asked" from
// "the question was asked at another address" from "nothing was asked at all".
type tlsPortal struct {
	*httptest.Server

	mu       sync.Mutex
	asked    []string
	conns    int
	redirect string
}

func newTLSPortal(t *testing.T) *tlsPortal {
	t.Helper()

	p := &tlsPortal{}
	p.Server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		p.asked = append(p.asked, r.URL.RequestURI())
		redirect := p.redirect
		p.mu.Unlock()
		if redirect != "" {
			w.Header().Set("Location", redirect)
			w.WriteHeader(http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	// The runs these tests start ask this server over plain http, so its handshake
	// failures are the run's business and not the test reader's.
	p.Server.Config.ErrorLog = log.New(io.Discard, "", 0)
	// A dial is counted apart from a request: a certificate nobody trusts refuses the
	// connection before any request is delivered, and "the question was asked and
	// refused" must be told from "nothing was asked".
	p.Server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state != http.StateNew {
			return
		}
		p.mu.Lock()
		p.conns++
		p.mu.Unlock()
	}
	p.Server.StartTLS()
	t.Cleanup(p.Server.Close)
	return p
}

// hostPort is the address the server answers on, which is what a configuration in
// these tests is pointed at.
func (p *tlsPortal) hostPort() string {
	return strings.TrimPrefix(p.Server.URL, "https://")
}

func (p *tlsPortal) questions() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.asked...)
}

// dials is how many connections reached the server, whether or not a request came
// through one.
func (p *tlsPortal) dials() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.conns
}

// trust makes the server's certificate one this machine trusts, the way a portal
// whose certificate a real machine trusts is trusted, and puts the store back as it
// was afterwards.
func (p *tlsPortal) trust(t *testing.T) {
	t.Helper()

	pool := x509.NewCertPool()
	pool.AddCert(p.Server.Certificate())
	httpsHintTrust = pool
	t.Cleanup(func() { httpsHintTrust = nil })
}

// distrusted puts the store back the way a machine that has never seen the server's
// certificate has it: the one it trusts, with this certificate not in it.
func distrusted(t *testing.T) {
	t.Helper()

	httpsHintTrust = nil
	t.Cleanup(func() { httpsHintTrust = nil })
}

// heldListener listens and never answers, holding every connection it accepts: a
// client that dials it waits for a server that is not there, which is the portal the
// question must give up on instead of hanging behind.
type heldListener struct {
	ln net.Listener

	mu    sync.Mutex
	conns []net.Conn
}

func newHeldListener(t *testing.T) *heldListener {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	h := &heldListener{ln: ln}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			h.mu.Lock()
			h.conns = append(h.conns, conn)
			h.mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, conn := range h.conns {
			_ = conn.Close()
		}
	})
	return h
}

func (h *heldListener) hostPort() string { return h.ln.Addr().String() }

// waitForConnection reports whether anything dialled the listener within the wait,
// so a test can tell "the question was asked and given up on" from "nothing was
// asked".
func (h *heldListener) waitForConnection(within time.Duration) bool {
	giveUp := time.Now().Add(within)
	for {
		h.mu.Lock()
		n := len(h.conns)
		h.mu.Unlock()
		if n > 0 {
			return true
		}
		if time.Now().After(giveUp) {
			return false
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// hintConfig is a configuration that names the two addresses, on the defaults the
// program ships with for everything else.
func hintConfig(t *testing.T, page, login string) *config.Config {
	t.Helper()

	cfg, err := config.LoadConfig(t.TempDir() + "/config.json")
	if err != nil {
		t.Fatal(err)
	}
	cfg.PortalBaseURL = page
	cfg.EportalURL = login
	return cfg
}

// waitForLogLines waits until the log file holds the fragment, and answers the lines
// it is on, so a test can follow a line written by another goroutine without
// sleeping for a guessed time.
func waitForLogLines(t *testing.T, path, fragment string, within time.Duration) []string {
	t.Helper()

	giveUp := time.Now().Add(within)
	for {
		data, err := os.ReadFile(path)
		if err == nil {
			var lines []string
			for _, line := range strings.Split(string(data), "\n") {
				if strings.Contains(line, fragment) {
					lines = append(lines, line)
				}
			}
			if len(lines) > 0 {
				return lines
			}
		}
		if time.Now().After(giveUp) {
			t.Fatalf("the log at %s did not hold %q %s after the run started", path, fragment, within)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// warningLines is the WARN lines of a captured stderr, since a test that counts
// what the reader is told must not count what the log says to itself.
func warningLines(out string) []string {
	var lines []string
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "[WARN]") {
			lines = append(lines, line)
		}
	}
	return lines
}

// TestAPortalThatAnswersHTTPSIsPointedAtWithTheAddressesToChange covers the whole
// of the one line this feature exists for on the configuration the program ships
// with: a portal whose page and login are both http, answering https with a
// certificate this machine trusts, is reported once, with the address that answered,
// with the settings that are still http, and with the instruction that comes before
// the change. A line that named only the host would leave the reader guessing which
// field to edit; one that did not say to confirm the sign-in first would send them to
// a configuration the portal may not accept, which is worse than the warning they
// had.
//
// The addresses are asserted unchanged as well: this is a hint and not a switch, so
// the configuration the run signs in with is the one it started with, and the request
// the question costs carries no account, no password and no page.
func TestAPortalThatAnswersHTTPSIsPointedAtWithTheAddressesToChange(t *testing.T) {
	portal := newTLSPortal(t)
	portal.trust(t)
	answered := "https://" + portal.hostPort() + "/"
	cfg := hintConfig(t, "http://"+portal.hostPort()+"/", "http://"+portal.hostPort()+"/eportal/")

	before := *cfg
	out := captureStderr(t, func() { hintAboutHTTPS(cfg) })

	lines := warningLines(out)
	if len(lines) != 1 {
		t.Fatalf("one warning is written for %d line(s):\n%s", len(lines), out)
	}
	line := lines[0]
	for _, want := range []string{
		"the portal host also answers https",
		answered,
		"still http: portalBaseUrl and eportalUrl",
		"the login can be https",
		"The account and the password travel the network readable",
		"confirming that the login completes over https",
	} {
		if !strings.Contains(line, want) {
			t.Errorf("the line does not hold %q:\n%s", want, line)
		}
	}
	if got := portal.questions(); len(got) != 1 || got[0] != "/" {
		t.Errorf("the question reached the portal as %q, want exactly one request for \"/\"", got)
	}
	if cfg.PortalBaseURL != before.PortalBaseURL || cfg.EportalURL != before.EportalURL {
		t.Errorf("the addresses are now %q and %q, want the configured %q and %q: this is a hint and not a switch",
			cfg.PortalBaseURL, cfg.EportalURL, before.PortalBaseURL, before.EportalURL)
	}
}

// TestALoginStillOnHTTPIsNamedWhenThePageIsAlreadyHTTPS is the configuration the
// first version of this feature said nothing about, and it is the one with the most
// to gain: the page has been put on https and the login has not, so the password is
// still on the wire while everything a reader looked at said https. The question is
// asked at the login's own host and port for that reason - it is the address the
// line is about, and the page, already https, has nothing left to recommend.
func TestALoginStillOnHTTPIsNamedWhenThePageIsAlreadyHTTPS(t *testing.T) {
	portal := newTLSPortal(t)
	portal.trust(t)
	answered := "https://" + portal.hostPort() + "/"
	cfg := hintConfig(t, "https://portal.example/", "http://"+portal.hostPort()+"/eportal/")

	out := captureStderr(t, func() { hintAboutHTTPS(cfg) })

	lines := warningLines(out)
	if len(lines) != 1 {
		t.Fatalf("a login still on http wrote %d warning(s):\n%s", len(lines), out)
	}
	line := lines[0]
	for _, want := range []string{
		answered,
		"still http: eportalUrl",
		"the login can be https",
		"confirming that the login completes over https",
	} {
		if !strings.Contains(line, want) {
			t.Errorf("the line does not hold %q:\n%s", want, line)
		}
	}
	if strings.Contains(line, "portalBaseUrl") {
		t.Errorf("the line names portalBaseUrl, which is already https:\n%s", line)
	}
	if got := portal.questions(); len(got) != 1 {
		t.Errorf("the login's address was asked %q, want one question", got)
	}
}

// TestThePageIsNamedWhenTheLoginIsAlreadyHTTPS covers the other half of the widened
// trigger: the password is already safe, and the page is all that is left on http.
// The question is asked at the page's host and not the login's - the login is https,
// so there is nothing there to recommend - and the line says so, instead of telling a
// reader their password is exposed when it is not.
func TestThePageIsNamedWhenTheLoginIsAlreadyHTTPS(t *testing.T) {
	portal := newTLSPortal(t)
	portal.trust(t)
	answered := "https://" + portal.hostPort() + "/"
	cfg := hintConfig(t, "http://"+portal.hostPort()+"/", "https://login.example:9000/eportal/")

	out := captureStderr(t, func() { hintAboutHTTPS(cfg) })

	lines := warningLines(out)
	if len(lines) != 1 {
		t.Fatalf("a page still on http wrote %d warning(s):\n%s", len(lines), out)
	}
	line := lines[0]
	for _, want := range []string{
		answered,
		"still http: portalBaseUrl",
		"the portal page can be https",
		"The login is already https",
		"the password is not on the wire",
	} {
		if !strings.Contains(line, want) {
			t.Errorf("the line does not hold %q:\n%s", want, line)
		}
	}
	if strings.Contains(line, "eportalUrl") {
		t.Errorf("the line names eportalUrl, which is already https:\n%s", line)
	}
	if got := portal.questions(); len(got) != 1 {
		t.Errorf("the page's address was asked %q, want one question", got)
	}
}

// TestAnAddressThatIsAlreadyHTTPSIsNotAsked holds the far end of the trigger: a
// configuration on https everywhere has nothing to switch, so the portal is not
// contacted at all - not even to confirm what the reader has already done.
func TestAnAddressThatIsAlreadyHTTPSIsNotAsked(t *testing.T) {
	portal := newTLSPortal(t)
	portal.trust(t)
	cfg := hintConfig(t, "https://"+portal.hostPort()+"/", "https://"+portal.hostPort()+"/eportal/")

	out := captureStderr(t, func() { hintAboutHTTPS(cfg) })

	if out != "" {
		t.Errorf("an https configuration wrote:\n%s\nwant silence: there is nothing to recommend", out)
	}
	if got := portal.dials(); got != 0 {
		t.Errorf("the portal was dialled %d time(s), want none for a configuration that is already https", got)
	}
}

// TestNoAddressThatCannotBeReadIsAsked covers the configurations that name no host
// to ask: nothing written down, lines with no scheme, a scheme this program does not
// use, a host that is not there, a port that is not a number. Each of them is a
// configuration the settings page can correct, and none of them is a reason for this
// program to go looking for a portal at an address it made up.
func TestNoAddressThatCannotBeReadIsAsked(t *testing.T) {
	for _, c := range []struct{ page, login string }{
		{"", ""},
		{"   ", "10.9.1.3:801/eportal/"},
		{"ftp://10.9.1.3/", "ftp://10.9.1.3/eportal/"},
		{"http://", "http://"},
		{"//10.9.1.3/", "//10.9.1.3/eportal/"},
		{"http://10.9.1.3:notaport/", "http://10.9.1.3:notaport/eportal/"},
		{"http://10.9.1.3:78 1/", "http://10.9.1.3:78 1/eportal/"},
	} {
		t.Run(c.page+"|"+c.login, func(t *testing.T) {
			distrusted(t)
			cfg := hintConfig(t, c.page, c.login)
			if finding, ok := httpsFindingFor(cfg); ok {
				t.Fatalf("%q with the login at %q produced the question %q, want no question: it names no host to ask",
					c.page, c.login, finding.target)
			}
			if out := captureStderr(t, func() { hintAboutHTTPS(cfg) }); out != "" {
				t.Errorf("%q with the login at %q wrote:\n%s\nwant silence", c.page, c.login, out)
			}
		})
	}
}

// TestAPageThatCannotBeReadDoesNotSilenceTheLogin is the trigger's other edge: an
// unreadable page says nothing about the login, and the login is where the password
// goes. A page whose text cannot be parsed must not take the hint away from a reader
// whose credentials are still on http.
func TestAPageThatCannotBeReadDoesNotSilenceTheLogin(t *testing.T) {
	portal := newTLSPortal(t)
	portal.trust(t)
	answered := "https://" + portal.hostPort() + "/"
	cfg := hintConfig(t, "10.9.1.3:801/eportal/", "http://"+portal.hostPort()+"/eportal/")

	out := captureStderr(t, func() { hintAboutHTTPS(cfg) })

	lines := warningLines(out)
	if len(lines) != 1 {
		t.Fatalf("an unreadable page with a login on http wrote %d warning(s):\n%s", len(lines), out)
	}
	if !strings.Contains(lines[0], answered) || !strings.Contains(lines[0], "still http: eportalUrl") {
		t.Errorf("the line does not name the login's address and setting:\n%s", lines[0])
	}
	if got := portal.questions(); len(got) != 1 {
		t.Errorf("the login's address was asked %q, want one question", got)
	}
}

// TestTheQuestionIsAskedAtTheAddressTheLineIsAbout holds the whole derivation to one
// table: the address that is asked is the address the line advises changing, on that
// address's own host and port, and the setting it was read from is in the list the
// line names. The two are the same decision, which is why they are asserted together
// - an advice and its trigger that come from two readings of the configuration can
// disagree, and that is exactly the shape the first version of this had.
func TestTheQuestionIsAskedAtTheAddressTheLineIsAbout(t *testing.T) {
	cases := []struct {
		name        string
		page        string
		login       string
		wantTarget  string
		wantStill   string
		wantFrom    string
		wantCreds   bool
		wantFinding bool
	}{
		{
			// The configuration this program ships with: the page on 80, the eportal
			// on 801, and 801 is where the password goes.
			name:        "the campus configuration",
			page:        "http://10.9.1.3/",
			login:       "http://10.9.1.3:801/eportal/",
			wantTarget:  "https://10.9.1.3:801/",
			wantStill:   "portalBaseUrl and eportalUrl",
			wantFrom:    "eportalUrl",
			wantCreds:   true,
			wantFinding: true,
		},
		{
			// The credentials are the address the line is about even when they are on
			// another machine: that is where the password is sent.
			name:        "a login on another machine",
			page:        "http://10.9.1.3:8080/",
			login:       "http://login.example:9000/eportal/",
			wantTarget:  "https://login.example:9000/",
			wantStill:   "portalBaseUrl and eportalUrl",
			wantFrom:    "eportalUrl",
			wantCreds:   true,
			wantFinding: true,
		},
		{
			name:        "a page on https and a login on http",
			page:        "https://10.9.1.3/",
			login:       "http://10.9.1.3:801/eportal/",
			wantTarget:  "https://10.9.1.3:801/",
			wantStill:   "eportalUrl",
			wantFrom:    "eportalUrl",
			wantCreds:   true,
			wantFinding: true,
		},
		{
			name:        "the port http already means",
			page:        "http://10.9.1.3:80/",
			login:       "http://10.9.1.3:80/eportal/",
			wantTarget:  "https://10.9.1.3/",
			wantStill:   "portalBaseUrl and eportalUrl",
			wantFrom:    "eportalUrl",
			wantCreds:   true,
			wantFinding: true,
		},
		{
			name:        "a login with no port of its own",
			page:        "http://10.9.1.3:8080/",
			login:       "http://10.9.1.3/eportal/",
			wantTarget:  "https://10.9.1.3/",
			wantStill:   "portalBaseUrl and eportalUrl",
			wantFrom:    "eportalUrl",
			wantCreds:   true,
			wantFinding: true,
		},
		{
			// The login is https, so the page is what is left: its own port, not the
			// login's, and the list says so.
			name:        "a login on https with the page on http",
			page:        "http://10.9.1.3:8080/",
			login:       "https://login.example:9000/eportal/",
			wantTarget:  "https://10.9.1.3:8080/",
			wantStill:   "portalBaseUrl",
			wantFrom:    "portalBaseUrl",
			wantFinding: true,
		},
		{
			name:        "an IPv6 login with a port",
			page:        "http://[::1]/",
			login:       "http://[::1]:801/eportal/",
			wantTarget:  "https://[::1]:801/",
			wantStill:   "portalBaseUrl and eportalUrl",
			wantFrom:    "eportalUrl",
			wantCreds:   true,
			wantFinding: true,
		},
		{
			name:        "an IPv6 page with no port",
			page:        "http://[::1]/",
			login:       "https://[::1]:801/eportal/",
			wantTarget:  "https://[::1]/",
			wantStill:   "portalBaseUrl",
			wantFrom:    "portalBaseUrl",
			wantFinding: true,
		},
		{
			name:       "a path and a query on the login",
			page:       "http://10.9.1.3/",
			login:      "http://10.9.1.3:801/eportal/?a=login",
			wantTarget: "https://10.9.1.3:801/",
			wantStill:  "portalBaseUrl and eportalUrl",
			wantFrom:   "eportalUrl",
			wantCreds:  true,

			wantFinding: true,
		},
		{
			name:        "both on https",
			page:        "https://10.9.1.3/",
			login:       "https://10.9.1.3:801/eportal/",
			wantFinding: false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			finding, ok := httpsFindingFor(hintConfig(t, c.page, c.login))
			if ok != c.wantFinding {
				t.Fatalf("%q with the login at %q: question=%v, want %v", c.page, c.login, ok, c.wantFinding)
			}
			if !ok {
				return
			}
			if finding.target != c.wantTarget {
				t.Errorf("%q with the login at %q is asked at %q, want %q", c.page, c.login, finding.target, c.wantTarget)
			}
			if finding.stillHTTP != c.wantStill {
				t.Errorf("%q with the login at %q names %q as still http, want %q", c.page, c.login, finding.stillHTTP, c.wantStill)
			}
			if finding.credentials != c.wantCreds {
				t.Errorf("%q with the login at %q reports credentials=%v, want %v", c.page, c.login, finding.credentials, c.wantCreds)
			}
			if !strings.Contains(finding.stillHTTP, c.wantFrom) {
				t.Errorf("the address that was asked (%q) came from %s, which the line does not name as still http: %q",
					finding.target, c.wantFrom, finding.stillHTTP)
			}
		})
	}
}

// TestAnAnswerSignedByAnUnknownAuthorityIsNotAnHTTPSPortal is the half that keeps
// the sentence true. A portal with a certificate this machine does not trust is not
// one to send a reader to over https: their browser refuses it too, so the advice
// would not work and the claim "https is available" would be a claim about a
// connection that was never verified. It reads as no answer - silence - and the
// question is still asked, so the silence is the certificate's verdict and not a
// skipped question.
func TestAnAnswerSignedByAnUnknownAuthorityIsNotAnHTTPSPortal(t *testing.T) {
	portal := newTLSPortal(t)
	distrusted(t)
	cfg := hintConfig(t, "http://"+portal.hostPort()+"/", "http://"+portal.hostPort()+"/eportal/")

	out := captureStderr(t, func() { hintAboutHTTPS(cfg) })

	if out != "" {
		t.Errorf("an answer nobody can verify wrote:\n%s\nwant silence: there is nothing here the reader could act on", out)
	}
	if got := portal.dials(); got != 1 {
		t.Errorf("the portal was dialled %d time(s), want one: the question has to be asked for the certificate to be what refused it", got)
	}
	if got := portal.questions(); len(got) != 0 {
		t.Errorf("a request got through to the portal as %q, want none: nothing should reach a server whose certificate was refused", got)
	}
}

// TestAPortalThatDoesNotAnswerHTTPSSaysNothingAndGivesUp covers the case the hint
// must never make worse than it was: a host that takes the connection and never
// answers it. That is the ordinary state of a portal with no https service at all,
// and of a network that drops the connection, and the program must not wait on it -
// so the question has a deadline, the deadline is short, and nothing is written when
// it runs out.
func TestAPortalThatDoesNotAnswerHTTPSSaysNothingAndGivesUp(t *testing.T) {
	if httpsHintTimeout > 2*time.Second {
		t.Errorf("the question is given %s, want no more than 2s: a start must not spend more than that on a hint", httpsHintTimeout)
	}
	silent := newHeldListener(t)
	cfg := hintConfig(t, "http://"+silent.hostPort()+"/", "http://"+silent.hostPort()+"/eportal/")

	var asked time.Duration
	out := captureStderr(t, func() {
		done := make(chan struct{})
		start := time.Now()
		go func() {
			defer close(done)
			hintAboutHTTPS(cfg)
		}()
		select {
		case <-done:
			asked = time.Since(start)
		case <-time.After(httpsHintTimeout + 3*time.Second):
			// Not t.Fatal: that would leave stderr pointed at the pipe this test
			// would never read, and every later test would write into it.
			t.Errorf("the question was still waiting after %s, want it given up on at %s",
				httpsHintTimeout+3*time.Second, httpsHintTimeout)
		}
	})

	if out != "" {
		t.Errorf("a host that never answered wrote:\n%s\nwant silence: there is no answer to report", out)
	}
	if asked > httpsHintTimeout+time.Second {
		t.Errorf("the question took %s, want no more than %s", asked, httpsHintTimeout)
	}
}

// TestAnAnswerThatRedirectsElsewhereIsStillOneQuestion holds the question to one
// address at the wire: a host that answers https and redirects to a second machine is
// an answer about the first one, and following the redirect would ask the second a
// question this configuration says nothing about - a machine the reader was never
// told to change.
func TestAnAnswerThatRedirectsElsewhereIsStillOneQuestion(t *testing.T) {
	portal := newTLSPortal(t)
	portal.trust(t)
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("the question followed a redirect to another host: %s %s", r.Host, r.URL.RequestURI())
	}))
	defer elsewhere.Close()
	portal.mu.Lock()
	portal.redirect = elsewhere.URL + "/eportal/"
	portal.mu.Unlock()

	cfg := hintConfig(t, "http://"+portal.hostPort()+"/", "http://"+portal.hostPort()+"/eportal/")
	out := captureStderr(t, func() { hintAboutHTTPS(cfg) })

	if len(warningLines(out)) != 1 {
		t.Fatalf("a portal that answered and redirected wrote %d warning(s):\n%s", len(warningLines(out)), out)
	}
	if got := portal.questions(); len(got) != 1 {
		t.Errorf("the portal was asked %q, want one question", got)
	}
}

// TestTheStartOfARunAsksWhetherThePortalAnswersHTTPS holds the question to the run
// it is about: it is asked when the check loop starts, once, and reaching the portal
// is what proves the line came from a start and not from a test of the sentence
// alone. A start that no longer asks it leaves the reader with the warning they
// cannot act on - none.
func TestTheStartOfARunAsksWhetherThePortalAnswersHTTPS(t *testing.T) {
	logging.Log.Init(t.TempDir(), true)
	t.Cleanup(logging.Log.CloseFile)

	portal := newTLSPortal(t)
	portal.trust(t)
	cfg := hintConfig(t, "http://"+portal.hostPort()+"/", "http://"+portal.hostPort()+"/eportal/")

	state := New(cfg)
	t.Cleanup(state.Stop)
	state.Start()

	lines := waitForLogLines(t, logging.Log.Path(), "the portal host also answers https", 10*time.Second)
	if len(lines) != 1 {
		t.Fatalf("the start wrote %d line(s) about https, want one:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	if got := portal.questions(); len(got) != 1 {
		t.Errorf("the portal was asked %q, want one question", got)
	}
}

// TestTheStartDoesNotWaitForTheAnswer holds the start to its budget: the question is
// a hint, so the loop starts while it is still being asked. The host here takes the
// connection and never answers, which is the shape of every portal with no https
// service and every network that drops the connection - a start that waited would
// spend the whole deadline before doing what the program is for.
func TestTheStartDoesNotWaitForTheAnswer(t *testing.T) {
	silent := newHeldListener(t)
	cfg := hintConfig(t, "http://"+silent.hostPort()+"/", "http://"+silent.hostPort()+"/eportal/")

	state := New(cfg)
	t.Cleanup(state.Stop)

	start := time.Now()
	state.Start()
	waited := time.Since(start)

	if waited >= httpsHintTimeout/2 {
		t.Errorf("the start waited %s for the question, want less than %s: the question is asked off the goroutine that starts the run",
			waited, httpsHintTimeout/2)
	}
	// The question was in fact asked, and then given up on: waiting for both is also
	// what keeps nothing this test started running past its end, where it would be a
	// connection and a log write in another test's way.
	if !silent.waitForConnection(2 * time.Second) {
		t.Fatal("nothing dialled the portal, want the question asked in the background of the run")
	}
	time.Sleep(httpsHintTimeout)
}

// TestTheQuestionNeverSkipsTheCertificateCheck is the guard on the one shortcut that
// would make every test above pass while the sentence becomes a lie: an answer that
// is accepted because it cannot be verified. Reading the source is deliberate here -
// the shortcut is a field of the TLS configuration, and a test that only drives
// behaviour would accept a code path that sets it while another path does not.
func TestTheQuestionNeverSkipsTheCertificateCheck(t *testing.T) {
	source, err := os.ReadFile("httpshint.go")
	if err != nil {
		t.Fatalf("reading the question: %v", err)
	}
	if strings.Contains(string(source), "InsecureSkipVerify") {
		t.Error("the question can be told to skip the certificate check, so \"this portal answers https\" can be a claim about a connection nobody verified")
	}
}
