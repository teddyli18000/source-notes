package service

// This file is the check loop: the loop of one generation and what wakes it, one
// round of it, the refusals it remembers, the waits it schedules and the lines it
// logs about them. What a round does once it has read the session as down is the
// login walk, in login.go; the move onto another service type of the same entry is
// in switch.go.

import (
	"cmp"
	"context"
	"fmt"
	"math/rand"
	"slices"
	"time"

	"sdautologin/internal/config"
	"sdautologin/internal/logging"
	"sdautologin/internal/platform"
	"sdautologin/internal/portal"
)

// cooldownPeriod is how long an entry the portal definitively refused is left
// alone: long enough not to hammer the portal with a wrong password, short
// enough to pick up a fix. A save or a manual check clears it at once.
const cooldownPeriod = 10 * time.Minute

// maxBackoff is the longest a run of failures that say something about the portal
// makes the check loop wait, and backoffJitterFraction is the share of that wait
// added on top of it at random. The wait doubles after each failure of the run, so
// a portal that is down for an hour is asked a few times instead of every check,
// and clients of one campus do not all come back at the same moment.
const (
	maxBackoff            = 5 * time.Minute
	backoffJitterFraction = 0.25
)

// loop is the check loop of one generation. Everything its rounds do is keyed to
// id.
func (s *Service) loop(id uint64, stop <-chan struct{}, done chan struct{}, interval time.Duration) {
	// The wait between rounds is a timer in this select and not a sleep, which is what
	// makes it interruptible: the loop above a round that found this machine away
	// waits the long bound the configuration sets, and any of a change of the network,
	// a request from the reader and a stop ends that wait where it stands.
	//
	// The notification is this loop's own, made and stopped here. A platform with none
	// of its own hands back a periodic one, so a wake-up arrives either way - but it
	// arrives on a channel of its own, and it is not news: see the two cases below.
	watchCtx, stopWatchingCtx := context.WithCancel(context.Background())
	changed, ticks, stopWatching := s.watchNetwork(watchCtx)
	defer func() {
		stopWatchingCtx()
		stopWatching()
	}()
	// Closed before the watcher is torn down: Stop waits for this, and a subscription
	// that takes a socket read timeout to let go of should not be part of how long the
	// program takes to close. The watcher ends by itself a moment later.
	defer close(done)

	s.tickOf(id)
	timer := time.NewTimer(s.waitBeforeNextCheck(interval))
	defer timer.Stop()
	for {
		select {
		case <-stop:
			return
		case <-timer.C:
			s.tickOf(id)
			timer.Reset(s.waitBeforeNextCheck(interval))
		case <-s.triggerCh:
			logging.Log.Debug("check requested out of schedule")
			s.tickOf(id)
			timer.Reset(s.waitBeforeNextCheck(interval))
		case <-changed:
			// A change of this machine's network, which is the one thing a long wait away
			// from the campus network is waiting for. Not every change is worth a round -
			// see wakeOnNetworkChange - and the timer is re-armed only when one ran.
			if s.wakeOnNetworkChange(id) {
				timer.Reset(s.waitBeforeNextCheck(interval))
			}
		case <-ticks:
			// A wake-up from a source with no notification to report: it says that a
			// period passed and that nothing was seen. There is nothing to do, because the
			// wait the last round published belongs to this loop's own timer, and a round
			// started here would make that wait a lie - which is what it was, once per
			// period, on every machine whose platform has no notification.
			logging.Log.Debug("network wake-up with nothing to report: the next check is still the timer's")
		}
	}
}

// watchNetwork subscribes this loop to the changes of this machine's network. What
// it returns is the platform contract: a channel per kind - real changes, and the
// periodic fallback's wake-ups - neither of them ever closed and each holding at
// most one pending value, and a stop that is safe to call twice and returns once
// the subscription is gone.
func (s *Service) watchNetwork(ctx context.Context) (<-chan struct{}, <-chan struct{}, func()) {
	s.mu.Lock()
	watch := s.networkEvents
	s.mu.Unlock()
	if watch == nil {
		// A Service built without NewService still has to watch: the alternative is a
		// loop that can only wake on its timer, which is the fixed interval this whole
		// arrangement replaces.
		watch = platform.WatchNetworkChanges
	}
	return watch(ctx)
}

// carrySessionFields is the away round's snapshot with the session-service fields
// of the last reading in it. They describe a reading that did not happen this round,
// so they are carried unchanged rather than cleared: a cleared count cannot be told
// from a count of zero, and the page drew a counter that fell to 0 and came back.
func carrySessionFields(prev, snap Snapshot) Snapshot {
	snap.UsedISP = prev.UsedISP
	snap.PreferredISP = prev.PreferredISP
	snap.MoveToPreferred = prev.MoveToPreferred
	snap.SwitchRefused = prev.SwitchRefused
	snap.PreferredRefused = prev.PreferredRefused
	snap.PreferredRefusals = prev.PreferredRefusals
	snap.Skipped = prev.Skipped
	snap.Degraded = prev.Degraded
	snap.DegradedTo = prev.DegradedTo
	snap.Preferred = prev.Preferred
	return snap
}

// networkEventSpacing is how long after a round started a change of the network is
// dropped as stale news. A link that comes back reports several events within a
// moment - an interface, an address, a route - and the round that just ran has
// already asked the portal everything they could have told it. Two seconds is
// longer than such a burst and far shorter than any interval the configuration
// allows, so a real change that follows a round is looked at at once.
var networkEventSpacing = 2 * time.Second

// wakeOnNetworkChange decides what a change of this machine's network is worth, and
// reports whether a round ran. Three cases, because the three are different news:
//
//   - A round has just begun: the event is part of the same burst, or it arrived
//     while the portal was being asked. It is dropped, and the wait that round
//     scheduled stands.
//   - The portal is failing on its own and the wait for it has grown: a link that
//     came back says nothing about the portal, so one cheap look at the campus
//     network is made and nothing is signed in. Without this, a flapping link hands
//     the portal a login per flap while the backoff is what says to leave it alone.
//   - Otherwise: a round, now rather than at the end of the wait.
func (s *Service) wakeOnNetworkChange(id uint64) (ran bool) {
	s.mu.Lock()
	last, backoff := s.lastRoundAt, s.backoffWait
	cfg, client := s.cfg, s.client
	s.mu.Unlock()

	if !last.IsZero() && time.Since(last) < networkEventSpacing {
		logging.Log.Debug("dropping a network change %s after the last round began: it belongs to the same burst, and that round asked the portal already",
			shortDuration(time.Since(last)))
		return false
	}
	if backoff > 0 {
		// The portal could not answer and the wait for it has grown; a network that
		// changed does not make the portal work. One cheap look, and no login - and no
		// page read either: nothing follows this look that would use one.
		gate := s.campusGateOf(cfg, client, false)
		logging.Log.Debug("a network change while the portal's own failure is being waited out (%s): cheap look only, on campus=%v",
			shortDuration(backoff), gate.OnCampus)
		return false
	}
	logging.Log.Debug("the network changed: checking now instead of waiting")
	s.tickOf(id)
	return true
}

// tick runs one round of the loop that is running. It is what a test drives when
// it checks a round by hand; a service that was never started is generation 0, and
// a round of that generation is the live one.
func (s *Service) tick() {
	s.mu.Lock()
	id := s.runID
	s.mu.Unlock()
	s.tickOf(id)
}

// tickOf is one check of the round of generation id.
func (s *Service) tickOf(id uint64) {
	start := time.Now()

	s.mu.Lock()
	if !s.liveLocked(id) {
		// The loop this round belongs to was stopped before it could start, so there
		// is nothing to count and nothing to read.
		s.mu.Unlock()
		logging.Log.Debug("dropping a check of the loop generation %d: it is not the loop that is running", id)
		return
	}
	s.checks++
	checks := s.checks
	// Recorded before anything else this round does: a change of the network that
	// arrives while this round is asking the portal is not news, and the throttle in
	// wakeOnNetworkChange measures from here.
	s.lastRoundAt = time.Now()
	// The wait is per-round, and the loop reads what this round ends up
	// scheduling; the run of failed rounds is cleared by a round that read the
	// portal, further down, and the run away from the campus network by a round that
	// found it back.
	s.backoffWait = 0
	s.offCampusWait = 0
	// Taken under the lock and used from here on: a round that Stop gave up waiting
	// for can still be running while a restart installs the next configuration and
	// client, and it has to finish on the pair it started with.
	cfg, client := s.cfg, s.client
	prev := s.snap
	lastOnline := s.lastOnlineAt
	lastKnown := s.lastKnownAt
	down := s.downSince
	s.mu.Unlock()

	base := time.Duration(cfg.CheckIntervalSeconds) * time.Second

	// The instant this reading is taken, kept in both forms: the stamp below is what the
	// page reads, and the instant itself is what the age Service.Snapshot counts, so a
	// change of the system's time moves one of them and not the other.
	checkedAt := time.Now()
	// The snapshot this round's own reading completes: what it carries over from the
	// last one, before the portal is asked anything. Both paths below start from it -
	// the cheap one away from the campus network included, so a page polling during a
	// long wait is still shown the last sign-in and the last release it was shown.
	snap := Snapshot{
		// RFC 3339 in UTC, not the local display form the other times use,
		// because the page subtracts it from its own clock to say how old the
		// reading is, and only this form parses the same in every browser.
		CheckedAt:     checkedAt.UTC().Format(time.RFC3339),
		checkedAtMono: checkedAt,
	}
	s.mu.Lock()
	snap.LastLoginAt = s.lastLogin
	snap.Entry, snap.EntryIndex = s.activeEntry, s.activeIndex
	snap.Update = s.update
	s.mu.Unlock()

	// The campus gate runs before anything else this round asks the portal. Off the
	// campus network there is nothing to read and nothing to sign in to, so the round
	// spends one cheap question and no more, and the wait it leaves behind is the long
	// one. On the campus network the gate reads the portal page for this round, and the
	// round below reads the session off it instead of asking for the same page again.
	gate := s.campusGateOf(cfg, client, true)
	if !s.live(id) {
		logging.Log.Debug("check #%d: the loop it belongs to was stopped while the campus gate was asking, dropping the round", checks)
		return
	}
	if gate.away() {
		// Away. The state says so in its own right, the wait grows towards the bound the
		// configuration sets, and the round is over: no login, no reading of the session.
		streak, wait := s.noteOffCampus(id, base, offCampusWaitBound(cfg), rand.Float64())
		snap.State = StateOffCampus
		// A wait and not a countdown. This sentence is written once and then stays in
		// every snapshot until the machine is back, so a reader who opened the page twelve
		// minutes later read a number that had not moved ("checking again in 11m52s") as
		// though it were still running. It is also not a promise that anything will wait
		// that long: a change of the network or a manual check ends the wait at once. So
		// the number is named as the bound it is, and what a reader does about it is the
		// interface's line, not this one (UX-21).
		snap.Message = fmt.Sprintf("%s, signing in is paused; the next cheap check is no more than %s away",
			gate.reason(cfg), shortDuration(wait))
		// The session-service fields are the last reading, carried rather than cleared:
		// nothing about them was measured this round, so a zero here would read as "the
		// portal refused nothing" and "the session is on no service type", and the page
		// would show a count of 0 for as long as the machine is away and then put back
		// the count it had. The state and CheckedAt already say how old they are.
		snap = carrySessionFields(prev, snap)
		if prev.State != StateOffCampus {
			// gate.reason already opens with "not on the campus network", so this line
			// does not say it again.
			logging.Log.Info("%s; the next cheap check is in %s", gate.reason(cfg), shortDuration(wait))
		} else {
			logging.Log.Debug("still away from the campus network after %d rounds: %s; the next cheap check is in %s",
				streak, gate.reason(cfg), shortDuration(wait))
		}
		logging.Log.Debug("check #%d finished in %d ms: %s", checks, elapsedMS(start), DescribeSnapshot(snap))
		s.publish(id, snap)
		// The look for a release is not tied to the campus network: a machine away from
		// it is often on another network that reaches the forge perfectly well.
		s.checkForUpdate(id, cfg, time.Now())
		return
	}
	if prev.State == StateOffCampus {
		logging.Log.Info("this machine is back on the campus network")
	}

	var st portal.Status
	if gate.PortalAnswered {
		logging.Log.Debug("check #%d: querying portal, previous state %s", checks, prev.State)
		st = client.QueryStatusFromPage(gate.Page)
	} else {
		// The addresses of this machine are inside the campus ranges and the portal does
		// not answer: the machine is on the campus network and the portal is down, which
		// is the portal's own trouble and not a machine that went away. The round below
		// reports it with the state and the growing wait it has always had, and asking the
		// portal a second time here would only spend the timeout again.
		st = portal.Status{Reachable: false, Message: gate.reason(cfg)}
	}
	logging.Log.Debug("check #%d: reachable=%v online=%v clientIp=%q detail=%q",
		checks, st.Reachable, st.Online, st.ClientIP, st.Message)

	// The wait for the portal is where a stop lands: this reading may be older than
	// what the live round has published since, so it is dropped rather than written
	// down, and nothing follows it to the portal.
	if !s.live(id) {
		logging.Log.Debug("check #%d: the loop it belongs to was stopped while the portal was answering, dropping the round", checks)
		return
	}

	if st.Known {
		s.mu.Lock()
		if s.liveLocked(id) {
			s.lastKnownAt = time.Now()
		}
		s.mu.Unlock()
	}

	snap.ClientIP, snap.Account, snap.OnlineSince = st.ClientIP, st.Account, st.OnlineSince

	// The record of a fallback describes the session that is up, so the round that reads
	// the session as down ends it. The next session is either one this program signs in
	// again - which says for itself whether it walked past the first service type - or one
	// somebody else made, and neither is the session the record is about. A round that
	// could not read the session at all says nothing, and leaves the record alone.
	if st.Known && !st.Online {
		s.forgetFallback(id)
	}

	offline := offlineSuffix(lastOnline)
	// Not the same as offline: a portal that answers 502, or does not answer in
	// time, says nothing about whether the session is up.
	unread := notKnownSuffix(lastKnown)

	switch {
	case !st.Reachable:
		// The portal is not answering, which says nothing about the accounts: this
		// is the fault the wait before the next check grows from.
		streak, wait := s.noteTransientFailure(id, base, st.RetryAfter)
		snap.State = StateError
		snap.Message = st.Message
		snap.LastError = st.Message
		if prev.State != StateError || prev.Message != st.Message {
			logging.Log.Warn("portal unreachable: %s", st.Message)
		} else {
			logging.Log.Debug("portal still unreachable: %s", st.Message)
		}
		logBackoff("the portal has been unreachable for", streak, wait, base)
		logRetryAfter(streak, wait, st.RetryAfter, waitCeiling(base))

	case !st.Known:
		// The portal answered but the state could not be read. Taking that for a
		// dropped session would fire a pointless login on every transient failure,
		// so this round does not reconnect, and the session is not reported as
		// broken either: the answer is what could not be read.
		streak, wait := s.noteTransientFailure(id, base, st.RetryAfter)
		snap.State = StateNotKnown
		snap.Message = "session state unknown: " + st.Message
		snap.LastError = snap.Message
		if prev.State != StateNotKnown || prev.Message != snap.Message {
			logging.Log.Warn("cannot read the session state: %s, skipping the reconnect this round%s",
				st.Message, unread)
		} else {
			logging.Log.Debug("session state still unknown: %s", st.Message)
		}
		logBackoff("the portal has answered nothing usable for", streak, wait, base)
		logRetryAfter(streak, wait, st.RetryAfter, waitCeiling(base))

	case st.Online:
		// A session up on another service type of the same entry is signed in
		// again as the first one, when the configuration asks for it. See
		// switchToPreferred.
		if a, ok := s.preferredPending(cfg, st); ok {
			snap = s.switchToPreferred(id, cfg, client, st, snap, a)
			break
		}

		if cfg.CheckInternet {
			snap.InternetChecked = true
			snap.InternetOK = client.ProbeInternet()
		} else {
			snap.InternetOK = true
		}
		snap.State = StateOnline
		internetFailed := snap.InternetChecked && !snap.InternetOK
		if internetFailed {
			snap.Message = "portal online, Internet unreachable"
		}

		if prev.State != StateOnline {
			switch {
			case !down.IsZero():
				logging.Log.Info("session is back online after %s offline (account %s, client ip %s)",
					shortDuration(time.Since(down)), st.Account, st.ClientIP)
			case !lastOnline.IsZero():
				logging.Log.Info("session is online again, last read online %s ago"+
					" (account %s, client ip %s)",
					shortDuration(time.Since(lastOnline)), st.Account,
					st.ClientIP)
			default:
				logging.Log.Info("session is online (account %s, client ip %s)", st.Account, st.ClientIP)
			}
		}
		if internetFailed {
			// Only on the transition: an unreachable probe host would otherwise
			// warn once per check.
			if prev.State != StateOnline || prev.InternetOK {
				logging.Log.Warn("portal reports online but no probe host answered without interception")
			} else {
				logging.Log.Debug("probe hosts still unreachable while the portal reports online")
			}
		}

		s.mu.Lock()
		if s.liveLocked(id) {
			s.lastOnlineAt = time.Now()
			s.failStreak = 0
		}
		s.mu.Unlock()

		snap = s.attribute(id, cfg, st, snap)

	case !cfg.AutoLogin:
		snap.State = StateOffline
		snap.Message = "auto login is disabled"
		if prev.State != StateOffline {
			logging.Log.Warn("session is down but auto login is disabled, staying offline%s", offline)
		}

	case !cfg.Configured():
		snap.State = StateError
		// An entry with no password and a file with no accounts are different
		// faults with different fixes, and the reader only sees this line.
		if cfg.HasAccounts() {
			snap.Message = "the account has no password, open the settings window"
		} else {
			snap.Message = "no account configured, open the settings window"
		}
		snap.LastError = snap.Message
		// Compared by message too: the round before may already have been an
		// Error for another reason, which would hide this one.
		if prev.State != StateError || prev.Message != snap.Message {
			logging.Log.Warn("%s%s", snap.Message, offline)
		}

	default:
		snap = s.signIn(id, cfg, client, st, snap, offline)
	}

	// downSince is what a recovery is measured from, so it is set on the rounds
	// the session was read as not signed in and cleared on the round it was read
	// as signed in. A round that could not read the answer leaves it alone: the
	// session may never have dropped, and the log used to say it had.
	s.mu.Lock()
	if s.liveLocked(id) {
		switch {
		case !st.Reachable || !st.Known:
		case st.Online:
			s.downSince = time.Time{}
		default:
			if s.downSince.IsZero() {
				s.downSince = time.Now()
			}
		}
		if s.backoffWait <= 0 {
			// Nothing in this round was the portal's own trouble, so the run of
			// failures is over and the next check keeps the ordinary interval.
			s.transientStreak = 0
		}
		// This round asked the portal, so whatever run of rounds away from the campus
		// network was going is over and the wait starts growing again from the interval.
		s.offCampusStreak = 0
	}
	s.mu.Unlock()

	// The entries being left alone go into every snapshot, whatever this round
	// ended up doing, so the page can mark them.
	snap.Skipped = s.skipped(time.Now())

	logging.Log.Debug("check #%d finished in %d ms: %s", checks, elapsedMS(start), DescribeSnapshot(snap))
	s.publish(id, snap)

	// After the session has been published, so a release page that answers slowly
	// holds up the next look at the portal and never the one that just happened.
	s.checkForUpdate(id, cfg, time.Now())
}

// reject remembers that an entry was refused, and for how long it is to be left
// alone.
func (s *Service) reject(id uint64, a config.Attempt, res portal.LoginResult, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.liveLocked(id) {
		// A refusal found by a round of a loop that is over would hold an entry back
		// for the live run too.
		return
	}
	s.rejected[a.Key()] = rejection{
		message: res.Message,
		retCode: res.RetCode,
		index:   a.Index,
		until:   now.Add(cooldownPeriod),
	}
}

// cooling reports whether an attempt is still waiting out a refusal.
func (s *Service) cooling(a config.Attempt) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.rejected[a.Key()]
	return ok
}

// pruneRejected forgets the refusals whose wait is over, so their entries are
// tried again.
func (s *Service) pruneRejected(now time.Time) {
	s.mu.Lock()
	expired := s.pruneRejectedLocked(nil, now)
	s.mu.Unlock()
	logExpired(expired)
}

// pruneRejectedLocked is pruneRejected with the lock already held. It appends
// what it drops to dst, so a caller with a buffer to spare keeps this free of
// allocation while s.mu is held; a nil dst allocates only when a wait ends.
func (s *Service) pruneRejectedLocked(dst []rejection, now time.Time) []rejection {
	for key, r := range s.rejected {
		if !now.Before(r.until) {
			delete(s.rejected, key)
			dst = append(dst, r)
		}
	}
	return dst
}

// logExpired reports the refusals whose wait has ended, called after the lock
// is released. Both paths that prune have to log it, signIn for a round that is
// offline and skipped for one that is online.
func logExpired(expired []rejection) {
	for _, r := range expired {
		logging.Log.Info("entry %d is out of its %s cooldown and is tried again (it had been refused: %s, ret_code=%s)",
			r.index+1, shortDuration(cooldownPeriod), r.message, r.retCode)
	}
}

// skipped renders the entries that are being left alone, for the interface, and
// prunes first: an entry a round that never reached signIn let expire must not
// be reported as still being left alone. The locked section allocates nothing.
func (s *Service) skipped(now time.Time) []Skipped {
	s.mu.Lock()
	size := len(s.rejected)
	s.mu.Unlock()

	out := make([]Skipped, 0, size)
	expired := make([]rejection, 0, size)

	s.mu.Lock()
	expired = s.pruneRejectedLocked(expired, now)
	for _, r := range s.rejected {
		retryIn := int(r.until.Sub(now).Round(time.Second).Seconds())
		if retryIn < 1 {
			// The entry is still held back, so "0s" would read as "due now" and
			// a negative value as nonsense. Anything below a second is rounded
			// up to it.
			retryIn = 1
		}
		out = append(out, Skipped{
			Index:    r.index,
			Message:  r.message,
			RetCode:  r.retCode,
			RetryInS: retryIn,
		})
	}
	s.mu.Unlock()

	// slices.SortFunc allocates nothing here; sort.Slice goes through
	// reflect.Swapper on every call.
	slices.SortFunc(out, func(a, b Skipped) int { return cmp.Compare(a.Index, b.Index) })
	logExpired(expired)
	return out
}

// shortestWait is how long until the first skipped entry may be tried again.
func (s *Service) shortestWait(now time.Time) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	var shortest time.Duration
	for _, r := range s.rejected {
		if wait := r.until.Sub(now); shortest == 0 || wait < shortest {
			shortest = wait
		}
	}
	return shortest
}

// notKnownSuffix is how long the session state has not been readable, which is not
// how long the session has been down. Only a round that read the answer can say
// anything about the session, and these are the rounds that did not.
func notKnownSuffix(lastKnown time.Time) string {
	if lastKnown.IsZero() {
		return ""
	}
	return ", the state has not been readable for " +
		shortDuration(time.Since(lastKnown))
}

// offlineSuffix renders ", offline for 4m10s" once a previous online moment is
// known, which keeps the outage duration visible during a long failure run.
func offlineSuffix(lastOnline time.Time) string {
	if lastOnline.IsZero() {
		return ""
	}
	return ", offline for " + shortDuration(time.Since(lastOnline))
}

// noteTransientFailure records a round that ended on the portal's own trouble and
// schedules the check after it: how long from now, and how many such rounds this
// is in a row. retryAfter is what the portal asked for in its answer to that
// round, and 0 when it asked for nothing (see nextBackoff).
func (s *Service) noteTransientFailure(id uint64, base, retryAfter time.Duration) (streak int, wait time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.liveLocked(id) {
		// The wait before the next check is the live loop's to set.
		return 0, 0
	}
	s.transientStreak++
	s.backoffWait = nextBackoff(base, s.transientStreak, rand.Float64(), retryAfter)
	return s.transientStreak, s.backoffWait
}

// waitBeforeNextCheck is how long the loop waits before it checks again: the
// configured interval, or the longer wait the round that just ended earned. A
// round that found this machine away from the campus network schedules the long
// one, and it is read first because the two cannot both apply: a round that could
// not reach the portal at all said nothing about the portal's health.
func (s *Service) waitBeforeNextCheck(base time.Duration) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.offCampusWait > 0 {
		return s.offCampusWait
	}
	if s.backoffWait <= 0 {
		return base
	}
	return s.backoffWait
}

// nextBackoff is how long to wait before the check that follows failures rounds
// in a row that went wrong on the portal's side. The first one waits the ordinary
// interval plus up to backoffJitterFraction of it, so a single failed round is
// retried about as it was before there was any backoff, and never sooner than the
// interval; every failure after it doubles the wait, up to a ceiling of
// max(maxBackoff, base), so an interval the reader set longer than maxBackoff is
// not shortened by a failure; and the same random share is added on top so that
// clients of one campus do not all come back at the same moment. rnd is a value
// in [0,1).
//
// retryAfter is the wait the portal itself asked for in the answer the round got,
// and the wait is at least that: a portal that answers 503 with "Retry-After: 120"
// is limiting this client, and coming back 1.12 s later is how a client talks
// itself into a longer limit. It is a floor and not a target, so a wait that has
// already doubled past it is kept. It is also held to the ceiling above: a portal
// that asks for a year must not turn the loop into one that never asks again, so
// what it asks for is capped at max(maxBackoff, base) and the cap is said in the
// log (see logRetryAfter).
func nextBackoff(base time.Duration, failures int, rnd float64, retryAfter time.Duration) time.Duration {
	if failures <= 0 || base <= 0 {
		// Nothing failed, so there is nothing to spread: the wait is the interval
		// exactly, which is what a round that read the portal keeps.
		return base
	}
	wait := growWait(base, maxBackoff, failures)
	wait = addJitter(wait, float64(wait)*backoffJitterFraction, rnd)
	if retryAfter <= 0 {
		return wait
	}
	return max(wait, min(retryAfter, waitCeiling(base)))
}

// ceilingFor is the bound one wait is held to: the ceiling the caller names, and
// never below base - a reader who set the checks far apart wants them that far apart,
// and neither a failure nor being away from the campus network may make them more
// frequent than that. waitCeiling applies it to maxBackoff, growWait to the ceiling
// its own caller names, so the rule is written here and in neither of them.
func ceilingFor(base, bound time.Duration) time.Duration {
	return max(bound, base)
}

// waitCeiling is the longest wait one failed round may schedule: maxBackoff, or
// the interval itself when the reader set it longer. growWait keeps its growth
// under the same bound, and a Retry-After is held to it too, so that the two
// reasons to wait cannot disagree about how long this program is willing to.
func waitCeiling(base time.Duration) time.Duration {
	return ceilingFor(base, maxBackoff)
}

// growWait is the wait base doubled once for every failure, kept under ceiling and
// never below base, and it is deterministic: the two callers add their own
// randomness, in the direction each of them may go. nextBackoff spreads upwards and
// says so; nextOffCampusWait spreads downwards, so that its ceiling is a ceiling.
// The ceiling is never below base - see ceilingFor, which is where that is decided.
func growWait(base, ceiling time.Duration, failures int) time.Duration {
	if failures <= 0 || base <= 0 {
		return base
	}
	limit := ceilingFor(base, ceiling)
	wait := base
	for i := 1; i < failures && wait < limit; i++ {
		wait *= 2
	}
	if wait > limit {
		wait = limit
	}
	return wait
}

// addJitter is the shape the jittered waits this file and its neighbours share: floor plus
// spread at the draw rnd, and never below the floor - a draw at or below zero adds
// nothing, a draw above one adds the whole spread. rnd is a value in [0,1).
//
// spread is the part added at a draw of 1, in nanoseconds as a float rather than a
// Duration: one product truncated once at the end is the arithmetic both callers do,
// and a Duration would truncate it before the draw is applied - a 5ns wait gains 1ns
// at a draw of 0.8 and nothing at the same draw through one. It may be negative, and
// then the result falls below the floor by what the draw takes away.
func addJitter(floor time.Duration, spread float64, rnd float64) time.Duration {
	switch {
	case rnd <= 0:
		return floor
	case rnd > 1:
		rnd = 1
	}
	return floor + time.Duration(spread*rnd)
}

// wait pauses the round. The pause is the one the service was built with, so a
// test has the waits reported to it instead of spending them. The field is read
// under the lock, which lets a test set it on a service that is already running.
func (s *Service) wait(d time.Duration) {
	if d <= 0 {
		return
	}
	s.mu.Lock()
	sleep := s.sleep
	s.mu.Unlock()
	if sleep != nil {
		sleep(d)
	}
}

// logBackoff says that the loop is waiting longer than its interval because rounds
// in a row went wrong on the portal's side. Said as a warning once, on the round
// whose wait has just doubled, and only in the debug log after that, so a long
// outage does not fill the log with the same line. The round is told by its streak
// rather than by the wait, because every round draws the jitter again and so
// changes the wait a little, which would put a warning in the log every time.
func logBackoff(what string, streak int, wait, base time.Duration) {
	if wait <= base {
		return
	}
	line := fmt.Sprintf("%s %d checks in a row, the next check is in %s instead of %s",
		what, streak, shortDuration(wait), shortDuration(base))
	if streak == 2 {
		logging.Log.Warn("%s", line)
		return
	}
	logging.Log.Debug("%s", line)
}

// logRetryAfter says what the portal asked this program to wait and what the loop
// does with it. Nothing about it is silent: the number that came off the wire, or
// the ceiling it was held to, is in the log, because a check that comes back two
// minutes later is otherwise indistinguishable from one that is stuck.
//
// Said as a warning on the round the ask first arrives and in the debug log after
// that, for logBackoff's reason: a portal that keeps answering "wait two minutes"
// would otherwise write the same sentence every other check.
func logRetryAfter(streak int, wait, retryAfter, ceiling time.Duration) {
	if retryAfter <= 0 {
		// The portal asked for nothing, which is where every answer without the
		// header ends up: there is nothing to adopt and nothing to say.
		return
	}
	line := fmt.Sprintf("the portal asked for %s before the next request, so the next check is in %s",
		shortDuration(retryAfter), shortDuration(wait))
	if retryAfter > ceiling {
		line = fmt.Sprintf("the portal asked for %s before the next request, which is past the %s this program waits for a portal's own trouble: the wait is capped at %s, so the next check is in %s",
			shortDuration(retryAfter), shortDuration(ceiling), shortDuration(ceiling), shortDuration(wait))
	}
	if streak <= 1 {
		logging.Log.Warn("%s", line)
		return
	}
	logging.Log.Debug("%s", line)
}

// logSeconds is a wait in whole seconds, for the log line that says when the next
// try is.
func logSeconds(d time.Duration) int {
	return int(d.Round(time.Second) / time.Second)
}
