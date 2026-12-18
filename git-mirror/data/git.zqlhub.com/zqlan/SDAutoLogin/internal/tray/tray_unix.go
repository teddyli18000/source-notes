//go:build (linux || darwin) && !notray

package tray

import (
	"sync"
	"sync/atomic"
	"time"

	"fyne.io/systray"

	"sdautologin/internal/app"
	"sdautologin/internal/brand"
	"sdautologin/internal/config"
	"sdautologin/internal/i18n"
	"sdautologin/internal/logging"
	"sdautologin/internal/platform"
	"sdautologin/internal/service"
)

// HasTray reports whether this build puts up a tray icon. A build that says no
// is made for the machines that have no desktop session to put one in.
const HasTray = true

// Run provides the Linux / macOS tray through fyne.io/systray and blocks until it
// quits. On Linux that is a pure Go D-Bus StatusNotifierItem; a machine with no
// session bus has no tray, so the caller's fallback is taken here.
func Run(state *app.AppState, opts Options, fallback func(*app.Server)) {
	if err := sessionBusError(); err != nil {
		logging.Log.Warn("no session bus to put a tray icon on (%v), running without one", err)
		// No server was built here: the toolkit was to build one once it had an
		// icon to go with it, so the fallback has to make its own.
		fallback(nil)
		return
	}

	// The tap handler is registered before the event loop starts: the Linux
	// backend reads it while it exports the item, so one set from the ready
	// callback can arrive too late and leave the item with a menu but no clicks.
	var tray atomic.Pointer[unixTray]
	systray.SetOnTapped(func() {
		if t := tray.Load(); t != nil {
			logging.Log.Debug("tray: tapped, opening the settings page")
			t.openSettings()
		}
	})

	systray.Run(func() {
		tray.Store(trayReady(state, opts))
	}, func() {
		state.Stop()
		logging.Log.Info("tray stopped")
	})
}

// menuLine is a menu item and the table key its wording comes from. The item
// cannot be made again - systray builds the menu once - so the line is worded
// again in place when the interface language changes.
type menuLine struct {
	item *systray.MenuItem
	key  string
}

type unixTray struct {
	state    *app.AppState
	settings *app.Server
	opts     Options

	mu      sync.Mutex
	mStatus *systray.MenuItem
	mSince  *systray.MenuItem

	// setMu guards the settings lines and the accounts submenu, which are put up
	// from a click, from a reload and from a tick that sees the configuration
	// changed elsewhere. menuKey is what those lines were made from, so a tick
	// can tell whether they still say what the program is doing.
	setMu        sync.Mutex
	menuKey      string
	accountKey   string
	mInterval    *systray.MenuItem
	mAutoLogin   *systray.MenuItem
	mChannel     *systray.MenuItem
	mLanguage    *systray.MenuItem
	mSwitch      *systray.MenuItem
	mAutostart   *systray.MenuItem
	mAccounts    *systray.MenuItem
	accountItems []*systray.MenuItem
	// fixed are the lines whose wording does not depend on the configuration:
	// they are worded again when a click changes the language.
	fixed []menuLine

	iconOnline  []byte
	iconOffline []byte
	iconBusy    []byte
	iconError   []byte
	lastState   service.State
	// lastSnap is the snapshot the lines were last worded from, so a change of
	// language can word them again without waiting for the next tick.
	lastSnap service.Snapshot
	hasSnap  bool
	// lastRefused is whether the snapshot before this one was one the portal had
	// refused to move the session for, so the reader is told about it once.
	lastRefused bool
	// lastDegraded is whether the snapshot before this one was a session on a service
	// type other than the first one of its entry, so the balloon is sent once, when it
	// arrives.
	lastDegraded bool
	// alert decides which failed rounds are worth a notification, since one
	// outage passes through LoggingIn between two errors.
	alert outageAlert
}

func trayReady(state *app.AppState, opts Options) *unixTray {
	t := &unixTray{
		state:       state,
		opts:        opts,
		lastState:   service.StateUnknown,
		iconOnline:  brand.PNG(22, iconAccent(service.StateOnline)),
		iconOffline: brand.PNG(22, iconAccent(service.StateUnknown)),
		iconBusy:    brand.PNG(22, iconAccent(service.StateLoggingIn)),
		iconError:   brand.PNG(22, iconAccent(service.StateError)),
	}
	t.settings = app.NewServer(state, opts.SettingsAddr, func() {
		systray.Quit()
	})

	systray.SetIcon(t.iconOffline)
	systray.SetTooltip(i18n.L("app.name") + " - " + stateLabel(service.StateUnknown))

	t.mStatus = systray.AddMenuItem(i18n.Lf("tray.status", stateLabel(service.StateUnknown)), "")
	t.mStatus.Disable()
	t.mSince = systray.AddMenuItem("", "")
	t.mSince.Hide()

	systray.AddSeparator()
	// fixed adds a line whose wording is the same however the configuration
	// changes, and remembers it so the wording can follow a change of language.
	fixed := func(item *systray.MenuItem, key string) *systray.MenuItem {
		t.fixed = append(t.fixed, menuLine{item: item, key: key})
		return item
	}
	mNow := fixed(systray.AddMenuItem(i18n.L("tray.checkNow"), ""), "tray.checkNow")
	mSettings := fixed(systray.AddMenuItem(i18n.L("tray.settings"), ""), "tray.settings")
	systray.AddSeparator()

	// The settings a click changes live in a submenu of their own: six more lines
	// at the top level would push the commands a reader uses every day apart.
	// systray cannot make the menu again, so these items are made once and only
	// their titles and check marks are changed afterwards, by refreshSettings.
	quick := fixed(systray.AddMenuItem(i18n.L("tray.settingsMenu"), ""), "tray.settingsMenu")
	t.mInterval = quick.AddSubMenuItem("", "")
	t.mAutoLogin = quick.AddSubMenuItemCheckbox("", "", false)
	t.mChannel = quick.AddSubMenuItem("", "")
	t.mLanguage = quick.AddSubMenuItem("", "")
	t.mSwitch = quick.AddSubMenuItemCheckbox("", "", false)
	// The check mark is put on by refreshSettings, from what the entry says, which
	// is not known before the line has been made.
	t.mAutostart = quick.AddSubMenuItemCheckbox("", "", false)
	// The tray has no text input, so a reader looking for the password is told
	// where it is instead of finding nothing.
	hint := fixed(quick.AddSubMenuItem(i18n.L("tray.settingsHint"), ""), "tray.settingsHint")
	hint.Disable()

	// One checkbox per entry of the login list. The list can change while the
	// program runs, so these items are made and unmade by refreshSettings, which
	// runs whenever the configuration changes.
	t.mAccounts = fixed(systray.AddMenuItem(i18n.L("tray.accounts"), ""), "tray.accounts")

	systray.AddSeparator()
	mReload := fixed(systray.AddMenuItem(i18n.L("tray.reload"), ""), "tray.reload")
	mOpenCfg := fixed(systray.AddMenuItem(i18n.L("tray.openConfig"), ""), "tray.openConfig")
	mOpenLog := fixed(systray.AddMenuItem(i18n.L("tray.openLog"), ""), "tray.openLog")
	systray.AddSeparator()
	mQuit := fixed(systray.AddMenuItem(i18n.L("tray.exit"), ""), "tray.exit")

	go func() {
		for range mNow.ClickedCh {
			logging.Log.Info("manual check requested from the tray menu")
			t.state.Trigger()
		}
	}()
	go func() {
		for range mSettings.ClickedCh {
			logging.Log.Debug("tray: settings clicked")
			t.openSettings()
		}
	}()
	go func() {
		for range mReload.ClickedCh {
			logging.Log.Debug("tray: reload config clicked")
			if next, err := t.state.Reload(); err != nil {
				logging.Log.Error("reloading config: %v", err)
				// Said on screen as well: the click has no other sign, the file is the
				// reader's to fix, and the page cannot see this at all. The wording names the
				// file and where the parser's line went.
				platform.Notify(i18n.L("dlg.title"), i18n.L("err.loadFailed"))
			} else {
				logging.Log.Info("config reloaded: %s", next.Summary())
			}
			// A reloaded file is a different configuration: the settings lines
			// and the account list are made again from it.
			t.refreshSettings()
		}
	}()
	go func() {
		for range mOpenCfg.ClickedCh {
			logging.Log.Debug("tray: open config file clicked")
			if err := platform.OpenExternal(t.state.Config().Path()); err != nil {
				logging.Log.Warn("opening the config file: %v", err)
			}
		}
	}()
	go func() {
		for range mOpenLog.ClickedCh {
			logging.Log.Debug("tray: open log clicked")
			if p := logging.Log.Path(); p != "" {
				if err := platform.OpenExternal(p); err != nil {
					logging.Log.Warn("opening the log file: %v", err)
				}
			}
		}
	}()
	go func() {
		for range t.mAutostart.ClickedCh {
			// A click is a decision about the entry, not about what the line said:
			// one that could not be read is written as asked, not left alone.
			on := autostartClick()
			logging.Log.Debug("tray: autostart toggle clicked, now %v", on)
			if platform.SetAutostart(on) {
				logging.Log.Info("autostart set to %v", on)
			} else {
				logging.Log.Warn("updating autostart entry failed")
				platform.Notify(i18n.L("app.name"), i18n.L("dlg.autostartFailed"))
			}
			// The box is put back to what the startup entry says: it is the only
			// thing that decides whether the setting is in force.
			t.refreshSettings()
		}
	}()
	// The settings a click changes read the value they move on from the running
	// configuration, never from the label that was drawn from it, and the line is
	// put up again from the configuration afterwards. A save that was refused
	// therefore leaves the line saying what the program still does.
	go func() {
		for range t.mInterval.ClickedCh {
			next := nextInterval(t.state.Config().CheckIntervalSeconds)
			logging.Log.Debug("tray: check interval clicked, next %d s", next)
			if err := setInterval(t.state, next); err != nil {
				platform.Notify(i18n.L("app.name"), i18n.L("dlg.saveFailed"))
			}
			t.refreshSettings()
		}
	}()
	go func() {
		for range t.mAutoLogin.ClickedCh {
			on := !t.state.Config().AutoLogin
			logging.Log.Debug("tray: auto login clicked, now %v", on)
			if err := setAutoLogin(t.state, on); err != nil {
				platform.Notify(i18n.L("app.name"), i18n.L("dlg.saveFailed"))
			}
			t.refreshSettings()
		}
	}()
	go func() {
		for range t.mChannel.ClickedCh {
			next := nextUpdateChannel(t.state.Config().UpdateChannel)
			logging.Log.Debug("tray: update channel clicked, now %q", next)
			if err := setUpdateChannel(t.state, next); err != nil {
				platform.Notify(i18n.L("app.name"), i18n.L("dlg.saveFailed"))
			}
			t.refreshSettings()
		}
	}()
	go func() {
		for range t.mLanguage.ClickedCh {
			next := nextLanguage(t.state.Config().Language)
			logging.Log.Debug("tray: language clicked, now %q", next)
			if err := setLanguage(t.state, next); err != nil {
				platform.Notify(i18n.L("app.name"), i18n.L("dlg.saveFailed"))
			}
			t.refreshSettings()
		}
	}()
	go func() {
		for range t.mSwitch.ClickedCh {
			on := !t.state.Config().SwitchToPreferredService
			logging.Log.Debug("tray: switch to preferred service clicked, now %v", on)
			if err := setSwitchToPreferredService(t.state, on); err != nil {
				platform.Notify(i18n.L("app.name"), i18n.L("dlg.saveFailed"))
			}
			t.refreshSettings()
		}
	}()
	go func() {
		<-mQuit.ClickedCh
		logging.Log.Info("exit requested from the tray menu")
		systray.Quit()
	}()

	// The lines are made from the configuration the program is running with,
	// which is also what every click reads its next value from.
	t.refreshSettings()
	t.state.SetListener(t.onStatus)
	t.state.Start()

	// A second start is a request for the settings page, which the running copy
	// answers through the socket published beside its lock file. The listener is
	// already bound, so a request waits in the socket until the icon is ready.
	go platform.WaitForSettingsRequest(t.answerSettingsRequest)

	// A page opened for a machine with nothing written down yet is logged by the
	// caller, which knows whether the page was opened by this or by the fallback.
	if !t.state.Config().HasAccounts() {
		t.openSettings()
	} else if t.opts.AppWindow {
		t.openSettings()
	}
	logging.Log.Debug("tray ready, menu items registered")
	return t
}

// answerSettingsRequest opens the settings page because a later copy of the
// program asked for it. It runs on the goroutine that reads the socket, and
// touches nothing the tray mutex guards.
func (t *unixTray) answerSettingsRequest() {
	logging.Log.Info("opening the settings page for another copy that asked for it")
	t.openSettings()
}

// openSettings serves the settings page and shows it where a click asks for it: in
// a window this program draws itself when this build carries one and the machine
// can show it, and in the default browser otherwise. --app asks for a window of its
// own and is answered as it always was; see openSettingsPage.
func (t *unixTray) openSettings() {
	_, mode, err := openSettingsPage(t.opts.AppWindow, pageOpeners{
		ownWindow:          t.settings.OpenOwnWindow,
		appWindow:          t.settings.OpenAppWindow,
		browser:            t.settings.OpenURL,
		ownWindowPreferred: platform.OwnWindowPreferred,
	})
	if err != nil {
		logging.Log.Error("opening the settings page: %v", err)
	}
	// A window of its own was asked for and the page is a tab. The page looks
	// the same either way, so a person who asked for a window is told; the log
	// already says it, and nobody reads the log after clicking a menu.
	if mode == platform.WindowTab {
		platform.Notify(i18n.L("dlg.title"), i18n.L("dlg.openedInTab"))
	}
	// The address handed to the browser carries the one time token, and a log
	// line outlives the page: the port is what a log can be told.
	if addr, ok := t.settings.Addr(); ok {
		logging.Log.Debug("settings page opened on %s", addr)
	}
}

func (t *unixTray) onStatus(s service.Snapshot) {
	t.mu.Lock()
	previous := t.lastState
	t.lastState = s.State
	t.lastSnap, t.hasSnap = s, true
	refused := s.SwitchRefused != nil
	previousRefused := t.lastRefused
	t.lastRefused = refused

	if s.State != previous {
		logging.Log.Debug("tray icon updated to %s (internet checked=%v ok=%v)", s.State, s.InternetChecked, s.InternetOK)
		switch s.State {
		case service.StateOnline:
			systray.SetIcon(t.iconOnline)
		case service.StateLoggingIn, service.StateOffline:
			systray.SetIcon(t.iconBusy)
		case service.StateError:
			systray.SetIcon(t.iconError)
		default:
			systray.SetIcon(t.iconOffline)
		}
	}
	systray.SetTooltip(t.tooltip(s))
	t.mStatus.SetTitle(statusLine(s))
	if s.LastLoginAt != "" {
		t.mSince.SetTitle(i18n.Lf("tray.lastLogin", s.LastLoginAt))
		t.mSince.Show()
	}
	t.mu.Unlock()

	// A setting changed on the settings page is saved through the same state
	// the menu reads, so the lines are out of date until they are put up again.
	// The comparison is cheap, and a tick is the shortest wait a reader notices.
	if t.settingsChanged() {
		t.refreshSettings()
	}

	// The transitions the reader is told about, as the Windows tray does with a
	// balloon tip. The alert is asked first: it has to see every snapshot. It runs
	// outside the lock, since a notification starts a helper process.
	failed := t.alert.note(s, time.Now())
	degraded := s.Degraded
	previousDegraded := t.lastDegraded
	t.lastDegraded = degraded
	switch {
	// First, because a sign-in that fell back is also a sign-in that finished: the
	// session arriving on a service type that is not the first one of its entry is the
	// more useful of the two things to say, and saying both would be two balloons.
	case degraded && !previousDegraded:
		logging.Log.Debug("tray: the session came up on %s, and its entry puts %s first, saying so once",
			config.OperatorName(s.DegradedTo), config.OperatorName(s.Preferred))
		platform.Notify(i18n.L("app.name"), fellBackNotice(s))
	case previous == service.StateLoggingIn && s.State == service.StateOnline:
		platform.Notify(i18n.L("app.name"), i18n.L("balloon.loggedIn"))
	case failed:
		platform.Notify(i18n.L("app.name"), i18n.L("balloon.reconnectFailed")+": "+s.Message)
	case refused && !previousRefused:
		logging.Log.Debug("tray: the session could not be moved onto the service type its entry puts first, saying so once")
		platform.Notify(i18n.L("app.name"), i18n.L("balloon.switchRefused"))
	}
}

func (t *unixTray) tooltip(s service.Snapshot) string {
	out := i18n.L("app.name") + "\n" + statusLine(s)
	// What to do about a round that did not read the session, in the interface language:
	// the service's own sentence is English and written for the log, so it is not the
	// line a reader is given here.
	if next := situationNext(s); next != "" {
		out += "\n" + next
	}
	// The session is up and the program could not move it where the order of the
	// login list says, so the reader is told it is theirs to move. It is a line of
	// its own because the state is Online: there is no error, only something to do.
	if s.SwitchRefused != nil {
		out += "\n" + i18n.L("tray.switchRefused")
	}
	// The session is up, but not on the service type its entry puts first: said
	// beside the line above, since one is why the session is there and the other is
	// that it is.
	out += degradedLine(s)
	// A release the reader could move to, where a desktop reader notices it.
	out += updateLine(s)
	if s.ClientIP != "" {
		out += "\n" + i18n.Lf("tray.clientIP", s.ClientIP)
	}
	if s.InternetChecked {
		if s.InternetOK {
			out += "\n" + i18n.L("tray.internetOk")
		} else {
			out += "\n" + i18n.L("tray.internetFail")
		}
	}
	return out
}

// refreshSettings puts the values the configuration holds now into the settings
// lines and the check boxes, and rebuilds the accounts submenu when the login list
// changed. It runs after a click and whenever a tick sees the configuration
// changed elsewhere, so a line never shows a value the program refused to save:
// what is shown is read back from the state that refused it.
func (t *unixTray) refreshSettings() {
	cfg := t.state.Config()

	t.setMu.Lock()
	defer t.setMu.Unlock()

	// A click can change the language, and the lines this file built are worded
	// from the same table as the ones below: they are worded again rather than
	// left saying what the language was before the click.
	for _, line := range t.fixed {
		line.item.SetTitle(i18n.L(line.key))
	}
	t.mInterval.SetTitle(intervalLabel(cfg.CheckIntervalSeconds))
	t.mAutoLogin.SetTitle(i18n.L("tray.autoLogin"))
	setCheck(t.mAutoLogin, cfg.AutoLogin)
	t.mChannel.SetTitle(channelLabel(cfg.UpdateChannel))
	t.mLanguage.SetTitle(languageLabel(cfg.Language))
	t.mSwitch.SetTitle(i18n.L("tray.switchService"))
	setCheck(t.mSwitch, cfg.SwitchToPreferredService)
	// The startup entry is read rather than remembered: a box that said what a click
	// asked for would be a second copy of a setting the system keeps. One that
	// cannot be read is said so and left unchecked.
	label, checked := autostartLine()
	t.mAutostart.SetTitle(label)
	setCheck(t.mAutostart, checked)

	// The lines above are worded from the configuration; the status line is worded
	// from the last snapshot, and a change of language is not one the tick would
	// notice: it is worded again here rather than left saying what the language was
	// before the click until the next check answers.
	t.mu.Lock()
	snap, have := t.lastSnap, t.hasSnap
	t.mu.Unlock()
	if have {
		systray.SetTooltip(t.tooltip(snap))
		t.mStatus.SetTitle(statusLine(snap))
		if snap.LastLoginAt != "" {
			t.mSince.SetTitle(i18n.Lf("tray.lastLogin", snap.LastLoginAt))
		}
	}

	t.syncAccounts(cfg)
	t.menuKey = settingsKey(cfg)
}

// setCheck puts a check mark on a menu item the way the item says, so that the
// callers above read as "the box says what the setting says".
func setCheck(item *systray.MenuItem, on bool) {
	if on {
		item.Check()
		return
	}
	item.Uncheck()
}

// syncAccounts keeps the accounts submenu on the login list: the items are made
// again when the list itself changed, and the check marks follow the entries
// otherwise, since flipping a flag is one property change and not a reason to take
// the submenu apart under the reader's cursor.
func (t *unixTray) syncAccounts(cfg *config.Config) {
	if key := accountListKey(cfg); key != t.accountKey {
		for _, item := range t.accountItems {
			item.Remove()
		}
		t.accountItems = t.accountItems[:0]
		if len(cfg.Accounts) == 0 {
			empty := t.mAccounts.AddSubMenuItem(i18n.L("tray.accountsEmpty"), "")
			empty.Disable()
			t.accountItems = append(t.accountItems, empty)
		}
		for _, entry := range cfg.Accounts {
			item := t.mAccounts.AddSubMenuItemCheckbox(accountLabel(entry), "", !entry.Disabled)
			t.accountItems = append(t.accountItems, item)
			t.watchAccount(item, entry.Username)
		}
		t.accountKey = key
	}
	for i, item := range t.accountItems {
		if i >= len(cfg.Accounts) {
			break
		}
		item.SetTitle(accountLabel(cfg.Accounts[i]))
		setCheck(item, !cfg.Accounts[i].Disabled)
	}
}

// watchAccount answers a click on one entry of the login list. The entry is named
// by its account, so a menu built before the list changed cannot switch another
// one; the goroutine ends when the item is removed and its channel is closed.
func (t *unixTray) watchAccount(item *systray.MenuItem, username string) {
	go func() {
		for range item.ClickedCh {
			enabled := !accountEnabled(t.state.Config(), username)
			logging.Log.Debug("tray: an entry of the login list was clicked, now enabled=%v", enabled)
			if err := setAccountEnabled(t.state, username, enabled); err != nil {
				platform.Notify(i18n.L("app.name"), i18n.L("dlg.saveFailed"))
			}
			t.refreshSettings()
		}
	}()
}

// settingsChanged reports whether what the menu shows is out of date, which is how
// a setting saved on the settings page reaches the tray.
func (t *unixTray) settingsChanged() bool {
	t.setMu.Lock()
	defer t.setMu.Unlock()
	return settingsKey(t.state.Config()) != t.menuKey
}
