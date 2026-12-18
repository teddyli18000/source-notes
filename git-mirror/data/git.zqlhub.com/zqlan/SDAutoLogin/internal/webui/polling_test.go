package webui

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"sdautologin/internal/i18n"
)

// The four debts of the status poll, as the script sees them: a request with no
// deadline, the poll that kept asking while nobody looked, the token left in the
// address bar, and one wording for two failures that are not the same one.
//
// There is no JavaScript engine in this build and none is vendored for the tests,
// so what is pinned here is the script's own source, the way assets_test.go holds
// the rest of the page. Each assertion names the line a debt lives on: taking that
// line away turns the test red, which is the only claim a source-level test can
// make and the one these four need.

// pollDeadline reads the number api() gives up at.
var pollDeadline = regexp.MustCompile(`const API_TIMEOUT_MS = (\d+);`)

// TestTheStatusRequestHasADeadlineAndOnlyOneIsInTheAir is the first debt: the poll
// asked every five seconds and nothing had a deadline, so a program that stopped
// answering without closing its socket collected one more request in the air every
// five seconds, for as long as the tab stayed open.
func TestTheStatusRequestHasADeadlineAndOnlyOneIsInTheAir(t *testing.T) {
	script := pageScriptFile(t)

	// The deadline, and the answer it is told apart by.
	send := oneLine(scriptFunction(t, script, "api"))
	for _, want := range []string{
		"const gate = new AbortController()",
		"opts.signal = gate.signal",
		"const wait = opts.timeoutMs || API_TIMEOUT_MS",
		"const deadline = setTimeout(() => gate.abort(), wait)",
		"clearTimeout(deadline)",
		"aborted: timedOut(err, gate)",
	} {
		if !strings.Contains(send, want) {
			t.Errorf("api() no longer carries %q, so a request that never answers is still waited for:\n%s", want, send)
		}
	}
	// The rejection has to keep saying the request never reached the program: every
	// caller of api() reads unreachable, and a timeout that stopped saying it would
	// take the page's whole failure path with it.
	if !strings.Contains(send, "unreachable: true") {
		t.Errorf("a request given up on at its deadline is no longer reported as one that did not arrive:\n%s", send)
	}
	// It is given up on, not guessed at: the flag is read off the controller, and the
	// rejection's own name is the second reading of the same fact.
	reads := oneLine(scriptFunction(t, script, "timedOut"))
	if !strings.Contains(reads, "gate.signal.aborted") || !strings.Contains(reads, "AbortError") {
		t.Errorf("timedOut does not read the aborted request, so a network failure and a slow program say the same thing:\n%s", reads)
	}

	// The deadline is one tier above the poll's own five seconds: a slow answer is
	// still an answer, and only a hung one is given up on.
	m := pollDeadline.FindStringSubmatch(script)
	if m == nil {
		t.Fatal("app.js has no API_TIMEOUT_MS, so the deadline is a number nobody named")
	}
	deadline, err := strconv.Atoi(m[1])
	if err != nil {
		t.Fatal(err)
	}
	if deadline <= 5000 {
		t.Errorf("the deadline is %dms, which is not longer than the poll's own 5000ms interval: a slow answer would be read as a hung program", deadline)
	}

	// A caller whose answer is known to take longer keeps it. The program waits its
	// configured request timeout on each of the portal's requests and promises its
	// reply inside that sum, so a page that gave up at ten seconds would drop a login
	// the program did make, and tell the reader to try it again.
	portal := oneLine(scriptFunction(t, script, "portalDeadlineMs"))
	for _, want := range []string{"httpTimeoutSeconds", "PORTAL_REQUESTS_PER_REPLY", "Math.max(API_TIMEOUT_MS"} {
		if !strings.Contains(portal, want) {
			t.Errorf("portalDeadlineMs does not carry %q, so the long answer is not given the time the program promises it:\n%s", want, portal)
		}
	}
	for _, call := range []string{"testEntry", "switchTo"} {
		body := oneLine(scriptFunction(t, script, call))
		if !strings.Contains(body, "timeoutMs: portalDeadlineMs()") {
			t.Errorf("%s asks for an answer with no deadline of its own, so a slow portal is cut off at the poll's ten seconds:\n%s", call, body)
		}
	}

	// And one request at a time: the tick that arrives while the last answer is still
	// in the air is dropped rather than queued behind it.
	poll := oneLine(scriptFunction(t, script, "refreshStatus"))
	guard := strings.Index(poll, "if (refreshing) return;")
	call := strings.Index(poll, `await api("/api/status")`)
	if guard < 0 {
		t.Errorf("refreshStatus does not check whether a request is already in the air:\n%s", poll)
	} else if call < 0 {
		t.Errorf("refreshStatus no longer asks for the status, so this test cannot read the order:\n%s", poll)
	} else if guard > call {
		t.Errorf("the single-flight guard is read after the request it is meant to hold back:\n%s", poll)
	}
	if raised, cleared := strings.Index(poll, "refreshing = true"), strings.Index(poll, "refreshing = false"); raised < 0 || cleared < 0 || raised > cleared {
		t.Errorf("refreshing is not raised around the request and lowered after it, so the next tick is held back forever or never:\n%s", poll)
	}
}

// TestTheStatusPollIsPausedWhileTheTabIsHidden is the second debt: visibilitychange
// appeared nowhere in the script, so a tab left open behind another one asked for
// the status every five seconds for as long as the machine was up.
func TestTheStatusPollIsPausedWhileTheTabIsHidden(t *testing.T) {
	script := pageScriptFile(t)

	watch := oneLine(scriptFunction(t, script, "watchVisibility"))
	for _, want := range []string{
		`document.addEventListener("visibilitychange"`,
		"if (document.hidden)",
		"stopPoll()",
		"startPoll()",
		"refreshStatus()",
	} {
		if !strings.Contains(watch, want) {
			t.Errorf("watchVisibility no longer carries %q, so the poll runs while nobody is looking at it:\n%s", want, watch)
		}
	}
	if strings.Contains(watch, "replaceChildren") {
		t.Errorf("the tab being hidden redraws the page:\n%s", watch)
	}

	// The exit wins: a page replaced by "the program has quit" has nothing left to
	// ask about, so a tab that comes back after it starts nothing.
	gone := strings.Index(watch, "if (pageGone) return;")
	hidden := strings.Index(watch, "if (document.hidden)")
	if gone < 0 {
		t.Errorf("watchVisibility does not read whether the page has been replaced by the quit:\n%s", watch)
	} else if hidden < 0 || gone > hidden {
		t.Errorf("the quit is read after the tab's own state, so a page that has quit starts the poll again:\n%s", watch)
	}

	// Coming back takes one reading at once and arms the interval from there: the
	// present is what a reader coming back wants, not what they left.
	arm := strings.Index(watch, "startPoll()")
	now := strings.LastIndex(watch, "refreshStatus()")
	if arm < 0 || now < 0 || arm > now {
		t.Errorf("coming back does not take a reading before the interval is armed again:\n%s", watch)
	}

	// The pause and the resume are the two functions that hold the one interval, and
	// the interval itself is made in one place, so no caller can leave a second one
	// running with no handle to stop it.
	if armBody := oneLine(scriptFunction(t, script, "startPoll")); !strings.Contains(armBody, "pollTimer = setInterval(refreshStatus, 5000)") {
		t.Errorf("startPoll does not arm the poll:\n%s", armBody)
	}
	if stopBody := oneLine(scriptFunction(t, script, "stopPoll")); !strings.Contains(stopBody, "clearInterval(pollTimer)") {
		t.Errorf("stopPoll does not stop the poll:\n%s", stopBody)
	}
	if boot := oneLine(scriptFunction(t, script, "boot")); !strings.Contains(boot, "watchVisibility()") {
		t.Errorf("boot never watches the tab, so nothing pauses the poll:\n%s", boot)
	}
}

// TestTheAddressLosesItsTokenOnceThePageHasIt is the third debt: the token stayed in
// the address bar after the server had exchanged it for the session cookie, so it
// stayed in the browser's history as well.
func TestTheAddressLosesItsTokenOnceThePageHasIt(t *testing.T) {
	script := pageScriptFile(t)

	clean := oneLine(scriptFunction(t, script, "dropTokenFromAddress"))
	rewrite := strings.Index(clean, `history.replaceState(null, "", location.pathname)`)
	if rewrite < 0 {
		t.Fatalf("the address is never rewritten, so the token stays in the history:\n%s", clean)
	}
	// Only when there is one to take out: the address this page is opened with by
	// hand carries nothing, and a rewrite there would leave a history of its own.
	check := strings.Index(clean, `location.search.indexOf("token=") < 0`)
	if check < 0 {
		t.Errorf("the address is rewritten without asking whether it carries a token:\n%s", clean)
	} else if check > rewrite {
		t.Errorf("the address is rewritten before it is known to carry a token:\n%s", clean)
	}
	// In place, not as a new entry: the back button has nothing extra to return to.
	for _, navigate := range []string{"pushState", "location.assign", "location.replace("} {
		if strings.Contains(clean, navigate) {
			t.Errorf("the token is taken out of the address by navigating (%s) rather than in place:\n%s", navigate, clean)
		}
	}

	// And it is called: before the first request, so the token is out of the history
	// even when the bootstrap is refused.
	boot := oneLine(scriptFunction(t, script, "boot"))
	call := strings.Index(boot, "dropTokenFromAddress()")
	first := strings.Index(boot, `api("/api/bootstrap")`)
	if call < 0 {
		t.Errorf("nothing takes the token out of the address:\n%s", boot)
	} else if first >= 0 && call > first {
		t.Errorf("the address is cleaned after the page has already asked the program for everything:\n%s", boot)
	}
}

// TestATimeoutIsNotAPageWhoseSessionIsGone is the fourth debt: a program that was
// slow to answer and a program that had quit arrived as the same status 0 with the
// same unreachable flag, so the page told the reader to go back to the tray for
// both - and the tray is the wrong errand for a program that is still running.
func TestATimeoutIsNotAPageWhoseSessionIsGone(t *testing.T) {
	zh, en, ok := i18n.Both("msg.timeout")
	if !ok {
		t.Fatal("the string table holds no msg.timeout, so the timed-out reading has no wording of its own")
	}
	if strings.TrimSpace(zh) == "" || strings.TrimSpace(en) == "" {
		t.Errorf("msg.timeout is not written in both languages: zh=%q en=%q", zh, en)
	}
	if zh == en {
		t.Errorf("both languages say %q, so a Chinese page reads the English line", zh)
	}
	// And it is not the wording of the other failure: a reader who is told the page is
	// no longer valid goes to the tray, which is what this debt is about.
	if stale, _, _ := i18n.Both("msg.stale"); zh == stale || en == stale {
		t.Errorf("msg.timeout says the same thing as msg.stale: %q", en)
	}

	script := pageScriptFile(t)

	// The poll: the timeout branch is read first, says the program is still running,
	// and does not fall through into the stale one.
	poll := oneLine(scriptFunction(t, script, "refreshStatus"))
	aborted := strings.Index(poll, "if (res.aborted)")
	slow := strings.Index(poll, `t("msg.timeout")`)
	stale := strings.Index(poll, `t("msg.stale")`)
	switch {
	case aborted < 0:
		t.Errorf("refreshStatus reads every failure as a page whose session is gone, so a slow program sends its reader to the tray:\n%s", poll)
	case slow < 0:
		t.Errorf("the timed-out reading has no wording of its own in refreshStatus:\n%s", poll)
	case stale < 0:
		t.Errorf("refreshStatus no longer says the page's session is gone when it is:\n%s", poll)
	case aborted > stale:
		t.Errorf("the stale branch wins over the timeout, which is the debt itself:\n%s", poll)
	}
	// Said once per run of failures rather than on every tick: the poll keeps asking
	// every five seconds, and a toast every five seconds is a line nobody reads.
	if !strings.Contains(poll, "warnedSlow") {
		t.Errorf("a timeout is said on every tick of the poll:\n%s", poll)
	}

	// Every other refusal on the page reads the same flag: a save, a log tail, an open
	// of the portal - a request given up on at its deadline is one answer, and it is
	// not "this page is no longer valid".
	refusal := oneLine(scriptFunction(t, script, "toastRefusal"))
	refAborted := strings.Index(refusal, "if (res.aborted)")
	refStale := strings.Index(refusal, "if (res.status === 403 || res.status === 0)")
	switch {
	case refAborted < 0:
		t.Errorf("toastRefusal still words a timed-out request as a page whose session is gone:\n%s", refusal)
	case refStale < 0:
		t.Errorf("toastRefusal no longer tells the stale refusal apart:\n%s", refusal)
	case refAborted > refStale:
		t.Errorf("the stale branch wins over the timeout in toastRefusal as well:\n%s", refusal)
	}
	if !strings.Contains(refusal, `toast(t("msg.timeout"), true)`) {
		t.Errorf("the refusal of a timed-out request names no wording of its own:\n%s", refusal)
	}
}
