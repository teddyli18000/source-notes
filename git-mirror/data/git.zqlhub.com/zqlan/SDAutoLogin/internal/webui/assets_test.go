package webui

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"

	"sdautologin/internal/i18n"
)

// markupText finds every element of the page whose text the script replaces
// from the string table, together with the literal written in the markup.
var markupText = regexp.MustCompile(`data-i18n="([^"]+)"[^>]*>([^<]*)<`)

// placeholderText finds every element that names a placeholder key, and
// placeholderLiteral the literal the same element writes into that attribute.
// markupText above cannot see these: the attribute is not data-i18n, and the
// wording goes into an attribute rather than between the tags. The two are
// matched separately because the order of attributes is not fixed.
var (
	placeholderText    = regexp.MustCompile(`<[^>]*data-i18n-ph="([^"]+)"[^>]*>`)
	placeholderLiteral = regexp.MustCompile(`placeholder="([^"]*)"`)
)

// TestThePlaceholdersNameKeysTheTableHolds holds the two data-i18n-ph keys to the
// table the same way the visible text is held to it: a key the table does not
// hold reaches the reader as the key itself, in the field of a form they cannot
// read, and the literal beside it is what shows until the script runs.
func TestThePlaceholdersNameKeysTheTableHolds(t *testing.T) {
	page, err := fs.ReadFile(Assets(), "index.html")
	if err != nil {
		t.Fatal(err)
	}

	checked := 0
	for _, tag := range placeholderText.FindAllString(string(page), -1) {
		key := placeholderText.FindStringSubmatch(tag)[1]
		zh, en, ok := i18n.Both(key)
		if !ok {
			t.Errorf("index.html names the placeholder key %q, which the string table does not hold", key)
			continue
		}
		if strings.TrimSpace(zh) == "" || strings.TrimSpace(en) == "" {
			t.Errorf("the placeholder %q is not written in both languages: zh=%q en=%q", key, zh, en)
			continue
		}
		checked++
		literal := ""
		if m := placeholderLiteral.FindStringSubmatch(tag); m != nil {
			literal = m[1]
		}
		// The wizard writes these in lower case, and a placeholder is read in the
		// middle of a sentence rather than as a label: the wording is compared
		// without its case, so the check is about the wording and not the casing.
		if !strings.EqualFold(literal, en) {
			t.Errorf("index.html writes the placeholder %q for %q where the table says %q", literal, key, en)
		}
	}
	if checked == 0 {
		t.Error("not one placeholder in the page was compared against the table")
	}
}

// TestThePageQuotesTheStringTable keeps the literals in index.html from drifting
// away from the table they are replaced by. They are only visible before the
// script runs, or if it never runs, so a stale one is easy to leave behind.
func TestThePageQuotesTheStringTable(t *testing.T) {
	page, err := fs.ReadFile(Assets(), "index.html")
	if err != nil {
		t.Fatal(err)
	}
	table := i18n.ALL(i18n.LangEN)

	checked := 0
	for _, m := range markupText.FindAllStringSubmatch(string(page), -1) {
		key, literal := m[1], strings.TrimSpace(m[2])
		// An empty element is filled in by the script alone, so it holds
		// nothing that could drift.
		if literal == "" {
			continue
		}
		want, ok := table[key]
		if !ok {
			t.Errorf("index.html names the key %q, which the string table does not hold", key)
			continue
		}
		checked++
		if literal != want {
			t.Errorf("index.html writes %q for %q where the table says %q", literal, key, want)
		}
	}
	if checked == 0 {
		t.Error("not one literal in the page was compared against the table")
	}
}

// scriptText holds the two shapes in which the script names a string: t("key"),
// which may take arguments after it, and state.i18n["key"]. The word boundary
// before t( keeps calls that merely end in one from being read as calls to it.
var scriptText = []*regexp.Regexp{
	regexp.MustCompile(`\bt\(["']([^"']+)["'][),]`),
	regexp.MustCompile(`state\.i18n\[["']([^"']+)["']\]`),
}

// TestTheScriptQuotesTheStringTable is the other half of
// TestThePageQuotesTheStringTable: the script names most of the page's strings
// itself, and a renamed or mistyped key shows on screen as the key, not the wording.
func TestTheScriptQuotesTheStringTable(t *testing.T) {
	script, err := fs.ReadFile(Assets(), "app.js")
	if err != nil {
		t.Fatal(err)
	}
	table := i18n.ALL(i18n.LangEN)

	checked := 0
	for _, names := range scriptText {
		for _, m := range names.FindAllStringSubmatch(string(script), -1) {
			key := m[1]
			checked++
			if _, ok := table[key]; !ok {
				t.Errorf("app.js names the key %q, which the string table does not hold", key)
			}
		}
	}
	if checked == 0 {
		t.Error("not one key in the script was compared against the table")
	}
}

// bootFailedWording holds the two wordings bootFailedText falls back on, in the
// order the function returns them: Chinese first, English second.
var bootFailedWording = regexp.MustCompile(`(?s)function bootFailedText\(\).*?return "([^"]+)".*?return "([^"]+)"`)

// TestTheBootFailureQuotesTheStringTable holds that fallback to the table. It is
// the one message the script cannot read from the table, because the bootstrap
// that carries the table is what failed, so nothing else would notice it going
// out of step with the msg.stale the toasts show.
func TestTheBootFailureQuotesTheStringTable(t *testing.T) {
	script, err := fs.ReadFile(Assets(), "app.js")
	if err != nil {
		t.Fatal(err)
	}
	m := bootFailedWording.FindStringSubmatch(string(script))
	if m == nil {
		t.Fatal("app.js has no bootFailedText returning two wordings")
	}
	for _, c := range []struct {
		lang i18n.Lang
		got  string
	}{{i18n.LangZH, m[1]}, {i18n.LangEN, m[2]}} {
		want := i18n.ALL(c.lang)["msg.stale"]
		if want == "" {
			t.Fatalf("the string table has no msg.stale in %s", c.lang)
		}
		if c.got != want {
			t.Errorf("app.js writes %q in %s where the table says %q", c.got, c.lang, want)
		}
	}
}

// The script carries a UTF-8 byte order mark, for the editors that would
// otherwise read the Chinese strings in it as the local code page. Two edits
// have dropped it already. This test is what stops a third.
func TestTheScriptKeepsItsByteOrderMark(t *testing.T) {
	script, err := fs.ReadFile(Assets(), "app.js")
	if err != nil {
		t.Fatal(err)
	}
	bom := []byte{0xEF, 0xBB, 0xBF}
	if len(script) < len(bom) || string(script[:len(bom)]) != string(bom) {
		t.Errorf("app.js does not start with a byte order mark: % x", script[:min(len(script), 8)])
	}
	// One, not two: an editor that writes the mark back over an existing one puts
	// a second character in front of "use strict", which the script then carries as
	// text rather than as the mark. Byte counts are how that was found, and this is
	// what holds it to one.
	if len(script) >= 2*len(bom) && string(script[len(bom):2*len(bom)]) == string(bom) {
		t.Errorf("app.js starts with more than one byte order mark: % x", script[:min(len(script), 8)])
	}
}

// refusalToast is the one function every refusal on the page goes through, from
// its first line to the closing brace in the first column.
var refusalToast = regexp.MustCompile(`(?ms)^function toastRefusal\(res, fallbackKey\) \{.*?^\}`)

// oneLine is a function body with its layout taken out, so the assertions below
// read as the decision and not as the indentation inside it.
func oneLine(body string) string {
	return strings.Join(strings.Fields(body), " ")
}

// TestTheRefusalToastTellsTheThreeAnswersApart covers the three refusals the page
// has to put on screen: a page whose session is gone, a request the program
// refused with a key of its own, and a refusal that names nothing at all.
//
// There is no JavaScript engine in this build and none is vendored for the tests,
// so the assertion is made against the script's own source, the way the rest of
// this file holds the page to the string table. What is pinned is the order of
// the three answers, which is the behaviour: the stale branch first and alone,
// then the program's error, then the field errors, then the caller's key.
func TestTheRefusalToastTellsTheThreeAnswersApart(t *testing.T) {
	script, err := fs.ReadFile(Assets(), "app.js")
	if err != nil {
		t.Fatal(err)
	}
	body := refusalToast.FindString(string(script))
	if body == "" {
		t.Fatal("app.js has no toastRefusal(res, fallbackKey)")
	}
	flat := oneLine(body)

	// A session this page no longer has, or a request that never reached the
	// program: one answer, and nothing after it is read.
	stale := `if (res.status === 403 || res.status === 0) { toast(t("msg.stale"), true); return; }`
	if !strings.Contains(flat, stale) {
		t.Errorf("403 and 0 must show msg.stale and stop; toastRefusal is:\n%s", body)
	}
	if n := strings.Count(flat, "msg.stale"); n != 1 {
		t.Errorf("toastRefusal names msg.stale %d times, want the one stale branch", n)
	}

	// The three answers of the second branch, in the order they win. The body
	// starts after the signature, which names fallbackKey as the argument.
	order := []string{"data.error", "data.errors._", "fallbackKey"}
	last, lastName := -1, ""
	decisions := flat[strings.Index(flat, "{")+1:]
	for _, name := range order {
		at := strings.Index(decisions, name)
		if at < 0 {
			t.Errorf("toastRefusal does not read %s", name)
			continue
		}
		if at < last {
			t.Errorf("toastRefusal reads %s ahead of %s, and %s is the lower-priority answer", name, lastName, name)
		}
		last, lastName = at, name
	}
	if !strings.Contains(decisions, "|| fallbackKey), true)") {
		t.Errorf("the caller's key has to be the last resort of the same toast; toastRefusal is:\n%s", body)
	}
}

// TestEveryRefusalGoesThroughTheOneReading holds the call sites to that reading.
// The login self test used to blame the account for every non-2xx, which is a
// wrong answer for a page whose session is gone, and a reload of a file the
// program could not read used to say nothing at all.
func TestEveryRefusalGoesThroughTheOneReading(t *testing.T) {
	script, err := fs.ReadFile(Assets(), "app.js")
	if err != nil {
		t.Fatal(err)
	}
	text := string(script)
	for _, fallback := range []string{"err.noUsableEntry", "err.badRequest", "err.openPortal", "err.loadFailed"} {
		if !strings.Contains(text, `toastRefusal(res, "`+fallback+`")`) {
			t.Errorf("no refusal falls back on %s: every refusal on the page goes through toastRefusal", fallback)
		}
	}
	// err.noUsableEntry is one refusal's fallback now, not the answer to every
	// non-2xx: said on its own it blames the account for a page that is stale.
	if strings.Contains(text, `t("err.noUsableEntry")`) {
		t.Error("the login self test still shows err.noUsableEntry for every non-2xx instead of reading the refusal")
	}
}

// pageScriptFile is app.js out of the embedded page.
func pageScriptFile(t *testing.T) string {
	t.Helper()
	script, err := fs.ReadFile(Assets(), "app.js")
	if err != nil {
		t.Fatalf("reading app.js out of the embedded page: %v", err)
	}
	return string(script)
}

// scriptFunction returns one top-level function of app.js, from its `function`
// line to the closing brace in the first column.
func scriptFunction(t *testing.T, script, name string) string {
	t.Helper()
	found := regexp.MustCompile(`(?ms)^(?:async )?function ` + regexp.QuoteMeta(name) + `\([^)]*\) \{.*?^\}`).FindString(script)
	if found == "" {
		t.Fatalf("app.js has no function %s", name)
	}
	return found
}

// quitHandler is the exit button's click handler, from the line that registers it
// to the closing brace of the callback. It is the one handler that replaces the
// page with "the program has quit", so what it may claim is worth pinning.
var quitHandler = regexp.MustCompile(`(?ms)\$\("btnQuit"\)\.addEventListener.*?\n\s*\}\);`)

// TestTheExitButtonDoesNotClaimAQuitThatDidNotHappen covers the answer the page
// gives to its own exit request. The page used to post it and write "the program
// has quit" without reading the reply, so a page whose session had gone - the
// settings service shuts itself down when nobody asks for it - said the program
// had quit while the tray was still running.
func TestTheExitButtonDoesNotClaimAQuitThatDidNotHappen(t *testing.T) {
	body := quitHandler.FindString(pageScriptFile(t))
	if body == "" {
		t.Fatal("app.js has no click handler on btnQuit")
	}
	flat := oneLine(body)

	refusal := strings.Index(flat, `toastRefusal(res, "dlg.quitFailed")`)
	claim := strings.Index(flat, `msg.quitDone`)
	if refusal < 0 {
		t.Errorf("the exit request has no refusal path: %s", flat)
	}
	if claim < 0 {
		t.Errorf("the exit button no longer says the program has quit: %s", flat)
	}
	if refusal >= 0 && claim >= 0 && refusal > claim {
		t.Errorf("the page says the program has quit before it has read whether it did: %s", flat)
	}
	if !strings.Contains(flat, `if (!res.ok || !res.data.ok)`) {
		t.Errorf("the exit handler does not branch on the answer it got: %s", flat)
	}
}

// TestTheLanguageSwitchReportsARefusedBootstrap covers the language picker. The
// switch redraws the page from the bootstrap it asks for, so a bootstrap that was
// refused leaves the picker showing the language that was chosen and nothing else
// on screen to say nothing came of it.
func TestTheLanguageSwitchReportsARefusedBootstrap(t *testing.T) {
	body := oneLine(scriptFunction(t, pageScriptFile(t), "switchLanguage"))

	if !strings.Contains(body, `toastRefusal(res, "err.badRequest")`) {
		t.Errorf("a refused language switch says nothing on screen: %s", body)
	}
	if strings.Contains(body, "console") {
		t.Errorf("the language switch reports to the console rather than to the reader: %s", body)
	}
}

// TestTheUpdateButtonReadsItsRefusal covers the fourth silent button: the check
// for a newer release. It used to guess err.badRequest for every non-2xx, which
// told a reader whose page had gone stale that their request was malformed.
func TestTheUpdateButtonReadsItsRefusal(t *testing.T) {
	body := oneLine(scriptFunction(t, pageScriptFile(t), "wireUpdateButton"))

	if !strings.Contains(body, `act("checkUpdate", "err.noUpdater")`) {
		t.Errorf("the update button does not read its refusal through act(): %s", body)
	}
	// The shape it used to have: a bare request whose refusal was worded with a
	// key of the script's own choosing.
	if strings.Contains(body, `toast(t((res.data && res.data.error)`) {
		t.Errorf("the update button words its refusal itself again: %s", body)
	}
}

// actFunction is act(), the one place the four buttons that change nothing on the
// page post an action from, from its first line to the closing brace in the first
// column.
var actFunction = regexp.MustCompile(`(?ms)^async function act\(action, refusal\) \{.*?^\}`)

// TestTheFourSilentButtonsReportTheirRefusal covers the four buttons whose only
// effect is outside the page: the check button, the two that hand a file to the
// desktop, and the log tail. Nothing on the page moves when one of them fails, so
// a request the program refused used to leave the reader with no sign at all.
//
// Each one posts through act(), and act() is where a refusal reaches
// toastRefusal: a call site that goes back to posting on its own and dropping the
// answer is what this holds against.
func TestTheFourSilentButtonsReportTheirRefusal(t *testing.T) {
	script, err := fs.ReadFile(Assets(), "app.js")
	if err != nil {
		t.Fatal(err)
	}
	text := string(script)

	body := actFunction.FindString(text)
	if body == "" {
		t.Fatal("app.js has no act(action, refusal)")
	}
	if !strings.Contains(oneLine(body), "toastRefusal(res, refusal)") {
		t.Errorf("act() does not put its refusal on screen through toastRefusal:\n%s", body)
	}
	if n := strings.Count(text, `api("/api/action"`); n == 0 {
		t.Error("act() no longer posts an action")
	}

	for _, action := range []string{"check", "openConfig", "openLog", "logTail"} {
		if n := strings.Count(text, `act("`+action+`"`); n != 1 {
			t.Errorf("%q is posted through act() %d time(s), want exactly one call site that reports its failure", action, n)
		}
		// The old shape: a bare request whose answer nobody read.
		if strings.Contains(text, `action: "`+action+`"`) {
			t.Errorf("%q is still posted without reading the answer: it has to go through act()", action)
		}
	}
}

// fallbackShows is the one expression renderDegraded decides on: the line is shown
// for a session the program reported as fallen back, and for nothing else.
var fallbackShows = regexp.MustCompile(`const shows = [^;]+;`)

// retryHandler is the click handler of the button on that line, from the line that
// registers it to the closing brace of the callback.
var retryHandler = regexp.MustCompile(`(?ms)\$\("btnRetryPreferred"\)\.addEventListener.*?\n\s*\}\);`)

// TestThePageShowsTheFallbackAsALineAndNotADialog covers the line the page puts up
// for a session that is up on a service type other than the first one of its entry.
//
// The values are what it is about: the two service types the program named, the
// attempt count when the program has stopped trying on its own, and the way back.
// The three keys are named here and held to the table by TestTheScriptQuotesTheStringTable
// above; what this adds is that the script reaches for them at all.
func TestThePageShowsTheFallbackAsALineAndNotADialog(t *testing.T) {
	page, err := fs.ReadFile(Assets(), "index.html")
	if err != nil {
		t.Fatal(err)
	}
	markup := string(page)
	for _, want := range []string{`id="degradedBanner"`, `id="degradedText"`, `id="btnRetryPreferred"`} {
		if !strings.Contains(markup, want) {
			t.Errorf("index.html has no %s, so the line has nowhere to go", want)
		}
	}
	// Shown from the script alone, and hidden until it does: a line drawn from the
	// markup would sit there with nothing in it before the first reading arrives.
	banner := regexp.MustCompile(`(?s)<section class="degraded"[^>]*>`).FindString(markup)
	if !strings.Contains(banner, "hidden") {
		t.Errorf("the line is not hidden until there is something to say: %q", banner)
	}
	// A line and not a dialog: the session it is about works, so nothing may be
	// blocking on it.
	if strings.Contains(banner, "modal") {
		t.Errorf("the line is drawn as a modal, which stops the page behind it: %q", banner)
	}

	// Above the readings, which are what a reader looks at first: a line under
	// them is a line below the fold of the strip.
	at, readings := strings.Index(markup, `id="degradedBanner"`), strings.Index(markup, `id="stEntry"`)
	if at < 0 || readings < 0 || at > readings {
		t.Errorf("the line is not the first row of the status strip (banner at %d, readings at %d)", at, readings)
	}

	draw := oneLine(scriptFunction(t, pageScriptFile(t), "renderDegraded"))
	for _, want := range []string{
		"st.degraded", "st.degradedTo", "st.preferred",
		`t("degraded.now", operatorName(st.degradedTo), preferred)`,
		`t("degraded.retry", preferred)`,
		`t("degraded.givenUp", st.preferredRefusals || 0)`,
		"st.preferredRefused", "st.preferredRefusals",
		"banner.hidden = !shows",
		"button.dataset.isp = st.preferred",
	} {
		if !strings.Contains(draw, want) {
			t.Errorf("renderDegraded does not use %s:\n%s", want, draw)
		}
	}
	// Nothing is asked and nothing is waited for: the line is written and shown.
	for _, blocking := range []string{"confirmDialog", "modal", "await ", "replaceChildren"} {
		if strings.Contains(draw, blocking) {
			t.Errorf("renderDegraded blocks the page with %s:\n%s", blocking, draw)
		}
	}

	// The premise of the line is that the program said both service types. A page
	// that showed it on degraded alone would print "fell back from undefined" for a
	// session an older program reported on, and "" - the campus network - is a value
	// rather than a missing one, so the two are told apart by the field being a
	// string.
	shows := fallbackShows.FindString(scriptFunction(t, pageScriptFile(t), "renderDegraded"))
	if shows == "" {
		t.Fatal("renderDegraded no longer decides on one expression named shows")
	}
	flat := oneLine(shows)
	if !strings.Contains(flat, "st.degraded") {
		t.Errorf("the line is not tied to the fallback the program reported: %s", flat)
	}
	for _, field := range []string{"st.degradedTo", "st.preferred"} {
		if !strings.Contains(flat, `typeof `+field+` === "string"`) {
			t.Errorf("%s is not required to be a value the program answered: %s", field, flat)
		}
	}
	// Giving up on the move does not take the button away: asking by hand is not one
	// of the program's attempts, so the reader may keep asking.
	if strings.Contains(flat, "preferredRefused") {
		t.Errorf("whether the program gave up decides whether the line is shown: %s", flat)
	}
}

// TestTheRetryButtonAsksForTheFirstTypeAndSaysWhatCameBack covers the button on that
// line. It has to ask the program for the service type the line names - through the
// one action the settings page already signs in again with - and a failure has to
// reach the reader, since the session stays where it is and the next poll would
// otherwise show an unchanged status with no reason for it.
func TestTheRetryButtonAsksForTheFirstTypeAndSaysWhatCameBack(t *testing.T) {
	script := pageScriptFile(t)

	handler := oneLine(retryHandler.FindString(script))
	if handler == "" {
		t.Fatal("app.js wires no click handler on btnRetryPreferred")
	}
	// The argument, not merely the mention: the guard names the suffix as well, so a
	// handler that read the field and then asked for something else would pass a check
	// that only looked for the name.
	if !strings.Contains(handler, "switchTo(button.dataset.isp, button)") {
		t.Errorf("the button does not ask for the service type the line named: %s", handler)
	}
	if strings.Contains(handler, `action: "switchService"`) {
		t.Errorf("the button posts on its own instead of going through the one reading: %s", handler)
	}

	ask := oneLine(scriptFunction(t, script, "switchTo"))
	if !strings.Contains(ask, `action: "switchService"`) || !strings.Contains(ask, "isp: isp") {
		t.Errorf("switchTo does not ask the program to sign in again as the service type it is handed: %s", ask)
	}
	// The two refusals it has to put on screen: the program's own answer, and the
	// portal's, localised by ret_code. A call site that came back without either
	// would leave the reader with a session that did not move and no reason.
	if !strings.Contains(ask, `toastRefusal(res, "err.badRequest")`) {
		t.Errorf("a refusal of the retry says nothing on screen: %s", ask)
	}
	if !strings.Contains(ask, `state.i18n["retcode."`) || !strings.Contains(ask, `t("acct.preferred.failed"`) {
		t.Errorf("a portal reply that refused the move is not shown with its own reason: %s", ask)
	}
	// The card's button reads its own select and hands the suffix over, so the two
	// call sites are one reading of a refusal and not two.
	if card := oneLine(scriptFunction(t, script, "switchService")); !strings.Contains(card, "return switchTo(") {
		t.Errorf("the card's button no longer goes through switchTo: %s", card)
	}
}

// TestThePageShowsTheSituationAndFoldsTheProgramsOwnSentence is UX-01 and UX-02 as the
// page sees them. The strip used to print the service's sentence as its notice line -
// English, with a Go error inside it - and the state word above it made one claim for
// two different facts. What the page shows now is the wording of the situation the
// program sent, and the sentence itself is kept in the fold underneath, where a report
// can take its numbers.
//
// There is no JavaScript engine in this build, so what is pinned here is the shape of
// the function: which fields it reads, which line it writes, and where the raw sentence
// ends up. The wording itself is checked as values where it is chosen
// (internal/app/situation_test.go).
func TestThePageShowsTheSituationAndFoldsTheProgramsOwnSentence(t *testing.T) {
	script := pageScriptFile(t)
	draw := oneLine(scriptFunction(t, script, "renderStatus"))

	for _, want := range []string{
		// The situation, when the program sent one.
		"st.situationWord", "st.situationNext",
		// The pill takes it before the state's own word, which is what UX-02 is about.
		"? state.i18n[st.situationWord] : \"\"",
		"situationWord || (state.i18n[\"state.\" + code]",
		// The notice line is built from the wording, not from the sentence, and the part
		// of that wording the pill already carries is taken off the front of it.
		"const worded = situationWord ?",
		"notice.textContent = withoutLead(worded, stateWord)",
		// And the sentence goes into the fold, folded and only when it is not the line.
		"$(\"statusDetailText\").textContent = reason",
		"detail.hidden = !shown",
		"reason !== notice.textContent",
	} {
		if !strings.Contains(draw, want) {
			t.Errorf("renderStatus no longer carries %q, so what a reader is shown is not the situation:\n%s", want, draw)
		}
	}
	// The refusal branch keeps winning: a session the portal would not move needs a
	// reader more than anything else on the strip.
	refusal := strings.Index(draw, `t("status.switchRefused"`)
	worded := strings.Index(draw, "notice.textContent = withoutLead(worded, stateWord)")
	if refusal < 0 || worded < 0 || refusal > worded {
		t.Errorf("the switch refusal is not the first answer of the notice line:\n%s", draw)
	}

	// The rule that takes the duplicate off the front is a prefix rule and nothing more:
	// the state's word is what the pill carries, so the state's word is what may be cut.
	lead := oneLine(scriptFunction(t, script, "withoutLead"))
	for _, want := range []string{
		"if (!text.startsWith(lead)) return text;",
		"text.slice(lead.length)",
	} {
		if !strings.Contains(lead, want) {
			t.Errorf("withoutLead no longer decides by prefix (%q), so it can cut a sentence at a word it only happens to contain:\n%s", want, lead)
		}
	}

	// The fold has somewhere to go, and its label is wording of its own - a literal in
	// the page that TestThePageQuotesTheStringTable holds to the table.
	page, err := fs.ReadFile(Assets(), "index.html")
	if err != nil {
		t.Fatal(err)
	}
	markup := string(page)
	for _, want := range []string{`id="statusDetail"`, `id="statusDetailText"`, `data-i18n="status.detail"`} {
		if !strings.Contains(markup, want) {
			t.Errorf("index.html has no %s, so the program's own sentence has nowhere to be kept", want)
		}
	}
	if !strings.Contains(markup, `class="status-detail" id="statusDetail" hidden`) {
		t.Error("the fold is not hidden until there is a sentence to put in it")
	}
}

// TestThePageSaysTheReadingAgeTheProgramCounted is CV-09②③ on the page side. The age
// of a reading used to be worked out here, from the stamp, against this machine's own
// clock: a reader who set the system's time forward after the program had stamped the
// reading read a reading that arrived a second ago as hours old, and one who set it back
// read a negative number. The program now counts those seconds itself, on a clock the
// system's time cannot move, and this page shows that count.
//
// There is no JavaScript engine in this build, so what is pinned is the decision: the
// count is preferred, the clamp is still there for a program that sends none, and the
// line is written from what checkedAgo answers.
func TestThePageSaysTheReadingAgeTheProgramCounted(t *testing.T) {
	script := pageScriptFile(t)
	flat := oneLine(scriptFunction(t, script, "checkedAgo"))

	for _, want := range []string{
		// The count the program measured, taken only when it is a number this page can use.
		`typeof st.checkedAgoS === "number"`,
		"st.checkedAgoS >= 0",
		// The old route stays for an older program's payload, clamped so a clock set back
		// is never reported as a reading from the future.
		"Date.parse(st.checkedAt)",
		"Math.max(0, Math.round((Date.now() - then) / 1000))",
		// Nothing is claimed about a reading that was never taken, and the placeholder is an
		// em dash rather than a hyphen: at the size of the value it reads as a reading that
		// has not happened yet, where a hyphen read as a number that failed to load.
		`if (!st || !st.checkedAt) return "—";`,
		`if (seconds === null) return "—";`,
		// And the two wordings are the table's, not literals here.
		`t("status.checkedAgo", seconds)`,
		`t("status.checkedMin"`,
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("checkedAgo no longer carries %q, so the age of a reading is not the one the program counted:\n%s", want, flat)
		}
	}

	// The reading strip hands it the whole status: passing the stamp alone is what the
	// page did when it did the subtraction itself.
	if draw := oneLine(scriptFunction(t, script, "renderStatus")); !strings.Contains(draw, `$("stChecked").textContent = checkedAgo(st)`) {
		t.Errorf("renderStatus does not show the age from the whole status:\n%s", draw)
	}
}

// TestTheReloadRefusalSaysWhatToDoNext is R-7 on the page side. A reload the program
// refused used to say "Could not read the config" and nothing else: the cause is in a
// file the reader can open, and the fix is to open it and try again. The wording has to
// name the file and the way back, in both languages.
func TestTheReloadRefusalSaysWhatToDoNext(t *testing.T) {
	zh, en, ok := i18n.Both("err.loadFailed")
	if !ok {
		t.Fatal("the table holds no err.loadFailed")
	}
	for _, want := range []struct {
		lang, text string
		needs      []string
	}{
		{"zh", zh, []string{"config.json", "重新载入配置", "日志"}},
		{"en", en, []string{"config.json", "reload", "log"}},
	} {
		for _, need := range want.needs {
			if !strings.Contains(want.text, need) {
				t.Errorf("%s: %q does not tell the reader %q", want.lang, want.text, need)
			}
		}
	}

	// And the button that fails with it reports through the one refusal reading, so the
	// wording above is what the reader actually sees.
	script := pageScriptFile(t)
	if !strings.Contains(script, `toastRefusal(res, "err.loadFailed")`) {
		t.Error("the reload button does not put its refusal on screen")
	}
}
