// Package portal is the Dr.COM eportal client: it asks the portal whether this
// client is online and submits a login when it is not.
package portal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"sdautologin/internal/config"
	"sdautologin/internal/logging"
)

const userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 " +
	"(KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36"

const (
	// replyLimit is how much of a reply is read. The portal answers a small JSON
	// object, so a reply larger than this is not one this program can use; the
	// byte past the limit is what tells a complete reply from a cut one.
	replyLimit = 4 << 20
	// homeRedirectLimit is how many redirects the portal home page may take. A
	// portal moves a browser on to a page of its own, so a hop or two is normal;
	// a chain longer than this is not, and each hop is a request the
	// configuration never named.
	homeRedirectLimit = 3
	// defaultPortalHost is the campus portal the shipped configuration points at
	// and the address a user recognises. Any other one is worth saying out loud,
	// because every credential the program holds is sent to it.
	defaultPortalHost = "10.9.1.3"
	// minMaskedSecretLen is the shortest password masked by its value. A one or
	// two character value occurs throughout a sentence, and replacing it would
	// leave the log unreadable; MaskSecrets still covers such a password
	// wherever it is spelled as the user_password parameter.
	minMaskedSecretLen = 3
)

// errReplyTooLarge marks a reply that was not read in full. A truncated reply is
// refused rather than parsed: a field placed past the cut would look like a
// field that was never there, which is how a forged answer turns into a report
// of a successful login.
var errReplyTooLarge = errors.New("the reply was larger than the read limit")

// Status is a snapshot of what the portal thinks about this client.
type Status struct {
	Reachable bool // the portal page answered, independent of being logged in
	// Known is true only when the online_list reply was usable, so Online can
	// be trusted. A transport error or an unexpected status leaves it false and
	// the caller must not read Online as "the session was dropped".
	Known       bool
	Online      bool // portal considers this client authenticated
	ClientIP    string
	ClientIPv6  string
	Account     string
	MAC         string
	OnlineSince string
	Message     string
	// RetryAfter is the longest wait the portal asked for in the round this
	// snapshot came from: what its Retry-After headers said, in either form, and 0
	// when they said nothing this program can read. It is the portal's own word
	// about when to come back, so a round that ended on the portal's trouble waits
	// at least this long (see nextBackoff in internal/service).
	RetryAfter time.Duration
}

type LoginResult struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Raw     string `json:"raw"`
	RetCode string `json:"retCode"`
	// Parsed is whether the reply was a login answer at all: it carried the
	// result field the portal's own script reads. The difference decides what a
	// failed login means. A reply without that field is a page this program cannot
	// read, so nothing is known about the attempt and the next check may well
	// find the portal answering again. A reply that carries result=0 and no
	// ret_code is the portal in its own format refusing this attempt, which
	// waiting will not change, so the caller leaves the entry alone and tries the
	// next one (see transient in internal/service).
	// Not part of the settings page's payload: it is the answer's shape, which the
	// service reads, and the page has no use for it.
	Parsed bool `json:"-"`
	// RetryAfter is what the login answer asked for before the next request, in
	// either form of the header, and 0 when it asked for nothing this program can
	// read. Kept off the page's payload like Parsed: the service reads it, and the
	// page has no use for it.
	RetryAfter time.Duration `json:"-"`
}

// retCodeText maps the ret_code values documented in the login page script
// (error.portal_login_err in a42.js).
var retCodeText = map[string]string{
	"0":  "login accepted",
	"1":  "wrong account or password",
	"2":  "this IP is already online",
	"3":  "portal busy, try again later",
	"4":  "unknown portal error",
	"5":  "REQ_CHALLENGE failed",
	"6":  "REQ_CHALLENGE timeout",
	"7":  "authentication failed",
	"8":  "authentication timeout",
	"9":  "logout failed",
	"10": "logout timeout",
	"11": "other error",
}

// RetCodeText is what the portal's own script calls this ret_code, and whether
// the code is one of the twelve it documents. The caller walks the login list
// on what an answer blames, and only two of the twelve blame the account, so an
// answer outside them has to be named and not read as either kind.
func RetCodeText(code string) (string, bool) {
	text, ok := retCodeText[code]
	return text, ok
}

// Client talks to the Dr.COM eportal through the endpoints its own pages use:
//
//	GET /                     embeds v4ip, the IP the portal sees
//	GET ?c=Portal&a=online_list   reachable from the LAN even when offline
//	GET ?c=Portal&a=login        the portal protocol, login_method=1
type Client struct {
	// ctx bounds every request this client makes. Cancelling it aborts one that
	// is in flight, so a caller that can be stopped can stop waiting for a portal
	// that answers slowly: the check loop hands over the context of its run and
	// cancels it when the loop is stopped. A client made by NewClient has none to
	// be cancelled, which is what the settings page's manual login wants.
	ctx    context.Context
	cfg    *config.Config
	follow *http.Client
	plain  *http.Client
}

var (
	reV4          = regexp.MustCompile(`(?i)v4ip\s*=\s*'([0-9]{1,3}(?:\.[0-9]{1,3}){3})'`)
	reV46         = regexp.MustCompile(`(?i)v46ip\s*=\s*'([0-9]{1,3}(?:\.[0-9]{1,3}){3})'`)
	reV6          = regexp.MustCompile(`(?i)v6ip\s*=\s*'([0-9a-fA-F:]{4,45})'`)
	reResult      = regexp.MustCompile(`(?i)"result"\s*:\s*"?([0-9a-zA-Z]+)"?`)
	reUserAccount = regexp.MustCompile(`"user_account"\s*:\s*"([^"]*)"`)
	reOnlineIP    = regexp.MustCompile(`"online_ip"\s*:\s*"([^"]*)"`)
	reOnlineMAC   = regexp.MustCompile(`"online_mac"\s*:\s*"([^"]*)"`)
	reOnlineTime  = regexp.MustCompile(`"online_time"\s*:\s*"([^"]*)"`)
	reOnlineV6    = regexp.MustCompile(`"online_ipv6_1"\s*:\s*"([^"]*)"`)
	reMsg         = regexp.MustCompile(`"msg"\s*:\s*"((?:[^"\\]|\\.)*)"`)
	reRetCode     = regexp.MustCompile(`"ret_code"\s*:\s*"?(\d+)"?`)
	// rePassword matches the password in every spelling a reply can echo it in:
	// the query string of the request, and the JSON a proxy repeats in an error
	// page. An escaped pair counts as part of the value, so a quote in it does not
	// cut the mask.
	rePassword = regexp.MustCompile(`(?i)(user_password["']?\s*[:=]\s*["']?)(?:[^"'&\s<>\\]|\\.)*`)
)

// NewClient builds a client whose requests are not bound to any context: they
// end when the portal answers or when the HTTP timeout of the configuration runs
// out, and no caller can abort one that is in flight. The check loop uses
// NewClientWithContext instead, so that stopping it ends a request that is in
// flight rather than waiting for the timeout; this signature stays for the
// callers that have no context to hand over, which are the one-shot logins the
// settings page makes while the reader waits.
func NewClient(cfg *config.Config) *Client {
	return NewClientWithContext(context.Background(), cfg)
}

// NewClientWithContext builds a client whose requests belong to ctx: cancelling
// ctx aborts a request that is in flight, and every request made afterwards
// fails at once. A nil ctx is the same as NewClient.
func NewClientWithContext(ctx context.Context, cfg *config.Config) *Client {
	if ctx == nil {
		ctx = context.Background()
	}
	timeout := time.Duration(cfg.HTTPTimeoutSeconds) * time.Second
	transport := portalTransport()
	c := &Client{
		ctx: ctx,
		cfg: cfg,
		follow: &http.Client{
			Timeout:   timeout,
			Transport: transport,
			// A page that sends the browser somewhere else is the shape an
			// interception has, and following it makes the client fetch a host the
			// configuration never named. The address read off whichever page
			// answers is then used for the login, so the fetch only moves between
			// the endpoints the configuration names and takes no more than a few
			// hops.
			CheckRedirect: checkHomeRedirect(cfg),
		},
		plain: &http.Client{
			Timeout:   timeout,
			Transport: transport,
			// Redirects are not followed so a captive portal interception is
			// visible as a 3xx instead of silently looking like success. On the
			// login that also keeps the password from being carried to the host a
			// redirect names.
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
	c.warnAboutTheTransport()
	return c
}

// WithContext is this client with its requests bound to ctx. The two
// http.Clients and the transport are shared, so a run that begins on the same
// configuration does not build a second transport and the warnings about the
// addresses are said once, and a nil ctx is the same as no context at all.
func (c *Client) WithContext(ctx context.Context) *Client {
	if ctx == nil {
		ctx = context.Background()
	}
	out := *c
	out.ctx = ctx
	return &out
}

// portalTransport is the transport every request goes through: the default one
// without its proxy. The login is a GET with the password in its URL, so an
// HTTP_PROXY in the environment would hand the credentials to whatever it names,
// and a campus portal is reached on the LAN rather than through one. There is no
// proxy setting in this program, so the environment is not consulted at all.
func portalTransport() *http.Transport {
	def, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return &http.Transport{}
	}
	out := def.Clone()
	out.Proxy = nil
	return out
}

// checkHomeRedirect is the redirect policy of the home page, and it takes no
// more than homeRedirectLimit hops. A hop is followed only when its endpoint is
// one the configuration names: the portal page or the eportal root, compared as
// scheme, host and port with the port dropped where the scheme already means it,
// and with the path left free because the eportal directory is served under the
// same endpoint. Both halves of that rule are load bearing. A host name alone
// lets whatever answered the configured address send the reader to any other
// service on that machine, and the v4ip on the page it lands on becomes the
// address the login is sent for. The page endpoint alone, on the other hand,
// breaks the deployment this program ships for: Dr.COM moves a browser from / to
// :801/eportal/, no address is read, and a session that has dropped is never
// logged in again. http.ErrUseLastResponse hands the redirect back to the
// caller, which reports it by its status, so a refused hop is visible rather
// than silent.
func checkHomeRedirect(cfg *config.Config) func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if len(via) == 0 {
			return nil
		}
		if len(via) >= homeRedirectLimit {
			logging.Log.Warn("portal page redirect stopped after %d hops at %s", len(via), req.URL.Redacted())
			return http.ErrUseLastResponse
		}
		if !namesEndpoint(cfg, req.URL) {
			logging.Log.Warn("portal page redirect from %s to %s was not followed: the page is only read from the portal and eportal endpoints the configuration names",
				via[0].URL.Redacted(), req.URL.Redacted())
			return http.ErrUseLastResponse
		}
		return nil
	}
}

// namesEndpoint is whether u is one of the two endpoints the configuration
// names, the portal page and the eportal root. Only the scheme, the host and the
// port are compared, so a redirect may move within the service it names (from /
// to /eportal/x.jsp) but not to another service, and the endpoints are read from
// the configuration on every hop so a change to them takes effect without a new
// client.
func namesEndpoint(cfg *config.Config, u *url.URL) bool {
	if cfg == nil || u == nil {
		return false
	}
	key := portalPageKey(u)
	for _, raw := range []string{cfg.PortalBaseURL, cfg.EportalURL} {
		named, err := url.Parse(strings.TrimSpace(raw))
		if err != nil || named.Host == "" {
			continue
		}
		if portalPageKey(named) == key {
			return true
		}
	}
	return false
}

// portalPageKey is the endpoint a portal page may be read from: the scheme, the
// host, and the port only when it is not the one the scheme already means. The
// rule is hostKey's in internal/update, copied instead of imported because
// internal/portal and internal/update are both leaves and neither may depend on
// the other. Dropping the port where the scheme already means it keeps
// http://10.9.1.3 and http://10.9.1.3:80 one endpoint, while http://10.9.1.3:8080
// and https://10.9.1.3 are each a different service on the same host.
func portalPageKey(u *url.URL) string {
	host := strings.ToLower(u.Hostname())
	if port := u.Port(); port != "" && !defaultPort(u.Scheme, port) {
		host += ":" + port
	}
	return strings.ToLower(u.Scheme) + "://" + host
}

// defaultPort is whether port is the one scheme already means, so a URL that
// spells it and one that leaves it out name the same endpoint.
func defaultPort(scheme, port string) bool {
	return (scheme == "https" && port == "443") || (scheme == "http" && port == "80")
}

// warnAboutTheTransport says once per client what the addresses it was given
// mean. None of it stops the program: the portal this was written for serves
// plain HTTP and refusing to run would leave the user offline. What the program
// can do is make the exposure visible in the log, where a user asking why their
// password leaked will look.
func (c *Client) warnAboutTheTransport() {
	portalHost := hostOf(c.cfg.PortalBaseURL)
	loginHost := hostOf(c.cfg.EportalURL)

	if loginHost != "" && !strings.EqualFold(loginHost, defaultPortalHost) {
		logging.Log.Warn("the login is configured for host %s and not the campus portal %s this program ships with: the credentials go to whoever answers that address",
			loginHost, defaultPortalHost)
	}
	if portalHost != "" && loginHost != "" && !strings.EqualFold(portalHost, loginHost) {
		logging.Log.Warn("the portal page is read from %s while the login is sent to %s: the two are different hosts, so the address the page reports cannot be checked against the one the credentials go to",
			portalHost, loginHost)
	}
	if !isTLS(c.cfg.EportalURL) {
		logging.Log.Warn("credentials are sent in clear text: %s is not https, so the account and the password travel the network readable, the password inside the URL query where every log along the path may keep it",
			c.cfg.EportalURL)
	}
	if names := proxyEnvironment(); len(names) > 0 {
		logging.Log.Warn("%s is set in the environment and is deliberately ignored: the portal is reached directly, so the credentials are never handed to a proxy",
			strings.Join(names, ", "))
	}
}

// hostOf is the host of a URL without its port, or empty when there is none.
func hostOf(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return u.Hostname()
}

func isTLS(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Scheme, "https")
}

// proxyEnvironment names the environment variables that would have routed the
// requests through a proxy, so the log says why they are not.
func proxyEnvironment() []string {
	var names []string
	for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
		if strings.TrimSpace(os.Getenv(key)) != "" {
			names = append(names, key)
		}
	}
	return names
}

// QueryStatus reads the client IP from the portal home page and then asks
// online_list whether that IP is authenticated. Only LAN hosts are contacted,
// so this still works after the session has been dropped.
func (c *Client) QueryStatus() Status {
	return c.QueryStatusFromPage(nil)
}

// QueryStatusFromPage is QueryStatus with the portal home page that the cheap
// pre-check of this round already read handed in, so that a round on the campus
// network asks the portal's page once instead of twice.
//
// prefetched is used only when it can stand in for the fetch QueryStatus would make
// for itself: the same address, the same round, the same User-Agent, and a 200 read
// to the end (see Page.reusable). Every other answer is fetched again, so a page
// read only in part, a redirect, an error page or no answer at all costs this round
// exactly the request it has always made and reports exactly what it always
// reported. A nil page is QueryStatus.
func (c *Client) QueryStatusFromPage(prefetched *Page) Status {
	var st Status

	home, err := c.homePageOf(prefetched)
	if err != nil {
		st.Message = fmt.Sprintf("portal unreachable at %s: %v", c.cfg.PortalBaseURL, err)
		return st
	}
	st.Reachable = true
	code, page := home.code, home.body
	st.RetryAfter = home.retryAfter
	// A reply that arrives with a status saying it is not the page is not read for
	// values: an error page can name a wlan_user_ip of its own choosing, and that
	// value would become the address the login is sent for. The body is still in the
	// warning, so the diagnosis a 5xx used to get is unchanged.
	if code != http.StatusOK && code != http.StatusNoContent {
		logging.Log.Warn("portal page %s returned http %d, that reply is probably not a real portal page (body %s)",
			c.cfg.PortalBaseURL, code, c.cut(page))
		page = ""
	}
	// The page is text from a host that has not proved anything, and whatever
	// address it names is sent back as this client's. An address that is not one
	// is dropped, so the value in play is always an address.
	st.ClientIP = addressOrEmpty(firstMatch(reV4, page), "the portal page")
	if st.ClientIP == "" {
		st.ClientIP = addressOrEmpty(firstMatch(reV46, page), "the portal page (v46ip)")
	}
	st.ClientIPv6 = addressOrEmpty(firstMatch(reV6, page), "the portal page (v6ip)")
	if st.ClientIP == "" {
		// Without it the login request cannot tell the portal which client to
		// authenticate, so a reconnect would be rejected.
		logging.Log.Warn("no v4ip found on the portal page, a login request would send an empty wlan_user_ip")
	}
	logging.Log.Debug("portal page parsed: http %d, clientIp=%q ipv6=%q", code, st.ClientIP, st.ClientIPv6)

	query := c.cfg.EportalURL + "?c=Portal&a=online_list" +
		"&user_account=drcom&user_password=123" +
		"&wlan_user_mac=000000000000" +
		"&wlan_user_ip=" + url.QueryEscape(st.ClientIP) +
		"&curr_user_ip=" + url.QueryEscape(st.ClientIP) +
		"&jsVersion=" + url.QueryEscape(c.cfg.JsVersion)
	online, err := c.get(c.plain, query)
	if err != nil {
		st.Message = "online_list request failed: " + err.Error()
		logging.Log.Warn("online_list request failed for client ip %q: %v", st.ClientIP, err)
		return st
	}
	code, body := online.code, online.body
	// The longest of the two, because both answers belong to this round and the
	// portal's own limit is whichever it last named: a page that says "wait two
	// minutes" is not overruled by an online_list that says nothing.
	st.RetryAfter = max(st.RetryAfter, online.retryAfter)
	if code != http.StatusOK && code != http.StatusNoContent {
		st.Message = fmt.Sprintf("online_list returned http %d", code)
		logging.Log.Warn("online_list for client ip %q returned http %d, leaving the session state unknown (body %s)",
			st.ClientIP, code, c.cut(body))
		return st
	}

	result := firstMatch(reResult, body)
	if result == "" {
		st.Message = "online_list reply had no result field"
		logging.Log.Warn("online_list for client ip %q had no result field, leaving the session state unknown (body %s)",
			st.ClientIP, c.cut(body))
		return st
	}
	st.Known = true
	st.Online = result == "1" || strings.EqualFold(result, "ok")
	// The address and the session details come out of the reply and are printed
	// elsewhere with %s, so each one is made printable here: a newline in a value
	// would forge a whole line of the log, and an escape sequence would drive the
	// terminal of whoever reads it.
	if ip := addressOrEmpty(firstMatch(reOnlineIP, body), "online_list"); ip != "" {
		st.ClientIP = ip
	}
	if v6 := addressOrEmpty(firstMatch(reOnlineV6, body), "online_list (online_ipv6_1)"); v6 != "" {
		st.ClientIPv6 = v6
	}
	st.Account = cleanField(firstMatch(reUserAccount, body))
	st.MAC = cleanField(firstMatch(reOnlineMAC, body))
	st.OnlineSince = cleanField(firstMatch(reOnlineTime, body))
	logging.Log.Debug("online_list parsed: result=%q online=%v account=%q mac=%q since=%q ipv6=%q",
		result, st.Online, st.Account, st.MAC, st.OnlineSince, st.ClientIPv6)
	if !st.Online && st.ClientIP == "" {
		// A login would carry an empty wlan_user_ip: the request could not say
		// which client to authenticate, and neither the reply nor the page it came
		// with named one. Left as unknown rather than submitted, which is also the
		// answer a page that is not the portal earns, and the state says so. This is
		// the policy of the automatic path: the check loop signs in only when the
		// state was read, so it never guesses an address. A person asking for one
		// attempt from the settings page is the exception, and says so at Login.
		st.Known = false
		st.Message = "no client address is known, a login would send an empty wlan_user_ip"
		logging.Log.Warn("online_list says the session is offline and no client address is known, so no login is attempted this round; the portal page did not name one either")
		return st
	}
	if st.Online {
		st.Message = "online"
	} else {
		st.Message = "not logged in"
		logging.Log.Debug("online_list raw body: %s", c.debugBody(body))
	}
	return st
}

// homePageOf is the portal home page: the one this round's pre-check read when it
// can stand in for the fetch, and a fetch of its own when it cannot.
//
// The reuse is logged with what was reused and the fallback with why, and neither
// line says anything a reader has not already been told: a round that reuses the
// page asks the portal one fewer question and answers the same way.
func (c *Client) homePageOf(prefetched *Page) (reply, error) {
	if prefetched.reusable() {
		logging.Log.Debug("portal page reused from this round's pre-check: http %d, %d bytes",
			prefetched.code, len(prefetched.body))
		return reply{code: prefetched.code, body: prefetched.body}, nil
	}
	if prefetched != nil && prefetched.Answered {
		logging.Log.Debug("the pre-check's answer does not stand in for the portal page (http %d, %d bytes, whole=%v), fetching it itself",
			prefetched.code, len(prefetched.body), prefetched.whole)
	}
	return c.get(c.follow, c.cfg.PortalBaseURL)
}

// Login submits the credentials of one attempt, mirroring what the login page
// does for login_method=1. It never logs out, so a failed attempt leaves the
// current session untouched.
func (c *Client) Login(st Status, attempt config.Attempt) LoginResult {
	var result LoginResult

	// The address is the one value of the login that comes out of a reply and
	// goes back out as written, so it is an address or nothing is sent: a reply
	// cannot put a string of its own choosing into the next request, and there is
	// no address to authenticate anyway.
	clientIP := validIP(st.ClientIP)
	if clientIP == "" && st.ClientIP != "" {
		result.Message = fmt.Sprintf("no login was sent: the portal reported the client address %q, which is not an IP address",
			cleanField(st.ClientIP))
		logging.Log.Warn("login skipped: %s", result.Message)
		return result
	}

	// The mac is the other value of the login that comes back out of a reply, so it
	// is a mac or it is not sent: escaping keeps a value from adding a parameter of
	// its own, and this keeps arbitrary text from being sent to the portal as the
	// address of the client. A reply that named no mac at all still gets the zero
	// one, which is the address the login page itself sends when it has none.
	mac := validMAC(st.MAC)
	if st.MAC != "" && mac == "" {
		logging.Log.Warn("the portal reported the mac %q, which is not a mac address, so the login is sent without wlan_user_mac",
			cleanField(st.MAC))
	}
	if mac == "" && st.MAC == "" {
		mac = "000000000000"
	}
	q := url.Values{}
	q.Set("c", "Portal")
	q.Set("a", "login")
	q.Set("callback", "dr"+strconv.Itoa(1000+rand.Intn(9000)))
	q.Set("login_method", "1")
	q.Set("user_account", c.cfg.Account(attempt.Username, attempt.ISP))
	q.Set("user_password", attempt.Password)
	q.Set("wlan_user_ip", clientIP)
	q.Set("wlan_user_ipv6", st.ClientIPv6)
	if mac != "" {
		q.Set("wlan_user_mac", mac)
	}
	q.Set("wlan_ac_ip", "")
	q.Set("wlan_ac_name", "")
	q.Set("jsVersion", c.cfg.JsVersion)
	q.Set("v", strconv.Itoa(500+rand.Intn(9500)))

	logging.Log.Debug("login params: login_method=1 user_account=%q wlan_user_ip=%q wlan_user_ipv6=%q wlan_user_mac=%q jsVersion=%q",
		c.cfg.Account(attempt.Username, attempt.ISP), clientIP, st.ClientIPv6, mac, c.cfg.JsVersion)
	if clientIP == "" {
		// The automatic path never gets here: an offline session with no client
		// address is left as an unknown state by QueryStatus, and the check loop
		// does not sign in on an unknown state. This branch is the manual one — the
		// settings page's "test this account", where the reader asked for one
		// attempt — and it is kept because the portal may fall back to the source
		// address of the request, which makes the attempt worth making. The two
		// layers are deliberately different: the loop refuses to guess, a person may
		// ask. It is said out loud, because a page that does not name the client is
		// also what a forged page looks like.
		logging.Log.Warn("login for %q carries an empty wlan_user_ip: no client address was found on the portal page, so the portal has to fall back to the source address of the request",
			c.cfg.Account(attempt.Username, attempt.ISP))
	}

	answer, err := c.get(c.plain, c.cfg.EportalURL+"?"+q.Encode(), attempt.Password)
	if err != nil {
		result.Message = "request failed: " + err.Error()
		logging.Log.Warn("login request failed: %v", err)
		return result
	}
	code, body := answer.code, answer.body
	// A login the portal answered with a limit carries the limit in the same
	// answer, so it is read before the status is judged: "portal busy, try again
	// later" with a Retry-After is the portal saying how much later.
	result.RetryAfter = answer.retryAfter
	// The reply is kept for the log and for the settings page, and a person reads
	// both: the login is a GET with user_password in its query, so a reply that
	// echoes the request would put the secret in front of them. Mask it where it
	// is made, both the parameter name and the password itself, since a portal
	// that fails an authentication quotes the value without naming it.
	result.Raw = c.cut(body, attempt.Password)

	// online_list is judged by its status and this was not, so a reply the portal
	// never made could be read as an accepted login: the portal answers http 200
	// for an accepted login and for a refused one, and nothing else.
	if code != http.StatusOK && code != http.StatusNoContent {
		result.Message = fmt.Sprintf("login returned http %d, which is not a login answer", code)
		logging.Log.Warn("login for %q returned http %d, not read as an answer (body %s)",
			c.cfg.Account(attempt.Username, attempt.ISP), code, result.Raw)
		return result
	}

	res := firstMatch(reResult, body)
	result.Parsed = res != ""
	result.Success = res == "1" || strings.EqualFold(res, "ok")
	result.RetCode = firstMatch(reRetCode, body)

	switch {
	case retCodeText[result.RetCode] != "":
		result.Message = retCodeText[result.RetCode]
	default:
		// The portal's own wording is echoed into the log and shown on the page
		// and the tooltip, so it goes through the same cut as the raw reply: a
		// portal that answers with a whole page must not put it all in either.
		if msg := unescapeJSON(firstMatch(reMsg, body)); msg != "" {
			result.Message = c.cut(msg, attempt.Password)
		} else {
			result.Message = fmt.Sprintf("result=%q, HTTP %d", res, code)
		}
	}
	logging.Log.Debug("login parsed: result=%q ret_code=%q success=%v message=%q body=%s",
		res, result.RetCode, result.Success, result.Message, result.Raw)
	return result
}

// defaultReachTimeout is how long the pre-check waits when it is handed no timeout,
// so that a caller which forgot one still gets a bound rather than waiting out the
// transport's own.
const defaultReachTimeout = 2 * time.Second

// precheckReadLimit is how much of an answer the pre-check reads when the round
// that follows is not going to read the page: enough to leave the connection
// usable for the request after it, and no more. Away from the campus network this
// is the whole cost of a round, so it stays what it was.
const precheckReadLimit = 512

// Page is the portal home page as the cheap pre-check left it: whether the address
// answered at all, why it did not when it did not, and the page itself when the
// pre-check read all of it for the round that follows.
//
// It is a value and not a reply that is still open: a pre-check holds nothing after
// it returns, so a round that ends early - a stopped loop, a machine that turns out
// to be away - leaves no connection behind to be collected later.
type Page struct {
	// Answered is whether the address answered at all. That is the question the
	// cheap pre-check has always asked, and any answer counts.
	Answered bool
	// Err is why it did not answer, for the line a reader is shown.
	Err error
	// code is the status the answer carried, body the page itself. Both are handed
	// on to the round only when the answer can stand in for the fetch: a reply this
	// pre-check read only part of, or one that is not the page, is fetched again.
	code int
	body string
	// whole says the read reached the end of the reply inside the byte limit, so
	// body is everything the portal sent and not a prefix of it.
	whole bool
}

// reusable reports whether this answer can stand in for the page QueryStatus would
// fetch for itself: the same address, asked in the same round with the same
// User-Agent, read to the end, and an answer that is the page.
//
// A 200 and no other answer: the page fetch follows redirects, so a 3xx here is the
// first hop of a page this pre-check deliberately did not go to, and reading the
// session off it would be reading a page nobody asked for. A reply that was not read
// whole is refused for the same kind of reason - a field past the cut looks exactly
// like a field that was never there, which is how a page with no client address
// turns into a login sent with an empty one.
func (p *Page) reusable() bool {
	return p != nil && p.whole && p.code == http.StatusOK
}

// Reachable asks the portal page for an answer within timeout, and reports
// whether one came back at all and, when none did, why not.
//
// It is the cheap pre-check the check loop makes before it spends a round on a
// machine that may not be on the campus network: one request, no body parsed, and
// a bound of its own rather than the httpTimeoutSeconds a round's requests use.
// Off the campus network nothing answers, so what this costs is the timeout and
// nothing else.
//
// Any answer counts, an error page included: the question is whether the address
// is there at all, and a portal that answers 502 is a portal that can be asked
// again. A redirect is one of those answers, so it is not followed - a hop would
// fetch a host the configuration never named, and the address it landed on would
// tell this function nothing it was not already told.
func (c *Client) Reachable(timeout time.Duration) (bool, error) {
	page := c.preflight(timeout, false)
	return page.Answered, page.Err
}

// ReachablePage is Reachable for a round that is going to read the session
// afterwards. The same one request, with the page read whole and handed back, so
// that the round it serves reads the session off it rather than asking the same
// address a second time in the same round.
//
// The page is read inside the pre-check's own budget and not the round's
// httpTimeoutSeconds. Waiting a round's timeout out here is what would make every
// wake-up away from the campus network cost it, and the budget is not a promise
// about the page: a page that is not all there when the budget is spent is a half
// page, Page.reusable says no to it, and the round fetches the page itself, which
// is what a round has always done. So the worst this can cost is the request this
// saves, and only against a portal whose page does not arrive inside the bound the
// pre-check already had to meet for the round to run at all.
func (c *Client) ReachablePage(timeout time.Duration) Page {
	return c.preflight(timeout, true)
}

// preflight is the one request the pre-check makes: the portal page, with the
// deadline the caller sets, no redirect followed, and either the page read whole
// for the round that is going to read the session (withPage) or only the part of it
// that leaves the connection usable.
func (c *Client) preflight(timeout time.Duration, withPage bool) Page {
	var page Page
	if timeout <= 0 {
		timeout = defaultReachTimeout
	}
	parent := c.ctx
	if parent == nil {
		parent = context.Background()
	}
	// The caller's timeout on top of the context of the run: stopping the loop
	// cancels the run, and a pre-check that is waiting out a portal must end with it
	// as every other request of that run does.
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.PortalBaseURL, nil)
	if err != nil {
		err = c.maskedError(err)
		logging.Log.Debug("portal pre-check: %s is not a request this program can make: %v", c.safeURL(c.cfg.PortalBaseURL), err)
		page.Err = err
		return page
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "*/*")
	if withPage {
		// The headers the page fetch sends, so that the reply kept for the round is
		// the reply the round would have been given: a portal is free to answer
		// differently for a request that asks in another language.
		req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	}

	// A client of its own, sharing the transport: the timeout is the argument and not
	// the configured one, and a redirect is an answer.
	probe := &http.Client{
		Timeout:   timeout,
		Transport: c.plain.Transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	start := time.Now()
	resp, err := probe.Do(req)
	if err != nil {
		err = c.maskedError(err)
		logging.Log.Debug("portal pre-check: %s did not answer within %s: %v",
			c.safeURL(c.cfg.PortalBaseURL), timeout, err)
		page.Err = err
		return page
	}
	defer resp.Body.Close()
	page.Answered = true
	page.code = resp.StatusCode

	if !withPage {
		// Read enough to leave the connection usable for the round that follows, and no
		// more: this is not a reading of the page.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, precheckReadLimit))
		logging.Log.Debug("portal pre-check: %s answered http %d in %d ms",
			c.safeURL(c.cfg.PortalBaseURL), resp.StatusCode, elapsedMS(start))
		return page
	}

	// The same limit the page fetch applies, and the byte past it that tells a whole
	// reply from a cut one: a page read only in part is not the page, and the round
	// fetches it again rather than reading its session off a prefix.
	//
	// The whole answer is read whatever its status, so that Page.reusable can refuse it
	// for being an answer and not the page: the round then fetches the page, which is the
	// request it has always made.
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, replyLimit+1))
	switch {
	case readErr != nil:
		logging.Log.Debug("portal pre-check: %s answered http %d in %d ms, page cut short (%v); fetching it itself this round",
			c.safeURL(c.cfg.PortalBaseURL), resp.StatusCode, elapsedMS(start), c.maskedError(readErr))
	case len(data) > replyLimit:
		logging.Log.Debug("portal pre-check: the page from %s is larger than the %d byte limit, so this round fetches it itself",
			c.safeURL(c.cfg.PortalBaseURL), replyLimit)
	default:
		page.body, page.whole = string(data), true
		logging.Log.Debug("portal pre-check: %s answered http %d in %d ms, page read whole (%d bytes) for this round",
			c.safeURL(c.cfg.PortalBaseURL), resp.StatusCode, elapsedMS(start), len(data))
	}
	return page
}

// ProbeInternet reports whether any probe host is reachable without being
// intercepted. It only feeds the status display; the login decision is based
// on the portal itself.
func (c *Client) ProbeInternet() bool {
	if len(c.cfg.ProbeURLs) == 0 {
		return true
	}
	for _, raw := range c.cfg.ProbeURLs {
		if u := strings.TrimSpace(raw); u != "" && c.probeOnce(u) {
			return true
		}
	}
	logging.Log.Debug("internet probe: no probe host answered without interception")
	return false
}

func (c *Client) probeOnce(u string) bool {
	// A probe host is not the portal, so its answer's Retry-After says nothing
	// about when the portal is willing to be asked again; it is dropped here.
	answer, err := c.get(c.plain, u)
	if err != nil {
		logging.Log.Debug("internet probe %s: unreachable (%v)", u, err)
		return false
	}
	code, body := answer.code, answer.body

	ok := false
	reason := ""
	switch {
	case code == http.StatusNoContent:
		ok, reason = true, "expected status"
	case code != http.StatusOK:
		reason = fmt.Sprintf("unexpected status %d", code)
	default:
		lower := strings.ToLower(u)
		switch {
		case strings.Contains(lower, "generate_204"):
			reason = "expected 204 but got 200, intercepted"
		case strings.Contains(lower, "connecttest.txt"):
			ok = strings.Contains(body, "Connect Test")
			reason = markerReason(ok)
		case strings.Contains(lower, "baidu.com"):
			ok = strings.Contains(strings.ToLower(body), "baidu")
			reason = markerReason(ok)
		default:
			ok = !looksLikePortal(body)
			if ok {
				reason = "no portal markers"
			} else {
				reason = "portal markers present"
			}
		}
	}
	logging.Log.Debug("internet probe %s: http %d (%s) -> reachable=%v", u, code, reason, ok)
	return ok
}

func markerReason(ok bool) string {
	if ok {
		return "marker found"
	}
	return "marker missing, intercepted"
}

func looksLikePortal(body string) bool {
	return strings.Contains(body, "Dr.COM") || strings.Contains(body, "eportal") ||
		strings.Contains(body, "DDDDD") || strings.Contains(body, "wlan_user_ip")
}

// retryAfterHeader is the header a server uses to say how long to wait before
// asking again (RFC 9110 §10.2.3, "Retry-After"). The portal sends it with a 503
// to say it is limiting this client, and until this was read the program treated
// "please wait two minutes" as "come back in a second".
const retryAfterHeader = "Retry-After"

// maxRetryAfter bounds what one header may ask for, and it bounds the arithmetic
// rather than the wait: a seconds form near 10^18 would overflow a time.Duration,
// and no portal means "come back in ten thousand years". What the check loop
// actually keeps is capped far lower, in internal/service.
const maxRetryAfter = 24 * 365 * time.Hour

// reply is one answer from the portal: the status it came with, the body that was
// read, and how long it asked this program to wait before asking again.
//
// retryAfter is 0 when the answer carried no Retry-After and when it carried one
// this program cannot read: a header is not the answer, so it is read where it is
// useful and never made a reason to refuse a reply.
type reply struct {
	code       int
	body       string
	retryAfter time.Duration
}

// parseRetryAfter reads one Retry-After value into how long to wait, and reports
// whether the value said anything this program can use.
//
// The header has two forms and both are accepted. A whole number of seconds needs
// nothing from the clock. An HTTP-date is when the server says it will be back, so
// it is measured against now, the clock this program keeps: a date that has
// already passed asks for no wait at all, which is what a portal whose clock is
// behind or whose reply was delayed looks like. The rest - a value that is neither
// form, an empty one, a date in a format http.ParseTime does not know - is not an
// error: it is a header the program cannot read, treated exactly as no header.
func parseRetryAfter(value string, now time.Time) (time.Duration, bool) {
	text := strings.TrimSpace(value)
	if text == "" {
		return 0, false
	}
	// The seconds form first: it is digits only, and no HTTP-date is. "0" is a
	// usable value that asks for no wait; a negative number is not a form the
	// header has, and it is taken as no wait rather than as a past date.
	if sec, err := strconv.ParseInt(text, 10, 64); err == nil {
		switch {
		case sec <= 0:
			return 0, true
		case sec > int64(maxRetryAfter/time.Second):
			return maxRetryAfter, true
		}
		return time.Duration(sec) * time.Second, true
	}
	when, err := http.ParseTime(text)
	if err != nil {
		return 0, false
	}
	wait := when.Sub(now)
	switch {
	case wait <= 0:
		return 0, true
	case wait > maxRetryAfter:
		return maxRetryAfter, true
	}
	return wait, true
}

// replyRetryAfter is how long the answer asked this program to wait, and says so
// in the log when the header was there. A header that cannot be read is named
// rather than dropped in silence: it is the portal's own limit, and a reader
// asking why the program kept asking would otherwise have nothing to look at.
func (c *Client) replyRetryAfter(h http.Header, rawURL string, secrets ...string) time.Duration {
	value := ""
	if h != nil {
		value = h.Get(retryAfterHeader)
	}
	wait, ok := parseRetryAfter(value, time.Now())
	switch {
	case ok && wait > 0:
		logging.Log.Debug("http get %s: the portal asked for %s before the next request",
			c.safeURL(rawURL, secrets...), wait)
	case !ok && strings.TrimSpace(value) != "":
		logging.Log.Debug("http get %s: the Retry-After %q is not a wait this program can read, taken as none",
			c.safeURL(rawURL, secrets...), c.cut(value))
	}
	return wait
}

func (c *Client) get(client *http.Client, rawURL string, secrets ...string) (reply, error) {
	var out reply
	ctx := c.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		// An address that cannot be parsed comes back in the error, and a login
		// address holds the password, so this failure is masked like the three
		// below - the one that used to be returned as it was made, which put the
		// password in LoginResult.Message and from there on the settings page.
		err = c.maskedError(err, secrets...)
		logging.Log.Debug("http get %s: bad request: %v", c.safeURL(rawURL, secrets...), err)
		return out, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		err = c.maskedError(err, secrets...)
		logging.Log.Debug("http get %s failed after %d ms: %v", c.safeURL(rawURL, secrets...), elapsedMS(start), err)
		return out, err
	}
	defer resp.Body.Close()
	out.code = resp.StatusCode
	out.retryAfter = c.replyRetryAfter(resp.Header, rawURL, secrets...)

	// One byte past the limit tells the two cases apart: a reply of exactly the
	// limit was read whole, and a longer one was cut. The limit is applied to
	// what arrives, so a compressed reply that unpacks to more than this is cut
	// in the same place and never held in memory.
	data, err := io.ReadAll(io.LimitReader(resp.Body, replyLimit+1))
	if err != nil {
		logging.Log.Debug("http get %s: http %d but reading body failed: %v",
			c.safeURL(rawURL, secrets...), resp.StatusCode, c.maskedError(err, secrets...))
		return out, err
	}
	if len(data) > replyLimit {
		logging.Log.Warn("the reply from %s is larger than the %d byte limit and was not read in full; the request is treated as failed rather than parsed from what was cut",
			c.safeURL(rawURL, secrets...), replyLimit)
		return out, fmt.Errorf("%w of %d bytes", errReplyTooLarge, replyLimit)
	}
	logging.Log.Debug("http get %s -> http %d, %d bytes in %d ms",
		c.safeURL(rawURL, secrets...), resp.StatusCode, len(data), elapsedMS(start))
	out.body = string(data)
	return out, nil
}

// maskedError is err with the password taken out of the address it names. A
// url.Error repeats the address the request was made with, and the login puts
// the password in that address, so the error text is the third place the
// password can come back: the reply, the request line, and this one. Masking it
// where the request is made covers every line that prints it, the settings page
// and the notification.
func (c *Client) maskedError(err error, secrets ...string) error {
	var uerr *url.Error
	if !errors.As(err, &uerr) {
		return err
	}
	masked := c.maskSecrets(uerr.URL, secrets...)
	if masked == uerr.URL {
		return err
	}
	// A copy, so the caller's error is left as it was made and the chain the
	// request built is kept for anything that looks inside it.
	out := *uerr
	out.URL = masked
	return &out
}

// safeURL removes the password from a request URL before it is logged: the one the
// configured accounts carry, and the one the address itself carries.
//
// The second is not the same secret as the first and maskSecrets does not know it: a
// portal URL may be written with credentials in it (http://user:secret@host/), which
// net/http redacts in its own error text and which every log line that printed the
// address as configured put back in clear.
func (c *Client) safeURL(rawURL string, secrets ...string) string {
	return c.maskSecrets(redactUserinfo(rawURL), secrets...)
}

// redactUserinfo hides the password an address carries, leaving the address
// readable. A string that is not an address is returned unchanged.
func redactUserinfo(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User == nil {
		return raw
	}
	return u.Redacted()
}

// MaskSecrets removes the password from a string before it is logged, since a
// caller may print the portal's own reply. Masking by parameter name covers
// every account in the login list; user_account is left readable.
func MaskSecrets(s string) string {
	return rePassword.ReplaceAllString(s, "${1}***")
}

// maskSecrets masks a reply or a URL twice over: by parameter name, and by the
// value of every password this client knows. A portal that fails an
// authentication quotes what it was given without necessarily naming
// user_password, and that quote reaches the log and the settings page.
func (c *Client) maskSecrets(s string, extra ...string) string {
	return maskValues(MaskSecrets(s), c.passwordValues(extra...))
}

// passwordValues is every password this client could have to hide: the ones the
// configuration holds, and the one the attempt being submitted carries.
func (c *Client) passwordValues(extra ...string) []string {
	var out []string
	if c.cfg != nil {
		for _, a := range c.cfg.Accounts {
			out = append(out, a.Password)
		}
	}
	return append(out, extra...)
}

// maskValues replaces every value in s, in each spelling it can appear in: the
// one it is configured with, and the ones a query string, a path segment, a
// %20-encoded URL or an HTML page would write it as. Values too short to be a
// password are left alone, see minMaskedSecretLen.
func maskValues(s string, values []string) string {
	for _, v := range maskSpellings(values) {
		s = strings.ReplaceAll(s, v, "***")
	}
	return s
}

// maskSpellings is every spelling of every value, longest first and without
// repeats. The order is what makes the mask sound: a short spelling replaced
// first eats the prefix of a longer one that begins with it, the longer one then
// matches nowhere, and the rest of it stays in the text. Two configured
// passwords where one begins with the other are the ordinary case ("p@ss" and
// "p@ss2026"), so the longer spelling has to be taken out first.
func maskSpellings(values []string) []string {
	seen := make(map[string]struct{}, 2*len(values))
	out := make([]string, 0, 2*len(values))
	for _, v := range values {
		// The length the policy names is the value's, not the spelling's: a two
		// character password is left alone, escaped or not.
		if len(v) < minMaskedSecretLen {
			continue
		}
		for _, spelling := range spellings(v) {
			if _, ok := seen[spelling]; ok {
				continue
			}
			seen[spelling] = struct{}{}
			out = append(out, spelling)
		}
	}
	slices.SortStableFunc(out, func(a, b string) int { return len(b) - len(a) })
	return out
}

// spellings is a value as it is configured plus the forms the surroundings of a
// log line write it in. A portal that quotes the credentials back may put them
// through a query string, a path segment or an HTML page first, and each of
// those changes the text so that the plain value no longer matches.
func spellings(v string) []string {
	out := []string{v}
	if escaped := url.QueryEscape(v); escaped != v {
		out = append(out, escaped)
		// QueryEscape writes a space as "+"; %20 is the same value spelled the
		// other way, and a page quoting a URL usually keeps the %20.
		if strings.Contains(escaped, "+") {
			out = append(out, strings.ReplaceAll(escaped, "+", "%20"))
		}
	}
	// A path segment escapes differently from a query: "/" and "&" stay as they
	// are, a space becomes %20.
	if escaped := url.PathEscape(v); escaped != v {
		out = append(out, escaped)
	}
	// An HTML page writes the characters that would end an attribute or start a
	// tag as entities. The double quote has a named and a numeric spelling and
	// both are in use, so a value carrying one is masked in both.
	if escaped := htmlEscaped(v, false); escaped != v {
		out = append(out, escaped)
	}
	if escaped := htmlEscaped(v, true); escaped != v {
		out = append(out, escaped)
	}
	return out
}

// htmlEscaped writes v the way an HTML page writes it. numericQuote picks the
// numeric spelling of the double quote, the other one being &quot;.
func htmlEscaped(v string, numericQuote bool) string {
	var b strings.Builder
	b.Grow(len(v))
	for _, r := range v {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			if numericQuote {
				b.WriteString("&#34;")
			} else {
				b.WriteString("&quot;")
			}
		case '\'':
			b.WriteString("&#39;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// debugBody is the text of the online_list debug line, or "" when DEBUG lines are
// off. The mask walks the whole reply once per spelling of every password, which
// at the read limit is four megabytes and a dozen passes, and Debug drops the
// line when verbose mode is off: the text is only built for a line that will be
// written.
func (c *Client) debugBody(body string) string {
	if !logging.Log.Verbose() {
		return ""
	}
	return c.cut(body)
}

// cut is Truncate for a string that came out of the portal, so the passwords of
// the whole login list are taken out of it and not only the one the parameters
// name.
func (c *Client) cut(s string, extra ...string) string {
	return Truncate(c.maskSecrets(s, extra...))
}

func elapsedMS(start time.Time) int64 {
	return time.Since(start).Milliseconds()
}

func firstMatch(re *regexp.Regexp, s string) string {
	if s == "" {
		return ""
	}
	if m := re.FindStringSubmatch(s); len(m) >= 2 {
		return m[1]
	}
	return ""
}

// unescapeJSON resolves the \uXXXX escapes the portal uses for Chinese text.
func unescapeJSON(s string) string {
	if s == "" {
		return ""
	}
	if v, err := strconv.Unquote(`"` + s + `"`); err == nil {
		return v
	}
	return s
}

// addressOrEmpty is the address in raw, or empty when the value is not an
// address at all. The value is read with a regular expression that allows any
// byte but a quote, and it is used for the requests the program makes next, so
// what is not an address is named in the log and dropped.
func addressOrEmpty(raw, source string) string {
	if raw == "" {
		return ""
	}
	if ip := validIP(raw); ip != "" {
		return ip
	}
	logging.Log.Warn("%s reported the client address %q, which is not an IP address, so it is ignored", source, cleanField(raw))
	return ""
}

// validMAC is s when it is a mac address and empty otherwise. The portal writes
// one as twelve hex digits: online_mac in an online_list reply and wlan_user_mac
// in a request are both that form (see the reply fixtures in the tests, and the
// twelve zero digits the login page sends when it has no mac). The six-group form
// a system tool prints, with a colon or a hyphen between every group, names the
// same address and is accepted as it stands. Anything else names no client and is
// not sent.
func validMAC(s string) string {
	s = strings.TrimSpace(s)
	if len(s) == 12 && allHex(s) {
		return s
	}
	if len(s) != 17 {
		return ""
	}
	separator := s[2]
	if separator != ':' && separator != '-' {
		return ""
	}
	for group := 0; group < 6; group++ {
		at := group * 3
		if !allHex(s[at : at+2]) {
			return ""
		}
		if group < 5 && s[at+2] != separator {
			return ""
		}
	}
	return s
}

// allHex is whether every byte of s is a hex digit.
func allHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F') {
			return false
		}
	}
	return true
}

// validIP is s when it is an address and empty otherwise. See addressOrEmpty.
func validIP(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || net.ParseIP(s) == nil {
		return ""
	}
	return s
}

// cleanField makes a value that came out of a portal reply safe to interpolate
// with %s into a log line or into the interface: a newline in it would forge a
// whole log line, and an escape sequence would drive the terminal of whoever
// runs tail -f. The reply fields are read with a regular expression that allows
// any byte but a quote, so this is where they are filtered.
func cleanField(s string) string {
	if s == "" {
		return ""
	}
	out := strings.Map(func(r rune) rune {
		switch {
		case r < 0x20, r == 0x7f, 0x80 <= r && r <= 0x9f:
			return -1
		}
		return r
	}, s)
	return cutToLimit(strings.TrimSpace(out), truncateLimit)
}

// truncateLimit is how much of a portal reply is kept. It is a byte count, so a
// line of Chinese text is cut shorter than a line of Latin text.
const truncateLimit = 300

// Truncate collapses whitespace, removes the password, and cuts s to a length a
// log line can carry. The mask belongs here and not at each call site: the login
// is a GET with user_password in its query, so a reply that echoes it puts the
// secret wherever that reply is printed, the settings page included.
func Truncate(s string) string {
	s = MaskSecrets(strings.Join(strings.Fields(s), " "))
	return cutToLimit(s, truncateLimit)
}

// cutToLimit cuts s to at most limit bytes. The cut is moved back to a character
// boundary: cutting a multi-byte character in half would write a broken sequence
// into the log, and log lines are read as text by whatever tail tool the user
// has.
func cutToLimit(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "..."
}
