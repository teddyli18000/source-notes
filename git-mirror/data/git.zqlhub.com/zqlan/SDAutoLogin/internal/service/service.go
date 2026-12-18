// Package service polls the portal on a timer and signs back in when the
// session has been dropped.
package service

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"sdautologin/internal/config"
	"sdautologin/internal/logging"
	"sdautologin/internal/platform"
	"sdautologin/internal/portal"
	"sdautologin/internal/update"
)

// State is the session state as shown to the user.
type State int

const (
	StateUnknown State = iota
	StateOnline
	StateOffline
	StateLoggingIn
	StateError
	// StateNotKnown is the portal answering without saying anything usable about
	// this client. The session is neither known up nor known down, so no sign-in
	// is submitted, and the state is its own: a portal that answers 502 for a
	// minute is not a broken session, and the tray colours the two differently.
	StateNotKnown
	// StateOffCampus is this machine not being on the campus network at all: the
	// portal does not answer, or its own addresses are outside the ranges the
	// configuration names. Nothing about the session can be read from there and
	// nothing can be signed in, so a round is a cheap look that says whether the
	// machine is back, and the wait between those looks is long. It is a state of its
	// own because it is neither a broken session (Offline) nor a symptom (Error): a
	// laptop carried home in the evening is not a fault to report.
	StateOffCampus
)

func (s State) String() string {
	switch s {
	case StateOnline:
		return "Online"
	case StateOffline:
		return "Offline"
	case StateLoggingIn:
		return "Signing in"
	case StateError:
		return "Error"
	case StateNotKnown:
		return "State unknown"
	case StateOffCampus:
		return "Off campus"
	default:
		return "Checking"
	}
}

// Code is the stable identifier of a state: the "state" field of the settings
// API and the suffix of the i18n key "state.<code>", so the page and the tray
// label one state one way.
func (s State) Code() string {
	switch s {
	case StateOnline:
		return "online"
	case StateOffline:
		return "offline"
	case StateLoggingIn:
		return "loggingIn"
	case StateError:
		return "error"
	case StateNotKnown:
		return "unknown"
	case StateOffCampus:
		return "offCampus"
	default:
		return "checking"
	}
}

// MessageKeyWaitingForFirstCheck is the wording key of the one message this package
// has wording of its own for: the line about a program that has not finished a round
// yet. Message stays the English sentence it always was - the log and a report keep
// it, and it is what a program without a key would still send - but a reader is
// shown the wording of this key, in the language the interface is set to.
//
// A key and not the wording: the string table lives in internal/i18n and this package
// writes the log, so nothing here knows what the interface reads. That is also why
// the key travels to the page beside the sentence instead of the sentence being
// recognised there by its words - a rewording here cannot leave the page showing
// English, since the key moves with the message it words.
const MessageKeyWaitingForFirstCheck = "status.waitingFirstCheck"

// Snapshot is what the UI renders.
type Snapshot struct {
	State       State
	ClientIP    string
	Account     string
	OnlineSince string
	Message     string
	// MessageKey is the string-table key of Message, set only for a message this
	// package has wording of its own for (see MessageKeyWaitingForFirstCheck above).
	// Empty means Message is the sentence to show as written.
	MessageKey      string
	LastLoginAt     string
	LastError       string
	InternetChecked bool
	InternetOK      bool
	// CheckedAt is when this round read the portal, as UTC in RFC 3339. The page
	// polls faster than the loop runs and a round can take a while on a slow
	// portal, so without it a reader cannot tell a state that is current from one
	// that was measured minutes ago.
	CheckedAt string
	// checkedAtMono is the same instant as CheckedAt, by the clock that does not move
	// when the system's own time is set. CheckedAgoS is counted from it and never from
	// the stamp above: a reader who sets the clock forward would otherwise read the
	// reading that arrived a second ago as hours old, and one who sets it back would
	// read a negative age. It travels in the snapshot rather than beside it because the
	// two have to belong to one reading: a round takes a while on a slow portal, and an
	// instant taken anywhere else would count the wrong seconds.
	checkedAtMono time.Time
	// CheckedAgoS is how many whole seconds ago that was. Service.Snapshot fills it in,
	// since the age grows with the reading and a snapshot that was just published is no
	// seconds old; the payload carries it as it is, and nothing re-derives it from the
	// stamp. It is what the page shows. Never negative.
	CheckedAgoS int

	// Entry names the account the session was signed in with and EntryIndex is
	// its position in the login list, so the page can mark the entry in use.
	// EntryIndex is -1 while nothing has signed in.
	Entry      string
	EntryIndex int
	// UsedISP is the service type of that entry the portal says the session is
	// on: the suffix the entry was submitted with, empty for the campus network
	// itself.
	UsedISP string
	// Skipped lists the entries being left alone for a while: the portal refused
	// them for a reason time will not fix.
	Skipped []Skipped
	// PreferredISP is the first service type its entry names, the one the session
	// should be on. MoveToPreferred is a field of its own because the campus
	// network is an empty suffix, so the value alone cannot say "nothing to do".
	PreferredISP    string
	MoveToPreferred bool
	// SwitchRefused is what the portal answered when it would not sign in again
	// to move the session, or nil when no such sign-in is outstanding: none was
	// tried, the try worked, or the session is where its entry puts it first.
	SwitchRefused *Refusal
	// PreferredRefusals is how many times the portal has refused that move for the
	// session that is up, and PreferredRefused is whether those refusals have used up
	// the attempts the configuration allows. Both are kept apart from SwitchRefused
	// because a refusal that is still being counted is a move that will be tried
	// again, and one that has spent its attempts is a session the reader has to move
	// themselves.
	PreferredRefused  bool
	PreferredRefusals int

	// Degraded says the sign-in that put this session up walked past the first service
	// type of its entry - the operator refused it - and landed on another one, the
	// campus network itself being the usual one. DegradedTo is the service type the
	// session ended up on and Preferred the one it should have been on, both empty for
	// the campus network, so the page and the tray can name them.
	//
	// It reports a fallback this run made, not the reading "the session is on a type
	// other than its entry's first": a session the reader moved by hand - from the
	// settings page's switch, or on the portal's own page - is on such a type too, and
	// calling that a fallback is the program telling the reader what they did. The
	// portal says where the session is and never why, so the why is not read off it; see
	// recallFallback. MoveToPreferred beside it is the neutral fact and is true for both.
	Degraded   bool
	DegradedTo string
	Preferred  string
	// Update is what the last look for a newer release found, or nil while the
	// check is off or has not run yet. It is separate from the session: the tray
	// and the page show both, and a release page that cannot be reached touches
	// nothing else here.
	Update *Update
}

// Update is what a look at the release page found, and what was done about it.
// The fields answer the same questions the update command prints.
type Update struct {
	// CheckedAt is when the forge was asked, as UTC in RFC 3339, the same form
	// the session reading above uses so the page reads both one way.
	CheckedAt string
	// Message is the one line to show a reader: what was found, or what was
	// installed.
	Message string
	// Current and Latest are the versions that were compared, and Channel is
	// which releases the look was allowed to take. Latest is empty when nothing
	// is newer.
	Current string
	Latest  string
	Channel string
	Newer   bool
	// Signed is whether this build can check what it downloads, and Installable
	// whether this copy could put the release in place; Reason says why not.
	Signed      bool
	Installable bool
	Reason      string
	// Installed is the program file a release was written over, empty when
	// nothing was installed.
	Installed string
}

// Updater is the look for a newer release, and the install of one this copy can
// take. The repository address, the version this build carries and the program
// file to replace all live in internal/app, which imports this package, so the
// implementation is handed in from there. A test hands in its own.
type Updater interface {
	// Check looks for a newer release on ch and reports what it found.
	Check(ctx context.Context, ch update.Channel) (update.Check, error)
	// Install puts a release in place and returns the path it wrote.
	Install(ctx context.Context, rel update.Release) (string, error)
}

// Refusal is what the portal answered when it would not do something, kept so
// the settings page can say it in the language of its own interface.
type Refusal struct {
	Message string
	RetCode string
}

// Skipped is one entry of the login list that is not being tried, why, and how
// much of the wait is left.
type Skipped struct {
	Index int
	// Message is what the portal said and RetCode is the number it answered
	// with, so the page can say the same thing in its own interface language.
	Message  string
	RetCode  string
	RetryInS int
}

// stopWaitTimeout is how long Stop waits for the check that is running, and
// updateStopTimeout how long it waits for a look at the release page once that
// look has been cancelled. The portal requests of a run are bound to the context
// of that run and are cancelled before Stop waits (see stopLocked), so a check
// that is inside one ends at once and this bound is the last resort for the ones
// that are not: a resolver that will not answer, a check whose cancellation is
// still being delivered. A check given up on ends by itself. Both are variables
// so a test does not have to spend them.
var (
	stopWaitTimeout   = 30 * time.Second
	updateStopTimeout = 5 * time.Second
)

// rejection is a definitively refused attempt and the moment it may be tried
// again.
type rejection struct {
	message string
	retCode string
	index   int
	until   time.Time
}

// Service polls the portal and signs back in when the session is gone.
type Service struct {
	mu sync.Mutex
	// lifeMu serializes starting, stopping and restarting the loop, which mu
	// cannot do: Stop releases mu while it waits for the loop to finish, and the
	// loop takes it again on its way out. Two callers would otherwise interleave
	// their swaps.
	lifeMu    sync.Mutex
	cfg       *config.Config
	client    *portal.Client
	listener  func(Snapshot)
	snap      Snapshot
	lastLogin string
	running   bool
	stopCh    chan struct{}
	// done is closed by the loop as it returns, so a restart can wait for the
	// loop it stopped before it hands the new configuration over.
	done      chan struct{}
	triggerCh chan struct{}
	// runID is the generation of the check loop that is allowed to act, and 0
	// while no loop is running. A check cannot be aborted from the outside, so a
	// loop that Stop gave up waiting for is still inside one when the next run
	// begins, and it would otherwise publish what it read over the newer state and
	// sign in a second time. Every side effect of a round is conditioned on its own
	// generation still being this one, so a round that outlives its loop finishes
	// the request it is in and drops what it read.
	runID uint64
	// runSeq is the counter runID is taken from. It only grows, so a generation a
	// stop invalidated can never be taken for the run that follows it.
	runSeq uint64
	// runCtx is the context the requests of that run belong to, and cancelRun ends
	// them. Stopping the loop cancels it before it waits, so a login that is in
	// flight is aborted rather than left to land behind the next run's back; the
	// portal client is handed runCtx by startLocked. They are replaced by every
	// start, so the context of a run cannot be cancelled by the stop of another.
	runCtx    context.Context
	cancelRun context.CancelFunc

	checks       int64
	attempts     int64
	failStreak   int64
	lastOnlineAt time.Time
	// lastKnownAt is the last round the portal said something usable about this
	// client, whether or not the session was up.
	lastKnownAt time.Time
	// downSince is when the session was last read as not signed in while the
	// portal could be read at all, so a recovery is measured from it. Measuring
	// from the last online reading reported an outage for every round in which
	// the answer could not be read, and those say nothing about the session.
	downSince time.Time
	// activeIndex and activeEntry are the entry of the login list the session is
	// on. Later snapshots name the entry from here. activeIndex is -1 while
	// nothing is known.
	activeIndex int
	activeEntry string
	// rejected holds the attempts the portal refused for a reason of its own,
	// keyed by config.Attempt.Key, so the check walks past a broken account
	// instead of submitting it every interval.
	rejected map[string]rejection
	// switchAskedAt is when this session was last signed in again to move it onto
	// the service type its entry puts first. The portal is not asked again until
	// switchRetryPeriod has passed, and switchRefused holds the answer it gave.
	switchAskedAt time.Time
	switchRefused *Refusal
	// switchTransientAt is when the portal last failed to answer that request at
	// all. It is kept apart from switchAskedAt because the two waits differ: a
	// word from the portal earns switchRetryPeriod, its silence earns
	// switchTransientRetry.
	switchTransientAt time.Time
	// switchRefusals is how many times the portal has refused that move for the
	// session that is up. The configuration bounds it: PreferredMoveLimit sign-ins are
	// spent and then the move is given up on, because a portal that keeps saying no
	// will keep saying no, and every attempt is a login submitted against a working
	// session. Zero in the configuration means no bound.
	switchRefusals int
	// fellBack and fellBackTo are the fallback this run's own sign-in made for the
	// session that is up: fellBackTo is the service type it landed on, and fellBack is
	// false when the sign-in landed on the type its entry puts first, or when nothing
	// has signed in since this run started. The portal says where the session is and
	// never why, so a session on another type is remembered here only when this program
	// is the one that walked the login list to get there. A restart forgets it, and a
	// session read after one is reported as the reading it is: on a type its entry does
	// not put first, with the way back offered, and not as a fallback nobody witnessed.
	fellBack   bool
	fellBackTo string
	// networkEvents is the system's notification of a change of this machine's
	// network, and the way to stop watching it. It is a field so that a test can put
	// a channel of its own in place of the notification: the real one arrives when an
	// interface goes down or an address is handed out, which no test can arrange, and
	// what has to be right is the path from a change to the round that follows it.
	// NewService fills it with the platform's.
	//
	// The two channels are the platform's contract: the first carries real changes of
	// the network, the second the periodic fallback's wake-ups, which are not changes.
	// A round is only ever started from the first - see wakeOnNetworkChange.
	networkEvents func(context.Context) (<-chan struct{}, <-chan struct{}, func())
	// updates is the look for a newer release, or nil when no one handed one in
	// and the forge is left alone.
	updates Updater
	// nextUpdateAt is the earliest moment the forge may be asked again, set when
	// a look starts so a release page that cannot be reached is not asked on
	// every check either.
	nextUpdateAt time.Time
	// update is the result of the last look, kept here because every snapshot is
	// built from scratch and the tray and the page show it until the next look.
	update *Update
	// updateWG tracks the look for a newer release. It runs on its own, so a
	// download of a few megabytes cannot hold up the next look at the portal,
	// which is the thing this program is for.
	updateWG sync.WaitGroup
	// updateCtx bounds that look: Stop cancels it, so a download in flight does
	// not decide how long the program takes to close. startLocked gives every run
	// a context of its own, the one a run used being cancelled as that run ends.
	updateCtx     context.Context
	cancelUpdates context.CancelFunc
	// sleep is the pause a round makes between two accounts of the login list. It
	// is a field so a test can have the waits reported to it instead of spending
	// them.
	sleep func(time.Duration)
	// transientStreak counts the checks in a row that ended on the portal's own
	// trouble, and backoffWait is the wait the round that just finished scheduled
	// for the next check. Both are per-round: the loop reads them once the round
	// has ended.
	transientStreak int
	backoffWait     time.Duration
	// offCampusStreak counts the rounds in a row that found this machine away from the
	// campus network, and offCampusWait is the wait such a round scheduled. They are
	// per-round in the same way, and kept apart from the two above because what they
	// measure is not the portal's trouble: a machine away from the campus network has
	// nothing wrong with it, and the wait grows towards the much longer bound the
	// configuration sets rather than towards maxBackoff.
	offCampusStreak int
	offCampusWait   time.Duration
	// lastRoundAt is when the round that is running now began. A change of the network
	// arriving a moment after one is not news - a link that comes back makes several
	// events, and a round has just asked the portal everything they could have told
	// it - so the loop drops it. See networkEventSpacing.
	lastRoundAt time.Time
}

func NewService(cfg *config.Config) *Service {
	// A look at the release page can be asked for before the loop is started, so
	// the first context is made here as well as in startLocked.
	updateCtx, cancelUpdates := context.WithCancel(context.Background())
	return &Service{
		cfg:           cfg,
		client:        portal.NewClient(cfg),
		triggerCh:     make(chan struct{}, 1),
		networkEvents: platform.WatchNetworkChanges,
		rejected:      map[string]rejection{},
		activeIndex:   -1,
		sleep:         time.Sleep,
		updateCtx:     updateCtx,
		cancelUpdates: cancelUpdates,
		snap: Snapshot{
			State: StateUnknown,
			// The one line the page can show before any round has run. It carries its
			// key as well: this sentence is read out in the interface language, and a
			// Chinese page was showing - and, since the status strip is now a live
			// region, reading out - this English one.
			Message:    "waiting for first check",
			MessageKey: MessageKeyWaitingForFirstCheck,
			EntryIndex: -1,
		},
	}
}

// SetListener registers the status callback. It runs on the worker goroutine.
func (s *Service) SetListener(f func(Snapshot)) {
	s.mu.Lock()
	s.listener = f
	s.mu.Unlock()
}

// SetUpdater hands the loop the look for a newer release. It is called once,
// before the loop starts; without it the forge is never asked.
func (s *Service) SetUpdater(u Updater) {
	s.mu.Lock()
	s.updates = u
	s.mu.Unlock()
}

// Snapshot is the last reading published to the interface, with its age filled in.
// The age is answered here and not where the snapshot is published, because the age
// grows with the reading and the snapshot a round has just published is no seconds old:
// a page that polls every five seconds asks the moment it renders, which is the moment
// that matters.
func (s *Service) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	snap := s.snap
	snap.CheckedAgoS = secondsSince(snap.checkedAtMono)
	return snap
}

// secondsSince is how many whole seconds ago the instant was, counted on the monotonic
// clock the system's own time cannot move. An instant the wall clock has been set back
// over, and the zero instant of a round that never ran, are both 0: an age is never
// negative, since "-3 seconds ago" is not a reading this program can have.
func secondsSince(instant time.Time) int {
	if instant.IsZero() {
		return 0
	}
	ago := time.Since(instant)
	if ago <= 0 {
		return 0
	}
	return int(ago / time.Second)
}

func (s *Service) Start() {
	s.lifeMu.Lock()
	defer s.lifeMu.Unlock()
	s.startLocked()
}

func (s *Service) startLocked() {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return
	}
	s.running = true
	// The generation this run and every round of it are keyed to. Taken under the
	// lock the loop's side effects check it under, and from a counter that only
	// grows, so no run can be mistaken for the one before it.
	s.runSeq++
	s.runID = s.runSeq
	id := s.runID
	stop := make(chan struct{})
	done := make(chan struct{})
	s.stopCh = stop
	s.done = done
	// A context of its own for the looks at the release page: the one the previous
	// run used was cancelled as that run was stopped, and a cancelled context
	// would refuse every look this run makes.
	s.updateCtx, s.cancelUpdates = context.WithCancel(context.Background())
	// The context of this run, made where the generation is made: a round is keyed
	// to the generation, and the requests it makes belong to the context of the
	// same run. stopLocked cancels it, which is what aborts a login that is in
	// flight, and the next start gets a context of its own.
	s.runCtx, s.cancelRun = context.WithCancel(context.Background())
	if s.client == nil {
		s.client = portal.NewClientWithContext(s.runCtx, s.cfg)
	} else {
		// The transports are shared, so a run that begins on the same configuration
		// does not build another one.
		s.client = s.client.WithContext(s.runCtx)
	}
	cfg := s.cfg
	s.mu.Unlock()

	go s.loop(id, stop, done, time.Duration(cfg.CheckIntervalSeconds)*time.Second)
	logging.Log.Info("service started: %s", cfg.Summary())
}

// Stop ends the check loop and waits for it to have finished: a loop caught in
// the middle of a check would otherwise carry on with the configuration and
// client the restart replaced. It must not be called from the loop itself.
func (s *Service) Stop() {
	s.lifeMu.Lock()
	defer s.lifeMu.Unlock()
	s.stopLocked()
}

func (s *Service) stopLocked() {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return
	}
	s.running = false
	// Invalidated before the wait, which is the whole point of the generation: a
	// loop that outlives this wait is one whose check can no longer be taken back,
	// and from here on nothing it reads reaches the interface, the statistics or the
	// portal. The next run takes the generation after this one, so the round that is
	// still in flight is not the live one either.
	stopped := s.runID
	s.runID = 0
	close(s.stopCh)
	done := s.done
	cancelRun := s.cancelRun
	cancelUpdates := s.cancelUpdates
	s.mu.Unlock()

	// Before the wait, which is what makes the wait short and the stop final: a
	// login that is in flight is aborted here, so the loop ends instead of being
	// given up on at the bound, and the request cannot reach the portal after the
	// next run has signed in. The generation above still decides what a round may
	// do with an answer that had already arrived when this ran.
	//
	// This is the case the bound only papered over. With the shipped
	// httpTimeoutSeconds of 6, a login cannot outlive the 30 s wait, so stopping
	// and starting again did not make a second login: Stop waited the request out.
	// It did whenever the configuration raised httpTimeoutSeconds above 30 (allowed,
	// up to 900) or when the several requests of one round added up past the wait.
	// There the request stayed in flight, the next loop submitted its own, and the
	// portal was asked to sign in twice — the second time for the account the reader
	// had just replaced. Both of those now end here instead.
	if cancelRun != nil {
		cancelRun()
	}

	// Waited for outside the lock: the loop takes it again on its way out. The
	// requests of the run were just cancelled, so a check that was waiting on the
	// portal is ending while this waits; the bound stays as the last resort for a
	// check that is not inside one, and neither a slow portal nor anything else
	// holds the program open. A loop given up on ends by itself, as soon as the
	// check it is in finishes, and nothing on that path writes to a channel of a
	// run that is over.
	asked := time.Now()
	if !waitClosed(done, stopWaitTimeout) {
		logging.Log.Warn("the check loop is still in a check %s after it was asked to stop and its requests were cancelled; closing anyway, it ends on its own and its generation (%d) is no longer the live one, so the round it is in cannot publish or sign in",
			shortDuration(time.Since(asked)), stopped)
	}
	// And the look for a newer release, which is not the loop's to end: it is a
	// download, and one may be running when the program is stopped. It is
	// cancelled first, so the wait for it is short.
	if cancelUpdates != nil {
		cancelUpdates()
	}
	if !waitGroup(&s.updateWG, updateStopTimeout) {
		logging.Log.Warn("a look for a newer release did not end within %s of being cancelled; leaving it to finish on its own",
			shortDuration(updateStopTimeout))
	}

	checks, attempts := s.stats()
	logging.Log.Debug("service stopped (checks=%d, login attempts=%d, the loop ended %s after it was asked to)",
		checks, attempts, time.Since(asked).Round(time.Millisecond))
}

func (s *Service) stats() (checks, attempts int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.checks, s.attempts
}

// Restart applies a new configuration without recreating the Service. The
// entries that were refused before are given another chance, since the settings
// this call installs may be what was wrong with one of them.
func (s *Service) Restart(cfg *config.Config) {
	logging.Log.Debug("restarting the check loop on new settings: %s", cfg.Summary())
	// The whole of it is one critical section. The loop being replaced has to be
	// gone before the configuration is swapped and its replacement is started,
	// and a second caller must not get in between those three steps: it would
	// start a loop that the first caller then overwrites the configuration of.
	s.lifeMu.Lock()
	defer s.lifeMu.Unlock()

	s.stopLocked()
	s.mu.Lock()
	s.cfg = cfg
	s.client = portal.NewClient(cfg)
	s.rejected = map[string]rejection{}
	// The settings may be what was wrong: a service type was added, the order
	// changed, the option turned on. A session that was left alone is asked about
	// again at once.
	s.switchAskedAt = time.Time{}
	s.switchRefused = nil
	s.switchTransientAt = time.Time{}
	s.switchRefusals = 0
	s.mu.Unlock()
	s.startLocked()
}

// Trigger asks for an immediate check; it never blocks. An entry that was being
// skipped is tried again, since a check asked for now usually follows a fix.
func (s *Service) Trigger() {
	s.mu.Lock()
	s.rejected = map[string]rejection{}
	s.mu.Unlock()
	select {
	case s.triggerCh <- struct{}{}:
	default:
	}
}

// liveLocked reports whether id is still the generation whose round may act. The
// lock must be held.
func (s *Service) liveLocked(id uint64) bool {
	return s.runID == id
}

// live is liveLocked with the lock taken.
func (s *Service) live(id uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.liveLocked(id)
}

// updateInterval is how long between two looks for a newer release. The check
// loop runs once per interval, fifteen seconds by default, and a release is
// published rarely, so the two are hours apart; a look that failed waits the
// same, being best effort. It is a variable so a test does not have to spend the
// wait.
var updateInterval = 6 * time.Hour

// checkForUpdate looks for a newer release when the reader asked for it and
// enough time has passed, and installs what it found when this copy can take it.
//
// It shares nothing with the session but the snapshot: a release page that
// cannot be reached is a line in the log, and nothing here signs in or reports
// the session as broken.
func (s *Service) checkForUpdate(id uint64, cfg *config.Config, now time.Time) {
	// The switch is the reader's, and it is off until they turn it on: with it
	// off the forge is not asked for a check and not asked for an install.
	if !cfg.CheckForUpdates {
		return
	}
	s.mu.Lock()
	if !s.liveLocked(id) {
		// A round of a loop that is over may not start a look either: it would be a
		// request nothing is waiting for, and it would publish its answer as the
		// current one.
		s.mu.Unlock()
		return
	}
	up, due := s.updates, !now.Before(s.nextUpdateAt)
	ctx := s.updateCtx
	if due {
		// Recorded before the request, so a forge that cannot be reached is not
		// asked again on the next check either.
		s.nextUpdateAt = now.Add(updateInterval)
	}
	s.mu.Unlock()
	if up == nil || !due {
		return
	}

	// Off the loop. A release is a few megabytes, and the loop's next job is to
	// ask the portal whether the session is still up.
	s.updateWG.Add(1)
	go func() {
		defer s.updateWG.Done()
		s.lookForUpdate(ctx, cfg, up)
	}()
}

// lookForUpdate is the look itself, on a goroutine of its own. The context is the
// one the run made for it and is cancelled when the loop is stopped, so a download
// in flight does not decide how long the program takes to close.
func (s *Service) lookForUpdate(ctx context.Context, cfg *config.Config, up Updater) {
	channel := cfg.UpdateChannelValue()
	logging.Log.Debug("check: looking for a newer release on the %s channel", channel)
	check, err := up.Check(ctx, channel)
	if err != nil {
		logging.Log.Warn("could not ask the release page: %v", err)
		return
	}

	out := updateFrom(check)
	// Published before anything is downloaded, so the page and the tray show the
	// release while an install is still running.
	s.noteUpdate(out)

	switch {
	case !check.Newer:
		logging.Log.Info("%s", check.Describe())
	case !check.Signed:
		// Nothing is downloaded while the release cannot be checked: what the
		// server handed over would be what runs.
		logging.Log.Warn("%s", check.Describe())
	case !check.Install.Possible:
		// The ordinary answer for a copy a package manager owns, and not a fault.
		logging.Log.Info("%s", check.Describe())
	default:
		path, err := up.Install(ctx, check.Release)
		if err != nil {
			logging.Log.Warn("could not install %s: %v", check.Latest, err)
			return
		}
		out.Installed = path
		out.Message = check.Latest + " was installed over " + path +
			", it takes effect on the next start"
		logging.Log.Info("%s", out.Message)
		s.noteUpdate(out)
	}
}

// updateFrom is what a look at the forge found, as the snapshot carries it.
func updateFrom(c update.Check) *Update {
	out := &Update{
		CheckedAt:   time.Now().UTC().Format(time.RFC3339),
		Message:     c.Describe(),
		Current:     c.Current,
		Latest:      c.Latest,
		Channel:     string(c.Channel),
		Newer:       c.Newer,
		Signed:      c.Signed,
		Installable: c.Install.Possible,
	}
	if !c.Install.Possible {
		out.Reason = c.Install.Reason
	}
	return out
}

// CheckForUpdateNow looks for a newer release at once, and answers whether there
// was anything to look with.
//
// This is the reader asking, so it runs whether or not the switch is on: the
// switch covers the automatic look, the same way the update command ignores it.
// The interval is skipped for the same reason. The look is on its own goroutine,
// as every look is, so the caller is not held while a release is downloaded.
func (s *Service) CheckForUpdateNow() bool {
	s.mu.Lock()
	up, cfg := s.updates, s.cfg
	if s.updateCtx == nil || s.updateCtx.Err() != nil {
		// The run that is over cancelled the context it used on its way out, and
		// the reader is asking anyway: this look needs one nothing has cancelled.
		s.updateCtx, s.cancelUpdates = context.WithCancel(context.Background())
	}
	ctx := s.updateCtx
	s.mu.Unlock()
	if up == nil || cfg == nil {
		return false
	}
	s.updateWG.Add(1)
	go func() {
		defer s.updateWG.Done()
		s.lookForUpdate(ctx, cfg, up)
	}()
	return true
}

// noteUpdate keeps what a look found and wakes the loop to publish it.
//
// The loop is the only publisher. A snapshot written from the look itself could
// be older than the one a check is about to publish, and the interface would go
// back a step: the session shown would be the one from before that check.
func (s *Service) noteUpdate(u *Update) {
	s.mu.Lock()
	s.update = u
	s.mu.Unlock()
	select {
	case s.triggerCh <- struct{}{}:
	default:
	}
}

// publish hands snap to the interface on behalf of the round of generation id. A
// round whose loop is gone publishes nothing: what it read is older than what the
// live round has put there since, and the page would go back a step.
func (s *Service) publish(id uint64, snap Snapshot) {
	s.mu.Lock()
	if !s.liveLocked(id) {
		s.mu.Unlock()
		logging.Log.Debug("not publishing %s: the round belongs to a loop that was stopped", DescribeSnapshot(snap))
		return
	}
	s.snap = snap
	f := s.listener
	s.mu.Unlock()
	if f != nil {
		// Asked again after the lock is released, because a stop can land in between:
		// the snapshot is dropped rather than shown over the one the next run has
		// published. The listener is called without the lock, as it calls into the
		// interface, so this is as narrow as the window gets.
		if !s.live(id) {
			return
		}
		logging.Log.Debug("publishing status to ui: %s", DescribeSnapshot(snap))
		f(snap)
	}
}

// DescribeSnapshot renders a snapshot as one line for the log.
func DescribeSnapshot(s Snapshot) string {
	out := s.State.String()
	if s.Message != "" {
		out += ": " + s.Message
	}
	if s.ClientIP != "" {
		out += " (ip " + s.ClientIP + ")"
	}
	if s.Account != "" {
		out += " (account " + s.Account + ")"
	}
	// Left out when the message already names it, as the line written right
	// after a successful sign-in does.
	if s.Entry != "" && !strings.Contains(s.Message, s.Entry) {
		out += fmt.Sprintf(" (entry %d: %s)", s.EntryIndex+1, s.Entry)
	}
	if s.Degraded {
		out += fmt.Sprintf(" (on %s, %s was refused)", config.OperatorName(s.DegradedTo), config.OperatorName(s.Preferred))
	}
	if s.PreferredRefused {
		out += fmt.Sprintf(" (the move onto %s was given up after %d refusals)", config.OperatorName(s.PreferredISP), s.PreferredRefusals)
	}
	if len(s.Skipped) > 0 {
		for _, skip := range s.Skipped {
			out += fmt.Sprintf(" (entry %d skipped for %ds: %s)", skip.Index+1, skip.RetryInS, skip.Message)
		}
	}
	return out
}

func shortDuration(d time.Duration) string {
	if d < time.Second {
		return d.Round(time.Millisecond).String()
	}
	return d.Round(time.Second).String()
}

// elapsedMS is how long a step took, in whole milliseconds, for the log lines.
func elapsedMS(start time.Time) int64 {
	return time.Since(start).Milliseconds()
}

// waitClosed waits for ch to be closed, for at most limit, and reports whether it
// was.
func waitClosed(ch <-chan struct{}, limit time.Duration) bool {
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case <-ch:
		return true
	case <-timer.C:
		return false
	}
}

// waitGroup is WaitGroup.Wait with a bound. The goroutine it starts ends as soon
// as the group does, so giving up on the wait leaves nothing of its own behind.
func waitGroup(wg *sync.WaitGroup, limit time.Duration) bool {
	done := make(chan struct{})
	go func() {
		defer close(done)
		wg.Wait()
	}()
	return waitClosed(done, limit)
}
