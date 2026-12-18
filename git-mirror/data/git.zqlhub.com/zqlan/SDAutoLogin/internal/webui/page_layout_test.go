package webui_test

// The page's shape after the redesign: one column, one row of tabs, a column of
// grouped cards, and one bar that saves. These tests read the markup and the
// stylesheet for the properties that shape is built on - a band that shares the
// gutter, a card that says what it is about once, the one place a reading is
// shown - so a later edit that quietly builds a second layout is caught here
// rather than by looking at the page.
//
// There is no HTML parser in this build and none is vendored for the tests, so
// the page is read as text: every element below is written literally in
// index.html, and each test names the literal it reads. What is checked here is
// shape; the wording is held by assets_test.go and page_wording_test.go, the
// one-line hint and the fold by hint_wording_test.go, and the script by
// assets_test.go.

import (
	"regexp"
	"strings"
	"testing"
)

// betweenOf returns the part of the markup between two literals it spells out,
// failing rather than returning an empty span: a band that has gone missing is
// the finding, not a test that compares nothing.
func betweenOf(t *testing.T, markup, from, to string) string {
	t.Helper()

	start, end := strings.Index(markup, from), strings.Index(markup, to)
	if start < 0 || end < 0 {
		t.Fatalf("index.html does not carry %q and %q, so this test reads nothing", from, to)
	}
	if end < start {
		t.Fatalf("index.html puts %q before %q, and the page is read in order", to, from)
	}
	return markup[start:end]
}

// spanOf is betweenOf keeping the closing literal: the band from its own first
// tag to the tag that ends it.
func spanOf(t *testing.T, markup, open, close string) string {
	t.Helper()

	return betweenOf(t, markup, open, close) + close
}

// allIndexes returns every place sub starts in s, in order.
func allIndexes(s, sub string) []int {
	var found []int
	for from := 0; ; {
		at := strings.Index(s[from:], sub)
		if at < 0 {
			return found
		}
		found = append(found, from+at)
		from += at + len(sub)
	}
}

// attrOf is one attribute of a tag the page writes, read off the tag itself. A
// missing attribute fails: every attribute asked for below is one the markup has
// to carry, not one it may.
func attrOf(t *testing.T, tag, name string) string {
	t.Helper()

	m := regexp.MustCompile(`\s` + regexp.QuoteMeta(name) + `="([^"]*)"`).FindStringSubmatch(tag)
	if m == nil {
		t.Fatalf("%q carries no %s", tag, name)
	}
	return m[1]
}

// carriesClass says whether the tag's class attribute holds one class. A class
// that happens to be a substring of another one is not a match.
func carriesClass(t *testing.T, tag, class string) bool {
	t.Helper()

	for _, have := range strings.Fields(attrOf(t, tag, "class")) {
		if have == class {
			return true
		}
	}
	return false
}

// onOneLine is a fragment with its layout taken out, so a failure reads as the
// markup and not as the indentation inside it.
func onOneLine(fragment string) string {
	return strings.Join(strings.Fields(fragment), " ")
}

// TestThePageIsOneColumnAndOneGutter covers the one layout language: the header,
// the row of tabs, the column of cards and the bar that saves are four bands of
// the same column, drawn in the same .wrap. The page this replaces had a fixed
// strip of navigation beside a narrow column of settings, so "which part of the
// page is showing" was an address on the left and the settings had a width of
// their own; there is one width now, and this is what holds the four bands to it.
func TestThePageIsOneColumnAndOneGutter(t *testing.T) {
	page := assetOf(t, "index.html")
	css := assetOf(t, "app.css")

	wrapTag := regexp.MustCompile(`<[^>]*class="[^"]*\bwrap\b[^"]*"[^>]*>`)
	for _, band := range []struct{ name, open, close string }{
		{"the header", "<header", "</header>"},
		{"the row of tabs", "<nav", "</nav>"},
		{"the bar that saves", "<footer", "</footer>"},
	} {
		span := spanOf(t, page, band.open, band.close)
		wraps := wrapTag.FindAllString(span, -1)
		if len(wraps) != 1 {
			t.Errorf("%s is drawn with %d gutters, and every band of this page is one column: %q",
				band.name, len(wraps), wraps)
			continue
		}
		if !carriesClass(t, wraps[0], "wrap") {
			t.Errorf("%s does not share the column the cards are in: %q", band.name, wraps[0])
		}
	}

	column := regexp.MustCompile(`<main[^>]*>`).FindString(page)
	if column == "" {
		t.Fatal("index.html draws no column of cards, so this test reads nothing")
	}
	if !carriesClass(t, column, "wrap") {
		t.Errorf("the column of cards is not the column the rest of the page is drawn on: %q", column)
	}

	// One width, and it belongs to the page rather than to a band: a second
	// definition would let the header and the cards drift apart again.
	rule := regexp.MustCompile(`(?s)\.wrap \{[^}]*\}`).FindString(css)
	if rule == "" {
		t.Fatal("app.css has no .wrap rule, so the one gutter is not drawn at all")
	}
	flat := onOneLine(rule)
	for _, want := range []string{"max-width: var(--content-w)", "margin: 0 auto"} {
		if !strings.Contains(flat, want) {
			t.Errorf("the one gutter does not carry %q: %s", want, flat)
		}
	}
	if n := strings.Count(css, "--content-w:"); n != 1 {
		t.Errorf("the width of the page is defined %d times, so two bands can be given two widths", n)
	}
}

// TestTheTabsAreOneStripWithOneSelectedPanel covers the row at the top: three
// words over a rule, exactly one of them chosen, and the panel below it the only
// one on screen. A tab and its panel are one pair held by the id the script
// switches on - data-tab="general" is #panel-general - so an id that drifted
// would leave a tab that switches nothing.
func TestTheTabsAreOneStripWithOneSelectedPanel(t *testing.T) {
	page := assetOf(t, "index.html")
	nav := spanOf(t, page, "<nav", "</nav>")

	if n := strings.Count(nav, `role="tablist"`); n != 1 {
		t.Errorf("the row of tabs is a tablist %d times, and a reader's keyboard sees one list", n)
	}

	tabs := regexp.MustCompile(`<button[^>]*\srole="tab"[^>]*>`).FindAllString(nav, -1)
	if len(tabs) < 2 {
		t.Fatalf("index.html draws %d tabs, so there is nothing to switch between", len(tabs))
	}
	panels := regexp.MustCompile(`<section class="panel[^"]*"[^>]*>`).FindAllString(page, -1)
	if len(panels) != len(tabs) {
		t.Errorf("the page has %d tabs and %d panels, so one of them leads nowhere", len(tabs), len(panels))
	}

	selected, selectedPanel := 0, ""
	for _, tab := range tabs {
		id, controls := attrOf(t, tab, "id"), attrOf(t, tab, "aria-controls")
		name, index := attrOf(t, tab, "data-tab"), attrOf(t, tab, "tabindex")

		if !strings.Contains(page, `id="`+controls+`"`) {
			t.Errorf("tab %q controls %q, which the page does not draw", id, controls)
		}
		if controls != "panel-"+name {
			t.Errorf("tab %q has data-tab=%q and controls %q; the script switches on the two being one name",
				id, name, controls)
		}
		if !strings.Contains(page, `aria-labelledby="`+id+`"`) {
			t.Errorf("no panel is labelled by tab %q, so the two are not one pair", id)
		}

		switch state := attrOf(t, tab, "aria-selected"); state {
		case "true":
			selected++
			selectedPanel = controls
			if !carriesClass(t, tab, "active") {
				t.Errorf("the selected tab %q is not drawn as the chosen one: %q", id, tab)
			}
			if index != "0" {
				t.Errorf("the selected tab %q has tabindex=%q, and it is the one stop of the row", id, index)
			}
		case "false":
			if carriesClass(t, tab, "active") {
				t.Errorf("tab %q is not selected and is drawn as chosen: %q", id, tab)
			}
			if index != "-1" {
				t.Errorf("tab %q is not selected and is still a stop of the row: tabindex=%q", id, index)
			}
		default:
			t.Errorf("tab %q has aria-selected=%q, which says nothing about which panel shows", id, state)
		}
	}
	if selected != 1 {
		t.Errorf("%d tabs are marked selected, and one panel is showing", selected)
	}

	showing, showingID := 0, ""
	for _, panel := range panels {
		if role := attrOf(t, panel, "role"); role != "tabpanel" {
			t.Errorf("panel %q is a %q, so the strip does not name what it switches", attrOf(t, panel, "id"), role)
		}
		if carriesClass(t, panel, "active") {
			showing++
			showingID = attrOf(t, panel, "id")
		}
	}
	if showing != 1 {
		t.Errorf("%d panels are on screen, and the strip chooses one", showing)
	}
	if showingID != selectedPanel {
		t.Errorf("the chosen tab controls %q and the page shows %q", selectedPanel, showingID)
	}

	// The strip is above the cards: it says which part of the settings is showing
	// before the settings are read.
	above, cards := strings.Index(page, "<nav"), strings.Index(page, "<main")
	if above < 0 || cards < 0 || above > cards {
		t.Errorf("the row of tabs is not above the column of cards (tabs at %d, cards at %d)", above, cards)
	}
}

// TestTheTabsGroupTheSettingsByHowOftenTheyAreTouched covers the grouping, which is
// now a division of labour between the tabs rather than one long column: the settings a
// day is spent on are in General, the parameters that are set once and then left are in
// Advanced, and what this copy is - its version, its files, its log - is in About.
//
// The cards that moved are named here so the move cannot be undone by accident, and the
// order inside each tab is the order a reader meets them: the readings and the list
// first, the knobs next, the one address that is set once and never looked at again
// last. Every title is a key of the string table, so this is also the list of sentences
// the page's wording has to keep.
func TestTheTabsGroupTheSettingsByHowOftenTheyAreTouched(t *testing.T) {
	page := assetOf(t, "index.html")

	for _, tab := range []struct {
		name string
		span func(string) string
		want []string
		why  string
	}{
		{
			name: "general",
			span: func(p string) string {
				return betweenOf(t, p, `<section class="panel active" id="panel-general"`, `id="panel-advanced"`)
			},
			want: []string{
				"sec.status",     // what the program read, looked at every day
				"sub.accounts",   // the list, and the buttons that ask about it
				"field.language", // kept here on purpose: the one control a reader who cannot read the page has to find
			},
			why: "the settings a day is spent on",
		},
		{
			name: "advanced",
			span: func(p string) string {
				return betweenOf(t, p, `<section class="panel" id="panel-advanced"`, `id="panel-about"`)
			},
			want: []string{
				"sec.pacing",       // how often, and how the wait grows off campus
				"sec.behaviour",    // after a drop, at startup, while up
				"sec.updates",      // the release page, its channel and what the last look found
				"sub.connectivity", // the probe addresses
				"sec.campusRanges", // what counts as on campus
				"sec.advanced",     // the portal address, set once
			},
			why: "the parameters that are set once and then left",
		},
	} {
		span := tab.span(page)
		found := regexp.MustCompile(`<h2 data-i18n="([^"]+)"`).FindAllStringSubmatch(span, -1)
		got := make([]string, 0, len(found))
		for _, m := range found {
			got = append(got, m[1])
		}
		if strings.Join(got, " ") != strings.Join(tab.want, " ") {
			t.Errorf("the %s tab carries %v, want %v (%s)", tab.name, got, tab.want, tab.why)
		}
		if n := strings.Count(span, `<section class="card">`); n != len(tab.want) {
			t.Errorf("the %s tab draws %d cards for the %d groups above", tab.name, n, len(tab.want))
		}
	}

	// The card that holds the readings is still the first one of the tab a reader lands
	// on, and the update result is still next to the switch that produces it.
	if status, accounts := strings.Index(page, `data-i18n="sec.status"`), strings.Index(page, `data-i18n="sub.accounts"`); status < 0 || accounts < 0 || status > accounts {
		t.Error("the readings are no longer the card before the login list")
	}
	if channel, result := strings.Index(page, `id="f-channel"`), strings.Index(page, `id="abUpdate"`); channel < 0 || result < 0 || channel > result {
		t.Error("the update result is no longer in the card that carries the switch and the channel")
	}
}

// TestEveryCardSaysItsNameOnce covers the shape of a card: a head with one
// heading in it, and - where the heading is not enough - one line under it. Two
// headings in one card is the old habit of a subtitle that repeated the card
// around it, and a heading without a key is a title that stops being translated.
func TestEveryCardSaysItsNameOnce(t *testing.T) {
	page := assetOf(t, "index.html")

	opener := `<section class="card">`
	starts := allIndexes(page, opener)
	if len(starts) < 2 {
		t.Fatalf("index.html draws %d cards, so this test reads no group", len(starts))
	}
	mainEnd := strings.Index(page, "</main>")
	if mainEnd < 0 {
		t.Fatal("index.html closes no column of cards, so the last card has no end")
	}

	for i, from := range starts {
		to := mainEnd
		if i+1 < len(starts) {
			to = starts[i+1]
		}
		if to < from {
			t.Fatalf("the card at %d ends before it starts, and the page is read in order", from)
		}
		card := page[from:to]

		headings := strings.Count(card, "<h2")
		if headings != 1 {
			t.Errorf("the card at %d carries %d headings, and a card says what it is about once: %q",
				from, headings, onOneLine(card))
			continue
		}
		if !strings.Contains(card, `<h2 data-i18n="`) {
			t.Errorf("the heading of the card at %d is not drawn from the string table: %q",
				from, onOneLine(card))
		}
		head, heading := strings.Index(card, `class="card-head"`), strings.Index(card, "<h2")
		if head < 0 || head > heading {
			t.Errorf("the card at %d does not put its heading in a card head: head at %d, heading at %d",
				from, head, heading)
		}
		if notes := strings.Count(card, `class="card-note"`); notes > 1 {
			t.Errorf("the card at %d carries %d lines under its heading, and the one line is the note",
				from, notes)
		}
	}

	if cards, heads := len(starts), strings.Count(page, `class="card-head"`); cards != heads {
		t.Errorf("%d cards carry %d heads, so a head is drawn outside a card or a card has two", cards, heads)
	}
}

// TestTheTopLineCarriesTheWholeState covers the header: who the program is, what
// it is doing, how old the reading behind that is, and - folded away - the
// program's own sentence. The age of the reading used to be the last item of the
// readings row; it is on the top line now, once, because it is about the state
// and not about the session.
func TestTheTopLineCarriesTheWholeState(t *testing.T) {
	page := assetOf(t, "index.html")
	header := spanOf(t, page, "<header", "</header>")

	for _, want := range []string{
		`id="statePill"`, `id="stateText"`,
		`id="stChecked"`, `data-i18n="status.checked"`,
		`class="status-detail" id="statusDetail" hidden`, `id="statusDetailText"`,
	} {
		if !strings.Contains(header, want) {
			t.Errorf("the one line at the top does not carry %s", want)
		}
	}

	// Shown once: the readings row below does not name the last check a second
	// time, so a reader cannot see two ages for one reading.
	items := strings.Index(page, `<div class="status-items">`)
	if items < 0 {
		t.Fatal("index.html draws no readings row, so there is nothing for the top line to be apart from")
	}
	for _, once := range []string{`id="stChecked"`, `data-i18n="status.checked"`} {
		if n := strings.Count(page, once); n != 1 {
			t.Errorf("%s is named %d times, so the age of the last check has two homes", once, n)
		}
		if at := strings.Index(page, once); at > items {
			t.Errorf("%s is drawn in the readings row again", once)
		}
	}

	// The notice and the fallback line belong to the card they are about: what used
	// to be a banner across the top of the page is a line inside the status card.
	status := betweenOf(t, page, `<section class="card">`, `data-i18n="sub.accounts"`)
	for _, want := range []string{`id="degradedBanner"`, `id="statusNotice"`, `id="statusNone"`} {
		if !strings.Contains(status, want) {
			t.Errorf("%s is not in the status card, which is the card it is about", want)
		}
	}
	if column, notice := strings.Index(page, "<main"), strings.Index(page, `id="statusNotice"`); notice >= 0 && notice < column {
		t.Errorf("the notice is drawn above the column of cards again (notice at %d, column at %d)", notice, column)
	}
}

// TestTheAccountCardCarriesItsOwnButtons covers where the two buttons that ask
// the program to do something now sit: on the card they ask about, in its head,
// not in a strip of their own at the top of the page. The empty state and the
// button that fills it are one row, so the box that says "no account yet" is
// beside the way out of it.
func TestTheAccountCardCarriesItsOwnButtons(t *testing.T) {
	page := assetOf(t, "index.html")
	// The card after this one is the language picker: the parameters that used to follow
	// the list are in Advanced now, and this test reads the list's own card.
	card := betweenOf(t, page, `data-i18n="sub.accounts"`, `data-i18n="field.language"`)

	list := strings.Index(card, `id="accountList"`)
	if list < 0 {
		t.Fatal("the account card draws no list, so there is nothing for the buttons to be in front of")
	}
	for _, want := range []string{`id="acctSummary"`, `id="btnCheck"`, `id="btnTestFirst"`} {
		at := strings.Index(card, want)
		if at < 0 {
			t.Errorf("%s is not on the account card, which is the card it asks about", want)
			continue
		}
		if at > list {
			t.Errorf("%s sits after the list instead of in the card's head", want)
		}
	}
	if check, test := strings.Index(card, `id="btnCheck"`), strings.Index(card, `id="btnTestFirst"`); check > test {
		t.Errorf("the check for the whole list comes after the test of one account: %d > %d", check, test)
	}
	if warn := strings.Index(card, `id="acctWarn"`); warn < 0 || warn > list {
		t.Errorf("the warning that nothing will be signed in is not above the list it is about: %d, list at %d", warn, list)
	}

	row := regexp.MustCompile(`(?s)<div class="empty-row">.*?</div>`).FindString(card)
	if row == "" {
		t.Fatal("the account card draws no .empty-row, so the empty state and the button that fills it are apart")
	}
	for _, want := range []string{`id="acctEmpty"`, `id="btnAddAccount"`} {
		if !strings.Contains(row, want) {
			t.Errorf("%s is not in the one row that says what the box is for", want)
		}
	}
	if empty, add := strings.Index(row, `id="acctEmpty"`), strings.Index(row, `id="btnAddAccount"`); empty > add {
		t.Errorf("the button comes before the box it fills: %d > %d", empty, add)
	}
	if n := strings.Count(page, `id="acctEmpty"`); n != 1 {
		t.Errorf("the page draws the empty state %d times", n)
	}
}

// TestTheBarOnlySaves covers the bar at the foot of the page after the exit left
// it: the bar is the form's, so it carries the save and the reload and nothing
// else - no exit, and no rule separating one action from another. What brings the
// bar into view comes first, the reload is quiet beside a save that is filled, and
// the save is the last button, because the thing the bar exists for is what the
// eye ends on.
//
// The old bar kept the exit behind a rule so that it could not be hit instead of
// the save. That concern has not gone away, and it is not answered by deleting
// the assertion: it is answered by distance now. The exit is in the About panel,
// one page of settings away from the save, and TestTheExitSitsInAboutWithItsReason
// is where that is held.
func TestTheBarOnlySaves(t *testing.T) {
	page := assetOf(t, "index.html")
	bar := spanOf(t, page, "<footer", "</footer>")

	// The two lines that only say the bar is up, before either button: a reader
	// reads why the bar appeared before what it offers.
	last, lastName := -1, ""
	for _, want := range []string{`id="dirtyBadge"`, `id="toast"`} {
		at := strings.Index(bar, want)
		if at < 0 {
			t.Errorf("the bar does not carry %s", want)
			continue
		}
		if at < last {
			t.Errorf("%s comes before %s, and the bar is read from the left", want, lastName)
		}
		last, lastName = at, want
	}
	for _, want := range []string{`id="btnReload"`, `id="btnSave"`} {
		if at := strings.Index(bar, want); at < last {
			t.Errorf("%s is drawn among the lines that only say the bar is up", want)
		}
	}
	// The reload, then the save: undoing on the left of confirming, the way the two
	// are read.
	if reload, save := strings.Index(bar, `id="btnReload"`), strings.Index(bar, `id="btnSave"`); reload < 0 || save < 0 || reload > save {
		t.Errorf("the reload and the save are not side by side in the order a reader reads them: %d, %d", reload, save)
	}

	// Two buttons and no more: this bar belongs to the form, and the form has one
	// thing to do and one way to undo it.
	buttons := regexp.MustCompile(`<button[^>]*>`).FindAllString(bar, -1)
	if len(buttons) != 2 {
		t.Errorf("the bar draws %d buttons, and it carries the two that belong to the form: %q", len(buttons), buttons)
	}

	button := func(id string) string {
		t.Helper()
		tag := regexp.MustCompile(`<button[^>]*id="` + regexp.QuoteMeta(id) + `"[^>]*>`).FindString(bar)
		if tag == "" {
			t.Fatalf("the bar draws no %s", id)
		}
		return tag
	}
	if save := button("btnSave"); !carriesClass(t, save, "primary") {
		t.Errorf("the save is not the one filled button in the bar: %q", save)
	}
	if reload := button("btnReload"); !carriesClass(t, reload, "ghost") {
		t.Errorf("the reload is not the quiet button beside the save: %q", reload)
	}
	// Nothing is to the right of the save: the button the bar exists for is the one
	// a reader's eye ends on.
	if tail := buttons[len(buttons)-1]; !strings.Contains(tail, `id="btnSave"`) {
		t.Errorf("the bar ends with %q, and the save is what it exists for", tail)
	}

	// The exit is not down here. The bar is drawn only while there is something to
	// save (and while a toast needs a line), so an exit kept in it is an exit a
	// reader reaches by first editing the configuration - which is the one thing a
	// page opened with --settings, with no tray behind it, must not require.
	for _, gone := range []string{`id="btnQuit"`, `class="divider"`} {
		if strings.Contains(bar, gone) {
			t.Errorf("the bar carries %s, and the bar carries what belongs to the form: the save and the reload", gone)
		}
	}
}

// TestTheExitSitsInAboutWithItsReason covers where the exit lives after it left the
// bar: the About panel, one page of settings from the save, behind a line that says
// what pressing it does. Two things are held here - the exit cannot be hit instead
// of the save by a mis-aimed click, and it is reachable on a page with nothing to
// save, which is what a page opened with --settings needs: with no tray behind it,
// the bar at the foot is not drawn until an edit is made, and an exit kept there
// would be an exit nobody could reach without changing the configuration first.
//
// The reason is drawn before the button: a reader meets what the button does before
// the button, and a button that ends the program is not a word to meet unexplained.
func TestTheExitSitsInAboutWithItsReason(t *testing.T) {
	page := assetOf(t, "index.html")
	about := betweenOf(t, page, `id="panel-about"`, "</main>")

	// One exit on the page, and it is in this panel.
	if n := strings.Count(page, `id="btnQuit"`); n != 1 {
		t.Fatalf("the page draws the exit %d times, and one panel holds it", n)
	}
	tag := regexp.MustCompile(`<button[^>]*id="btnQuit"[^>]*>`).FindString(about)
	if tag == "" {
		t.Fatalf("the About panel does not carry the exit, and it is the panel it moved to")
	}
	if !carriesClass(t, tag, "text") || !carriesClass(t, tag, "danger") {
		t.Errorf("the exit is not drawn as a word of its own, apart from the buttons that change a setting: %q", tag)
	}

	// The line that says what it does comes first.
	if regexp.MustCompile(`<p[^>]*data-i18n="about.quit.hint"`).FindString(about) == "" {
		t.Fatal("the About panel does not explain the exit, so the button is a word with no consequence")
	}
	if hint, quit := strings.Index(about, `data-i18n="about.quit.hint"`), strings.Index(about, `id="btnQuit"`); hint > quit {
		t.Errorf("the exit comes before the line that says what it does: %d > %d", hint, quit)
	}

	// And it is not on the panel the save is on: the two actions are a page apart,
	// which is what keeps one of them from being hit instead of the other.
	if strings.Contains(about, `id="btnSave"`) {
		t.Error("the About panel carries the save, so the exit and the save are on one panel again")
	}
}

// TestThePageNamesEveryControlOnce covers the ids: the script reaches the page by
// them and the stylesheet turns the panels on by them, so one name over two
// elements is a control that may be the wrong one. It also pins that there is a
// name at all - a page of anonymous elements is not wired to anything.
func TestThePageNamesEveryControlOnce(t *testing.T) {
	page := assetOf(t, "index.html")

	ids := regexp.MustCompile(`\sid="([^"]+)"`).FindAllStringSubmatch(page, -1)
	if len(ids) == 0 {
		t.Fatal("index.html names no control at all, so this test checked nothing")
	}
	seen := make(map[string]bool, len(ids))
	for _, m := range ids {
		if seen[m[1]] {
			t.Errorf("the page names %q twice, so the script and the stylesheet reach one of the two", m[1])
		}
		seen[m[1]] = true
	}
}

// TestTheTwoThemesDefineTheSameColours covers the pair of themes the stylesheet
// carries: every colour and every shadow a rule uses is defined in both, so a
// rule written once works in both and a colour added to the light page alone is
// caught here rather than by a dark window nobody opened. The layout scale - the
// one width, the four type steps, the six spacing steps - is defined once and
// shared, so a card cannot be padded one way in the light theme and another way
// in the dark.
func TestTheTwoThemesDefineTheSameColours(t *testing.T) {
	css := assetOf(t, "app.css")

	light := regexp.MustCompile(`(?ms)^:root \{.*?^\}`).FindString(css)
	dark := regexp.MustCompile(`(?ms)^@media \(prefers-color-scheme: dark\) \{.*?^\}`).FindString(css)
	if light == "" || dark == "" {
		t.Fatal("app.css draws no light theme or no dark theme, so this test reads nothing")
	}

	for _, token := range []string{
		"--bg", "--surface", "--surface-2", "--surface-3",
		"--border", "--border-strong",
		"--text", "--text-dim", "--text-mute",
		"--accent", "--accent-ink", "--accent-weak",
		"--ok", "--ok-weak", "--warn", "--warn-weak", "--err", "--err-weak",
		"--shadow-1", "--shadow-2", "--shadow-bar",
	} {
		for _, theme := range []struct{ name, block string }{{"light", light}, {"dark", dark}} {
			if !strings.Contains(theme.block, token+":") {
				t.Errorf("the %s theme does not define %s, so a rule that uses it has one answer in one theme only",
					theme.name, token)
			}
		}
	}

	for _, token := range []string{
		"--content-w",
		"--radius", "--radius-sm", "--radius-pill", "--row-line",
		"--fs-xs", "--fs-sm", "--fs-base", "--fs-lg",
		"--sp-1", "--sp-2", "--sp-3", "--sp-4", "--sp-5", "--sp-6",
	} {
		if n := strings.Count(css, token+":"); n != 1 {
			t.Errorf("%s is defined %d times, and a scale defined twice is two scales", token, n)
		}
	}
}
