package app

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"sdautologin/internal/config"
	"sdautologin/internal/logging"
)

// The portal this program was written for is reached over plain http, with the password
// in the query, and both are its protocol. What this answers, once at the start of a run,
// is whether the address a reader would switch answers https - the reader decides, in the
// settings, after checking the portal takes the sign-in over https. The question follows
// the exposure: the account and password travel eportalUrl, so while that is http it is
// asked there whatever portalBaseUrl says, and the page only when the login is already
// https. A hint, not a switch: nothing writes the configuration, and every failure is
// silence rather than a log line.

// httpsHintTimeout bounds the whole question: the connection, the TLS handshake and
// the answer. It is deliberately short. A portal that has not answered in this long
// will not have answered to a reader either - and this program is not waiting for
// the answer, so the only thing a longer wait buys is a socket left open behind a
// reader who has moved on.
const httpsHintTimeout = 2 * time.Second

// httpsHintTrust is the set of authorities an answer is judged against: nil, the
// store this machine trusts, which is what a run uses. A test puts the certificate
// of the server it made here, so that the real verification can be watched in both
// directions - an answer signed by that authority is an https portal, an answer
// signed by an unknown one is not - without installing anything on the machine and
// without a second code path that skips the check.
var httpsHintTrust *x509.CertPool

// httpsFinding is what the line is written from: the address that answered, the
// settings that are still http, and whether the login is one of them.
//
// It is one value and not three functions because the three are one decision -
// which address this run is told to change - and a sentence assembled from separate
// readings of the same configuration is how an advice and its trigger come apart.
// The setting the target was read from is always named in stillHTTP, which is the
// property the test below holds: what the line advises changing is what was asked.
type httpsFinding struct {
	// target is the https address the question was asked at, named in the line.
	target string
	// stillHTTP names the addresses the configuration still sends over plain http,
	// in the order a reader would change them: the portal page, then the login.
	stillHTTP string
	// credentials is whether the login is still http, which decides what the line is
	// about: the password on the wire, or the page the login is read from.
	credentials bool
}

// hintAboutHTTPS asks whether the address this configuration would want over https
// answers https, and says so once when it does.
func hintAboutHTTPS(cfg *config.Config) {
	finding, ok := httpsFindingFor(cfg)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), httpsHintTimeout)
	defer cancel()
	if err := probeHTTPS(ctx, finding.target); err != nil {
		// Silent on purpose, and silent about why: an address that is not there, a
		// network that does not route to it and a certificate this machine does not
		// trust all read the same way from here - this address was not shown to
		// answer https, so there is nothing to recommend and nothing the reader could
		// do about it. A line about the failure would be a line about a question
		// nobody asked and a portal that may be perfectly fine over http.
		return
	}
	logging.Log.Warn("%s", finding.sentence())
}

// httpsFindingFor reads the configuration and answers what the line would say, or
// false when there is no question worth asking: both addresses already on https, or
// neither readable as the plain http address it would have to be to be switched.
func httpsFindingFor(cfg *config.Config) (httpsFinding, bool) {
	login, loginHTTP := httpAddress(cfg.EportalURL)
	page, pageHTTP := httpAddress(cfg.PortalBaseURL)
	if !loginHTTP && !pageHTTP {
		return httpsFinding{}, false
	}
	// The address the question is about: the login while it is http, because that is
	// where the account and the password go; the page when the login is already
	// https and the page is all that is left.
	address := login
	if !loginHTTP {
		address = page
	}
	names := make([]string, 0, 2)
	if pageHTTP {
		names = append(names, "portalBaseUrl")
	}
	if loginHTTP {
		names = append(names, "eportalUrl")
	}
	return httpsFinding{
		target:      httpsAddress(address),
		stillHTTP:   strings.Join(names, " and "),
		credentials: loginHTTP,
	}, true
}

// httpsAddress is the https address of one configured URL: that URL's own host and
// port, at the root, and nothing taken from the other address in the configuration.
//
// The address and the port come from the same URL because the answer and the
// recommendation have to be one thing. Port 801 is kept for exactly that reason: it
// is the eportal's own port and not one http means as its default, so https on 443
// answering says nothing about the address the password is sent to, and a line
// recommending https would be recommending an address nobody asked about. A port of
// 80 is dropped, because that one is the port http already means and https is
// weighed against its own default: http://h:80/ and http://h/ are one endpoint, and
// the https endpoint they are compared with is https://h/.
//
// The path is the root, not the portal page and not the login page: the question is
// whether that host and port speak TLS with a certificate this machine trusts, and
// asking for either page would send a request that looks like the beginning of a
// sign-in. Nothing here is signed in, and this request carries no account, no
// password and no part of the configuration's addresses.
func httpsAddress(u *url.URL) string {
	host, port := u.Hostname(), httpsPort(u)
	switch {
	case port != "":
		return "https://" + net.JoinHostPort(host, port) + "/"
	case strings.Contains(host, ":"):
		// An IPv6 literal with no port of its own: JoinHostPort would add an empty
		// port, so the brackets are put on here.
		return "https://[" + host + "]/"
	}
	return "https://" + host + "/"
}

// sentence is the line itself. There are two of them, because the two
// configurations that reach this point have two different things to say: while the
// login is http, the account and the password are on the wire; once it is https,
// the page is all that is left and the password is already safe. One sentence
// written for either case would be a false claim about the other, and a line about a
// password that is already safe is a line readers learn to skip.
func (f httpsFinding) sentence() string {
	if f.credentials {
		return fmt.Sprintf("the portal host also answers https: %s answered with a certificate this machine trusts, so the login can be https on the same host and port; still http: %s. The account and the password travel the network readable until the login is https, so change the scheme only after confirming that the login completes over https, and change nothing if the portal refuses it",
			f.target, f.stillHTTP)
	}
	return fmt.Sprintf("the portal host also answers https: %s answered with a certificate this machine trusts, so the portal page can be https on the same host and port; still http: %s. The login is already https, so the page is what this is about and the password is not on the wire; change the scheme only after confirming that the portal answers https there, and change nothing if it refuses it",
		f.target, f.stillHTTP)
}

// httpAddress reads one configured address as a URL that is reached over plain
// http, and answers false for anything else. https is what the hint would be
// recommending, so there is nothing to ask about an address that is already there;
// and an address with no scheme, another scheme, no host, or a port that is not a
// number names no endpoint this program could ask at all.
func httpAddress(raw string) (*url.URL, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.EqualFold(u.Scheme, "http") || u.Hostname() == "" {
		return nil, false
	}
	return u, true
}

// httpsPort is the port of u worth asking about over https, or empty for none: a
// spelled out 80 is the port http already means, so what it names is the scheme's
// default and not a second service.
func httpsPort(u *url.URL) string {
	if port := u.Port(); port != "" && port != "80" {
		return port
	}
	return ""
}

// probeHTTPS asks whether target answers https with a certificate this machine
// trusts, and answers nil only when it does.
func probeHTTPS(ctx context.Context, target string) error {
	client := &http.Client{
		// The certificate is checked, and that is the whole point of asking: a portal
		// whose certificate nobody trusts is not one a reader can be told to sign in
		// to over https - their browser would refuse it too, so "it answered, switch"
		// would be advice that does not work and a claim that https is available when
		// what answered was an unverified stranger. Verification is never turned off
		// here; a self signed portal therefore reads as no answer, which is the same
		// silence as no portal.
		//
		// No proxy either: the environment's proxy answers for addresses it reached
		// itself, which would turn "this host speaks https" into "something does".
		// The portal client ignores the environment for the same reason.
		Transport: &http.Transport{
			Proxy: nil,
			TLSClientConfig: &tls.Config{
				RootCAs: httpsHintTrust,
			},
			DisableKeepAlives: true,
		},
		// An answer that redirects is an answer as well - the TLS handshake it
		// arrived over is the fact being asked about - and following it would put a
		// second host in this question, which is exactly what must not happen: the
		// line is about one address, and the answer has to be that address's.
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	defer client.CloseIdleConnections()

	req, err := http.NewRequestWithContext(ctx, http.MethodHead, target, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	// The status is not the question: a 404 or a 403 from a login page is a server
	// on the far end of a verified connection, which is the whole of the claim. The
	// body is not read - HEAD is asked for so that the portal does not send one.
	return resp.Body.Close()
}
