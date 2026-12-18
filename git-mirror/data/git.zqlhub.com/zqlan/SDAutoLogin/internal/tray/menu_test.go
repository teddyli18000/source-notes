package tray

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sdautologin/internal/app"
	"sdautologin/internal/config"
	"sdautologin/internal/i18n"
	"sdautologin/internal/platform"
)

// requireWording fails the test when the shared table has no entry for a key, or
// holds it in one language only. It is the premise of every check that reads a
// menu line: L returns an unknown key unchanged, so a line built from a missing
// key would be compared with a key and pass whatever it said - and a line whose
// Chinese wording is missing reads as English in a Chinese menu.
//
// It asks Both rather than L, which answers a missing Chinese line with the
// English one and so cannot see it.
func requireWording(t *testing.T, keys ...string) {
	t.Helper()
	for _, key := range keys {
		zh, en, ok := i18n.Both(string(key))
		if !ok {
			t.Errorf("the wording table has no entry for %q", key)
			continue
		}
		if strings.TrimSpace(zh) == "" || strings.TrimSpace(en) == "" {
			t.Errorf("%q is not written in both languages: zh=%q en=%q", key, zh, en)
		}
	}
}

// newTrayState is the shared state the tray works against, made from a
// configuration file of its own, so a save really writes a file and a test can
// read back what a menu line claimed.
func newTrayState(t *testing.T, body string) (*app.AppState, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if body != "" {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatalf("writing the test configuration: %v", err)
		}
	}
	cfg, err := config.LoadConfig(path)
	// A file written by a newer version is read as far as this build can read it
	// and its write is refused later: that is one of the cases below.
	if err != nil && !errors.Is(err, config.ErrNewerVersion) && !errors.Is(err, config.ErrLoadedWithRepairs) {
		t.Fatalf("loading the test configuration: %v", err)
	}
	return app.New(cfg), path
}

// A click on the interval line has to move through the choices and come back to
// the first one: the cycle is the whole interaction, and a value that stopped at
// the end would leave the reader with no way back down.
func TestTheIntervalCycleVisitsEveryChoiceAndWraps(t *testing.T) {
	if len(intervalChoices) < 3 {
		t.Fatalf("the cycle offers %d choices, which is not a cycle worth a menu line", len(intervalChoices))
	}
	for i := 1; i < len(intervalChoices); i++ {
		if intervalChoices[i] <= intervalChoices[i-1] {
			t.Fatalf("the choices are not in ascending order: %v", intervalChoices)
		}
	}
	for i, current := range intervalChoices {
		want := intervalChoices[(i+1)%len(intervalChoices)]
		if got := nextInterval(current); got != want {
			t.Errorf("nextInterval(%d) = %d, want %d", current, got, want)
		}
	}
}

// A hand edited file can hold an interval the menu does not offer. The next click
// has to move somewhere sensible from it rather than back to the start or on to
// itself.
func TestAnIntervalThatIsNotOneOfTheChoicesMovesToTheNextOneAbove(t *testing.T) {
	for _, c := range []struct {
		current int
		want    int
	}{
		{0, 5},     // nothing set
		{-1, 5},    // not a duration at all
		{7, 15},    // between two choices
		{59, 60},   // just under a choice
		{61, 300},  // just over one
		{901, 5},   // larger than the last choice
		{86400, 5}, // the largest interval the program accepts
	} {
		if got := nextInterval(c.current); got != c.want {
			t.Errorf("nextInterval(%d) = %d, want %d", c.current, got, c.want)
		}
	}
}

// The channel is two values, so the click has to come back rather than run out.
func TestTheChannelCycleIsTwoValuesAndReadsAnUnknownOneAsStable(t *testing.T) {
	if got := nextUpdateChannel(config.UpdateChannelStable); got != config.UpdateChannelPrerelease {
		t.Errorf("nextUpdateChannel(%q) = %q, want the pre-release channel", config.UpdateChannelStable, got)
	}
	if got := nextUpdateChannel(config.UpdateChannelPrerelease); got != config.UpdateChannelStable {
		t.Errorf("nextUpdateChannel(%q) = %q, want the stable channel", config.UpdateChannelPrerelease, got)
	}
	// A file naming a channel this build does not know reads as stable, which is
	// what Config.UpdateChannelValue answers too, so the click moves from there.
	for _, current := range []string{"", "beta"} {
		if got := nextUpdateChannel(current); got != config.UpdateChannelPrerelease {
			t.Errorf("nextUpdateChannel(%q) = %q, want the pre-release channel", current, got)
		}
	}
}

// The language is a three step cycle, and a value this build does not know is one
// a save would turn into the default, so the click goes there.
func TestTheLanguageCycleIsAutoThenChineseThenEnglish(t *testing.T) {
	for _, c := range []struct{ current, want string }{
		{string(i18n.LangAuto), string(i18n.LangZH)},
		{string(i18n.LangZH), string(i18n.LangEN)},
		{string(i18n.LangEN), string(i18n.LangAuto)},
		{"", string(i18n.LangAuto)},
		{"de", string(i18n.LangAuto)},
	} {
		if got := nextLanguage(c.current); got != c.want {
			t.Errorf("nextLanguage(%q) = %q, want %q", c.current, got, c.want)
		}
	}
}

// Every line has to say the value it is on, in both languages, or the reader is
// looking at a key or at the value a click would set instead of the one in force.
func TestEverySettingsLineSaysTheValueItIsOn(t *testing.T) {
	requireWording(t,
		"tray.settings", "tray.settingsMenu", "tray.settingsHint",
		"tray.interval", "tray.intervalSeconds", "tray.intervalMinutes",
		"tray.channel", "tray.language", "tray.autoLogin", "tray.switchService",
		"tray.accounts", "tray.accountsEmpty", "tray.accountItem", "tray.accountUnnamed",
		"dlg.saveFailed",
		"channel.stable", "channel.prerelease",
		"lang.auto", "lang.zh", "lang.en",
	)

	for _, lang := range []i18n.Lang{i18n.LangZH, i18n.LangEN} {
		i18n.SetLang(lang)

		if got, want := intervalLabel(15), i18n.Lf("tray.intervalSeconds", 15); !strings.Contains(got, want) {
			t.Errorf("%s: the interval line %q does not say %q", lang, got, want)
		}
		if got, want := intervalLabel(900), i18n.Lf("tray.intervalMinutes", 15); !strings.Contains(got, want) {
			t.Errorf("%s: an interval of 900 s is not said as %q: %q", lang, want, got)
		}

		if got, want := channelLabel(config.UpdateChannelPrerelease), i18n.L("channel.prerelease"); !strings.Contains(got, want) {
			t.Errorf("%s: the channel line %q does not say %q", lang, got, want)
		}
		if got, want := channelLabel(""), i18n.L("channel.stable"); !strings.Contains(got, want) {
			t.Errorf("%s: an unset channel is not said to be the stable one: %q", lang, got)
		}

		if got, want := languageLabel(string(i18n.LangZH)), i18n.L("lang.zh"); !strings.Contains(got, want) {
			t.Errorf("%s: the language line %q does not say %q", lang, got, want)
		}
		if got, want := languageLabel("de"), i18n.L("lang.auto"); !strings.Contains(got, want) {
			t.Errorf("%s: a language this build does not know is not said to be the default: %q", lang, got)
		}
	}
}

// An account line names the entry and the service types it may be used with, and
// an entry with no account in it still reads as a line rather than as the raw
// pattern it was made from.
func TestAnAccountLineNamesTheEntryAndItsServiceTypes(t *testing.T) {
	requireWording(t, "tray.accountItem", "tray.accountUnnamed", "op.zgyd")
	// The service types are named in the interface language too, so the line is
	// read under a language of its own rather than whichever the last test left.
	i18n.SetLang(i18n.LangEN)

	got := accountLabel(config.Account{Username: "s1234567", ISPs: []string{"", "zgyd"}})
	if !strings.Contains(got, "s1234567") {
		t.Errorf("the account line %q does not name the account", got)
	}
	if !strings.Contains(got, config.OperatorName("zgyd")) {
		t.Errorf("the account line %q does not name a service type of the entry", got)
	}

	if got := accountLabel(config.Account{Username: "s1"}); got != "s1" {
		t.Errorf("an entry with no service types is named %q, want the account alone", got)
	}

	unnamed := accountLabel(config.Account{ISPs: []string{""}})
	if strings.Contains(unnamed, "{") {
		t.Errorf("an entry with no account name shows the pattern it was made from: %q", unnamed)
	}
	if !strings.Contains(unnamed, i18n.L("tray.accountUnnamed")) {
		t.Errorf("an entry with no account name reads %q, want the wording for it", unnamed)
	}
}

// The one path a click takes: the change is saved through the shared state, which
// is also what restarts the check loop and what every line is read back from.
func TestEverySettingTheMenuChangesReachesTheRunningConfiguration(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.LangAuto) })
	state, path := newTrayState(t, `{"accounts":[{"username":"s1","password":"p","isps":[""]},`+
		`{"username":"s2","isps":["zgyd"]}],"rememberPassword":true}`)
	before := settingsKey(state.Config())

	if err := setInterval(state, 30); err != nil {
		t.Fatalf("setting the check interval: %v", err)
	}
	if got := state.Config().CheckIntervalSeconds; got != 30 {
		t.Errorf("the interval is %d after the change, want 30", got)
	}
	if err := setAutoLogin(state, true); err != nil {
		t.Fatalf("setting auto login: %v", err)
	}
	if !state.Config().AutoLogin {
		t.Error("auto login is off after being switched on")
	}
	if err := setUpdateChannel(state, config.UpdateChannelPrerelease); err != nil {
		t.Fatalf("setting the update channel: %v", err)
	}
	if got := state.Config().UpdateChannel; got != config.UpdateChannelPrerelease {
		t.Errorf("the update channel is %q, want %q", got, config.UpdateChannelPrerelease)
	}
	if err := setLanguage(state, string(i18n.LangZH)); err != nil {
		t.Fatalf("setting the language: %v", err)
	}
	if got := state.Config().Language; got != string(i18n.LangZH) {
		t.Errorf("the language is %q, want %q", got, i18n.LangZH)
	}
	// The whole program follows the language, not only the menu: AppState.Update
	// is what applies it.
	if got := i18n.LangSetting(); got != i18n.LangZH {
		t.Errorf("the interface is in %q after a save that named Chinese", got)
	}
	if err := setSwitchToPreferredService(state, true); err != nil {
		t.Fatalf("setting the switch onto the preferred service type: %v", err)
	}
	if !state.Config().SwitchToPreferredService {
		t.Error("the switch is off after being turned on")
	}
	if err := setAccountEnabled(state, "s1", false); err != nil {
		t.Fatalf("switching an entry of the login list: %v", err)
	}
	if !state.Config().Accounts[0].Disabled {
		t.Error("the entry that was switched off is still in use")
	}
	if state.Config().Accounts[1].Disabled {
		t.Error("switching one entry off also switched another one off")
	}
	// The inversion the file stores, undone the one way it is undone anywhere.
	if accountEnabled(state.Config(), "s1") {
		t.Error("the entry that was switched off reads as enabled")
	}
	if !accountEnabled(state.Config(), "s2") {
		t.Error("the entry that was left alone reads as switched off")
	}

	// What the menu shows changed, which is what a tick compares.
	if settingsKey(state.Config()) == before {
		t.Error("the settings the menu shows did not change although every one of them was set")
	}

	// And the file, which is what the next start reads.
	stored, err := config.LoadConfig(path)
	if err != nil {
		t.Fatalf("reading back the saved configuration: %v", err)
	}
	if stored.CheckIntervalSeconds != 30 || !stored.AutoLogin || !stored.SwitchToPreferredService {
		t.Errorf("the file holds interval=%d autoLogin=%v switchToPreferredService=%v",
			stored.CheckIntervalSeconds, stored.AutoLogin, stored.SwitchToPreferredService)
	}
	if stored.UpdateChannel != config.UpdateChannelPrerelease || stored.Language != string(i18n.LangZH) {
		t.Errorf("the file holds updateChannel=%q language=%q", stored.UpdateChannel, stored.Language)
	}
	if len(stored.Accounts) != 2 || !stored.Accounts[0].Disabled || stored.Accounts[1].Disabled {
		t.Errorf("the file holds the login list as %+v", stored.Accounts)
	}
}

// A file written by a newer version of the program is read and never written
// over, so a click is refused. This is the case the menu has to survive: the line
// is read back from the state that refused the save, so it keeps saying what the
// program is doing instead of what the click asked for.
func TestASettingThatCannotBeSavedLeavesTheLineOnWhatIsSet(t *testing.T) {
	body := `{"schemaVersion": 9, "accounts": [], "checkIntervalSeconds": 30, "autoLogin": true}`
	state, path := newTrayState(t, body)

	before := state.Config().CheckIntervalSeconds
	line := intervalLabel(before)
	key := settingsKey(state.Config())

	err := setInterval(state, nextInterval(before))
	if err == nil {
		t.Fatal("a change was saved over a file written by a newer version of the program")
	}
	if !errors.Is(err, config.ErrNewerVersion) {
		t.Errorf("the save was refused for another reason than the version of the file: %v", err)
	}

	if got := state.Config().CheckIntervalSeconds; got != before {
		t.Errorf("the configuration holds %d after the refused save, want the %d it held before", got, before)
	}
	if got := intervalLabel(state.Config().CheckIntervalSeconds); got != line {
		t.Errorf("the menu line says %q, want the value the configuration still holds, %q", got, line)
	}
	if got := settingsKey(state.Config()); got != key {
		t.Errorf("the settings the menu shows changed although nothing was saved:\nbefore %s\nafter  %s", key, got)
	}

	stored, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(stored) != body {
		t.Errorf("the file of the newer version was written:\n--- before\n%s\n--- after\n%s", body, stored)
	}
}

// A click names an account, not a position: the settings page can add or remove
// entries while the menu is up, and a click that names an entry the list no longer
// holds has to change nothing rather than the entry that took its place.
func TestAClickOnAnAccountTheListNoLongerHoldsWritesNothing(t *testing.T) {
	state, path := newTrayState(t, `{"accounts":[{"username":"s1","isps":[""]},{"username":"s2","isps":[""]}]}`)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := setAccountEnabled(state, "s3", false); !errors.Is(err, errNoSuchAccount) {
		t.Errorf("switching an account that is not in the list answered %v, want errNoSuchAccount", err)
	}
	for _, entry := range state.Config().Accounts {
		if entry.Disabled {
			t.Errorf("a click that named no entry switched %q off", entry.Username)
		}
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Errorf("the file was written for a click that named no entry:\n--- before\n%s\n--- after\n%s", before, after)
	}
}

// A change made anywhere else - the settings page, a reload - is what the next
// tick has to notice, or the menu would keep saying what the program was doing
// before. The comparison is the only thing that decides whether the lines are put
// up again.
func TestAChangeMadeElsewhereIsNoticedByTheNextTick(t *testing.T) {
	state, _ := newTrayState(t, `{"accounts":[{"username":"s1","isps":[""]}],"checkIntervalSeconds":15}`)
	key := settingsKey(state.Config())
	listKey := accountListKey(state.Config())

	elsewhere := state.Config().Clone()
	elsewhere.CheckIntervalSeconds = 60
	if settingsKey(elsewhere) == key {
		t.Error("a changed check interval is not noticed, so the interval line would keep saying 15 s")
	}
	elsewhere = state.Config().Clone()
	elsewhere.Accounts[0].Disabled = true
	if settingsKey(elsewhere) == key {
		t.Error("an entry switched off elsewhere is not noticed, so its box would keep saying it is in use")
	}
	if accountListKey(elsewhere) != listKey {
		t.Error("switching an entry off is taken for a change of the list, so the submenu is made again for a check mark")
	}
	elsewhere = state.Config().Clone()
	elsewhere.Accounts = append(elsewhere.Accounts, config.Account{Username: "s2", ISPs: []string{""}})
	if accountListKey(elsewhere) == listKey {
		t.Error("an entry added elsewhere does not reach the accounts submenu")
	}
}

// TestAClickOnAStartupEntryThatCouldNotBeReadWritesIt covers what a click asks
// for. A click is a decision about the entry, not about what the line said: an
// entry nobody could read is written as asked. Reading the two-value answer and
// inverting it instead would remove an entry that may well be there, on the
// strength of a false nobody read.
func TestAClickOnAStartupEntryThatCouldNotBeReadWritesIt(t *testing.T) {
	t.Cleanup(func() { autostartState = platform.AutostartState })

	for _, c := range []struct {
		name           string
		enabled, known bool
		want           bool
	}{
		{"an entry that is there", true, true, false},
		{"a machine without an entry", false, true, true},
		{"an entry that could not be read", false, false, true},
		{"an entry that is there and could not be read", true, false, true},
	} {
		autostartState = func() (bool, bool) { return c.enabled, c.known }
		if got := autostartClick(); got != c.want {
			t.Errorf("%s (enabled=%v known=%v): a click asks for %v, want %v", c.name, c.enabled, c.known, got, c.want)
		}
	}
}

// TestTheStartupLineSaysItCannotTellWhenTheEntryCannotBeRead covers the third
// answer of the startup entry. A reader whose entry could not be read is told so
// in the line and given no check mark: the wording of the setting together with
// an unchecked box would be the sentence "autostart is off", which is the one
// thing that is not known.
func TestTheStartupLineSaysItCannotTellWhenTheEntryCannotBeRead(t *testing.T) {
	requireWording(t, "tray.autostart", "tray.autostart.unknown")
	t.Cleanup(func() { autostartState = platform.AutostartState })

	for _, lang := range []i18n.Lang{i18n.LangZH, i18n.LangEN} {
		i18n.SetLang(lang)

		autostartState = func() (bool, bool) { return false, false }
		label, checked := autostartLine()
		if checked {
			t.Errorf("%s: an entry that cannot be read is drawn checked: %q", lang, label)
		}
		if want := i18n.L("tray.autostart.unknown"); label != want {
			t.Errorf("%s: the line of an entry that cannot be read reads %q, want %q", lang, label, want)
		}

		// The other two answers keep the line they had: this is a third case and
		// not a reworded switch.
		autostartState = func() (bool, bool) { return true, true }
		if label, checked := autostartLine(); !checked || label != i18n.L("tray.autostart") {
			t.Errorf("%s: an entry that is there reads %q (checked %v)", lang, label, checked)
		}
		autostartState = func() (bool, bool) { return false, true }
		if label, checked := autostartLine(); checked || label != i18n.L("tray.autostart") {
			t.Errorf("%s: a machine without an entry reads %q (checked %v)", lang, label, checked)
		}
	}
}
