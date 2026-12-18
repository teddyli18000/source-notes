package service

// This file is the login walk: what a round does once it has read the session as
// down - the attempt it picks, the refusals that move it on, the reads that
// confirm a login the portal accepted, and the snapshot each of those leaves
// behind.
//
// What belongs here: the walk itself (signIn) with the states it can end in
// (signedIn, stillOnline, allRefused), the read-back that settles a login the
// portal accepted (confirmLogin), the reading of a refusal's ret_code
// (transient), the line a failed attempt writes (logReconnectFailure and the
// streak it counts against, failStreakErrorLevel), and the three latencies only
// the walk uses (confirmTries, confirmDelay, loginSpacing with its jitter).
//
// What does not: the loop and what wakes it (loop, watchNetwork,
// wakeOnNetworkChange, tick, tickOf), the cooldown that holds a refused entry
// back (cooldownPeriod, reject, cooling, pruneRejected, skipped, shortestWait),
// the wait arithmetic (noteTransientFailure, waitBeforeNextCheck, nextBackoff,
// growWait, addJitter, waitCeiling, ceilingFor), the move onto another
// service type of the same entry (switch.go), and no new state on Service: a new
// field belongs in service.go and a new kind of wait in the backoff section of
// checkloop.go. This file is moved into, not grown.

import (
	"fmt"
	"math/rand"
	"time"

	"sdautologin/internal/config"
	"sdautologin/internal/logging"
	"sdautologin/internal/portal"
)

// confirmTries is how many times the session is read back after a login the
// portal accepted. The login endpoint and the online list are written a moment
// apart, so one read is not an answer to "did it work". See confirmLogin.
const confirmTries = 3

// confirmDelay is how long those reads are spaced. It is a variable so that a
// test which has to go through this wait does not spend it.
var confirmDelay = 750 * time.Millisecond

// loginSpacing is the least wait between two logins submitted in one round, and
// loginSpacingJitter the spread added on top of it at random. A round used to
// submit every account of the list back to back, one HTTP round trip apart, so a
// portal that answered "wrong account or password" to each entry was handed the
// whole list in milliseconds. The first account of a round goes out at once, and
// an installation with one account never waits at all.
const (
	loginSpacing       = 300 * time.Millisecond
	loginSpacingJitter = 200 * time.Millisecond
)

// signIn walks the login list and submits the first attempt that is not being
// skipped. A refusal that blames the account moves on; a busy portal, a timeout
// or an unreadable reply ends the round without marking every account broken.
//
// Two accounts of one round are never submitted back to back: see loginSpacing.
func (s *Service) signIn(id uint64, cfg *config.Config, client *portal.Client, st portal.Status, snap Snapshot, offline string) Snapshot {
	now := time.Now()
	base := time.Duration(cfg.CheckIntervalSeconds) * time.Second
	s.pruneRejected(now)

	// This is a session signed in from scratch, so a move asked for on the one
	// before does not apply to it.
	s.mu.Lock()
	s.switchAskedAt = time.Time{}
	s.switchRefused = nil
	s.switchTransientAt = time.Time{}
	s.switchRefusals = 0
	s.mu.Unlock()

	attempts := cfg.Attempts()
	ready := make([]config.Attempt, 0, len(attempts))
	for _, a := range attempts {
		if s.cooling(a) {
			continue
		}
		ready = append(ready, a)
	}
	if len(ready) == 0 {
		return s.allRefused(snap, now, offline)
	}

	for i, a := range ready {
		if i > 0 {
			// A portal that is collecting passwords answers every entry with a
			// refusal the account cannot fix, and this used to hand it the whole
			// list one round trip apart. The wait is what keeps a round from being
			// a burst; it is not what makes the list safe to send.
			s.wait(addJitter(loginSpacing, float64(loginSpacingJitter), rand.Float64()))
		}
		// Checked here and not only at the top of the round: the wait above and every
		// trip to the portal are places a stop lands, and a round that comes back from
		// one may no longer sign in. Two loops both submitting a login is what this
		// keeps from happening.
		if !s.live(id) {
			logging.Log.Debug("not signing in as %s: the round belongs to a loop that was stopped", a.Entry())
			return snap
		}
		snap.State = StateLoggingIn
		snap.Message = "disconnected, signing in as " + a.Entry()
		s.publish(id, snap)

		s.mu.Lock()
		s.attempts++
		attempt := s.attempts
		s.mu.Unlock()

		logging.Log.Info("session is down, reconnect attempt #%d as %s (entry %d of %d, client ip %q)%s",
			attempt, a.Entry(), a.Index+1, len(cfg.Accounts), st.ClientIP, offline)

		attemptStart := time.Now()
		res := client.Login(st, a)
		// The answer to a login the round submitted is not acted on once that round's
		// loop is gone: no refusal to remember, no streak, no backoff, no confirmation
		// and no snapshot. The request itself was already with the portal.
		if !s.live(id) {
			logging.Log.Debug("the answer to reconnect attempt #%d as %s is dropped: the loop it was submitted by was stopped",
				attempt, a.Entry())
			return snap
		}
		if !res.Success {
			// ret_code 2 is not the portal's own trouble: it says this client is
			// already signed in, which is what the answer looks like when the online
			// list the round read had not caught up with a session that had just been
			// established (a restart while a login was in flight is one way there).
			// Reported as an error it would tell the reader the session is down while
			// it is up, so the session is read back first, and a session that is up is
			// reported as the working session it is.
			if res.RetCode == "2" {
				if verify := s.confirmLogin(client); verify.Online {
					logging.Log.Info("reconnect attempt #%d as %s: the portal reports this client already signed in (%s); the session is up as %s, which is not an error",
						attempt, a.Entry(), res.Message, verify.Account)
					snap.Account = verify.Account
					snap = s.attribute(id, cfg, verify, s.stillOnline(id, snap, verify,
						"the portal reports this client already signed in, the session is up"))
					return snap
				}
			}

			s.mu.Lock()
			if s.liveLocked(id) {
				s.failStreak++
			}
			s.mu.Unlock()

			if transient(res) {
				// The portal could not answer about an account, which is the
				// portal's own trouble: the check after this one waits longer for
				// it.
				streak, wait := s.noteTransientFailure(id, base, res.RetryAfter)
				snap.State = StateError
				snap.LastError = res.Message
				snap.Message = "login failed: " + res.Message
				logging.Log.Warn("reconnect attempt #%d as %s rejected after %d ms: %s (ret_code=%s, raw %s)%s",
					attempt, a.Entry(), elapsedMS(attemptStart), res.Message, res.RetCode, portal.Truncate(res.Raw), offline)
				// A code outside the table is named as unknown, not called the portal's: an
				// entry that keeps drawing such an answer is never passed over.
				if text, known := portal.RetCodeText(res.RetCode); known {
					logging.Log.Warn("the portal answered ret_code=%s (%s), taken for the portal's own trouble, so the rest of the list waits for the next check",
						res.RetCode, text)
				} else {
					logging.Log.Warn("the portal answered ret_code=%s, which is not one of the codes this program knows. It is taken for the portal's own trouble, so the rest of the list waits for the next check, and an entry that keeps drawing this answer is the one to look at",
						res.RetCode)
				}
				logReconnectFailure(attempt, streak, logSeconds(wait), offline)
				logRetryAfter(streak, wait, res.RetryAfter, waitCeiling(base))
				return snap
			}

			// Refused for a reason waiting will not fix, so it is left alone for
			// a while and the next entry is tried.
			s.reject(id, a, res, now)
			logging.Log.Warn("reconnect attempt #%d as %s was refused: %s (ret_code=%s, raw %s)%s",
				attempt, a.Entry(), res.Message, res.RetCode, portal.Truncate(res.Raw), offline)
			if i+1 < len(ready) {
				logging.Log.Warn("entry %d is left alone for %s, moving on to the next account",
					a.Index+1, shortDuration(cooldownPeriod))
			} else {
				// Nothing is left to move on to, and saying it does would be the
				// one line a single-account installation ever sees.
				logging.Log.Warn("entry %d is left alone for %s, and there is no entry after it",
					a.Index+1, shortDuration(cooldownPeriod))
			}

			snap.State = StateError
			snap.LastError = res.Message
			snap.Message = fmt.Sprintf("%s was refused: %s", a.Entry(), res.Message)
			continue
		}

		// The login endpoint can report success while the portal still shows the
		// client as offline, so confirm before declaring victory.
		verify := s.confirmLogin(client)
		if !verify.Online {
			// Neither reading proves the login failed: the two endpoints are written a
			// moment apart, so a list that has not caught up reads the same as a login
			// that did not take. The state stays "signing in" and the next check settles
			// it.
			//
			// It is the portal's own trouble all the same, and it is counted as
			// such: a portal that accepts the login and keeps calling the client
			// offline would otherwise be handed the password every interval, with
			// three reads of the session on top of it, for as long as it kept
			// lying. The wait grows from the interval rather than jumping to
			// cooldownPeriod, because the common case is a session the list shows
			// a moment later and ten minutes would bury it.
			s.mu.Lock()
			if s.liveLocked(id) {
				s.failStreak++
			}
			s.mu.Unlock()
			// The login answer and the reads of the session after it are one round
			// against one portal, so the longest wait either of them asked for is the
			// one kept: a 503 on the online list is the same limit as a 503 on the login.
			streak, wait := s.noteTransientFailure(id, base, max(res.RetryAfter, verify.RetryAfter))

			snap.State = StateLoggingIn
			snap.Message = "signed in as " + a.Entry() + ", not confirmed yet"
			if verify.Known {
				logging.Log.Warn("reconnect attempt #%d as %s: the login was accepted and the portal's online list still shows the client as offline after %d reads over %s (%s), the next check settles it, raw login reply %s",
					attempt, a.Entry(), confirmTries,
					shortDuration(time.Duration(confirmTries-1)*confirmDelay), verify.Message, portal.Truncate(res.Raw))
			} else {
				logging.Log.Warn("reconnect attempt #%d as %s: the login was accepted and the session could not be read back within %s (%s), the next check settles it, raw login reply %s",
					attempt, a.Entry(), shortDuration(time.Duration(confirmTries-1)*confirmDelay),
					verify.Message, portal.Truncate(res.Raw))
			}
			logBackoff("the login has been accepted and the session not listed for", streak, wait, base)
			logRetryAfter(streak, wait, max(res.RetryAfter, verify.RetryAfter), waitCeiling(base))
			return snap
		}

		logging.Log.Info("reconnect attempt #%d succeeded in %d ms as %s (entry %d of %d), account %s, client ip %s, session since %s",
			attempt, elapsedMS(attemptStart), a.Entry(), a.Index+1, len(cfg.Accounts),
			verify.Account, verify.ClientIP, verify.OnlineSince)
		snap = s.signedIn(id, snap, a, verify, "signed in as")
		// The list is walked in order, so a sign-in that is not on the first service
		// type of its entry is one that walked past it: the portal refused the one the
		// reader asked for and the session is on another, the campus network itself in
		// the usual case. Said out loud once, where it happens, and remembered for the
		// rounds after this one - see recallFallback, where the reader's own switch is
		// told apart from it.
		s.noteTheFallback(id, cfg, &snap, a.Index, a.ISP)
		if snap.Degraded {
			logging.Log.Info("fell back to %s because %s was refused; the session is up, and moving it back is offered until the attempts are spent",
				config.OperatorName(a.ISP), config.OperatorName(snap.Preferred))
		}
		return snap
	}

	return s.allRefused(snap, now, offline)
}

// confirmLogin reads the session back after a login the portal accepted and
// hands back what the portal said. See confirmTries.
func (s *Service) confirmLogin(client *portal.Client) portal.Status {
	verify := client.QueryStatus()
	for i := 1; i < confirmTries && !verify.Online; i++ {
		time.Sleep(confirmDelay)
		verify = client.QueryStatus()
	}
	return verify
}

// signedIn is what a login the portal confirmed leaves behind: the snapshot the
// interface is shown and the session facts every later snapshot is built from.
// verb is how the log and the page word it: "signed in as" or "switched to".
func (s *Service) signedIn(id uint64, snap Snapshot, a config.Attempt, verify portal.Status, verb string) Snapshot {
	last := time.Now().Format("01-02 15:04:05")
	entry := a.Entry()
	s.mu.Lock()
	if s.liveLocked(id) {
		s.lastLogin = last
		s.failStreak = 0
		s.lastOnlineAt = time.Now()
		s.activeIndex, s.activeEntry = a.Index, entry
		// A new session replaces the one a refusal to move was about. Nothing of that
		// refusal carries over.
		s.switchRefused = nil
		s.switchAskedAt = time.Time{}
		s.switchTransientAt = time.Time{}
		// The attempts belong to the session that was up, and this is another one.
		s.switchRefusals = 0
	}
	s.mu.Unlock()

	snap.State = StateOnline
	snap.LastLoginAt = last
	snap.Account = verify.Account
	snap.ClientIP = verify.ClientIP
	snap.OnlineSince = verify.OnlineSince
	snap.Entry, snap.EntryIndex = entry, a.Index
	// The portal echoes the account it was given, so the type the login went out
	// with is the type the session is on. The switch has nothing left to do.
	snap.UsedISP = a.ISP
	snap.MoveToPreferred = false
	snap.Message = verb + " " + entry + " at " + last
	return snap
}

// stillOnline is the snapshot for a round that found the session up and did not
// move it. It is a working session, so it is reported online with the reason in
// the message.
func (s *Service) stillOnline(id uint64, snap Snapshot, st portal.Status, message string) Snapshot {
	s.mu.Lock()
	if s.liveLocked(id) {
		s.lastOnlineAt = time.Now()
		s.failStreak = 0
	}
	s.mu.Unlock()

	snap.State = StateOnline
	snap.Message = message
	snap.OnlineSince = st.OnlineSince
	return snap
}

// allRefused is the snapshot for a round in which every entry is either refused
// or still waiting out a refusal. The refusals were logged when they happened;
// this says what the next try is waiting for.
func (s *Service) allRefused(snap Snapshot, now time.Time, offline string) Snapshot {
	snap.State = StateError
	skipped := s.skipped(now)
	wait := shortDuration(s.shortestWait(now))
	if len(skipped) == 1 {
		// One entry is the common case, and its reason says more than the news
		// that the list was walked.
		snap.Message = fmt.Sprintf("%s, trying again in %s", skipped[0].Message, wait)
	} else {
		snap.Message = fmt.Sprintf("every account was refused by the portal, trying again in %s", wait)
	}
	snap.LastError = snap.Message
	logging.Log.Debug("%s%s", snap.Message, offline)
	return snap
}

// transient reports whether a rejected login says something about the portal.
// Only the codes that name the account itself give up on an entry; anything
// else, including a code this program has never seen, waits for the next check.
func transient(res portal.LoginResult) bool {
	switch res.RetCode {
	case "1", // wrong account or password
		"7": // authentication failed
		return false
	case "":
		// An answer in the portal's own format that names no code. The login page's
		// script shows its msg for exactly this case, so it is the portal refusing
		// the attempt, and waiting a check will not change it any more than waiting
		// changes a wrong password. Leaving the entry alone is also what lets the
		// rest of the list be tried: a portal that answers every attempt this way
		// used to end the round here, so an account after a broken one was never
		// submitted. A reply that carried no result field at all is a page this
		// program cannot read, which says nothing about the account, and stays the
		// portal's own trouble.
		return !res.Parsed
	}
	// Every code outside those counts as the portal's own trouble, so the entry
	// keeps its place: during a fault of the portal's own, walking the list would
	// submit a second login to a portal that is already struggling. README.md says
	// what that costs.
	return true
}

// failStreakErrorLevel is the number of consecutive rejections after which the
// summary line is raised to ERROR, so a sustained outage stands out from one
// transient failure.
const failStreakErrorLevel = 3

func logReconnectFailure(attempt int64, streak, retrySeconds int, offline string) {
	if streak >= failStreakErrorLevel {
		logging.Log.Error("reconnect attempt #%d failed, %d consecutive failures%s, next try in %ds",
			attempt, streak, offline, retrySeconds)
		return
	}
	logging.Log.Warn("reconnect attempt #%d failed, %d consecutive failure(s)%s, next try in %ds",
		attempt, streak, offline, retrySeconds)
}
