package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"sdautologin/internal/app"
	"sdautologin/internal/config"
	"sdautologin/internal/i18n"
	"sdautologin/internal/logging"
	"sdautologin/internal/platform"
	"sdautologin/internal/portal"
	"sdautologin/internal/update"
)

// The command line stays English: it is used from servers, from scripts and
// next to the log output, all of them English.

func printUsage(w io.Writer) {
	fmt.Fprintf(w, `SDAutoLogin %s - campus network auto login

Usage:
  SDAutoLogin [command] [options]

Without a command the tray icon starts and the settings page is served on
loopback.

Commands:
  run            run in the background, no tray
  status         print the current session state once and exit; the exit code is
                 the answer: 0 online, 1 the portal could not be asked or said
                 nothing usable, 3 the portal says this client is not signed in,
                 7 this machine is not on the campus network, which is a state of
                 its own and not a failure
  status --json  print the same as one line of JSON, for a monitoring script; the
                 "campus" field is "on", "off" or "unknown", so a script or a
                 container health check can tell a machine that left the campus
                 network from a portal that is down
  update         look for a newer release of this program and print what was
                 found. This is the manual check, so it asks whatever
                 checkForUpdates says; updateChannel still decides which
                 releases it is offered. It also says when this build carries no
                 signing key, and then installs nothing
  update --install
                 install the release it found, when this copy can replace itself
  update --json  print the same as one line of JSON, for a script
  login          submit one login with the configured account and print the reply;
                 nothing is submitted while the portal already shows this client
                 online, since the portal allows one session per address
  config         interactive setup, writes config.json
  config --show  print the effective configuration (password never included)
  version        print the version
  help           print this text

Exit codes:
  A number is what a script reads, so one number never means two things on one
  command line: 0 and 1 are what every command answers - it did the job, or it
  could not - 2 is the front end refusing the line, and every other number
  belongs to one command.

  0   the command did what it was asked: the portal reports this client online
      (status), the credentials were accepted or the session was already up
      (login), the check ran (update), the settings were written (config), or
      the version and this text were printed

  1   the command could not do the job: the portal could not be asked or
      answered nothing usable (status), there is nothing to sign in with - no
      account, or a configuration that cannot be read (login), the release page
      could not be asked or what was asked for could not be done (update), the
      configuration could not be read or written (config), or a run could not
      start (run); the same number for the failures a script treats alike

  2   the command line was refused before any command ran: an unknown option, a
      missing value, an option that belongs to another command, an unknown
      command; and the start that finds no directory to keep config.json and
      logs/ in

  3   the portal answered and says this client is not signed in (status)

  4   the portal answered and refused these credentials (login): do not retry,
      check the account and the password first, since sending a password the
      portal has already refused again is what locks an account

  5   the portal could not be asked, or answered something that is not a login
      answer (login): retrying later is the right thing to do

  6   another copy of the program is running and owns the login (login): this
      one submitted nothing, since two logins over one session would race

  7   this machine is not on the campus network (status): the same test the
      check loop runs, so with campusCIDRs naming any range, none of them holds
      an address of this machine. Nothing is wrong with a machine that left the
      campus network - the program is idle there by design - so this code is
      reported instead of 1 or 3, and a container that is expected to be away
      stays healthy

Global option:
  --home=DIR          keep config.json and logs/ in DIR instead of next to the
                      executable, so a service or a container can point them at
                      a writable directory. One directory is one copy of the
                      program: the program runs once per directory, and a copy
                      started with another --home keeps its own settings and is
                      not stopped by this one
  --no-log            keep the log on the console alone instead of also writing
                      logs/app.log. A machine with a small flash wants this: its
                      syslog already keeps what the program writes to the
                      console, and the file would be the same text on the flash
                      a second time
  --quiet             leave out the per check detail and keep the lines that
                      report a change of state. A service whose console goes into
                      the system log wants this: a check writes a line once per
                      interval, fifteen seconds apart by default, and that fills
                      a router's log ring within the hour and pushes every other
                      service's lines out of it

Options, for the commands that read the account:
  --account=USER:PASSWORD[@SERVICE[+SERVICE...]]
                      one entry of the login list, and the option may be
                      repeated: the order they are given in is the order they are
                      tried, and the first one that signs in is the one the
                      session keeps. A service is a name such as zgyd, the @ of
                      the portal's own spelling being optional; leaving the part
                      after the password out means the campus network itself. The
                      @ separates the password from the services, so a password
                      that holds one has to be given with --username and
                      --password instead.
  --username=NAME     use this account, as the single entry of the list
  --password=SECRET   use this password instead of the configured one, which
                      without --username is the first entry of the list
  --password-file=PATH
                      read the passwords from PATH instead, in the two shapes
                      the passwordFile setting takes: no colon on any line is
                      one password, for the first entry of the list, and a
                      colon is one account:password per line. A secret given on
                      the command line is in the process list of every user on
                      the machine, so this is the form to use from a script, a
                      service or a container. A systemd unit that hands the
                      secret over with LoadCredential needs neither: the
                      program reads $CREDENTIALS_DIRECTORY/password itself
  --isp=SUFFIX        service suffix such as @zgyd, an empty value for the
                      campus network itself
  --add-account=USER:PASSWORD[@SERVICE[+SERVICE...]]
                      add one entry to the end of the login list and keep the
                      ones already there, written as --account is; the option
                      may be repeated
  --remove-account=USER
                      take that entry out of the login list; the option may be
                      repeated
  --set-password=USER:SECRET
                      change the password of that entry and leave the rest of
                      it as it is
  --set-isp=USER:SERVICE[+SERVICE...]
                      change the service types of that entry, in the order they
                      are to be tried; an empty value is the campus network
  --disable-account=USER
                      leave that entry out of the login list without deleting
                      its password
  --enable-account=USER
                      put that entry back into the login list
  --save              write what was given here into config.json as well,
                      instead of using it for this run only

Options, for the settings a machine with no browser and no display would
otherwise have to open the settings page for:
  --interval=SECONDS  the gap between the end of one check and the start of the
                      next, %s
  --timeout=SECONDS   how long one request to it may take, %s
  --auto-login=BOOL   sign in again when the session was dropped
  --check-internet=BOOL
                      ask the probe addresses whether there is a network at all
                      once the session is up; it feeds the status display and
                      does not decide the login
  --verbose-log=BOOL  write the detail of every check, not only every change
  --log-to-file=BOOL  write logs/app.log as well as the console
  --switch-to-preferred-service=BOOL
                      sign in again when the session is up on a service type
                      other than the first one of its entry
  --check-for-updates=BOOL
                      look for a newer release while running
  --update-channel=stable|prerelease
                      which releases an update may move to
  --language=auto|zh|en
                      the language of the settings page, the log and the report
  --portal=URL        the portal home page, read for the client IP, and the
                      address the passwords are submitted to
  --eportal=URL       the Dr.COM eportal root the login request goes to
  --account-prefix=TEXT
                      what is put in front of every account as it is submitted
  --probe-url=URL     one address asked whether there is a network at all; the
                      option may be repeated, and what it names replaces the
                      whole list; an empty value says no probe is made
  --off-campus-interval=SECONDS
                      the longest wait between checks while the cheap pre-check
                      judges this machine not to be on the campus network, %s:
                      with no campusCIDRs named, that judgement is the
                      portal page not answering, and with ranges named it is no
                      address of this machine being inside one. A round it stops
                      is one look at the portal, without a sign-in, and the wait
                      grows to this bound instead of staying at --interval
  --preferred-move-limit=N
                      how many refusals the portal may answer while moving a
                      session that is already up onto the first service type of
                      its entry, 0 meaning no limit. Only the portal's own
                      refusals count: a sign-in that times out or cannot be made
                      is not one of them. Once that many have been answered the
                      program stops asking on its own and says so, and moving
                      the session is left to the reader
  --campus-cidr=CIDR  one address range of the campus network, such as
                      10.9.0.0/16; the option may be repeated, and what it names
                      replaces the whole list. The campus network is the portal
                      being reachable and an address of this machine being in one
                      of these ranges; an empty value says no range is used and
                      the portal alone decides

A BOOL is written true or false, or 1 and 0.

A click on the tray icon opens the settings page in a window this program draws
itself when this build carries one and the machine can show it, and in the default
browser otherwise.

Option for the tray mode:
  --app[=ADDR]        open the settings page in a window of its own, without the
                      browser around it, when the tray starts and whenever the
                      icon is clicked; ADDR is where to serve the page, and
                      leaving it out keeps it on loopback. A build that draws its
                      own window uses that; otherwise a browser of the Chromium
                      family is needed, and the default browser is the fallback

Option for the run command:
  --settings=ADDR     also serve the settings page on ADDR, for example
                      127.0.0.1:8088 or 0.0.0.0:8088, so a machine with no tray
                      and no display can still be configured from a browser.
                      The address to open, token and all, is printed to the
                      console (standard error) and never to logs/app.log: the
                      token is one time, and a file would keep it on disk. Each
                      opening replaces it, so the newest line is the one that
                      works. The bare port is refused

Option for the status command:
  --json              print one line of JSON instead of the report; the exit
                      codes are the same either way

Option for the update command:
  --install           put the release the check found in place, when this build
                      can check what it downloads and this copy can replace
                      itself. Without the option nothing is downloaded

An option may also be written as --name value, but the form above is the one to
use when the value holds a character the shell would otherwise act on, such as
the @ of a service suffix.

Options are read from the command line, so a container or a service without a
terminal can be provisioned without running the setup wizard.

Shortcuts:
  -cli, -daemon   same as the run command
  -test-login     same as the login command

Files:
  config.json and logs/ live next to the executable, or in the directory named
  by --home.
`,
		app.Version,
		// The three ranges are printed from the constants the command line refuses a
		// value outside of, and those are the ones internal/config holds a file to (see
		// TestTheUsageNamesTheSameRangesTheConfigurationHolds): the digits are not written
		// into this text, since a second copy of a bound is a bound that drifts.
		rangeWords(minCheckIntervalSeconds, maxCheckIntervalSeconds),
		rangeWords(minHTTPTimeoutSeconds, maxHTTPTimeoutSeconds),
		rangeWords(minOffCampusCheckSeconds, maxOffCampusCheckSeconds),
	)
}

// options holds the values the command line may override. A machine with nobody
// at the keyboard can be configured without the wizard or the settings page.
type options struct {
	// home is the directory that holds config.json and logs/, when it is not
	// the one next to the executable.
	home     *string
	username *string
	password *string
	// passwordFile is a path to read the password from, for the machines where the
	// secret belongs in neither the config file nor the command line: every user
	// that can see the process list can read the command line.
	passwordFile *string
	isp          *string
	// accounts are entries given whole, written as user:password@service, in the
	// order they are to be tried. A provisioning script fills the login list by
	// repeating the option.
	accounts []string
	// The edits below change one entry of the login list each and name the
	// account they are about, so a list written once can be corrected later
	// without writing all of it out again.
	addAccounts      []string
	removeAccounts   []string
	setPasswords     []string
	setISPs          []string
	disabledAccounts []string
	enabledAccounts  []string
	// settings is the address to serve the settings page on, for the run
	// command; nil leaves the page off.
	settings *string
	// app is the address to serve the settings page on for the tray mode, nil
	// when the settings page is only opened on demand. An empty address means
	// loopback on a port the system picks.
	app *string
	// save also writes the overrides to config.json.
	save bool
	// json prints the status report as JSON instead of text.
	json bool
	// install has the update command put the release it found in place.
	install bool
	// noLog keeps the log on the console alone, for the machines that have no
	// room for it on the flash.
	noLog bool
	// quiet drops the per check detail, which a service that writes its console
	// into the system log otherwise fills that log with.
	quiet bool
	// The settings below are the ones the settings page would otherwise be the
	// only way to change: a machine with no browser and nobody at the keyboard
	// has no page to open. A nil one leaves the configured value alone.
	interval          *int
	timeout           *int
	autoLogin         *bool
	checkInternet     *bool
	verboseLog        *bool
	logToFile         *bool
	switchToPreferred *bool
	checkForUpdates   *bool
	updateChannel     *string
	language          *string
	// offCampusInterval is the longest wait between checks while the machine is off
	// the campus network, and preferredMoveLimit how many refusals of the portal may
	// be spent moving a session that is up back onto the first service type of its
	// entry - a sign-in that times out is not one of them.
	offCampusInterval  *int
	preferredMoveLimit *int
	// The four below are the settings the page had and the command line did not.
	// They are also the ones the configuration repairs rather than only reports:
	// checkLoaded puts the shipped default back where an address or the prefix
	// cannot be used, so a value that got as far as a save would be written down
	// and then read as something else. They are refused while the line is read,
	// before anything is written.
	portal        *string
	eportal       *string
	accountPrefix *string
	// probeURLs replaces the whole probe list, so the empty value is a value of
	// its own: naming no address means no probe is made, while not naming the
	// option at all leaves the configured list alone. probesGiven tells the two
	// apart, which a length cannot.
	probeURLs   []string
	probesGiven bool
	// campusCIDRs is the range list of the campus network, with the same shape: the
	// options name the whole list and an empty value is a value of its own, saying no
	// range is used. cidrsGiven tells that apart from naming no option at all.
	campusCIDRs []string
	cidrsGiven  bool
}

// The range the two settings the check loop runs on are held to, here and in
// normalize of internal/config. A value outside it turns the check timer into a
// hot loop or makes every request time out after the fact, so it is refused
// while the command line is read rather than written down and clamped by the
// next read.
const (
	minCheckIntervalSeconds = 5
	maxCheckIntervalSeconds = 24 * 60 * 60
	minHTTPTimeoutSeconds   = 2
	maxHTTPTimeoutSeconds   = 15 * 60
	// The off-campus wait is held to the check interval's own range: it is the same
	// kind of value, multiplied into a time.Duration by the loop, so one outside the
	// range is refused here rather than written down and clamped by the next read.
	minOffCampusCheckSeconds = 5
	maxOffCampusCheckSeconds = 24 * 60 * 60
)

// errUnknownOption is the refusal parseOptions makes for an argument this build
// does not read, and it is a value of its own because the caller has to tell it
// apart from every other refusal: an option this build does not know may be one a
// newer build wrote into an autostart entry, while an option left without its value
// is an entry no build can start from. The first is kept, the second is written
// again. See syncAutostart.
var errUnknownOption = errors.New("unknown option")

// knownOption reports whether arg is one of the options this program defines.
// That tells a forgotten value apart from a value that merely starts with a
// dash, such as a password.
func knownOption(arg string) bool {
	name, _, _ := strings.Cut(arg, "=")
	switch name {
	case "--home", "--username", "--password", "--password-file", "--isp", "--account", "--settings",
		"--app", "--save", "--json", "--install", "--no-log", "--quiet",
		"--add-account", "--remove-account", "--set-password", "--set-isp", "--disable-account",
		"--enable-account",
		"--interval", "--timeout", "--auto-login", "--check-internet", "--verbose-log",
		"--log-to-file", "--switch-to-preferred-service", "--check-for-updates", "--update-channel",
		"--language", "--portal", "--eportal", "--account-prefix", "--probe-url",
		"--off-campus-interval", "--preferred-move-limit", "--campus-cidr":
		return true
	}
	return false
}

// takesValue reports whether the option needs a value of its own. --app is not
// one of them: an address is optional there, and leaving it out is the common
// case on a desktop.
func takesValue(name string) bool {
	switch name {
	case "--home", "--username", "--password", "--password-file", "--isp", "--account", "--settings",
		"--add-account", "--remove-account", "--set-password", "--set-isp", "--disable-account",
		"--enable-account", "--interval", "--timeout", "--auto-login", "--check-internet",
		"--verbose-log", "--log-to-file", "--switch-to-preferred-service", "--check-for-updates",
		"--update-channel", "--language", "--portal", "--eportal", "--account-prefix",
		"--probe-url", "--off-campus-interval", "--preferred-move-limit", "--campus-cidr":
		return true
	}
	return false
}

// flagOption reports whether name is a switch that carries no value of its own.
// Such a switch may still be written with one: --save=false is how a script says
// the switch is off, and it used to be read as --save.
func flagOption(name string) bool {
	switch name {
	case "--save", "--json", "--install", "--no-log", "--quiet":
		return true
	}
	return false
}

// flagValue reads the value one of those switches was written with. Only the
// four spellings a script writes are accepted, and anything else is refused
// rather than read as "on": --save=false wrote the password into config.json,
// which is the opposite of what it says.
func flagValue(name, value string) (bool, error) {
	if on, err := boolValue(name, value); err == nil {
		return on, nil
	}
	return false, fmt.Errorf("%s takes no value, or true or false after an '='", name)
}

// boolValue reads the value of a setting that is on or off. It is the same four
// spellings a switch is written with, so --auto-login=false is read the way
// --save=false is.
func boolValue(name, value string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true", "1":
		return true, nil
	case "false", "0":
		return false, nil
	}
	return false, fmt.Errorf("%s takes true or false, and %q is neither", name, value)
}

// rangeWords is how a range is written, in the usage text and in a refusal: the same
// shape from the same two numbers. The text is what a reader budgets against before
// typing, so it has to be the range that same reader would be refused by.
func rangeWords(low, high int) string {
	return fmt.Sprintf("%d to %d", low, high)
}

// secondsValue reads one of the two settings the check loop runs on, refusing a
// value the configuration would silently hold to something else.
func secondsValue(name, value string, low, high int) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || n < low || n > high {
		return 0, fmt.Errorf("%s takes a number of seconds from %d to %d, and %q is not one", name, low, high, value)
	}
	return n, nil
}

// updateChannelValue reads which releases an update may move to. The two names
// are the ones the configuration stores, so a mistyped one is refused here
// rather than read as stable later.
func updateChannelValue(value string) (string, error) {
	switch channel := strings.ToLower(strings.TrimSpace(value)); channel {
	case config.UpdateChannelStable:
		return config.UpdateChannelStable, nil
	case config.UpdateChannelPrerelease:
		return config.UpdateChannelPrerelease, nil
	}
	return "", fmt.Errorf("--update-channel takes %s or %s, and %q is neither", config.UpdateChannelStable, config.UpdateChannelPrerelease, value)
}

// languageValue reads the interface language, refusing a name i18n does not
// know: a mistyped one used to fall back to the language of the system, which
// reads as "the setting was taken" when it was not.
func languageValue(value string) (string, error) {
	switch lang := i18n.Lang(strings.ToLower(strings.TrimSpace(value))); lang {
	case i18n.LangAuto, i18n.LangZH, i18n.LangEN:
		return string(lang), nil
	}
	return "", fmt.Errorf("--language takes %s, %s or %s, and %q is none of them", i18n.LangAuto, i18n.LangZH, i18n.LangEN, value)
}

// urlValue reads one of the two portal addresses. What it accepts is asked of
// config.ValidHTTPURL, which is the judge the configuration itself uses, so a
// value that passes here is one checkLoaded keeps: a refused one would otherwise
// be written down by --save and read back as the shipped default, and the reader
// would find out from a log line that the address they set is not in use.
func urlValue(name, value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if !config.ValidHTTPURL(trimmed) {
		return "", fmt.Errorf("%s takes an absolute http or https address, written the way the address bar shows it, such as http://10.9.1.3/, with no '#' and no space or control character in it, and %q is not one", name, value)
	}
	return trimmed, nil
}

// accountPrefixValue reads the text put in front of every account as it is
// submitted. The rule is the configuration's own and is not written again here:
// the only exported way to ask it is Validate, which answers with the same field
// path the settings page is given for that input, so what passes here is what a
// save keeps. A prefix carries no secret and is not echoed back, so the whole
// value is safe to name.
func accountPrefixValue(value string) (string, error) {
	asked := config.Config{AccountPrefix: value}
	if _, refused := asked.Validate()["accountPrefix"]; refused {
		return "", fmt.Errorf("--account-prefix is put in front of every account as it is submitted, so it cannot be empty, begin or end with a space, or hold a control character or one of \" #?&=/%%\"; %q is not one", value)
	}
	return value, nil
}

// probeValue reads one address of the probe list, counting from one so the
// refusal names the entry of the command line that is wrong: a list written on
// one line is long enough that "one of them is not an address" leaves the reader
// guessing. A blank entry is not an address to check but the value that says no
// probe is made, so it passes here and is left out of the list that is used.
func probeValue(position int, value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", nil
	}
	if !config.ValidHTTPURL(trimmed) {
		return "", fmt.Errorf("--probe-url %d takes an absolute http or https address, written the way the address bar shows it, such as http://connectivitycheck.gstatic.com/generate_204, with no '#' and no space or control character in it, and %q is not one", position, value)
	}
	return trimmed, nil
}

// moveLimitValue reads how many refusals of the portal may be spent moving a session
// that is up back onto the first service type of its entry. 0 is a value of its own -
// no limit at all - so a reader asking the program to keep trying is not refused, and
// a count below zero is refused because it reads as a number of attempts before the
// first one, which is not a setting.
func moveLimitValue(value string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || n < 0 {
		return 0, fmt.Errorf("--preferred-move-limit takes a count of attempts, 0 or more, where 0 means no limit, and %q is not one", value)
	}
	return n, nil
}

// cidrValue reads one address range of the campus network, counting from one so the
// refusal names the entry of the command line that is wrong. A blank entry is the
// value that says no range is used, so it passes here and is left out of the list
// that is used, the way probeValue treats a blank probe.
func cidrValue(position int, value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", nil
	}
	if !config.ValidCIDR(trimmed) {
		return "", fmt.Errorf("--campus-cidr %d takes an address range written as CIDR, such as 10.9.0.0/16 or fd00::/8, and %q is not one", position, value)
	}
	return trimmed, nil
}

// optionNameOf is what an error may carry about an argument this program does not
// read: the option name alone, cut before the '=' so a mistyped --pasword=SECRET
// is reported as --pasword, and bounded so a long argument cannot be copied into
// a log that outlives the run. An argument without an '=' is its own name.
func optionNameOf(arg string) string {
	name, _, _ := strings.Cut(arg, "=")
	const limit = 48
	if len(name) > limit {
		name = name[:limit] + "..."
	}
	return name
}

// knownWord reports whether arg starts with a dash without being an option this
// program reads: the shortcuts and the flag the config command takes. They are
// left in the argument list so a misspelled option can be told apart from them.
func knownWord(arg string) bool {
	switch arg {
	case "-h", "--help", "-help", "-v", "--version",
		"-test-login", "--test-login",
		"-cli", "--cli", "-daemon", "--daemon", "-headless",
		"-show", "--show":
		return true
	}
	return false
}

// set records one option that carries a value, reporting false when it is not
// one of ours. The switches that carry none are recorded by setFlag, which reads
// the value a switch was written with instead of taking it as "on".
func (o *options) set(name, value string) (bool, error) {
	switch name {
	case "--home":
		v := value
		o.home = &v
	case "--username":
		v := value
		o.username = &v
	case "--password":
		v := value
		o.password = &v
	case "--password-file":
		v := value
		o.passwordFile = &v
	case "--isp":
		v := value
		o.isp = &v
	case "--account":
		o.accounts = append(o.accounts, value)
	case "--add-account":
		o.addAccounts = append(o.addAccounts, value)
	case "--remove-account":
		o.removeAccounts = append(o.removeAccounts, value)
	case "--set-password":
		o.setPasswords = append(o.setPasswords, value)
	case "--set-isp":
		o.setISPs = append(o.setISPs, value)
	case "--disable-account":
		o.disabledAccounts = append(o.disabledAccounts, value)
	case "--enable-account":
		o.enabledAccounts = append(o.enabledAccounts, value)
	case "--settings":
		v := value
		o.settings = &v
	case "--app":
		v := value
		o.app = &v
	case "--interval":
		n, err := secondsValue(name, value, minCheckIntervalSeconds, maxCheckIntervalSeconds)
		if err != nil {
			return false, err
		}
		o.interval = &n
	case "--timeout":
		n, err := secondsValue(name, value, minHTTPTimeoutSeconds, maxHTTPTimeoutSeconds)
		if err != nil {
			return false, err
		}
		o.timeout = &n
	case "--off-campus-interval":
		n, err := secondsValue(name, value, minOffCampusCheckSeconds, maxOffCampusCheckSeconds)
		if err != nil {
			return false, err
		}
		o.offCampusInterval = &n
	case "--preferred-move-limit":
		n, err := moveLimitValue(value)
		if err != nil {
			return false, err
		}
		o.preferredMoveLimit = &n
	case "--auto-login", "--check-internet", "--verbose-log", "--log-to-file",
		"--switch-to-preferred-service", "--check-for-updates":
		on, err := boolValue(name, value)
		if err != nil {
			return false, err
		}
		switch name {
		case "--auto-login":
			o.autoLogin = &on
		case "--check-internet":
			o.checkInternet = &on
		case "--verbose-log":
			o.verboseLog = &on
		case "--log-to-file":
			o.logToFile = &on
		case "--switch-to-preferred-service":
			o.switchToPreferred = &on
		case "--check-for-updates":
			o.checkForUpdates = &on
		}
	case "--update-channel":
		channel, err := updateChannelValue(value)
		if err != nil {
			return false, err
		}
		o.updateChannel = &channel
	case "--language":
		lang, err := languageValue(value)
		if err != nil {
			return false, err
		}
		o.language = &lang
	case "--portal", "--eportal":
		url, err := urlValue(name, value)
		if err != nil {
			return false, err
		}
		if name == "--portal" {
			o.portal = &url
		} else {
			o.eportal = &url
		}
	case "--account-prefix":
		prefix, err := accountPrefixValue(value)
		if err != nil {
			return false, err
		}
		o.accountPrefix = &prefix
	case "--probe-url":
		probe, err := probeValue(len(o.probeURLs)+1, value)
		if err != nil {
			return false, err
		}
		// The blank entry is kept in the list that was written on the command line
		// so the position in a refusal is the position the reader counts, and left
		// out of the list that is used.
		o.probeURLs = append(o.probeURLs, probe)
		o.probesGiven = true
	case "--campus-cidr":
		cidr, err := cidrValue(len(o.campusCIDRs)+1, value)
		if err != nil {
			return false, err
		}
		o.campusCIDRs = append(o.campusCIDRs, cidr)
		o.cidrsGiven = true
	default:
		return false, nil
	}
	return true, nil
}

// setFlag records one of the switches that carry no value of their own, on or
// off, reporting false when name is not one of them.
func (o *options) setFlag(name string, on bool) bool {
	switch name {
	case "--save":
		o.save = on
	case "--json":
		o.json = on
	case "--install":
		o.install = on
	case "--no-log":
		o.noLog = on
	case "--quiet":
		o.quiet = on
	default:
		return false
	}
	return true
}

// parseOptions pulls the options out of args and returns what is left.
// Each option is accepted as --name=value or as --name value. An argument that
// starts with a dash and is not a known word is a typo, and it is reported by its
// option name alone: the argument may be a misspelled --password, and the log
// outlives the token and is copied around. A lone -- ends the options, so a word
// after it is never read as one.
func parseOptions(args []string) (options, []string, error) {
	var opts options
	rest := make([]string, 0, len(args))

	for i := 0; i < len(args); i++ {
		if args[i] == "--" {
			// Everything after it is a word: this is how an argument that begins
			// with a dash is handed to a command that takes one.
			rest = append(rest, args[i+1:]...)
			break
		}
		name, value, hasValue := strings.Cut(args[i], "=")
		if !knownOption(name) {
			// A lone - is what a reader writes in place of an argument that is
			// missing, not a typo to report.
			if args[i] != "-" && strings.HasPrefix(args[i], "-") && !knownWord(args[i]) {
				return opts, nil, fmt.Errorf("%w %q", errUnknownOption, optionNameOf(args[i]))
			}
			rest = append(rest, args[i])
			continue
		}
		if takesValue(name) && !hasValue {
			if i+1 >= len(args) || knownOption(args[i+1]) {
				return opts, nil, fmt.Errorf("%s needs a value", name)
			}
			i++
			value = args[i]
		}
		if name == "--home" && strings.HasPrefix(value, "-") {
			// A directory named like an option is what a forgotten value makes:
			// --home -cli would keep the settings in a directory called -cli. The
			// absolute path, or ./ in front of it, is what says otherwise.
			return opts, nil, fmt.Errorf("--home needs a directory name, and one starting with a dash is read as another option; write it as an absolute path, or with ./ in front of it")
		}
		if flagOption(name) {
			on := true
			if hasValue {
				parsed, err := flagValue(name, value)
				if err != nil {
					return opts, nil, err
				}
				on = parsed
			}
			opts.setFlag(name, on)
			continue
		}
		if _, err := opts.set(name, value); err != nil {
			return opts, nil, err
		}
	}
	return opts, rest, nil
}

// given reports whether this run has anything to apply on top of the
// configuration: an option on the command line, or a password systemd
// handed over to a unit that names no account itself.
func (o options) given() bool {
	return o.accountGiven() || o.settingsGiven() || o.noLog || o.quiet || credentialPasswordPath() != ""
}

// settingsGiven reports whether one of the settings the settings page would
// otherwise be the only way to change was given.
func (o options) settingsGiven() bool {
	return o.interval != nil || o.timeout != nil || o.autoLogin != nil || o.checkInternet != nil ||
		o.verboseLog != nil || o.logToFile != nil || o.switchToPreferred != nil ||
		o.checkForUpdates != nil || o.updateChannel != nil || o.language != nil ||
		o.portal != nil || o.eportal != nil || o.accountPrefix != nil || o.probesGiven ||
		o.offCampusInterval != nil || o.preferredMoveLimit != nil || o.cidrsGiven
}

// accountGiven reports whether one of the account options was used. Only then is
// the reminder about --save printed: that reminder is about a secret used for one
// run only, while --no-log is a switch meant to be passed on every start.
func (o options) accountGiven() bool {
	return o.username != nil || o.password != nil || o.passwordFile != nil ||
		o.isp != nil || len(o.accounts) > 0 || o.accountEditsGiven()
}

// accountEditsGiven reports whether one of the options that change a single
// entry of the login list was given.
func (o options) accountEditsGiven() bool {
	return len(o.addAccounts) > 0 || len(o.removeAccounts) > 0 || len(o.setPasswords) > 0 ||
		len(o.setISPs) > 0 || len(o.disabledAccounts) > 0 || len(o.enabledAccounts) > 0
}

// secretOnTheCommandLine reports whether an account option carries a password.
// --account holds the account and the password in the same text, so the entry has
// to be read to tell them apart: an account named on its own is not a secret.
func (o options) secretOnTheCommandLine() bool {
	if o.password != nil {
		return true
	}
	for _, raw := range o.accounts {
		if entry, err := parseAccount(raw); err == nil && entry.Password != "" {
			return true
		}
	}
	// The two edits that can carry a password hold it the way --account does,
	// after a colon, so they have to be read to tell it from an account.
	for _, raw := range o.addAccounts {
		if entry, err := parseAccount(raw); err == nil && entry.Password != "" {
			return true
		}
	}
	for _, raw := range o.setPasswords {
		if _, password, ok := strings.Cut(raw, ":"); ok && password != "" {
			return true
		}
	}
	return false
}

// applyTo copies the overrides onto cfg. An option that was not given leaves
// the configured value alone. The account options replace the login list: a
// provisioning script names the accounts to use, in the order it names them.
func (o options) applyTo(cfg *config.Config) error {
	switch {
	// --account with --password is answered by the first case as well: it names
	// the account whole and its password a second time, which is what that
	// message is about. A third case listing only --password was never reached.
	case len(o.accounts) > 0 && (o.username != nil || o.password != nil || o.passwordFile != nil || o.isp != nil):
		return fmt.Errorf("--account names the account and the service itself, so it cannot be combined with --username, --password, --password-file or --isp")

	case o.password != nil && o.passwordFile != nil:
		return fmt.Errorf("--password and --password-file both name the password")
	}

	switch {
	case len(o.accounts) > 0:
		list := make([]config.Account, 0, len(o.accounts))
		for _, raw := range o.accounts {
			entry, err := parseAccount(raw)
			if err != nil {
				return err
			}
			// A password written into the option belongs to this run, and --save
			// writes it down for the runs that follow.
			if entry.Password != "" {
				entry.PasswordSource = config.SourceRun
			}
			list = append(list, entry)
		}
		cfg.Accounts = list

	case o.username != nil || o.isp != nil:
		// One account described field by field. What is not given is taken from
		// the entry that is already there, so a password can be changed without
		// repeating the account it belongs to.
		var entry config.Account
		if len(cfg.Accounts) > 0 {
			entry = cfg.Accounts[0]
		}
		if o.username != nil {
			entry.Username = *o.username
		}
		if o.password != nil {
			entry.Password = *o.password
			entry.PasswordSource = config.SourceRun
		}
		if o.isp != nil {
			entry.ISPs = []string{*o.isp}
		}
		if len(entry.ISPs) == 0 {
			// An account named on its own has no service type yet, and the
			// campus network is the one the portal's dropdown starts with.
			entry.ISPs = []string{""}
		}
		cfg.Accounts = []config.Account{entry}

	case o.password != nil:
		// Only a password: a service is handed its secret without writing the
		// account out again. It belongs to the entry already first, and the rest of
		// the list is left alone.
		if len(cfg.Accounts) == 0 {
			cfg.Accounts = []config.Account{{Password: *o.password, PasswordSource: config.SourceRun, ISPs: []string{""}}}
		} else {
			cfg.Accounts[0].Password = *o.password
			cfg.Accounts[0].PasswordSource = config.SourceRun
		}
	}

	if err := o.editAccounts(cfg); err != nil {
		return err
	}

	// A file named here or handed over by systemd becomes the configuration's own
	// for this run, and --save writes the path down and not the secret. A file the
	// configuration names is only reported when it cannot be read.
	//
	// The password systemd handed over belongs to this run and not to the
	// account: the path stays in the environment it was read from, and --save
	// writes down the path --password-file named and never this one. Whichever
	// one is used is named on the terminal, since a reader looking at config.json
	// would otherwise not see why another secret is in use than the one there.
	credential := credentialPasswordPath()
	configuredPasswordFile := cfg.PasswordFile
	fromCredential := false
	named := false
	switch {
	case len(o.accounts) > 0 && credential != "":
		return fmt.Errorf("--account carries the password itself, so it cannot be combined with a password read from a file")
	case o.passwordFile != nil:
		cfg.PasswordFile = *o.passwordFile
		named = true
	case o.password != nil:
		// Named on the command line: there is nothing to read.
	case credential != "":
		note := fmt.Sprintf("note: the password is read from %s", credential)
		if configuredPasswordFile != "" && configuredPasswordFile != credential {
			note += fmt.Sprintf(", which replaces the passwordFile %s of config.json", configuredPasswordFile)
		}
		if loose := readableByOthers(credential); loose != "" {
			note += "; " + loose
		}
		fmt.Fprintln(os.Stderr, note)
		cfg.PasswordFile = credential
		fromCredential = true
		named = true
	}
	if named {
		if notice := cfg.LoadPasswords(); notice != "" {
			return fmt.Errorf("%s", notice)
		}
	}
	if fromCredential {
		// Put back: the environment of this run is not a setting of the account,
		// and config.json keeps the path it had.
		cfg.PasswordFile = configuredPasswordFile
	}

	if o.noLog {
		cfg.LogToFile = false
	}
	if o.quiet {
		cfg.VerboseLog = false
	}
	// The settings a machine with no browser would otherwise have to open the
	// settings page for. They come after the two switches above, so a --log-to-file
	// or --verbose-log written on the same line is the one that stands.
	if o.interval != nil {
		cfg.CheckIntervalSeconds = *o.interval
	}
	if o.timeout != nil {
		cfg.HTTPTimeoutSeconds = *o.timeout
	}
	if o.offCampusInterval != nil {
		cfg.OffCampusCheckSeconds = *o.offCampusInterval
	}
	if o.preferredMoveLimit != nil {
		cfg.PreferredMoveLimit = *o.preferredMoveLimit
	}
	if o.autoLogin != nil {
		cfg.AutoLogin = *o.autoLogin
	}
	if o.checkInternet != nil {
		cfg.CheckInternet = *o.checkInternet
	}
	if o.verboseLog != nil {
		cfg.VerboseLog = *o.verboseLog
	}
	if o.logToFile != nil {
		cfg.LogToFile = *o.logToFile
	}
	if o.switchToPreferred != nil {
		cfg.SwitchToPreferredService = *o.switchToPreferred
	}
	if o.checkForUpdates != nil {
		cfg.CheckForUpdates = *o.checkForUpdates
	}
	if o.updateChannel != nil {
		cfg.UpdateChannel = *o.updateChannel
	}
	if o.language != nil {
		cfg.Language = *o.language
	}
	if o.portal != nil {
		cfg.PortalBaseURL = *o.portal
	}
	if o.eportal != nil {
		cfg.EportalURL = *o.eportal
	}
	if o.accountPrefix != nil {
		cfg.AccountPrefix = *o.accountPrefix
	}
	if o.probesGiven {
		// The list is replaced and not added to, the way --account replaces the
		// login list: a script names the addresses the machine is to use, and a
		// list it has to keep in step with by hand is one that drifts. An empty
		// list is a state of its own - no probe is made - and not a request to
		// leave the configured ones alone, which is what no option at all says.
		cfg.ProbeURLs = make([]string, 0, len(o.probeURLs))
		for _, probe := range o.probeURLs {
			if probe == "" {
				continue
			}
			cfg.ProbeURLs = append(cfg.ProbeURLs, probe)
		}
	}
	if o.cidrsGiven {
		// Replaced, not added to, for the same reason --probe-url replaces its list: a
		// script names the ranges the machine is on, and an empty list is a state of its
		// own - the criterion is the portal alone.
		cfg.CampusCIDRs = make([]string, 0, len(o.campusCIDRs))
		for _, cidr := range o.campusCIDRs {
			if cidr == "" {
				continue
			}
			cfg.CampusCIDRs = append(cfg.CampusCIDRs, cidr)
		}
	}
	return nil
}

// credentialName is the name of the credential a systemd unit hands over:
// LoadCredential=password:/some/file puts that file at
// $CREDENTIALS_DIRECTORY/password, unreadable by another process.
const credentialName = "password"

// credentialPasswordPath is where systemd left the credential for this run, and ""
// when there is none: every run systemd did not start, and every unit that asks for
// no credential.
func credentialPasswordPath() string {
	dir := os.Getenv("CREDENTIALS_DIRECTORY")
	if dir == "" {
		return ""
	}
	path := filepath.Join(dir, credentialName)
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		return ""
	}
	return path
}

// readableByOthers says so, in one line, when the file holding a password can be
// read by someone other than its owner, and "" when it cannot. systemd makes the
// file it hands over private; a unit or a wrapper script that made it 0644 has
// put the secret where every user of the machine can read it.
func readableByOthers(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	if mode := info.Mode().Perm(); mode&0o004 != 0 {
		return fmt.Sprintf("the file is mode %#o, so any user of this machine can read the password in it", mode)
	}
	return ""
}

// parseAccount reads the one line form of an account, user:password@service
// [+service...]. The @ introduces the services, separated by + with an optional
// @ in front of each; an empty element is the campus network.
func parseAccount(raw string) (config.Account, error) {
	if strings.Count(raw, "@") > 1 {
		return config.Account{}, fmt.Errorf("--account takes one @ at most, the one that introduces the services; a password holding another needs --username and --password")
	}
	credentials, services := raw, ""
	if i := strings.Index(raw, "@"); i >= 0 {
		credentials, services = raw[:i], raw[i+1:]
	}
	username, password, ok := strings.Cut(credentials, ":")
	if !ok || strings.TrimSpace(username) == "" {
		return config.Account{}, fmt.Errorf("--account is written as user:password@service, and this value is not")
	}

	// Leaving the part after the password out means the campus network, and an
	// entry with no service type cannot be submitted: the suffix is filled in
	// here, since a run without --save skips the normalization that supplies it.
	entry := config.Account{Username: strings.TrimSpace(username), Password: password, ISPs: []string{""}}
	entry.ISPs = parseServices(services)
	return entry, nil
}

// parseServices reads the service types of an entry: the part after the @ of an
// account, or the value of --set-isp. An empty element is the campus network, and
// an entry with no service type cannot be submitted, so an empty value is one
// empty element rather than none.
func parseServices(services string) []string {
	if services == "" {
		return []string{""}
	}
	out := make([]string, 0, strings.Count(services, "+")+1)
	for _, part := range strings.Split(services, "+") {
		part = strings.TrimSpace(part)
		if part == "" {
			out = append(out, "")
			continue
		}
		out = append(out, "@"+strings.TrimPrefix(part, "@"))
	}
	return out
}

// editAccounts applies the options that change one entry of the login list. An
// entry none of them names is left as it is, which is what makes them usable on a
// list a provisioning script wrote without writing all of it out again.
func (o options) editAccounts(cfg *config.Config) error {
	if !o.accountEditsGiven() {
		return nil
	}
	// --account is the whole list, so an edit of one entry has nothing to be
	// applied to: which of the two was meant cannot be told from the line.
	if len(o.accounts) > 0 {
		return fmt.Errorf("--account writes the whole list, so it cannot be combined with an option that changes one entry of it")
	}
	for _, raw := range o.addAccounts {
		entry, err := parseAccount(raw)
		if err != nil {
			return err
		}
		if findAccount(cfg, entry.Username) >= 0 {
			return fmt.Errorf("--add-account: %q is already in the list; --set-password, --set-isp and --disable-account change an entry that is there", entry.Username)
		}
		if entry.Password != "" {
			entry.PasswordSource = config.SourceRun
		}
		cfg.Accounts = append(cfg.Accounts, entry)
	}
	for _, raw := range o.removeAccounts {
		username := strings.TrimSpace(raw)
		index := findAccount(cfg, username)
		if index < 0 {
			return fmt.Errorf("--remove-account: there is no account named %q in the list", username)
		}
		cfg.Accounts = append(cfg.Accounts[:index], cfg.Accounts[index+1:]...)
	}
	for _, raw := range o.setPasswords {
		username, password, ok := strings.Cut(raw, ":")
		if !ok || strings.TrimSpace(username) == "" {
			return fmt.Errorf("--set-password is written as user:password, and this value is not")
		}
		index := findAccount(cfg, strings.TrimSpace(username))
		if index < 0 {
			return fmt.Errorf("--set-password: there is no account named %q in the list", strings.TrimSpace(username))
		}
		cfg.Accounts[index].Password = password
		cfg.Accounts[index].PasswordSource = config.SourceRun
	}
	for _, raw := range o.setISPs {
		username, services, ok := strings.Cut(raw, ":")
		if !ok || strings.TrimSpace(username) == "" {
			return fmt.Errorf("--set-isp is written as user:SERVICE[+SERVICE...], and this value is not; an empty value after the colon is the campus network")
		}
		index := findAccount(cfg, strings.TrimSpace(username))
		if index < 0 {
			return fmt.Errorf("--set-isp: there is no account named %q in the list", strings.TrimSpace(username))
		}
		cfg.Accounts[index].ISPs = parseServices(services)
	}
	for _, raw := range o.disabledAccounts {
		index := findAccount(cfg, strings.TrimSpace(raw))
		if index < 0 {
			return fmt.Errorf("--disable-account: there is no account named %q in the list", strings.TrimSpace(raw))
		}
		cfg.Accounts[index].Disabled = true
	}
	for _, raw := range o.enabledAccounts {
		index := findAccount(cfg, strings.TrimSpace(raw))
		if index < 0 {
			return fmt.Errorf("--enable-account: there is no account named %q in the list", strings.TrimSpace(raw))
		}
		cfg.Accounts[index].Disabled = false
	}
	return nil
}

// findAccount is the position of the entry named username in the login list, and
// -1 when the list has none.
func findAccount(cfg *config.Config, username string) int {
	for i, entry := range cfg.Accounts {
		if entry.Username == username {
			return i
		}
	}
	return -1
}

// check reports an option that does not belong to the command that was asked
// for, so a stray option is refused before the command runs.
func (o options) check(command string) error {
	// help and version describe the program itself and read no options, so they
	// answer whatever else was written on the command line.
	if command == "help" || command == "version" {
		return nil
	}
	switch {
	case o.settings != nil && command != "run" && command != "daemon":
		return fmt.Errorf("--settings belongs to the run command, %s does not serve a settings page", command)
	case o.app != nil:
		// The tray is the only mode with a window, and it is started by naming
		// no command.
		return fmt.Errorf("--app belongs to the tray mode, %s does not open a window", command)
	case o.install && command != "update":
		return fmt.Errorf("--install belongs to the update command,"+
			" %s does not install a release", command)
	case o.json && command != "status" && command != "update":
		return fmt.Errorf("--json belongs to the status and update commands,"+
			" %s has nothing to report as JSON", command)
	}
	return nil
}

// checkTray reports an option that needs a tray icon in a build that has none.
// The tray opens a window of its own, so a build with no desktop session cannot
// honour --app, and refusing it is better than ignoring it after start.
func checkTray(o options, hasTray bool) error {
	if o.app != nil && !hasTray {
		return fmt.Errorf("--app needs the tray, which this build does not have")
	}
	return nil
}

// checkTrayOptions reports an option that only a command can honour. A tray run
// names no command, so --json, --install and --settings are refused here.
func (o options) checkTrayOptions() error {
	switch {
	case o.settings != nil:
		return fmt.Errorf("--settings belongs to the run command, the tray serves its page on loopback")
	case o.install:
		return fmt.Errorf("--install belongs to the update command," +
			" the tray does not install a release")
	case o.json:
		return fmt.Errorf("--json belongs to the status and update commands," +
			" the tray has nothing to report as JSON")
	}
	return nil
}

// The shortcut words are turned into the command they stand for before this is
// called, see invocation, so a shortcut and its command go through the same
// checks here.

// runCommand runs the command named by args[0]. The options have already been
// taken out of args, since --home has to be known before the directory holding
// config.json and logs/ can be resolved.
func runCommand(args []string, appDir string, opts options) int {
	command := args[0]
	// An address where a command belongs is what --app and --settings look like
	// when the '=' was left out, so it is named as an address wherever it is
	// refused. Writing it in front of the option it belongs to is a likely
	// mistake, and the answer should say which one it is.
	addressHint := ""
	if _, _, err := net.SplitHostPort(command); err == nil {
		addressHint = fmt.Sprintf("; an address is written with an '=', as in --app=%s or --settings=%s", command, command)
	}
	// A word that names no command is refused here, before the options get a
	// sentence of their own that would name it, and it is not printed: see
	// describeUnknownCommand.
	if !knownCommand(command) {
		fmt.Fprintf(os.Stderr, "%s%s\n\n", describeUnknownCommand(command), addressHint)
		printUsage(os.Stderr)
		return 2
	}
	// A word left after the command used to be dropped without a word: `status
	// extra` and `config --shwo` looked like they had done what was asked. The
	// one argument a command reads here is the flag of config.
	if err := checkCommandArgs(command, args[1:]); err != nil {
		logging.Log.Error("%v", err)
		fmt.Fprintf(os.Stderr, "%v\n\n", err)
		printUsage(os.Stderr)
		return 2
	}
	if err := opts.check(command); err != nil {
		logging.Log.Error("%v%s", err, addressHint)
		fmt.Fprintf(os.Stderr, "%v%s\n\n", err, addressHint)
		printUsage(os.Stderr)
		return 2
	}

	switch command {
	case "run", "daemon":
		return cmdRun(appDir, opts)
	case "status":
		return cmdStatus(appDir, opts)
	case "update":
		return cmdUpdate(appDir, opts)
	case "login":
		return cmdLogin(appDir, opts)
	case "config":
		return cmdConfig(appDir, args[1:], opts)
	case "version":
		fmt.Println(versionLine())
		return 0
	case "help":
		printUsage(os.Stdout)
		return 0
	}
	// knownCommand accepts no word the switch does not answer above.
	return 2
}

// commandWords are the words runCommand answers, in the order printUsage lists
// them. knownCommand and the suggestion both read this one list, so a command
// added to the dispatch is a command the suggestion can offer.
var commandWords = []string{"run", "daemon", "status", "update", "login", "config", "version", "help"}

// knownCommand reports whether word names a command of this program.
func knownCommand(word string) bool {
	for _, name := range commandWords {
		if word == name {
			return true
		}
	}
	return false
}

// describeUnknownCommand is what a word that names no command is told, and the
// word itself is never part of the answer. It is where a password typed without
// its option lands, as `--username u SECRET` leaves SECRET as the only word on
// the line, and this answer goes to a terminal, a log collector and the journal.
// A likely misspelling is named instead; otherwise the answer says what happened
// and lists the commands, so the reader has somewhere to go without the word
// being written down.
func describeUnknownCommand(word string) string {
	if guess, ok := nearestCommand(word); ok {
		return fmt.Sprintf("unknown command: did you mean %q?", guess)
	}
	return "unknown command: this word is neither a command of this program nor an" +
		" option; a value typed without its option lands here, which is why it is" +
		" not printed. The commands are " + strings.Join(commandWords, ", ") + "."
}

// nearestCommand is the command word closest to word, and whether it is close
// enough to be offered as what was meant. The comparison ignores case, since a
// command written with a capital letter is the same word.
func nearestCommand(word string) (string, bool) {
	reach := suggestionReach(word)
	lower := strings.ToLower(word)
	best, bestDistance := "", reach+1
	for _, name := range commandWords {
		if distance := editDistance(lower, name); distance < bestDistance {
			best, bestDistance = name, distance
		}
	}
	return best, bestDistance <= reach
}

// suggestionReach is how many edits a word may be from a command and still be
// offered as a misspelling of it: one for a word of up to four characters, two
// above that. A short word two edits from a command has little left of what was
// typed, while a swapped pair in a longer word costs two edits and is still
// plainly the same intent, as in "staus" for "status".
func suggestionReach(word string) int {
	if len([]rune(word)) <= 4 {
		return 1
	}
	return 2
}

// editDistance is the number of insertions, deletions and substitutions that
// turn a into b.
func editDistance(a, b string) int {
	ar, br := []rune(a), []rune(b)
	previous := make([]int, len(br)+1)
	current := make([]int, len(br)+1)
	for j := range previous {
		previous[j] = j
	}
	for i := 1; i <= len(ar); i++ {
		current[0] = i
		for j := 1; j <= len(br); j++ {
			substitution := 1
			if ar[i-1] == br[j-1] {
				substitution = 0
			}
			current[j] = min(previous[j]+1, current[j-1]+1, previous[j-1]+substitution)
		}
		previous, current = current, previous
	}
	return previous[len(br)]
}

// checkCommandArgs refuses what a command does not read. Nothing is dropped
// quietly: a script that wrote an argument the command never looks at is waiting
// for a report that would never come.
func checkCommandArgs(command string, args []string) error {
	switch command {
	case "help", "version":
		// The two describe the program itself and read nothing else.
		return nil
	case "config":
		for _, arg := range args {
			if arg == "--show" || arg == "-show" {
				continue
			}
			return fmt.Errorf("config reads --show and nothing else")
		}
		return nil
	case "run", "daemon", "status", "update", "login":
		if len(args) > 0 {
			return fmt.Errorf("%s takes no further argument", command)
		}
		return nil
	}
	return nil
}

// loadForCLI reads config.json, applies whatever the command line overrode and
// sets up the logging and language the configuration asks for. It reports a hard
// failure so commands can return a non zero exit code.
func loadForCLI(appDir string, opts options) (*config.Config, bool) {
	cfg, err := config.LoadConfig(filepath.Join(appDir, "config.json"))
	if err != nil {
		if !errors.Is(err, config.ErrLoadedWithRepairs) {
			fmt.Fprintf(os.Stderr, "config error: %v\n", err)
			return cfg, false
		}
		// A repair is not a failure to read, and the run is one a package starts
		// again at every boot with nobody to answer it: what the file held was
		// changed in memory to values this build can use, so the run goes on with
		// the configuration that came back, as the tray always has. The line says
		// what was changed and to what, so the reader has the one thing to do —
		// correct the file, or write the repaired values with --save. A file from
		// a newer version is repaired here too and is still not written over; that
		// refusal comes from Save and is reported there, never as a saved file.
		logging.Log.Warn("the configuration was repaired in memory, and this run goes on with the values it could use: %v", err)
	}
	// What reading the password file had to say, said before the options are
	// applied: an entry it could not fill is skipped, and without this line a
	// command that finds no account gives no reason for it.
	if notice := cfg.PasswordNotice(); notice != "" {
		fmt.Fprintln(os.Stderr, notice)
	}

	if opts.given() {
		if opts.secretOnTheCommandLine() {
			// Once per run and never per check: the process list of every user of
			// the machine holds this secret, and a reader who did not know has no
			// way to tell from the report alone.
			fmt.Fprintln(os.Stderr, "warning: the password is on this command line, where every user of this machine can read it from the process list; --password-file or $CREDENTIALS_DIRECTORY keeps it off")
		}
		if err := opts.applyTo(cfg); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return cfg, false
		}
		if opts.save {
			// Save drops the passwords when they are not remembered, so writing
			// one down means turning the setting on, and that overrules a
			// deliberate "not kept in the file". It is turned on only for a
			// secret this run actually holds: --password and the two edits that
			// carry one are that, while --password-file names a path and holds
			// no secret at all, so it leaves the setting as the file had it.
			remembered := opts.secretOnTheCommandLine() && !cfg.RememberPassword
			if remembered {
				cfg.RememberPassword = true
			}
			if err := cfg.Save(); err != nil {
				fmt.Fprintf(os.Stderr, "writing the config: %v\n", err)
				return cfg, false
			}
			// Said once and only when the setting changed: nothing else in the
			// file or in the report below shows that this run overruled it, and
			// a reader who set it on purpose has to be able to tell.
			if remembered {
				fmt.Fprintln(os.Stderr, "note: --save writes the password into config.json, so rememberPassword is now on")
			}
			if report := cfg.Protect(); report != "" {
				fmt.Fprintln(os.Stderr, report)
			}
			if notice := cfg.PasswordNotice(); notice != "" {
				fmt.Fprintln(os.Stderr, notice)
			}
			fmt.Fprintf(os.Stderr, "config updated: %s\n", cfg.Path())
			// The file is the only thing this wrote. A copy that is running decided what
			// to do from the configuration it read, and goes on doing it: on a machine
			// with no tray and no settings page - the usual service deployment - nothing
			// else would tell the reader that the new value is not in effect yet, and
			// the three steps that make it take are in docs/DEPLOYMENT.md. Said whether
			// or not a copy is found running: the one that matters may be a service
			// under another user, whose lock this run cannot see, and a note about a
			// reload nobody needs costs a line while a missing one costs a wrong number.
			fmt.Fprintln(os.Stderr, "note: a copy that is already running keeps the settings it read until it is reloaded: systemctl reload sdautologin, or kill -HUP <pid> does the same thing")
		} else if opts.accountGiven() || opts.settingsGiven() {
			fmt.Fprintln(os.Stderr, "note: the values given on the command line are used for this run only, add --save to write them to the config file")
		}
	}

	i18n.SetLang(i18n.Lang(cfg.Language))
	logging.Log.SetVerbose(cfg.VerboseLog)
	if !cfg.LogToFile {
		// The log file was opened before the configuration could be read, since a
		// failure to read it has to be logged as well. It is closed here when the
		// configuration says it is not wanted.
		logging.Log.CloseFile()
	}
	// The configuration this run has to live with has been read, and that is the
	// point the copy an update moved aside stops being the way back from a
	// release that cannot read this machine's configuration. It is cleared here
	// rather than at the start of the program. See clearLeftover.
	clearLeftover()
	return cfg, true
}

// checkAccountForRun reports whether a background run may start with what it
// was given. A service has nobody to answer the wizard, so a run with nothing
// to sign in with is refused, unless the settings page is served.
func checkAccountForRun(cfg *config.Config, opts options) error {
	if cfg.Configured() || opts.settings != nil {
		return nil
	}
	return errors.New("no account configured: pass --username and --password, or --account, or run the config command first")
}

func cmdRun(appDir string, opts options) int {
	cfg, ok := loadForCLI(appDir, opts)
	if !ok {
		return 1
	}
	if err := checkAccountForRun(cfg, opts); err != nil {
		logging.Log.Error("%v", err)
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if held, other := platform.AcquireSingleInstance(appDir, false); !held {
		// The note names the copy that owns this settings directory, so a reader
		// who started this one by mistake has something to close, and a reader
		// who thinks the two directories differ can see which one it is about.
		// A run that could not ask the question at all is not that: it says the
		// one thing that is wrong with it and stops.
		note := other.Note(appDir)
		if other.Undecided {
			logging.Log.Error("%s", note)
		} else {
			logging.Log.Info("%s, so this one stops", note)
		}
		fmt.Fprintln(os.Stderr, note)
		return 1
	}

	state := app.New(cfg)
	stop := make(chan struct{})
	var settingsServer *app.Server

	if opts.settings != nil {
		// The page does not need a tray, so a machine with no display can be
		// configured from a browser the same way a desktop is.
		server := app.NewServer(state, *opts.settings, func() {
			// The page asked the program to exit. That ends a background run
			// the same way a signal does.
			close(stop)
		})
		defer server.Stop()
		settingsServer = server

		url, err := server.URL()
		if err != nil {
			// Into the log too: a port that cannot be bound, held by another program
			// or reserved by this machine, is the failure this option meets most
			// often.
			logging.Log.Error("settings page: %v", err)
			fmt.Fprintf(os.Stderr, "settings page: %v\n", err)
			return 1
		}
		if servesBeyondThisMachine(*opts.settings) {
			// The page is protected by the token in the address it is handed
			// out with, so an address that other machines can reach is worth a
			// word on the terminal the person running this is looking at: the
			// log is copied around and its reader may be a collector.
			fmt.Fprintf(os.Stderr, "warning: %s is not loopback, so the settings page is reachable from the network; the token in the address is all that protects it, so keep the port on a trusted network or in front of a tunnel\n", *opts.settings)
		}
		// The address goes to the terminal the person running this is looking
		// at, and not into the log: it carries the one time token, and the log
		// outlives the token and is copied around. It is said whether or not an
		// account is written down, since a machine that already has one is
		// exactly the machine whose page is opened later to change it.
		fmt.Fprintf(os.Stderr, "settings page at %s\n", url)
		if !cfg.Configured() {
			// This run was allowed to start with nothing to sign in with
			// because of the page, so the log says why the checks will report
			// a missing account until one is written there.
			logging.Log.Warn("no account is written down yet, write one through the settings page")
		}
	}

	// A second copy is told where the page is, or that there is none, so its
	// request gets an answer. The address is read when it is asked for: the page
	// is opened with a one-off one that is then replaced.
	go platform.WaitForSettingsRequest(func() {
		if settingsServer == nil {
			logging.Log.Warn("another copy asked for the settings page, which the background mode does not serve")
			return
		}
		// The address is made so the request can be answered with one, but it
		// carries the one time token and is not used here, so it is not logged.
		if _, err := settingsServer.URL(); err != nil {
			logging.Log.Warn("another copy asked for the settings page, and its address could not be made: %v", err)
			return
		}
		logging.Log.Info("another copy asked for the settings page, it was handed the current address")
	})

	runHeadless(state, stop)
	return 0
}

// servesBeyondThisMachine reports whether addr, the address the settings page is
// served on, can be reached from another machine: the token in the address it is
// handed out with is then the only thing protecting a page that writes the
// configuration. An address this program cannot read is answered with yes, since
// what it means is not knowable here.
func servesBeyondThisMachine(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(host), "localhost") {
		return false
	}
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
		return !ip.IsLoopback()
	}
	// A name that is not localhost, or no host at all: the second binds every
	// interface, and where the first points is nothing this program can say.
	return true
}

func cmdStatus(appDir string, opts options) int {
	cfg, ok := loadForCLI(appDir, opts)
	if !ok {
		return 1
	}
	st := portal.NewClient(cfg).QueryStatus()
	// The campus test is evaluated on the answer above rather than asked again: the portal
	// has been asked once, and the half that is left is which of this machine's addresses
	// the configuration's ranges hold. Nothing is signed in.
	campus := campusVerdict(cfg, st.Reachable)

	if opts.json {
		return writeStatusJSON(cfg.PortalBaseURL, st, campus)
	}

	if campus == campusUnknown && !st.Reachable {
		// The one case the report cannot settle, and the one thing a reader can do about
		// it. On stderr, so the report a script reads is unchanged.
		fmt.Fprintln(os.Stderr, "note: with no campusCIDRs in the configuration, a portal that does not answer cannot be told from a portal that is down; the exit code is 1 for both")
	}

	fmt.Printf("portal       : %s\n", cfg.PortalBaseURL)
	fmt.Printf("campus       : %s\n", campus)
	fmt.Printf("reachable    : %v\n", st.Reachable)
	fmt.Printf("state_known  : %v\n", st.Known)
	fmt.Printf("online       : %v\n", st.Online)
	fmt.Printf("client_ip    : %s\n", blank(st.ClientIP))
	fmt.Printf("account      : %s\n", blank(st.Account))
	fmt.Printf("online_since : %s\n", blank(st.OnlineSince))
	fmt.Printf("detail       : %s\n", st.Message)

	return statusExitCode(st, campus)
}

// statusReport is the machine readable form of the status command. Where a field
// also exists in the settings API it keeps that name.
type statusReport struct {
	Portal string `json:"portal"`
	// Campus is whether the campus test puts this machine on the campus network: "on",
	// "off" or "unknown". It is a field of its own because "the portal could not be
	// asked" is two answers, and a monitor or a container health check has to be able to
	// tell a machine that left the campus network from a portal that is down.
	Campus      string `json:"campus"`
	State       string `json:"state"`
	Reachable   bool   `json:"reachable"`
	Known       bool   `json:"known"`
	Online      bool   `json:"online"`
	ClientIP    string `json:"clientIp"`
	Account     string `json:"account"`
	OnlineSince string `json:"onlineSince"`
	Detail      string `json:"detail"`
}

// The four things a single check can find.
const (
	// The portal did not answer, so nothing is known about the session.
	stateUnreachable = "unreachable"
	// It answered, but the reply said nothing usable about this client.
	stateUnknown = "unknown"
	stateOnline  = "online"
	// The portal says this client is not signed in.
	stateOffline = "offline"
)

func newStatusReport(portalBaseURL string, st portal.Status, campus string) statusReport {
	return statusReport{
		Portal:      portalBaseURL,
		Campus:      campus,
		State:       statusState(st),
		Reachable:   st.Reachable,
		Known:       st.Known,
		Online:      st.Online,
		ClientIP:    st.ClientIP,
		Account:     st.Account,
		OnlineSince: st.OnlineSince,
		Detail:      st.Message,
	}
}

// statusState names what the check found, finer grained than the exit code: a
// portal that cannot be reached and one that answers nothing useful are both
// exit code 1.
func statusState(st portal.Status) string {
	switch {
	case !st.Reachable:
		return stateUnreachable
	case !st.Known:
		return stateUnknown
	case st.Online:
		return stateOnline
	default:
		return stateOffline
	}
}

// statusExitCode is the code a monitoring script reads: 0 online, 1 unknown or a
// failure to ask the portal, 3 the portal says this client is not signed in.
func statusExitCode(st portal.Status, campus string) int {
	// Away from the campus network is a state of its own and not a failure: nothing is
	// wrong with a machine that left, the program is idle there by design, and the portal
	// not answering is the expected result rather than the alarm the other codes report.
	// It wins over the session answers because it explains them: a session that is not up
	// while the machine is away is not a session that dropped.
	if campus == campusOff {
		return exitOffCampus
	}
	switch statusState(st) {
	case stateOnline:
		return 0
	case stateOffline:
		return 3
	default:
		return 1
	}
}

// writeStatusJSON prints the report as a single line, so a script can read it
// without a parser that spans lines. The exit code is the same as for the text
// form, so either can be used to watch the session.
func writeStatusJSON(portalBaseURL string, st portal.Status, campus string) int {
	err := json.NewEncoder(os.Stdout).Encode(newStatusReport(portalBaseURL, st, campus))
	if err != nil {
		fmt.Fprintf(os.Stderr, "writing the status: %v\n", err)
		return 1
	}
	return statusExitCode(st, campus)
}

// updateClient is the release page of this project, as a variable so a test can
// point the command at a forge of its own. The address is the one the program
// already carries, see app.Repo.
var updateClient = app.UpdateClient

// cmdUpdate is the manual check. The reader asked for it here, so it runs
// whatever checkForUpdates says; updateChannel is still honoured, since it
// decides which releases the check may take.
func cmdUpdate(appDir string, opts options) int {
	cfg, ok := loadForCLI(appDir, opts)
	if !ok {
		return 1
	}
	current, err := update.ParseVersion(app.Version)
	if err != nil {
		fmt.Fprintf(os.Stderr, "the version of this build cannot be read: %v\n", err)
		return 1
	}
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "the program file cannot be found: %v\n", err)
		return 1
	}
	target := update.Native(exe)
	client := updateClient()
	channel := cfg.UpdateChannelValue()
	check, err := client.Check(context.Background(), channel, current, target)
	if err != nil {
		// The one failure here: the question itself could not be asked.
		fmt.Fprintf(os.Stderr, "the release page could not be asked: %v\n", err)
		return 1
	}

	// The check is reported whatever the install did: a reader who asked for one
	// still wants to know what was found, and why nothing happened.
	var installed string
	var installErr error
	if opts.install {
		installed, installErr = installRelease(client, check, target)
	}
	if installErr != nil {
		fmt.Fprintln(os.Stderr, installErr)
	}

	report := newUpdateReport(check, installed)
	if opts.json {
		if err := json.NewEncoder(os.Stdout).Encode(report); err != nil {
			fmt.Fprintf(os.Stderr, "writing the update report: %v\n", err)
			return 1
		}
	} else {
		printUpdateReport(report)
	}
	if installErr != nil {
		return 1
	}
	return 0
}

// installRelease puts the release the check found in place. It returns the
// program file that was written, and an error when an install was asked for and
// could not be done; having nothing to install is not a failure.
func installRelease(c *update.Client, check update.Check,
	t update.Target) (string, error) {
	switch {
	case !check.Newer:
		return "", nil
	case !check.Signed:
		return "", errors.New("nothing was installed: this build carries no signing" +
			" key, so it cannot check what it downloads")
	case !check.Install.Possible:
		return "", fmt.Errorf("nothing was installed: %s", check.Install.Reason)
	}
	path, err := c.Install(context.Background(), check.Release, t)
	if err != nil {
		return "", fmt.Errorf("nothing was installed: %w", err)
	}
	logging.Log.Info("%s installed over %s, it takes effect on the next start",
		check.Latest, path)
	return path, nil
}

// updateReport is the machine readable form of the update command, in the style
// of statusReport: one line of JSON holding what the text form prints.
type updateReport struct {
	Channel string `json:"channel"`
	Current string `json:"current"`
	// Latest is the release that was found, empty when nothing is newer.
	Latest string `json:"latest"`
	Newer  bool   `json:"newer"`
	// Installable is whether this copy can put the release in place, and Reason
	// says why not when it cannot.
	Installable bool   `json:"installable"`
	Signed      bool   `json:"signed"`
	Reason      string `json:"reason,omitempty"`
	// Detail is the one line a reader is shown.
	Detail string `json:"detail"`
	// Installed is the program file a release was written over, empty when
	// nothing was installed.
	Installed string `json:"installed,omitempty"`
}

// newUpdateReport is the report of one check, and of the install of it when one
// was asked for and done.
func newUpdateReport(c update.Check, installed string) updateReport {
	r := updateReport{
		Channel:     string(c.Channel),
		Current:     c.Current,
		Latest:      c.Latest,
		Newer:       c.Newer,
		Installable: c.Install.Possible,
		Signed:      c.Signed,
		Detail:      c.Describe(),
		Installed:   installed,
	}
	if !c.Install.Possible {
		r.Reason = c.Install.Reason
	}
	if installed != "" {
		r.Detail = c.Latest + " was installed over " + installed +
			", it takes effect on the next start"
	}
	return r
}

// printUpdateReport writes what was found and what was done about it. The lines
// are the fields the JSON form carries, so a reader can compare the two.
func printUpdateReport(r updateReport) {
	fmt.Printf("channel      : %s\n", r.Channel)
	fmt.Printf("current      : %s\n", r.Current)
	fmt.Printf("latest       : %s\n", blank(r.Latest))
	fmt.Printf("newer        : %v\n", r.Newer)
	fmt.Printf("installable  : %v\n", r.Installable)
	fmt.Printf("signed       : %v\n", r.Signed)
	if r.Reason != "" {
		fmt.Printf("reason       : %s\n", r.Reason)
	}
	if r.Installed != "" {
		fmt.Printf("installed    : %s\n", r.Installed)
	}
	fmt.Printf("detail       : %s\n", r.Detail)
}

// The exit codes of the login command. A monitoring script loops on this command
// and reads its code rather than the line it prints, and the two failures are not
// the same thing: sending a password the portal has already refused again is what
// locks an account, so a refusal has to stop a retry loop while an unreachable
// portal must not.
const (
	// The portal accepted the credentials, or the client was already online, so
	// there was nothing to submit.
	loginSignedIn = 0
	// There is nothing to sign in with: no account, or a configuration that
	// cannot be read.
	loginCannotRun = 1
	// The portal answered and refused these credentials: do not retry, check the
	// account and the password first.
	loginRefused = 4
	// The portal could not be asked, or answered something that is not a login
	// answer: retrying later is the right thing to do.
	loginUnreachable = 5
	// Another copy of the program is running and owns the login.
	loginAlreadyRunning = 6
)

// loginExitCode turns one attempt into the code a script reads. An accepted
// login and a session that was already up are the same answer for a retry loop;
// the difference that matters is between a portal that refused the password and a
// portal that could not be asked.
func loginExitCode(test app.LoginTest) int {
	switch {
	case test.AlreadyOnline || test.Result.Success:
		return loginSignedIn
	case test.Result.RetCode != "" || (test.After.Reachable && test.After.Known):
		// The portal answered, with its own ret_code or with a usable view of the
		// session, so the refusal is its verdict on these credentials. A login
		// request that failed while the portal page answered is reported as a
		// refusal too: the answer a script must not retry on is the safe one to
		// give when the two cannot be told apart.
		return loginRefused
	default:
		return loginUnreachable
	}
}

func cmdLogin(appDir string, opts options) int {
	// The portal keeps one session per address, and a copy running in the
	// background is already signing in with the same account: a second request
	// from here would race that copy's check loop over one session. The copy that
	// is running is the one that signs in, so this one stops and says so.
	if held, other := platform.AcquireSingleInstance(appDir, false); !held {
		note := other.Note(appDir)
		if other.Undecided {
			// Nothing could be asked, so nothing is known about a copy that
			// owns the login. The line about another copy is not printed: it
			// would be a claim about a copy this run never saw.
			logging.Log.Error("%s, so no login is submitted", note)
			fmt.Fprintln(os.Stderr, note)
			return loginAlreadyRunning
		}
		fmt.Fprintln(os.Stderr, "another copy of the program is running and owns the login; this one submits nothing")
		// Which copy that is: the login is owned by the copy working on the same
		// settings directory, so the note is about that one and says how to stop
		// it. Two lines rather than one because the first is what a script's
		// reader greps for and the second is where the directory is.
		logging.Log.Info("%s, so this one submits nothing", note)
		fmt.Fprintln(os.Stderr, note)
		return loginAlreadyRunning
	}
	cfg, ok := loadForCLI(appDir, opts)
	if !ok {
		return loginCannotRun
	}
	attempts := cfg.Attempts()
	if len(attempts) == 0 {
		fmt.Fprintln(os.Stderr, "no account configured, run: SDAutoLogin config")
		return loginCannotRun
	}
	// A one shot test is about the first entry, the one the program tries first.
	// The settings page can test any of them.
	attempt := attempts[0]
	test := app.New(cfg).TestLogin(attempt)
	fmt.Printf("before       : online=%v ip=%s account=%s\n",
		test.Before.Online, blank(test.Before.ClientIP), blank(test.Before.Account))
	if test.AlreadyOnline {
		fmt.Println("submitted    : nothing, the portal already reports this client as online")
		fmt.Printf("after        : online=%v ip=%s account=%s\n",
			test.After.Online, blank(test.After.ClientIP), blank(test.After.Account))
		// Nothing is wrong: the session is up. Testing a different account
		// would need the session down, and this program never signs one out.
		return loginSignedIn
	}
	fmt.Printf("submitted    : %s (password %d chars, entry %d of %d)\n",
		attempt.Entry(), len(attempt.Password), attempt.Index+1, len(cfg.Accounts))
	fmt.Printf("success      : %v\n", test.Result.Success)
	fmt.Printf("ret_code     : %s\n", blank(test.Result.RetCode))
	fmt.Printf("message      : %s\n", test.Result.Message)
	// The reply is the portal's own text, and a portal that answers an error page
	// or an echo of the request can carry the password in it: what is printed is
	// masked the same way the request in the log is.
	fmt.Printf("raw_reply    : %s\n", portal.Truncate(portal.MaskSecrets(test.Result.Raw)))
	fmt.Printf("after        : online=%v ip=%s account=%s\n",
		test.After.Online, blank(test.After.ClientIP), blank(test.After.Account))

	if !test.Result.Success {
		code := loginExitCode(test)
		if code == loginRefused {
			// The code is what a script reads, so the one thing it must not do
			// is said here as well, next to the answer of the portal.
			fmt.Fprintln(os.Stderr, "the portal refused these credentials; do not retry, check the account and the password first")
		}
		return code
	}
	return loginSignedIn
}

func cmdConfig(appDir string, rest []string, opts options) int {
	cfg, ok := loadForCLI(appDir, opts)
	if !ok {
		return 1
	}
	for _, arg := range rest {
		if arg == "--show" || arg == "-show" {
			fmt.Printf("config_file : %s\n", cfg.Path())
			fmt.Printf("summary     : %s\n", cfg.Summary())
			return 0
		}
	}
	if opts.accountGiven() || opts.settingsGiven() {
		// What was asked for came from the command line and is already written down,
		// and the wizard would ask for it again: its password prompt cannot offer a
		// stored secret without printing it, so Enter there would drop the password
		// this run just saved.
		return 0
	}
	if err := runSetupWizard(cfg); err != nil {
		// The wizard says what went wrong; the exit status is what a script
		// reads, and a configuration that was not written is not a success.
		return 1
	}
	return 0
}

func blank(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}
