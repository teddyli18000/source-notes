package tray

import (
	"sdautologin/internal/app"
	"sdautologin/internal/config"
	"sdautologin/internal/i18n"
	"sdautologin/internal/service"
)

// stateLabel is the state name shown in the tray and its tooltip. The wording
// lives in the i18n table, keyed by the state code.
func stateLabel(st service.State) string {
	return i18n.L("state." + st.Code())
}

// statusLine is the menu's status line: what the session amounts to, in the
// interface language. It is here rather than in each tray so the line a tick
// writes and the line a change of language rewrites cannot be worded differently.
func statusLine(s service.Snapshot) string {
	return i18n.Lf("tray.status", situationLabel(s))
}

// situationLabel is the short name of a round for the menu and the tooltip: the
// situation's word when the state word alone would say the wrong thing - a machine the
// gate judged away from the campus network whose portal actually answered is not a
// portal that cannot be reached - and the state's word otherwise. Both come from
// app.Situation, the one place that decides what a snapshot amounts to, so the menu and
// the settings page cannot read the same round two ways.
func situationLabel(s service.Snapshot) string {
	word, _ := app.SituationLine(s)
	return word
}

// situationNext is the line that says what to do about a round that did not read the
// session, empty when there is nothing to say. The service writes that sentence in
// English and for the log; this is the reader's version of it, in the language the
// interface was set to.
func situationNext(s service.Snapshot) string {
	_, next := app.SituationLine(s)
	return next
}

// fellBackNotice is what the tray says when a session arrives on a service type other
// than the first one of its entry. It names both ends, and the notification is the one
// place the word "fell back" is earned: it is sent at the moment the session arrives,
// where a sign-in that walked past the preferred type is what happened. The persistent
// lines say the fact instead - see tray.degraded - because a session the reader moved by
// hand is in the same snapshot.
func fellBackNotice(s service.Snapshot) string {
	if !s.Degraded {
		return ""
	}
	return i18n.Lf("balloon.fellBack",
		config.OperatorName(s.DegradedTo), config.OperatorName(s.Preferred))
}

// updateLine is the tooltip line for a release the reader could move to, empty
// when there is nothing to say. It is here and not in each of the two trays, so
// the two cannot word it differently and one test covers both.
func updateLine(s service.Snapshot) string {
	if s.Update == nil || !s.Update.Newer {
		return ""
	}
	return "\n" + i18n.Lf("tray.updateAvailable", s.Update.Latest)
}

// degradedLine is the tooltip line for a session that is up on a service type
// other than the first one of its entry: the operator refused that one and the
// portal signed in with another. Both are named, because which way the session
// went is the whole of what the line says. Empty when there is nothing to say, and
// in the shared file for the reason updateLine is: one wording, both trays.
func degradedLine(s service.Snapshot) string {
	if !s.Degraded {
		return ""
	}
	// The service types are named the way the menu's account lines name them, with
	// config.OperatorName: the tray speaks the program's own vocabulary, unlike the
	// settings page, which translates them.
	return "\n" + i18n.Lf("tray.degraded",
		config.OperatorName(s.DegradedTo), config.OperatorName(s.Preferred))
}
