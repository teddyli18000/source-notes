package tray

import (
	"errors"
	"fmt"
	"strings"

	"sdautologin/internal/app"
	"sdautologin/internal/config"
	"sdautologin/internal/i18n"
	"sdautologin/internal/logging"
	"sdautologin/internal/platform"
)

// This file is what both trays agree on: the settings a click can change without
// the settings page, the value a click moves to, and the wording of the line that
// says what is set. What is pure is here rather than in either tray, so the rule
// a click follows can be tested on a machine that has neither tray.

// intervalChoices is the set of check intervals the menu cycles through, in
// seconds and in menu order. The program accepts anything from 5 seconds to a
// day; these are the ones a reader is expected to pick between without typing.
var intervalChoices = []int{5, 15, 30, 60, 300, 900}

// nextInterval is the interval the next click moves to. A value that is not one
// of the choices - a file edited by hand - moves to the first choice above it,
// and the last choice wraps round to the first.
func nextInterval(current int) int {
	for _, seconds := range intervalChoices {
		if seconds > current {
			return seconds
		}
	}
	return intervalChoices[0]
}

// intervalValue says an interval the way the menu does: seconds below a minute
// and whole minutes from a minute up, so that a reader is not left to divide 900.
func intervalValue(seconds int) string {
	if seconds >= 60 && seconds%60 == 0 {
		return i18n.Lf("tray.intervalMinutes", seconds/60)
	}
	return i18n.Lf("tray.intervalSeconds", seconds)
}

// intervalLabel is the menu line for the check interval: the value that is set,
// not the value a click would set.
func intervalLabel(seconds int) string {
	return i18n.Lf("tray.interval", intervalValue(seconds))
}

// nextUpdateChannel is the other end of the channel the update check can follow.
// A file holding a name this build does not know reads as stable, and
// config.UpdateChannelValue says the same, so the cycle starts from there.
func nextUpdateChannel(current string) string {
	if current == config.UpdateChannelPrerelease {
		return config.UpdateChannelStable
	}
	return config.UpdateChannelPrerelease
}

// channelValue names a channel; an unknown name is the stable one, for the same
// reason nextUpdateChannel starts there.
func channelValue(channel string) string {
	if channel == config.UpdateChannelPrerelease {
		return i18n.L("channel.prerelease")
	}
	return i18n.L("channel.stable")
}

// channelLabel is the menu line for the update channel.
func channelLabel(channel string) string {
	return i18n.Lf("tray.channel", channelValue(channel))
}

// languageChoices is the order the language cycles through, starting from what
// the program does when nobody has said otherwise.
var languageChoices = []string{
	string(i18n.LangAuto),
	string(i18n.LangZH),
	string(i18n.LangEN),
}

// nextLanguage is the language the next click moves to. A language this build
// does not know is one a save would turn into the default, so the cycle starts
// there rather than nowhere.
func nextLanguage(current string) string {
	for i, lang := range languageChoices {
		if lang == current {
			return languageChoices[(i+1)%len(languageChoices)]
		}
	}
	return languageChoices[0]
}

// languageValue names a language setting; an unknown one reads as the default,
// which is what a save would make of it.
func languageValue(lang string) string {
	switch i18n.Lang(lang) {
	case i18n.LangZH, i18n.LangEN:
		return i18n.L("lang." + lang)
	default:
		return i18n.L("lang." + string(i18n.LangAuto))
	}
}

// languageLabel is the menu line for the language.
func languageLabel(lang string) string {
	return i18n.Lf("tray.language", languageValue(lang))
}

// autostartState is platform.AutostartState as both trays read it. It is a
// variable so a test can drive an entry that cannot be read, which the machine a
// test runs on does not have; the program leaves it as it is.
var autostartState = platform.AutostartState

// autostartLine is the startup line both trays show, and whether its box is
// checked. The third answer of AutostartState is why it is not read out of a bool:
// an entry that could not be read is said to be unknown and left unchecked, since
// an unchecked box over an entry that may well be there claims autostart is off.
func autostartLine() (label string, checked bool) {
	enabled, known := autostartState()
	if !known {
		return i18n.L("tray.autostart.unknown"), false
	}
	return i18n.L("tray.autostart"), enabled
}

// autostartClick is what a click on the startup line asks for. A click is a
// decision about the entry, not about what the line said: an entry that could
// not be read is written as asked, rather than removed on the strength of a
// false nobody could read. The other two answers move the entry to the other
// state, which is what a check box means.
func autostartClick() bool {
	enabled, known := autostartState()
	if !known {
		return true
	}
	return !enabled
}

// accountLabel names one entry of the login list: the account, and the service
// types it may be used with, since an entry is an account on a run of service
// types rather than an account alone.
func accountLabel(a config.Account) string {
	name := strings.TrimSpace(a.Username)
	if name == "" {
		name = i18n.L("tray.accountUnnamed")
	}
	services := make([]string, 0, len(a.ISPs))
	for _, isp := range a.ISPs {
		services = append(services, config.OperatorName(isp))
	}
	if len(services) == 0 {
		return name
	}
	return i18n.Lf("tray.accountItem", name, strings.Join(services, ">"))
}

// accountEnabled is whether an entry is in the login list. The file stores the
// inverted flag, and this is the one place the inversion is undone.
func accountEnabled(c *config.Config, username string) bool {
	for i := range c.Accounts {
		if c.Accounts[i].Username == username {
			return !c.Accounts[i].Disabled
		}
	}
	return false
}

// settingsKey is every value the menu shows, as one line. A tick compares it with
// the last one, so a setting changed on the settings page reaches the menu
// without the tray keeping a copy of the configuration of its own.
func settingsKey(c *config.Config) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d|%t|%s|%s|%t", c.CheckIntervalSeconds, c.AutoLogin,
		c.UpdateChannel, c.Language, c.SwitchToPreferredService)
	for _, a := range c.Accounts {
		fmt.Fprintf(&b, "|%s:%t:%s", a.Username, a.Disabled, strings.Join(a.ISPs, ","))
	}
	return b.String()
}

// accountListKey is the part of settingsKey that decides the shape of the
// accounts submenu: which entries there are, and the language their words are in,
// since a line is made with its wording and is only worded again once it has been
// made. A flag flipping inside an entry changes a check mark and not the items, so
// the submenu is not taken apart for it.
func accountListKey(c *config.Config) string {
	parts := make([]string, 0, len(c.Accounts)+1)
	parts = append(parts, string(i18n.CurrentLang()))
	for _, a := range c.Accounts {
		parts = append(parts, a.Username+"="+strings.Join(a.ISPs, ","))
	}
	return strings.Join(parts, "|")
}

// configUpdater is the part of the shared state a click uses: the running
// configuration to read a value from, and the one path that saves a change and
// restarts the check loop with it. The tray never writes config.json itself, so a
// setting changed from the menu is saved, applied and logged the way one changed
// on the settings page is.
type configUpdater interface {
	Config() *config.Config
	Update(*config.Config) error
}

var _ configUpdater = (*app.AppState)(nil)

// applyConfig saves one change through the shared state.
//
// The change is made on a copy, and the copy only becomes the running
// configuration once the save has gone through: AppState.Update does that, and
// refuses to when the file was written by a newer version of the program. A
// refused save therefore leaves the configuration - and with it the value every
// menu line is read from - exactly as it was, which is what the reader is shown.
func applyConfig(state configUpdater, change string, edit func(*config.Config)) error {
	next := state.Config().Clone()
	edit(next)
	if err := state.Update(next); err != nil {
		// A file written by a newer version of the program is the one refusal the
		// reader can do something about, so it is named rather than left as one
		// more failed save.
		if errors.Is(err, config.ErrNewerVersion) {
			logging.Log.Error("tray: %s failed, the setting is unchanged: the configuration file was written by a newer version of this program, and this build does not write over it: %v",
				change, err)
		} else {
			logging.Log.Error("tray: %s failed, the setting is unchanged: %v", change, err)
		}
		return err
	}
	logging.Log.Info("tray: %s", change)
	return nil
}

// setInterval saves a new check interval, which restarts the check loop at it.
func setInterval(state configUpdater, seconds int) error {
	return applyConfig(state, fmt.Sprintf("set the check interval to %d s", seconds),
		func(c *config.Config) { c.CheckIntervalSeconds = seconds })
}

// setAutoLogin saves whether a dropped session is signed in again.
func setAutoLogin(state configUpdater, on bool) error {
	return applyConfig(state, fmt.Sprintf("set autoLogin to %v", on),
		func(c *config.Config) { c.AutoLogin = on })
}

// setUpdateChannel saves which releases an update may move to.
func setUpdateChannel(state configUpdater, channel string) error {
	return applyConfig(state, fmt.Sprintf("set updateChannel to %q", channel),
		func(c *config.Config) { c.UpdateChannel = channel })
}

// setLanguage saves the interface language, which AppState.Update applies to the
// whole program as well as to the menu.
func setLanguage(state configUpdater, lang string) error {
	return applyConfig(state, fmt.Sprintf("set language to %q", lang),
		func(c *config.Config) { c.Language = lang })
}

// setSwitchToPreferredService saves whether a session that is up on another
// service type is signed in again to move it.
func setSwitchToPreferredService(state configUpdater, on bool) error {
	return applyConfig(state, fmt.Sprintf("set switchToPreferredService to %v", on),
		func(c *config.Config) { c.SwitchToPreferredService = on })
}

// errNoSuchAccount is a click on an entry the login list no longer holds: the
// settings page was used while the menu was up. Nothing is written.
var errNoSuchAccount = errors.New("the account is not in the login list")

// setAccountEnabled puts one entry of the login list in or out of use. The entry
// is named by its account and not by its position, so a menu built before the
// list changed cannot switch another one.
func setAccountEnabled(state configUpdater, username string, enabled bool) error {
	found := false
	for _, a := range state.Config().Accounts {
		if a.Username == username {
			found = true
			break
		}
	}
	if !found {
		logging.Log.Warn("tray: the login list no longer holds the account that was clicked, so nothing was changed")
		return errNoSuchAccount
	}
	return applyConfig(state, fmt.Sprintf("set the entry of %q to disabled=%v", username, !enabled),
		func(c *config.Config) {
			for i := range c.Accounts {
				if c.Accounts[i].Username == username {
					c.Accounts[i].Disabled = !enabled
				}
			}
		})
}
