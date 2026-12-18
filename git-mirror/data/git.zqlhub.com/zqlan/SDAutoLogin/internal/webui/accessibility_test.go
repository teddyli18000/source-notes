package webui

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"

	"sdautologin/internal/i18n"
)

// pageMarkupFile is index.html out of the embedded page, for the checks that are
// about what the page itself carries rather than about what the script draws.
func pageMarkupFile(t *testing.T) string {
	t.Helper()
	page, err := fs.ReadFile(Assets(), "index.html")
	if err != nil {
		t.Fatalf("reading index.html out of the embedded page: %v", err)
	}
	return string(page)
}

// labelTag is one <label> of the page, and labelForOf the control its for= names.
var (
	labelTag   = regexp.MustCompile(`<label[^>]*>`)
	labelForOf = regexp.MustCompile(`\bfor="([^"]+)"`)
	i18nOn     = regexp.MustCompile(`data-i18n="([^"]+)"`)
)

// wizardControls are the four the wizard puts up, each with a step line over it and
// nothing a screen reader reads out: Tab reached a field the reader could not be told
// the name of.
var wizardControls = []string{"w-language", "w-username", "w-password", "w-isp"}

// TestEveryDrawnControlCarriesANameAndNotOnlyAVisualLabel is the first of the four
// debts of the page: the controls the script draws have the card's heading or a step
// line above them, which is a visual label and not a programmatic one, so a reader
// who cannot see the page met fourteen fields with no name at all - the two probe
// addresses and the two campus ranges a fresh configuration starts with, the service
// picker and the custom suffix box of each account card, and the four of the wizard.
//
// The name has to be the table's, not a literal: it is read out in the language the
// page is drawn in, like every other word on it.
func TestEveryDrawnControlCarriesANameAndNotOnlyAVisualLabel(t *testing.T) {
	script := pageScriptFile(t)

	// The two lists, named per row: a list of three is not three fields called nothing.
	rowKey := regexp.MustCompile(`const (\w+) = "(field\.(?:probes|campusCIDRs)\.row)"`)
	lists := rowKey.FindAllStringSubmatch(script, -1)
	if len(lists) != 2 {
		t.Fatalf("app.js names %d of the two row lists, so a row of one of them has no name of its own", len(lists))
	}
	for _, found := range lists {
		constant, key := found[1], found[2]
		renderer := "renderProbes"
		if strings.Contains(key, "campusCIDRs") {
			renderer = "renderCIDRs"
		}
		for _, lang := range []i18n.Lang{i18n.LangZH, i18n.LangEN} {
			wording := i18n.ALL(lang)[key]
			if strings.TrimSpace(wording) == "" {
				t.Errorf("%s: the string table has no %q, so a row of that list is read out as the key", lang, key)
				continue
			}
			// The number is what tells one row from the next, so the wording has to
			// carry it.
			if !strings.Contains(wording, "{0}") {
				t.Errorf("%s: %q does not name the row it is about, so every row of the list reads the same: %q", lang, key, wording)
			}
		}
		// The rows are numbered by the renderer and by nothing else, and a row taken
		// away has to be taken out of that count.
		if body := oneLine(scriptFunction(t, script, renderer)); !strings.Contains(body, "renumberRows(box, "+constant+")") {
			t.Errorf("%s does not number its rows from %s, so the names and the lines disagree as soon as a row is removed:\n%s", renderer, constant, body)
		}
	}

	// Every row of either list reaches that name through one builder.
	row := oneLine(scriptFunction(t, script, "listRow"))
	if !strings.Contains(row, `nameRow(el("input"`) {
		t.Errorf("listRow draws a field no name is put on:\n%s", row)
	}
	// The name and the count it carries.
	name := oneLine(scriptFunction(t, script, "nameRow"))
	for _, want := range []string{"aria-label", "t(key, position)", "data-i18n-aria"} {
		if !strings.Contains(name, want) {
			t.Errorf("nameRow does not carry %q, so the name is not the table's or does not follow the language:\n%s", want, name)
		}
	}
	number := oneLine(scriptFunction(t, script, "renumberRows"))
	if !strings.Contains(number, "nameRow(input, key, i + 1)") {
		t.Errorf("renumberRows does not number the rows it walks, so a removed row leaves the list misnumbered:\n%s", number)
	}

	// The service picker and the suffix box of an account card: named after the card
	// they are on, since three cards would otherwise say the same name three times.
	picker := oneLine(scriptFunction(t, script, "servicePicker"))
	if !strings.Contains(picker, `"aria-label": t("acct.addServiceFor", index + 1)`) {
		t.Errorf("the service picker has no name of the card's own:\n%s", picker)
	}
	card := oneLine(scriptFunction(t, script, "accountCard"))
	if !strings.Contains(card, `"aria-label": t("acct.customFor", index + 1)`) {
		t.Errorf("the custom suffix box has no name of the card's own:\n%s", card)
	}

	// The wizard: the four controls the page itself carries, each named by a label
	// that is out of the way for the eye - the layout of the wizard is the round's and
	// a visible label would be a second step line.
	markup := pageMarkupFile(t)
	named := map[string]string{}
	for _, tag := range labelTag.FindAllString(markup, -1) {
		if id := labelForOf.FindStringSubmatch(tag); id != nil {
			named[id[1]] = tag
		}
	}
	for _, id := range wizardControls {
		tag, ok := named[id]
		if !ok {
			t.Errorf("no label names %q, so the wizard's own control reads out with no name", id)
			continue
		}
		if !strings.Contains(tag, "sr-only") {
			t.Errorf("the label for %q is drawn, which is a second line under the step line: %q", id, tag)
		}
		key := i18nOn.FindStringSubmatch(tag)
		if key == nil {
			t.Errorf("the label for %q writes its wording itself instead of naming the table: %q", id, tag)
			continue
		}
		zh, en, held := i18n.Both(key[1])
		if !held || strings.TrimSpace(zh) == "" || strings.TrimSpace(en) == "" {
			t.Errorf("the label for %q names %q, which the string table does not hold in both languages", id, key[1])
		}
	}
}

// liveRegionOf returns the element with that id, out of the page's markup.
func liveRegionOf(t *testing.T, markup, id string) string {
	t.Helper()
	found := regexp.MustCompile(`<span[^>]*\bid="` + regexp.QuoteMeta(id) + `"[^>]*>`).FindString(markup)
	if found == "" {
		t.Fatalf("index.html has no %q, so nothing on the page is read out when it changes", id)
	}
	return found
}

// TestTheStripAndTheAnswerAreReadOutOnlyWhenTheirWordsChange is the second of the four
// debts: the strip has no aria-live and no role, so a change of state - the session
// dropped, the account in use moved, the portal refused - was drawn for the eye and
// said nothing at all to a reader who was not looking at the screen.
//
// The region is polite rather than assertive: the strip is a reading and not an alarm,
// and it must not interrupt what the reader is doing. And it is written only when the
// words changed, because the page polls every five seconds and a region written with
// the same sentence each time says that sentence each time.
func TestTheStripAndTheAnswerAreReadOutOnlyWhenTheirWordsChange(t *testing.T) {
	markup := pageMarkupFile(t)

	for _, c := range []struct{ id, what string }{
		{"statusLive", "the readings and the line above them"},
		{"toastLive", "the answer the bar shows"},
	} {
		region := liveRegionOf(t, markup, c.id)
		for _, want := range []string{`role="status"`, `aria-live="polite"`, "sr-only"} {
			if !strings.Contains(region, want) {
				t.Errorf("%s is not read out: the element for %s has no %s: %q", c.id, c.what, want, region)
			}
		}
	}

	// Out of the panels and out of the bar: a region inside a hidden subtree is not in
	// the accessibility tree, so a notice written into one under another tab, or under
	// a bar that has nothing on it, is read out to nobody.
	at, panel := strings.Index(markup, `id="statusLive"`), strings.Index(markup, "</main>")
	if at < 0 || panel < 0 || at < panel {
		t.Errorf("the live region is inside the panels, which are hidden one tab at a time (region at %d, </main> at %d)", at, panel)
	}

	script := pageScriptFile(t)

	// Written when it changed, and never redrawn: a region whose whole content is
	// replaced on every poll is a region that says everything again on every poll.
	say := oneLine(scriptFunction(t, script, "announce"))
	if !strings.Contains(say, "if (!region || text === spoken) return;") {
		t.Errorf("announce does not compare the words before writing them, so the same sentence is said every five seconds:\n%s", say)
	}
	if !strings.Contains(say, "region.textContent = text;") {
		t.Errorf("announce does not put the words in the region:\n%s", say)
	}
	if strings.Contains(say, "innerHTML") {
		t.Errorf("announce redraws the region instead of writing its text:\n%s", say)
	}

	// What is said: the state the pill holds - the state, and who the session is on -
	// and the line above the readings.
	draw := oneLine(scriptFunction(t, script, "renderStatus"))
	if !strings.Contains(draw, `announce([pill, notice.textContent].filter(Boolean).join(" · "))`) {
		t.Errorf("renderStatus does not say what changed to the region:\n%s", draw)
	}
	if strings.Contains(draw, "statusLive") {
		t.Errorf("renderStatus reaches into the region itself rather than through announce:\n%s", draw)
	}

	// The toast is the page's other answer, and its bar comes and goes with it: the
	// wording is mirrored into a region that is always there.
	if answer := oneLine(scriptFunction(t, script, "toast")); !strings.Contains(answer, "sayIt(text)") {
		t.Errorf("the toast says nothing to a reader who is not looking at the bar:\n%s", answer)
	}
	mirror := oneLine(scriptFunction(t, script, "sayIt"))
	if strings.Contains(mirror, "innerHTML") {
		t.Errorf("sayIt redraws its region instead of writing its text:\n%s", mirror)
	}
}

// TestTheConfirmBoxGivesTheFocusBackToTheButtonThatOpenedIt is the third of the four
// debts: the box is closed by Cancel, by Escape or by the backdrop, and the focus used
// to fall back to the body - a reader put back at the top of the page, with the button
// they had been on out of reach.
func TestTheConfirmBoxGivesTheFocusBackToTheButtonThatOpenedIt(t *testing.T) {
	script := pageScriptFile(t)

	open := oneLine(scriptFunction(t, script, "confirmDialog"))
	recorded := strings.Index(open, "document.activeElement")
	moved := strings.Index(open, `$("confirmYes").focus()`)
	if recorded < 0 {
		t.Errorf("the box does not write down what the focus was on when it opened:\n%s", open)
	}
	if moved < 0 {
		t.Errorf("the box does not take the focus onto its own button:\n%s", open)
	}
	if recorded >= 0 && moved >= 0 && recorded > moved {
		t.Errorf("the focus is read after the box has taken it, so what is written down is the box's own button:\n%s", open)
	}

	close := oneLine(scriptFunction(t, script, "closeConfirm"))
	for _, want := range []string{"confirmOpener", "back.focus()"} {
		if !strings.Contains(close, want) {
			t.Errorf("closeConfirm does not give the focus back through %q, so it falls to the body:\n%s", want, close)
		}
	}
	if strings.Contains(close, "innerHTML") {
		t.Errorf("closeConfirm redraws rather than moving the focus:\n%s", close)
	}
}

// TestNothingIsReadIntoThePageAfterItHasQuit is the fourth of the four debts. The exit
// replaces the whole page with one line - "the program has quit" - and the poll that
// was already in the air came back to it: every element it writes a reading into is
// gone, so the answer arrived as a TypeError in the console, on a page a reader has
// been told they can close.
func TestNothingIsReadIntoThePageAfterItHasQuit(t *testing.T) {
	script := pageScriptFile(t)

	ask := oneLine(scriptFunction(t, script, "refreshStatus"))
	call := strings.Index(ask, `await api("/api/status")`)
	if call < 0 {
		t.Fatal("refreshStatus no longer asks for the status, so this test cannot read what it does with the answer")
	}
	if !strings.Contains(ask[call:], "if (pageGone) return;") {
		t.Errorf("the status answer is written into the page without asking whether the page is still there:\n%s", ask)
	}

	quit := oneLine(quitHandler.FindString(script))
	if quit == "" {
		t.Fatal("app.js has no click handler on btnQuit")
	}
	flag := strings.Index(quit, "pageGone = true")
	stop := strings.Index(quit, "clearInterval(pollTimer)")
	replaced := strings.Index(quit, "document.body.replaceChildren")
	if flag < 0 {
		t.Errorf("the exit does not say the page has gone, so the answers still in the air write into it:\n%s", quit)
	}
	if stop < 0 {
		t.Errorf("the exit leaves the poll running:\n%s", quit)
	}
	if replaced < 0 {
		t.Errorf("the exit no longer replaces the page, so this test cannot read the order it does things in:\n%s", quit)
	}
	if flag >= 0 && replaced >= 0 && flag > replaced {
		t.Errorf("the page is replaced before it is known to be gone:\n%s", quit)
	}
	if stop >= 0 && replaced >= 0 && stop > replaced {
		t.Errorf("the poll is stopped after the page it writes into has been replaced:\n%s", quit)
	}

	// And the poll is the interval that exit stops, not one nothing has a handle on.
	// The interval is armed in one place - startPoll - and boot is what arms it now:
	// the tab being hidden and shown arms it again, and a second writer of pollTimer
	// would leave one of the two intervals with no handle to stop it.
	if boot := oneLine(scriptFunction(t, script, "boot")); !strings.Contains(boot, "startPoll()") {
		t.Errorf("boot does not start the status poll, so nothing asks for a reading:\n%s", boot)
	}
	if arm := oneLine(scriptFunction(t, script, "startPoll")); !strings.Contains(arm, "pollTimer = setInterval(refreshStatus, 5000)") {
		t.Errorf("startPoll does not keep the interval where the exit can stop it:\n%s", arm)
	}
}

// latinLetter is how the two wordings of the waiting line are told apart: a Chinese
// line that still holds Latin letters is the English sentence with Chinese around it,
// which is exactly the debt this test is about.
var latinLetter = regexp.MustCompile(`[A-Za-z]`)

// TestTheWaitingLineIsShownInTheInterfaceLanguage is E-2 on the page's side. The
// service publishes one message before its first round has finished, and it reached
// the page as the English sentence the log carries: a page set to Chinese showed
// "waiting for first check", and - since the strip is a live region - read it out in
// English too. The message now travels with a wording key, which the page localises
// from the table the bootstrap carries, exactly the way it localises a situation.
func TestTheWaitingLineIsShownInTheInterfaceLanguage(t *testing.T) {
	draw := oneLine(scriptFunction(t, pageScriptFile(t), "renderStatus"))

	// The key is read as a key of the table, and the sentence is only what a program
	// without one sends: a fallback that wins over the key would put the English back.
	for _, want := range []string{
		"const keyed = st.messageKey && state.i18n[st.messageKey] ? state.i18n[st.messageKey] : \"\"",
		"const reason = keyed || st.message || st.lastError || \"\"",
	} {
		if !strings.Contains(draw, want) {
			t.Errorf("renderStatus no longer reads the message this way (%q), so a message the program words reaches a reader in English:\n%s", want, draw)
		}
	}
	if !strings.Contains(draw, "keyed || st.message") {
		t.Errorf("the English sentence is not the fallback of the wording of the key:\n%s", draw)
	}
	if strings.Contains(draw, "st.message || keyed") {
		t.Errorf("the English sentence wins over the wording of the key:\n%s", draw)
	}

	// Both the line and what is read out come from that one answer: a notice line
	// localised and a live region still reading the sentence would be half a fix.
	//
	// The line is cut back to what the pill does not already say: the state's word is on
	// the pill, and printing it again under itself said one thing twice.
	if !strings.Contains(draw, "notice.textContent = withoutLead(reason, stateWord)") {
		t.Errorf("the notice line is not written from the message the page read, cut back to what the pill does not say:\n%s", draw)
	}
	if !strings.Contains(draw, "announce([pill, notice.textContent]") {
		t.Errorf("the live region is not written from the line the reader is shown:\n%s", draw)
	}

	// And the wording itself: Chinese without a Latin letter in it, English with one,
	// and two different lines.
	zh, en, ok := i18n.Both("status.waitingFirstCheck")
	if !ok {
		t.Fatal("the string table has no status.waitingFirstCheck, which the service names as its key")
	}
	if zh == en {
		t.Errorf("both languages say %q, so the Chinese page reads the English line", zh)
	}
	if latinLetter.MatchString(zh) {
		t.Errorf("the Chinese wording still holds Latin letters, so the line is the English one: %q", zh)
	}
	if !latinLetter.MatchString(en) {
		t.Errorf("the English wording does not read as English: %q", en)
	}
}

// TestOneKeyPressesOneButton is the keyboard debt t3 logged: a key press is not one
// event. The keydown makes the click that activates a button, and the keypress and
// keyup after it are delivered to whatever holds the focus by then - so a box that
// takes the focus in the middle of the sequence is handed the rest of the key that
// opened it, and one Enter pressed two buttons. The box has to keep the focus (that
// is the debt just fixed), so what goes is the tail of that key instead.
func TestOneKeyPressesOneButton(t *testing.T) {
	script := pageScriptFile(t)

	open := oneLine(scriptFunction(t, script, "confirmDialog"))
	focus := strings.Index(open, `$("confirmYes").focus()`)
	drop := strings.Index(open, "dropTheRestOfThisKey()")
	if focus < 0 {
		t.Errorf("the box no longer takes the focus, which is what a keyboard reader needs:\n%s", open)
	}
	if drop < 0 {
		t.Errorf("the box takes the focus and leaves the rest of the key that opened it to be delivered to its own buttons:\n%s", open)
	}
	if focus >= 0 && drop >= 0 && drop < focus {
		t.Errorf("the tail is dropped before the focus moves, so it is dropped for the wrong control:\n%s", open)
	}

	// The tail is dropped where it is delivered: the keypress that makes a click, the
	// keyup that makes one on the controls which activate there, and the repeats a held
	// key sends - each of which is another keydown and would press the OK button too.
	tail := oneLine(scriptFunction(t, script, "dropTheRestOfThisKey"))
	for _, want := range []string{
		`document.addEventListener("keydown", drop, true)`,
		`document.addEventListener("keypress", drop, true)`,
		`document.addEventListener("keyup", drop, true)`,
		"event.preventDefault()",
		"event.stopPropagation()",
	} {
		if !strings.Contains(tail, want) {
			t.Errorf("dropTheRestOfThisKey does not carry %q, so the tail of the key still reaches the box:\n%s", want, tail)
		}
	}

	// Only the two keys that activate a control, and only the one that is being
	// pressed: a click made with Shift down is not a key press to be dropped, and the
	// next key is a key of its own - pressing Enter on the OK button still answers.
	if !strings.Contains(oneLine(script), `const ACTIVATION_KEYS = { Enter: true, " ": true };`) {
		t.Error("the keys that activate a control are not the two this drop is for")
	}
	if !strings.Contains(tail, "ACTIVATION_KEYS[key] !== true") {
		t.Errorf("the drop does not stop at the keys that activate a control:\n%s", tail)
	}
	if !strings.Contains(script, "keyInFlight = event.key;") || !strings.Contains(script, `if (event.key === keyInFlight) keyInFlight = "";`) {
		t.Error("the key being pressed is not recorded from its keydown to its keyup, so the drop cannot know which key it is dropping")
	}

	// The focus still goes back when the box is cancelled: that is the debt before
	// this one, and giving it up is not a way of fixing this one.
	if close := oneLine(scriptFunction(t, script, "closeConfirm")); !strings.Contains(close, "back.focus()") {
		t.Errorf("the box no longer gives the focus back, which is the wrong way of making one key press one button:\n%s", close)
	}
}
