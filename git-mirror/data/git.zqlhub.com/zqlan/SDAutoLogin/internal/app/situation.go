package app

import (
	"strings"

	"sdautologin/internal/i18n"
	"sdautologin/internal/service"
)

// The situations are finer than the state the session is in, and they exist because
// one state word was making a claim for two different facts. A machine the gate
// judged away from the campus network is either a machine carried out of the
// building or a portal that does not answer while the machine is still inside it,
// and the reader's next step is different in each; a state saying "the portal cannot
// be reached" for both sent the second reader to look for a fault that is not there.
// So each situation carries the word the status strip and the menu are shown with,
// and the one line that says what to do next.
const (
	// SituationNotConfigured is nothing that could sign in: no account at all, or an
	// account without a password. It is a fact about the configuration, not the network.
	SituationNotConfigured = "notConfigured"
	// SituationOffCampusNotInRanges is the gate's second half saying no while the
	// portal answered: this machine's addresses are outside the ranges the
	// configuration names, so the ranges are what to look at.
	SituationOffCampusNotInRanges = "offCampusNotInRanges"
	// SituationPortalTrouble is this machine being judged inside the campus network
	// while the portal does not answer: the portal's own fault, with the failure wait.
	SituationPortalTrouble = "portalTrouble"
	// SituationPortalUnreadable is the portal answering without saying anything usable
	// about the session - a page in maintenance, or one that changed shape.
	SituationPortalUnreadable = "portalUnreadable"
	// SituationAutoLoginOff is a session that is down with nothing to sign it in
	// again, because the reader turned automatic login off.
	SituationAutoLoginOff = "autoLoginOff"
	// SituationProblem is a round that failed for a reason of its own - an account the
	// portal refused, a sign-in that could not be completed. It says nothing about
	// where this machine is.
	SituationProblem = "problem"
)

// situationWording is the wording of each situation: the word and the next step,
// both as keys of the string table, so the page and the tray cannot word them
// differently. An empty word means the state's own word says it already.
var situationWording = map[string]struct{ word, next string }{
	SituationNotConfigured:        {"sit.notConfigured", "sit.notConfigured.hint"},
	SituationOffCampusNotInRanges: {"sit.offCampusNotInRanges", "sit.offCampusNotInRanges.hint"},
	SituationPortalTrouble:        {"sit.portalTrouble", "sit.portalTrouble.hint"},
	SituationPortalUnreadable:     {"sit.portalUnreadable", "sit.portalUnreadable.hint"},
	SituationAutoLoginOff:         {"", "sit.autoLoginOff.hint"},
	SituationProblem:              {"sit.problem", "sit.problem.hint"},
}

// awayHint is the next step of a machine that is away because the portal did not
// answer, which is also the state's own word: it is not a situation of its own.
const awayHint = "sit.offCampus.hint"

// The sentence the service writes into the snapshot is English, unstructured and
// meant for the log; what a reader is shown is the situations above. These are the
// fragments of that sentence each situation is recognised by, and serviceWording
// below holds them to the packages that write them: a rewording there fails a test
// here, where it is read, instead of in front of a reader whose next step would then
// be the wrong one.
//
// wordNotInRanges is the half the campus ranges answer, and its subject is the way this
// machine goes to the portal and not the machine: the criterion asks which address the
// portal is reached over, and a machine can hold an address inside the ranges without
// reaching the portal over it.
const (
	wordPortalDown    = "did not answer"
	wordNotInRanges   = "no address this machine would reach the portal from is in the campus ranges"
	wordPortalUnreach = "portal unreachable"
	wordNoAccount     = "no account configured"
	wordNoPassword    = "the account has no password"
	wordAutoLoginOff  = "auto login is disabled"
)

// serviceWording is the prose of the service and of the portal client, as the
// fragments above read it. It is a list and not a call so that a test can check the
// two packages still write these sentences.
// The value is the package the sentence is written in, not the file: which file inside
// a package holds it is a layout decision that changes whenever the package is split,
// and a guard that fails on a split teaches people to edit the guard instead of
// reading it. A rewording still fails, which is what this is for.
var serviceWording = map[string]string{
	wordPortalDown:    "internal/service",
	wordNotInRanges:   "internal/service",
	wordPortalUnreach: "internal/portal",
	wordNoAccount:     "internal/service",
	wordNoPassword:    "internal/service",
	wordAutoLoginOff:  "internal/service",
}

// Situation names what a snapshot amounts to, as the two string-table keys the
// interface shows it with: the word, and the line that says what to do next. Both
// are empty when the state word and the readings say everything - an online session
// has no situation of its own.
func Situation(s service.Snapshot) (word, next string) {
	switch s.State {
	case service.StateOffCampus:
		// The portal not answering is the harder half: it is the half a reader can do
		// nothing about, and the state's own word already says it, hedged, because with
		// no ranges named it is also what a machine that is inside the campus network
		// with a portal that is down looks like.
		if strings.Contains(s.Message, wordNotInRanges) && !strings.Contains(s.Message, wordPortalDown) {
			return situation(SituationOffCampusNotInRanges)
		}
		return "", awayHint

	case service.StateError:
		switch {
		case strings.Contains(s.Message, wordNoAccount), strings.Contains(s.Message, wordNoPassword):
			return situation(SituationNotConfigured)
		case strings.Contains(s.Message, wordPortalUnreach):
			return situation(SituationPortalTrouble)
		default:
			// Refused accounts and sign-ins that did not complete: the state is the one
			// it has always been, and the sentence says what to do about it.
			return situation(SituationProblem)
		}

	case service.StateNotKnown:
		return situation(SituationPortalUnreadable)

	case service.StateOffline:
		if strings.Contains(s.Message, wordAutoLoginOff) {
			return situation(SituationAutoLoginOff)
		}
	}
	return "", ""
}

// SituationLine is what a reader is shown for a snapshot, in the interface language:
// the word and the next step, with the state's own word standing in when there is no
// situation finer than it. The page follows the same rule with the keys - it localises
// them itself, so a change of language does not need the program to remember anything -
// and this is the function that lets a test read what either surface would print.
func SituationLine(s service.Snapshot) (word, next string) {
	word, next = Situation(s)
	if word == "" {
		word = "state." + s.State.Code()
	}
	return i18n.L(word), i18n.L(next)
}

// situation is the wording of one situation when it is known by name.
func situation(name string) (word, next string) {
	wording := situationWording[name]
	return wording.word, wording.next
}
