package service

// This file is the service-type state machine: which service type the session
// is on, moving it back onto the one its entry puts first, and the fallback a
// sign-in of this run made.

import (
	"time"

	"sdautologin/internal/config"
	"sdautologin/internal/logging"
	"sdautologin/internal/portal"
)

// switchRetryPeriod is how long a move onto the service type an entry puts
// first is left alone after the portal refused one. The refusal is not final;
// asking every check would submit a login against a working session.
var switchRetryPeriod = time.Hour

// switchTransientRetry is how long that move is left alone after the portal could
// not answer the request at all: a busy portal, a timeout, a reply with nothing
// readable in it. It is short, and it is separate from switchRetryPeriod, because
// the hour is for an answer that came back negative. switchToPreferred records the
// lesson: giving a dial timeout the hour made it look like a refusal. A minute is
// a few checks, so a portal that clears by itself is asked again soon, and one
// that stays busy is not handed a login per check.
var switchTransientRetry = time.Minute

// attribute records which entry of the list the portal says the session is on,
// so the interface can mark it, a session this program did not sign in itself
// included. It also reports the service type that entry puts first.
func (s *Service) attribute(id uint64, cfg *config.Config, st portal.Status, snap Snapshot) Snapshot {
	if st.Account == "" {
		// Without an account name from the portal there is no entry to match, so
		// nothing is marked and no move is offered.
		logging.Log.Debug("the portal reports a session with no account name on it, so it cannot be matched to an entry of the login list")
		return snap
	}
	if index, isp := cfg.Match(st.Account); index >= 0 {
		label := cfg.EntryLabel(index, isp)
		s.setActive(id, index, label)
		snap.UsedISP = isp
		// Read off every round the session is up, so a session this program fell back
		// onto stays marked after the round that signed it in: the page and the tray are
		// told each time rather than remembering what they were told once. What is read is
		// the fallback this run recorded, and not the fact that the session is on a type
		// other than its entry's first - the reader may have put it there.
		s.recallFallback(id, cfg, &snap, index, isp)
		logging.Log.Debug("the session is on %s: entry %d, service type %s", label, index+1, config.OperatorName(isp))
	} else {
		logging.Log.Debug("the session's account %q names no entry of the login list, so no entry is marked and no service type is offered",
			st.Account)
		s.setActive(id, -1, "")
		snap.UsedISP = ""
	}
	snap.Entry, snap.EntryIndex = s.active()

	snap.PreferredISP = ""
	snap.MoveToPreferred = false
	a, ok := cfg.PreferredFor(st.Account)
	if !ok {
		// The session is where its entry puts first. The refusal to move it and
		// the wait are dropped here, so neither is reported if the session moves
		// elsewhere later.
		s.mu.Lock()
		hadRefused := s.switchRefused != nil
		if s.liveLocked(id) {
			s.switchRefused = nil
			s.switchAskedAt = time.Time{}
			s.switchTransientAt = time.Time{}
			// The attempts are the session's: one that is where its entry puts it first
			// has nothing left to move, so the count starts again if it ever moves away.
			s.switchRefusals = 0
		}
		s.mu.Unlock()
		if hadRefused {
			logging.Log.Info("the session is on the service type its entry puts first, forgetting the earlier refusal to move it")
		}
		return snap
	}
	snap.PreferredISP = a.ISP
	snap.MoveToPreferred = true
	s.mu.Lock()
	refused, refusals := s.switchRefused, s.switchRefusals
	s.mu.Unlock()
	snap.PreferredRefusals = refusals
	snap.PreferredRefused = preferredMoveLimitReached(cfg, refusals)
	if refused != nil {
		// Read back every round the session is up, so the page's warning and the
		// tray's tooltip stay in agreement.
		logging.Log.Debug("the session is still on %s and has not been moved onto %s: the portal refused it (%s, ret_code=%s), the settings page and the tray say so",
			config.OperatorName(snap.UsedISP), config.OperatorName(a.ISP), refused.Message, refused.RetCode)
	}
	snap.SwitchRefused = refused
	return snap
}

// preferredPending reports the attempt a session that is already up should be
// moved onto, and false when there is nothing to do. Moves stay inside one
// entry: another entry's account would replace the working session.
func (s *Service) preferredPending(cfg *config.Config, st portal.Status) (config.Attempt, bool) {
	if !cfg.SwitchToPreferredService {
		logging.Log.Debug("not moving the session off %s: the option that moves a session onto the first service type of its entry is off",
			st.Account)
		return config.Attempt{}, false
	}
	if !cfg.AutoLogin {
		// Moving a session is a sign-in like any other, and one switch already
		// answers whether this program signs in on its own. A reader who turned
		// that off is left to the button on the page.
		logging.Log.Debug("not moving the session off %s: automatic login is off, so only the button on the settings page asks for it",
			st.Account)
		return config.Attempt{}, false
	}
	s.mu.Lock()
	askedAt, transientAt, refusals := s.switchAskedAt, s.switchTransientAt, s.switchRefusals
	s.mu.Unlock()
	if wait := switchRetryPeriod - time.Since(askedAt); !askedAt.IsZero() && wait > 0 {
		logging.Log.Debug("not moving the session off %s: it was asked about %s ago and refused, asking again in %s",
			st.Account, shortDuration(time.Since(askedAt)), shortDuration(wait))
		return config.Attempt{}, false
	}
	if wait := switchTransientRetry - time.Since(transientAt); !transientAt.IsZero() && wait > 0 {
		logging.Log.Debug("not moving the session off %s: the portal could not be asked about it %s ago, asking again in %s",
			st.Account, shortDuration(time.Since(transientAt)), shortDuration(wait))
		return config.Attempt{}, false
	}
	a, ok := cfg.PreferredFor(st.Account)
	if !ok {
		// Two things look alike: the session is already on the type its entry
		// puts first, or its account names no entry. The entry label tells them
		// apart, being empty for the second.
		if stays := s.entryLabel(cfg, st); stays != "" {
			logging.Log.Debug("not moving the session off %s: that is the service type its entry puts first", stays)
		} else {
			logging.Log.Debug("not moving the session reported as %q: it names no entry of the login list", st.Account)
		}
		return config.Attempt{}, false
	}
	if preferredMoveLimitReached(cfg, refusals) {
		// The attempts the configuration allows are spent, so the portal is not asked
		// again: a refusal that repeats is a portal that will keep refusing, and every
		// attempt is a login submitted against a working session. The snapshot says so,
		// and moving the session is left to the reader.
		logging.Log.Debug("not moving the session off %s onto %s: the portal refused it %d times, which is the limit the configuration sets",
			st.Account, a.Entry(), refusals)
		return config.Attempt{}, false
	}
	if s.cooling(a) {
		// The session stays where it is. Moving onto that service type was refused
		// and is still waiting out its cooldown.
		logging.Log.Debug("not moving the session off %s onto %s: that attempt is still being left alone after the portal refused it",
			st.Account, a.Entry())
		return config.Attempt{}, false
	}
	if !askedAt.IsZero() {
		logging.Log.Debug("the session on %s has waited out the %s after the last refusal, asking the portal to move it onto %s",
			st.Account, shortDuration(switchRetryPeriod), a.Entry())
	}
	return a, true
}

// switchToPreferred signs in again while the session is up, to move it onto the
// service type its entry puts first. The portal keeps one session per client
// address, so the sign-in replaces the session or is refused.
func (s *Service) switchToPreferred(id uint64, cfg *config.Config, client *portal.Client, st portal.Status, snap Snapshot, a config.Attempt) Snapshot {
	// The hour-long wait is set once the answer is in, further down: setting it
	// before the request made a dial timeout look like a refusal and left the
	// session on the service type the reader had not asked for.
	//
	// The sign-in is gated like every other one: moving a session onto another
	// service type submits a login, and a round of a loop that is over may not do
	// that.
	if !s.live(id) {
		logging.Log.Debug("not signing in again to move the session onto %s: the round belongs to a loop that was stopped", a.Entry())
		return snap
	}
	s.mu.Lock()
	s.attempts++
	attempt := s.attempts
	s.mu.Unlock()

	logging.Log.Info("the session is on %s, which is not the service type its entry puts first, signing in again as %s (attempt #%d)",
		st.Account, a.Entry(), attempt)

	start := time.Now()
	res := client.Login(st, a)
	// As in signIn: the answer to a login this round submitted is not acted on once
	// the round's loop is gone.
	if !s.live(id) {
		logging.Log.Debug("the answer to the sign-in that moves the session onto %s is dropped: the loop it was submitted by was stopped", a.Entry())
		return snap
	}
	if !res.Success {
		if transient(res) {
			// Nothing was answered about the account, so there is no refusal to
			// keep. The portal is still left alone for switchTransientRetry: asking
			// it at every check submits a login against a working session, which is
			// what the wait is for.
			s.mu.Lock()
			if s.liveLocked(id) {
				s.switchTransientAt = time.Now()
			}
			s.mu.Unlock()
			logging.Log.Warn("could not ask the portal to move the session onto %s: %s (ret_code=%s, raw %s); asking again in %s",
				a.Entry(), res.Message, res.RetCode, portal.Truncate(res.Raw), shortDuration(switchTransientRetry))
			return s.attribute(id, cfg, st, s.stillOnline(id, snap, st,
				"the portal could not be asked to move the session onto "+a.Entry()+", trying again"))
		}

		s.mu.Lock()
		if s.liveLocked(id) {
			s.switchAskedAt = time.Now()
			// Only a word from the portal spends an attempt. Its silence is not one:
			// see switchTransientRetry, where that case is left alone and asked again.
			s.switchRefusals++
		}
		refusals := s.switchRefusals
		s.mu.Unlock()

		// The portal's answer is kept for the page as well as logged. The session
		// stays as it is either way.
		s.setSwitchRefused(id, &Refusal{Message: res.Message, RetCode: res.RetCode})
		logging.Log.Warn("the portal would not sign in again while the session is up: %s (ret_code=%s, raw %s); the session is left as it is and asked about again in %s",
			res.Message, res.RetCode, portal.Truncate(res.Raw), shortDuration(switchRetryPeriod))
		if preferredMoveLimitReached(cfg, refusals) {
			// Said once, on the refusal that spends the last attempt: the rounds after
			// this one say nothing, so the line a reader finds is the one that explains
			// why nothing is happening any more.
			logging.Log.Info("give up moving onto %s after %d refusals: the session stays on %s, and moving it is left to the reader",
				a.Entry(), refusals, config.OperatorName(snap.UsedISP))
		}
		message := "the portal would not sign in again while the session is up"
		if stays := s.entryLabel(cfg, st); stays != "" {
			message += ", the session stays as " + stays
		}
		return s.attribute(id, cfg, st, s.stillOnline(id, snap, st, message))
	}

	verify := s.confirmLogin(client)
	if !verify.Online {
		// The sign-in was accepted, so nothing was refused and there is nothing
		// to wait out: the next check reads which service type the session ended
		// up on.
		logging.Log.Warn("the portal accepted the second sign-in as %s and does not list the session as online (%s), raw login reply %s; the next check reads the session state again",
			a.Entry(), verify.Message, portal.Truncate(res.Raw))
		return s.attribute(id, cfg, st, s.stillOnline(id, snap, st,
			"signed in again as "+a.Entry()+", not confirmed yet"))
	}

	logging.Log.Info("signed in again in %d ms, the session is now %s, since %s",
		elapsedMS(start), a.Entry(), verify.OnlineSince)
	// The session is on the service type its entry puts first, so the fallback this run
	// recorded - the one this move was undoing - is over: nothing is left to report, and
	// the next round reads the session from what the portal says about it.
	s.forgetFallback(id)
	return s.signedIn(id, snap, a, verify, "switched to")
}

// setSwitchRefused remembers what the portal answered when it would not sign in
// again to move the session. The page and the tray report it.
func (s *Service) setSwitchRefused(id uint64, r *Refusal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.liveLocked(id) {
		return
	}
	s.switchRefused = r
}

// entryLabel names the entry the portal says the session is on, for a message a
// reader has to make sense of. It is empty when the account names no entry.
func (s *Service) entryLabel(cfg *config.Config, st portal.Status) string {
	index, isp := cfg.Match(st.Account)
	if index < 0 {
		return ""
	}
	return cfg.EntryLabel(index, isp)
}

// setActive remembers the entry the session is on, for every later snapshot.
func (s *Service) setActive(id uint64, index int, entry string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.liveLocked(id) {
		return
	}
	s.activeIndex, s.activeEntry = index, entry
}

// active is the entry the session is on.
func (s *Service) active() (string, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activeEntry, s.activeIndex
}

// entryFirstISP is the service type the entry at index puts first, and whether it names
// one at all: an entry with no service type is not signed in with, so there is no first
// one to fall back from either.
func entryFirstISP(cfg *config.Config, index int) (string, bool) {
	if cfg == nil || index < 0 || index >= len(cfg.Accounts) {
		return "", false
	}
	services := cfg.Accounts[index].ISPs
	if len(services) == 0 {
		return "", false
	}
	return services[0], true
}

// setFallback writes into snap what a fallback the session carries amounts to: nothing
// at all when there is none, and the two ends when there is one. The fields are filled
// from the pair and never left over from the last reading, so a session that is where
// its entry puts it first says so.
func setFallback(snap *Snapshot, isp, first string, fellBack bool) {
	if !fellBack {
		return
	}
	snap.Degraded = true
	snap.DegradedTo = isp
	snap.Preferred = first
}

// noteTheFallback records the fallback a sign-in of this program's own made, and fills
// in what the snapshot says about it. It is handed the entry the session was signed in
// with and the service type within it: a walk of the login list that lands anywhere but
// the first type of that entry is a walk whose earlier attempts the portal refused, and
// one that lands on the first type is a session with no fallback to report.
func (s *Service) noteTheFallback(id uint64, cfg *config.Config, snap *Snapshot, index int, isp string) {
	first, ok := entryFirstISP(cfg, index)
	fellBack := ok && first != isp
	s.mu.Lock()
	if s.liveLocked(id) {
		s.fellBack, s.fellBackTo = fellBack, isp
	}
	s.mu.Unlock()
	setFallback(snap, isp, first, fellBack)
}

// forgetFallback drops what this run recorded, for a session this program has just put
// back on the service type its entry puts first: there is no fallback left to report,
// and keeping the record would mark the next session on that type as one nobody made.
func (s *Service) forgetFallback(id uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.liveLocked(id) {
		s.fellBack, s.fellBackTo = false, ""
	}
}

// recallFallback fills in the fallback this run recorded for the session the portal
// reports, and forgets one the session has left.
//
// It is read here and not decided: the portal says which service type the session is on
// and never why it is there, so a session on a type other than its entry's first is one
// the reader moved by hand - from the settings page's switch, or on the portal's own page
// - exactly as often as it is one this program fell back onto. Calling the first a
// fallback is the program telling the reader what they did, which is the defect this
// replaces. The neutral fact is MoveToPreferred beside it, true for both.
func (s *Service) recallFallback(id uint64, cfg *config.Config, snap *Snapshot, index int, isp string) {
	first, ok := entryFirstISP(cfg, index)
	s.mu.Lock()
	if s.liveLocked(id) && s.fellBack && (s.fellBackTo != isp || first == isp) {
		// The session is on a type this run did not fall back onto, or the entry now puts
		// the type it is on first: the record describes a session that is over.
		s.fellBack, s.fellBackTo = false, ""
	}
	fellBack := ok && s.fellBack && s.fellBackTo == isp && first != isp
	s.mu.Unlock()
	setFallback(snap, isp, first, fellBack)
}

// preferredMoveLimitReached reports whether the sign-ins the configuration allows
// to move a session onto the first service type of its entry have been spent. A
// limit of zero is no limit, which is what a reader who wants the move tried for
// as long as the session is up sets.
func preferredMoveLimitReached(cfg *config.Config, refusals int) bool {
	if cfg == nil || cfg.PreferredMoveLimit <= 0 {
		return false
	}
	return refusals >= cfg.PreferredMoveLimit
}
