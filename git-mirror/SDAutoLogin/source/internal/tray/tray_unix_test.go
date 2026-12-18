//go:build (linux || darwin) && !notray

package tray

import (
	"strings"
	"testing"

	"sdautologin/internal/config"
	"sdautologin/internal/i18n"
	"sdautologin/internal/service"
)

// TestTheTooltipSaysWhatTheReaderNeedsAndNothingElse covers the lines the menu shows.
// The tray is built without a session bus here, which is what makes it testable: the
// tooltip is composed from the snapshot and reads nothing else. The portal's own message
// belongs next to a state that says something is wrong - on a session that is up it is
// the portal's chatter - and the rest is said only when it is true: a refusal to move the
// session, a release there is to move to, the address the portal sees this machine as,
// and the result of the internet check.
func TestTheTooltipSaysWhatTheReaderNeedsAndNothingElse(t *testing.T) {
	// The premise of every check below: the wording is in the shared table. A key that
	// is not there reads as itself, and a check comparing a key with a key would pass
	// whatever the tooltip did.
	for _, key := range []string{"app.name", "tray.status", "tray.switchRefused", "tray.clientIP", "tray.internetOk", "tray.internetFail",
		"sit.portalTrouble", "sit.portalTrouble.hint", "sit.offCampusNotInRanges", "sit.offCampus.hint"} {
		if i18n.L(key) == key {
			t.Fatalf("the wording table has no entry for %q, so this test cannot tell a tooltip from a key", key)
		}
	}

	var tray unixTray

	base := tray.tooltip(service.Snapshot{State: service.StateOnline})
	if !strings.HasPrefix(base, i18n.L("app.name")+"\n") {
		t.Errorf("the tooltip does not open with the name of the program: %q", base)
	}
	if !strings.Contains(base, i18n.L("state.online")) {
		t.Errorf("the tooltip does not say the session is up: %q", base)
	}
	if strings.Contains(base, i18n.L("state.offline")) {
		t.Errorf("the tooltip of a session that is up says it is down: %q", base)
	}

	// A failed round is shown in the interface language and not in the service's own
	// English sentence: the reader's next step is what the tooltip is for, and
	// "dial tcp ...: connect: connection refused" is a line for the log.
	failed := tray.tooltip(service.Snapshot{State: service.StateError,
		Message: "portal unreachable at http://10.9.1.3/: dial tcp 10.9.1.3:80: connect: connection refused"})
	if !strings.Contains(failed, i18n.L("sit.portalTrouble")) {
		t.Errorf("the tooltip of a failed round does not say what is wrong: %q", failed)
	}
	if !strings.Contains(failed, i18n.L("sit.portalTrouble.hint")) {
		t.Errorf("the tooltip of a failed round does not say what to do next: %q", failed)
	}
	if strings.Contains(failed, "dial tcp") || strings.Contains(failed, "connection refused") {
		t.Errorf("the tooltip of a failed round carries the program's own error string: %q", failed)
	}
	if strings.Contains(failed, "portal unreachable at") {
		t.Errorf("the tooltip carries the service's sentence instead of the wording of the situation: %q", failed)
	}
	chatty := tray.tooltip(service.Snapshot{State: service.StateOnline, Message: "portal unreachable"})
	if strings.Contains(chatty, "portal unreachable") {
		t.Errorf("the tooltip of a session that is up carries a message that is not an error: %q", chatty)
	}

	refused := tray.tooltip(service.Snapshot{State: service.StateOnline, SwitchRefused: &service.Refusal{Message: "refused"}})
	if !strings.Contains(refused, i18n.L("tray.switchRefused")) {
		t.Errorf("a session the portal would not move is not said to be the reader's to move: %q", refused)
	}
	if strings.Contains(base, i18n.L("tray.switchRefused")) {
		t.Errorf("a tooltip with no refusal in it names one anyway: %q", base)
	}

	release := tray.tooltip(service.Snapshot{State: service.StateOnline, Update: &service.Update{Latest: "v9.9.9", Newer: true}})
	if !strings.Contains(release, "v9.9.9") {
		t.Errorf("a release there is to move to is not named: %q", release)
	}
	current := tray.tooltip(service.Snapshot{State: service.StateOnline, Update: &service.Update{Latest: "v9.9.9"}})
	if strings.Contains(current, "v9.9.9") {
		t.Errorf("a release that is not newer than this program is named anyway: %q", current)
	}

	seen := tray.tooltip(service.Snapshot{
		State:           service.StateOnline,
		ClientIP:        "10.9.1.99",
		InternetChecked: true,
		InternetOK:      true,
	})
	if !strings.Contains(seen, "10.9.1.99") || !strings.Contains(seen, i18n.L("tray.internetOk")) {
		t.Errorf("the tooltip does not say which address the portal sees and that the internet was reached: %q", seen)
	}
	if strings.Contains(seen, i18n.L("tray.internetFail")) {
		t.Errorf("the tooltip of a check that worked says the internet is unreachable: %q", seen)
	}

	// A session that is up but not on the service type its entry puts first says so
	// in the tooltip, and one that fell nowhere says nothing: the line is about a
	// fallback, not about the state being up.
	fell := tray.tooltip(service.Snapshot{State: service.StateOnline, Degraded: true, DegradedTo: "@zgyd", Preferred: ""})
	if !strings.Contains(fell, config.OperatorName("@zgyd")) {
		t.Errorf("the tooltip of a session that fell back does not name where it went: %q", fell)
	}
	if strings.Contains(base, i18n.L("tray.degraded")) {
		t.Errorf("a tooltip with no fallback in it carries the line anyway: %q", base)
	}

	unreachable := tray.tooltip(service.Snapshot{State: service.StateOnline, InternetChecked: true})
	if !strings.Contains(unreachable, i18n.L("tray.internetFail")) {
		t.Errorf("the tooltip does not say the internet check failed: %q", unreachable)
	}
	for _, said := range []string{i18n.L("tray.internetOk"), i18n.L("tray.internetFail")} {
		if strings.Contains(base, said) {
			t.Errorf("a check that has not run is reported as %q: %q", said, base)
		}
	}
}

// TestTheTooltipTellsTheTwoAwayRoundsApart is UX-02 as the tray sees it. The state word
// alone said "cannot reach the portal" for a machine whose portal was answering, so the
// tooltip of that machine named a fault it did not have. The two away rounds have to
// read differently, both in the interface language, and the one whose portal answered
// may not claim otherwise.
func TestTheTooltipTellsTheTwoAwayRoundsApart(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.LangAuto) })

	for _, lang := range []i18n.Lang{i18n.LangZH, i18n.LangEN} {
		i18n.SetLang(lang)

		var tray unixTray
		down := tray.tooltip(service.Snapshot{State: service.StateOffCampus,
			Message: "not on the campus network: the portal at http://10.9.1.3/ did not answer (dial tcp 10.9.1.3:80: connect: no route to host), checking again in 11s"})
		outOfRanges := tray.tooltip(service.Snapshot{State: service.StateOffCampus,
			Message: "not on the campus network: no address this machine would reach the portal from is in the campus ranges (203.0.113.0/24), checking again in 11s"})

		if down == outOfRanges {
			t.Errorf("%s: both away rounds read the same: %q", lang, down)
		}
		if !strings.Contains(outOfRanges, i18n.L("sit.offCampusNotInRanges")) {
			t.Errorf("%s: the tooltip of a machine whose portal answered does not say so: %q", lang, outOfRanges)
		}
		for _, claim := range []string{"无法连到门户", "连不到门户", "Cannot reach the portal"} {
			if strings.Contains(outOfRanges, claim) {
				t.Errorf("%s: the tooltip claims %q for a machine whose portal answered: %q", lang, claim, outOfRanges)
			}
		}
		if strings.Contains(down, "did not answer") || strings.Contains(outOfRanges, "dial tcp") {
			t.Errorf("%s: the tooltip carries the service's own sentence: %q / %q", lang, down, outOfRanges)
		}
	}
}
