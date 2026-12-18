// Package app ties the configuration, the check service and the settings page
// together, and is shared by the tray and the command line.
package app

import (
	"net/url"
	"runtime"
	"strings"

	"sdautologin/internal/portal"
	"sdautologin/internal/service"
	"sdautologin/internal/update"
)

// Repo is where the project lives, shown on the About tab.
const Repo = "https://git.zqlhub.com/zqlan/SDAutoLogin"

// UpdateClient is a client for the release page of this project. The address is
// Repo above, split into the instance and the repository it names, which is the
// pair the forge API is addressed with.
func UpdateClient() *update.Client {
	instance, repo := forgeAddress()
	return update.NewClient(instance, repo)
}

// forgeAddress splits Repo into those two halves.
func forgeAddress() (instance, repo string) {
	u, err := url.Parse(Repo)
	if err != nil || u.Host == "" {
		// Repo is a constant, so this is a program that was edited wrongly. The
		// address goes back whole and the request fails where it is made.
		return Repo, ""
	}
	return u.Scheme + "://" + u.Host, strings.Trim(u.Path, "/")
}

// Version and Commit are what the release is named after, and are variables so
// the build can write into them the tree it was made from. What stands here is
// what a build that has neither falls back on.
var (
	Version = "1.3.4"
	Commit  = ""
)

// FullVersion is the version with the commit it was built from. The command line,
// the log and the About tab report it, since two builds of one release have to be
// told apart in a bug report.
func FullVersion() string {
	if Commit == "" {
		return Version
	}
	return Version + "+" + Commit
}

// PlatformName is the operating system in the spelling the interface uses.
func PlatformName() string {
	switch runtime.GOOS {
	case "windows":
		return "Windows"
	case "darwin":
		return "macOS"
	case "linux":
		return "Linux"
	default:
		return runtime.GOOS
	}
}

// goarch is runtime.GOARCH, a variable so a test can read Arch under another
// architecture than the one the test itself was built for: a constant answer and
// the real one are the same string on the machine the tests run on, so only a
// value the test can set tells them apart.
var goarch = runtime.GOARCH

// Arch is the build architecture, shown next to the platform.
func Arch() string { return goarch }

// apiStatus is the JSON shape of a status snapshot. The state travels as a
// stable code so the page can localise it.
type apiStatus struct {
	State    string `json:"state"`
	ClientIP string `json:"clientIp"`
	Account  string `json:"account"`
	Message  string `json:"message"`
	// MessageKey is the string-table key of Message, when the service has wording of
	// its own for it, and empty otherwise. It travels as a key for the reason
	// SituationWord below does: the bootstrap already carries the whole table, so a
	// message this program words is localised by the page like every other string,
	// while the sentence beside it - English, written for the log - stays what a
	// report reads.
	MessageKey      string `json:"messageKey"`
	LastLoginAt     string `json:"lastLoginAt"`
	LastError       string `json:"lastError"`
	InternetChecked bool   `json:"internetChecked"`
	InternetOK      bool   `json:"internetOk"`
	// CheckedAt is when the round that produced the rest of this read the portal,
	// as RFC 3339 in UTC. The page polls faster than the loop runs, so it needs
	// this to say how old the reading is.
	CheckedAt string `json:"checkedAt"`
	// CheckedAgoS is how many seconds ago that was, counted by the service on the
	// clock a change of the system's time cannot move. It travels beside the stamp
	// because the stamp alone has to be read against the clock of whoever reads it:
	// a page that subtracted it after the machine's time was set forward would show
	// a reading that arrived a second ago as hours old, and one set back would make
	// it negative. Never negative, and the page clamps what it has to compute itself.
	CheckedAgoS int `json:"checkedAgoS"`
	// OnlineSince is when the portal says the session began, in the portal's own
	// words, and it is shown as written: nothing here counts an age from it, so a
	// change of the clock cannot make it say anything it did not say. The age of
	// the reading is CheckedAgoS above, and the session's own age is not shown
	// because it is the portal's clock and not this machine's that answers it.
	OnlineSince string `json:"onlineSince"`
	// EntryIndex is the position in the login list of the entry the session is
	// on, so the page can mark it. It is -1 while nothing has signed in. The page
	// names the entry itself, in the language of the interface.
	EntryIndex int `json:"entryIndex"`
	// UsedISP is the service type of that entry the session is on; PreferredISP
	// the one it should be on when it is on another. Both are suffixes, empty for
	// the campus network itself, and the page names them in the interface language.
	UsedISP      string `json:"usedIsp"`
	PreferredISP string `json:"preferredIsp"`
	// MoveToPreferred says whether there is anything to move the session onto, and
	// the button that signs in again is shown on it. It is a flag of its own since
	// the service type to move onto may be the campus network (empty suffix).
	MoveToPreferred bool `json:"moveToPreferred"`
	// Degraded says the sign-in that put this session up walked past the first service
	// type of its entry - the operator refused it - and landed on another one, the
	// campus network itself being the usual one. DegradedTo is the service type the
	// session ended up on and Preferred the one it should have been on, both empty for
	// the campus network itself, so the page can name the two and offer the way back.
	//
	// It is the program's own fallback and not the reading "the session is on a type
	// other than the first": a session the reader moved by hand - with the page's switch,
	// or on the portal's own page - is on such a type too, and the portal never says why
	// it is there. MoveToPreferred above is the neutral fact, true for both, and it is
	// what the page offers the way back on. A program restarted since the fallback says
	// nothing here, since it did not witness one.
	Degraded   bool   `json:"degraded"`
	DegradedTo string `json:"degradedTo"`
	Preferred  string `json:"preferred"`
	// PreferredRefused says the sign-ins the configuration allows to move the session
	// onto that first type are spent, and PreferredRefusals how many the portal
	// refused. Both travel because the page keeps its button on that answer: a reader
	// may ask for the first type by hand as often as they like, whatever the program
	// has stopped doing on its own.
	PreferredRefused  bool `json:"preferredRefused"`
	PreferredRefusals int  `json:"preferredRefusals"`
	// SituationWord and SituationNext are the wording keys of what this reading
	// amounts to when the state word alone would say the wrong thing: a machine judged
	// away from the campus network is either a machine carried out of the building or
	// one whose address is outside the configured ranges while the portal answers, and
	// the second is not "the portal cannot be reached". Both are empty for a state that
	// says everything, and the page then falls back to the state's own word. They travel
	// as keys rather than as text because the bootstrap already carries the whole table,
	// so the page localises them like every other string and the two surfaces cannot
	// word one situation differently.
	SituationWord string `json:"situationWord"`
	SituationNext string `json:"situationNext"`
	// SwitchRefused is what the portal answered when it would not sign in again to
	// move the session, or null when no such sign-in is outstanding. Its presence
	// tells the page the session needs a reader, and its ret_code gives the reason.
	SwitchRefused *apiRefusal  `json:"switchRefused"`
	Skipped       []apiSkipped `json:"skipped"`
	// Update is the last look for a newer release, or null while the check is off
	// or has not run yet. It travels whether or not the check is on, so the page
	// can show what a manual look found.
	Update *apiUpdate `json:"update"`
}

// apiUpdate is the last look for a newer release, as the page shows it. The
// fields are the ones the update command prints, since they answer the same
// question about the same copy.
type apiUpdate struct {
	// CheckedAt is when the forge was asked, as RFC 3339 in UTC, so the page can
	// say how old the answer is the same way it does for the session.
	CheckedAt string `json:"checkedAt"`
	// Message is the one line to show a reader: what the look found, or what was
	// installed.
	Message string `json:"message"`
	Current string `json:"current"`
	// Latest is the release that was found, empty when nothing is newer.
	Latest  string `json:"latest"`
	Channel string `json:"channel"`
	Newer   bool   `json:"newer"`
	// Signed is whether this build can check what it downloads, and Installable
	// whether this copy could put the release in place. Reason says why not.
	Signed      bool   `json:"signed"`
	Installable bool   `json:"installable"`
	Reason      string `json:"reason,omitempty"`
	// Installed is the program file a release was written over, empty when nothing
	// was installed.
	Installed string `json:"installed,omitempty"`
}

// apiRefusal is one refusal of the portal's, as the page needs it.
type apiRefusal struct {
	Message string `json:"message"`
	RetCode string `json:"retCode"`
}

// apiSkipped is one entry of the login list that the portal refused, and how
// much of its wait is left.
type apiSkipped struct {
	Index   int    `json:"index"`
	Message string `json:"message"`
	// RetCode is the number the portal answered with, so the page can localise
	// the reason. An answer this program does not know leaves the message as the
	// portal wrote it.
	RetCode  string `json:"retCode"`
	RetryInS int    `json:"retryInS"`
}

func statusPayload(s service.Snapshot) apiStatus {
	word, next := Situation(s)
	skipped := make([]apiSkipped, 0, len(s.Skipped))
	for _, skip := range s.Skipped {
		skipped = append(skipped, apiSkipped{
			Index:    skip.Index,
			Message:  skip.Message,
			RetCode:  skip.RetCode,
			RetryInS: skip.RetryInS,
		})
	}
	var refused *apiRefusal
	if s.SwitchRefused != nil {
		refused = &apiRefusal{Message: s.SwitchRefused.Message, RetCode: s.SwitchRefused.RetCode}
	}
	var release *apiUpdate
	if s.Update != nil {
		release = &apiUpdate{
			CheckedAt:   s.Update.CheckedAt,
			Message:     s.Update.Message,
			Current:     s.Update.Current,
			Latest:      s.Update.Latest,
			Channel:     s.Update.Channel,
			Newer:       s.Update.Newer,
			Signed:      s.Update.Signed,
			Installable: s.Update.Installable,
			Reason:      s.Update.Reason,
			Installed:   s.Update.Installed,
		}
	}
	return apiStatus{
		State:           s.State.Code(),
		ClientIP:        s.ClientIP,
		Account:         s.Account,
		OnlineSince:     s.OnlineSince,
		Message:         s.Message,
		MessageKey:      s.MessageKey,
		LastLoginAt:     s.LastLoginAt,
		LastError:       s.LastError,
		InternetChecked: s.InternetChecked,
		InternetOK:      s.InternetOK,
		CheckedAt:       s.CheckedAt,
		// The count the service measured on the monotonic clock, carried as it arrived:
		// it is the reading's age and not something this layer could work out again,
		// since only the service knows the instant the reading was taken by a clock the
		// system's time cannot move.
		CheckedAgoS:     s.CheckedAgoS,
		EntryIndex:      s.EntryIndex,
		UsedISP:         s.UsedISP,
		PreferredISP:    s.PreferredISP,
		MoveToPreferred: s.MoveToPreferred,
		Degraded:        s.Degraded,
		DegradedTo:      s.DegradedTo,
		Preferred:       s.Preferred,
		// Carried as the snapshot holds them: the counts belong to an attempt to move a
		// session that is up, so they are zero for one that fell back with the move
		// switched off, which is the truth about that session.
		PreferredRefused:  s.PreferredRefused,
		PreferredRefusals: s.PreferredRefusals,
		SituationWord:     word,
		SituationNext:     next,
		SwitchRefused:     refused,
		Skipped:           skipped,
		Update:            release,
	}
}

// snapshotFromStatus adapts a portal reply to the status shape the page
// renders, so the login self test can show the state before and after.
func snapshotFromStatus(st portal.Status) service.Snapshot {
	s := service.Snapshot{
		ClientIP:    st.ClientIP,
		Account:     st.Account,
		OnlineSince: st.OnlineSince,
		Message:     st.Message,
		EntryIndex:  -1,
	}
	switch {
	case !st.Reachable, !st.Known:
		s.State = service.StateError
	case st.Online:
		s.State = service.StateOnline
	default:
		s.State = service.StateOffline
	}
	return s
}

// apiAutostart is the startup entry as the page draws it. The three answers the
// system has are kept apart: a bool reports "there is no entry" and "the entry
// could not be read" as the same off switch, and the second one is not something
// an unchecked box may claim. platform.AutostartState is where the two facts come
// from.
type apiAutostart struct {
	Enabled bool `json:"enabled"`
	Known   bool `json:"known"`
}

// autostartPayload is the startup entry as this run reads it.
func (s *Server) autostartPayload() apiAutostart {
	enabled, known := s.autostartState()
	return apiAutostart{Enabled: enabled, Known: known}
}
