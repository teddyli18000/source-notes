package app

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"sdautologin/internal/config"
	"sdautologin/internal/i18n"
	"sdautologin/internal/logging"
	"sdautologin/internal/platform"
	"sdautologin/internal/webui"
)

const (
	settingsIdleTimeout = 15 * time.Minute
	// settingsReadTimeout bounds reading a request. The forms the page sends are
	// small, so a caller still sending one after this long has stopped meaning to.
	settingsReadTimeout = 30 * time.Second
	// settingsMinWriteTimeout is the shortest deadline a reply may have, for a
	// configuration that names no request timeout.
	settingsMinWriteTimeout = 30 * time.Second
	// settingsPortalRequests is how many requests to the portal the longest
	// handler makes: reading the session state is two of them, and the login test
	// reads it, submits one login and reads it again.
	settingsPortalRequests = 6
	logTailLines           = 200
	// sessionCookie is the cookie the page's session is carried in after the
	// address it was opened with has been exchanged for it. It is HttpOnly, so a
	// script cannot read it; the token the page repeats in a header of its own is
	// in the document instead. See startSession and servePage.
	sessionCookie = "sdauth"
)

// writeTimeout is the deadline for writing one reply, counted from the configured
// request timeout: a handler that talks to the portal waits that long per request,
// so a fixed deadline would cut it off.
//
// It is worked out again for every request rather than fixed when the server
// starts: the request timeout is a setting on the page, and a deadline taken from
// the configuration of the day would cut off a reply the reader had just asked to
// be allowed to wait for. See withWriteDeadline.
func writeTimeout(cfg *config.Config) time.Duration {
	d := time.Duration(cfg.HTTPTimeoutSeconds) * settingsPortalRequests * time.Second
	if d < settingsMinWriteTimeout {
		return settingsMinWriteTimeout
	}
	return d
}

// contentSecurityPolicy lets the page load only its own script, stylesheet and
// images and make its own requests. It allows no inline script or style, which
// leaves an injected one nowhere to run.
const contentSecurityPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; " +
	"img-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// Server serves the settings page. The address it is opened with carries a token,
// exchanged for a session cookie before the page is served, so a program not
// handed that address cannot read or change the configuration.
type Server struct {
	state  *AppState
	onQuit func()
	// addr is where to listen, empty for loopback on a port the system picks.
	addr string
	// openExternal hands a file or an address to the desktop for the actions that
	// open something: the configuration file, the log, the portal page. It is a
	// field so a test can read what would be opened without starting a browser.
	openExternal func(string) error
	// autostartState reads the startup entry: whether there is one, and whether
	// that could be found out at all. It is a field so a test can drive an entry
	// that cannot be read, which the machine the tests run on does not have.
	autostartState func() (enabled, known bool)
	// setAutostart writes the startup entry, and answers whether it was written. A
	// field for the same reason autostartState is: the machine a test runs on may
	// take the entry, so the branch that says it did not is driven from here.
	setAutostart func(bool) bool
	// afterStart runs between the two steps open takes: starting the page and
	// taking the token for the address it is served on. It is nil in the
	// program; a test sets it to put a Stop exactly where the race puts one, so
	// the window the retry is there for is reached without waiting on the
	// scheduler.
	afterStart func()

	mu    sync.Mutex
	srv   *http.Server
	url   string
	bound net.Addr
	// entry is the token the address handed to a browser carries. The browser cannot
	// put it in a header, since the first request is one it makes on its own, so it
	// arrives in the address and is exchanged for a cookie before the page is served.
	entry string
	// session is the value of that cookie, made once per run. It is what a request
	// is checked against, so the token in an address is not the one the page keeps
	// using, and nothing the page is left showing carries it.
	//
	// One value per run is enough because nothing outside this page can read it:
	// the cookie is HttpOnly, so no script of any page can, and two guards in front
	// of the handlers keep a page that does not own this origin from making this
	// server answer it (withOrigin), and another account on the machine from
	// connecting at all (peerIsThisUser). What rotates is the entry token in the
	// address, which is the part that is written down where a page can see it.
	session string
	lastHit atomic.Int64
}

// NewServer returns a settings server for state. An empty addr means loopback on a
// port the system picks, up on first use and shut down once idle; a named address
// starts at once and stays up. onQuit runs after the page asks the program to exit.
func NewServer(state *AppState, addr string, onQuit func()) *Server {
	return &Server{state: state, addr: addr, onQuit: onQuit,
		openExternal: platform.OpenExternal, autostartState: platform.AutostartState,
		setAutostart: platform.SetAutostart}
}

// SetOnQuit replaces the callback the page's exit button calls. A run that took
// over the tray's server gives it its own, since the tray's message belongs to a
// window that never got a message loop.
func (s *Server) SetOnQuit(f func()) {
	s.mu.Lock()
	s.onQuit = f
	s.mu.Unlock()
}

// quitCallback is the callback above, read under the lock, so replacing it while
// a request is being served is safe.
func (s *Server) quitCallback() func() {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.onQuit
}

// Addr is the address the settings page is served on, without the token in it.
// It is what a log line may carry: the token lives in the address handed to a
// browser, and nothing else may hold it. Empty until the server is started,
// and false when it is serving on no address at all.
func (s *Server) Addr() (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.url == "" {
		return "", false
	}
	if i := strings.LastIndex(s.url, "/?"); i > 0 {
		return s.url[:i], true
	}
	return s.url, true
}

// URL starts the server on first use and returns the tokenised address.
func (s *Server) URL() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.url != "" {
		return s.url, nil
	}

	addr := s.addr
	onDemand := addr == ""
	if onDemand {
		addr = "127.0.0.1:0"
	}

	entry, err := randomToken()
	if err != nil {
		return "", err
	}
	session, err := randomToken()
	if err != nil {
		return "", err
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return "", fmt.Errorf("listen on %s: %w", addr, err)
	}
	// A loopback address belongs to no user: every account on this machine can
	// connect to it, and a session token another account cannot read is still the
	// only thing in front of the settings. Who is at the other end of a connection
	// is something the kernel can say on some systems, so on a loopback listener
	// each connection from this machine is asked about before it is served - a
	// connection forwarded in from elsewhere is not, since no account here made it.
	// A listener on another address is meant to be reached from elsewhere, where
	// the peer is another machine and there is no local user to ask about.
	served := listener
	if isLoopback(hostName(listener.Addr().String())) {
		served = peerChecked{Listener: listener}
	}

	srv := &http.Server{
		Handler:           s.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       settingsReadTimeout,
		WriteTimeout:      writeTimeout(s.state.Config()),
		IdleTimeout:       2 * time.Minute,
	}
	s.entry, s.session = entry, session
	s.bound = listener.Addr()
	s.url = urlFor(s.bound, entry)
	s.srv = srv
	s.lastHit.Store(time.Now().UnixNano())

	if onDemand {
		// The tray opens the page when it is wanted, so the port is released
		// again once it has gone unused for a while. The address is handed to
		// the browser that opens it and is not written down here: the log
		// outlives the token, and a token kept where logs are collected and
		// copied is a way in that outlives its one opening.
		go s.reapWhenIdle()
	} else {
		if host, _, err := net.SplitHostPort(listener.Addr().String()); err == nil && !isLoopback(host) {
			logging.Log.Warn("the settings page is reachable from the network on %s; the token in its address is the only protection, so keep it on a trusted network or behind a tunnel", listener.Addr())
		}
		// Nothing opens this one by itself: it is meant for a machine with no
		// tray, so the address goes to the console, which is where the person who
		// asked for the page is reading. The log file would keep the token past
		// its one opening and travel with every log that is copied or collected.
		logging.Log.Info("settings page for remote management on %s, staying up until the program stops", s.bound.String())
		fmt.Fprintf(os.Stderr, "settings page for remote management: open %s (good for one opening; it is replaced after each one)\n", s.url)
	}

	// The local srv is what this goroutine serves on: Stop clears the field, so
	// reading it from here would race with a shutdown right after the start.
	go func() {
		if err := srv.Serve(served); err != nil && err != http.ErrServerClosed {
			logging.Log.Error("settings service stopped: %v", err)
		}
	}()

	return s.url, nil
}

// errNotServing says the page has no listener, so there is no address to be
// served at and no token can be made for one.
var errNotServing = errors.New("the settings page is not being served")

// rollEntry makes a new token for the address handed to a browser, so the one
// before it stops working: an address that was seen, logged or left in a
// history opens the page once and no more. The new address goes to the log.
//
// A server with no listener has no address to make one for, so it refuses with
// errNotServing rather than build one out of a listener that has been cleared.
// The check is taken in the lock that guards the write it is about, so a Stop
// cannot slip between them and leave a token with nothing behind it.
func (s *Server) rollEntry() (string, error) {
	entry, err := randomToken()
	if err != nil {
		return "", err
	}

	s.mu.Lock()
	if s.bound == nil {
		s.mu.Unlock()
		return "", errNotServing
	}
	s.entry = entry
	s.url = urlFor(s.bound, entry)
	url := s.url
	bound := s.bound
	s.mu.Unlock()

	// The address carries the one time token and the log outlives it, so the
	// port is what is written down. A reader who needs the address is handed it
	// where it is used: by the tray, or by the browser this run opens.
	logging.Log.Info("settings page on %s", bound.String())
	return url, nil
}

// urlFor builds the address to hand to a browser out of the address the server
// bound.
func urlFor(addr net.Addr, token string) string {
	host, port, err := net.SplitHostPort(addr.String())
	if err != nil {
		host, port = addr.String(), ""
	}
	host = hostForURL(host)
	if strings.Contains(host, ":") {
		// An IPv6 literal needs brackets in a URL.
		host = "[" + host + "]"
	}
	return fmt.Sprintf("http://%s:%s/?token=%s", host, port, token)
}

// hostForURL picks the host to put in that address. A listener on every interface
// has no useful host of its own, so the loopback address is used; an operator
// reaching the page from elsewhere replaces it with this machine's address.
func hostForURL(host string) string {
	switch host {
	case "", "0.0.0.0", "::":
		return "127.0.0.1"
	}
	return host
}

// isLoopback reports whether host names this machine only.
func isLoopback(host string) bool {
	if host == "" {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return strings.EqualFold(host, "localhost")
}

// peerUIDWanted is the uid a connection to a loopback settings listener has to
// come from: this process's own. It is set once, at start, but a test names
// another uid to watch a connection of its own be turned away - the only way to
// see this check decide anything on a machine where every process runs as one
// user - so it is written from a second goroutine as well and has to be an
// atomic.
var peerUIDWanted atomic.Uint32

func init() { peerUIDWanted.Store(uint32(os.Getuid())) }

// peerChecked is the listener of a loopback settings page. A connection that came
// from this machine and whose peer is not one of its users - or whose user the
// kernel will not name - is closed before a request is read from it, and the
// accept loop carries on with the next one. Any error Accept returns ends it,
// which is what a closed listener reports, so shutting the page down ends this
// exactly as it ends a plain listener.
type peerChecked struct{ net.Listener }

func (l peerChecked) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if peerIsThisUser(conn) {
			return conn, nil
		}
		_ = conn.Close()
	}
}

// peerIsLocalAddress reports whether an address is one of this machine's own
// loopback addresses, which is the only kind of peer a uid on this machine says
// anything about. The mapped form a dual-stack listener reports for an IPv4
// client - ::ffff:127.0.0.1 - is the address 127.0.0.1, and net.IP.IsLoopback
// answers for it because it looks at the four-byte form first.
func peerIsLocalAddress(addr net.Addr) bool {
	if addr == nil {
		return false
	}
	host, _, err := net.SplitHostPort(addr.String())
	if err != nil {
		host = addr.String()
	}
	ip := net.ParseIP(strings.TrimSuffix(strings.TrimPrefix(host, "["), "]"))
	if ip == nil {
		// A name, a link-local address with a zone, or something this program
		// cannot read: none of them is a way of naming this machine's loopback.
		return false
	}
	return ip.IsLoopback()
}

// peerUIDAllowed reports whether a peer running as uid may be served. The uid has
// to be this user's, or root's. Root is not an account here in the sense this
// check is about: it reads the configuration file and the log without the page, so
// refusing its connections gains nothing - and it costs the page, because the
// forwarders the page is normally reached through run as root. That was measured
// rather than assumed: a browser on the Windows side of WSL2 reaching a listener
// on 127.0.0.1 inside the distribution arrives from 127.0.0.1 with uid 0, and
// docker-proxy and sshd are the same shape. Another account's uid is what the
// check is for, and it is refused.
func peerUIDAllowed(uid uint32) bool {
	return uid == peerUIDWanted.Load() || uid == 0
}

// peerIsThisUser reports whether a connection to the settings page may be served.
// A peer on this machine has to run as this user: the kernel is asked rather than
// the peer, and a peer it will not name is refused, since this page changes the
// configuration, opens the log and can submit a stored password to a portal, so
// another account here has no business reading it.
//
// A uid is this machine's word about a process on this machine, so that is all it
// is asked about. A connection whose peer is not a loopback address did not come
// from an account here: the forwarder that carried it may keep the client's own
// address, as `docker run -p` does on its DNAT path, and the uid on such a
// connection is the forwarder's, which says nothing about the person at the
// browser. Serving it is what keeps the page usable through a forwarder, and the
// session token is what stands in front of it there. A forwarder that presents
// itself as a loopback peer is the other case: its uid is checked, which is why
// peerUIDAllowed serves root.
//
// A system that cannot name the user at the other end of a TCP connection serves
// the connection instead, since refusing what cannot be checked would refuse
// every request there: Windows has no equivalent of SO_PEERCRED, and on Darwin
// the peer credentials are a property of a unix socket only. The session token
// is what stands in front of the page there, as it did before this check.
func peerIsThisUser(conn net.Conn) bool {
	if !platform.TCPPeerUIDAvailable() {
		return true
	}
	if !peerIsLocalAddress(conn.RemoteAddr()) {
		return true
	}
	uid, known := platform.TCPPeerUID(conn)
	if !known {
		logging.Log.Warn("the kernel would not name the user at the other end of a connection to the settings page; refusing it")
		return false
	}
	if !peerUIDAllowed(uid) {
		logging.Log.Warn("refusing a connection to the settings page from uid %d, which is neither this user nor root", uid)
		return false
	}
	return true
}

// OpenURL starts the server if needed and hands the address to the browser.
func (s *Server) OpenURL() (string, error) {
	return s.open(platform.OpenExternal)
}

// OpenAppWindow starts the server if needed and hands the address to a browser
// window that has none of the browser chrome, so the settings page looks like an
// application of its own. See platform.OpenAppWindow for what it falls back to.
func (s *Server) OpenAppWindow() (string, platform.WindowMode, error) {
	// The mode is part of the answer: a window of its own was asked for, and the
	// caller is the only one that can tell the person when a tab came back
	// instead. The log says it either way.
	var mode platform.WindowMode
	url, err := s.open(func(target string) error {
		var openErr error
		mode, openErr = platform.OpenAppWindowMode(target)
		return openErr
	})
	return url, mode, err
}

// OpenOwnWindow starts the server if needed and shows the page in a window this
// program draws itself, with no browser involved at all. It is what a click on the
// tray icon asks for in a build that carries one; the mode comes back because a
// caller may have to say where the page ended up, and the log says it either way.
func (s *Server) OpenOwnWindow() (string, platform.WindowMode, error) {
	var mode platform.WindowMode
	url, err := s.open(func(target string) error {
		var openErr error
		mode, openErr = platform.OpenOwnWindowMode(target)
		return openErr
	})
	return url, mode, err
}

// open serves the page and hands the address to opener, and every opening gets an
// address of its own: this spends the one handed out last time. The address comes
// back even when opening it failed, so the caller can show it to the user.
//
// A page that a Stop took away between the start and the token is started again
// once: opening the page is asking for it to be served, and the tray hands this
// to a menu a person clicks whenever they like.
func (s *Server) open(opener func(string) error) (string, error) {
	if _, err := s.URL(); err != nil {
		return "", err
	}
	if after := s.afterStart; after != nil {
		after()
	}
	url, err := s.rollEntry()
	if errors.Is(err, errNotServing) {
		// A Stop that lands between starting the page and taking the token for
		// it leaves that token with no listener behind it. Opening the page is
		// asking for it to be served, so it is started once more and the token
		// taken again; a second failure is a real one and comes back as it is.
		if _, startErr := s.URL(); startErr != nil {
			return "", startErr
		}
		url, err = s.rollEntry()
	}
	if err != nil {
		return "", err
	}
	if err := opener(url); err != nil {
		logging.Log.Warn("opening the settings page: %v", err)
		return url, err
	}
	return url, nil
}

func (s *Server) Stop() {
	s.mu.Lock()
	srv := s.srv
	s.srv, s.url, s.bound, s.entry, s.session = nil, "", nil, "", ""
	s.mu.Unlock()
	if srv != nil {
		_ = srv.Close()
		logging.Log.Debug("settings service stopped")
	}
}

// reapWhenIdle releases the port once the page has gone unused for a while, so
// the process does not keep a socket and a UI thread around forever.
func (s *Server) reapWhenIdle() {
	for {
		time.Sleep(time.Minute)
		last := time.Unix(0, s.lastHit.Load())
		if time.Since(last) < settingsIdleTimeout {
			continue
		}
		s.mu.Lock()
		active := s.url != ""
		s.mu.Unlock()
		if active {
			logging.Log.Info("settings page idle for %s, shutting the service down", settingsIdleTimeout)
			s.Stop()
		}
		return
	}
}

func randomToken() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// routes wires the handlers and puts the security headers in front of them.
func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleIndex)
	mux.Handle("/static/", s.assets())
	mux.HandleFunc("/api/bootstrap", s.handleBootstrap)
	mux.HandleFunc("/api/status", s.handleStatus)
	mux.HandleFunc("/api/config", s.handleConfig)
	mux.HandleFunc("/api/action", s.handleAction)
	// The deadline is set outside the headers, so that every answer carries one:
	// a refusal and a missing address are written by the same connections as a
	// page, and a caller that stops reading holds one of them just as long. The
	// host is checked inside them, so a name this server does not answer to is
	// refused before any handler sees the request, and so is a request that says
	// it came from somewhere else.
	return s.withWriteDeadline(s.withHeaders(s.withHost(s.withOrigin(mux))))
}

// withWriteDeadline gives every reply the deadline the configuration in force
// asks for, counted from the moment the request arrived.
//
// The deadline is set here rather than left to the server's WriteTimeout because
// that one is read when the server starts. The request timeout can be changed
// from the page, and a copy that kept the deadline of its first configuration
// would either cut off a reply it had just been told to wait for, or hold a
// connection open for a wait nobody asked for any more.
func (s *Server) withWriteDeadline(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The controller is how a handler reaches the connection's deadline: the
		// interface it is given does not carry one. A connection that cannot take
		// one is one that is already gone, and answering it is the caller's
		// business rather than a reason to refuse here.
		if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(writeTimeout(s.state.Config()))); err != nil {
			logging.Log.Debug("no reply deadline for %s %s: %v", r.Method, r.URL.Path, err)
		}
		next.ServeHTTP(w, r)
	})
}

// assets serves the page's own files: its script, its stylesheet and the mark.
// They are served through the same check as everything else, so the session the
// address was exchanged for is what reads them. The files hold no secret, but
// they are the page, and a page served to a program that never opened the
// address is one it can read, copy or hang a frame around. A browser has the
// cookie by the time it asks for them: the markup that names them is served
// after the exchange, on the same origin.
func (s *Server) assets() http.Handler {
	files := http.StripPrefix("/static/", http.FileServer(http.FS(webui.Assets())))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.authorised(r) {
			http.Error(w, "invalid or missing token", http.StatusForbidden)
			return
		}
		// The document is served by handleIndex alone, which puts this run's session
		// in it. The file server would hand the same file out without one, and that is
		// the page servePage refuses to serve: every change made on it would be
		// refused, with nothing on screen to say why.
		if r.URL.Path == "/static/" || strings.HasSuffix(r.URL.Path, "/index.html") {
			http.NotFound(w, r)
			return
		}
		// The files are part of the executable, so nothing may be kept: a page from
		// a cache would be paired with the API of a different build. What the markup
		// is served with says the same, and this is the way the script and the
		// stylesheet are read.
		w.Header().Set("Cache-Control", "no-store")
		files.ServeHTTP(w, r)
	})
}

// withHeaders puts the headers on before the handler runs, refusals included: a
// caller without the token reads one of those. The headers keep the tokenised
// address out of a Referer and the page unframed; the policy names what it loads.
func (s *Server) withHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// withHost refuses a request whose Host header does not name this machine, so that a
// page served from another name — one a browser was made to resolve to 127.0.0.1 —
// cannot reach this server as an origin of its own. Without it the protection is
// only what the browser does with a cookie, which is a property of the page and not
// of this server.
func (s *Server) withHost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.hostAllowed(r.Host) {
			logging.Log.Debug("refusing %s %s: the Host header %q does not name this machine", r.Method, r.URL.Path, r.Host)
			http.Error(w, "invalid host", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// hostAllowed reports whether a request may be answered under the Host header it
// carries: the loopback address this page is served on, the address the listener was
// bound to, or — for a listener on every interface — an address written as an IP
// literal, which is what an operator reaching the page from another machine sends and
// what a name a rebinding page owns is not.
func (s *Server) hostAllowed(hostPort string) bool {
	host := hostName(hostPort)
	if host == "" {
		// A browser always sends one, so a request without one is not the page.
		return false
	}
	if isLoopback(host) {
		return true
	}
	s.mu.Lock()
	bound := s.bound
	s.mu.Unlock()
	if bound == nil {
		// No listener, so nothing is being served here and a Host header that
		// cannot be checked against one is refused. Answering true instead switched
		// the rebinding check off for everything that reached the chain once the
		// listener was gone, which is a fail-open no caller asked for.
		return false
	}
	boundHost := hostName(bound.String())
	if strings.EqualFold(boundHost, host) {
		return true
	}
	if isWildcardHost(boundHost) {
		return net.ParseIP(host) != nil
	}
	return false
}

// hostName is the host part of a Host header or of a listener address, with the port
// and the brackets an IPv6 literal is written with taken off.
func hostName(hostPort string) string {
	host := strings.TrimSpace(hostPort)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
}

// isWildcardHost reports whether a listener address names every interface.
func isWildcardHost(host string) bool {
	switch host {
	case "", "0.0.0.0", "::":
		return true
	}
	return false
}

// withOrigin refuses a request that says it came from somewhere else than this
// page. A browser does not keep one port of 127.0.0.1 apart from another: a page
// served on any other port of the loopback address is the same site, so it is
// handed this server's session cookie by the jar and can drive every endpoint the
// page can. The cookie alone therefore proves that a browser was opened on this
// page once, not that the request came from it.
//
// Two headers say where a request came from, and a script cannot forge either:
// the browser sets them and they are on the list of names a page may not write.
// Sec-Fetch-Site is what a page's own fetches carry as same-origin, and what a
// page of another origin carries as same-site or cross-site; Origin names the
// origin of a request that carries it at all, which is every POST a browser
// makes. A caller that sends neither - curl, a test, a browser too old for the
// fetch metadata - is let through here, and the session check behind this is
// what stops it.
func (s *Server) withOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && !siteIsOurOwn(site, r) {
			logging.Log.Debug("refusing %s %s: Sec-Fetch-Site is %q, so the request was not this page's own",
				r.Method, r.URL.Path, site)
			http.Error(w, "invalid origin", http.StatusForbidden)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && !s.originAllowed(origin) {
			logging.Log.Debug("refusing %s %s: Origin is %q, which is not this page's address",
				r.Method, r.URL.Path, origin)
			http.Error(w, "invalid origin", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// siteIsOurOwn reports whether a Sec-Fetch-Site value describes a request this
// page made. same-origin is the page's own fetch. none is what a browser sends
// for a navigation it made because it was asked to - the address handed to a
// browser is opened by the browser itself, and there is no page behind that
// request, so no other site can be behind it either: a page that sends the
// browser somewhere is same-site or cross-site, and both are refused.
func siteIsOurOwn(site string, r *http.Request) bool {
	if site == "same-origin" {
		return true
	}
	return site == "none" && r.Header.Get("Sec-Fetch-Mode") == "navigate"
}

// originAllowed reports whether an Origin header names this server itself: the
// scheme this page is served with, the port this listener was bound to, and a
// host that is this listener's own address. Anything else - another port, another
// name, another scheme, the opaque "null" - is another origin.
func (s *Server) originAllowed(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" || u.User != nil {
		return false
	}
	if u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		// An origin is a scheme, a host and a port, and nothing else.
		return false
	}
	host, port, err := net.SplitHostPort(u.Host)
	if err != nil {
		return false
	}

	s.mu.Lock()
	bound := s.bound
	s.mu.Unlock()
	if bound == nil {
		return false
	}
	boundHost, boundPort, err := net.SplitHostPort(bound.String())
	if err != nil || port != boundPort {
		return false
	}
	host, boundHost = hostName(host), hostName(boundHost)
	switch {
	case isWildcardHost(boundHost):
		// Every address of this machine is the page, and the origin names the one
		// the browser reached it on. A name is still refused: a name this server
		// does not answer to is what a rebinding page sends.
		return net.ParseIP(host) != nil
	case strings.EqualFold(host, boundHost):
		return true
	default:
		// The page is on a loopback address and the browser named another way of
		// writing the same one, such as localhost for 127.0.0.1.
		return isLoopback(host) && isLoopback(boundHost)
	}
}

// authorised reports whether a request may go through. The session cookie
// authenticates it; a write also carries the value in a header, which a page from
// another site cannot set without this server agreeing to a cross site request.
func (s *Server) authorised(r *http.Request) bool {
	s.lastHit.Store(time.Now().UnixNano())
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		// The three ways a request is refused are told apart here: which one it was
		// distinguishes a page left from an earlier run from one not sending the header.
		logging.Log.Debug("refusing %s %s: no session cookie, so the page was not opened from an address of this run",
			r.Method, r.URL.Path)
		return false
	}
	s.mu.Lock()
	session := s.session
	s.mu.Unlock()
	if !tokenEqual(cookie.Value, session) {
		logging.Log.Debug("refusing %s %s: the session cookie is not the one this run handed out",
			r.Method, r.URL.Path)
		return false
	}
	if r.Method == http.MethodGet {
		return true
	}
	if !tokenEqual(r.Header.Get("X-Auth-Token"), session) {
		logging.Log.Debug("refusing %s %s: the cookie was sent without the token header a change has to carry",
			r.Method, r.URL.Path)
		return false
	}
	return true
}

// tokenEqual compares tokens in constant time, so the token cannot be read off the
// reply time. A token that was never made matches nothing, empty strings included.
// A length mismatch is answered at once, since every token is the same length.
func tokenEqual(got, want string) bool {
	if want == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	// The address the page was opened with carries a token, because the first request
	// of a navigation is one the browser makes on its own and cannot put anything in a
	// header. That token buys the session cookie here, and the browser is sent on
	// without it, so the address bar and the history carry no token.
	s.mu.Lock()
	entry := s.entry
	s.mu.Unlock()
	if tokenEqual(r.URL.Query().Get("token"), entry) {
		s.startSession(w)
		return
	}
	if !s.authorised(r) {
		http.Error(w, "invalid or missing token", http.StatusForbidden)
		return
	}
	s.servePage(w, r)
}

// servePage writes index.html with this run's session in it.
//
// The session is served to the page rather than left for it to read: the cookie
// is HttpOnly, so no script can read it, and the page has to repeat the token in
// X-Auth-Token for anything that changes. A meta tag in the document is the way
// in that is left - it is written into the reply, so a page that is not served
// behind a session never carries one, and a page of another origin cannot read
// this one's document because the browser does not let it.
func (s *Server) servePage(w http.ResponseWriter, r *http.Request) {
	data, err := fs.ReadFile(webui.Assets(), "index.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	s.mu.Lock()
	session := s.session
	s.mu.Unlock()
	if session == "" {
		http.Error(w, "invalid or missing token", http.StatusForbidden)
		return
	}
	// A token this program made is hex, so the escaping changes nothing today; it
	// is here so that the one place a secret is written into a document cannot
	// become an injection if it ever stops being hex.
	tag := fmt.Sprintf("<meta name=\"sdauth\" content=\"%s\">", html.EscapeString(session))
	page := strings.Replace(string(data), "<head>", "<head>\n"+tag, 1)
	if !strings.Contains(page, tag) {
		// The page and the script that reads it agree on this tag; a page served
		// without one is a page whose every change would be refused, so it is not
		// served at all.
		logging.Log.Error("the settings page could not be given its session: index.html has no <head>")
		http.Error(w, "the page cannot be served", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(page))
}

// startSession hands the browser the cookie the rest of the session is checked
// against, and sends it back to the page without the token it arrived with: the
// used address is spent and the next one made, so the page can be opened again.
func (s *Server) startSession(w http.ResponseWriter) {
	s.mu.Lock()
	session := s.session
	s.mu.Unlock()
	if _, err := s.rollEntry(); err != nil {
		// The address that was used stays valid in that case, and saying so is
		// better than a page that cannot be opened again.
		logging.Log.Warn("making the next settings address: %v", err)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    session,
		Path:     "/",
		SameSite: http.SameSiteStrictMode,
		// Not Secure, since the server speaks plain http on a loopback address and
		// a browser would drop a Secure cookie. HttpOnly, so no script reads it:
		// the token the page repeats in X-Auth-Token is served to it in the
		// document instead (see servePage). A cookie a page can read is a cookie
		// every page served from any port of 127.0.0.1 can read, since a browser
		// does not keep one port apart from another.
		HttpOnly: true,
	})
	w.Header().Set("Location", "/")
	w.WriteHeader(http.StatusSeeOther)
}

func (s *Server) handleBootstrap(w http.ResponseWriter, r *http.Request) {
	if !s.authorised(r) {
		http.Error(w, "invalid or missing token", http.StatusForbidden)
		return
	}
	cfg := s.state.Config()
	lang := i18n.Lang(r.URL.Query().Get("lang"))
	if lang != i18n.LangZH && lang != i18n.LangEN {
		lang = i18n.CurrentLang()
	}
	writeJSON(w, map[string]any{
		"version":     FullVersion(),
		"repo":        Repo,
		"platform":    PlatformName(),
		"lang":        string(lang),
		"langSetting": cfg.Language,
		"i18n":        i18n.ALL(lang),
		"config":      pageConfig(cfg),
		"operators":   config.Operators,
		"status":      statusPayload(s.state.Snapshot()),
		"autostart":   s.autostartPayload(),
		"configured":  cfg.HasAccounts(),
		"paths": map[string]string{
			"config": cfg.Path(),
			"log":    logging.Log.Path(),
		},
	})
}

// pageConfig masks the configuration for the settings page: each stored password
// is replaced by where it comes from, so the secret stays in the process. Every
// answer that carries it to the page comes through here, the reload included.
func pageConfig(cfg *config.Config) *config.Config {
	out := cfg.Clone()
	for i := range out.Accounts {
		// A password in memory with no source recorded came from this file.
		source := out.Accounts[i].PasswordSource
		if source == "" && out.Accounts[i].Password != "" {
			source = config.SourceConfig
		}
		// One in this file does not survive a save with the passwords turned off,
		// and the page saying it is there is a promise the next start breaks. One
		// read from a password file is kept, since that switch does not govern it.
		if !out.RememberPassword && source == config.SourceConfig {
			source = ""
		}
		out.Accounts[i].PasswordSource = source
		out.Accounts[i].Password = ""
	}
	return out
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if !s.authorised(r) {
		http.Error(w, "invalid or missing token", http.StatusForbidden)
		return
	}
	writeJSON(w, map[string]any{
		"status":    statusPayload(s.state.Snapshot()),
		"autostart": s.autostartPayload(),
	})
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	if !s.authorised(r) {
		http.Error(w, "invalid or missing token", http.StatusForbidden)
		return
	}

	// The request carries the whole configuration back, so it is decoded onto a
	// copy: a request refused below must not have written into the running
	// configuration. What came from a password file is taken out of that copy, so
	// that a password the reader did not type can be told from one they did.
	// A page from another site can post the three content types a form is allowed to
	// use without asking this server first, and none of them is this one. A request
	// that names no type at all is taken: a form cannot make one, and the page always
	// says what it sends.
	if contentType := r.Header.Get("Content-Type"); contentType != "" {
		mediaType, _, err := mime.ParseMediaType(contentType)
		if err != nil || (mediaType != "application/json" && !strings.HasSuffix(mediaType, "+json")) {
			logging.Log.Warn("the settings page sent a configuration as %q, which is not JSON", contentType)
			writeJSONStatus(w, http.StatusUnsupportedMediaType, refusalFields("err.badRequest"))
			return
		}
	}

	next := s.state.Config().PageBase()
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	// A field this program does not know is a request that does not match this
	// version of the page, and refusing it keeps one from naming a setting this
	// program keeps for itself.
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(next); err != nil {
		logging.Log.Warn("the settings page sent a configuration that could not be read: %v", err)
		writeJSONStatus(w, http.StatusBadRequest, refusalFields("err.badRequest"))
		return
	}
	// The version of the file is this program's own word about the file, never the
	// request's: it is what says whether this build may write over the file at all.
	// A request that carries one is decoded (a key this program does not know is
	// refused, and this is one it does) and then put back to the version the
	// running configuration came from, the way a password's source is. What is
	// written stays this build's version: marshal sets it on the copy Save writes.
	next.SchemaVersion = s.state.Config().SchemaVersion
	// Where a password came from is this program's own word about an entry, never the
	// request's, so every source a request carried is cleared here. What the page did
	// not type is filled in again from the configuration that is running by
	// ReconcilePasswords, which puts the label that entry had back on with it.
	for i := range next.Accounts {
		next.Accounts[i].PasswordSource = ""
	}
	// The page is never given a stored password, so an account sent back with that
	// field empty means keep the one that is there, and a typed password wins. The
	// file may have been changed by the same request, so where each password comes
	// from is worked out again from what the request now names.
	if notice := next.ReconcilePasswords(s.state.Config()); notice != "" {
		logging.Log.Warn("%s", notice)
	}
	if errs := next.Validate(); len(errs) > 0 {
		// The field paths of the refusal go to the log, since the page shows them next
		// to the inputs: accounts.0.password says a password is missing, and no value
		// of that field is written with it.
		logging.Log.Warn("the settings page's configuration was refused: %s", describeErrors(errs))
		// A number outside the range this program can use is the one refusal that used
		// to be a success: normalize repairs such a value, so the save wrote a number
		// the reader never typed and the page was told it had been saved. It is
		// answered as a save that did not happen - 500, with the key in error, the way
		// the command line refuses the same value with its own status - and the field
		// paths go in errors as well, since that is the shape this page puts next to
		// the inputs: the wording would otherwise reach the reader as a whole save that
		// failed. See valueRangeKeys.
		if key := valueRangeKey(errs); key != "" {
			writeJSONStatus(w, http.StatusInternalServerError,
				map[string]any{"ok": false, "error": key, "errors": errs})
			return
		}
		writeJSONStatus(w, http.StatusBadRequest, map[string]any{"ok": false, "errors": errs})
		return
	}
	next.ProbeURLs = config.CompactProbes(next.ProbeURLs)
	// The blank rows of the range list are dropped the same way; a value that is not
	// a CIDR is not, and reached the refusal above instead.
	next.CampusCIDRs = config.CompactCIDRs(next.CampusCIDRs)
	if err := s.state.Update(next); err != nil {
		logging.Log.Error("saving settings from the page: %v", err)
		// The key is saveRefusal's, so that a save that did not happen is worded
		// the same way whichever of the two writes it was. The page shows what it
		// is told here.
		writeJSONStatus(w, http.StatusInternalServerError, refusalFields(saveRefusal(err)))
		return
	}
	logging.Log.Info("settings page saved the config: %s", next.Summary())
	writeJSON(w, map[string]any{"ok": true, "config": pageConfig(next)})
}

// describeErrors is a validation result as one line: the field paths and the
// message keys that go with them, in a stable order, so a refusal in the log can
// be read against the page. The paths name the fields and never their values.
func describeErrors(errs map[string]string) string {
	fields := make([]string, 0, len(errs))
	for field := range errs {
		fields = append(fields, field)
	}
	slices.Sort(fields)
	parts := make([]string, 0, len(fields))
	for _, field := range fields {
		parts = append(parts, field+"="+errs[field])
	}
	return strings.Join(parts, "; ")
}

// refusalKeys is every message key the settings service answers a refusal with,
// in both handlers. It is the one list of them: the page prints the key it is
// handed, so each key has to be written in both languages, and a key added to a
// branch without being added here is caught by the scan in page_contract_test.go,
// which reads the literals in this package and in internal/config.
//
// The keys of a save that was refused field by field are here too even though
// internal/config produces them: the settings service is what hands them to the
// page, and the page cannot word a key this list does not carry.
var refusalKeys = []string{
	"err.badRequest",
	"err.noUsableEntry",
	"err.unknownAction",
	"err.noUpdater",
	"err.loadFailed",
	"err.openConfig",
	"err.openLog",
	"err.openPortal",
	"err.logUnreadable",
	"err.saveFailed",
	"err.newerVersion",
	"err.autostartFailed",
	// The field errors of a save, produced by config.Validate.
	"err.accountsRequired",
	"err.accountRequired",
	"err.passwordRequired",
	"err.passwordNotInFile",
	"err.intervalTooSmall",
	"err.intervalTooLarge",
	"err.timeoutTooSmall",
	"err.timeoutTooLarge",
	"err.offCampusTooSmall",
	"err.offCampusTooLarge",
	"err.preferredMoveLimitInvalid",
	"err.urlInvalid",
	"err.probeInvalid",
	"err.cidrInvalid",
}

// refusalBody is the answer to a request that asked for something and did not
// get it: the status code the caller passes, and this body. One key, named in
// error, is what the page words; answers that carry more beside it (the startup
// entry a change was asked for) put the rest in the map afterwards.
func refusalBody(key string) map[string]any {
	return map[string]any{"ok": false, "error": key}
}

// saveRefusal is the message key a write of the configuration that did not happen
// is answered with. Refusing to write over a file a newer version made is not a
// failure of this program to explain away with "could not save": it is the one
// answer where the reader has something to do about it. Both writes of the file -
// the whole save and the language on its own - name it through here, so the two
// cannot be worded two ways.
func saveRefusal(err error) string {
	if errors.Is(err, config.ErrNewerVersion) {
		return "err.newerVersion"
	}
	return "err.saveFailed"
}

// valueRangeKeys is every refusal that says a number is outside the range this
// program can use, in the order a save reports them: the interval between checks,
// the timeout one request may take, and the cap the wait grows to while the
// pre-check judges this machine away. Both ends of each range are here, since a page
// and a command line have to refuse the same values for the same reason.
//
// The family is a list of its own because these refusals are answered differently. A
// save that carries one of them is a save that did not happen and that would have
// changed the number had it been let through - normalize repairs such a value, so the
// page used to be told the file held one nobody had typed - and it is answered the
// way an effect that failed is answered, not as a request the caller could not make.
// Nothing else belongs here: a missing password is a request the page can show field
// by field with nothing written.
var valueRangeKeys = []string{
	"err.intervalTooSmall",
	"err.intervalTooLarge",
	"err.timeoutTooSmall",
	"err.timeoutTooLarge",
	"err.offCampusTooSmall",
	"err.offCampusTooLarge",
}

// valueRangeKey names the value-range refusal errs carries, or "" when it carries
// none. The order is valueRangeKeys' own and not the map's, so the same request is
// answered with the same key however often it is sent.
func valueRangeKey(errs map[string]string) string {
	for _, key := range valueRangeKeys {
		for _, got := range errs {
			if got == key {
				return key
			}
		}
	}
	return ""
}

// refusalFields is the other shape of the same answer: a key named in errors._,
// which is what a save the page can show field by field answers with. The page
// reads both shapes in one place (toastRefusal in app.js).
func refusalFields(key string) map[string]any {
	return map[string]any{"ok": false, "errors": map[string]string{"_": key}}
}

// handleAction answers one of the actions the page posts. The two shapes of a
// refusal are named above; the status code is the caller's:
//
//   - 400 is a request this program could not read, or one that asked for
//     something that does not exist: the caller can fix it, and there is nothing
//     to retry.
//   - 503 is a program that has nothing to answer with, and asking again later
//     may work: this run has no release page.
//   - 500 is everything else that did not happen, and what an action whose
//     effect failed answers with.
//
// The page decides what to show from the key, never from the code.
func (s *Server) handleAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	if !s.authorised(r) {
		http.Error(w, "invalid or missing token", http.StatusForbidden)
		return
	}

	var req struct {
		Action string `json:"action"`
		Value  bool   `json:"value"`
		// Index names the entry of the login list an action is about, used by
		// "test this account".
		Index int `json:"index"`
		// ISP is the service type a switch asks for, as the suffix the entry is
		// submitted with. It is a pointer because the campus network itself is a
		// service type with no suffix, and a request that names none is malformed.
		ISP *string `json:"isp"`
		// Lang is the interface language a "setLanguage" action asks for, one of
		// the three values the string table has.
		Lang string `json:"lang"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		writeJSONStatus(w, http.StatusBadRequest, refusalBody("err.badRequest"))
		return
	}

	switch req.Action {
	case "check":
		logging.Log.Info("manual check requested from the settings page")
		s.state.Trigger()
		writeJSON(w, map[string]any{"ok": true})

	case "testLogin":
		attempt, ok := s.attemptAt(req.Index)
		if !ok {
			writeJSONStatus(w, http.StatusBadRequest, refusalBody("err.noUsableEntry"))
			return
		}
		logging.Log.Info("login self test requested from the settings page: %s (entry %d)",
			attempt.Entry(), attempt.Index+1)
		test := s.state.TestLogin(attempt)
		writeJSON(w, map[string]any{
			"ok":            true,
			"index":         attempt.Index,
			"alreadyOnline": test.AlreadyOnline,
			"before":        statusPayload(snapshotFromStatus(test.Before)),
			"result":        test.Result,
			"after":         statusPayload(snapshotFromStatus(test.After)),
		})

	case "switchService":
		// The controls beside the login list, for a session up on a service type other
		// than the one asked for. It is answered like a login of the page's own, since
		// that is what it is.
		if req.ISP == nil {
			writeJSONStatus(w, http.StatusBadRequest, refusalBody("err.badRequest"))
			return
		}
		logging.Log.Info("the settings page asked for the session to be signed in as %s", config.OperatorName(*req.ISP))
		test, moved := s.state.SwitchService(*req.ISP)
		// Nothing is logged for the round that moved nothing: SwitchService names the
		// reason, and a second line here would only be a vaguer copy of it.
		if moved {
			logging.Log.Info("the page is shown what came back from signing in again as %s: %s (ret_code=%s)",
				test.Attempt.Entry(), test.Result.Message, test.Result.RetCode)
		}
		writeJSON(w, map[string]any{
			"ok":     true,
			"moved":  moved,
			"index":  test.Attempt.Index,
			"isp":    test.Attempt.ISP,
			"before": statusPayload(snapshotFromStatus(test.Before)),
			"result": test.Result,
			"after":  statusPayload(snapshotFromStatus(test.After)),
		})

	case "reload":
		next, err := s.state.Reload()
		if err != nil {
			logging.Log.Error("reloading config from the page: %v", err)
			writeJSONStatus(w, http.StatusInternalServerError, refusalBody("err.loadFailed"))
			return
		}
		writeJSON(w, map[string]any{"ok": true, "config": pageConfig(next)})

	case "setLanguage":
		// The language is saved on its own, and this is the one way it reaches the
		// file. A save carries the whole configuration and is refused as a whole,
		// so a first run - one with no account in the list yet - could not change
		// the language at all: the reader had a page they could not read in a
		// language they could not change. Nothing but the language is written, so
		// the fields a save would have been refused over are the ones already in
		// the file. What the answer says is what is showing afterwards, since the
		// page words itself from that and not from the value it asked for.
		lang, ok := languageSetting(req.Lang)
		if !ok {
			logging.Log.Warn("the settings page asked for the interface language %q, which this program does not have",
				req.Lang)
			writeJSONStatus(w, http.StatusBadRequest, refusalBody("err.badRequest"))
			return
		}
		if err := s.state.SetLanguage(string(lang)); err != nil {
			logging.Log.Error("saving the interface language from the page: %v", err)
			writeJSONStatus(w, http.StatusInternalServerError, refusalBody(saveRefusal(err)))
			return
		}
		logging.Log.Info("the interface language was changed from the settings page: %s, showing as %s",
			lang, i18n.CurrentLang())
		writeJSON(w, map[string]any{
			"ok":          true,
			"lang":        string(i18n.CurrentLang()),
			"langSetting": string(lang),
		})

	case "openConfig":
		// The desktop is the one that opens the file, so its refusal is the
		// answer: saying ok here made a button that did nothing look like one
		// that worked.
		path := s.state.Config().Path()
		if err := s.openExternal(path); err != nil {
			logging.Log.Warn("opening the configuration file %s: %v", path, err)
			writeJSONStatus(w, http.StatusInternalServerError,
				refusalBody("err.openConfig"))
			return
		}
		writeJSON(w, map[string]any{"ok": true})

	case "openLog":
		p := logging.Log.Path()
		if p == "" {
			// No log file this run: there is nothing to open, which is not the
			// same answer as one that opened.
			logging.Log.Warn("the settings page asked for the log file, and this run keeps none")
			writeJSONStatus(w, http.StatusInternalServerError,
				refusalBody("err.openLog"))
			return
		}
		if err := s.openExternal(p); err != nil {
			logging.Log.Warn("opening the log file %s: %v", p, err)
			writeJSONStatus(w, http.StatusInternalServerError,
				refusalBody("err.openLog"))
			return
		}
		writeJSON(w, map[string]any{"ok": true})

	case "openPortal":
		// The way out of a session the portal will not sign in again: the reader signs
		// it out on the portal's own page and asks for the switch afterwards. The
		// address opened is the configured one, so no request can choose it.
		url := s.state.Config().PortalBaseURL
		logging.Log.Info("the settings page asked for the portal page at %s", url)
		if err := s.openExternal(url); err != nil {
			logging.Log.Warn("opening the portal page %s: %v", url, err)
			writeJSONStatus(w, http.StatusInternalServerError, refusalBody("err.openPortal"))
			return
		}
		writeJSON(w, map[string]any{"ok": true, "url": url})

	case "checkUpdate":
		// The reader asking, so it runs whether or not the automatic check is on.
		logging.Log.Info("a check for a newer release was requested from the settings page")
		if !s.state.CheckForUpdateNow() {
			writeJSONStatus(w, http.StatusServiceUnavailable,
				refusalBody("err.noUpdater"))
			return
		}
		writeJSON(w, map[string]any{"ok": true})

	case "logTail":
		// A log that could not be read is answered as a failure, not as an empty
		// list: the page cannot tell one from the other once both arrive as no
		// lines at all.
		lines, err := tailLog(logTailLines)
		if err != nil {
			logging.Log.Warn("reading the log for the settings page: %v", err)
			writeJSONStatus(w, http.StatusInternalServerError,
				refusalBody("err.logUnreadable"))
			return
		}
		writeJSON(w, map[string]any{"ok": true, "lines": lines})

	case "autostart":
		logging.Log.Info("autostart changed from the settings page: %v", req.Value)
		if !s.setAutostart(req.Value) {
			// The entry is unchanged, and the box is drawn from what it says now: a
			// failure answered as ok made a switch that did nothing look like one
			// that worked, and an unchecked box is the answer the reader can see.
			logging.Log.Warn("the startup entry was not changed from the settings page")
			body := refusalBody("err.autostartFailed")
			body["autostart"] = s.autostartPayload()
			writeJSONStatus(w, http.StatusInternalServerError, body)
			return
		}
		writeJSON(w, map[string]any{"ok": true, "autostart": s.autostartPayload()})

	case "quit":
		logging.Log.Info("exit requested from the settings page")
		writeJSON(w, map[string]any{"ok": true})
		if f := s.quitCallback(); f != nil {
			go f()
		}

	default:
		writeJSONStatus(w, http.StatusBadRequest, refusalBody("err.unknownAction"))
	}
}

// languageSetting reads the language a "setLanguage" action names. Only the three
// values the string table has are taken. An unknown one is refused and not read as
// "auto" the way a load repairs it: a load answers for a file somebody edited by
// hand, while this is the page's own word, and a value it never offers is a
// request this program has nothing to do with.
func languageSetting(raw string) (i18n.Lang, bool) {
	switch lang := i18n.Lang(strings.TrimSpace(raw)); lang {
	case i18n.LangAuto, i18n.LangZH, i18n.LangEN:
		return lang, true
	}
	return "", false
}

// attemptAt is the first attempt of the entry at index. An entry that is
// disabled or has no password is not one that can be submitted, and saying so is
// better than sending whatever happens to be in it.
func (s *Server) attemptAt(index int) (config.Attempt, bool) {
	for _, a := range s.state.Config().Attempts() {
		if a.Index == index {
			return a, true
		}
	}
	return config.Attempt{}, false
}

// tailLog returns the last n lines of the log file, oldest first. A log that
// cannot be read comes back as an error rather than as no lines, so that the page
// can say the log could not be read instead of showing an empty one.
func tailLog(n int) ([]string, error) {
	path := logging.Log.Path()
	if path == "" {
		return nil, errNoLogFile
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	text := strings.TrimRight(string(data), "\n")
	if text == "" {
		return []string{}, nil
	}
	lines := strings.Split(text, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines, nil
}

// errNoLogFile is what tailLog answers when this run keeps no log file at all:
// the log is on the console, and there is nothing on disk to show.
var errNoLogFile = errors.New("this run keeps no log file")

func writeJSON(w http.ResponseWriter, v any) {
	writeJSONStatus(w, http.StatusOK, v)
}

func writeJSONStatus(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
