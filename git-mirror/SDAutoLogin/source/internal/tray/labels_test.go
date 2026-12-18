package tray

import (
	"os"
	"strings"
	"testing"

	"sdautologin/internal/config"
	"sdautologin/internal/i18n"
	"sdautologin/internal/service"
)

// TestTheStatusLineFollowsTheInterfaceLanguage covers the line the menu shows
// the session in. A tick words it from the snapshot and a change of language
// words it again from the last one, so the wording has to be one function: two
// copies is how the line a click rewrites and the line a tick writes drift apart.
func TestTheStatusLineFollowsTheInterfaceLanguage(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.LangAuto) })

	snap := service.Snapshot{State: service.StateOnline}
	zh := ""
	for _, lang := range []i18n.Lang{i18n.LangZH, i18n.LangEN} {
		i18n.SetLang(lang)
		want := i18n.Lf("tray.status", stateLabel(service.StateOnline))
		got := statusLine(snap)
		if got != want {
			t.Errorf("%s: statusLine = %q, want %q", lang, got, want)
		}
		if lang == i18n.LangZH {
			zh = got
			continue
		}
		if got == zh {
			t.Errorf("the status line reads %q in both languages", got)
		}
	}
}

// TestEveryStateHasWordsOfItsOwn covers the name of a state in the menu and in the
// tooltip. The wording comes from the shared table by a key built from the state code, so
// a state whose key was misspelled or left out would put a key like "state.loggingIn" in
// front of the reader, and a state that fell through to another one's key would say the
// session is in a state it is not.
func TestEveryStateHasWordsOfItsOwn(t *testing.T) {
	states := []service.State{
		service.StateUnknown,
		service.StateOnline,
		service.StateOffline,
		service.StateLoggingIn,
		service.StateError,
		service.StateNotKnown,
		// The state a machine is in when the portal did not answer, or when its
		// address is outside the campus ranges.
		service.StateOffCampus,
	}

	seen := map[string]service.State{}
	for _, st := range states {
		label := stateLabel(st)
		if label == "" || strings.HasPrefix(label, "state.") {
			t.Errorf("stateLabel(%v) = %q, which is the key rather than words", st, label)
			continue
		}
		if other, ok := seen[label]; ok {
			t.Errorf("%v and %v are both named %q", other, st, label)
		}
		seen[label] = st
	}
	if len(seen) != len(states) {
		t.Errorf("%d states are named with %d names, so one of them is read as another", len(states), len(seen))
	}
}

// TestTheFallbackLineNamesBothServiceTypes covers the tooltip line of a session
// that is up on a service type other than the first one of its entry. The values
// are the point of the line - which way the session went - so both are named, and
// the line is empty for a session with nothing to say: a tooltip that always
// carried it would tell a reader their session fell back when it never did.
//
// The campus network is the empty suffix, so both directions are covered: a
// fallback off it, and one back onto it. A line built from a non-empty value only
// would say nothing about the second, which is the usual one.
func TestTheFallbackLineNamesBothServiceTypes(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.LangAuto) })

	for _, snap := range []service.Snapshot{
		{State: service.StateOnline},
		{State: service.StateOffline},
		{State: service.StateOffCampus},
		{State: service.StateOnline, PreferredISP: "@cucc", MoveToPreferred: true},
	} {
		if line := degradedLine(snap); line != "" {
			t.Errorf("%v: a session that is where its entry puts it says %q", snap.State, line)
		}
	}

	for _, c := range []struct {
		what     string
		snap     service.Snapshot
		on       string
		fellFrom string
	}{
		{
			what:     "off the campus network onto an operator",
			snap:     service.Snapshot{State: service.StateOnline, Degraded: true, DegradedTo: "@zgyd"},
			on:       config.OperatorName("@zgyd"),
			fellFrom: config.OperatorName(""),
		},
		{
			what:     "onto the campus network from an operator",
			snap:     service.Snapshot{State: service.StateOnline, Degraded: true, Preferred: "@ctc"},
			on:       config.OperatorName(""),
			fellFrom: config.OperatorName("@ctc"),
		},
	} {
		// The premise: the two service types are named, and named differently, so a
		// line that swapped them could not pass below.
		if c.on == "" || c.fellFrom == "" || c.on == c.fellFrom {
			t.Fatalf("%s: the test needs two names, got on=%q from=%q", c.what, c.on, c.fellFrom)
		}

		line := degradedLine(c.snap)
		if !strings.HasPrefix(line, "\n") {
			t.Errorf("%s: the line does not start a line of its own: %q", c.what, line)
		}

		// Said in the language of the interface: one wording serving both would be a
		// Chinese tooltip reading English.
		i18n.SetLang(i18n.LangZH)
		zh := degradedLine(c.snap)
		i18n.SetLang(i18n.LangEN)
		en := degradedLine(c.snap)
		if zh == en {
			t.Errorf("%s: the line reads %q in both languages", c.what, zh)
		}
		// Both names, each in its own place: the wording says where the session is
		// first and what it fell from second, so a line that named the pair the wrong
		// way round would still carry both words and still say the opposite thing.
		for _, reading := range []struct {
			lang i18n.Lang
			got  string
		}{{i18n.LangZH, zh}, {i18n.LangEN, en}} {
			wordingZH, wordingEN, ok := i18n.Both("tray.degraded")
			if !ok {
				t.Fatal("the wording table has no tray.degraded")
			}
			wording := wordingEN
			if reading.lang == i18n.LangZH {
				wording = wordingZH
			}
			want := "\n" + strings.ReplaceAll(strings.ReplaceAll(wording, "{0}", c.on), "{1}", c.fellFrom)
			if reading.got != want {
				t.Errorf("%s, %s: the line is %q, want %q", c.what, reading.lang, reading.got, want)
			}
		}
	}
}

// TestTheMenuLineNamesTheSituation is R-2 in the menu: the four readings a reader has to
// be able to tell apart - away from the campus network, the portal in trouble, nothing
// configured, the session up - must not share a line. The menu is the surface the tray
// user reads without opening the settings page at all.
func TestTheMenuLineNamesTheSituation(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.LangAuto) })

	for _, lang := range []i18n.Lang{i18n.LangZH, i18n.LangEN} {
		i18n.SetLang(lang)

		readings := map[string]service.Snapshot{
			"on the campus network, signed in": {State: service.StateOnline},
			"away from the campus network": {State: service.StateOffCampus,
				Message: "not on the campus network: no address this machine would reach the portal from is in the campus ranges (203.0.113.0/24)"},
			"the portal is in trouble": {State: service.StateError,
				Message: "portal unreachable at http://10.9.1.3/: dial tcp 10.9.1.3:80: connect: connection refused"},
			"nothing is configured": {State: service.StateError, Message: "no account configured, open the settings window"},
		}
		seen := map[string]string{}
		for what, snap := range readings {
			line := statusLine(snap)
			if other, ok := seen[line]; ok {
				t.Errorf("%s: %q and %q share the menu line %q", lang, other, what, line)
			}
			seen[line] = what
			if strings.Contains(line, "Message") || strings.Contains(line, "dial tcp") {
				t.Errorf("%s: the menu line of %q carries the program's own sentence: %q", lang, what, line)
			}
		}
		if len(seen) != 4 {
			t.Errorf("%s: %d different menu lines for four readings", lang, len(seen))
		}
	}
}

// TestTheFellBackNoticeNamesBothEnds is R-8's notification: one line, sent when the
// session arrives on a service type other than the first one of its entry, naming where
// it landed and where its entry would have put it. It is the one place the word "fell
// back" is earned, since the persistent lines say the fact alone.
func TestTheFellBackNoticeNamesBothEnds(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.LangAuto) })

	if line := fellBackNotice(service.Snapshot{State: service.StateOnline}); line != "" {
		t.Errorf("a session on the preferred service type says %q", line)
	}

	snap := service.Snapshot{State: service.StateOnline, Degraded: true, DegradedTo: "", Preferred: "@ctc"}
	zhLine, enLine := "", ""
	for _, lang := range []i18n.Lang{i18n.LangZH, i18n.LangEN} {
		i18n.SetLang(lang)
		line := fellBackNotice(snap)
		if lang == i18n.LangZH {
			zhLine = line
			continue
		}
		enLine = line
	}
	if zhLine == enLine {
		t.Errorf("the notice reads %q in both languages", zhLine)
	}
	// Both ends named, in the order the wording puts them: the campus network (the empty
	// suffix) first as where it is, then the operator its entry puts first.
	// The wording itself, substituted the way the two surfaces substitute it, computed
	// in the language it is checked in.
	i18n.SetLang(i18n.LangZH)
	wantZH := strings.ReplaceAll(strings.ReplaceAll(i18n.L("balloon.fellBack"), "{0}", config.OperatorName("")), "{1}", config.OperatorName("@ctc"))
	if zhLine != wantZH {
		t.Errorf("the notice is %q, want %q", zhLine, wantZH)
	}
	for _, name := range []string{config.OperatorName(""), config.OperatorName("@ctc")} {
		if !strings.Contains(enLine, name) {
			t.Errorf("%q does not name %q", enLine, name)
		}
	}
}

// TestBothTraysSayTheTwoNewThings holds the wiring of R-8 and R-7 in both trays. Neither
// has a GUI here (the Linux tray is built without a session bus, and the Windows one is
// not built at all on this machine), so what is pinned is that each tray asks the shared
// wording for the two lines and sends them: the fell-back notice when the session arrives
// on a service type that is not the first one of its entry, and the reload refusal when a
// click on "reload config" fails. Deleting either call is what this test is for; the
// wording itself is checked above.
func TestBothTraysSayTheTwoNewThings(t *testing.T) {
	for _, file := range []string{"tray_unix.go", "tray_windows.go"} {
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("reading %s: %v", file, err)
		}
		text := string(source)

		// The fell-back notice: sent on the transition, and only on it, so a session that
		// stays where it is does not notify every tick.
		// The case itself, not merely the words in it: a branch disabled with a constant
		// keeps every string this line would look for.
		for _, want := range []string{"case degraded && !previousDegraded:", "fellBackNotice(s)", "lastDegraded"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s no longer carries %q: the session arriving on a service type that is not the first one of its entry is not said", file, want)
			}
		}
		// A reload click that failed: said on screen, not only in the log (R-7). The
		// Windows tray answers it with a message box; the Unix one with a notification.
		if !strings.Contains(text, `i18n.L("err.loadFailed")`) {
			t.Errorf("%s says nothing when a reload click fails, so the reader sees nothing", file)
		}
	}
	// The reload refusal is the actionable one, so what the trays show is the wording that
	// names the file and the way back (checked as values in internal/webui).
	if i18n.L("err.loadFailed") == "err.loadFailed" {
		t.Fatal("the table holds no err.loadFailed, so this test cannot tell a wording from a key")
	}
}
