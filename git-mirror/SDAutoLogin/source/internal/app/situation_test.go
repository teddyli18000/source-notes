package app

import (
	"os"
	"strings"
	"testing"

	"sdautologin/internal/i18n"
	"sdautologin/internal/service"
)

// awayPortalDown, awayNotInRanges and so on are the sentences the service writes into
// a snapshot, quoted as it writes them. They are the input of everything below: the
// wording a reader is shown is chosen from the snapshot alone, and the only trace of
// why the round did not read the session is that one English line.
const (
	awayPortalDown    = "not on the campus network: the portal at http://10.9.1.3/ did not answer (dial tcp 10.9.1.3:80: connect: no route to host), checking again in 11s"
	awayNotInRanges   = "not on the campus network: no address this machine would reach the portal from is in the campus ranges (203.0.113.0/24), checking again in 11s"
	awayBothHalves    = "not on the campus network: the portal at http://10.9.1.3/ did not answer (dial tcp 10.9.1.3:80: connect: no route to host), and no address this machine would reach the portal from is in the campus ranges, checking again in 11s"
	portalUnreachable = "portal unreachable at http://10.9.1.3/: dial tcp 10.9.1.3:80: connect: connection refused"
	sessionUnreadable = "session state unknown: online_list for client ip \"\" returned http 404, leaving the session state unknown"
	noAccount         = "no account configured, open the settings window"
	noPassword        = "the account has no password, open the settings window"
	autoLoginOff      = "auto login is disabled"
	refusedAccount    = "s1234567 (China Mobile) was refused: wrong account or password"
)

// TestSituationReadsTheServicesOwnSentence holds the choice of wording to the snapshot:
// the same state is two different facts, and which one it is has to be read off the one
// line the service writes. A case that fell through to the wrong situation would send
// the reader to look at a portal that is answering, or at ranges that are right.
func TestSituationReadsTheServicesOwnSentence(t *testing.T) {
	for _, c := range []struct {
		what     string
		snap     service.Snapshot
		wantWord string
		wantNext string
	}{
		{
			what:     "away, the portal did not answer",
			snap:     service.Snapshot{State: service.StateOffCampus, Message: awayPortalDown},
			wantNext: "sit.offCampus.hint",
		},
		{
			// Both halves failed: the portal is the harder one, and the state's word
			// already says it.
			what:     "away, both halves said so",
			snap:     service.Snapshot{State: service.StateOffCampus, Message: awayBothHalves},
			wantNext: "sit.offCampus.hint",
		},
		{
			what:     "away, the portal answered and the address is outside the ranges",
			snap:     service.Snapshot{State: service.StateOffCampus, Message: awayNotInRanges},
			wantWord: "sit.offCampusNotInRanges",
			wantNext: "sit.offCampusNotInRanges.hint",
		},
		{
			what:     "on the campus network while the portal does not answer",
			snap:     service.Snapshot{State: service.StateError, Message: portalUnreachable},
			wantWord: "sit.portalTrouble",
			wantNext: "sit.portalTrouble.hint",
		},
		{
			what:     "the portal answered without a session in it",
			snap:     service.Snapshot{State: service.StateNotKnown, Message: sessionUnreadable},
			wantWord: "sit.portalUnreadable",
			wantNext: "sit.portalUnreadable.hint",
		},
		{
			what:     "nothing to sign in with",
			snap:     service.Snapshot{State: service.StateError, Message: noAccount},
			wantWord: "sit.notConfigured",
			wantNext: "sit.notConfigured.hint",
		},
		{
			what:     "an account without a password",
			snap:     service.Snapshot{State: service.StateError, Message: noPassword},
			wantWord: "sit.notConfigured",
			wantNext: "sit.notConfigured.hint",
		},
		{
			what:     "an account the portal refused",
			snap:     service.Snapshot{State: service.StateError, Message: refusedAccount},
			wantWord: "sit.problem",
			wantNext: "sit.problem.hint",
		},
		{
			what:     "automatic login turned off",
			snap:     service.Snapshot{State: service.StateOffline, Message: autoLoginOff},
			wantNext: "sit.autoLoginOff.hint",
		},
		{
			what: "a session that is up",
			snap: service.Snapshot{State: service.StateOnline, Message: "signed in as s1234567 at 09:00"},
		},
		{
			what: "nothing read yet",
			snap: service.Snapshot{State: service.StateUnknown},
		},
	} {
		word, next := Situation(c.snap)
		if word != c.wantWord || next != c.wantNext {
			t.Errorf("%s: Situation = (%q, %q), want (%q, %q)", c.what, word, next, c.wantWord, c.wantNext)
		}
	}
}

// TestTheSituationMarkersAreWhatTheServiceStillWrites holds the fragments above to the
// packages that write them. They are read out of one package by another, which is the
// one coupling this design has; a rewording over there has to fail here, where the
// consequence is visible, and not in front of a reader whose next step is then wrong.
func TestTheSituationMarkersAreWhatTheServiceStillWrites(t *testing.T) {
	for marker, dir := range serviceWording {
		// Every file of the package, not one of them: which file holds a sentence is a
		// layout decision, and a guard that fails when the package is split is a guard
		// that gets edited instead of read.
		entries, err := os.ReadDir(joinPath(dir))
		if err != nil {
			t.Fatalf("reading %s: %v", dir, err)
		}
		var source strings.Builder
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			data, err := os.ReadFile(joinPath(dir + "/" + name))
			if err != nil {
				t.Fatalf("reading %s/%s: %v", dir, name, err)
			}
			source.Write(data)
		}
		if !strings.Contains(source.String(), marker) {
			t.Errorf("%s no longer writes %q, which is how a situation is recognised: the wording a reader is shown is now chosen by a fragment nobody writes", dir, marker)
		}
	}
	if len(serviceWording) != 6 {
		t.Errorf("%d markers are checked, want the six the situations read", len(serviceWording))
	}
}

// joinPath is the path as this package sees it: the sources read above are the
// neighbours of internal/app.
func joinPath(path string) string {
	return "../" + strings.TrimPrefix(path, "internal/")
}

// TestTheTwoAwayRoundsAreToldApartAndNeitherContradictsItself is UX-02: the state word
// and the notice used to make one claim for two facts, so a machine whose portal
// answered was told the portal could not be reached while the line under it said the
// opposite. Each away round has to say something true of itself, and the two have to
// read differently.
func TestTheTwoAwayRoundsAreToldApartAndNeitherContradictsItself(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.LangAuto) })

	for _, lang := range []i18n.Lang{i18n.LangZH, i18n.LangEN} {
		i18n.SetLang(lang)

		downWord, downNext := SituationLine(service.Snapshot{State: service.StateOffCampus, Message: awayPortalDown})
		rangeWord, rangeNext := SituationLine(service.Snapshot{State: service.StateOffCampus, Message: awayNotInRanges})

		if downWord == rangeWord || downNext == rangeNext {
			t.Errorf("%s: the two away rounds read the same: %q / %q", lang, downWord, rangeWord)
		}
		// The portal answered, so nothing shown may say it cannot be reached - in either
		// language, in either line.
		for _, text := range []string{rangeWord, rangeNext} {
			for _, claim := range []string{"无法连到门户", "连不到门户", "cannot reach the portal", "Cannot reach the portal"} {
				if strings.Contains(text, claim) {
					t.Errorf("%s: a round whose portal answered is shown %q, which claims the portal could not be reached", lang, text)
				}
			}
		}
		// And it has to say what it is instead, so the reader looks at the ranges.
		if !strings.Contains(rangeWord+rangeNext, "网段") && !strings.Contains(rangeWord+rangeNext, "range") {
			t.Errorf("%s: the away round that is about the ranges does not name them: %q / %q", lang, rangeWord, rangeNext)
		}
		// The other half stays the honest one it was: the portal did not answer.
		if !strings.Contains(downWord, "门户") && !strings.Contains(downWord, "portal") {
			t.Errorf("%s: the away round whose portal did not answer does not name the portal: %q", lang, downWord)
		}
	}
}

// TestTheFourReadingsAreFourDifferentLines is R-2: a reader looking at the strip has to
// be able to tell "away from the campus network", "the portal is in trouble", "nothing
// is configured" and "the session is up" apart. Four situations that share a line are
// four situations the reader cannot act on differently.
func TestTheFourReadingsAreFourDifferentLines(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.LangAuto) })

	for _, lang := range []i18n.Lang{i18n.LangZH, i18n.LangEN} {
		i18n.SetLang(lang)

		readings := map[string]service.Snapshot{
			"on the campus network, signed in": {State: service.StateOnline},
			"away from the campus network":     {State: service.StateOffCampus, Message: awayNotInRanges},
			"the portal is in trouble":         {State: service.StateError, Message: portalUnreachable},
			"nothing is configured":            {State: service.StateError, Message: noAccount},
		}
		seen := map[string]string{}
		for what, snap := range readings {
			word, next := SituationLine(snap)
			line := word
			if next != "" {
				line += " | " + next
			}
			if other, ok := seen[line]; ok {
				t.Errorf("%s: %q and %q are shown the same line: %q", lang, other, what, line)
			}
			seen[line] = what
			if strings.TrimSpace(word) == "" {
				t.Errorf("%s: %q has no word of its own", lang, what)
			}
		}
		if len(seen) != 4 {
			t.Errorf("%s: %d different readings for four situations", lang, len(seen))
		}
	}
}

// TestThePayloadCarriesTheSituationKeys is the other half of the page's contract: the
// strip localises the payload itself, so what travels is the key and not a sentence in
// the language the program happened to be started in.
func TestThePayloadCarriesTheSituationKeys(t *testing.T) {
	away := statusPayload(service.Snapshot{State: service.StateOffCampus, Message: awayNotInRanges})
	if away.SituationWord != "sit.offCampusNotInRanges" {
		t.Errorf("the payload carries situationWord=%q, want sit.offCampusNotInRanges", away.SituationWord)
	}
	if away.SituationNext != "sit.offCampusNotInRanges.hint" {
		t.Errorf("the payload carries situationNext=%q, want its next step", away.SituationNext)
	}
	// A session that is up has no situation of its own, and the page falls back to the
	// state's word: the payload has to leave both empty for it, not fill them in.
	for _, empty := range []apiStatus{
		statusPayload(service.Snapshot{State: service.StateOnline}),
		statusPayload(service.Snapshot{State: service.StateUnknown}),
	} {
		if empty.SituationWord != "" || empty.SituationNext != "" {
			t.Errorf("%s carries a situation (%q, %q) and has none", empty.State, empty.SituationWord, empty.SituationNext)
		}
	}
	// The same sentence the service writes must not reach the page as the reader's line:
	// the state's own message still travels, for the fold under it, and it is the one
	// that carries the parser's and the network's own words.
	if !strings.Contains(away.Message, "no address this machine would reach the portal from is in the campus ranges") {
		t.Errorf("the payload dropped the program's own sentence: %q", away.Message)
	}
}
