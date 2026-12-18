package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"sdautologin/internal/config"
	"sdautologin/internal/logging"
	"sdautologin/internal/update"
)

// stubPortal is a portal the tests can steer. It answers the two endpoints the
// client uses and counts the requests, so a test can assert that no login was
// attempted as well as what the reply said.
type stubPortal struct {
	// online is what online_list reports before any login.
	online bool
	// afterLogin, when set, is the online_list result once a login has been
	// submitted. Pointing it at false reproduces the reply that accepts a login
	// and still calls the client offline.
	afterLogin *bool
	// omitResult leaves the result field out of the online_list reply, so the
	// session state is unknown.
	omitResult bool
	// lag is how many online_list replies after a login still answer what the
	// portal said before it: the online list is written a moment behind the login
	// endpoint.
	lag int
	// omitResultAfterLogin leaves the result field out of the online_list reply
	// once a login has been submitted, so the session cannot be read back after
	// a login the portal accepted.
	omitResultAfterLogin bool
	// loginBody is the raw reply of the login endpoint.
	loginBody string
	// loginBodies are the replies of the login endpoint, one per attempt, the
	// last one repeating. A refused first account followed by an accepted second
	// is the failover case.
	loginBodies []string
	// intercepted makes the reachability probe answer 200 instead of 204, the
	// way a captive portal does.
	intercepted bool

	// pageDown makes the portal page drop the connection instead of answering it. The
	// campus gate asks the page whether it answers at all, so this is how a test moves
	// a machine on and off the campus network without touching the address it is
	// reached at: away from the campus network, nothing answers.
	pageDown atomic.Bool
	// holdPage keeps the page being written after a prefix longer than the pre-check
	// reads: a round that reads the beginning of the answer comes back at once, and one
	// that reads the page whole waits out the pre-check's own bound for the rest. This is
	// how much of the answer a round reads, which a test can see.
	holdPage atomic.Bool
	// firstPageStatus is the status the first request for the page answers, so that a
	// test can give the pre-check an answer that is not the page and let the page itself
	// answer after it.
	firstPageStatus atomic.Int32
	// pageRelease lets go of a page held by holdPage when the test is over, so that the
	// server can be closed even if the answer was read to the end.
	pageRelease chan struct{}
	// retryAfter and limitStatus make every answer the portal sends a limited one:
	// the status it is told to use and the wait it names in Retry-After. A portal that
	// is limiting this client answers 503 with that header, which is the answer a
	// round now has to wait out instead of asking again a second later. An empty
	// value and a zero status leave the stub answering as it always did.
	retryAfter  string
	limitStatus int

	mu       sync.Mutex
	queries  int
	logins   int
	queryIPs []string
	// pages counts the requests for the portal page, which is what one cheap look at
	// the campus network costs.
	pages     int
	attempted []string
	// accepted is whether the login the stub answered last was one it took, by
	// the same rule the portal uses: the result field says 1 or ok.
	accepted bool
}

// campusRangeOfTheTestPortal is the campus range a test sets when it wants the
// campus gate to say this machine is on the campus network. Every test portal is
// served on the loopback address, so the loopback range is where they are.
const campusRangeOfTheTestPortal = "127.0.0.0/8"

// loginAccepted reports whether a login reply is an acceptance. The stubs answer
// with the result field the portal itself is read by, so the rule is the one the
// portal package applies to it.
func loginAccepted(body string) bool {
	return strings.Contains(body, `"result":1`) || strings.Contains(body, `"result":"1"`) ||
		strings.Contains(body, `"result":"ok"`)
}

func boolPtr(v bool) *bool { return &v }

func (s *stubPortal) start(t *testing.T) *config.Config {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.pages++
		asked := s.pages
		s.mu.Unlock()
		if s.pageDown.Load() {
			// No route at all, which is what a machine away from the campus network sees.
			if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
				_ = conn.Close()
			}
			return
		}
		if status := int(s.firstPageStatus.Load()); status != 0 && asked == 1 {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, "<html>this answer is not the portal page</html>")
			return
		}
		if s.limited(w) {
			return
		}
		if s.holdPage.Load() {
			_, _ = io.WriteString(w, strings.Repeat("#", 600))
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			select {
			case <-r.Context().Done():
			case <-s.pageRelease:
			}
			return
		}
		_, _ = io.WriteString(w, "var v4ip = '203.0.113.7';")
	})
	mux.HandleFunc("/generate_204", func(w http.ResponseWriter, _ *http.Request) {
		s.mu.Lock()
		intercepted := s.intercepted
		s.mu.Unlock()
		if intercepted {
			_, _ = io.WriteString(w, "<html>Dr.COM eportal</html>")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/eportal/", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()

		if s.limited(w) {
			return
		}
		if r.URL.Query().Get("a") == "login" {
			s.logins++
			s.attempted = append(s.attempted, r.URL.Query().Get("user_account"))
			body := s.loginBody
			if len(s.loginBodies) > 0 {
				i := s.logins - 1
				if i >= len(s.loginBodies) {
					i = len(s.loginBodies) - 1
				}
				body = s.loginBodies[i]
			}
			s.accepted = loginAccepted(body)
			_, _ = io.WriteString(w, body)
			return
		}
		s.queries++
		// The address the session is read for is the one the portal page named, so a round
		// that never read the page asks with an empty one.
		s.queryIPs = append(s.queryIPs, r.URL.Query().Get("wlan_user_ip"))
		if s.afterLogin != nil && s.logins > 0 {
			if s.lag > 0 {
				s.lag--
			} else {
				s.online = *s.afterLogin
			}
		}
		if s.omitResult || (s.omitResultAfterLogin && s.logins > 0) {
			_, _ = io.WriteString(w, `{"msg":"no result field in this reply"}`)
			return
		}
		result := "0"
		if s.online {
			result = "1"
		}
		// The portal echoes the account a login was submitted with, and the stub
		// does too, since which service type the session is on is read off that
		// echo. Only an accepted login changes it.
		account := "s1234567"
		if s.accepted && len(s.attempted) > 0 {
			account = strings.TrimPrefix(s.attempted[len(s.attempted)-1], ",0,")
		}
		fmt.Fprintf(w, `{"result":%s,"user_account":%q,`+
			`"online_ip":"203.0.113.7","online_time":"2026-01-01 00:00:00"}`, result, account)
	})

	s.pageRelease = make(chan struct{})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	// Registered after the server, so it runs before the server is closed: a page the stub
	// is still holding has to be let go before its reply can be finished.
	t.Cleanup(func() { close(s.pageRelease) })

	return &config.Config{
		Accounts: []config.Account{
			{Username: "s1234567", Password: "p@ss", ISPs: []string{"@zgyd"}},
		},
		RememberPassword:     true,
		PortalBaseURL:        srv.URL + "/",
		EportalURL:           srv.URL + "/eportal/",
		AccountPrefix:        ",0,",
		CheckIntervalSeconds: 5,
		HTTPTimeoutSeconds:   5,
		AutoLogin:            true,
		JsVersion:            "3.3.3",
		ProbeURLs:            []string{srv.URL + "/generate_204"},
	}
}

// limited answers a request with the status and the wait a portal that is limiting
// this client sends, and reports whether it did. The two fields are set before the
// server starts and never changed while it runs, so they are read without the lock.
func (s *stubPortal) limited(w http.ResponseWriter) bool {
	if s.limitStatus == 0 {
		return false
	}
	if s.retryAfter != "" {
		w.Header().Set("Retry-After", s.retryAfter)
	}
	w.WriteHeader(s.limitStatus)
	_, _ = io.WriteString(w, "<html><body>the portal is limiting this client</body></html>")
	return true
}

// pageChecks is how many times the portal page has been asked for: one per round
// that ran the campus gate.
func (s *stubPortal) pageChecks() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pages
}

func (s *stubPortal) counts() (queries, logins int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.queries, s.logins
}

// queriedFor is the client address each online_list request was asked for, in
// order: the address the round read off the portal page.
func (s *stubPortal) queriedFor() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.queryIPs...)
}

// submitted is the user_account of every login request that reached the portal,
// in order, showing which account was tried when.
func (s *stubPortal) submitted() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.attempted...)
}

// closedBase is the address of a server that has been shut down again, so a
// request to it fails the way an unreachable portal does.
func closedBase(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	base := srv.URL
	srv.Close()
	return base
}

func TestTickReportsAnOnlineSession(t *testing.T) {
	sp := &stubPortal{online: true}
	svc := NewService(sp.start(t))

	svc.tick()

	snap := svc.Snapshot()
	if snap.State != StateOnline {
		t.Fatalf("State = %v, want Online (message %q)", snap.State, snap.Message)
	}
	if snap.ClientIP != "203.0.113.7" || snap.Account != "s1234567" {
		t.Errorf("snapshot = %+v", snap)
	}
	// The portal names the account the session is on, so the interface can mark
	// which entry of the list that is, even one this program did not sign in.
	if snap.EntryIndex != 0 || snap.Entry != "s1234567 (China Mobile)" {
		t.Errorf("Entry = %q at %d, want the configured entry", snap.Entry, snap.EntryIndex)
	}
	if _, logins := sp.counts(); logins != 0 {
		t.Errorf("logins = %d, a login must not be attempted while the session is up", logins)
	}
}

func TestTickSignsBackInAfterADisconnection(t *testing.T) {
	sp := &stubPortal{online: false, afterLogin: boolPtr(true), loginBody: `{"result":1,"ret_code":"0"}`}
	svc := NewService(sp.start(t))

	svc.tick()

	snap := svc.Snapshot()
	if snap.State != StateOnline {
		t.Fatalf("State = %v, want Online (message %q)", snap.State, snap.Message)
	}
	if snap.LastLoginAt == "" {
		t.Error("the successful login was not recorded")
	}
	if !strings.Contains(snap.Message, "signed in as") {
		t.Errorf("Message = %q", snap.Message)
	}
	if snap.EntryIndex != 0 {
		t.Errorf("EntryIndex = %d, want the entry that signed in", snap.EntryIndex)
	}
	if _, logins := sp.counts(); logins != 1 {
		t.Errorf("logins = %d, want exactly one attempt", logins)
	}
}

func TestAnUnconfirmedLoginIsNotReportedAsSuccess(t *testing.T) {
	// The login endpoint can accept a request while the portal still reports the
	// client as offline. That must not become success, and it must not become a
	// failure either: a list that has not caught up reads the same as a login that
	// did not take.
	fastConfirm(t)
	sp := &stubPortal{online: false, afterLogin: boolPtr(false), loginBody: `{"result":1,"ret_code":"0"}`}
	cfg := sp.start(t)
	svc := NewService(cfg)
	base := time.Duration(cfg.CheckIntervalSeconds) * time.Second

	svc.tick()

	snap := svc.Snapshot()
	if snap.State == StateOnline {
		t.Fatal("State = Online, and the portal never listed the session")
	}
	if snap.State != StateLoggingIn {
		t.Errorf("State = %v, want Signing in", snap.State)
	}
	if !strings.Contains(snap.Message, "not confirmed") {
		t.Errorf("Message = %q, want it to say the sign-in is unconfirmed", snap.Message)
	}
	// The portal took the login and did not list the session, which is the
	// portal's own trouble: it is counted, so the log escalates it like any other
	// run of portal failures.
	svc.mu.Lock()
	streak, first := svc.failStreak, svc.backoffWait
	svc.mu.Unlock()
	if streak != 1 {
		t.Errorf("failStreak = %d, want the unconfirmed login counted as one", streak)
	}
	if first < base {
		t.Errorf("after one unconfirmed round the next check is in %s, want at least the interval %s", first, base)
	}

	// A portal that keeps taking the login and keeps calling the client offline
	// must not be handed the password every interval. The second round waits
	// longer than the interval, which it did not while the round was left out of
	// the count; one round cannot show that, which is why this test runs two.
	svc.tick()
	second := svc.waitBeforeNextCheck(base)
	if second <= base {
		t.Fatalf("after two unconfirmed rounds the next check is in %s, want longer than the interval %s", second, base)
	}
	if second < 2*base {
		t.Errorf("after two unconfirmed rounds the next check is in %s, want at least %s", second, 2*base)
	}
}

// fastConfirm shortens the wait between the reads of the session that follow a
// login, so a test which has to go through it does not spend the second and a
// half the program waits.
func fastConfirm(t *testing.T) {
	t.Helper()
	previous := confirmDelay
	confirmDelay = time.Millisecond
	t.Cleanup(func() { confirmDelay = previous })
}

// TestTickSignsInWhenTheOnlineListLagsBehindTheLogin covers the portal that
// accepts a login and answers the session query before the session is in the
// list, so one read is not an answer and the login is not called a failure.
func TestTickSignsInWhenTheOnlineListLagsBehindTheLogin(t *testing.T) {
	fastConfirm(t)
	sp := &stubPortal{online: false, afterLogin: boolPtr(true), lag: 1,
		loginBody: `{"result":1,"ret_code":"0"}`}
	svc := NewService(sp.start(t))

	svc.tick()

	snap := svc.Snapshot()
	if snap.State != StateOnline {
		t.Fatalf("State = %v, want Online (message %q)", snap.State, snap.Message)
	}
	if snap.LastLoginAt == "" {
		t.Error("the login that the lag hid was not recorded")
	}
	if svc.failStreak != 0 {
		t.Errorf("failStreak = %d, want a reply that lagged to leave no failure behind", svc.failStreak)
	}
	// The check's own query, the one that lagged, and the one that confirmed
	// the session.
	if queries, logins := sp.counts(); logins != 1 || queries < 3 {
		t.Errorf("queries=%d logins=%d, want the session asked for again after the login", queries, logins)
	}
}

// TestTickDoesNotCallALoginFailedWhenTheSessionCannotBeReadBack covers the other
// half of the same report: the portal accepted the login and cannot be asked
// about the session, so the state says signed in, not confirmed yet.
func TestTickDoesNotCallALoginFailedWhenTheSessionCannotBeReadBack(t *testing.T) {
	fastConfirm(t)
	sp := &stubPortal{online: false, omitResultAfterLogin: true,
		loginBody: `{"result":1,"ret_code":"0"}`}
	svc := NewService(sp.start(t))

	svc.tick()

	snap := svc.Snapshot()
	if snap.State != StateLoggingIn {
		t.Fatalf("State = %v, want it to stay at signing in (message %q)", snap.State, snap.Message)
	}
	if !strings.Contains(snap.Message, "not confirmed yet") {
		t.Errorf("Message = %q, want it to say the login is not confirmed", snap.Message)
	}
	// The login is not called failed, the state staying at signing in, but a portal
	// that could not be read back is the portal's own trouble like any other
	// unreadable answer: it is counted, and the check after it waits longer.
	if svc.failStreak != 1 {
		t.Errorf("failStreak = %d, want the read-back that could not be made counted as one", svc.failStreak)
	}
}

// TestTickMovesASessionOntoTheServiceTypeTheEntryPutsFirst covers a session that
// was already up on a service type the entry does not put first. The portal keeps
// one session per client address, so following the list means signing in again.
func TestTickMovesASessionOntoTheServiceTypeTheEntryPutsFirst(t *testing.T) {
	sp := &stubPortal{online: true, loginBody: `{"result":1,"ret_code":"0"}`}
	cfg := sp.start(t)
	// The session is on the campus network, which the portal names without a
	// suffix, while the entry puts China Mobile first.
	cfg.Accounts[0].ISPs = []string{"@zgyd", ""}
	cfg.SwitchToPreferredService = true
	svc := NewService(cfg)

	svc.tick()

	snap := svc.Snapshot()
	if snap.State != StateOnline {
		t.Fatalf("State = %v, want Online (message %q)", snap.State, snap.Message)
	}
	if !strings.Contains(snap.Message, "switched to") {
		t.Errorf("Message = %q, want it to say the session was moved", snap.Message)
	}
	if snap.EntryIndex != 0 || snap.Entry != "s1234567 (China Mobile)" {
		t.Errorf("Entry = %q at %d, want the entry the session was moved to", snap.Entry, snap.EntryIndex)
	}
	if snap.UsedISP != "@zgyd" || snap.MoveToPreferred {
		t.Errorf("the snapshot says the session is on %q and should be moved (%v), want it on the first service type and nothing left to do",
			snap.UsedISP, snap.MoveToPreferred)
	}
	if snap.SwitchRefused != nil {
		t.Errorf("the move that worked is still reported as refused: %+v", snap.SwitchRefused)
	}
	if got := sp.submitted(); len(got) != 1 || got[0] != ",0,s1234567@zgyd" {
		t.Errorf("submitted = %q, want one login as the first service type", got)
	}
}

// TestTickLeavesASessionAloneWhenTheOrderIsNotToBeEnforced is the same session
// with the option off: what is already up is left where it is, and the interface
// is left to say which service type that is.
func TestTickLeavesASessionAloneWhenTheOrderIsNotToBeEnforced(t *testing.T) {
	sp := &stubPortal{online: true, loginBody: `{"result":1,"ret_code":"0"}`}
	cfg := sp.start(t)
	cfg.Accounts[0].ISPs = []string{"@zgyd", ""}
	cfg.SwitchToPreferredService = false
	svc := NewService(cfg)

	svc.tick()

	snap := svc.Snapshot()
	if snap.State != StateOnline {
		t.Fatalf("State = %v, want Online (message %q)", snap.State, snap.Message)
	}
	if strings.Contains(snap.Message, "switched") {
		t.Errorf("Message = %q, want the session to have been left alone", snap.Message)
	}
	if _, logins := sp.counts(); logins != 0 {
		t.Errorf("logins = %d, want none while the order is not enforced", logins)
	}
	// What the page renders the offer from: the service type the session is on,
	// the one it should be on, and whether there is anything to move onto, the
	// last being a flag of its own because the campus network has an empty suffix.
	if snap.UsedISP != "" || snap.PreferredISP != "@zgyd" || !snap.MoveToPreferred {
		t.Errorf("the snapshot offers used=%q preferred=%q move=%v, want the campus network moved onto China Mobile",
			snap.UsedISP, snap.PreferredISP, snap.MoveToPreferred)
	}
}

// TestTickLeavesASessionAloneWhenAutoLoginIsOff covers the other switch that
// answers whether this program signs in on its own: moving a session is a
// sign-in, so automatic login off leaves it to the page's button.
func TestTickLeavesASessionAloneWhenAutoLoginIsOff(t *testing.T) {
	sp := &stubPortal{online: true, loginBody: `{"result":1,"ret_code":"0"}`}
	cfg := sp.start(t)
	cfg.Accounts[0].ISPs = []string{"@zgyd", ""}
	cfg.SwitchToPreferredService = true
	cfg.AutoLogin = false
	svc := NewService(cfg)

	svc.tick()

	snap := svc.Snapshot()
	if snap.State != StateOnline {
		t.Fatalf("State = %v, want Online (message %q)", snap.State, snap.Message)
	}
	if _, logins := sp.counts(); logins != 0 {
		t.Errorf("logins = %d, want none while automatic login is off", logins)
	}
	if snap.PreferredISP != "@zgyd" || !snap.MoveToPreferred {
		t.Errorf("the offer is used=%q preferred=%q move=%v, want it left for the button",
			snap.UsedISP, snap.PreferredISP, snap.MoveToPreferred)
	}
}

// TestTickAsksAgainWhenThePortalWillNotSignInAgainWhileTheSessionIsUp covers the
// portal that refuses a second sign-in: the session is left as it is, the refusal
// is kept for the interface, and the entry stays usable. It is not asked every
// check.
func TestTickAsksAgainWhenThePortalWillNotSignInAgainWhileTheSessionIsUp(t *testing.T) {
	sp := &stubPortal{online: true,
		loginBody: `{"result":0,"ret_code":"1","msg":"wrong account or password"}`}
	cfg := sp.start(t)
	cfg.Accounts[0].ISPs = []string{"@zgyd", ""}
	cfg.SwitchToPreferredService = true
	svc := NewService(cfg)

	svc.tick()
	first := svc.Snapshot()
	if first.State != StateOnline {
		t.Fatalf("State = %v, want Online, the session is still a working one (message %q)", first.State, first.Message)
	}
	if !strings.Contains(first.Message, "would not sign in again") {
		t.Errorf("Message = %q, want it to say the portal refused the second sign-in", first.Message)
	}
	if first.SwitchRefused == nil {
		t.Fatal("the refusal was not kept, so nothing tells the reader the session needs them")
	}
	if first.SwitchRefused.RetCode != "1" || first.SwitchRefused.Message == "" {
		t.Errorf("SwitchRefused = %+v, want what the portal answered", first.SwitchRefused)
	}
	if len(svc.skipped(time.Now())) != 0 {
		t.Error("the entry was put out of the running for a refusal that was not about the account")
	}

	// The check right after it does not ask again.
	svc.tick()
	if _, logins := sp.counts(); logins != 1 {
		t.Errorf("logins = %d, want one: the portal must not be asked again within the wait", logins)
	}
	if svc.Snapshot().SwitchRefused == nil {
		t.Error("the refusal stopped being reported while the session is still where it was")
	}

	// Once the wait is over it is asked again.
	shortenSwitchWait(t)
	svc.tick()
	if _, logins := sp.counts(); logins != 2 {
		t.Errorf("logins = %d, want the move asked about again when the wait is over", logins)
	}
}

// shortenSwitchWait makes the wait between two moves of a session nothing, so a
// test does not have to spend it.
func shortenSwitchWait(t *testing.T) {
	t.Helper()

	previous := switchRetryPeriod
	switchRetryPeriod = 0
	t.Cleanup(func() { switchRetryPeriod = previous })
}

// TestTickLeavesTheMoveAloneWhileThePortalCannotAnswerIt covers the move onto the
// service type an entry puts first when the portal is too busy to answer it. The
// answer says nothing about the account or about the move, so nothing is refused
// and the session stays as it is; the move is left alone for a short while all the
// same, since asking it at every check submits a login against a working session.
func TestTickLeavesTheMoveAloneWhileThePortalCannotAnswerIt(t *testing.T) {
	sp := &stubPortal{online: true, loginBody: `{"result":0,"ret_code":"3","msg":"portal busy"}`}
	cfg := sp.start(t)
	cfg.Accounts[0].ISPs = []string{"@zgyd", ""}
	cfg.SwitchToPreferredService = true
	svc := NewService(cfg)

	svc.tick()
	if _, logins := sp.counts(); logins != 1 {
		t.Fatalf("logins = %d, want the move asked for once", logins)
	}
	if got := svc.Snapshot(); got.State != StateOnline {
		t.Errorf("State = %v, want Online, the portal refused nothing (message %q)", got.State, got.Message)
	}
	svc.mu.Lock()
	askedAt, transientAt := svc.switchAskedAt, svc.switchTransientAt
	svc.mu.Unlock()
	if !askedAt.IsZero() {
		t.Errorf("switchAskedAt = %s, want the hour-long wait set only by a refusal the portal made", askedAt)
	}
	if transientAt.IsZero() {
		t.Fatal("the portal's silence was not recorded, so the move is asked again at the next check")
	}
	if switchTransientRetry >= switchRetryPeriod {
		t.Errorf("switchTransientRetry = %s, want a short wait rather than the refusal's %s",
			switchTransientRetry, switchRetryPeriod)
	}

	// The check right after it does not submit another login. This is the same
	// assertion the refusal case makes with ret_code=1, where the portal does
	// answer.
	svc.tick()
	if _, logins := sp.counts(); logins != 1 {
		t.Errorf("logins = %d, want one: a portal that could not answer must not be asked again within %s",
			logins, switchTransientRetry)
	}

	// Once the short wait is over it is asked again.
	shortenTransientSwitchWait(t)
	svc.tick()
	if _, logins := sp.counts(); logins != 2 {
		t.Errorf("logins = %d, want the move asked about again when the wait is over", logins)
	}
}

// shortenTransientSwitchWait makes the wait after a portal that could not answer
// the move nothing, so a test does not have to spend it.
func shortenTransientSwitchWait(t *testing.T) {
	t.Helper()

	previous := switchTransientRetry
	switchTransientRetry = 0
	t.Cleanup(func() { switchTransientRetry = previous })
}

func TestTickReportsARejectedLogin(t *testing.T) {
	sp := &stubPortal{online: false, loginBody: `{"result":0,"ret_code":"1"}`}
	svc := NewService(sp.start(t))

	svc.tick()

	snap := svc.Snapshot()
	if snap.State != StateError {
		t.Fatalf("State = %v, want Error", snap.State)
	}
	// The reason has to reach the snapshot: the page shows it on the entry, and
	// the tray and the log have only that to go on.
	if !strings.Contains(snap.Message, "wrong account or password") {
		t.Errorf("Message = %q, want the reason the portal gave", snap.Message)
	}
	if len(snap.Skipped) != 1 || snap.Skipped[0].Index != 0 {
		t.Fatalf("Skipped = %+v, want the entry that was refused", snap.Skipped)
	}
	if snap.Skipped[0].Message != "wrong account or password" {
		t.Errorf("Skipped[0].Message = %q", snap.Skipped[0].Message)
	}
	// The code travels with it, since the settings page says the same thing in
	// the language of its own interface.
	if snap.Skipped[0].RetCode != "1" {
		t.Errorf("Skipped[0].RetCode = %q, want the answer of the portal", snap.Skipped[0].RetCode)
	}
	if snap.Skipped[0].RetryInS <= 0 {
		t.Errorf("RetryInS = %d, want the wait that is left of the cooldown", snap.Skipped[0].RetryInS)
	}
}

func TestAnExpiredCooldownIsNotReported(t *testing.T) {
	// A cooldown can run out while the session stays up, so signIn is never
	// reached to forget it. The entry must not be reported as still being left
	// alone, and in particular not with no wait left.
	sp := &stubPortal{online: true}
	svc := NewService(sp.start(t))

	svc.mu.Lock()
	svc.rejected["expired"] = rejection{
		message: "wrong account or password",
		retCode: "1",
		index:   0,
		until:   time.Now().Add(-time.Minute),
	}
	svc.mu.Unlock()

	svc.tick()

	snap := svc.Snapshot()
	if len(snap.Skipped) != 0 {
		t.Errorf("Skipped = %+v, want the expired cooldown dropped", snap.Skipped)
	}
	if len(svc.rejected) != 0 {
		t.Errorf("rejected = %+v, want the expired refusal forgotten", svc.rejected)
	}
}

func TestAnExpiredCooldownIsLoggedOnTheOfflinePath(t *testing.T) {
	// The check loop prunes through signIn before skipped ever sees the entries,
	// so the expiry has to be logged there as well: otherwise the very path an
	// operator watches while the session is down says nothing about the cleanup.
	dir := t.TempDir()
	logging.Log.Init(dir, true)
	t.Cleanup(logging.Log.CloseFile)

	sp := &stubPortal{online: false, loginBody: `{"result":0,"ret_code":"1"}`}
	svc := NewService(sp.start(t))

	svc.mu.Lock()
	svc.rejected["expired"] = rejection{
		message: "wrong account or password",
		retCode: "1",
		index:   0,
		until:   time.Now().Add(-time.Minute),
	}
	svc.mu.Unlock()

	svc.tick()

	data, err := os.ReadFile(filepath.Join(dir, "app.log"))
	if err != nil {
		t.Fatalf("reading the log: %v", err)
	}
	if !strings.Contains(string(data), "out of its") {
		t.Errorf("the log does not report the cooldown being over:\n%s", data)
	}
	// The entry was free again, so it was submitted in this same round.
	if _, logins := sp.counts(); logins != 1 {
		t.Errorf("logins = %d, want the expired entry tried again", logins)
	}
}

func TestTickMovesOnToTheNextAccount(t *testing.T) {
	// The first account is refused for a reason of its own, so the second one is
	// tried in the same round.
	sp := &stubPortal{
		online:      false,
		afterLogin:  boolPtr(true),
		loginBodies: []string{`{"result":0,"ret_code":"1"}`, `{"result":1,"ret_code":"0"}`},
	}
	cfg := twoAccounts(sp.start(t))
	svc := NewService(cfg)
	recordWaits(svc)

	svc.tick()

	snap := svc.Snapshot()
	if snap.State != StateOnline {
		t.Fatalf("State = %v, want Online (message %q)", snap.State, snap.Message)
	}
	if snap.EntryIndex != 1 {
		t.Errorf("EntryIndex = %d, want the second entry", snap.EntryIndex)
	}
	if got := sp.submitted(); len(got) != 2 || got[0] != ",0,s1234567@zgyd" || got[1] != ",0,s7654321" {
		t.Errorf("the portal was asked for %v, want the first account and then the second", got)
	}
	if len(snap.Skipped) != 1 || snap.Skipped[0].Index != 0 {
		t.Errorf("Skipped = %+v, want the first entry left alone", snap.Skipped)
	}
}

func TestTickWalksPastAnAccountThatWasRefused(t *testing.T) {
	// Once an entry is known to be broken, the next round must not submit it
	// again, so a wrong password is not tried every check interval; that is the
	// cooldown's job.
	sp := &stubPortal{
		online:      false,
		afterLogin:  boolPtr(true),
		loginBodies: []string{`{"result":0,"ret_code":"1"}`, `{"result":1,"ret_code":"0"}`},
	}
	svc := NewService(twoAccounts(sp.start(t)))
	recordWaits(svc)

	svc.tick() // refuses the first entry, signs in with the second
	svc.tick() // the session is up, so nothing is submitted either

	if got := sp.submitted(); len(got) != 2 {
		t.Errorf("the portal was asked for %v, want the refused entry to be left alone", got)
	}
}

func TestATemporaryFailureDoesNotWalkTheList(t *testing.T) {
	// A portal that is busy is not an account that is broken. Walking the list
	// on that answer would mark every account as refused in a single round.
	sp := &stubPortal{online: false, loginBodies: []string{`{"result":0,"ret_code":"3"}`}}
	svc := NewService(twoAccounts(sp.start(t)))

	svc.tick()

	snap := svc.Snapshot()
	if snap.State != StateError {
		t.Fatalf("State = %v, want Error", snap.State)
	}
	if len(snap.Skipped) != 0 {
		t.Errorf("Skipped = %+v, want the entries left in the running", snap.Skipped)
	}
	if got := sp.submitted(); len(got) != 1 {
		t.Errorf("the portal was asked for %v, want only the first account", got)
	}
	// The next round tries the same entry again, since nothing about it is known
	// to be wrong.
	svc.tick()
	if got := sp.submitted(); len(got) != 2 {
		t.Errorf("the portal was asked for %v, want the entry tried again", got)
	}
}

func TestAskingForACheckGivesARefusedEntryAnotherChance(t *testing.T) {
	// A check asked for by hand usually follows the fix, so the wait is cut
	// short.
	sp := &stubPortal{online: false, loginBody: `{"result":0,"ret_code":"1"}`}
	svc := NewService(sp.start(t))

	svc.tick()
	if len(svc.rejected) != 1 {
		t.Fatalf("rejected = %+v, want the entry the portal refused", svc.rejected)
	}

	svc.Trigger()

	if len(svc.rejected) != 0 {
		t.Errorf("rejected = %+v, want the refusals forgotten", svc.rejected)
	}
}

func TestANewConfigurationForgetsWhatWasRefused(t *testing.T) {
	// Saving the settings is the other way a fix reaches the program. The
	// configuration installed here names no account, so the check the new loop
	// runs straight away cannot put a refusal back.
	sp := &stubPortal{online: false, loginBody: `{"result":0,"ret_code":"1"}`}
	cfg := sp.start(t)
	svc := NewService(cfg)

	svc.tick()
	if len(svc.rejected) != 1 {
		t.Fatalf("rejected = %+v, want the entry the portal refused", svc.rejected)
	}

	empty := *cfg
	empty.Accounts = nil
	svc.Restart(&empty)
	svc.Stop()

	if len(svc.rejected) != 0 {
		t.Errorf("rejected = %+v, want the refusals forgotten", svc.rejected)
	}
}

// twoAccounts adds a second account to a test configuration for the failover
// tests: one entry that can be refused and another that follows it.
func twoAccounts(cfg *config.Config) *config.Config {
	cfg.Accounts = append(cfg.Accounts,
		config.Account{Username: "s7654321", Password: "other", ISPs: []string{""}})
	return cfg
}

func TestTickDoesNotReconnectWhileTheStateIsUnknown(t *testing.T) {
	// A dropped session and an unreadable reply look the same at a glance.
	// Treating the second one as the first would fire a login on every transient
	// failure, so the round has to be skipped.
	sp := &stubPortal{online: false, omitResult: true}
	svc := NewService(sp.start(t))

	svc.tick()

	snap := svc.Snapshot()
	// Not a fault either. The tray colours this state as it colours Offline, so a
	// portal that answers 502 for a minute does not turn the icon red.
	if snap.State != StateNotKnown {
		t.Fatalf("State = %v, want the state not known", snap.State)
	}
	if !strings.Contains(snap.Message, "session state unknown") {
		t.Errorf("Message = %q", snap.Message)
	}
	if _, logins := sp.counts(); logins != 0 {
		t.Errorf("logins = %d, a login must not be attempted while the state is unknown", logins)
	}
}

func TestTickStaysOfflineWhenAutoLoginIsOff(t *testing.T) {
	sp := &stubPortal{online: false}
	cfg := sp.start(t)
	cfg.AutoLogin = false
	svc := NewService(cfg)

	svc.tick()

	snap := svc.Snapshot()
	if snap.State != StateOffline {
		t.Fatalf("State = %v, want Offline", snap.State)
	}
	if snap.Message != "auto login is disabled" {
		t.Errorf("Message = %q", snap.Message)
	}
	if _, logins := sp.counts(); logins != 0 {
		t.Errorf("logins = %d, want none", logins)
	}
}

func TestTickReportsAMissingAccount(t *testing.T) {
	sp := &stubPortal{online: false}
	cfg := sp.start(t)
	cfg.Accounts = nil
	svc := NewService(cfg)

	svc.tick()

	snap := svc.Snapshot()
	if snap.State != StateError {
		t.Fatalf("State = %v, want Error", snap.State)
	}
	if !strings.Contains(snap.Message, "no account configured") {
		t.Errorf("Message = %q", snap.Message)
	}
	if _, logins := sp.counts(); logins != 0 {
		t.Errorf("logins = %d, want none", logins)
	}
}

func TestTickReportsAnUnreachablePortal(t *testing.T) {
	base := closedBase(t)
	cfg := &config.Config{
		Accounts: []config.Account{
			{Username: "s1234567", Password: "p@ss", ISPs: []string{""}},
		},
		PortalBaseURL:      base + "/",
		EportalURL:         base + "/eportal/",
		HTTPTimeoutSeconds: 5,
		AutoLogin:          true,
		// The machine is on the campus network and the portal does not answer: that is
		// the portal's own trouble, not a machine that went away. Without the range the
		// gate cannot tell the two apart and reports the machine as away.
		CampusCIDRs: []string{campusRangeOfTheTestPortal},
	}
	svc := NewService(cfg)

	svc.tick()

	snap := svc.Snapshot()
	if snap.State != StateError {
		t.Fatalf("State = %v, want Error", snap.State)
	}
	if !strings.Contains(snap.LastError, "portal unreachable") {
		t.Errorf("LastError = %q", snap.LastError)
	}
}

func TestTickProbesTheInternetWhenAsked(t *testing.T) {
	sp := &stubPortal{online: true}
	cfg := sp.start(t)
	cfg.CheckInternet = true
	svc := NewService(cfg)

	svc.tick()

	snap := svc.Snapshot()
	if !snap.InternetChecked || !snap.InternetOK {
		t.Errorf("InternetChecked = %v, InternetOK = %v, want both true",
			snap.InternetChecked, snap.InternetOK)
	}
}

func TestTickReportsAnInterceptedProbeSeparatelyFromThePortal(t *testing.T) {
	// The portal can call the session online while something still intercepts
	// the rest of the traffic, and the status line has to say so.
	sp := &stubPortal{online: true, intercepted: true}
	cfg := sp.start(t)
	cfg.CheckInternet = true
	svc := NewService(cfg)

	svc.tick()

	snap := svc.Snapshot()
	if snap.State != StateOnline {
		t.Fatalf("State = %v, want Online", snap.State)
	}
	if snap.InternetOK {
		t.Error("InternetOK = true although the probe was intercepted")
	}
	if snap.Message != "portal online, Internet unreachable" {
		t.Errorf("Message = %q", snap.Message)
	}
}

func TestTickPublishesToTheListener(t *testing.T) {
	sp := &stubPortal{online: true}
	svc := NewService(sp.start(t))

	var got []Snapshot
	svc.SetListener(func(s Snapshot) { got = append(got, s) })

	svc.tick()

	if len(got) == 0 {
		t.Fatal("the listener was never called")
	}
	if last := got[len(got)-1]; last.State != StateOnline {
		t.Errorf("the last snapshot published was %+v", last)
	}
}

func TestTriggerNeverBlocks(t *testing.T) {
	sp := &stubPortal{online: true}
	svc := NewService(sp.start(t))

	done := make(chan struct{})
	go func() {
		// The queue holds one request and further ones are dropped, so none of
		// these may wait for a check to finish.
		svc.Trigger()
		svc.Trigger()
		svc.Trigger()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Trigger blocked")
	}
}

func TestStartAndStopCanBeCalledTwice(t *testing.T) {
	sp := &stubPortal{online: true}
	svc := NewService(sp.start(t))

	svc.Start()
	svc.Start()
	svc.Stop()
	// Stopping again must not close a channel twice.
	svc.Stop()
}

// TestStopAbortsTheCheckThatIsRunning is the contract Stop has had since the
// portal client was given the context of the run: a check that is waiting on the
// portal is aborted rather than waited for, so the loop is gone when Stop returns
// even though the portal may still be finishing the request it dropped. The test
// this replaced asserted the opposite (Stop returned only once the portal had
// answered), which was the only behaviour possible while a request could not be
// cancelled and is exactly the cost P-1 named: a portal that holds its answer for
// longer than stopWaitTimeout left the request in flight behind the next run.
func TestStopAbortsTheCheckThatIsRunning(t *testing.T) {
	entered := make(chan struct{})
	aborted := make(chan struct{})
	release := make(chan struct{})
	var once, onceAborted sync.Once

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "eportal") {
			_, _ = io.WriteString(w, "var v4ip = '203.0.113.7';")
			return
		}
		once.Do(func() { close(entered) })
		// The portal holds the answer: a Stop that waits for this to finish is a
		// Stop held open by the portal, which is what the bound on the wait was for.
		select {
		case <-release:
		case <-r.Context().Done():
			onceAborted.Do(func() { close(aborted) })
			return
		}
		_, _ = io.WriteString(w, `{"result":"1","user_account":"s1234567","online_ip":"203.0.113.7"}`)
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})

	svc := NewService(&config.Config{
		Accounts:             []config.Account{{Username: "s1234567", Password: "p@ss", ISPs: []string{""}}},
		PortalBaseURL:        srv.URL + "/",
		EportalURL:           srv.URL + "/eportal/",
		AccountPrefix:        ",0,",
		CheckIntervalSeconds: 5,
		HTTPTimeoutSeconds:   5,
		AutoLogin:            true,
		JsVersion:            "3.3.3",
	})
	svc.Start()
	defer svc.Stop()

	<-entered
	svc.mu.Lock()
	done := svc.done
	svc.mu.Unlock()

	asked := time.Now()
	svc.Stop()
	if elapsed := time.Since(asked); elapsed > 2*time.Second {
		t.Errorf("Stop took %s while the portal held its answer, want the request to be aborted instead of waited for", elapsed)
	}

	select {
	case <-done:
	default:
		t.Error("Stop returned with the loop of the run it stopped still running")
	}
	select {
	case <-aborted:
	case <-time.After(5 * time.Second):
		t.Error("the portal never saw the client go away: the request was abandoned, not cancelled")
	}
}

func TestStateCodesAreStableAndUnique(t *testing.T) {
	// The code travels as the "state" field of the settings API and names the
	// i18n key "state.<code>", so it is part of two interfaces.
	want := map[State]string{
		StateUnknown:   "checking",
		StateOnline:    "online",
		StateOffline:   "offline",
		StateLoggingIn: "loggingIn",
		StateError:     "error",
		StateNotKnown:  "unknown",
	}
	seen := map[string]State{}
	for st, code := range want {
		if got := st.Code(); got != code {
			t.Errorf("%v.Code() = %q, want %q", st, got, code)
		}
		if other, ok := seen[code]; ok {
			t.Errorf("%v and %v share the code %q", other, st, code)
		}
		seen[code] = st
	}
}

// Two saves arriving together, which two browser tabs produce, used to leave
// the second overwriting the configuration of a loop the first had started.
// Needs -race to catch a return of it.
func TestRestartsArrivingTogetherLeaveOneLoop(t *testing.T) {
	sp := &stubPortal{online: true}
	base := sp.start(t)
	// A long interval keeps the loop parked on the timer and not in a check,
	// so the restarts are what the test is measuring.
	base.CheckIntervalSeconds = 3600

	newCfg := func(user string) *config.Config {
		cfg := base.Clone()
		cfg.Accounts[0].Username = user
		return cfg
	}

	svc := NewService(newCfg("first"))
	svc.Start()
	defer svc.Stop()

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			svc.Restart(newCfg("second"))
		}()
	}
	wg.Wait()

	// One loop, running the last configuration that was installed.
	svc.mu.Lock()
	running, cfg := svc.running, svc.cfg
	svc.mu.Unlock()
	if !running {
		t.Error("no loop is running after the restarts")
	}
	if cfg.Accounts[0].Username != "second" {
		t.Errorf("the loop is running %q, want the configuration that was saved last", cfg.Accounts[0].Username)
	}
}

// A code outside the table is a guess, and the log used to state it as a fact.
// An entry that keeps drawing one is never passed over, so this line is the
// only place that says what happened.
func TestAnUnknownRetCodeIsReportedAsUnknown(t *testing.T) {
	dir := t.TempDir()
	logging.Log.Init(dir, true)
	t.Cleanup(logging.Log.CloseFile)

	sp := &stubPortal{online: false, loginBody: `{"result":0,"ret_code":"99"}`}
	svc := NewService(sp.start(t))
	svc.tick()

	data, err := os.ReadFile(filepath.Join(dir, "app.log"))
	if err != nil {
		t.Fatalf("reading the log: %v", err)
	}
	log := string(data)
	if !strings.Contains(log, "not one of the codes this program knows") {
		t.Errorf("the log does not say the code is unknown:\n%s", log)
	}
	if strings.Contains(log, "portal-side failure") {
		t.Errorf("the log still states a guess as a fact:\n%s", log)
	}
	// The list is not walked either way, which is the behaviour the reader has to
	// be able to predict from the line.
	if _, logins := sp.counts(); logins != 1 {
		t.Errorf("logins = %d, want the round to stop at the first entry", logins)
	}
}

// A code the portal does document is named, with what the portal calls it, so the
// two cases can be told apart in the log.
func TestAKnownRetCodeIsReportedWithItsMeaning(t *testing.T) {
	dir := t.TempDir()
	logging.Log.Init(dir, true)
	t.Cleanup(logging.Log.CloseFile)

	sp := &stubPortal{online: false, loginBody: `{"result":0,"ret_code":"3"}`}
	svc := NewService(sp.start(t))
	svc.tick()

	data, err := os.ReadFile(filepath.Join(dir, "app.log"))
	if err != nil {
		t.Fatalf("reading the log: %v", err)
	}
	if log := string(data); !strings.Contains(log, "portal busy, try again later") {
		t.Errorf("the log does not name the answer:\n%s", log)
	}
}

// A portal that cannot be read for a while is not a session that dropped. The
// outage was measured from the last online reading, so every round whose answer
// could not be read claimed the session had been down for that long, and the
// round that found it online again claimed it had come back. Nothing had
// happened to the session.
func TestAnUnreadableRoundDoesNotClaimTheSessionDropped(t *testing.T) {
	dir := t.TempDir()
	logging.Log.Init(dir, true)
	t.Cleanup(logging.Log.CloseFile)

	sp := &stubPortal{online: true}
	svc := NewService(sp.start(t))

	// One round that reads, so there is a last online reading to measure from.
	svc.tick()

	sp.omitResult = true
	svc.tick()
	svc.tick()

	sp.omitResult = false
	svc.tick()

	data, err := os.ReadFile(filepath.Join(dir, "app.log"))
	if err != nil {
		t.Fatalf("reading the log: %v", err)
	}
	log := string(data)
	if strings.Contains(log, "offline for") {
		t.Errorf("the log says the session was offline, and it never was:\n%s", log)
	}
	if strings.Contains(log, "back online") {
		t.Errorf("the log claims a recovery that never happened:\n%s", log)
	}
	if !strings.Contains(log, "the state has not been readable for") {
		t.Errorf("the log does not say what could not be read:\n%s", log)
	}
	// The reading that could not be made is still not a fault, so the interface
	// is not shown one.
	if got := svc.Snapshot().State; got != StateOnline {
		t.Errorf("State = %v, want it back to Online", got)
	}
}

// stubForge is the release page the tests drive, standing in for the look
// internal/app hands the loop. It answers with what the test set and remembers
// what it was asked, so a test can assert that the forge was left alone as well
// as what it was told.
type stubForge struct {
	// client, current and target drive a real look instead: a client pointed at
	// a closed address is a release page that cannot be reached, the case the
	// loop has to survive.
	client  *update.Client
	current update.Version
	target  update.Target
	// check is what a look answers with, and checkErr how a look fails.
	check    update.Check
	checkErr error
	// installed is the program file an install reports, installErr how one fails.
	installed  string
	installErr error
	// block, when set, holds a look open until it is closed, so a test can see
	// what the loop does while a release page is answering slowly.
	block chan struct{}

	mu       sync.Mutex
	channels []update.Channel
	// ctxs is the context of every look, so a test can see that a look given up
	// on was cancelled as well as abandoned.
	ctxs     []context.Context
	releases []update.Release
}

func (f *stubForge) Check(ctx context.Context, ch update.Channel) (update.Check, error) {
	f.mu.Lock()
	f.channels = append(f.channels, ch)
	f.ctxs = append(f.ctxs, ctx)
	client, current, target := f.client, f.current, f.target
	check, err := f.check, f.checkErr
	block := f.block
	f.mu.Unlock()

	// Outside the lock: the test that set this is the one that closes it.
	if block != nil {
		<-block
	}

	if client != nil {
		return client.Check(ctx, ch, current, target)
	}
	return check, err
}

func (f *stubForge) Install(_ context.Context, rel update.Release) (string, error) {
	f.mu.Lock()
	f.releases = append(f.releases, rel)
	installed, err := f.installed, f.installErr
	f.mu.Unlock()
	return installed, err
}

// asked is the channel of every look, in the order they were made.
func (f *stubForge) asked() []update.Channel {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]update.Channel(nil), f.channels...)
}

// contexts is the context of every look, in the order they were made.
func (f *stubForge) contexts() []context.Context {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]context.Context(nil), f.ctxs...)
}

// installedReleases is every release the forge was asked to install.
func (f *stubForge) installedReleases() []update.Release {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]update.Release(nil), f.releases...)
}

// newLook is a release the test forge offers, with the flags a test sets.
func newLook(newer, signed, installable bool) update.Check {
	return update.Check{
		Current: "1.3.0-alpha.1",
		Latest:  "1.4.0",
		Channel: update.Stable,
		Newer:   newer,
		Signed:  signed,
		Release: update.Release{Tag: "v1.4.0"},
		// The reason names a package manager, which is the ordinary answer on a
		// platform whose builds arrive inside a package.
		Install: update.Install{
			Possible: installable,
			Reason:   "this copy was installed by the package manager",
		},
	}
}

// updateService is a service looking for a release: an online portal, the switch
// the reader turned on, and the release page handed in.
func updateService(t *testing.T, forge *stubForge) *Service {
	t.Helper()
	sp := &stubPortal{online: true, loginBody: `{"result":1,"ret_code":"0"}`}
	cfg := sp.start(t)
	cfg.CheckForUpdates = true
	svc := NewService(cfg)
	svc.SetUpdater(forge)
	return svc
}

// updateRound is the two checks a look at the release page takes: the one that
// starts it, and the next one, which publishes what it found. The look runs on a
// goroutine of its own, so a test waits for it between the two.
func updateRound(svc *Service) Snapshot {
	svc.tick()
	svc.updateWG.Wait()
	svc.tick()
	return svc.Snapshot()
}

// mustVersion is a version a test compares against.
func mustVersion(t *testing.T, tag string) update.Version {
	t.Helper()
	v, err := update.ParseVersion(tag)
	if err != nil {
		t.Fatalf("ParseVersion(%q): %v", tag, err)
	}
	return v
}

func TestNoLookForAReleaseWhileTheSwitchIsOff(t *testing.T) {
	// The switch is the reader's, and it is off until they turn it on. With it
	// off the forge is not asked, so no check happens while they have not asked
	// for one.
	sp := &stubPortal{online: true, loginBody: `{"result":1,"ret_code":"0"}`}
	cfg := sp.start(t)
	forge := &stubForge{}
	svc := NewService(cfg)
	svc.SetUpdater(forge)

	snap := updateRound(svc)

	if got := forge.asked(); len(got) != 0 {
		t.Errorf("the release page was asked %v while checkForUpdates is off", got)
	}
	if snap.Update != nil {
		t.Errorf("Update = %+v, want nothing reported while the check is off", snap.Update)
	}
}

func TestTheReleasePageIsAskedOnTheConfiguredChannel(t *testing.T) {
	cases := []struct {
		setting string
		want    update.Channel
	}{
		// A configuration written by hand may hold anything, and a name this
		// program does not know must not decide which releases are offered.
		{"", update.Stable},
		{"stable", update.Stable},
		{"prerelease", update.Prerelease},
		{"beta", update.Stable},
		{"STABLE", update.Stable},
	}

	for _, c := range cases {
		t.Run(fmt.Sprintf("updateChannel %q", c.setting), func(t *testing.T) {
			forge := &stubForge{}
			svc := updateService(t, forge)
			svc.cfg.UpdateChannel = c.setting

			updateRound(svc)

			got := forge.asked()
			if len(got) != 1 || got[0] != c.want {
				t.Errorf("the release page was asked on %v, want one look on %s", got, c.want)
			}
		})
	}
}

func TestTheReleasePageIsAskedAtMostOnceBetweenLooks(t *testing.T) {
	forge := &stubForge{}
	svc := updateService(t, forge)

	svc.tick()
	svc.updateWG.Wait()
	svc.tick()
	svc.updateWG.Wait()

	if got := forge.asked(); len(got) != 1 {
		t.Fatalf("the release page was asked %d times over two checks, want one", len(got))
	}
	// The wait is what keeps a loop that runs every fifteen seconds from asking
	// a server the project pays for on every round.
	svc.mu.Lock()
	wait := time.Until(svc.nextUpdateAt)
	svc.mu.Unlock()
	if wait <= 0 || wait > updateInterval {
		t.Errorf("the next look is in %s, want it within %s", wait, updateInterval)
	}

	// Once the wait is over the forge is asked again.
	svc.mu.Lock()
	svc.nextUpdateAt = time.Now().Add(-time.Second)
	svc.mu.Unlock()
	svc.tick()
	svc.updateWG.Wait()

	if got := forge.asked(); len(got) != 2 {
		t.Errorf("the release page was asked %d times, want one look more", len(got))
	}
}

func TestAReleasePageThatCannotBeReachedLeavesTheSessionAlone(t *testing.T) {
	sp := &stubPortal{online: true, loginBody: `{"result":1,"ret_code":"0"}`}
	cfg := sp.start(t)
	cfg.CheckForUpdates = true
	svc := NewService(cfg)
	// A real client pointed at an address that is closed is the release page a
	// machine with no route to the forge sees.
	svc.SetUpdater(&stubForge{
		client:  update.NewClient(closedBase(t), "zqlan/SDAutoLogin"),
		current: mustVersion(t, "1.3.0-alpha.1"),
		target:  update.Native(filepath.Join(t.TempDir(), "SDAutoLogin")),
	})

	snap := updateRound(svc)
	if snap.State != StateOnline {
		t.Errorf("State = %v, want the session as the portal reported it", snap.State)
	}
	if snap.LastError != "" {
		t.Errorf("LastError = %q, want no fault of the session", snap.LastError)
	}
	if snap.Update != nil {
		t.Errorf("Update = %+v, want nothing reported", snap.Update)
	}
	if queries, logins := sp.counts(); queries == 0 || logins != 0 {
		t.Errorf("queries=%d logins=%d, want a check and no login", queries, logins)
	}
}

func TestANewerReleaseIsInstalledWhenThisCopyCanTakeIt(t *testing.T) {
	forge := &stubForge{
		check:     newLook(true, true, true),
		installed: "/opt/sdautologin/SDAutoLogin",
	}
	svc := updateService(t, forge)

	snap := updateRound(svc)

	got := forge.installedReleases()
	if len(got) != 1 || got[0].Tag != "v1.4.0" {
		t.Fatalf("installed %v, want the release the check found", got)
	}
	if snap.Update == nil {
		t.Fatal("the look was not reported in the snapshot")
	}
	if snap.Update.Installed != "/opt/sdautologin/SDAutoLogin" {
		t.Errorf("Installed = %q, want the file that was written", snap.Update.Installed)
	}
	if !strings.Contains(snap.Update.Message, "takes effect on the next start") {
		t.Errorf("Message = %q, want it to say what was installed", snap.Update.Message)
	}
	if snap.State != StateOnline {
		t.Errorf("State = %v, want the session untouched by the install", snap.State)
	}
}

func TestAReleaseIsNotInstalledWithoutASigningKey(t *testing.T) {
	// The build the sources carry has no key compiled in, so a look reports the
	// release and downloads nothing: what the server handed over would be what
	// runs.
	forge := &stubForge{check: newLook(true, false, true)}
	svc := updateService(t, forge)

	snap := updateRound(svc)

	if got := forge.installedReleases(); len(got) != 0 {
		t.Errorf("installed %v, want nothing installed without a key", got)
	}
	if snap.Update == nil || !snap.Update.Newer || snap.Update.Signed {
		t.Fatalf("Update = %+v, want the release reported without a key", snap.Update)
	}
	if !strings.Contains(snap.Update.Message, "no signing key") {
		t.Errorf("Message = %q, want it to say the build carries no key", snap.Update.Message)
	}
	if snap.State != StateOnline {
		t.Errorf("State = %v, want the session untouched", snap.State)
	}
}

func TestAReleaseIsNotInstalledWhenThisCopyCannotReplaceItself(t *testing.T) {
	forge := &stubForge{check: newLook(true, true, false)}
	svc := updateService(t, forge)

	snap := updateRound(svc)

	if got := forge.installedReleases(); len(got) != 0 {
		t.Errorf("installed %v, want this copy to install nothing", got)
	}
	if snap.Update == nil {
		t.Fatal("the look was not reported in the snapshot")
	}
	if snap.Update.Installable {
		t.Error("Installable is true, and this copy cannot put a release in place")
	}
	if snap.Update.Reason == "" || !strings.Contains(snap.Update.Message, snap.Update.Reason) {
		t.Errorf("Update = %+v, want the reason this copy cannot install it", snap.Update)
	}
}

func TestAFailedInstallIsReportedAndLeavesTheSessionAlone(t *testing.T) {
	forge := &stubForge{
		check:      newLook(true, true, true),
		installErr: fmt.Errorf("the archive does not match the published digest"),
	}
	svc := updateService(t, forge)

	snap := updateRound(svc)
	if snap.Update == nil || snap.Update.Installed != "" {
		t.Errorf("Update = %+v, want it reported and nothing installed", snap.Update)
	}
	if snap.State != StateOnline || snap.LastError != "" {
		t.Errorf("State = %v, LastError = %q, want the session alone",
			snap.State, snap.LastError)
	}
}

// The look for a release is a download of a few megabytes, and the loop's job
// is to ask the portal whether the session is still up. The look runs on its
// own, so a release page answering slowly cannot hold up a check.
func TestALookForAReleaseDoesNotHoldUpACheck(t *testing.T) {
	release := make(chan struct{})
	forge := &stubForge{block: release}
	svc := updateService(t, forge)
	t.Cleanup(func() {
		// Released first, so the look ends whether or not it was waited for.
		close(release)
		svc.Stop()
	})

	// The first check is due a look, since no look has happened yet. It has to
	// come back while that look is still open.
	done := make(chan struct{})
	go func() {
		svc.tick()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("a check of the portal waited for the look at the release page")
	}

	// The look is genuinely open, so the check above came back for the reason
	// this test is about and not because nothing was started.
	deadline := time.Now().Add(5 * time.Second)
	for len(forge.asked()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the release page was never asked, so this proves nothing")
		}
		time.Sleep(5 * time.Millisecond)
	}
	select {
	case <-release:
		t.Fatal("the look had already finished, so this proves nothing")
	default:
	}
}

// The check button on the settings page is the reader asking, so it runs whether
// or not the automatic check is switched on, and it does not wait out the
// interval the automatic one keeps to.
func TestAManualLookRunsWithTheSwitchOff(t *testing.T) {
	sp := &stubPortal{online: true, loginBody: `{"result":1,"ret_code":"0"}`}
	cfg := sp.start(t)
	cfg.CheckForUpdates = false
	forge := &stubForge{check: update.Check{Current: "1.2.0", Newer: false}}
	svc := NewService(cfg)
	svc.SetUpdater(forge)

	if !svc.CheckForUpdateNow() {
		t.Fatal("the manual look was refused although there is a release page")
	}
	// The look runs on its own, so it is waited for and not assumed: what is under
	// test here is that it was started at all.
	svc.updateWG.Wait()
	if got := forge.asked(); len(got) != 1 {
		t.Errorf("the release page was asked %v, want exactly once", got)
	}
}

// A run with no release page to ask says so, and does not pretend a look
// happened.
func TestAManualLookWithoutAReleasePageIsRefused(t *testing.T) {
	sp := &stubPortal{online: true, loginBody: `{"result":1,"ret_code":"0"}`}
	svc := NewService(sp.start(t))
	if svc.CheckForUpdateNow() {
		t.Error("a look was reported as started although there is nothing to look with")
	}
}

// waitLog records the pauses a round makes, so a test can assert the wait between
// two accounts without spending it.
type waitLog struct {
	mu    sync.Mutex
	waits []time.Duration
}

func (w *waitLog) sleep(d time.Duration) {
	w.mu.Lock()
	w.waits = append(w.waits, d)
	w.mu.Unlock()
}

func (w *waitLog) all() []time.Duration {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]time.Duration(nil), w.waits...)
}

// recordWaits makes the pauses of a round visible to the test instead of spent.
func recordWaits(svc *Service) *waitLog {
	w := &waitLog{}
	svc.mu.Lock()
	svc.sleep = w.sleep
	svc.mu.Unlock()
	return w
}

// shortenStopWaits makes the bounds Stop gives up a check and a look for a release
// within nothing a test has to spend.
func shortenStopWaits(t *testing.T, loop, updates time.Duration) {
	t.Helper()
	previousLoop, previousUpdates := stopWaitTimeout, updateStopTimeout
	stopWaitTimeout, updateStopTimeout = loop, updates
	t.Cleanup(func() {
		stopWaitTimeout, updateStopTimeout = previousLoop, previousUpdates
	})
}

// TestTheRoundWaitsBetweenTwoAccounts covers the throttle on a list of accounts: a
// portal that refuses an entry used to be handed the next one at once, so the whole
// list of passwords went out in one burst. The first account still goes out at
// once, and every pair after it is separated.
func TestTheRoundWaitsBetweenTwoAccounts(t *testing.T) {
	refused := `{"result":0,"ret_code":"1"}`
	sp := &stubPortal{online: false, loginBodies: []string{refused, refused, refused}}
	cfg := twoAccounts(sp.start(t))
	cfg.Accounts = append(cfg.Accounts, config.Account{Username: "s1111111", Password: "third", ISPs: []string{""}})
	svc := NewService(cfg)
	waits := recordWaits(svc)

	svc.tick()

	if got := sp.submitted(); len(got) != 3 {
		t.Fatalf("the portal was asked for %v, want all three entries tried in one round", got)
	}
	// One wait between the first and the second account and one between the second
	// and the third, and none before the first.
	got := waits.all()
	if len(got) != 2 {
		t.Fatalf("the round waited %v, want one wait between each pair of accounts", got)
	}
	for i, wait := range got {
		if wait < loginSpacing || wait > loginSpacing+loginSpacingJitter {
			t.Errorf("wait %d is %s, want it within [%s, %s]", i+1, wait,
				loginSpacing, loginSpacing+loginSpacingJitter)
		}
	}
}

// TestTheRoundDoesNotWaitBeforeTheFirstAccount is the other half of the throttle: an
// installation with one account never waits, and the account that is refused alone
// is submitted at once.
func TestTheRoundDoesNotWaitBeforeTheFirstAccount(t *testing.T) {
	sp := &stubPortal{online: false, loginBody: `{"result":0,"ret_code":"1"}`}
	svc := NewService(sp.start(t))
	waits := recordWaits(svc)

	svc.tick()

	if got := waits.all(); len(got) != 0 {
		t.Errorf("the round waited %v with a single account", got)
	}
	if _, logins := sp.counts(); logins != 1 {
		t.Errorf("logins = %d, want the single account submitted once", logins)
	}
}

// TestLoginSpacingStaysWithinItsBounds covers the waits the throttle is built from:
// the wait is never shorter than the floor and never longer than the floor plus the
// jitter, whatever a draw says, and a draw outside [0,1) is clamped rather than
// trusted.
func TestLoginSpacingStaysWithinItsBounds(t *testing.T) {
	floor, ceiling := loginSpacing, loginSpacing+loginSpacingJitter
	spacing := func(rnd float64) time.Duration {
		return addJitter(loginSpacing, float64(loginSpacingJitter), rnd)
	}
	if got := spacing(0); got != floor {
		t.Errorf("with no jitter the wait is %s, want the floor %s", got, floor)
	}
	if got := spacing(1); got != ceiling {
		t.Errorf("with the largest draw the wait is %s, want %s", got, ceiling)
	}
	if got := spacing(-1); got != floor {
		t.Errorf("a negative draw gave %s, want the floor %s", got, floor)
	}
	if got := spacing(2); got != ceiling {
		t.Errorf("a draw above one gave %s, want the largest wait %s", got, ceiling)
	}
	for i := 0; i <= 1000; i++ {
		rnd := float64(i) / 1000
		if got := spacing(rnd); got < floor || got > ceiling {
			t.Fatalf("a draw of %v gave %s, want it within [%s, %s]", rnd, got, floor, ceiling)
		}
	}
}

// TestAddJitterGivesTheNumbersTheThreeFunctionsItReplacedGave pins the arithmetic the
// merge was allowed to move and did not. addJitter, applied the way each of its three
// callers applies it, returns exactly what spreadUp, spacingBeforeNextLogin and
// spreadDown returned, draw for draw. The three forms the merge replaced are written
// out here as the oracle, draws outside [0,1) and waits whose quarter is not a whole
// nanosecond included: that is where a merge passing a Duration instead of the
// float64 spread drifts by a nanosecond, and no test of the loop's behaviour would
// notice.
func TestAddJitterGivesTheNumbersTheThreeFunctionsItReplacedGave(t *testing.T) {
	draws := []float64{-2, -0.5, -0.001, 0, 0.001, 0.25, 0.5, 0.75, 0.8, 0.999999, 1, 1.5, 2}
	// Waits whose quarter is a whole nanosecond are the easy half; the odd ones are
	// the half that catches an intermediate truncation.
	waits := []time.Duration{0, 1, 3, 5, 7, 999, time.Second, 15 * time.Second, 5*time.Minute + 3, time.Hour}

	spreadUpBefore := func(wait time.Duration, rnd float64) time.Duration {
		switch {
		case rnd <= 0:
			return wait
		case rnd > 1:
			rnd = 1
		}
		return wait + time.Duration(float64(wait)*backoffJitterFraction*rnd)
	}
	spacingBefore := func(rnd float64) time.Duration {
		switch {
		case rnd < 0:
			rnd = 0
		case rnd > 1:
			rnd = 1
		}
		return loginSpacing + time.Duration(float64(loginSpacingJitter)*rnd)
	}

	for _, wait := range waits {
		for _, rnd := range draws {
			want := spreadUpBefore(wait, rnd)
			if got := addJitter(wait, float64(wait)*backoffJitterFraction, rnd); got != want {
				t.Errorf("addJitter(%s, a quarter of it, %v) = %s, want the %s spreadUp gave",
					wait, rnd, got, want)
			}
		}
	}
	for _, rnd := range draws {
		want := spacingBefore(rnd)
		if got := addJitter(loginSpacing, float64(loginSpacingJitter), rnd); got != want {
			t.Errorf("addJitter(%s, %s, %v) = %s, want the %s spacingBeforeNextLogin gave",
				loginSpacing, loginSpacingJitter, rnd, got, want)
		}
	}

	// And the third of them, the one the campus path spreads downwards: the same grid,
	// the expression it became and the function its call site still names.
	spreadDownBefore := func(wait time.Duration, rnd float64) time.Duration {
		switch {
		case rnd <= 0:
			return wait
		case rnd > 1:
			rnd = 1
		}
		return wait - time.Duration(float64(wait)*backoffJitterFraction*rnd)
	}
	for _, wait := range waits {
		for _, rnd := range draws {
			want := spreadDownBefore(wait, rnd)
			if got := addJitter(wait, -float64(wait)*backoffJitterFraction, rnd); got != want {
				t.Errorf("addJitter(%s, minus a quarter of it, %v) = %s, want the %s spreadDown gave",
					wait, rnd, got, want)
			}
			if got := spreadDown(wait, rnd); got != want {
				t.Errorf("spreadDown(%s, %v) = %s, want the %s it gave before the merge",
					wait, rnd, got, want)
			}
		}
	}

	// The production call site too, walked the way it was walked before the merge:
	// this is the half that catches a call site handing addJitter a Duration, because
	// here the spread is the one nextBackoff itself computes.
	for _, base := range []time.Duration{1, 3, 5, 999, time.Second, 15 * time.Second, 5*time.Minute + 3} {
		for _, failures := range []int{1, 2, 3, 9} {
			for _, rnd := range draws {
				want := spreadUpBefore(growWait(base, maxBackoff, failures), rnd)
				if got := nextBackoff(base, failures, rnd, 0); got != want {
					t.Errorf("nextBackoff(%s, %d, %v) = %s, want the %s the pre-merge chain gave",
						base, failures, rnd, got, want)
				}
			}
		}
	}
}

// TestTheBackoffDoublesAndStopsGrowing covers the sequence the loop grows its wait
// with: the first failed round waits the ordinary interval, so a single failed round
// is retried exactly as it was before there was any backoff, and every round after
// it waits twice as long as the one before, up to the cap.
func TestTheBackoffDoublesAndStopsGrowing(t *testing.T) {
	const base = 15 * time.Second
	want := []time.Duration{
		15 * time.Second,
		30 * time.Second,
		60 * time.Second,
		120 * time.Second,
		240 * time.Second,
		maxBackoff,
		maxBackoff,
		maxBackoff,
	}
	for i, w := range want {
		if got := nextBackoff(base, i+1, 0, 0); got != w {
			t.Errorf("after %d failed rounds in a row the wait is %s, want %s", i+1, got, w)
		}
	}
	// A round that did not fail waits the interval it was given, and a base of zero
	// has no wait to grow.
	if got := nextBackoff(base, 0, 0.5, 0); got != base {
		t.Errorf("with no failures the wait is %s, want the interval %s", got, base)
	}
	if got := nextBackoff(base, -1, 0.5, 0); got != base {
		t.Errorf("with a negative count the wait is %s, want the interval %s", got, base)
	}
	if got := nextBackoff(0, 5, 0.5, 0); got != 0 {
		t.Errorf("with no interval the wait is %s, want 0", got)
	}
	// The ceiling is max(maxBackoff, base), so an interval longer than maxBackoff
	// is left alone by a failure instead of being cut down to it.
	if got := nextBackoff(time.Hour, 1, 0, 0); got != time.Hour {
		t.Errorf("an interval above the ceiling gave %s, want it left at %s", got, time.Hour)
	}
	if got := nextBackoff(time.Hour, 9, 0, 0); got != time.Hour {
		t.Errorf("a long run of failures on that interval gave %s, want it left at %s", got, time.Hour)
	}
	// The reported case: fifteen minutes with one failed round used to come back
	// as five, so a reader who set the checks far apart got them three times as
	// often as soon as the portal hiccuped.
	for failures := 1; failures <= 5; failures++ {
		if got := nextBackoff(15*time.Minute, failures, 0, 0); got < 15*time.Minute {
			t.Errorf("after %d failed rounds a 15m interval gave %s, want no shorter than the interval", failures, got)
		}
	}
}

// TestTheBackoffJitterIsAddedWithinItsBound covers the random part: it is added to
// the wait and never subtracted from it, it is never more than the share allowed,
// and the cap bounds the wait with the jitter on it as well.
func TestTheBackoffJitterIsAddedWithinItsBound(t *testing.T) {
	const base = 15 * time.Second
	plain := nextBackoff(base, 4, 0, 0)
	most := nextBackoff(base, 4, 1, 0)
	if want := plain + time.Duration(float64(plain)*backoffJitterFraction); most != want {
		t.Errorf("the largest draw gave %s, want %s", most, want)
	}
	if most <= plain {
		t.Fatalf("the jitter is %s on top of %s, want it added", most-plain, plain)
	}
	for i := 1; i <= 1000; i++ {
		rnd := float64(i) / 1001
		if got := nextBackoff(base, 4, rnd, 0); got < plain || got > most {
			t.Fatalf("a draw of %v gave %s, want it within [%s, %s]", rnd, got, plain, most)
		}
	}
	// A draw outside [0,1) is clamped: nothing waits longer than the wait plus the
	// share of it the jitter may add. An interval longer than the ceiling is its
	// own ceiling, so an hour stays an hour plus that share.
	if got, want := nextBackoff(time.Hour, 9, 2, 0), time.Hour+time.Duration(float64(time.Hour)*backoffJitterFraction); got != want {
		t.Errorf("with the largest draw on a long interval the wait is %s, want %s", got, want)
	}
}

// TestAFailedRoundMakesTheNextCheckWaitLonger covers the wiring: the round decides
// the wait the loop keeps, and a round that reads the portal puts the ordinary
// interval back.
func TestAFailedRoundMakesTheNextCheckWaitLonger(t *testing.T) {
	// The portal is reachable, says the session is down, and answers every login
	// with the code it documents for "portal busy": the account is not at fault, so
	// the round ends there and the wait grows.
	sp := &stubPortal{online: false, loginBody: `{"result":0,"ret_code":"3"}`}
	cfg := twoAccounts(sp.start(t))
	svc := NewService(cfg)
	base := time.Duration(cfg.CheckIntervalSeconds) * time.Second

	svc.tick()
	first := svc.waitBeforeNextCheck(base)
	if first < base || first > base+base/4 {
		t.Fatalf("after one failed round the next check is in %s, want it within [%s, %s]",
			first, base, base+base/4)
	}

	svc.tick()
	second := svc.waitBeforeNextCheck(base)
	if second < 2*base || second > 2*base+base/2 {
		t.Fatalf("after two failed rounds the next check is in %s, want it within [%s, %s]",
			second, 2*base, 2*base+base/2)
	}

	// The portal is read again, so there is nothing left to back off from.
	sp.online = true
	svc.tick()
	if got := svc.waitBeforeNextCheck(base); got != base {
		t.Errorf("after a round that read the portal the next check is in %s, want the interval %s", got, base)
	}
}

// TestAnUnreadableRoundAlsoWaitsLonger: a portal that answers nothing usable is the
// portal's own trouble as well, and the loop waits longer for it too.
func TestAnUnreadableRoundAlsoWaitsLonger(t *testing.T) {
	sp := &stubPortal{online: false, omitResult: true}
	cfg := sp.start(t)
	svc := NewService(cfg)
	base := time.Duration(cfg.CheckIntervalSeconds) * time.Second

	svc.tick()
	svc.tick()

	if got := svc.waitBeforeNextCheck(base); got < 2*base {
		t.Errorf("after two rounds that could not be read the next check is in %s, want at least %s", got, 2*base)
	}
}

// TestALongFailureRunSaysTheChecksAreSlower covers what a reader sees: the wait
// growing is said out loud when it first doubles, so a portal that is down is not
// mistaken for a program that is stuck.
func TestALongFailureRunSaysTheChecksAreSlower(t *testing.T) {
	dir := t.TempDir()
	logging.Log.Init(dir, true)
	t.Cleanup(logging.Log.CloseFile)

	base := closedBase(t)
	svc := NewService(&config.Config{
		PortalBaseURL:        base + "/",
		EportalURL:           base + "/eportal/",
		CheckIntervalSeconds: 5,
		HTTPTimeoutSeconds:   5,
		AutoLogin:            true,
		// On the campus network, the portal down: the wait that grows is the portal's
		// own trouble.
		CampusCIDRs: []string{campusRangeOfTheTestPortal},
	})

	svc.tick()
	svc.tick()

	data, err := os.ReadFile(filepath.Join(dir, "app.log"))
	if err != nil {
		t.Fatalf("reading the log: %v", err)
	}
	if log := string(data); !strings.Contains(log, "the portal has been unreachable for 2 checks in a row") {
		t.Errorf("the log does not say the portal keeps failing and the checks are slower:\n%s", log)
	}
}

// TestAPersistentFailureSaysItOnce covers what a reader sees across a run of
// failed rounds: the wait grows every round, and repeating the line every round
// would bury everything else in the log. With the verbose log off, the one line
// this earns is a warning on the round whose wait has just doubled, and the rounds
// after it leave nothing behind.
func TestAPersistentFailureSaysItOnce(t *testing.T) {
	dir := t.TempDir()
	logging.Log.Init(dir, true)
	t.Cleanup(logging.Log.CloseFile)
	verbose := logging.Log.Verbose()
	logging.Log.SetVerbose(false)
	t.Cleanup(func() { logging.Log.SetVerbose(verbose) })

	base := closedBase(t)
	svc := NewService(&config.Config{
		PortalBaseURL:        base + "/",
		EportalURL:           base + "/eportal/",
		CheckIntervalSeconds: 5,
		HTTPTimeoutSeconds:   5,
		AutoLogin:            true,
		// On the campus network, the portal down: the wait that grows is the portal's
		// own trouble.
		CampusCIDRs: []string{campusRangeOfTheTestPortal},
	})

	// Six rounds in a row against a portal that answers nothing.
	for i := 0; i < 6; i++ {
		svc.tick()
	}

	data, err := os.ReadFile(filepath.Join(dir, "app.log"))
	if err != nil {
		t.Fatalf("reading the log: %v", err)
	}
	said := 0
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.Contains(line, "checks in a row, the next check is in") {
			continue
		}
		if !strings.Contains(line, "WARN") {
			continue
		}
		said++
		if !strings.Contains(line, "has been unreachable for 2 checks in a row") {
			t.Errorf("the warning names another round: %q", line)
		}
	}
	if said != 1 {
		t.Errorf("the growing wait was said %d times over six failed rounds, want once:\n%s", said, data)
	}
}

// TestStopGivesUpOnACheckThatWillNotFinish covers the bound on closing: a portal
// that never answers must not hold the program open. The check is not killed (it
// cannot be, its request having no context), it is given up on, and the loop ends
// by itself as soon as the request does.
func TestStopGivesUpOnACheckThatWillNotFinish(t *testing.T) {
	release := make(chan struct{})
	var letGo sync.Once
	drop := func() { letGo.Do(func() { close(release) }) }
	entered := make(chan struct{})
	var once sync.Once

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "eportal") {
			_, _ = io.WriteString(w, "var v4ip = '203.0.113.7';")
			return
		}
		once.Do(func() { close(entered) })
		<-release
		_, _ = io.WriteString(w, `{"result":"0"}`)
	}))
	t.Cleanup(srv.Close)
	// Registered after the server, so it runs before it: the request that was left
	// in flight has to finish before the server may be closed.
	t.Cleanup(drop)

	svc := NewService(&config.Config{
		PortalBaseURL:        srv.URL + "/",
		EportalURL:           srv.URL + "/eportal/",
		CheckIntervalSeconds: 5,
		HTTPTimeoutSeconds:   30,
	})
	// The round that is given up on is not allowed to report the session either, so
	// what the interface is shown after this is the answer of a live loop and nothing
	// else.
	var mu sync.Mutex
	var published int
	svc.SetListener(func(Snapshot) {
		mu.Lock()
		published++
		mu.Unlock()
	})
	shortenStopWaits(t, 100*time.Millisecond, 100*time.Millisecond)

	svc.Start()
	<-entered

	asked := time.Now()
	stopped := make(chan struct{})
	go func() {
		svc.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Fatal("Stop did not return while a check was in flight")
	}
	if elapsed := time.Since(asked); elapsed > time.Second {
		t.Errorf("Stop took %s while a check would not finish, want it to give up within the bound", elapsed)
	}

	svc.mu.Lock()
	done := svc.done
	svc.mu.Unlock()

	mu.Lock()
	shown := published
	mu.Unlock()

	// Nothing is left behind: the loop that was given up on ends on its own once the
	// request it is in finishes, and the answer it had been waiting for is not
	// published.
	drop()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Error("the loop that was given up on never ended")
	}
	mu.Lock()
	defer mu.Unlock()
	if published != shown {
		t.Errorf("the round of the loop that was given up on published %d snapshot(s), want none",
			published-shown)
	}
}

// TestStopDoesNotWaitForALookAtTheReleasePage covers the other thing that used to
// hold closing open: a release being downloaded. The look is cancelled and waited
// for only briefly, so a release page that does not answer does not keep the program
// from closing.
func TestStopDoesNotWaitForALookAtTheReleasePage(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })

	forge := &stubForge{block: release}
	svc := updateService(t, forge)
	shortenStopWaits(t, 100*time.Millisecond, 20*time.Millisecond)

	svc.Start()
	deadline := time.Now().Add(10 * time.Second)
	for len(forge.asked()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the release page was never asked, so this proves nothing")
		}
		time.Sleep(5 * time.Millisecond)
	}

	asked := time.Now()
	stopped := make(chan struct{})
	go func() {
		svc.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Fatal("Stop did not return with a look at the release page in flight")
	}
	if elapsed := time.Since(asked); elapsed > time.Second {
		t.Errorf("Stop took %s with a look in flight, want it to give up within the bound", elapsed)
	}

	// The look was cancelled, so a download in flight is aborted rather than left
	// running behind a program that is closing.
	ctxs := forge.contexts()
	if len(ctxs) == 0 {
		t.Fatal("no look was recorded")
	}
	if ctxs[0].Err() == nil {
		t.Error("the look was not cancelled when the loop was stopped")
	}
}

// TestAManualLookAfterAStopIsNotCancelled: the context a stopped run leaves behind
// is cancelled, so the reader asking for a look then has to be given one of its own
// instead of a request that comes back cancelled.
func TestAManualLookAfterAStopIsNotCancelled(t *testing.T) {
	forge := &stubForge{check: update.Check{Current: "1.2.0", Newer: false}}
	svc := updateService(t, forge)

	svc.Start()
	// Waited for rather than assumed: a round a stop lands in front of is dropped,
	// since its loop's generation is no longer the live one, and this test needs the
	// look the loop made to compare the manual one against.
	deadline := time.Now().Add(10 * time.Second)
	for len(forge.asked()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the release page was never asked by the loop, so this proves nothing")
		}
		time.Sleep(5 * time.Millisecond)
	}
	svc.Stop()

	if !svc.CheckForUpdateNow() {
		t.Fatal("the manual look was refused although there is a release page")
	}
	svc.updateWG.Wait()

	ctxs := forge.contexts()
	if len(ctxs) < 2 {
		t.Fatalf("the release page was asked %d times, want the look of the loop and then the manual one", len(ctxs))
	}
	if err := ctxs[len(ctxs)-1].Err(); err != nil {
		t.Errorf("the manual look after a stop got a cancelled context: %v", err)
	}
}

// hangingPortal is a portal whose first check does not answer until it is let go, so
// a stop lands in the middle of that check. Its login endpoint takes the first login
// and refuses every one after it the way the portal answers a second login for a
// client that is already online.
type hangingPortal struct {
	entered chan struct{}
	release chan struct{}
	letOnce sync.Once

	mu      sync.Mutex
	queries int
	logins  int
}

func (p *hangingPortal) start(t *testing.T) *config.Config {
	t.Helper()

	p.entered = make(chan struct{})
	p.release = make(chan struct{})

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "var v4ip = '203.0.113.7';")
	})
	mux.HandleFunc("/eportal/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("a") == "login" {
			p.mu.Lock()
			p.logins++
			n := p.logins
			p.mu.Unlock()
			if n > 1 {
				_, _ = io.WriteString(w, `{"result":0,"ret_code":"1","msg":"this IP is already online"}`)
				return
			}
			_, _ = io.WriteString(w, `{"result":1,"ret_code":"0"}`)
			return
		}
		p.mu.Lock()
		p.queries++
		n, logins := p.queries, p.logins
		p.mu.Unlock()
		if n == 1 {
			close(p.entered)
			<-p.release
		}
		result := "0"
		if logins > 0 {
			result = "1"
		}
		fmt.Fprintf(w, `{"result":%s,"user_account":"s1234567",`+
			`"online_ip":"203.0.113.7","online_time":"2026-01-01 00:00:00"}`, result)
	})

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	// Registered after the server, so it runs before it: the request the stop left in
	// flight has to finish before the server may be closed.
	t.Cleanup(p.letGo)

	return &config.Config{
		Accounts: []config.Account{
			{Username: "s1234567", Password: "p@ss", ISPs: []string{"@zgyd"}},
		},
		RememberPassword:     true,
		PortalBaseURL:        srv.URL + "/",
		EportalURL:           srv.URL + "/eportal/",
		AccountPrefix:        ",0,",
		CheckIntervalSeconds: 5,
		HTTPTimeoutSeconds:   5,
		AutoLogin:            true,
		JsVersion:            "3.3.3",
	}
}

// letGo releases the check that is hanging, once however often it is asked.
func (p *hangingPortal) letGo() {
	p.letOnce.Do(func() { close(p.release) })
}

func (p *hangingPortal) counts() (queries, logins int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.queries, p.logins
}

// TestAStopDuringACheckDoesNotSignInTwice is the finding of the third pass. Stop
// gives up on a check after stopWaitTimeout and every settings save starts the next
// loop, while the loop it gave up on is still inside that check. The old loop used to
// finish the check, sign in a second time and publish the refusal over the session the
// new loop had just established, so the panel went from Online back to Error "this IP
// is already online".
func TestAStopDuringACheckDoesNotSignInTwice(t *testing.T) {
	sp := &hangingPortal{}
	cfg := sp.start(t)
	// The hung check has to outlive the bounded wait, and the interval has to keep the
	// new loop from checking again on its own.
	cfg.HTTPTimeoutSeconds = 30
	cfg.CheckIntervalSeconds = 3600
	shortenStopWaits(t, 100*time.Millisecond, 100*time.Millisecond)

	svc := NewService(cfg)
	var mu sync.Mutex
	var published []Snapshot
	svc.SetListener(func(s Snapshot) {
		mu.Lock()
		published = append(published, s)
		mu.Unlock()
	})

	svc.Start()
	select {
	case <-sp.entered:
	case <-time.After(10 * time.Second):
		t.Fatal("the first check never reached the portal, so this proves nothing")
	}
	svc.mu.Lock()
	firstRun, firstDone := svc.runID, svc.done
	svc.mu.Unlock()

	asked := time.Now()
	svc.Stop()
	// The existing promise, which the generation must not cost: Stop does not wait for
	// a check that will not finish.
	if elapsed := time.Since(asked); elapsed > time.Second {
		t.Errorf("Stop took %s while a check would not finish, want it to give up within the bound", elapsed)
	}

	// What every settings save does next.
	svc.Start()
	defer svc.Stop()
	svc.mu.Lock()
	secondRun := svc.runID
	svc.mu.Unlock()
	if secondRun == firstRun {
		t.Fatalf("the run that follows the stop has the generation %d of the run before it", firstRun)
	}

	// The session the new loop signs in has to be up before the stalled check is let
	// go: that is the order in which the panel went back to Error.
	deadline := time.Now().Add(10 * time.Second)
	for {
		mu.Lock()
		online := false
		for _, s := range published {
			if s.State == StateOnline {
				online = true
			}
		}
		mu.Unlock()
		if online {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the loop that was started after the stop never reported the session online")
		}
		time.Sleep(5 * time.Millisecond)
	}

	// The check the stop gave up on comes back now, on a loop that is no longer the
	// live one.
	sp.letGo()
	select {
	case <-firstDone:
	case <-time.After(10 * time.Second):
		t.Fatal("the loop that was given up on never ended, so something was left behind")
	}

	if _, logins := sp.counts(); logins != 1 {
		t.Errorf("the portal was asked to sign in %d times, want exactly one: the round of a stopped loop may not sign in", logins)
	}

	mu.Lock()
	defer mu.Unlock()
	online := false
	for _, s := range published {
		if s.State == StateOnline {
			online = true
			continue
		}
		if online {
			t.Errorf("the panel went back from %s to %s (%q) after the session had been reported online",
				StateOnline, s.State, s.Message)
			break
		}
	}
	if !online {
		t.Fatal("no snapshot reported the session online")
	}
}

// TestARoundOfAStoppedLoopPublishesNothing covers the gate itself: a round carries the
// generation it was started with, and a generation a stop invalidated may not ask the
// portal, sign in, move the statistics or publish. The service is stopped first, so
// what is measured is the generation and not the running flag.
func TestARoundOfAStoppedLoopPublishesNothing(t *testing.T) {
	sp := &stubPortal{online: false, afterLogin: boolPtr(true), loginBody: `{"result":1,"ret_code":"0"}`}
	cfg := sp.start(t)
	// A long interval keeps the loop parked after its first round, so the round this
	// test drives is the only one that can act.
	cfg.CheckIntervalSeconds = 3600
	svc := NewService(cfg)

	var mu sync.Mutex
	var published []Snapshot
	svc.SetListener(func(s Snapshot) {
		mu.Lock()
		published = append(published, s)
		mu.Unlock()
	})

	// One round of a live loop, so the generation below is one that really was the live
	// one and not the 0 of a service that never ran.
	svc.Start()
	deadline := time.Now().Add(10 * time.Second)
	for {
		mu.Lock()
		done := len(published) > 0 && published[len(published)-1].State == StateOnline
		mu.Unlock()
		if done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the loop never reported the session online, so this proves nothing")
		}
		time.Sleep(5 * time.Millisecond)
	}
	svc.mu.Lock()
	id := svc.runID
	svc.mu.Unlock()
	svc.Stop()

	queries, logins := sp.counts()
	checks, attempts := svc.stats()
	before := svc.Snapshot()
	mu.Lock()
	wasPublished := len(published)
	mu.Unlock()

	// The round of the loop that is gone, run directly.
	svc.tickOf(id)

	if q, l := sp.counts(); q != queries || l != logins {
		t.Errorf("a round of a stopped loop went to the portal: queries %d -> %d, logins %d -> %d",
			queries, q, logins, l)
	}
	if c, a := svc.stats(); c != checks || a != attempts {
		t.Errorf("a round of a stopped loop moved the statistics: checks %d -> %d, login attempts %d -> %d",
			checks, c, attempts, a)
	}
	mu.Lock()
	now := len(published)
	var spilled []Snapshot
	if now > wasPublished {
		spilled = append(spilled, published[wasPublished:]...)
	}
	mu.Unlock()
	if now != wasPublished {
		t.Errorf("a round of a stopped loop published %d snapshot(s): %+v", now-wasPublished, spilled)
	}
	if got := svc.Snapshot(); DescribeSnapshot(got) != DescribeSnapshot(before) {
		t.Errorf("a round of a stopped loop changed the snapshot to %s, want %s",
			DescribeSnapshot(got), DescribeSnapshot(before))
	}

	// And the publishing path itself, which is the last thing a round does: a
	// snapshot handed over on behalf of a generation that is gone is dropped instead
	// of being shown over the state of the loop that is running.
	svc.publish(id, Snapshot{State: StateError, Message: "a round of a loop that was stopped"})
	mu.Lock()
	afterPublish := len(published)
	mu.Unlock()
	if afterPublish != wasPublished {
		t.Errorf("a snapshot of a stopped loop was published to the interface: %+v",
			published[wasPublished:])
	}
	if got := svc.Snapshot(); DescribeSnapshot(got) != DescribeSnapshot(before) {
		t.Errorf("a snapshot of a stopped loop replaced the one the interface shows: %s, want %s",
			DescribeSnapshot(got), DescribeSnapshot(before))
	}
}

// inFlightPortal holds the first login it is asked for until either the test
// lets it go or the client goes away, and records which logins it could answer.
// A portal that answers a client which has left would be a portal applying a
// login nobody is waiting for, which is the shape P-2 warned about.
type inFlightPortal struct {
	mu       sync.Mutex
	arrived  []string
	answered []string
	aborted  int
	session  string
	entered  chan struct{}
	release  chan struct{}
	onceIn   sync.Once
	onceOut  sync.Once
	onceFree sync.Once
}

func newInFlightPortal() *inFlightPortal {
	return &inFlightPortal{entered: make(chan struct{}), release: make(chan struct{})}
}

func (p *inFlightPortal) start(t *testing.T) *httptest.Server {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "var v4ip = '203.0.113.7';")
	})
	mux.HandleFunc("/eportal/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("a") == "login" {
			account := r.URL.Query().Get("user_account")
			p.mu.Lock()
			p.arrived = append(p.arrived, account)
			first := len(p.arrived) == 1
			p.mu.Unlock()
			if first {
				p.onceIn.Do(func() { close(p.entered) })
				select {
				case <-p.release:
				case <-r.Context().Done():
					p.mu.Lock()
					p.aborted++
					p.mu.Unlock()
					return
				}
			}
			p.mu.Lock()
			p.answered = append(p.answered, account)
			p.session = account
			p.mu.Unlock()
			_, _ = io.WriteString(w, `{"result":1,"ret_code":"0"}`)
			return
		}
		p.mu.Lock()
		session := p.session
		p.mu.Unlock()
		result := "0"
		if session != "" {
			result = "1"
		}
		fmt.Fprintf(w, `{"result":%s,"user_account":%q,"online_ip":"203.0.113.7"}`, result, session)
	})

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	t.Cleanup(p.free)
	return srv
}

// free lets a held login go, so a test that fails before releasing it does not
// leave the server waiting.
func (p *inFlightPortal) free() {
	p.onceFree.Do(func() {
		select {
		case <-p.release:
		default:
			close(p.release)
		}
	})
}

func (p *inFlightPortal) state() (arrived, answered []string, aborted int, session string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.arrived...), append([]string(nil), p.answered...),
		p.aborted, p.session
}

// TestARestartWhileALoginIsInFlightLeavesOneLogin is P-1 and P-2: the loop is
// stopped while its login is with the portal, and the next loop is started on
// another account, which is what a settings save does. Before the run's context
// was cancelled, the login of the stopped loop stayed in flight and its answer
// landed after the new session, so the portal ended up signed in as the account
// the reader had just replaced. Now the request is aborted with the run, the
// loop ends at once instead of being given up on at stopWaitTimeout, and the only
// login the portal answers is the one of the new configuration.
func TestARestartWhileALoginIsInFlightLeavesOneLogin(t *testing.T) {
	p := newInFlightPortal()
	srv := p.start(t)

	// httpTimeoutSeconds is 60: a supported value (the limit is 900) and longer
	// than the shipped stopWaitTimeout of 30 s, which is the case where the old
	// code gave up on the request and left it in flight.
	first := &config.Config{
		Accounts: []config.Account{
			{Username: "s0000001", Password: "p@ss", ISPs: []string{"@zgyd"}},
		},
		RememberPassword:     true,
		PortalBaseURL:        srv.URL + "/",
		EportalURL:           srv.URL + "/eportal/",
		AccountPrefix:        ",0,",
		CheckIntervalSeconds: 3600,
		HTTPTimeoutSeconds:   60,
		AutoLogin:            true,
		JsVersion:            "3.3.3",
	}
	svc := NewService(first)
	svc.Start()
	defer svc.Stop()

	select {
	case <-p.entered:
	case <-time.After(10 * time.Second):
		t.Fatal("the first login was never submitted, so this proves nothing")
	}

	svc.mu.Lock()
	done := svc.done
	svc.mu.Unlock()

	asked := time.Now()
	svc.Stop()
	elapsed := time.Since(asked)

	second := &config.Config{
		Accounts: []config.Account{
			{Username: "s0000002", Password: "p@ss", ISPs: []string{"@zgyd"}},
		},
		RememberPassword:     true,
		PortalBaseURL:        srv.URL + "/",
		EportalURL:           srv.URL + "/eportal/",
		AccountPrefix:        ",0,",
		CheckIntervalSeconds: 3600,
		HTTPTimeoutSeconds:   60,
		AutoLogin:            true,
		JsVersion:            "3.3.3",
	}
	svc.Restart(second)

	deadline := time.Now().Add(10 * time.Second)
	for svc.Snapshot().State != StateOnline {
		if time.Now().After(deadline) {
			t.Fatalf("the loop started by the restart never reported the session online: %s", DescribeSnapshot(svc.Snapshot()))
		}
		time.Sleep(5 * time.Millisecond)
	}

	// Let the held login go, the way a portal that never noticed the client had
	// left would carry on, and wait for the loop of the stopped run to be over: a
	// login that lands after the new session is exactly what P-2 was about.
	p.free()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the loop of the stopped run never ended")
	}

	arrived, answered, aborted, session := p.state()
	t.Logf("Stop returned after %s; logins that arrived: %v; answered: %v; aborted: %d; session: %q",
		elapsed.Round(time.Millisecond), arrived, answered, aborted, session)

	// The old behaviour was to wait out stopWaitTimeout (30 s) for a login the
	// portal held for up to its own 60 s timeout.
	if elapsed > 5*time.Second {
		t.Errorf("Stop took %s with a login in flight, want the request cancelled rather than waited out", elapsed.Round(time.Millisecond))
	}
	if len(answered) != 1 {
		t.Errorf("the portal answered %d login(s) %v, want exactly one: the one the loop of the new configuration submitted", len(answered), answered)
	}
	if aborted != 1 {
		t.Errorf("%d login(s) were aborted, want the one that was in flight when the loop was stopped", aborted)
	}
	if !strings.Contains(session, "s0000002") || strings.Contains(session, "s0000001") {
		t.Errorf("the portal's session is %q, want the account of the configuration that is running now", session)
	}
}

// TestAPortalSayingTheClientIsAlreadyOnlineIsNotAnError is P-3: the login
// endpoint answers ret_code 2 because the online list the round read had not
// caught up. The session is up, and the panel must say so instead of "login
// failed".
func TestAPortalSayingTheClientIsAlreadyOnlineIsNotAnError(t *testing.T) {
	sp := &stubPortal{
		online:     false,
		afterLogin: boolPtr(true),
		loginBody:  `{"result":0,"ret_code":"2","msg":"this IP is already online"}`,
	}
	svc := NewService(sp.start(t))
	svc.tick()

	snap := svc.Snapshot()
	if snap.State != StateOnline {
		t.Fatalf("a portal that says this client is already online left the panel at %s, want Online", DescribeSnapshot(snap))
	}
	if !strings.Contains(snap.Message, "already signed in") {
		t.Errorf("Message = %q, want it to say the client was already signed in", snap.Message)
	}
	if snap.LastError != "" {
		t.Errorf("LastError = %q after a session that is up, want it empty", snap.LastError)
	}
	if queries, logins := sp.counts(); logins != 1 || queries < 2 {
		t.Errorf("queries = %d, logins = %d: want the one login and a read back of the session", queries, logins)
	}
	if _, attempts := svc.stats(); attempts != 1 {
		t.Errorf("attempts = %d, want the one that was submitted", attempts)
	}
}

// TestAnAuthFailureWithoutACodeIsLeftAloneAndTheNextAccountIsTried is P-4: a
// portal that refuses an attempt in its own format but names no ret_code used to
// be taken for the portal's own trouble, which ended the round — so an account
// after a broken one was never submitted. The reply is a refusal of the account,
// the entry is left alone for the cooldown, and the list is walked.
func TestAnAuthFailureWithoutACodeIsLeftAloneAndTheNextAccountIsTried(t *testing.T) {
	sp := &stubPortal{
		online:     false,
		afterLogin: boolPtr(true),
		loginBodies: []string{
			`{"result":"0","msg":"user name or password is wrong"}`,
			`{"result":1,"ret_code":"0"}`,
		},
	}
	cfg := sp.start(t)
	cfg.Accounts = append(cfg.Accounts,
		config.Account{Username: "s0000002", Password: "p@ss", ISPs: []string{"@zgyd"}})

	svc := NewService(cfg)
	svc.tick()

	submitted := sp.submitted()
	if len(submitted) != 2 {
		t.Fatalf("the portal was asked to sign in %d time(s) %v, want the second account tried after the first was refused", len(submitted), submitted)
	}
	if !strings.Contains(submitted[1], "s0000002") {
		t.Errorf("the second login was for %q, want the next account of the list", submitted[1])
	}
	if skipped := svc.skipped(time.Now()); len(skipped) != 1 || skipped[0].Index != 0 {
		t.Errorf("skipped = %+v, want the refused account left alone", skipped)
	}
	if snap := svc.Snapshot(); snap.State != StateOnline || !strings.Contains(snap.Entry, "s0000002") {
		t.Errorf("snapshot = %s, want the session the second account signed in", DescribeSnapshot(snap))
	}
}

// TestAStoppedLoopDoesNotSubmitTheNextAccount pins the check inside signIn: the
// round has been through the wait between two accounts when the stop lands, so
// the check at the top of the round is behind it and only this one is left. The
// generation is invalidated without cancelling the run's context, so a missing
// check shows up as a login at the portal rather than as a cancelled request.
func TestAStoppedLoopDoesNotSubmitTheNextAccount(t *testing.T) {
	sp := &stubPortal{
		online: false,
		loginBodies: []string{
			`{"result":0,"ret_code":"1","msg":"wrong account or password"}`,
			`{"result":1,"ret_code":"0"}`,
		},
	}
	cfg := sp.start(t)
	cfg.Accounts = append(cfg.Accounts,
		config.Account{Username: "s0000002", Password: "p@ss", ISPs: []string{"@zgyd"}})
	cfg.CheckIntervalSeconds = 3600

	inWait := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	svc := NewService(cfg)
	svc.sleep = func(time.Duration) {
		once.Do(func() { close(inWait) })
		<-release
	}
	svc.Start()
	defer svc.Stop()
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()

	select {
	case <-inWait:
	case <-time.After(10 * time.Second):
		t.Fatal("the round never reached the wait between the two accounts, so this proves nothing")
	}

	// A stop invalidates the generation. It is set directly here, and the run's
	// context is left alive, because this test is about the check and not about
	// the cancellation: the request must be able to reach the portal.
	svc.mu.Lock()
	svc.runID = 0
	svc.mu.Unlock()
	close(release)

	deadline := time.Now().Add(time.Second)
	for {
		if _, attempts := svc.stats(); attempts > 1 || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	if _, attempts := svc.stats(); attempts != 1 {
		t.Errorf("the round of the stopped loop moved the attempt counter to %d, want the one attempt of the account it had already submitted", attempts)
	}
	if submitted := sp.submitted(); len(submitted) != 1 {
		t.Errorf("the round of the stopped loop submitted %v, want no login for the account it was about to try", submitted)
	}
}

// TestAStoppedLoopDoesNotReadTheLoginBack pins the check after the login: the
// answer to a login a stopped loop submitted is not acted on, so no confirmation
// read is made and no session is declared. The generation is invalidated without
// cancelling the run's context, so the read a missing check makes is visible as
// a request at the portal.
func TestAStoppedLoopDoesNotReadTheLoginBack(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var onceIn sync.Once

	var mu sync.Mutex
	queries := 0
	loginSeen := false

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "eportal") {
			_, _ = io.WriteString(w, "var v4ip = '203.0.113.7';")
			return
		}
		if r.URL.Query().Get("a") == "login" {
			onceIn.Do(func() { close(entered) })
			<-release
			mu.Lock()
			loginSeen = true
			mu.Unlock()
			_, _ = io.WriteString(w, `{"result":1,"ret_code":"0"}`)
			return
		}
		mu.Lock()
		queries++
		online := loginSeen
		mu.Unlock()
		result := "0"
		if online {
			result = "1"
		}
		fmt.Fprintf(w, `{"result":%s,"user_account":"s1234567","online_ip":"203.0.113.7"}`, result)
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})

	cfg := &config.Config{
		Accounts: []config.Account{
			{Username: "s1234567", Password: "p@ss", ISPs: []string{"@zgyd"}},
		},
		RememberPassword:     true,
		PortalBaseURL:        srv.URL + "/",
		EportalURL:           srv.URL + "/eportal/",
		AccountPrefix:        ",0,",
		CheckIntervalSeconds: 3600,
		HTTPTimeoutSeconds:   30,
		AutoLogin:            true,
		JsVersion:            "3.3.3",
	}
	svc := NewService(cfg)
	svc.Start()
	defer svc.Stop()

	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("the login was never submitted, so this proves nothing")
	}

	svc.mu.Lock()
	svc.runID = 0
	svc.mu.Unlock()
	close(release)

	// The round either drops the answer (the one read it made before the login) or
	// reads the session back to confirm it (one or three more reads).
	time.Sleep(500 * time.Millisecond)

	mu.Lock()
	reads := queries
	mu.Unlock()
	if reads != 1 {
		t.Errorf("the portal was asked to read the session %d time(s), want 1: the answer to a login of a stopped loop is not read back", reads)
	}
	if snap := svc.Snapshot(); snap.State == StateOnline {
		t.Errorf("the round of the stopped loop declared the session online: %s", DescribeSnapshot(snap))
	}
}

// The campus gate, the wait it leaves behind, and what a session that fell back
// is reported as.

// waitFor polls until cond holds, and fails the test with what it was waiting for
// when the deadline passes.
func waitFor(t *testing.T, within time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("waited %s for %s, and it did not happen", within, what)
}

func TestARoundAwayFromTheCampusNetworkDoesNotSignIn(t *testing.T) {
	sp := &stubPortal{online: false, afterLogin: boolPtr(true), loginBody: `{"result":1,"ret_code":"0"}`}
	cfg := sp.start(t)
	// The portal answers, but the way this machine reaches it is in no range the
	// configuration names: TEST-NET-2 is the range, and the route leaves from TEST-NET-3.
	cfg.CampusCIDRs = []string{"198.51.100.0/24"}
	cfg.OffCampusCheckSeconds = 600
	stubTheAddressHalf(t, theAwayAddress)
	svc := NewService(cfg)

	svc.tick()

	snap := svc.Snapshot()
	if snap.State != StateOffCampus {
		t.Fatalf("State = %v, want Off campus: the address half of the criterion says this machine is not on the campus network", snap.State)
	}
	if !strings.Contains(snap.Message, "campus ranges") {
		t.Errorf("Message = %q, want it to name the half of the criterion that failed", snap.Message)
	}
	if queries, logins := sp.counts(); queries != 0 || logins != 0 {
		t.Errorf("a round away from the campus network asked online_list %d times and submitted %d login(s), want neither",
			queries, logins)
	}

	// The wait grows towards the bound the configuration sets rather than staying at
	// the interval, and never above it.
	base := time.Duration(cfg.CheckIntervalSeconds) * time.Second
	bound := time.Duration(cfg.OffCampusCheckSeconds) * time.Second
	first := svc.waitBeforeNextCheck(base)
	if first < base || first > base+base/4 {
		t.Errorf("after the first round away the next check is in %s, want it within [%s, %s]", first, base, base+base/4)
	}
	for i := 0; i < 8; i++ {
		svc.tick()
	}
	// The bound is a bound: the spread is taken out of the wait, not added to it, so
	// offCampusCheckSeconds is the longest wait there is.
	last := svc.waitBeforeNextCheck(base)
	if last > bound || last < bound-bound/4 {
		t.Errorf("after nine rounds away the next check is in %s, want it within [%s, %s]", last, bound-bound/4, bound)
	}
	if snap := svc.Snapshot(); snap.State != StateOffCampus {
		t.Errorf("State = %v after nine rounds away, want Off campus", snap.State)
	}
}

// The away sentence names the one thing the address half measured, and its subject is the
// way this machine goes to the portal rather than the machine's own address list. Three
// cases have to be told their own truth; the second is the one that was wrong, because a
// machine whose phone carries the default route does hold an address inside the ranges and
// still does not reach the portal over it. "No address of this machine is in the campus
// ranges" was therefore a claim the narrowed program could not make.
func TestTheAwaySentenceSaysWhatTheAddressHalfMeasured(t *testing.T) {
	const (
		wired = "10.9.2.7"    // inside the campus range, and not the way to the portal
		away  = "203.0.113.9" // TEST-NET-3, where no machine is
		// theSentenceThatWasWrong is what the line said before the criterion was narrowed.
		theSentenceThatWasWrong = "no address of this machine is in the campus ranges"
	)
	const hotspot = "172.20.10.4" // a real address of this machine that no range names

	cases := []struct {
		name string
		// addresses is what the enumeration sees.
		addresses []string
		// source is what the route to the portal leaves from, and routeErr the failure that
		// keeps the question from being answered at all.
		source   string
		routeErr error
		// inside is whether the enumeration holds an address in the ranges: true is the case
		// the old sentence was false in.
		inside bool
	}{
		{"the route's address is outside the ranges, and so is every other address", []string{away}, hotspot, nil, false},
		{"the route's address is outside the ranges while another address is inside one", []string{wired}, hotspot, nil, true},
		{"the route could not be asked and no address of this machine is in a range", []string{away}, "", fmt.Errorf("dial udp 10.9.1.3:80: connect: network is unreachable"), false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sp := &stubPortal{online: true}
			cfg := sp.start(t)
			cfg.CampusCIDRs = []string{"10.9.0.0/16"}
			stubLocalAddresses(t, tc.addresses...)
			stubRouteToThePortal(t, tc.source, tc.routeErr)
			svc := NewService(cfg)

			svc.tick()

			snap := svc.Snapshot()
			if snap.State != StateOffCampus {
				t.Fatalf("State = %v, want Off campus (message %q)", snap.State, snap.Message)
			}
			// What was measured: the address this machine would reach the portal from, and the
			// ranges it was compared against.
			if !strings.Contains(snap.Message, "no address this machine would reach the portal from is in the campus ranges (10.9.0.0/16)") {
				t.Errorf("Message = %q, want it to name the address the route picks and the ranges that were asked about", snap.Message)
			}
			// And nothing may claim the machine has no address in the ranges: that is the
			// sentence this change retired, and in the second case it is false.
			if strings.Contains(snap.Message, theSentenceThatWasWrong) {
				t.Errorf("Message = %q, still claims no address of this machine is in the campus ranges", snap.Message)
			}

			// The fixture says why: whether the enumeration really holds an address in the
			// ranges is what makes the old sentence false rather than merely imprecise.
			addrs, err := interfaceAddrs()
			if err != nil {
				t.Fatalf("reading the stubbed addresses: %v", err)
			}
			matched := firstAddressInRanges(addrs, cfg.CampusNetworks())
			if tc.inside && matched == nil {
				t.Fatalf("the fixture holds no address inside the ranges: the old sentence would have been true here, and the case would prove nothing")
			}
			if !tc.inside && matched != nil {
				t.Fatalf("the fixture holds an address inside %s, so this case is not the one it says it is", matched)
			}
		})
	}
}

func TestTheCampusGateOpensOnAnAddressInTheRanges(t *testing.T) {
	// The other half of the same criterion: the portal answers and the address this
	// machine reaches the portal from - the test portal is on the loopback, so that is a
	// loopback address - is inside a range the configuration names, so the round runs in
	// full.
	sp := &stubPortal{online: false, afterLogin: boolPtr(true), loginBody: `{"result":1,"ret_code":"0"}`}
	cfg := sp.start(t)
	cfg.CampusCIDRs = []string{"198.51.100.0/24", campusRangeOfTheTestPortal}
	svc := NewService(cfg)

	svc.tick()

	if snap := svc.Snapshot(); snap.State != StateOnline {
		t.Fatalf("State = %v, want Online: a range that holds the address the route picks opens the gate", snap.State)
	}
	if _, logins := sp.counts(); logins != 1 {
		t.Errorf("logins = %d, want the round to have signed in once", logins)
	}
}

// A change of the network is the moment the route to the portal may not exist yet: a card
// comes up, a hotspot is switched on, and until the route is chosen the address this
// machine would reach the portal from cannot be asked. That must not read as away - the
// enumeration answers, as it did before the route was asked - or a change of the network
// would stop the login it should start.
func TestARoundWithNoRouteToThePortalIsAnsweredByTheAddressesOfThisMachine(t *testing.T) {
	unreachable := fmt.Errorf("dial udp 127.0.0.1:80: connect: network is unreachable")

	t.Run("an address inside a range keeps the round running", func(t *testing.T) {
		sp := &stubPortal{online: false, afterLogin: boolPtr(true), loginBody: `{"result":1,"ret_code":"0"}`}
		cfg := sp.start(t)
		cfg.CampusCIDRs = []string{campusRangeOfTheTestPortal}
		stubLocalAddresses(t, "127.0.0.5")
		stubRouteToThePortal(t, "", unreachable)
		svc := NewService(cfg)

		svc.tick()

		if snap := svc.Snapshot(); snap.State != StateOnline {
			t.Fatalf("State = %v, want Online: a route that cannot be asked yet is not a verdict (message %q)", snap.State, snap.Message)
		}
		if _, logins := sp.counts(); logins != 1 {
			t.Errorf("logins = %d, want the round to have signed in once", logins)
		}
	})

	t.Run("no address inside a range leaves the machine away", func(t *testing.T) {
		sp := &stubPortal{online: false, afterLogin: boolPtr(true), loginBody: `{"result":1,"ret_code":"0"}`}
		cfg := sp.start(t)
		cfg.CampusCIDRs = []string{campusRangeOfTheTestPortal}
		stubLocalAddresses(t, "198.51.100.9")
		stubRouteToThePortal(t, "", unreachable)
		svc := NewService(cfg)

		svc.tick()

		if snap := svc.Snapshot(); snap.State != StateOffCampus {
			t.Fatalf("State = %v, want Off campus: the fallback answered and no address is in the ranges (message %q)", snap.State, snap.Message)
		}
		if queries, logins := sp.counts(); queries != 0 || logins != 0 {
			t.Errorf("a round away asked online_list %d times and submitted %d login(s), want neither", queries, logins)
		}
	})
}

// The grace seen from a round: in the second a card comes up it answers the route
// question with a link-local address, and that must not stop the round - the enumeration
// answers, the machine is on the campus network when one of its addresses is in a range,
// and the login happens. This is the case the narrowing's risk was about.
func TestARoundWithAnUnsettledSourceAddressFallsBackToTheAddressesOfThisMachine(t *testing.T) {
	const linkLocal = "169.254.13.7"

	t.Run("an address inside a range keeps the round running", func(t *testing.T) {
		sp := &stubPortal{online: false, afterLogin: boolPtr(true), loginBody: `{"result":1,"ret_code":"0"}`}
		cfg := sp.start(t)
		cfg.CampusCIDRs = []string{campusRangeOfTheTestPortal}
		stubLocalAddresses(t, "127.0.0.5")
		stubRouteToThePortal(t, linkLocal, nil)
		svc := NewService(cfg)

		svc.tick()

		if snap := svc.Snapshot(); snap.State != StateOnline {
			t.Fatalf("State = %v, want Online: an address the kernel has not settled on must not read as away (message %q)", snap.State, snap.Message)
		}
		if _, logins := sp.counts(); logins != 1 {
			t.Errorf("logins = %d, want the round to have signed in once", logins)
		}
	})

	t.Run("no address inside a range leaves the machine away", func(t *testing.T) {
		// The grace answers with the enumeration and not with "on the campus network": a
		// machine whose addresses are all outside the ranges is still away.
		sp := &stubPortal{online: false, afterLogin: boolPtr(true), loginBody: `{"result":1,"ret_code":"0"}`}
		cfg := sp.start(t)
		cfg.CampusCIDRs = []string{campusRangeOfTheTestPortal}
		stubLocalAddresses(t, "198.51.100.9")
		stubRouteToThePortal(t, linkLocal, nil)
		svc := NewService(cfg)

		svc.tick()

		if snap := svc.Snapshot(); snap.State != StateOffCampus {
			t.Fatalf("State = %v, want Off campus (message %q)", snap.State, snap.Message)
		}
		if queries, logins := sp.counts(); queries != 0 || logins != 0 {
			t.Errorf("a round away asked online_list %d times and submitted %d login(s), want neither", queries, logins)
		}
	})
}

// A round on the campus network used to ask the portal for its page twice: once in
// the cheap pre-check, whose answer was thrown away, and once to read the session. On
// a machine that runs this every fifteen seconds that is 240 GETs of the same page an
// hour for nothing. These are the three things that make asking once correct: the page
// is asked for once, an answer that cannot stand in for the fetch still costs the round
// the fetch it has always made, and a round that is not going to read the session does
// not start reading pages.

func TestACampusRoundAsksForThePortalPageOnce(t *testing.T) {
	// Two requests in the round - the page and online_list - instead of three. Both
	// halves of the criterion are tried, because the two name the page-reading round
	// differently: ranges that hold this machine's address, and no ranges at all, where
	// the portal answering is the whole criterion.
	cases := []struct {
		name   string
		ranges []string
	}{
		{"with the campus ranges named", []string{campusRangeOfTheTestPortal}},
		{"with the portal answering as the whole criterion", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sp := &stubPortal{online: true}
			cfg := sp.start(t)
			cfg.CampusCIDRs = tc.ranges
			svc := NewService(cfg)

			svc.tick()

			snap := svc.Snapshot()
			if snap.State != StateOnline {
				t.Fatalf("State = %v, want Online (message %q)", snap.State, snap.Message)
			}
			if got := sp.pageChecks(); got != 1 {
				t.Fatalf("the portal page was asked for %d times in one round, want once: the page the pre-check read is the page the session is read off", got)
			}
			queries, logins := sp.counts()
			if queries != 1 || logins != 0 {
				t.Errorf("online_list was asked %d times and %d login(s) were submitted, want the one reading and none", queries, logins)
			}
			// The reading still comes off a page: the address the session was asked for
			// is the one the portal page names, so a round that reused nothing at all
			// would be asking with an empty address here.
			if asked := sp.queriedFor(); len(asked) != 1 || asked[0] != "203.0.113.7" {
				t.Errorf("online_list was asked for %q, want the address the portal page names", asked)
			}
		})
	}
}

func TestAnAnswerTheRoundCannotKeepCostsTheFetchItAlwaysMade(t *testing.T) {
	// The pre-check's answer is not the page - here the portal answers its own 500 to
	// the first request and the page to the second. A reply that is not the page is not
	// a session, so the round fetches the page itself: two requests, which is exactly
	// what it made before, and the same reading out of it.
	sp := &stubPortal{online: true}
	sp.firstPageStatus.Store(http.StatusInternalServerError)
	cfg := sp.start(t)
	cfg.CampusCIDRs = []string{campusRangeOfTheTestPortal}
	svc := NewService(cfg)

	svc.tick()

	snap := svc.Snapshot()
	if snap.State != StateOnline {
		t.Fatalf("State = %v, want Online: the round has to fall back to fetching the page, not read a session off an answer that is not one (message %q)",
			snap.State, snap.Message)
	}
	if got := sp.pageChecks(); got != 2 {
		t.Fatalf("the portal page was asked for %d times, want the pre-check's answer and then the fetch of the page itself", got)
	}
	if asked := sp.queriedFor(); len(asked) != 1 || asked[0] != "203.0.113.7" {
		t.Errorf("online_list was asked for %q, want the address on the page the round fetched", asked)
	}
	if queries, logins := sp.counts(); queries != 1 || logins != 0 {
		t.Errorf("online_list was asked %d times and %d login(s) were submitted, want the one reading and none", queries, logins)
	}
}

func TestARoundThatWillNotReadTheSessionReadsNoPage(t *testing.T) {
	// Away from the campus network by its addresses, with the portal answering anyway,
	// which is what a portal reachable from anywhere looks like. The round has nothing
	// to read, so it reads the beginning of the answer and no more, and this is the
	// whole cost of a wake-up: the page here is still being written when the round is
	// over, and a round that read it whole would have to wait out the pre-check's own
	// bound for the rest of it.
	sp := &stubPortal{online: true}
	sp.holdPage.Store(true)
	cfg := sp.start(t)
	cfg.CampusCIDRs = []string{"198.51.100.0/24"}
	stubTheAddressHalf(t, theAwayAddress)
	svc := NewService(cfg)

	start := time.Now()
	svc.tick()
	elapsed := time.Since(start)

	snap := svc.Snapshot()
	if snap.State != StateOffCampus {
		t.Fatalf("State = %v, want Off campus: the address half of the criterion says this machine is not on the campus network", snap.State)
	}
	if got := sp.pageChecks(); got != 1 {
		t.Errorf("the portal page was asked for %d times, want the one cheap question", got)
	}
	if queries, logins := sp.counts(); queries != 0 || logins != 0 {
		t.Errorf("a round away from the campus network asked online_list %d times and submitted %d login(s), want neither", queries, logins)
	}
	if elapsed > time.Second {
		t.Errorf("the round took %s against a page that keeps being written, want it over as soon as the pre-check has the part it reads: reading the page whole is what would make every wake-up away from the campus network cost it",
			elapsed)
	}
}

func TestANetworkChangeEndsTheLongWait(t *testing.T) {
	sp := &stubPortal{online: false, afterLogin: boolPtr(true), loginBody: `{"result":1,"ret_code":"0"}`}
	// No route to the portal at all: this is a machine away from the campus network,
	// and the notice that brings it back is the system's, not the portal's.
	sp.pageDown.Store(true)
	cfg := sp.start(t)
	// The interval is longer than this test may take and the away wait is longer
	// still, so a round that happens within two seconds is a round the change asked for.
	cfg.CheckIntervalSeconds = 60
	cfg.HTTPTimeoutSeconds = 5
	cfg.OffCampusCheckSeconds = 600
	svc := NewService(cfg)

	events := make(chan struct{}, 1)
	var watchMu sync.Mutex
	watched := 0
	svc.networkEvents = func(context.Context) (<-chan struct{}, <-chan struct{}, func()) {
		watchMu.Lock()
		watched++
		watchMu.Unlock()
		return events, nil, func() {}
	}

	// The throttle on a change that follows a round is a test of its own
	// (TestANetworkChangeJustAfterARoundIsDropped); what this one is about is the wait
	// being cut short.
	previousSpacing := networkEventSpacing
	networkEventSpacing = 0
	t.Cleanup(func() { networkEventSpacing = previousSpacing })

	svc.Start()
	t.Cleanup(svc.Stop)

	waitFor(t, 5*time.Second, "the first round to find the machine away", func() bool {
		return svc.Snapshot().State == StateOffCampus
	})
	if _, logins := sp.counts(); logins != 0 {
		t.Fatalf("%d login(s) were submitted while the machine was away, want none", logins)
	}
	watchMu.Lock()
	subscribed := watched
	watchMu.Unlock()
	if subscribed != 1 {
		t.Fatalf("the loop subscribed to the network %d times, want once", subscribed)
	}

	// The machine comes back: the portal answers again, and the system reports a change
	// of the network.
	sp.pageDown.Store(false)
	events <- struct{}{}

	waitFor(t, 2*time.Second, "a round asked for by the network change", func() bool {
		return svc.Snapshot().State == StateOnline
	})
	if _, logins := sp.counts(); logins != 1 {
		t.Errorf("logins = %d after the machine came back, want the round the change asked for to have signed in once", logins)
	}
}

func TestAFallbackOntoAnotherServiceTypeIsMarked(t *testing.T) {
	dir := t.TempDir()
	logging.Log.Init(dir, true)
	t.Cleanup(logging.Log.CloseFile)

	sp := &stubPortal{
		online:     false,
		afterLogin: boolPtr(true),
		loginBodies: []string{
			// The service type this entry puts first is refused for a reason time will
			// not fix, so the round walks on to the campus network itself.
			`{"result":0,"ret_code":"1","msg":"wrong account or password"}`,
			`{"result":1,"ret_code":"0"}`,
		},
	}
	cfg := sp.start(t)
	cfg.Accounts[0].ISPs = []string{"@cmcc", ""}
	svc := NewService(cfg)

	svc.tick()

	snap := svc.Snapshot()
	if snap.State != StateOnline {
		t.Fatalf("State = %v, want Online: the second attempt was accepted", snap.State)
	}
	if !snap.Degraded {
		t.Fatalf("Degraded = false after the session fell back onto the campus network")
	}
	if snap.DegradedTo != "" {
		t.Errorf("DegradedTo = %q, want the campus network itself (an empty suffix)", snap.DegradedTo)
	}
	if snap.Preferred != "@cmcc" {
		t.Errorf("Preferred = %q, want %q", snap.Preferred, "@cmcc")
	}
	if snap.UsedISP != "" {
		t.Errorf("UsedISP = %q, want the campus network itself", snap.UsedISP)
	}
	if _, logins := sp.counts(); logins != 2 {
		t.Errorf("logins = %d, want the refused operator and then the campus network", logins)
	}

	data, err := os.ReadFile(filepath.Join(dir, "app.log"))
	if err != nil {
		t.Fatalf("reading the log: %v", err)
	}
	want := "fell back to " + config.OperatorName("") + " because " + config.OperatorName("@cmcc") + " was refused"
	if !strings.Contains(string(data), want) {
		t.Errorf("the log does not say %q, so the fallback is only in the snapshot:\n%s", want, data)
	}
	if !strings.Contains(string(data), "[INFO] "+want) {
		t.Errorf("the fallback is not said at INFO, so a reader with the verbose log off never sees it:\n%s", data)
	}
}

// The session is up on a service type that is not the first one of its entry, and this
// program never signed it in: the portal reports a session somebody else put there - the
// reader, on the settings page's switch or on the portal's own page, or a program that
// has since restarted. That is where the session is, and it is not a fallback.
//
// This is the whole of UX-08: the field used to be "the session is not on the type its
// entry puts first", which marked the reader's own switch as the program's fallback and
// then said so in the page and in the tray's notification.
func TestASessionTheReaderSwitchedIsNotReportedAsAFallback(t *testing.T) {
	sp := &stubPortal{online: true}
	cfg := sp.start(t)
	// The entry puts the mobile operator first and the campus network second, and the
	// portal reports the session with no suffix: the campus network itself.
	cfg.Accounts[0].ISPs = []string{"@cmcc", ""}
	svc := NewService(cfg)

	svc.tick()

	snap := svc.Snapshot()
	if snap.State != StateOnline {
		t.Fatalf("State = %v, want Online: the portal reports the session up", snap.State)
	}
	if _, logins := sp.counts(); logins != 0 {
		t.Fatalf("logins = %d, want none: nothing was disconnected", logins)
	}
	if snap.UsedISP != "" {
		t.Fatalf("UsedISP = %q, want the campus network itself, so the test is about a session off the first type", snap.UsedISP)
	}
	if snap.Degraded {
		t.Errorf("Degraded = true (to %q, preferred %q) for a session this program never signed in: nothing fell back",
			snap.DegradedTo, snap.Preferred)
	}
	// The neutral fact stays, and it is what the page offers the way back on.
	if !snap.MoveToPreferred || snap.PreferredISP != "@cmcc" {
		t.Errorf("MoveToPreferred = %v with PreferredISP = %q, want the offer to move it onto %q",
			snap.MoveToPreferred, snap.PreferredISP, "@cmcc")
	}
}

// A fallback this program did make is remembered for as long as the session stays on
// the type it landed on, since the round that signed it in is over and the page and the
// tray are told the reading every time rather than once.
func TestAFallbackIsRememberedWhileTheSessionStaysWhereItLanded(t *testing.T) {
	sp := &stubPortal{
		online:     false,
		afterLogin: boolPtr(true),
		loginBodies: []string{
			`{"result":0,"ret_code":"1","msg":"wrong account or password"}`,
			`{"result":1,"ret_code":"0"}`,
		},
	}
	cfg := sp.start(t)
	cfg.Accounts[0].ISPs = []string{"@cmcc", ""}
	svc := NewService(cfg)

	svc.tick()
	if !svc.Snapshot().Degraded {
		t.Fatal("Degraded = false after the session fell back onto the campus network")
	}

	// The next round finds the same session, up on the same service type.
	svc.tick()
	snap := svc.Snapshot()
	if !snap.Degraded {
		t.Errorf("Degraded = false on the round after the fallback: the reading forgot what this program did")
	}
	if snap.DegradedTo != "" || snap.Preferred != "@cmcc" {
		t.Errorf("the second round says it fell back to %q from %q, want the campus network from %q",
			snap.DegradedTo, snap.Preferred, "@cmcc")
	}
}

// And it is over once the session is somewhere else: the record describes one session,
// so a session the reader moved after it - here onto the entry's first type and then off
// it again - is not marked with a fallback this program did not make.
func TestAFallbackIsForgottenOnceTheSessionHasMoved(t *testing.T) {
	sp := &stubPortal{
		online:     false,
		afterLogin: boolPtr(true),
		loginBodies: []string{
			`{"result":0,"ret_code":"1","msg":"wrong account or password"}`,
			`{"result":1,"ret_code":"0"}`,
		},
	}
	cfg := sp.start(t)
	cfg.Accounts[0].ISPs = []string{"@cmcc", ""}
	svc := NewService(cfg)
	svc.tick()
	if !svc.Snapshot().Degraded {
		t.Fatal("Degraded = false after the session fell back onto the campus network")
	}

	// The reader signs in again on the service type the entry puts first, as the page's
	// switch does: the portal echoes the account it was given.
	sp.mu.Lock()
	sp.accepted = true
	sp.attempted = []string{",0,s1234567@cmcc"}
	sp.mu.Unlock()
	svc.tick()
	if snap := svc.Snapshot(); snap.Degraded {
		t.Fatalf("Degraded = true with the session on %q, which is the type its entry puts first", snap.UsedISP)
	}

	// And the reader moves it off that type again, by hand. Nothing fell back this time.
	sp.mu.Lock()
	sp.accepted = false
	sp.attempted = nil
	sp.mu.Unlock()
	svc.tick()
	snap := svc.Snapshot()
	if snap.Degraded {
		t.Errorf("Degraded = true (to %q from %q) after the session moved by hand: the record outlived its session",
			snap.DegradedTo, snap.Preferred)
	}
	if _, logins := sp.counts(); logins != 2 {
		t.Errorf("logins = %d, want only the two of the fallback round: none of these rounds is a disconnection", logins)
	}
}

// The record of a fallback belongs to the session that is up, so a session that goes down
// takes it with it: the next session is one this program signs in again (which says for
// itself whether it walked past the first type) or one somebody else made. Without that,
// a reader who signed in again by hand - on the same service type the old fallback landed
// on, which is the usual campus network - would be told a fallback happened that they made
// themselves.
func TestAFallbackEndsWithTheSessionItDescribes(t *testing.T) {
	sp := &stubPortal{
		online:     false,
		afterLogin: boolPtr(true),
		loginBodies: []string{
			`{"result":0,"ret_code":"1","msg":"wrong account or password"}`,
			`{"result":1,"ret_code":"0"}`,
		},
	}
	cfg := sp.start(t)
	cfg.Accounts[0].ISPs = []string{"@cmcc", ""}
	svc := NewService(cfg)
	svc.tick()
	if !svc.Snapshot().Degraded {
		t.Fatal("Degraded = false after the session fell back onto the campus network")
	}

	// The session goes down while automatic login is off, so no sign-in of this program
	// follows it: nothing is left that the record could describe.
	sp.mu.Lock()
	sp.online = false
	sp.afterLogin = nil
	sp.accepted = false
	sp.attempted = nil
	sp.mu.Unlock()
	cfg.AutoLogin = false
	svc.tick()
	if snap := svc.Snapshot(); snap.Degraded {
		t.Fatalf("Degraded = true (to %q from %q) with the session down", snap.DegradedTo, snap.Preferred)
	}

	// And the reader signs in again by hand, on the service type the fallback landed on.
	sp.mu.Lock()
	sp.online = true
	sp.mu.Unlock()
	svc.tick()
	snap := svc.Snapshot()
	if snap.State != StateOnline || snap.UsedISP != "" {
		t.Fatalf("State = %v on service type %q, want the session up on the campus network", snap.State, snap.UsedISP)
	}
	if snap.Degraded {
		t.Errorf("Degraded = true (to %q from %q) for a session that arrived after the one the record described: a fallback nobody witnessed",
			snap.DegradedTo, snap.Preferred)
	}
}

// setCheckedMono is the instant of the last reading, put where a test wants it: the
// monotonic clock cannot be moved from inside a test, so what is moved is the instant the
// age is counted from.
func setCheckedMono(t *testing.T, svc *Service, instant time.Time) {
	t.Helper()
	svc.mu.Lock()
	defer svc.mu.Unlock()
	svc.snap.checkedAtMono = instant
}

// The age of a reading is counted on the clock the system's own time cannot move, so a
// reader who set the clock forward does not read a reading that just arrived as hours
// old, and one who set it back does not read a negative age (CV-09②③).
func TestTheAgeOfTheReadingIsCountedOnTheMonotonicClock(t *testing.T) {
	sp := &stubPortal{online: true}
	svc := NewService(sp.start(t))

	svc.tick()
	if got := svc.Snapshot().CheckedAgoS; got != 0 {
		t.Errorf("CheckedAgoS = %d on the round that just finished, want 0", got)
	}

	setCheckedMono(t, svc, time.Now().Add(-90*time.Second))
	if got := svc.Snapshot().CheckedAgoS; got < 89 || got > 91 {
		t.Errorf("CheckedAgoS = %d, want about 90 for a reading taken a minute and a half ago", got)
	}

	// The wall clock the stamp carries is not what the age is read from: setting it hours
	// ahead (which is what a reader who changed the system's time leaves behind) leaves
	// the count alone.
	svc.mu.Lock()
	svc.snap.CheckedAt = time.Now().Add(3 * time.Hour).UTC().Format(time.RFC3339)
	svc.mu.Unlock()
	if got := svc.Snapshot().CheckedAgoS; got < 89 || got > 91 {
		t.Errorf("CheckedAgoS = %d after the stamp was moved three hours ahead, want the same ~90: the age is not read off the stamp", got)
	}

	// An instant the clock was set back over is not a reading from the future.
	setCheckedMono(t, svc, time.Now().Add(time.Minute))
	if got := svc.Snapshot().CheckedAgoS; got != 0 {
		t.Errorf("CheckedAgoS = %d for an instant a minute from now, want 0: an age is never negative", got)
	}

	// And nothing read yet has no age at all.
	svc.mu.Lock()
	svc.snap.checkedAtMono = time.Time{}
	svc.mu.Unlock()
	if got := svc.Snapshot().CheckedAgoS; got != 0 {
		t.Errorf("CheckedAgoS = %d before anything was read, want 0", got)
	}
}

// The away round's sentence names a bound and not a countdown (UX-21): the same sentence
// stays in every snapshot until the machine is back, so a reader who came to the page ten
// minutes later read a number that had not moved as though it were still running, and the
// wait is ended at once by a change of the network or a manual check anyway.
func TestTheAwayMessageNamesABoundAndNotACountdown(t *testing.T) {
	sp := &stubPortal{online: true}
	sp.pageDown.Store(true)
	cfg := sp.start(t)
	svc := NewService(cfg)

	svc.tick()

	snap := svc.Snapshot()
	if snap.State != StateOffCampus {
		t.Fatalf("State = %v, want OffCampus: the portal page does not answer", snap.State)
	}
	wait := svc.waitBeforeNextCheck(time.Duration(cfg.CheckIntervalSeconds) * time.Second)
	if !strings.Contains(snap.Message, shortDuration(wait)) {
		t.Errorf("the snapshot says %q, so it does not name the wait the loop keeps (%s)", snap.Message, shortDuration(wait))
	}
	if strings.Contains(snap.Message, "checking again in") {
		t.Errorf("the message still reads as a running countdown: %q", snap.Message)
	}
	if !strings.Contains(snap.Message, "no more than") {
		t.Errorf("the message does not say the wait is a bound: %q", snap.Message)
	}
}

func TestTheMoveIsGivenUpAfterTheConfiguredRefusals(t *testing.T) {
	dir := t.TempDir()
	logging.Log.Init(dir, true)
	t.Cleanup(logging.Log.CloseFile)

	// The session is up on the campus network, the entry puts the mobile operator first,
	// and the portal refuses every sign-in that would move it.
	sp := &stubPortal{online: true, loginBody: `{"result":0,"ret_code":"1","msg":"wrong account or password"}`}
	cfg := sp.start(t)
	cfg.Accounts[0].ISPs = []string{"@cmcc", ""}
	cfg.SwitchToPreferredService = true
	cfg.PreferredMoveLimit = 3

	// The hour between two attempts is what keeps a working session from being handed a
	// login on every check; here it has to have passed for the attempts to be countable.
	previous := switchRetryPeriod
	switchRetryPeriod = 0
	t.Cleanup(func() { switchRetryPeriod = previous })

	svc := NewService(cfg)
	for i := 0; i < 6; i++ {
		svc.tick()
	}

	if _, logins := sp.counts(); logins != cfg.PreferredMoveLimit {
		t.Fatalf("%d sign-in(s) were spent moving the session, want exactly the %d the configuration allows",
			logins, cfg.PreferredMoveLimit)
	}
	snap := svc.Snapshot()
	if !snap.PreferredRefused {
		t.Error("PreferredRefused = false after every attempt the configuration allows was refused")
	}
	if snap.PreferredRefusals != cfg.PreferredMoveLimit {
		t.Errorf("PreferredRefusals = %d, want %d", snap.PreferredRefusals, cfg.PreferredMoveLimit)
	}
	if !snap.MoveToPreferred || snap.PreferredISP != "@cmcc" {
		t.Errorf("the session is still on another service type and the page is not told: MoveToPreferred=%v PreferredISP=%q",
			snap.MoveToPreferred, snap.PreferredISP)
	}
	if snap.SwitchRefused == nil {
		t.Error("SwitchRefused = nil, so the page cannot say why the move did not happen")
	}

	data, err := os.ReadFile(filepath.Join(dir, "app.log"))
	if err != nil {
		t.Fatalf("reading the log: %v", err)
	}
	if said := strings.Count(string(data), "give up moving onto"); said != 1 {
		t.Errorf("giving up was said %d times over six rounds, want once:\n%s", said, data)
	}
	if !strings.Contains(string(data), "after 3 refusals") {
		t.Errorf("the line that gives up does not name how many refusals it took:\n%s", data)
	}
}

func TestASilentPortalDoesNotSpendTheMoveAttempts(t *testing.T) {
	// A portal that cannot answer is not a refusal: the attempts the configuration
	// allows are for a portal that says no, and spending them on its silence would give
	// up on a move that was never refused.
	sp := &stubPortal{online: true, loginBody: `{"result":0,"ret_code":"3","msg":"portal busy"}`}
	cfg := sp.start(t)
	cfg.Accounts[0].ISPs = []string{"@cmcc", ""}
	cfg.SwitchToPreferredService = true
	cfg.PreferredMoveLimit = 1

	previous := switchRetryPeriod
	switchRetryPeriod = 0
	t.Cleanup(func() { switchRetryPeriod = previous })

	svc := NewService(cfg)
	for i := 0; i < 3; i++ {
		svc.tick()
	}

	if _, logins := sp.counts(); logins == 0 {
		t.Fatal("no sign-in was spent moving the session, so this test proves nothing about what a refusal is")
	}
	snap := svc.Snapshot()
	if snap.PreferredRefusals != 0 {
		t.Errorf("PreferredRefusals = %d after the portal could not answer, want 0: silence is not a refusal", snap.PreferredRefusals)
	}
	if snap.PreferredRefused {
		t.Error("PreferredRefused = true after the portal could not answer, so the move was given up on without being refused")
	}
}

func TestTheLongWaitIsEndedByARequestAsWell(t *testing.T) {
	// The wait away from the campus network is long, and it is not a sleep: a reader
	// asking for a check and a stop both end it where it stands. Without that, a laptop
	// that was carried back onto the campus network while the change notice was missed
	// would sit out ten minutes, and closing the program would wait for it too.
	sp := &stubPortal{online: false}
	sp.pageDown.Store(true)
	cfg := sp.start(t)
	cfg.CheckIntervalSeconds = 60
	cfg.OffCampusCheckSeconds = 600
	svc := NewService(cfg)
	// A source that never reports anything, so what wakes the loop is the request and
	// nothing else.
	svc.networkEvents = func(context.Context) (<-chan struct{}, <-chan struct{}, func()) {
		return make(chan struct{}), nil, func() {}
	}

	svc.Start()
	t.Cleanup(svc.Stop)

	waitFor(t, 5*time.Second, "the first round to find the machine away", func() bool {
		return svc.Snapshot().State == StateOffCampus
	})
	before := sp.pageChecks()

	svc.Trigger()
	waitFor(t, 2*time.Second, "the round a request asked for", func() bool {
		return sp.pageChecks() > before
	})
	if snap := svc.Snapshot(); snap.State != StateOffCampus {
		t.Errorf("State = %v after the requested round, want Off campus: the machine is still away", snap.State)
	}

	stopped := make(chan struct{})
	go func() {
		svc.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Fatal("Stop did not return while the loop was waiting out a round away from the campus network")
	}
}

// A source with no notification behind it reports the passage of a period, and that
// is not a change: a round started by it would make the wait the snapshot published
// a lie, which is what it was on every such machine, once per period.
func TestAPeriodicWakeUpDoesNotRunARound(t *testing.T) {
	sp := &stubPortal{online: true}
	cfg := sp.start(t)
	// The portal answers, and the way this machine reaches it is in no range: away.
	cfg.CampusCIDRs = []string{"198.51.100.0/24"}
	cfg.CheckIntervalSeconds = 5
	cfg.OffCampusCheckSeconds = 600
	stubTheAddressHalf(t, theAwayAddress)
	svc := NewService(cfg)

	changed := make(chan struct{}, 1)
	ticks := make(chan struct{}, 1)
	svc.networkEvents = func(context.Context) (<-chan struct{}, <-chan struct{}, func()) {
		return changed, ticks, func() {}
	}
	// The throttle on a change is another test's subject; this one is about wake-ups.
	previousSpacing := networkEventSpacing
	networkEventSpacing = 0
	t.Cleanup(func() { networkEventSpacing = previousSpacing })

	var mu sync.Mutex
	published := 0
	svc.SetListener(func(Snapshot) {
		mu.Lock()
		published++
		mu.Unlock()
	})

	svc.Start()
	t.Cleanup(svc.Stop)

	waitFor(t, 5*time.Second, "the first round to find the machine away", func() bool {
		return svc.Snapshot().State == StateOffCampus
	})
	mu.Lock()
	rounds := published
	mu.Unlock()
	probes := sp.pageChecks()
	base := time.Duration(cfg.CheckIntervalSeconds) * time.Second
	eta := svc.waitBeforeNextCheck(base)

	// Twenty wake-ups, far more than a periodic source would send while the timer runs.
	for i := 0; i < 20; i++ {
		ticks <- struct{}{}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)

	mu.Lock()
	after := published
	mu.Unlock()
	if after != rounds {
		t.Errorf("%d round(s) were run by %d wake-ups, want none: a wake-up says nothing changed", after-rounds, 20)
	}
	if got := sp.pageChecks(); got != probes {
		t.Errorf("the wake-ups asked the portal %d more time(s), want none", got-probes)
	}
	if snap := svc.Snapshot(); !strings.Contains(snap.Message, shortDuration(eta)) {
		t.Errorf("the snapshot says %q while the loop's next check is in %s, so the wait it published is not the one it keeps",
			snap.Message, shortDuration(eta))
	}
	if eta > time.Duration(cfg.OffCampusCheckSeconds)*time.Second {
		t.Errorf("the away wait is %s, above the configured bound %ds", eta, cfg.OffCampusCheckSeconds)
	}

	// The other channel is what a real change arrives on, and it still ends the wait.
	changed <- struct{}{}
	waitFor(t, 2*time.Second, "a round asked for by a real change of the network", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return published > after
	})
}

// A change that lands within the burst window of a round is dropped: an interface
// coming back reports several events, and the round that just ran asked the portal
// everything they could have told it.
func TestANetworkChangeJustAfterARoundIsDropped(t *testing.T) {
	sp := &stubPortal{online: true}
	cfg := sp.start(t)
	cfg.CheckIntervalSeconds = 3600 // nothing but the injected change can start a round
	svc := NewService(cfg)

	changed := make(chan struct{}, 1)
	svc.networkEvents = func(context.Context) (<-chan struct{}, <-chan struct{}, func()) {
		return changed, nil, func() {}
	}
	svc.Start()
	t.Cleanup(svc.Stop)

	waitFor(t, 5*time.Second, "the round the loop makes when it starts", func() bool {
		return sp.pageChecks() > 0
	})
	before := sp.pageChecks()

	if networkEventSpacing < time.Second || networkEventSpacing > 3*time.Second {
		t.Errorf("networkEventSpacing is %s, want between one and three seconds", networkEventSpacing)
	}

	changed <- struct{}{}
	time.Sleep(300 * time.Millisecond)
	if got := sp.pageChecks(); got != before {
		t.Errorf("a change %s after the last round ran %d more round(s), want it dropped as part of the same burst",
			shortDuration(networkEventSpacing/2), got-before)
	}

	// After the window a change is news again.
	time.Sleep(networkEventSpacing)
	changed <- struct{}{}
	waitFor(t, 2*time.Second, "a round asked for once the burst window has passed", func() bool {
		return sp.pageChecks() > before
	})
}

// While the portal's own failure is being waited out, a change of the network buys
// one cheap look and no round: a link that came back says nothing about a portal
// that could not answer.
func TestANetworkChangeDuringTheFailureBackoffOnlyLooks(t *testing.T) {
	var pages, reads atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "eportal") {
			reads.Add(1)
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		pages.Add(1)
		_, _ = io.WriteString(w, "var v4ip = '203.0.113.7';")
	}))
	t.Cleanup(srv.Close)

	cfg := &config.Config{
		Accounts:             []config.Account{{Username: "s1234567", Password: "p@ss", ISPs: []string{"@zgyd"}}},
		PortalBaseURL:        srv.URL + "/",
		EportalURL:           srv.URL + "/eportal/",
		AccountPrefix:        ",0,",
		CheckIntervalSeconds: 5,
		HTTPTimeoutSeconds:   5,
		AutoLogin:            true,
		JsVersion:            "3.3.3",
		// On the campus network and the portal cannot answer: the failure wait grows.
		CampusCIDRs: []string{campusRangeOfTheTestPortal},
	}
	svc := NewService(cfg)
	base := time.Duration(cfg.CheckIntervalSeconds) * time.Second
	for i := 0; i < 4; i++ {
		svc.tick()
	}
	if grown := svc.waitBeforeNextCheck(base); grown <= base {
		t.Fatalf("the failure wait is %s after four rounds the portal could not answer, want it grown above %s", grown, base)
	}

	changed := make(chan struct{}, 1)
	svc.networkEvents = func(context.Context) (<-chan struct{}, <-chan struct{}, func()) {
		return changed, nil, func() {}
	}
	// The burst window is another test's subject: this one is about what a change is
	// worth while the wait has grown.
	previousSpacing := networkEventSpacing
	networkEventSpacing = 0
	t.Cleanup(func() { networkEventSpacing = previousSpacing })

	svc.Start()
	t.Cleanup(svc.Stop)
	waitFor(t, 5*time.Second, "the round the loop makes when it starts", func() bool {
		return reads.Load() > 4
	})

	beforePages, beforeReads := pages.Load(), reads.Load()
	changed <- struct{}{}
	time.Sleep(300 * time.Millisecond)

	if got := pages.Load() - beforePages; got != 1 {
		t.Errorf("a change during the failure wait made %d cheap look(s) at the portal page, want exactly one", got)
	}
	if got := reads.Load() - beforeReads; got != 0 {
		t.Errorf("a change during the failure wait read the session %d time(s), want none: the portal is what is failing", got)
	}
}

// The measurement behind this wave: a flapping link with the session down and the
// portal busy used to submit a login per flap, with the failure wait already grown.
func TestAFlappingLinkDoesNotRepeatTheLogin(t *testing.T) {
	sp := &stubPortal{online: false, loginBody: `{"result":0,"ret_code":"3","msg":"portal busy"}`}
	cfg := sp.start(t)
	svc := NewService(cfg)

	changed := make(chan struct{}, 1)
	svc.networkEvents = func(context.Context) (<-chan struct{}, <-chan struct{}, func()) {
		return changed, nil, func() {}
	}
	svc.Start()
	t.Cleanup(svc.Stop)

	waitFor(t, 5*time.Second, "the first round to sign in", func() bool {
		_, logins := sp.counts()
		return logins > 0
	})
	_, first := sp.counts()

	// Five flaps of a link that keeps coming back, one every 300ms.
	for i := 0; i < 5; i++ {
		changed <- struct{}{}
		time.Sleep(300 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond)

	_, logins := sp.counts()
	if logins != first {
		t.Errorf("five flaps in 1.5s submitted %d further login(s) (first round included %d), want none: a flap is not news about a busy portal",
			logins-first, first)
	}
}

// The bound the configuration names is the longest wait there is: the spread is
// taken out of the wait rather than added to it.
func TestTheAwayBoundIsTheLongestWait(t *testing.T) {
	base := 5 * time.Second
	bound := 600 * time.Second

	var maxWait, minWait time.Duration
	seen := map[time.Duration]struct{}{}
	for i := 0; i < 1000; i++ {
		// A deterministic spread of rnd over [0,1), so a failure can be repeated.
		rnd := float64((i*7919)%1000) / 1000
		wait := nextOffCampusWait(base, bound, 12, rnd)
		seen[wait] = struct{}{}
		if i == 0 || wait > maxWait {
			maxWait = wait
		}
		if i == 0 || wait < minWait {
			minWait = wait
		}
	}
	t.Logf("1000 draws at streak 12: min=%s max=%s distinct=%d", minWait, maxWait, len(seen))

	if maxWait > bound {
		t.Errorf("the longest draw is %s, above the configured bound %s", maxWait, bound)
	}
	if minWait < base {
		t.Errorf("the shortest draw is %s, below the detection interval %s", minWait, base)
	}
	if len(seen) < 10 {
		t.Errorf("only %d distinct waits in 1000 draws, so the spread is gone", len(seen))
	}
	if minWait < bound-bound/4 {
		t.Errorf("the spread goes further down than a quarter: %s against a bound of %s", minWait, bound)
	}

	// The first round away waits the interval, clamped: a wait below the detection
	// interval would ask the portal more often than the reader asked for.
	if got := nextOffCampusWait(base, bound, 1, 0.999); got != base {
		t.Errorf("the first round away waits %s, want the interval %s", got, base)
	}
	// And an interval longer than the bound is not shortened by it.
	if got := nextOffCampusWait(time.Hour, bound, 12, 0); got != time.Hour {
		t.Errorf("an interval above the bound gave %s, want it left at %s", got, time.Hour)
	}
}

// The snapshot during an away round carries the last reading's session fields
// instead of clearing them: a cleared count cannot be told from a count of zero, and
// the page drew a counter that fell to 0 and came back.
func TestTheAwaySnapshotKeepsTheSessionFields(t *testing.T) {
	sp := &stubPortal{online: true, loginBody: `{"result":0,"ret_code":"1","msg":"wrong account or password"}`}
	cfg := sp.start(t)
	cfg.Accounts[0].ISPs = []string{"@cmcc", ""}
	cfg.SwitchToPreferredService = true
	cfg.PreferredMoveLimit = 3
	previous := switchRetryPeriod
	switchRetryPeriod = 0
	t.Cleanup(func() { switchRetryPeriod = previous })

	// The loop walks away and back, so the answer the address half gives changes between
	// its rounds: the way to the portal is the loopback address the test portal is served
	// on while it is on the campus network, and TEST-NET-3 while it is away.
	use := stubTheAddressHalf(t, "127.0.0.1")
	svc := NewService(cfg)
	svc.tick() // one move, refused by the portal

	onCampus := svc.Snapshot()
	if onCampus.PreferredRefusals == 0 {
		t.Fatalf("the refused move was not counted: %s", DescribeSnapshot(onCampus))
	}

	// Away: the portal page stops answering and the route to it leaves from no range.
	sp.pageDown.Store(true)
	cfg.CampusCIDRs = []string{"198.51.100.0/24"}
	use(theAwayAddress)
	svc.tick()

	away := svc.Snapshot()
	if away.State != StateOffCampus {
		t.Fatalf("State = %v, want Off campus", away.State)
	}
	if away.PreferredRefusals != onCampus.PreferredRefusals {
		t.Errorf("PreferredRefusals = %d while away, want the last reading's %d", away.PreferredRefusals, onCampus.PreferredRefusals)
	}
	if away.UsedISP != onCampus.UsedISP || away.PreferredISP != onCampus.PreferredISP {
		t.Errorf("the service types became usedIsp=%q preferredIsp=%q while away, want %q and %q",
			away.UsedISP, away.PreferredISP, onCampus.UsedISP, onCampus.PreferredISP)
	}
	if away.MoveToPreferred != onCampus.MoveToPreferred || (away.SwitchRefused == nil) != (onCampus.SwitchRefused == nil) {
		t.Errorf("the move's state became moveToPreferred=%v refused=%v while away, want %v and %v",
			away.MoveToPreferred, away.SwitchRefused != nil, onCampus.MoveToPreferred, onCampus.SwitchRefused != nil)
	}

	// Back on the campus network the count continues from where it was.
	sp.pageDown.Store(false)
	cfg.CampusCIDRs = []string{campusRangeOfTheTestPortal}
	use("127.0.0.1")
	svc.tick()
	if back := svc.Snapshot(); back.PreferredRefusals < onCampus.PreferredRefusals {
		t.Errorf("after coming back the count is %d, want it at least the %d it was", back.PreferredRefusals, onCampus.PreferredRefusals)
	}
}

// One line, one statement: the reason already opens with "not on the campus
// network", so the log line does not open with it a second time.
func TestTheAwayLineSaysItOnce(t *testing.T) {
	dir := t.TempDir()
	logging.Log.Init(dir, true)
	t.Cleanup(logging.Log.CloseFile)

	sp := &stubPortal{online: true}
	cfg := sp.start(t)
	cfg.CampusCIDRs = []string{"198.51.100.0/24"}
	stubTheAddressHalf(t, theAwayAddress)
	svc := NewService(cfg)
	svc.tick()

	data, err := os.ReadFile(filepath.Join(dir, "app.log"))
	if err != nil {
		t.Fatalf("reading the log: %v", err)
	}
	said := 0
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.Contains(line, "not on the campus network") {
			continue
		}
		said++
		if n := strings.Count(line, "not on the campus network"); n != 1 {
			t.Errorf("the line says it %d times: %q", n, strings.TrimSpace(line))
		}
	}
	if said == 0 {
		t.Fatalf("no line says where the machine is:\n%s", data)
	}
}

// The gate's log says which range matched and not which of this machine's addresses
// is in it: that is a fact about where the reader is, and the criterion held either
// way.
func TestTheCampusGateLogNamesNoLocalAddress(t *testing.T) {
	dir := t.TempDir()
	logging.Log.Init(dir, true)
	t.Cleanup(logging.Log.CloseFile)
	// The gate speaks at the debug level: this test is about what that line says.
	verbose := logging.Log.Verbose()
	logging.Log.SetVerbose(true)
	t.Cleanup(func() { logging.Log.SetVerbose(verbose) })

	sp := &stubPortal{online: true}
	cfg := sp.start(t)
	cfg.CampusCIDRs = []string{campusRangeOfTheTestPortal} // holds the address the test portal is served on
	// The test portal is served on the loopback address, which the kernel has not settled
	// on as a source, so the enumeration is the half that answers here - the one line this
	// test is about.
	stubTheAddressHalf(t, "127.0.0.1")
	svc := NewService(cfg)
	svc.tick()

	data, err := os.ReadFile(filepath.Join(dir, "app.log"))
	if err != nil {
		t.Fatalf("reading the log: %v", err)
	}
	matched := false
	for _, line := range strings.Split(string(data), "\n") {
		if strings.Contains(line, "is inside") {
			matched = true
			// The range, yes; the address, no. The portal's own address appears on other
			// gate lines and is a configured fact, not this machine's.
			if strings.Contains(line, "127.0.0.1 is inside") || strings.Contains(line, ": is inside") {
				t.Errorf("the line names the address that matched: %q", strings.TrimSpace(line))
			}
		}
	}
	if !matched {
		t.Fatalf("no line says the address half held:\n%s", data)
	}
	if !strings.Contains(string(data), "an address of this machine is inside "+campusRangeOfTheTestPortal) {
		t.Errorf("the line does not name the range that matched:\n%s", data)
	}
}

// An away round says nothing about the portal's health: it must not claim the portal
// recovered either, or a flapping address keeps a failing portal at the shortest
// wait there is.
func TestAnAwayRoundKeepsTheFailureStreak(t *testing.T) {
	var reads atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "eportal") {
			reads.Add(1)
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = io.WriteString(w, "var v4ip = '203.0.113.7';")
	}))
	t.Cleanup(srv.Close)

	cfg := &config.Config{
		Accounts:             []config.Account{{Username: "s1234567", Password: "p@ss", ISPs: []string{"@zgyd"}}},
		PortalBaseURL:        srv.URL + "/",
		EportalURL:           srv.URL + "/eportal/",
		AccountPrefix:        ",0,",
		CheckIntervalSeconds: 5,
		HTTPTimeoutSeconds:   5,
		AutoLogin:            true,
		JsVersion:            "3.3.3",
		CampusCIDRs:          []string{campusRangeOfTheTestPortal},
	}
	// The address half is answered per round here, so that this is a loop that leaves the
	// campus network for one round and comes back: the route to the portal is the loopback
	// address the test server answers on while it is on, and TEST-NET-3 while it is away.
	use := stubTheAddressHalf(t, "127.0.0.1")
	svc := NewService(cfg)
	base := time.Duration(cfg.CheckIntervalSeconds) * time.Second
	for i := 0; i < 4; i++ {
		svc.tick()
	}
	grown := svc.waitBeforeNextCheck(base)

	// Away for one round, then back on the campus network with the portal still down.
	cfg.CampusCIDRs = []string{"198.51.100.0/24"}
	use(theAwayAddress)
	svc.tick()
	svc.mu.Lock()
	streakWhileAway := svc.transientStreak
	svc.mu.Unlock()

	cfg.CampusCIDRs = []string{campusRangeOfTheTestPortal}
	use("127.0.0.1")
	svc.tick()
	after := svc.waitBeforeNextCheck(base)

	if streakWhileAway != 4 {
		t.Errorf("the run of portal failures became %d over one away round, want the 4 it was", streakWhileAway)
	}
	if after < grown {
		t.Errorf("the wait came back at %s after one away round, want it at least the %s the failures had earned", after, grown)
	}
}

// The message a reader is shown is the other place the configured portal address
// used to be printed as written. A portal URL may carry credentials, and the state
// that says the portal did not answer is drawn on the page.
func TestTheAwayMessageDoesNotPrintThePasswordInTheAddress(t *testing.T) {
	base := closedBase(t)
	cfg := &config.Config{
		Accounts: []config.Account{
			{Username: "s1234567", Password: "p@ss", ISPs: []string{""}},
		},
		PortalBaseURL:         "http://probeuser:probeSECRETpw@" + strings.TrimPrefix(base, "http://") + "/",
		EportalURL:            base + "/eportal/",
		HTTPTimeoutSeconds:    2,
		AutoLogin:             true,
		CampusCIDRs:           []string{"198.51.100.0/24"},
		OffCampusCheckSeconds: 600,
	}
	// The portal does not answer, and the route to it leaves from no range: away. The
	// round after this one asks the same question with the address inside a campus range.
	use := stubTheAddressHalf(t, theAwayAddress)
	svc := NewService(cfg)
	svc.tick()

	snap := svc.Snapshot()
	if snap.State != StateOffCampus {
		t.Fatalf("State = %v, want Off campus", snap.State)
	}
	if strings.Contains(snap.Message, "probeSECRETpw") {
		t.Errorf("the message carries the password in the portal address: %q", snap.Message)
	}
	if !strings.Contains(snap.Message, "did not answer") {
		t.Errorf("the message does not say the portal did not answer: %q", snap.Message)
	}

	// And the same address with the machine on the campus network: the portal's own
	// trouble, which is the other wording.
	cfg.CampusCIDRs = []string{campusRangeOfTheTestPortal}
	use("127.0.0.1")
	svc.tick()
	down := svc.Snapshot()
	if down.State != StateError {
		t.Fatalf("State = %v, want Error: the address is in a campus range and the portal does not answer", down.State)
	}
	if strings.Contains(down.Message, "probeSECRETpw") || strings.Contains(down.LastError, "probeSECRETpw") {
		t.Errorf("the portal-down message carries the password in the address: %q / %q", down.Message, down.LastError)
	}
	if !strings.Contains(down.LastError, "portal unreachable") {
		t.Errorf("LastError = %q, want it to say the portal is unreachable", down.LastError)
	}
}

// The wait the snapshot publishes is the one the loop keeps. This is the other half
// of PF-2: it is not enough that a wake-up does not start a round of its own, the
// loop still has to wake when it said it would - and not a moment before, whatever
// the platform reports in between.
func TestTheAwayWaitIsTheOneTheLoopKeeps(t *testing.T) {
	sp := &stubPortal{online: true}
	cfg := sp.start(t)
	cfg.CampusCIDRs = []string{"198.51.100.0/24"} // away
	cfg.CheckIntervalSeconds = 1
	cfg.OffCampusCheckSeconds = 5
	stubTheAddressHalf(t, theAwayAddress)
	svc := NewService(cfg)
	// The growth has already reached the bound, so the first away round waits it out
	// rather than ramping to it: the ramp is another test's subject.
	svc.offCampusStreak = 100

	ticks := make(chan struct{}, 1)
	svc.networkEvents = func(context.Context) (<-chan struct{}, <-chan struct{}, func()) {
		return nil, ticks, func() {}
	}
	var mu sync.Mutex
	var rounds []time.Time
	svc.SetListener(func(Snapshot) {
		mu.Lock()
		rounds = append(rounds, time.Now())
		mu.Unlock()
	})

	svc.Start()
	t.Cleanup(svc.Stop)

	waitFor(t, 10*time.Second, "the first round to find the machine away", func() bool {
		return svc.Snapshot().State == StateOffCampus
	})
	mu.Lock()
	last := rounds[len(rounds)-1]
	mu.Unlock()
	bound := time.Duration(cfg.OffCampusCheckSeconds) * time.Second
	eta := svc.waitBeforeNextCheck(time.Duration(cfg.CheckIntervalSeconds) * time.Second)
	if eta > bound || eta < bound-bound/4 {
		t.Fatalf("the away wait is %s, want it within [%s, %s]", eta, bound-bound/4, bound)
	}

	// A wake-up every 10ms for the whole wait: if any of them counted as a round, one
	// would arrive long before the wait the snapshot published.
	tickDone := make(chan struct{})
	go func() {
		defer close(tickDone)
		deadline := time.Now().Add(eta + 2*time.Second)
		for time.Now().Before(deadline) {
			select {
			case ticks <- struct{}{}:
			default:
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()

	// Nothing before three quarters of the wait it published.
	early := last.Add(eta * 3 / 4)
	for time.Now().Before(early) {
		mu.Lock()
		early := len(rounds) > 1
		mu.Unlock()
		if early {
			t.Fatalf("a round arrived in %s while the snapshot said the next check was in %s: a wake-up shortened the wait",
				shortDuration(time.Since(last)), shortDuration(eta))
		}
		time.Sleep(20 * time.Millisecond)
	}

	// And one at about the wait it published.
	waitFor(t, eta+2*time.Second, "the round the wait published", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(rounds) > 1
	})
	mu.Lock()
	arrived := rounds[1]
	mu.Unlock()
	t.Logf("the snapshot published %s and the round arrived after %s", shortDuration(eta), shortDuration(arrived.Sub(last)))
	if elapsed := arrived.Sub(last); elapsed > eta+time.Second {
		t.Errorf("the round arrived %s after the last one, and the snapshot said %s", shortDuration(elapsed), shortDuration(eta))
	}
	<-tickDone
}

// The address half, told which address the portal is reached over. Both of its seams are
// variables, so a machine with two networks on it is a few lines of a test rather than a
// second network card.

// campusTestConfig is a configuration naming one campus range, for the tests that ask the
// address half directly.
func campusTestConfig() *config.Config {
	return &config.Config{PortalBaseURL: "http://10.9.1.3/", CampusCIDRs: []string{"10.9.0.0/16"}}
}

// stubLocalAddresses makes interfaceAddrs answer with these addresses for the length of
// one test.
func stubLocalAddresses(t *testing.T, addresses ...string) {
	t.Helper()
	previous := interfaceAddrs
	listed := make([]net.Addr, 0, len(addresses))
	for _, raw := range addresses {
		ip := net.ParseIP(raw)
		if ip == nil {
			t.Fatalf("%q is not an address", raw)
		}
		listed = append(listed, &net.IPNet{IP: ip, Mask: net.CIDRMask(24, 32)})
	}
	interfaceAddrs = func() ([]net.Addr, error) { return listed, nil }
	t.Cleanup(func() { interfaceAddrs = previous })
}

// stubRouteToThePortal makes the route to the portal leave from source, or fail when
// routeErr is set, and returns a pointer to the host:port it was asked about.
func stubRouteToThePortal(t *testing.T, source string, routeErr error) *string {
	t.Helper()
	previous := outboundAddress
	asked := new(string)
	outboundAddress = func(hostPort string) (net.IP, error) {
		*asked = hostPort
		if routeErr != nil {
			return nil, routeErr
		}
		ip := net.ParseIP(source)
		if ip == nil {
			t.Fatalf("%q is not an address", source)
		}
		return ip, nil
	}
	t.Cleanup(func() { outboundAddress = previous })
	return asked
}

// theAwayAddress is the address a test names when it wants the address half to find the
// machine away: TEST-NET-3, which no configuration writes a campus range over and which no
// machine has.
const theAwayAddress = "203.0.113.9"

// stubTheAddressHalf answers the address half of the campus gate from the test instead of
// from this machine: the route to the portal leaves from address, and address is what the
// enumeration of this machine's own addresses holds as well. Both halves are seams a test
// can take (campus.go:167 for the enumeration, campus.go:178 for the route), and taking them
// is what makes a round a statement about the criterion rather than about the host it runs
// on: a machine whose interfaces cannot be listed - a container, the wine job - answers the
// enumeration with an error, addressInCampusRanges answers that as "inside" on purpose, and
// the round then reads as on the campus network whatever the configuration names.
//
// One address for both seams is deliberate: two would be two networks, and the narrowing is
// about which network the portal is reached over. Where the address is one the kernel has
// not settled on - 127.0.0.1, the loopback range a test portal is served on - the
// enumeration is the half that answers, because the route's own answer is passed over; that
// is the program's order, and it is the order these tests used to get from the host's own
// loopback address by accident.
//
// The returned function changes the address for the rounds that follow, which is what a
// change of the network does to this question: a loop that walks away and back is two calls
// on it.
func stubTheAddressHalf(t *testing.T, address string) func(string) {
	t.Helper()

	current := net.ParseIP(address)
	if current == nil {
		t.Fatalf("%q is not an address", address)
	}
	previousAddrs, previousRoute := interfaceAddrs, outboundAddress
	var mu sync.Mutex
	answer := func() net.IP {
		mu.Lock()
		defer mu.Unlock()
		return current
	}
	interfaceAddrs = func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: answer(), Mask: net.CIDRMask(24, 32)}}, nil
	}
	outboundAddress = func(string) (net.IP, error) { return answer(), nil }
	t.Cleanup(func() { interfaceAddrs, outboundAddress = previousAddrs, previousRoute })

	return func(next string) {
		ip := net.ParseIP(next)
		if ip == nil {
			t.Fatalf("%q is not an address", next)
		}
		mu.Lock()
		defer mu.Unlock()
		current = ip
	}
}

// The address half asks the route to the portal first, and once it answers, only the
// route's answer counts: a laptop with a card on the campus network and a phone tethered
// to it is on two networks, and only the one the portal is reached over says where it is.
// The enumeration answers only when the route cannot be asked at all - which is the case
// a change of the network is in, and is what keeps that moment from reading as away.
func TestTheAddressHalfIsPinnedToTheRouteToThePortal(t *testing.T) {
	const (
		// wired is the card that is on the campus network and not the one the portal is
		// reached over.
		wired = "10.9.2.7"
		// hotspot is the phone the machine is tethered to: the default route.
		hotspot = "172.20.10.4"
		// away is TEST-NET-3, where no machine is.
		away = "203.0.113.9"
	)
	cfg := campusTestConfig()
	ranges := cfg.CampusNetworks()

	t.Run("the address the portal is reached over is inside a range", func(t *testing.T) {
		stubLocalAddresses(t, away, wired)
		asked := stubRouteToThePortal(t, wired, nil)
		found := addressInCampusRanges(cfg, ranges)
		if !found.InRange || !found.Routed || !found.SourceInRange {
			t.Fatalf("found = %+v, want the route's own address to be the one inside the range", found)
		}
		if found.Matched == nil || found.Matched.String() != "10.9.0.0/16" {
			t.Errorf("Matched = %v, want the range that holds it", found.Matched)
		}
		if *asked != "10.9.1.3:80" {
			t.Errorf("the route was asked about %q, want the portal page's host and its scheme's port (10.9.1.3:80)", *asked)
		}
	})

	t.Run("a second card inside a range does not keep the machine where it was", func(t *testing.T) {
		// The route leaves from the phone: 172.20.10.4 is in no range the configuration
		// names, and the wired card being inside one does not answer the question the
		// criterion asks. The way this machine goes to the portal is across the phone's
		// network, and the login the campus network would let through is not this one.
		// This is the narrowing: the case used to be counted as on the campus network.
		stubLocalAddresses(t, wired, hotspot)
		stubRouteToThePortal(t, hotspot, nil)
		found := addressInCampusRanges(cfg, ranges)
		if found.InRange || found.SourceInRange {
			t.Fatalf("found = %+v, want a machine that is away: the address the route picks is the one the criterion is about", found)
		}
		if !found.Routed {
			t.Fatalf("found = %+v, want the answer to say the route is what answered", found)
		}
		if found.Matched != nil {
			t.Errorf("Matched = %v, want no range named: a range that holds another address of this machine did not answer", found.Matched)
		}
	})

	t.Run("no address of this machine is inside a range", func(t *testing.T) {
		stubLocalAddresses(t, away, hotspot)
		stubRouteToThePortal(t, hotspot, nil)
		found := addressInCampusRanges(cfg, ranges)
		if found.InRange || !found.Routed || found.SourceInRange {
			t.Fatalf("found = %+v, want a machine away from the campus network", found)
		}
		if found.Matched != nil {
			t.Errorf("Matched = %v, want no range named", found.Matched)
		}
	})

	t.Run("a route that cannot be found falls back to every address", func(t *testing.T) {
		// A route that cannot be found says nothing about where the machine is, and it
		// must not be turned into "away": the enumeration answers, as it did before.
		stubLocalAddresses(t, wired)
		stubRouteToThePortal(t, "", fmt.Errorf("dial udp 10.9.1.3:80: connect: network is unreachable"))
		found := addressInCampusRanges(cfg, ranges)
		if !found.InRange {
			t.Fatalf("found = %+v, want the enumeration's answer: the route's failure is not a verdict", found)
		}
		if found.Routed || found.SourceInRange {
			t.Errorf("found = %+v, want the answer to say it did not come from the route", found)
		}
		if found.Matched == nil || found.Matched.String() != "10.9.0.0/16" {
			t.Errorf("Matched = %v, want the range that holds the address", found.Matched)
		}
	})

	t.Run("and the fallback answers the way it did before when no address is in a range", func(t *testing.T) {
		stubLocalAddresses(t, away)
		stubRouteToThePortal(t, "", fmt.Errorf("dial udp 10.9.1.3:80: connect: network is unreachable"))
		found := addressInCampusRanges(cfg, ranges)
		if found.InRange || found.Routed {
			t.Fatalf("found = %+v, want the enumeration's answer and no route", found)
		}
	})

	t.Run("a portal page address that names no route is not asked about", func(t *testing.T) {
		stubLocalAddresses(t, wired)
		asked := stubRouteToThePortal(t, wired, nil)
		for _, base := range []string{"", "http://10.9.1.3:0/", "10.9.1.3:801", "http:///eportal/"} {
			*asked = ""
			unparsed := &config.Config{PortalBaseURL: base, CampusCIDRs: []string{"10.9.0.0/16"}}
			found := addressInCampusRanges(unparsed, unparsed.CampusNetworks())
			if *asked != "" {
				t.Errorf("portalBaseUrl=%q had the route asked about %q: there is no host and port to ask about", base, *asked)
			}
			if !found.InRange || found.Routed {
				t.Errorf("portalBaseUrl=%q: found = %+v, want the enumeration's answer", base, found)
			}
		}
	})
}

// The grace the narrowed criterion needs: an address the kernel answers with while a
// change of the network is settling - link-local, unspecified, loopback - is not an answer
// about where the portal is reached from, so it is treated as a route that could not be
// asked and the enumeration answers, as it did before the route was asked. Only a real
// address of this machine is the narrowed criterion's, and that case is kept beside them
// so the grace cannot swallow it.
func TestALocalOrUnspecifiedSourceAddressIsTreatedAsNoRouteAtAll(t *testing.T) {
	const (
		// wired is the card inside the campus range, which the enumeration finds.
		wired = "10.9.2.7"
		// hotspot is a real address of this machine that no range names.
		hotspot = "172.20.10.4"
	)
	cfg := campusTestConfig()
	ranges := cfg.CampusNetworks()

	t.Run("a source that says nothing about the route falls back to every address", func(t *testing.T) {
		for _, source := range []string{
			"169.254.13.7", // link-local, IPv4: a card that is up and has not been given an address
			"fe80::1",      // link-local, IPv6
			"0.0.0.0",      // unspecified, IPv4: a socket with no interface behind it
			"::",           // unspecified, IPv6
			"127.0.0.1",    // loopback, IPv4: the portal is this machine
			"::1",          // loopback, IPv6
		} {
			stubLocalAddresses(t, wired)
			stubRouteToThePortal(t, source, nil)
			found := addressInCampusRanges(cfg, ranges)
			if !found.InRange || found.Routed || found.SourceInRange {
				t.Errorf("source %s: found = %+v, want the enumeration's answer: an address the kernel has not settled on is not a verdict", source, found)
			}
			if found.Matched == nil || found.Matched.String() != "10.9.0.0/16" {
				t.Errorf("source %s: Matched = %v, want the range that holds the address", source, found.Matched)
			}
		}
	})

	t.Run("a real address that is not in a range is still away", func(t *testing.T) {
		// The narrowing is untouched by the grace: this is the answer a source that was
		// settled on gives, and the account behind it does not sign in.
		stubLocalAddresses(t, wired)
		stubRouteToThePortal(t, hotspot, nil)
		found := addressInCampusRanges(cfg, ranges)
		if found.InRange || !found.Routed || found.SourceInRange {
			t.Fatalf("found = %+v, want a machine away: a real address outside the ranges is the narrowed answer, not a question that failed", found)
		}
		if found.Matched != nil {
			t.Errorf("Matched = %v, want no range named", found.Matched)
		}
	})
}

// The route is asked about the portal page's own host and port: that is the address the
// pre-check reads and the one the campus-range warnings describe the network from.
func TestTheRouteIsAskedAboutThePortalPagesOwnHostAndPort(t *testing.T) {
	for _, want := range []struct{ base, hostPort string }{
		{"http://10.9.1.3/", "10.9.1.3:80"},
		{"https://10.9.1.3/", "10.9.1.3:443"},
		{"http://portal.example.edu/", "portal.example.edu:80"},
		{"http://10.9.1.3:801/eportal/", "10.9.1.3:801"},
		{"http://[::1]:801/eportal/", "[::1]:801"},
	} {
		cfg := &config.Config{PortalBaseURL: want.base}
		if got, ok := portalRouteAddress(cfg); !ok || got != want.hostPort {
			t.Errorf("portalRouteAddress(%q) = %q, %v, want %q", want.base, got, ok, want.hostPort)
		}
	}
	for _, base := range []string{"", "10.9.1.3:801", "http://10.9.1.3:0/", "http:///eportal/"} {
		cfg := &config.Config{PortalBaseURL: base}
		if got, ok := portalRouteAddress(cfg); ok {
			t.Errorf("portalRouteAddress(%q) = %q, true, want nothing to ask a route about", base, got)
		}
	}
}

// wsaEOPNOTSUPP is what Wine answers when Go sets a UDP socket up: netFD.init asks the
// socket for SIO_UDP_CONNRESET and SIO_UDP_NETRESET once it is made, the Windows kernel
// implements both of them, and Wine's ws2_32 answers every ioctl it does not know with this
// one. A Windows kernel accepting them is the whole reason the question below is cheap, so
// this number arriving here says Wine's socket layer and not a Windows that has gone wrong.
const wsaEOPNOTSUPP = syscall.Errno(10045)

// underWine reports whether this process is a Windows build running on Wine, where no UDP
// socket can be made at all and the kernel therefore cannot be asked what the route to the
// portal leaves from.
//
// The environment is asked by taking a UDP socket apart rather than by reading
// wine_get_version: that export is how Wine is named for certain, but reaching it takes
// syscall.NewLazyDLL, which exists only in a file built for Windows, and this check has to
// compile into the Linux tests as well. What is left is as specific: a socket layer that
// refuses an ioctl Windows implements with WSAEOPNOTSUPP is Wine, and a Windows whose socket
// setup fails for any other reason is left to run the test and to fail there, which is what
// a Windows that has gone wrong should do.
func underWine() bool {
	if runtime.GOOS != "windows" {
		return false
	}
	conn, err := net.Dial("udp", "127.0.0.1:9")
	if err == nil {
		_ = conn.Close()
		return false
	}
	var errno syscall.Errno
	return errors.As(err, &errno) && errno == wsaEOPNOTSUPP
}

// The address the route picks comes from the kernel and costs no packet: the socket is
// connected over UDP, which sends nothing, so asking it before every round is not a
// request to the portal.
func TestTheAddressTheRoutePicksComesFromTheKernelWithoutSendingAPacket(t *testing.T) {
	if underWine() {
		// Wine answers both ioctls with WSAEOPNOTSUPP (10045), so the socket Go needs to
		// ask this question is never made and there is nothing here to observe. A real
		// Windows answers both, and the test runs there - which is why the skip is a
		// property of the environment and not of the platform.
		t.Skip("Wine refuses the UDP ioctls Go sets a socket up with (WSAEOPNOTSUPP, 10045), so no UDP socket can be made here and the kernel cannot be asked what the route leaves from")
	}
	ip, err := sourceAddressFor("127.0.0.1:9")
	if err != nil {
		t.Fatalf("the route to 127.0.0.1:9 has no source address: %v", err)
	}
	if !ip.Equal(net.ParseIP("127.0.0.1")) {
		t.Errorf("sourceAddressFor(127.0.0.1:9) = %v, want the loopback address the route to it leaves from", ip)
	}
}

// The gate's line says which answer the address half gave, and under the narrowed
// criterion it says why a machine that has an address inside a range can still be away:
// the route to the portal leaves from another network, and that network is the one the
// criterion is about. It names the range and not the address, as it did before the route
// was asked. The fallback is the line of a question that could not be asked, so it is a
// debug line and nothing louder: not finding the route says nothing about where the
// machine is.
func TestTheCampusGateLogSaysWhichNetworkTheAddressHalfFound(t *testing.T) {
	// newLog starts a log for one case and answers its directory.
	newLog := func(t *testing.T) string {
		t.Helper()
		dir := t.TempDir()
		logging.Log.Init(dir, true)
		t.Cleanup(logging.Log.CloseFile)
		verbose := logging.Log.Verbose()
		logging.Log.SetVerbose(true)
		t.Cleanup(func() { logging.Log.SetVerbose(verbose) })
		return dir
	}
	// readLog answers what was written so far.
	readLog := func(t *testing.T, dir string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, "app.log"))
		if err != nil {
			t.Fatalf("reading the log: %v", err)
		}
		return string(data)
	}
	// lineWith answers the last line of the log that holds fragment, and "" when none
	// does.
	lineWith := func(log, fragment string) string {
		line := ""
		for _, candidate := range strings.Split(log, "\n") {
			if strings.Contains(candidate, fragment) {
				line = candidate
			}
		}
		return line
	}

	t.Run("the route's address is outside the ranges and another address is inside one", func(t *testing.T) {
		dir := newLog(t)
		cfg := campusTestConfig()
		stubLocalAddresses(t, "10.9.2.7", "172.20.10.4")
		stubRouteToThePortal(t, "172.20.10.4", nil)
		found := addressInCampusRanges(cfg, cfg.CampusNetworks())
		if found.InRange || !found.Routed || found.SourceInRange {
			t.Fatalf("found = %+v, want the route's address to be the one that answered, and it is in no range", found)
		}

		log := readLog(t, dir)
		line := lineWith(log, "the address the route to the portal picks is in none of the campus ranges")
		if line == "" {
			t.Fatalf("no line says the route's address is in none of the ranges:\n%s", log)
		}
		if !strings.Contains(line, "10.9.0.0/16") {
			t.Errorf("the line does not name the ranges that were asked about: %q", strings.TrimSpace(line))
		}
		if !strings.Contains(line, "not on the campus network") {
			t.Errorf("the line does not say the machine is away: %q", strings.TrimSpace(line))
		}
		for _, address := range []string{"10.9.2.7", "172.20.10.4"} {
			if strings.Contains(log, address) {
				t.Errorf("the log names this machine's own address %s: %q", address, strings.TrimSpace(line))
			}
		}
	})

	t.Run("a route that cannot be asked is a debug line, and the enumeration is what is logged", func(t *testing.T) {
		dir := newLog(t)
		cfg := campusTestConfig()
		stubLocalAddresses(t, "10.9.2.7")
		stubRouteToThePortal(t, "", fmt.Errorf("dial udp 10.9.1.3:80: connect: network is unreachable"))
		found := addressInCampusRanges(cfg, cfg.CampusNetworks())
		if !found.InRange || found.Routed {
			t.Fatalf("found = %+v, want the enumeration's answer", found)
		}

		log := readLog(t, dir)
		fallback := lineWith(log, "the address this machine reaches the portal over could not be found")
		if fallback == "" {
			t.Fatalf("no line says the route to the portal could not be found:\n%s", log)
		}
		if !strings.Contains(fallback, "[DEBUG]") {
			t.Errorf("the line is not a debug line: %q", strings.TrimSpace(fallback))
		}
		for _, candidate := range strings.Split(log, "\n") {
			if strings.Contains(candidate, "[WARN]") || strings.Contains(candidate, "[ERROR]") {
				t.Errorf("a route that could not be asked was logged above the debug level: %q", strings.TrimSpace(candidate))
			}
		}
		enumerated := lineWith(log, "the route to the portal cannot be asked, and an address of this machine is inside")
		if enumerated == "" {
			t.Fatalf("no line says the enumeration answered instead of the route:\n%s", log)
		}
		if !strings.Contains(enumerated, "10.9.0.0/16") {
			t.Errorf("the line does not name the range the address is in: %q", strings.TrimSpace(enumerated))
		}
	})

	t.Run("an address the kernel has not settled on is a debug line that names its kind", func(t *testing.T) {
		// The reason a link-local source is not a verdict has to be in the line, and the
		// address itself must not be: which of this machine's addresses it is is a fact about
		// where the reader is.
		dir := newLog(t)
		cfg := campusTestConfig()
		stubLocalAddresses(t, "10.9.2.7")
		stubRouteToThePortal(t, "169.254.13.7", nil)
		found := addressInCampusRanges(cfg, cfg.CampusNetworks())
		if !found.InRange || found.Routed {
			t.Fatalf("found = %+v, want the enumeration's answer", found)
		}

		log := readLog(t, dir)
		// The address itself first: it is this machine's own, and the gate's lines name the
		// kind of address and never the address.
		if strings.Contains(log, "169.254.13.7") {
			t.Errorf("the log names the address the route answered with, which is this machine's own:\n%s", log)
		}
		line := lineWith(log, "is link-local, which is an address the kernel has not settled on")
		if line == "" {
			t.Fatalf("no line says the route answered with a link-local address and that this is not a verdict:\n%s", log)
		}
		if !strings.Contains(line, "[DEBUG]") {
			t.Errorf("the line is not a debug line: %q", strings.TrimSpace(line))
		}
		if !strings.Contains(line, "could not be asked") {
			t.Errorf("the line does not say the question is treated as one that could not be asked: %q", strings.TrimSpace(line))
		}
		for _, candidate := range strings.Split(log, "\n") {
			if strings.Contains(candidate, "[WARN]") || strings.Contains(candidate, "[ERROR]") {
				t.Errorf("an address the kernel has not settled on was logged above the debug level: %q", strings.TrimSpace(candidate))
			}
		}
	})
}

// aPortalLimitingThisClient is the stub of the case the audit found: every answer
// the portal sends is a 503 carrying a Retry-After of its choosing, which is what a
// portal that is limiting this client answers - "please wait, come back later".
func aPortalLimitingThisClient(retryAfter string) *stubPortal {
	return &stubPortal{limitStatus: http.StatusServiceUnavailable, retryAfter: retryAfter}
}

// aLogIsKept starts the log in a directory of its own and hands back what was
// written to it, so a test can read the line a reader would see.
func aLogIsKept(t *testing.T) func() string {
	t.Helper()
	dir := t.TempDir()
	logging.Log.Init(dir, true)
	t.Cleanup(logging.Log.CloseFile)
	return func() string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, "app.log"))
		if err != nil {
			t.Fatalf("reading the log: %v", err)
		}
		return string(data)
	}
}

// TestAPortalThatAsksForTwoMinutesIsWaitedOut covers the finding this whole change
// is for. A portal that answers 503 with "Retry-After: 120" is telling this client
// how long to stay away; the loop used to come back after its own interval, which
// on the shipped configuration is 1.12 s, and asking a portal that has just said
// "two minutes" is how a client walks itself into a longer limit.
func TestAPortalThatAsksForTwoMinutesIsWaitedOut(t *testing.T) {
	log := aLogIsKept(t)
	svc := NewService(aPortalLimitingThisClient("120").start(t))
	base := time.Duration(svc.cfg.CheckIntervalSeconds) * time.Second

	svc.tick()

	if got := svc.waitBeforeNextCheck(base); got < 120*time.Second {
		t.Errorf("after a 503 with Retry-After: 120 the next check is in %s, want at least 2m0s", got)
	}
	// And it is said out loud: a check that comes back two minutes later is
	// otherwise indistinguishable from one that is stuck.
	if said := log(); !strings.Contains(said, "the portal asked for 2m0s before the next request") {
		t.Errorf("the log does not say what the portal asked for:\n%s", said)
	}
}

// TestARetryAfterInThePastIsNoWaitAtAll covers the date form: a portal whose clock
// is behind, or whose answer was held up on the way, names a moment that has
// already passed. That is "now", not a negative wait and not a wait until a moment
// that will never come, so the round behaves exactly as it did before the header
// was read.
func TestARetryAfterInThePastIsNoWaitAtAll(t *testing.T) {
	past := time.Now().UTC().Add(-10 * time.Minute).Format(http.TimeFormat)
	svc := NewService(aPortalLimitingThisClient(past).start(t))
	base := time.Duration(svc.cfg.CheckIntervalSeconds) * time.Second

	svc.tick()

	// The wait of one failed round: the interval plus at most the jitter share, and
	// certainly not the two minutes a future date would have asked for.
	most := base + time.Duration(float64(base)*backoffJitterFraction)
	if got := svc.waitBeforeNextCheck(base); got > most {
		t.Errorf("a Retry-After naming a moment that has passed gave a wait of %s, want no more than %s", got, most)
	}
}

// TestARetryAfterThatCannotBeReadChangesNothing covers the third shape: a value in
// neither form. It is not an error and not a command to wait, so the round keeps
// exactly the wait it kept before this change - the failing interval plus jitter.
func TestARetryAfterThatCannotBeReadChangesNothing(t *testing.T) {
	svc := NewService(aPortalLimitingThisClient("abc").start(t))
	base := time.Duration(svc.cfg.CheckIntervalSeconds) * time.Second

	svc.tick()

	most := base + time.Duration(float64(base)*backoffJitterFraction)
	got := svc.waitBeforeNextCheck(base)
	if got < base || got > most {
		t.Errorf("with a Retry-After that cannot be read the next check is in %s, want the failing interval %s plus at most its jitter share (<= %s)",
			got, base, most)
	}
}

// TestARetryAfterPastTheCeilingIsCapped covers the bound: a portal that asks for an
// hour must not turn the loop into one that never asks again, and the ceiling is the
// one a failed round already had - max(maxBackoff, the interval). The cap is said in
// the log, because a reader looking at a five minute wait has to be able to tell
// whether the program chose it or the portal did.
func TestARetryAfterPastTheCeilingIsCapped(t *testing.T) {
	log := aLogIsKept(t)
	svc := NewService(aPortalLimitingThisClient("3600").start(t))
	base := time.Duration(svc.cfg.CheckIntervalSeconds) * time.Second

	svc.tick()

	if got := svc.waitBeforeNextCheck(base); got != maxBackoff {
		t.Errorf("after a Retry-After of an hour the next check is in %s, want it capped at maxBackoff %s", got, maxBackoff)
	}
	said := log()
	if !strings.Contains(said, "the portal asked for 1h0m0s before the next request") ||
		!strings.Contains(said, "the wait is capped at 5m0s") {
		t.Errorf("the log does not say the ask was capped:\n%s", said)
	}
}

// TestARetryAfterIsKeptOnlyForThePortalsOwnTrouble covers the other side of the
// wiring: a header that arrives on a round the portal answered fully - the session
// was read, nothing failed - asks nothing of the next check. Waiting two minutes
// after a good round would be a limit this client invented.
func TestARetryAfterIsKeptOnlyForThePortalsOwnTrouble(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "120")
		if strings.HasPrefix(r.URL.Path, "/eportal/") {
			_, _ = io.WriteString(w, `{"result":1,"user_account":"s1234567","online_ip":"203.0.113.7"}`)
			return
		}
		_, _ = io.WriteString(w, "var v4ip = '203.0.113.7';")
	}))
	t.Cleanup(srv.Close)

	svc := NewService(&config.Config{
		Accounts:             []config.Account{{Username: "s1234567", Password: "p@ss", ISPs: []string{"@zgyd"}}},
		PortalBaseURL:        srv.URL + "/",
		EportalURL:           srv.URL + "/eportal/",
		AccountPrefix:        ",0,",
		CheckIntervalSeconds: 5,
		HTTPTimeoutSeconds:   5,
		AutoLogin:            true,
		JsVersion:            "3.3.3",
	})
	base := time.Duration(svc.cfg.CheckIntervalSeconds) * time.Second

	svc.tick()

	if got := svc.waitBeforeNextCheck(base); got != base {
		t.Errorf("a round the portal answered fully left a wait of %s for the next check, want the interval %s", got, base)
	}
}
