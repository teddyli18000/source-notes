package webui_test

// The page's own behaviour where it is about wording: what it says when a language is
// changed, what it leaves out of the readings before there is anything to read, and how
// the header names the two things it carries. The readings are the first card of the
// column now - the full-width strip between the header and the settings is gone - and
// what this file holds is the wording of that card, not the shape around it.
//
// These live here rather than beside the page because what they hold is the wording's
// half of each answer - the keys, the two languages, and which of the page's lines is
// allowed to say what. The rest of the page is held by its own test in internal/webui.

import (
	"regexp"
	"strings"
	"testing"

	"sdautologin/internal/i18n"
)

// jsFunction returns one top-level function of app.js, from its line to the closing brace
// in the first column. There is no JavaScript engine in this build and none is vendored
// for the tests, so what is pinned is the reach of the function and the wording it uses.
func jsFunction(t *testing.T, script, name string) string {
	t.Helper()

	pattern := regexp.MustCompile("(?ms)^(?:async )?function " + regexp.QuoteMeta(name) + "\\([^)]*\\) \\{.*?^\\}")
	found := pattern.FindString(script)
	if found == "" {
		t.Fatalf("app.js has no function %s", name)
	}
	return found
}

// TestTheLanguageIsSavedOnItsOwn covers A-2 on the page's side. The picker used to go
// through the save of the whole configuration, which is refused as a whole: on a first run
// - no account in the list yet - the language could not be changed at all, so a reader
// whose page opened in a language they did not read had no way of saying so.
//
// The page now posts the one action that writes nothing else, and its answer says both
// what is showing and what the whole configuration still needs.
func TestTheLanguageIsSavedOnItsOwn(t *testing.T) {
	script := assetOf(t, "app.js")
	switchBody := jsFunction(t, script, "switchLanguage")

	for _, want := range []string{
		// The action, the setting it stores, and the answer for a request it refused.
		`action: "setLanguage"`,
		"res.data.langSetting",
		`toastRefusal(res, "err.badRequest")`,
	} {
		if !strings.Contains(switchBody, want) {
			t.Errorf("switchLanguage does not carry %s, so the language is not the one thing it saves:\n%s",
				want, switchBody)
		}
	}
	// What the reader is told afterwards: that the language moved, and - when the rest of
	// the form would still be refused - that the rest is what is left.
	for _, key := range []string{"msg.langSaved", "msg.langSavedPendingRest"} {
		if _, _, ok := i18n.Both(key); !ok {
			t.Errorf("the string table has no %q, which the language switch answers with", key)
		}
		if !strings.Contains(switchBody, `t("`+key+`")`) {
			t.Errorf("switchLanguage does not say %q, so the two answers cannot be told apart", key)
		}
	}
	// It no longer saves the whole configuration on the way: that save is refused as a
	// whole, and it is what left a first run unable to change the language.
	if strings.Contains(switchBody, "submit(") {
		t.Errorf("switchLanguage still saves the whole configuration, which is refused as a whole:\n%s", switchBody)
	}
	// A refitted picker is a claim about the page: it goes back to the language that is
	// showing rather than staying on the value that was refused.
	if !strings.Contains(switchBody, "showLanguageSetting()") {
		t.Errorf("switchLanguage does not put the picker back on the language that is showing:\n%s", switchBody)
	}
}

// TestTheStripSaysWhatItHasNotReadYet covers A-4. The first screen used to be seven items
// of "-", which says nothing about anything; an unknown item is now left out, and one line
// stands in for the row while every one of them is unknown. The row is the readings of
// the status card, and the line is hidden there until the script decides otherwise.
func TestTheStripSaysWhatItHasNotReadYet(t *testing.T) {
	page := assetOf(t, "index.html")
	for _, want := range []string{`id="statusNone"`, `data-i18n="status.noneYet"`} {
		if !strings.Contains(page, want) {
			t.Errorf("index.html has no %s, so a strip with no readings in it has nothing to say", want)
		}
	}
	// Drawn by the script alone, and hidden until it does: a line in the markup would be
	// there before anything has been asked.
	tag := regexp.MustCompile(`<p class="status-none"[^>]*>`).FindString(page)
	if tag == "" || !strings.Contains(tag, "hidden") {
		t.Errorf("the stand-in line is not hidden until it is needed: %q", tag)
	}

	if zh, en, ok := i18n.Both("status.noneYet"); !ok || strings.TrimSpace(zh) == "" || strings.TrimSpace(en) == "" {
		t.Errorf("the stand-in line is not written in both languages: zh=%q en=%q", zh, en)
	}

	draw := jsFunction(t, assetOf(t, "app.js"), "renderStatus")
	for _, want := range []string{"hideUnknownReadings()", `$("statusNone").hidden`} {
		if !strings.Contains(draw, want) {
			t.Errorf("renderStatus does not carry %s, so the strip is a row of dashes again:\n%s", want, draw)
		}
	}
}

// TestTheVersionIsWrittenInOnePlace is A-6 from the other side. The header line used to
// glue the platform onto the version - "v1.3.0-rc.2 - Linux" read as a version that had
// been cut off - and the round that fixed the separator left the pair in two places at
// once: the head of the page and About both carried `id="version"` and `id="platform"`,
// with a second pair of nodes behind them, and the two could disagree.
//
// What is held here is the end of that: one copy of each, in About, and each one a row
// with its own label, so the version can no longer be read as a truncated version with a
// platform stuck to it. The head of the page is the title of the section and says nothing
// about this copy.
func TestTheVersionIsWrittenInOnePlace(t *testing.T) {
	page := assetOf(t, "index.html")

	// One copy each, and it is the pair About draws.
	for _, gone := range []string{`id="platform"`, `id="version"`} {
		if strings.Contains(page, gone) {
			t.Errorf("the page still carries %s: this copy's version and platform are stated once, in About", gone)
		}
	}
	for _, want := range []string{`id="abVersion"`, `id="abPlatform"`} {
		if n := strings.Count(page, want); n != 1 {
			t.Errorf("%s appears %d times, and the page states this copy's version and platform once", want, n)
		}
	}

	// Each is a row of its own, named by its own label: the two are not a line of text
	// that can be read as one truncated string.
	for _, row := range []struct{ label, field string }{
		{`data-i18n="about.version"`, `id="abVersion"`},
		{`data-i18n="about.platform"`, `id="abPlatform"`},
	} {
		at, field := strings.Index(page, row.label), strings.Index(page, row.field)
		if at < 0 || field < 0 {
			t.Errorf("the page draws no %s row, so the two facts are not told apart by a label", row.label)
			continue
		}
		if gap := field - at; gap < 0 || gap > 200 {
			t.Errorf("%s is not the label the row carrying %s begins with (they are %d bytes apart)", row.label, row.field, gap)
		}
	}

	// And the script writes each of them once, from the one place that knows the answer:
	// a lookup for a node the page no longer draws would be a null at boot.
	script := assetOf(t, "app.js")
	for _, write := range []string{`$("abVersion").textContent`, `$("abPlatform").textContent`} {
		if n := strings.Count(script, write); n != 1 {
			t.Errorf("app.js writes %s %d times, want the one boot write", write, n)
		}
	}
	for _, gone := range []string{`$("version")`, `$("platform")`} {
		if strings.Contains(script, gone) {
			t.Errorf("app.js still looks up %s, which the page no longer draws: that lookup is a null at boot", gone)
		}
	}
}

// TestTheSaveIsGreyedForWhatThePageHasJudged covers A-5. A value outside the range used to
// be reported after the save was asked for; the page now reads the bounds off the box on
// the way out of it, says what the program would have said, and holds the save button
// until it is fixed. The program's own check is unchanged: what the page lets through is
// still refused by the server.
func TestTheSaveIsGreyedForWhatThePageHasJudged(t *testing.T) {
	script := assetOf(t, "app.js")

	for _, want := range []string{
		"function saveable()",
		"btn.disabled = blocked",
		`t("msg.saveBlocked")`,
		`addEventListener("blur", revalidate)`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("app.js does not carry %s, so a value outside its range is reported only after a save", want)
		}
	}
	if _, _, ok := i18n.Both("msg.saveBlocked"); !ok {
		t.Error("the greyed save button has no wording saying what it is greyed for")
	}
	// The message under the box is the program's own key for that field: an early check
	// with wording of its own would tell the reader two things about one value.
	for _, key := range []string{
		"err.intervalTooSmall", "err.intervalTooLarge",
		"err.timeoutTooSmall", "err.timeoutTooLarge",
		"err.offCampusTooSmall", "err.offCampusTooLarge",
		"err.preferredMoveLimitInvalid",
		"err.urlInvalid", "err.probeInvalid", "err.cidrInvalid",
	} {
		if !strings.Contains(script, "\""+key+"\"") {
			t.Errorf("app.js does not answer %q, so a value the program would refuse is let through", key)
		}
	}
}
