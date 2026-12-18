// Package config reads and writes config.json and holds the settings type
// every other package works with.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"sdautologin/internal/i18n"
	"sdautologin/internal/update"
)

// Account is one entry of the login list: an account and the service types it
// may be used with, in the order they are tried. The portal allows one session
// per client address, so the list is a failover order: an entry that is out of
// credit, whose password changed or that was closed gives way to the next one.
type Account struct {
	Username string `json:"username"`
	// Password is empty in the file when the password is not remembered, and
	// empty in what the settings page is given: the page writes this field and
	// never reads it, so a stored secret is never sent to a browser.
	Password string `json:"password,omitempty"`
	// PasswordSource is not part of the file. It records where the password in
	// memory came from, so one read from a password file is not written back into
	// config.json and the page can say where a password is without being handed
	// one.
	PasswordSource string `json:"passwordSource,omitempty"`
	// Disabled keeps an entry out of the login list without deleting its
	// password. The field is inverted, so an absent one means "in use": a flag
	// that has to be present for an entry to work is easy to lose while editing
	// by hand.
	Disabled bool `json:"disabled,omitempty"`
	// ISPs are the service suffixes to try for this account, in order, where an
	// empty string is the campus network itself. The suffix is what the portal's
	// own login page appends to the account.
	ISPs []string `json:"isps"`
}

// Config mirrors config.json, stored next to the executable.
type Config struct {
	// Accounts is the login list, in priority order: the first entry that signs
	// in is the one the session keeps.
	Accounts []Account `json:"accounts"`

	// Username, Password and AccountSuffix belong to the versions before the
	// login list existed, when there was one account. They are read, moved into
	// Accounts and not written again.
	Username      string `json:"username,omitempty"`
	Password      string `json:"password,omitempty"`
	AccountSuffix string `json:"accountSuffix,omitempty"`

	// RememberPassword decides whether the passwords are written to disk. One
	// switch covers the whole list, since the mode the program is for needs them
	// all on.
	RememberPassword bool `json:"rememberPassword"`

	// PasswordFile names a file the passwords are read from. No colon on any line
	// makes it one password, for the first entry; a colon makes it
	// "account:password" lines. What is read from it is never written back here.
	PasswordFile string `json:"passwordFile,omitempty"`

	// passwordNotice is what loading the password file had to report, for the
	// caller to log. It is not part of the file.
	passwordNotice string

	// repairs is what normalize had to change in memory, as lines a reader can act on:
	// a file that says one second is run at five, and the number it was is not in the
	// configuration any more. It is read by checkLoaded, which reports a repaired file,
	// and by Save, which reports what it changed as it writes. It is not part of the
	// file, and normalize resets it on every call so nothing is reported twice.
	repairs []string

	// PortalBaseURL is the portal home page, which embeds the client IP the
	// portal sees (the NAT egress address, not the local one).
	PortalBaseURL string `json:"portalBaseUrl"`
	// EportalURL is the Dr.COM eportal root, on port 801.
	EportalURL string `json:"eportalUrl"`

	// AccountPrefix is fixed to ",0," for a desktop browser login.
	AccountPrefix string `json:"accountPrefix"`

	CheckIntervalSeconds int `json:"checkIntervalSeconds"`
	HTTPTimeoutSeconds   int `json:"httpTimeoutSeconds"`
	// OffCampusCheckSeconds is the longest wait between checks while the campus
	// network test judges this machine not to be on the campus network: with no
	// CampusCIDRs named, that judgement is the portal page not answering, and with
	// ranges named it is no address of this machine being inside one. A round it
	// stops is one look at the portal, without a sign-in, and the wait between
	// rounds grows to this bound instead of staying at the interval above. It is
	// held to the check interval's own range, for the same reason: multiplied into
	// a time.Duration, a value large enough to wrap it fires the timer at once.
	OffCampusCheckSeconds int `json:"offCampusCheckSeconds"`
	// PreferredMoveLimit is how many sign-ins may be spent moving a session that is
	// already up onto the first service type of its entry. A portal that refuses the
	// move keeps the session where it is, and after this many refusals it is not
	// asked again; 0 means no limit.
	PreferredMoveLimit int  `json:"preferredMoveLimit"`
	AutoLogin          bool `json:"autoLogin"`
	CheckInternet      bool `json:"checkInternet"`
	// VerboseLog writes per-check diagnostics, so a dropped session stays
	// diagnosable after the fact.
	VerboseLog bool `json:"verboseLog"`
	// LogToFile writes the log to logs/app.log as well as to the console. A
	// machine with a small flash turns it off: its service manager already
	// collects the console output, and the file is the same text on the flash.
	LogToFile bool `json:"logToFile"`
	// SwitchToPreferredService signs in again when the session is up on a
	// service type other than the first one of its entry. A session already up
	// (signed in by hand, or by an earlier run) stays where it is; with this
	// off, its service type is only reported to the page.
	SwitchToPreferredService bool     `json:"switchToPreferredService"`
	ProbeURLs                []string `json:"probeUrls"`
	// CampusCIDRs are the address ranges the campus network is made of, written as
	// CIDR. They are the half of the campus-network criterion that the portal cannot
	// answer: an address of this machine inside one of these ranges says the machine
	// is on the campus network, and the portal being reachable is the other half.
	// Empty is a criterion of its own - the portal alone - and is what a campus with
	// one address on the wired and the wireless side needs. A value that is not a
	// CIDR is refused, not dropped: see Validate and checkLoaded. Having none is
	// written as the empty list and never as null, so a fresh file and a save from the
	// page say the same thing; see normalize.
	CampusCIDRs []string `json:"campusCIDRs"`
	JsVersion   string   `json:"jsVersion"`
	// Language selects the interface language: auto, zh or en.
	Language string `json:"language"`

	// CheckForUpdates looks for a newer release and reports it. Off by default:
	// it is a request to a server the reader did not choose this run, and whether
	// the program makes it is theirs to decide. Nothing is installed unless this
	// copy can replace itself, which is reported either way.
	CheckForUpdates bool `json:"checkForUpdates"`
	// UpdateChannel is which releases an update may move to: "stable" for the
	// ones everyone gets, "prerelease" to try a version before it is one. An
	// empty or unknown value is read as stable.
	UpdateChannel string `json:"updateChannel"`

	// SchemaVersion is the version of the configuration file this one was read
	// from, and currentSchemaVersion in what is written: marshal sets it on the
	// copy the file is made from, so a file keeps saying which version it is.
	// A file with no such key is read as the oldest version this build knows.
	//
	// It is a plain field of the configuration and not a secret; the keys this
	// build does not understand are the ones that stay out of sight, and they
	// are not this. What the settings page is given therefore says which version
	// the running configuration came from and is told nothing a newer version
	// put in the file it could not read.
	SchemaVersion int `json:"schemaVersion"`

	// needsNewerBuild records that the file this configuration was read from
	// was written by a version above currentSchemaVersion. This build does not
	// know what its keys mean, so Save refuses: writing this build's shape over
	// it would drop what the newer one put there, and the reader would find
	// their settings gone. Running with it is allowed and is what happens; only
	// the write is refused.
	needsNewerBuild bool

	// unknownKeys are the top level keys of the file this configuration was read
	// from that this build has no field for, kept so that writing the file back
	// does not drop them. A version that comes after this one may keep a setting
	// here, and discarding it would lose a setting the reader made.
	//
	// What is kept is the value and not its bytes: the write decodes these members
	// and encodes them again, and encoding/json escapes <, > and & wherever it
	// writes them, so a value the file held as "a&b" is written back as "a\u0026b".
	// The value a later version reads is the value that was there; the text of it
	// is not. See TestAnUnknownValueComesBackDecodedEqualAndNotByteForByte.
	//
	// It is unexported on purpose, and that is the whole of the guarantee that
	// these keys never reach the settings page: marshal is the only reader, and
	// what is handed to the page is this struct, which encoding/json encodes from
	// the exported fields alone. A key kept here cannot be encoded into a page
	// payload, a log line or a report by any of them, so a secret a later version
	// decides to keep under one of these names stays in this process. See
	// TestUnknownKeysNeverReachTheSettingsPayload.
	unknownKeys map[string]json.RawMessage

	// accountUnknownKeys are the keys inside an entry of "accounts" that this build
	// has no field for. Unlike unknownKeys they are not kept, and cannot be: an
	// entry is decoded into an Account and encoded from it again, so a key a later
	// version put there is gone with the next save. They are recorded so that
	// checkLoaded can name what that save will lose, which is all this build can do
	// about them short of a container of its own for an entry.
	accountUnknownKeys []accountUnknownKey

	// runSecrets are the passwords this configuration was told were given to this
	// run alone, by --password or by --account. PageBase fills the list in from the
	// configuration a page request was built on, and marshal leaves a password that
	// is one of them out of the file: a page storing an unrelated setting is not the
	// operator asking for a secret meant for one run to be written down. --save is
	// that request, and it saves the configuration this program read, which has no
	// list. It is not part of the file.
	runSecrets []string

	path string
}

// accountUnknownKey is a key of one entry of the file's account list that this build
// has no field for, with what names the entry it is in: its position, which is what
// a message about a list uses everywhere else, and the username it was read with,
// which is how a reader finds the entry in the file. The value under the key is not
// part of this: it is not read, and a key this build cannot read is not one it can
// say anything about.
type accountUnknownKey struct {
	entry    int
	username string
	key      string
}

// The bounds normalize holds every value to, whatever the page or a hand edited
// file asked for. The upper ones matter: both values are multiplied into a
// time.Duration, and one large enough to wrap it becomes negative, which fires
// the timer at once and turns the check loop into a hot loop against the portal.
const (
	// A check a day apart is already far past useful.
	maxCheckIntervalSeconds = 24 * 60 * 60
	// A request that takes longer than this has failed whatever the portal says.
	maxHTTPTimeoutSeconds = 15 * 60

	// Five seconds is the shortest wait the check loop is allowed, so it is the
	// shortest the off-campus bound may be: a smaller one would ask for a wait
	// shorter than one round.
	minOffCampusCheckSeconds = 5
	// A day is the check interval's own upper bound, and an off-campus wait past it
	// is not a longer wait than the loop can already be set to.
	maxOffCampusCheckSeconds = 24 * 60 * 60
	// defaultOffCampusCheckSeconds is ten minutes: long enough that a portal which
	// cannot sign this machine in is not asked every fifteen seconds, short enough
	// that a machine carried back into range is seen again soon after.
	defaultOffCampusCheckSeconds = 600
	// defaultPreferredMoveLimit is three attempts: a refusal that repeats is a portal
	// that will keep refusing, and the reader is told rather than the program
	// spending sign-ins on it.
	defaultPreferredMoveLimit = 3

	// UpdateChannelStable and UpdateChannelPrerelease are the two update
	// channels. They are stored as written, so a configuration file stays
	// readable, and are checked where they are used.
	UpdateChannelStable     = "stable"
	UpdateChannelPrerelease = "prerelease"
)

// The schema version of the configuration file, under the key "schemaVersion":
// currentSchemaVersion is what this build writes, and what a file with no key is read as.
// Bump it when a key's meaning changes, or when a value this build writes would be
// misread by the previous version. A new top level field needs no bump - an older build
// keeps the top level keys it has no field for and writes them back (see marshal) - but a
// field inside an entry of "accounts" does: the entry is decoded into an Account and
// encoded again, so it is lost at that build's next save, and checkLoaded reports such a
// key while it is still in the file. A file above this version is not written.
const (
	currentSchemaVersion = 1
	// minSchemaVersion is the oldest version this build knows how to read. A
	// missing key, a zero and anything below this are all read as this one:
	// no version was ever published as 0, so a 0 is a hand edited or truncated
	// file, and reading it as the oldest shape is the reading that loses
	// nothing.
	minSchemaVersion = 1
)

func defaultConfig() *Config {
	return &Config{
		Accounts:             []Account{},
		PortalBaseURL:        "http://10.9.1.3/",
		EportalURL:           "http://10.9.1.3:801/eportal/",
		AccountPrefix:        ",0,",
		CheckIntervalSeconds: 15,
		HTTPTimeoutSeconds:   6,
		// Off campus the wait grows to this bound instead of staying at the interval.
		OffCampusCheckSeconds: defaultOffCampusCheckSeconds,
		// A move the portal refuses is tried this many times and no more.
		PreferredMoveLimit: defaultPreferredMoveLimit,
		AutoLogin:          true,
		RememberPassword:   true,
		CheckInternet:      true,
		VerboseLog:         true,
		LogToFile:          true,
		// On: the order of an entry's service types is there to be followed, and
		// the program signs in as the first one whenever it signs in itself. A
		// session that was already up moves only when this option is on.
		SwitchToPreferredService: true,
		Language:                 string(i18n.LangAuto),
		// Off, and the channel that cannot surprise anyone. The switch is the
		// reader's to turn on: see the field's comment.
		CheckForUpdates: false,
		UpdateChannel:   UpdateChannelStable,
		ProbeURLs: []string{
			"http://connect.rom.miui.com/generate_204",
			"http://www.baidu.com",
			"http://www.msftconnecttest.com/connecttest.txt",
		},
		JsVersion: "3.3.3",
	}
}

// LoadConfig reads path, creating it with defaults when missing.
func LoadConfig(path string) (*Config, error) {
	cfg := defaultConfig()
	cfg.path = path

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			if e := cfg.Save(); e != nil {
				return cfg, fmt.Errorf("write default config: %w", e)
			}
			return cfg, nil
		}
		return cfg, err
	}
	// Several Windows editors prepend a UTF-8 BOM, which json rejects.
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	// Unmarshal onto the defaults so fields added later keep sane values. This
	// also reads the schema version and keeps the keys this build has no field
	// for; see unmarshalFrom.
	if err := cfg.unmarshalFrom(data); err != nil {
		return cfg, fmt.Errorf("parse %s: %w", path, err)
	}
	cfg.normalize()
	// A file written by hand, by an installer or by an older version has no page
	// to report to, so what is wrong with it is reported here, and repaired
	// before the report: an address that did not pass is not where the passwords
	// are submitted, not even on the path that keeps going with what it could
	// read. A repair is not a failure to read, and the error says which of the
	// two it is: it carries ErrLoadedWithRepairs, so a caller that has somewhere
	// to go on from takes the configuration that comes back, while a caller that
	// needs a file it could read whole can still refuse the run.
	loadErr := cfg.checkLoaded()
	cfg.markStoredPasswords()
	cfg.passwordNotice = cfg.loadPasswords()
	if loadErr != nil {
		return cfg, fmt.Errorf("%s: %w", path, loadErr)
	}
	return cfg, nil
}

func (c *Config) Path() string { return c.path }

// PasswordNotice is what reading the password file had to report, or "" when
// there was nothing to say. The caller logs it; nothing here writes to a log.
func (c *Config) PasswordNotice() string { return c.passwordNotice }

// UpdateChannelValue is which releases the program may move to. An empty or
// unknown name reads as stable: the file is written by hand as often as by the
// page, and a value this program does not know must not widen what it takes.
func (c *Config) UpdateChannelValue() update.Channel {
	if update.ValidChannel(c.UpdateChannel) {
		return update.Channel(c.UpdateChannel)
	}
	return update.Stable
}

// markStoredPasswords records that a password already in memory came from this
// file, so that the page can name its source. A password read from a password
// file has its source set where it is read.
func (c *Config) markStoredPasswords() {
	for i := range c.Accounts {
		if c.Accounts[i].Password != "" && c.Accounts[i].PasswordSource == "" {
			c.Accounts[i].PasswordSource = SourceConfig
		}
	}
}

// LoadPasswords fills the entries the file names and reports what it could not
// do. An entry it does not name keeps what it had, a name no entry uses is
// reported, and an entry left without a password is not attempted.
func (c *Config) LoadPasswords() string {
	c.passwordNotice = c.loadPasswords()
	return c.passwordNotice
}

// maxPasswordFileBytes bounds the file the passwords are read from. A password is a
// short line, so a file far larger than a list of them is a wrong path or a device
// that never ends, and neither is read into memory.
const maxPasswordFileBytes = 64 << 10

func (c *Config) loadPasswords() string {
	path := strings.TrimSpace(c.PasswordFile)
	if path == "" {
		return ""
	}
	// Only a regular file is read: a fifo or a device is not a password file, and
	// opening one can block for ever while reading one may never end. This asks
	// before the open so that the open cannot be the call that never comes back;
	// the same question is asked again of the handle below, and it is that answer
	// the rest of this acts on.
	hint, err := os.Stat(path)
	if err != nil {
		return fmt.Sprintf("cannot read the password file %q: %v", path, err)
	}
	if !hint.Mode().IsRegular() {
		return fmt.Sprintf("the password file %q is not a regular file (%s), so it is not read", path, hint.Mode().Type())
	}
	// The file is opened once, and everything after this is asked of that handle:
	// the type, the owner, the mode bits, the size and the bytes read are all about
	// the file that was opened, not about a name that could lead somewhere else by
	// the time the next call reads it. A link is followed, since a link is how a
	// secret is pointed at without being copied; what it points at is what is held
	// to the rules.
	f, err := os.Open(path)
	if err != nil {
		return fmt.Sprintf("cannot read the password file %q: %v", path, err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return fmt.Sprintf("cannot read the password file %q: %v", path, err)
	}
	if !st.Mode().IsRegular() {
		return fmt.Sprintf("the password file %q is not a regular file (%s), so it is not read", path, st.Mode().Type())
	}
	if st.Size() > maxPasswordFileBytes {
		return fmt.Sprintf("the password file %q is %d bytes, which is larger than a list of passwords can be (%d bytes)",
			path, st.Size(), maxPasswordFileBytes)
	}
	// What the file lets other users do is decided from the same handle and put
	// right through it: the passwords in it are in clear text, and a file the
	// deployment left readable by everybody is one this program says so about
	// rather than one it reads in silence.
	notice, read := passwordFileAccess(path, st, f)
	if !read {
		return notice
	}
	data, err := io.ReadAll(io.LimitReader(f, maxPasswordFileBytes+1))
	if err != nil {
		return joinNotes(notice, fmt.Sprintf("cannot read the password file %q: %v", path, err))
	}
	if len(data) > maxPasswordFileBytes {
		return joinNotes(notice, fmt.Sprintf("the password file %q grew past %d bytes while it was being read", path, maxPasswordFileBytes))
	}
	return joinNotes(notice, c.fillPasswords(path, data))
}

// fillPasswords fills the entries the file names and reports what it could not do.
// An entry it does not name keeps what it had, a name no entry uses is reported,
// and an entry left without a password is not attempted.
func (c *Config) fillPasswords(path string, data []byte) string {
	shape := describePasswordFile(data)
	switch {
	case shape.lines == 0:
		return fmt.Sprintf("the password file %q holds no password", path)
	case !shape.named && shape.lines > 1:
		// Without a colon the file is one password, and one only: a second line
		// would otherwise be dropped without a word, and a password split over two
		// lines is not something to guess at.
		return fmt.Sprintf("the password file %q holds %d lines and none of them names an account; one password has to be the only line, and an account list needs account:password on every line",
			path, shape.lines)
	}
	list, single, err := parsePasswordFile(data)
	if err != nil {
		return fmt.Sprintf("the password file %q %v", path, err)
	}
	if single != "" {
		// One secret for the whole file belongs to the first entry, which is the
		// shape a service given a single credential writes.
		if len(c.Accounts) == 0 {
			return fmt.Sprintf("the password file %q holds one password, and no entry of the login list can take it", path)
		}
		c.Accounts[0].Password = single
		c.Accounts[0].PasswordSource = SourceFile
		return ""
	}

	byName := make(map[string]int, len(c.Accounts))
	for i := range c.Accounts {
		byName[c.Accounts[i].Username] = i
	}
	unknown := make([]string, 0, len(list))
	for _, e := range list {
		i, ok := byName[e.name]
		if !ok {
			unknown = append(unknown, e.name)
			continue
		}
		c.Accounts[i].Password = e.secret
		c.Accounts[i].PasswordSource = SourceFile
	}
	if len(unknown) == 0 {
		return ""
	}
	if len(list) == 1 {
		// One line before a colon names an account this list does not use, or it
		// is one password that contains a colon: a password written as a single
		// line looks the same either way. Nothing is loaded, and the line is not
		// repeated here, because what stands before the colon is part of a secret
		// often enough that it does not belong in a log or on the page.
		return fmt.Sprintf("the password file %q holds one line, and no entry of the login list is named before its colon; it is either a name this list does not use or one password containing a colon, and nothing was loaded from it", path)
	}
	names := make([]string, 0, len(unknown))
	for _, name := range unknown {
		names = append(names, strconv.Quote(name))
	}
	return fmt.Sprintf("the password file %q names %s, and no entry of the login list uses that account",
		path, strings.Join(names, ", "))
}

// Clone returns a configuration that shares nothing mutable with c. A settings
// request is decoded onto the clone, so an invalid request leaves the running
// configuration untouched; a plain struct copy would still share the arrays.
func (c *Config) Clone() *Config {
	out := *c
	out.Accounts = slices.Clone(c.Accounts)
	for i := range out.Accounts {
		out.Accounts[i].ISPs = slices.Clone(c.Accounts[i].ISPs)
	}
	out.ProbeURLs = slices.Clone(c.ProbeURLs)
	out.CampusCIDRs = slices.Clone(c.CampusCIDRs)
	out.runSecrets = slices.Clone(c.runSecrets)
	// The keys this build has no field for are carried to every copy, or a
	// settings save, which decodes the page's request onto a clone, would drop
	// them from the file. Read only after load, so the map is safe to share; the
	// copy is made anyway so that nothing has to depend on that.
	if c.unknownKeys != nil {
		out.unknownKeys = make(map[string]json.RawMessage, len(c.unknownKeys))
		for k, v := range c.unknownKeys {
			out.unknownKeys[k] = v
		}
	}
	return &out
}

// noteRepair records one value normalize had to change. Both the value it was and the
// value it became are named; neither is a secret, and a reader who is not told finds out
// by measuring.
func (c *Config) noteRepair(name string, was, now int) {
	c.repairs = append(c.repairs, fmt.Sprintf("%s=%d was replaced in memory with %d", name, was, now))
}

func (c *Config) normalize() {
	c.repairs = c.repairs[:0]
	c.migrate()
	if c.Accounts == nil {
		c.Accounts = []Account{}
	}
	// No ranges is the empty list and not a missing value. A fresh file used to hold
	// `null` while a save from the page held `[]`, and one fact in two spellings is a
	// difference the reader has to interpret. Every write goes through here, so this
	// is where the two are made the same: a load of a file that left the key out and a
	// save that dropped every row both end in `[]`.
	if c.CampusCIDRs == nil {
		c.CampusCIDRs = []string{}
	}
	for i := range c.Accounts {
		c.Accounts[i].normalize()
	}

	if c.CheckIntervalSeconds < 5 {
		c.noteRepair("checkIntervalSeconds", c.CheckIntervalSeconds, 5)
		c.CheckIntervalSeconds = 5
	}
	if c.HTTPTimeoutSeconds < 2 {
		c.noteRepair("httpTimeoutSeconds", c.HTTPTimeoutSeconds, 2)
		c.HTTPTimeoutSeconds = 2
	}
	// The upper bounds are the ones at their definitions above: a larger value
	// would wrap the time.Duration and fire the timer at once.
	if c.CheckIntervalSeconds > maxCheckIntervalSeconds {
		c.noteRepair("checkIntervalSeconds", c.CheckIntervalSeconds, maxCheckIntervalSeconds)
		c.CheckIntervalSeconds = maxCheckIntervalSeconds
	}
	if c.HTTPTimeoutSeconds > maxHTTPTimeoutSeconds {
		c.noteRepair("httpTimeoutSeconds", c.HTTPTimeoutSeconds, maxHTTPTimeoutSeconds)
		c.HTTPTimeoutSeconds = maxHTTPTimeoutSeconds
	}
	// The off-campus wait is held to the check interval's range for the same reason,
	// and to nothing about the interval itself: on a machine whose interval is longer
	// than the bound the loop already waits longer than this, which is the wait it
	// keeps.
	if c.OffCampusCheckSeconds < minOffCampusCheckSeconds {
		c.noteRepair("offCampusCheckSeconds", c.OffCampusCheckSeconds, minOffCampusCheckSeconds)
		c.OffCampusCheckSeconds = minOffCampusCheckSeconds
	}
	if c.OffCampusCheckSeconds > maxOffCampusCheckSeconds {
		c.noteRepair("offCampusCheckSeconds", c.OffCampusCheckSeconds, maxOffCampusCheckSeconds)
		c.OffCampusCheckSeconds = maxOffCampusCheckSeconds
	}
	// A negative count is not one this program can act on, and reading it as 0 would
	// turn it into "no limit at all", which is the opposite of what a number below
	// zero asks for: the shipped default is what is used instead. The settings page
	// refuses a negative one rather than writing it, so this is for a file edited by
	// hand.
	if c.PreferredMoveLimit < 0 {
		c.noteRepair("preferredMoveLimit", c.PreferredMoveLimit, defaultPreferredMoveLimit)
		c.PreferredMoveLimit = defaultPreferredMoveLimit
	}
	if strings.TrimSpace(c.PortalBaseURL) == "" {
		c.PortalBaseURL = defaultConfig().PortalBaseURL
	}
	if strings.TrimSpace(c.EportalURL) == "" {
		c.EportalURL = defaultConfig().EportalURL
	}
	if strings.TrimSpace(c.JsVersion) == "" {
		c.JsVersion = defaultConfig().JsVersion
	}
	// The prefix goes in front of every account before it is submitted, so an
	// empty one submits a bare account the portal reads as a different kind of
	// login. It is filled in like the other values a file may leave out.
	if strings.TrimSpace(c.AccountPrefix) == "" {
		c.AccountPrefix = defaultConfig().AccountPrefix
	}
	switch i18n.Lang(c.Language) {
	case i18n.LangZH, i18n.LangEN:
	default:
		c.Language = string(i18n.LangAuto)
	}
}

// migrate moves the single account an older file holds into the login list. The
// old fields are cleared either way, so a saved file carries the list alone.
func (c *Config) migrate() {
	legacy := strings.TrimSpace(c.Username) != ""
	if len(c.Accounts) == 0 && legacy {
		c.Accounts = []Account{{
			Username: c.Username,
			Password: c.Password,
			ISPs:     []string{c.AccountSuffix},
		}}
	}
	c.Username, c.Password, c.AccountSuffix = "", "", ""
}

// normalize trims an entry and gives it a service type: an entry that names none
// is the campus network itself, the portal dropdown's first choice.
func (a *Account) normalize() {
	a.Username = strings.TrimSpace(a.Username)
	a.ISPs = CompactSuffixes(a.ISPs)
	if len(a.ISPs) == 0 {
		a.ISPs = []string{""}
	}
}

// usable reports whether this entry has both an account and a password.
func (a Account) usable() bool {
	return strings.TrimSpace(a.Username) != "" && a.Password != ""
}

// Attempt is one sign-in attempt: an account and one of the service types it may
// be used with. Config.Attempts flattens the login list into them, in the order
// they are to be tried.
type Attempt struct {
	// Index is the position of the entry in Accounts, so the settings page and
	// the log can point at it.
	Index    int
	Username string
	Password string
	ISP      string
}

// Key identifies the attempt across a restart of the check loop, so the cooldown
// of a rejected entry outlives it.
func (a Attempt) Key() string { return a.Username + "\x00" + a.ISP }

// Entry names the attempt for the log and the interface.
func (a Attempt) Entry() string {
	return fmt.Sprintf("%s (%s)", a.Username, OperatorName(a.ISP))
}

// Attempts is every sign-in attempt the configuration asks for, in priority
// order: the entries that are not disabled and hold both an account and a
// password, each with every service type it may be used with.
func (c *Config) Attempts() []Attempt {
	var out []Attempt
	for i, a := range c.Accounts {
		if a.Disabled || !a.usable() {
			continue
		}
		for _, isp := range a.ISPs {
			out = append(out, Attempt{
				Index:    i,
				Username: a.Username,
				Password: a.Password,
				ISP:      isp,
			})
		}
	}
	return out
}

// Account is the value submitted as user_account for one service type.
func (c *Config) Account(username, isp string) string {
	return c.AccountPrefix + username + isp
}

// Match finds the entry an account string from the portal belongs to, and which
// of its service types that is. It returns -1 when the string names none of the
// configured entries, as happens with a session signed in by something else.
func (c *Config) Match(reported string) (int, string) {
	stripped := strings.TrimPrefix(strings.TrimSpace(reported), c.AccountPrefix)
	if stripped == "" {
		return -1, ""
	}
	for i, a := range c.Accounts {
		for _, isp := range a.ISPs {
			if strings.EqualFold(a.Username+isp, stripped) {
				return i, isp
			}
		}
		// An account with no suffix is a session signed in without one, and that
		// is the campus network itself: the portal echoes what a login was
		// submitted with, so a suffix it does not name was not sent. An entry
		// that lists it answers; otherwise its first service type is a guess.
		if strings.EqualFold(a.Username, stripped) {
			// A suffix of "" is the campus network itself and the loop above already
			// answered for an entry that lists it. This is reached only for an entry
			// that names other service types, and it has to stand on its own: a
			// configuration can be built in memory without going through normalize,
			// which is what fills an empty list with the campus network, so an entry
			// with no service types at all arrives here and must not be indexed.
			if slices.Contains(a.ISPs, "") {
				return i, ""
			}
			if len(a.ISPs) == 0 {
				return i, ""
			}
			return i, a.ISPs[0]
		}
	}
	return -1, ""
}

// AttemptFor returns the attempt that submits one entry of the login list with
// one of its service types. It reports false when there is no such attempt: the
// position names no entry, the entry is switched off or cannot be submitted, or
// the service type is not one the entry may be used with.
func (c *Config) AttemptFor(index int, isp string) (Attempt, bool) {
	if index < 0 || index >= len(c.Accounts) {
		return Attempt{}, false
	}
	entry := c.Accounts[index]
	if entry.Disabled || !entry.usable() || !slices.Contains(entry.ISPs, isp) {
		return Attempt{}, false
	}
	return Attempt{
		Index:    index,
		Username: entry.Username,
		Password: entry.Password,
		ISP:      isp,
	}, true
}

// PreferredFor returns the attempt the session the portal reports should be on:
// the first service type of the entry that account belongs to. It reports false
// when the account names no entry, the entry is switched off or cannot be
// submitted, or the session is already on the first service type.
func (c *Config) PreferredFor(reported string) (Attempt, bool) {
	index, isp := c.Match(reported)
	if index < 0 || len(c.Accounts[index].ISPs) == 0 {
		return Attempt{}, false
	}
	first := c.Accounts[index].ISPs[0]
	if first == isp {
		return Attempt{}, false
	}
	return c.AttemptFor(index, first)
}

// SwitchTo returns the attempt that moves the reported session onto a service
// type of the entry that account belongs to, as the settings page asks. It
// reports false when the account names no entry, the entry is switched off or
// cannot be submitted, the type is not listed, or the session is on it.
func (c *Config) SwitchTo(reported, isp string) (Attempt, bool) {
	index, used := c.Match(reported)
	if index < 0 || used == isp {
		return Attempt{}, false
	}
	return c.AttemptFor(index, isp)
}

// EntryLabel names one entry of the login list and one of its service types, for
// the log and the interface.
func (c *Config) EntryLabel(index int, isp string) string {
	if index < 0 || index >= len(c.Accounts) {
		return ""
	}
	return fmt.Sprintf("%s (%s)", c.Accounts[index].Username, OperatorName(isp))
}

// Configured reports whether there is anything to sign in with.
func (c *Config) Configured() bool { return len(c.Attempts()) > 0 }

// HasAccounts reports whether the login list names an account, whatever state
// its password is in. That is a different question from Configured: a
// configuration whose passwords are deliberately not stored has still been set
// up.
func (c *Config) HasAccounts() bool {
	for i := range c.Accounts {
		if strings.TrimSpace(c.Accounts[i].Username) != "" {
			return true
		}
	}
	return false
}

// CampusNetworks is the campus-network ranges this configuration names, in the
// order it names them. An entry that is not a CIDR is left out: Validate refuses
// one and checkLoaded reports one, so an entry that reaches the gate has been
// either accepted or told about. No ranges at all is the criterion without them,
// which is the portal being reachable on its own.
func (c *Config) CampusNetworks() []*net.IPNet {
	if len(c.CampusCIDRs) == 0 {
		return nil
	}
	out := make([]*net.IPNet, 0, len(c.CampusCIDRs))
	for _, raw := range c.CampusCIDRs {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		_, network, err := net.ParseCIDR(trimmed)
		if err != nil {
			continue
		}
		out = append(out, network)
	}
	return out
}

// configFileMode is the mode config.json is written with. The file holds the
// passwords in clear text when they are remembered, so it belongs to its owner
// alone: the program runs as that user, and campus accounts are not shared on a
// machine several people use.
const configFileMode = 0o600

// configDirMode is the mode of the directory holding config.json, applied only
// when it is created. That directory holds the passwords whenever they are
// remembered, so it belongs to its owner alone.
const configDirMode = 0o700

// Save writes config.json, omitting the passwords when they are not remembered.
// The file is replaced in one step: the new text is written into a file beside it
// and put in place with a rename, so a write that fails part way through leaves the
// configuration that was there alone instead of a truncated one.
// ErrNewerVersion reports that the file this configuration was read from was
// written by a version above currentSchemaVersion, so this build refuses to
// write over it. The caller that answers a person can say so in their own
// words; the text of the error is for a log or a terminal.
var ErrNewerVersion = errors.New("this configuration was written by a newer version of this program, so it is not written over")

// ErrLoadedWithRepairs reports that the configuration that came back was not the
// one the file holds: a value this build cannot use was replaced or dropped in
// memory before the program was given it. The file itself was not written, so
// what the reader has to correct is still the file on disk. Every repair is named
// in the text of the error that wraps it, one field and both of its values each,
// since that text is all a console or a log gets.
//
// It is not the same thing as ErrNewerVersion, which is about the write and comes
// from Save. A file from a newer version is repaired in memory all the same and is
// then never written over, so one error can carry both: the run goes on with what
// it could use, and the file stays the newer version's.
var ErrLoadedWithRepairs = errors.New("part of this configuration could not be used and was changed in memory only, the file on disk was not changed")

// restrictToOwner is RestrictToOwner as Save calls it, a variable so that a test can
// make the call fail: it never fails on this platform, and the branch behind it is the
// one that decides whether a secret is written to a file the machine's other accounts
// can read.
var restrictToOwner = RestrictToOwner

func (c *Config) Save() error {
	// A file written by a version above this one is never written over. This
	// build does not know what the keys it does not read mean, so the text it
	// would put in their place is its own idea of the file, and the reader's
	// settings, made in a version that did know them, would be gone with the
	// next save. The program runs with what it could read; only the write is
	// refused, and the refusal says which of the two ways out it is.
	if c.needsNewerBuild {
		return fmt.Errorf("%w (schemaVersion %d, this build writes %d): update this program before changing the settings, or remove the %q key from the file to say the file is this build's to write",
			ErrNewerVersion, c.SchemaVersion, currentSchemaVersion, "schemaVersion")
	}
	c.normalize()
	// What this save had to change, said out loud. The page sends back the numbers it
	// shows, and a value outside the range the program can use is answered with another
	// one; the command line refuses such a value before anything is written, so the save
	// is the path that has to speak.
	for _, note := range c.repairs {
		warnf("%s", note)
	}
	for _, warning := range c.CampusRangeWarnings() {
		warnf("%s", warning)
	}
	data, err := c.marshal()
	if err != nil {
		return err
	}
	// The directory is made here, not left to the caller: a home directory that
	// does not exist yet is the normal case on a router, where the package installs
	// the program and nothing else creates it.
	dir := filepath.Dir(c.path)
	if dir == "" {
		dir = "."
	}
	if err := os.MkdirAll(dir, configDirMode); err != nil {
		return err
	}
	if err := checkWritePath(dir, c.path); err != nil {
		return err
	}

	// The text goes into a file of its own first, with the mode it is meant to
	// keep, and the access list Windows needs is set on that empty file: nothing
	// secret is ever in a file whose list did not come out right.
	f, err := os.CreateTemp(dir, filepath.Base(c.path)+".tmp")
	if err != nil {
		return err
	}
	staged := f.Name()
	placed := false
	defer func() {
		if !placed {
			f.Close()
			os.Remove(staged)
		}
	}()
	// A file that is to hold a password is written only if it can be kept from
	// every account but its owner's, and a filesystem with no access lists (a
	// FAT stick, a network share) refuses the list entirely: rather than write a
	// password anyone may read, nothing is written and the caller is told. A file
	// with no password in it is written either way, since there is nothing there
	// to keep, and refusing it would leave a machine with such a filesystem
	// unable to save any setting at all.
	//
	// What is in the file is asked of the configuration and not of the bytes that
	// were just encoded: a search of the text for `"password":` only finds the key
	// this build spells that way, so a version that keeps a secret under a name
	// this build has no field for writes a file the search calls empty. See
	// fileHoldsSecret.
	holdsSecret := c.fileHoldsSecret()
	if err := restrictToOwner(staged); err != nil {
		if holdsSecret {
			return fmt.Errorf("the access list of the file that would hold the passwords could not be set, so nothing was written: %w", err)
		}
	}
	// CreateTemp makes the file 0600 already; this acts on the handle, so the mode
	// of the file that is put in place is this one whatever an umask would allow.
	if err := f.Chmod(configFileMode); err != nil {
		return err
	}
	if _, err := f.Write(append(data, '\n')); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(staged, c.path); err != nil {
		return err
	}
	placed = true
	syncDir(dir)
	return nil
}

// checkWritePath refuses to write where the file could be redirected somewhere else
// or replaced by another user. config.json holds the passwords in clear text, so the
// directory it goes in and the file itself have to be this user's own, with no
// symbolic link in the way: the write, the chmod and the access list all follow a
// link, so a link in either place is what the passwords are written into.
func checkWritePath(dir, path string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("the directory %q is a symbolic link, so a file written there would land wherever it points; name the directory itself", dir)
	}
	if !info.IsDir() {
		return fmt.Errorf("%q is not a directory", dir)
	}
	if err := checkDirOwner(dir); err != nil {
		return err
	}
	info, err = os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			// Nothing there yet: the file that is about to be made is this user's.
			return nil
		}
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%q is a symbolic link, and the passwords are not written through one: that would replace whatever it points at", path)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%q is not a regular file, so it is not where the configuration is written", path)
	}
	return nil
}

// syncDir asks the directory to make the rename that just happened durable. A
// failure here is not one the caller can act on: it means the configuration may
// come back as it was after a crash, not that what was saved is wrong.
func syncDir(dir string) {
	d, err := os.Open(dir)
	if err != nil {
		return
	}
	d.Sync()
	d.Close()
}

// joinNotes puts two lines together, leaving out the one that says nothing.
func joinNotes(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	return a + "; " + b
}

// unmarshalFrom reads one configuration file into c, onto the values already
// there, so a field the file leaves out keeps its default.
//
// Two passes: one for the top level keys as they are written, one for the
// fields this build knows. What the difference between them is, is a key this
// build has no field for, and it is kept for the write. The bytes of such a
// value are kept as they were: nothing here re-encodes a value it does not
// understand.
//
// The schema version comes out of the same pass. A file above
// currentSchemaVersion is marked so that Save refuses it; reading it is safe
// and is what this build goes on to run, since every field it does know is
// read the same way whatever the version says.
func (c *Config) unmarshalFrom(data []byte) error {
	// The keys of the file as they are written, before any of them is matched to
	// a field: what is left of them once the struct's own keys are known is what
	// this build does not understand.
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if err := json.Unmarshal(data, c); err != nil {
		return err
	}
	// The json package has already read the key into the field when it is there
	// and a whole number. What is left is the reading of a value this build does
	// not recognise: no version was ever published as one below the oldest this
	// build knows, so a zero, a negative and a missing key are all that version.
	if c.SchemaVersion < minSchemaVersion {
		c.SchemaVersion = minSchemaVersion
	}
	c.needsNewerBuild = c.SchemaVersion > currentSchemaVersion
	c.keepUnknownKeys(raw)
	c.noteUnknownAccountKeys(data)
	return nil
}

// persistKeys are the top level keys of the configuration file: every exported field of
// Config whose json tag names it (no "-", no empty tag, no ",inline" - Config embeds
// nothing). They come from the type and not from encoding a configuration, which leaves
// an empty field out and would make its key read as unknown; see
// TestAKeyOfAnEmptyFieldIsNotAnUnknownKey. Case insensitive, because reading is: a kept
// "Password" key would put the password back into a file rememberPassword keeps it out of
// (see the capitalised-key test). A field that reaches the file some other way needs a
// line here, which is what TestTheKeySetIsTheFieldsOfTheFile is for.
var persistKeys = keysOfType(reflect.TypeOf(Config{}))

// accountKeys are the keys of one entry of "accounts": the name each field of Account
// gives itself in its json tag. They are the same for every entry of every file this
// build reads, and they are what noteUnknownAccountKeys compares an entry's keys
// with.
var accountKeys = keysOfType(reflect.TypeOf(Account{}))

// keysOfType is the set of keys of a struct type: the name every exported field
// gives itself in its json tag, which is what encoding/json reads and writes. A
// field tagged "-" is not a key of the file, and neither is one with no tag or an
// unexported one, which json does not write at all. It takes a type so that the
// rule can be exercised against fields Config has none of; see
// TestTheKeySetLeavesOutWhatTheFileDoesNotHold.
func keysOfType(t reflect.Type) map[string]struct{} {
	keys := make(map[string]struct{}, t.NumField())
	for i := range t.NumField() {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name == "" || name == "-" {
			continue
		}
		keys[name] = struct{}{}
	}
	return keys
}

// knownKey reports whether name is a key of the file, whatever its case. The
// comparison folds the way the json package folds a key to match it against a
// field, which is strings.EqualFold, so the two cannot disagree about the keys the
// reading understood. strings.ToLower would not do on its own: it leaves the long s
// of "paſſword" alone, and the json package folds that one to an s.
func knownKey(name string) bool { return foldsToKey(persistKeys, name) }

// foldsToKey reports whether name is one of keys, whatever its case. It is the
// comparison knownKey makes against the keys of the file and noteUnknownAccountKeys
// makes against the keys of an entry, so both fold the one way json folds.
func foldsToKey(keys map[string]struct{}, name string) bool {
	for known := range keys {
		if strings.EqualFold(name, known) {
			return true
		}
	}
	return false
}

// keepUnknownKeys stores every key of raw that the configuration struct has no
// field for. The keys the struct has come from its type (persistKeys) and not from
// encoding this configuration, and a key that differs from one of them only in case
// is one of them: the reading already put its value in the field, so the file gets
// one key of that meaning, spelled the way the field spells it.
//
// When the file holds the two spellings they may hold different values. One key is
// written: the one the field spells, holding the value the reading kept, which for
// a key written twice is the last occurrence in the file. The other spelling is
// dropped rather than copied: the two are one key to this build, and a file holding
// two keys of one meaning with different values says two things at once, to this
// build and to any later one. See TestAKeyInAnotherCaseIsNotWrittenBesideItsField.
func (c *Config) keepUnknownKeys(raw map[string]json.RawMessage) {
	unknown := make(map[string]json.RawMessage)
	for name, value := range raw {
		if knownKey(name) {
			continue
		}
		unknown[name] = value
	}
	if len(unknown) == 0 {
		c.unknownKeys = nil
		return
	}
	c.unknownKeys = unknown
}

// noteUnknownAccountKeys records the keys inside the entries of "accounts" that this
// build has no field for. Only the top level of the file is kept across a save (see
// unknownKeys): an entry is written from Account, which has no place for such a key,
// so the next save drops it. Nothing is changed in memory to say so — the reading
// never had the key — and it is recorded only so that checkLoaded can name what is
// about to be lost, which is the one honest thing this build can do about it without
// a preserving container of its own for an entry.
//
// The entries are read as the reading read them: the whole file is decoded for the
// list, so a key written in another case is the field it folds to and the last
// occurrence of a key written twice is the one that counts, as they are everywhere
// else. The keys of an entry are compared case folded for the same reason: "Password"
// and "PASSWORD" are the password field, so they are not keys this build does not
// know, and reporting them would write the spelling of a secret's key into a log. See
// TestAPasswordUnderACapitalisedKeyIsNotWrittenWhenItIsNotRemembered.
func (c *Config) noteUnknownAccountKeys(data []byte) {
	c.accountUnknownKeys = nil
	var file struct {
		Accounts json.RawMessage `json:"accounts"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return
	}
	var entries []json.RawMessage
	if len(file.Accounts) == 0 || json.Unmarshal(file.Accounts, &entries) != nil {
		// No list, or a value the reading of the configuration refused as one: there
		// is no entry here to say anything about, and the load fails on its own.
		return
	}
	for i, entry := range entries {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(entry, &fields); err != nil {
			// An entry that is not an object was refused by the reading of the list.
			continue
		}
		username := ""
		if i < len(c.Accounts) {
			username = c.Accounts[i].Username
		}
		keys := make([]string, 0, len(fields))
		for key := range fields {
			if foldsToKey(accountKeys, key) {
				continue
			}
			keys = append(keys, key)
		}
		// Sorted, so that the report reads the same whichever order the map is walked
		// in: a message two runs word differently is a message no test can pin.
		slices.Sort(keys)
		for _, key := range keys {
			c.accountUnknownKeys = append(c.accountUnknownKeys, accountUnknownKey{entry: i, username: username, key: key})
		}
	}
}

// mergeUnknownKeys puts the keys this build has no field for into data, which is
// the configuration written as this build's struct. A key the struct writes is
// left alone whatever is in the map, so the two can never write the same key
// twice.
//
// The result is a decoded copy of the struct's text with those members added and
// then re-encoded, so what comes out is JSON whatever went in, and the object
// comes back with its keys in the order encoding/json writes any object. That
// re-encodes the value of every key kept here as well, and the write is the same
// encoder that writes the settings themselves: encoding/json escapes <, > and &
// wherever it writes them, so a value the file held as "a&b<c>" comes out as
// "a\u0026b\u003cc\u003e". The value that comes back is the value that went in,
// decoded-equal and not byte for byte; what such a key is kept for is the value a
// later version reads, which this does not change.
//
// That order is the order of the names, so a save that carries a key this build has no
// field for is written with its members sorted rather than in the order the file had
// them. Nothing may rely on it — a JSON object has no order — and keeping the file's
// own would mean decoding the members in the order they appear, which is a scanner
// written and maintained here for a reader that does not exist yet: the only one that
// could care is a later version of this program, and it reads the members by name, as
// this one does.
func mergeUnknownKeys(data []byte, unknown map[string]json.RawMessage) ([]byte, error) {
	if len(unknown) == 0 {
		// Nothing extra, so the file is what it always was, to the byte.
		return data, nil
	}
	// The members are decoded, never handed on: this is the write path, and the
	// keys are unexported so that no page, log or report can reach them.
	var merged map[string]json.RawMessage
	if err := json.Unmarshal(data, &merged); err != nil {
		// The unmerged text is never handed back: the keys are kept so that a save
		// does not drop what a later version put in the file, and writing the
		// struct's own text on a decoding failure is that drop with the save
		// reported as done and nothing said. A failed save says the one thing that
		// is true about it.
		return nil, fmt.Errorf("the keys this build has no field for could not be kept in the file that is being written: %w", err)
	}
	for name, value := range unknown {
		if _, ok := merged[name]; ok {
			continue
		}
		merged[name] = value
	}
	return json.MarshalIndent(merged, "", "  ")
}

// checkLoaded repairs a configuration that came off disk with something this program
// cannot use, and reports each repair by wrapping ErrLoadedWithRepairs: a file written by
// hand, by an installer or by an older version has no page to check it. An address that
// did not pass goes back to the shipped one; a probeUrls entry that did not pass is
// dropped - both are where the passwords go, so an unchecked value may not receive them,
// and an emptied probeUrls is the setting "nothing to probe". The file is never written
// from here. An unknown key inside an accounts entry is reported and not repaired (see
// noteUnknownAccountKeys), and a newer-version file carries ErrNewerVersion.
func (c *Config) checkLoaded() error {
	repaired := make([]string, 0, 4)
	if !ValidHTTPURL(c.PortalBaseURL) {
		repaired = append(repaired, fmt.Sprintf("portalBaseUrl=%q was replaced in memory with %q",
			c.PortalBaseURL, defaultConfig().PortalBaseURL))
		c.PortalBaseURL = defaultConfig().PortalBaseURL
	}
	if !ValidHTTPURL(c.EportalURL) {
		repaired = append(repaired, fmt.Sprintf("eportalUrl=%q was replaced in memory with %q",
			c.EportalURL, defaultConfig().EportalURL))
		c.EportalURL = defaultConfig().EportalURL
	}
	if len(c.ProbeURLs) > 0 {
		kept := make([]string, 0, len(c.ProbeURLs))
		for i, probe := range c.ProbeURLs {
			if strings.TrimSpace(probe) != "" && !ValidHTTPURL(probe) {
				repaired = append(repaired, fmt.Sprintf("probeUrls[%d]=%q was dropped in memory", i, probe))
				continue
			}
			kept = append(kept, probe)
		}
		c.ProbeURLs = kept
	}
	if !validAccountPrefix(c.AccountPrefix) {
		repaired = append(repaired, fmt.Sprintf("accountPrefix=%q was replaced in memory with %q",
			c.AccountPrefix, defaultConfig().AccountPrefix))
		c.AccountPrefix = defaultConfig().AccountPrefix
	}
	// Not a repair either: the value is kept exactly as it was written, because
	// dropping it here is a range that quietly stopped counting. What it is left out
	// of is the ranges in use - see CampusNetworks - and the line says which one, so
	// a file edited by hand is answered with what is wrong with it.
	for i, cidr := range c.CampusCIDRs {
		if strings.TrimSpace(cidr) == "" || ValidCIDR(cidr) {
			continue
		}
		repaired = append(repaired, fmt.Sprintf(
			"campusCIDRs[%d]=%q is not an address range written as CIDR, so it is not one of the ranges in use; the value is kept as it was written", i, cidr))
	}
	// Not a repair, and reported here because this is where a load says what is
	// wrong with the file: a key of an account entry this build has no field for.
	// There is nothing to put in its place and nothing in memory to change — the
	// reading never had the key — and what this build writes is the entry without
	// it. So the line says which field of which entry the next save drops, and no
	// value: a key this build cannot read is not one it can say anything about, and
	// the value under it may be a secret a later version keeps there.
	for _, lost := range c.accountUnknownKeys {
		repaired = append(repaired, fmt.Sprintf(
			"accounts[%d]%s holds %q, which this build has no field for and the next save drops; only the top level of the file is kept",
			lost.entry, accountLabel(lost.username), lost.key))
	}
	// The numbers normalize held to their range are reported here for the same reason the
	// addresses above are: a file that says one second is run at five, and a reader who is
	// not told finds out by measuring. See normalize and noteRepair.
	repaired = append(repaired, c.repairs...)
	// The campus ranges are a warning and not a repair: a configuration that keeps the
	// second half of the campus test from ever saying this machine is away is one the
	// program runs with. See CampusRangeWarnings for why it is not refused.
	for _, warning := range c.CampusRangeWarnings() {
		warnf("%s", warning)
	}
	if len(repaired) == 0 {
		return nil
	}
	done := strings.Join(repaired, "; ")
	if c.needsNewerBuild {
		// Not a verdict on the values: this build cannot tell a value a newer
		// version uses from one that is simply wrong, since it does not know
		// that version's rules. Saying the file is bad and putting its values
		// back would be this build overruling a version that knows more, and
		// the file is untouched either way, so what is reported is where the
		// values came from and what is being done with them meanwhile.
		return fmt.Errorf("%w, and %w: its schemaVersion is %d and this build reads %d, so this build cannot tell whether the values it cannot use are illegal or only newer; this run goes on with the values it could use and does not write the file: %s: update this program, or remove the %q key to say the file is this build's to write",
			ErrLoadedWithRepairs, ErrNewerVersion, c.SchemaVersion, currentSchemaVersion, done, "schemaVersion")
	}
	return fmt.Errorf("%w: the configuration holds values this program cannot use, or keys it cannot keep: %s",
		ErrLoadedWithRepairs, done)
}

// accountLabel is how an entry of "accounts" is named beside its position: the
// username the entry was read with. It is the entry's own name for itself and not a
// secret, and a reader told only a position would have to count the entries of the
// file to find the one the report is about.
func accountLabel(username string) string {
	if username == "" {
		return ""
	}
	return fmt.Sprintf(" (%q)", username)
}

// Protect checks that the file holding the passwords cannot be read by anyone
// but its owner and puts it right where it can, returning a line for the log or
// an empty string. Save covers the file it writes; this covers the one on disk.
func (c *Config) Protect() string { return protect(c.path) }

// marshal is the configuration as the file holds it, and it is the only place
// the keys this build has no field for are written. Save is its only caller, so
// those keys are in a file and nowhere else: what the settings page, the log
// and the reports are given is the struct, which the json package encodes from
// the exported fields alone, and the map is unexported.
func (c *Config) marshal() ([]byte, error) {
	type persistConfig Config
	v := persistConfig(*c)
	// The version of the file being written is this build's, whatever the file
	// it was read from said. The keys this build does not understand are not
	// written here: they are merged in after, and they are not fields of this
	// struct to begin with.
	v.SchemaVersion = currentSchemaVersion
	// The list is always copied: the source and the passwords are what the page is
	// told and never what the file holds. A password read from a password file is
	// dropped here as well, or the file would end up holding the secret it was
	// meant to keep out of it.
	v.Accounts = make([]Account, len(c.Accounts))
	copy(v.Accounts, c.Accounts)
	for i := range v.Accounts {
		// The source is a label the page is told and never a value of the file.
		v.Accounts[i].PasswordSource = ""
		if !c.passwordInFile(i) {
			v.Accounts[i].Password = ""
		}
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return mergeUnknownKeys(data, c.unknownKeys)
}

// passwordInFile reports whether the password of entry i is one marshal writes into
// the file. It is the one place that condition lives, so that what marshal writes and
// what Save works out about the file holding a secret cannot disagree.
func (c *Config) passwordInFile(i int) bool {
	if !c.RememberPassword || c.Accounts[i].PasswordSource == SourceFile {
		return false
	}
	// A password read from a file is not in config.json, and neither is one this run
	// was given and a page left in place: that secret was handed over for this run
	// alone, and a page saving an unrelated setting is not the operator asking for it
	// to be written down. The password itself is what says so, so a request that
	// sends one back cannot put it in the file.
	password := c.Accounts[i].Password
	return password != "" && !slices.Contains(c.runSecrets, password)
}

// fileHoldsSecret reports whether the text marshal is about to write could hold a
// secret, which is the question Save asks before it writes a file it cannot keep from
// the other accounts on the machine.
//
// The answer comes from the configuration and not from the encoded bytes: the bytes
// are only as complete a description as this build's own field names are, and a
// version that keeps a secret under a name this build has no field for writes a file
// a search for `"password":` finds nothing in. A key this build has no field for is
// therefore taken to be a secret, and that is the direction to be wrong in: the value
// cannot be read here to tell what it holds, the key is kept precisely because a
// later version put something there, and the two mistakes are not the same size. A
// settings file needlessly refused on a filesystem with no access lists is an
// inconvenience; a password written where every account on the machine can read it is
// not.
//
// The keys this build does know are read. A password that came from the file
// PasswordFile names is not in this file, so a configuration whose only secret came
// from there has nothing to keep. Save normalizes first, which moves the fields the
// versions before the list used into the list, so the list is all of what marshal can
// write.
func (c *Config) fileHoldsSecret() bool {
	if len(c.unknownKeys) > 0 {
		return true
	}
	for i := range c.Accounts {
		if c.passwordInFile(i) {
			return true
		}
	}
	return false
}

// PageBase is the configuration a settings request is decoded onto: a copy of the
// running one with every password that came from a password file taken out, every
// source cleared, and every secret this run was given recorded. The page sends no
// source back, so a password left in place could not be told from one the reader
// typed; the recorded secret is what keeps a save from writing down the one kind of
// password that was handed over for this run alone. The secret itself stays in memory,
// since the account it belongs to still has to sign in this run.
func (c *Config) PageBase() *Config {
	out := c.Clone()
	out.runSecrets = nil
	for i := range out.Accounts {
		switch out.Accounts[i].PasswordSource {
		case SourceFile:
			// Read from a file: the page is never handed it, and a save that does not
			// name that file again must not turn the secret into a stored one.
			out.Accounts[i].Password = ""
		case SourceRun:
			if out.Accounts[i].Password != "" {
				out.runSecrets = append(out.runSecrets, out.Accounts[i].Password)
			}
		}
		// Every label goes: a request is decoded onto this copy, and where a password
		// came from is not the request's to say. A secret this run was given is marked
		// again by KeepPasswordsFrom, which is what puts that one label back.
		out.Accounts[i].PasswordSource = ""
	}
	return out
}

// ReconcilePasswords works out where each password comes from once a request
// has been decoded onto PageBase: what it left empty is taken from stored, and
// the file it now names is read again. It returns a line for the log, or "".
func (c *Config) ReconcilePasswords(stored *Config) string {
	c.KeepPasswordsFrom(stored)
	c.markStoredPasswords()
	return c.LoadPasswords()
}

// KeepPasswordsFrom fills the empty passwords in from the configuration this one was
// built from. A password that came from a password file is not inherited: it is not
// in config.json, and carrying it over would write it there. One this run was given
// is inherited along with its label, so the account keeps working until the program
// stops, the page is still told where the password is, and a save of this
// configuration leaves the secret out of the file the same way.
func (c *Config) KeepPasswordsFrom(stored *Config) {
	if stored == nil {
		return
	}
	inherited := make([]bool, len(stored.Accounts))
	for j := range stored.Accounts {
		inherited[j] = stored.Accounts[j].PasswordSource == SourceFile
	}
	for i := range c.Accounts {
		if c.Accounts[i].Password != "" {
			continue
		}
		// The entry in the same place, when it is the same account: the case of a
		// list that nothing but an unrelated setting was done to.
		if i < len(stored.Accounts) && !inherited[i] && sameAccount(stored.Accounts[i], c.Accounts[i]) {
			inherited[i] = true
			c.inheritPassword(i, stored.Accounts[i])
			continue
		}
		// Otherwise the entry the account came from, wherever it has moved to.
		for j := range stored.Accounts {
			if inherited[j] || !sameAccount(stored.Accounts[j], c.Accounts[i]) {
				continue
			}
			inherited[j] = true
			c.inheritPassword(i, stored.Accounts[j])
			break
		}
	}
}

// inheritPassword takes the password of one stored entry into entry i, and the label
// that says where it came from with it: a secret this run was given is marked again,
// so what is written from this configuration leaves it out.
func (c *Config) inheritPassword(i int, from Account) {
	c.Accounts[i].Password = from.Password
	if from.PasswordSource == SourceRun {
		c.Accounts[i].PasswordSource = SourceRun
	}
}

// sameAccount reports whether two entries describe the same account. The name is
// what a password belongs to, since the list may be reordered; the comparison is
// on the trimmed name, as an entry is trimmed when it is stored.
func sameAccount(a, b Account) bool {
	left, right := strings.TrimSpace(a.Username), strings.TrimSpace(b.Username)
	return left != "" && left == right
}

// Operator is one ISP entry of the login page dropdown.
type Operator struct {
	Name   string
	Suffix string
}

// Operators mirrors the ISP_select options the portal login page serves.
var Operators = []Operator{
	{"Campus network", ""},
	{"China Mobile", "@zgyd"},
	{"China Unicom", "@cucc"},
	{"China Telecom", "@ctc"},
}

// OperatorName names the service type a suffix selects. A suffix the portal's
// dropdown does not list is shown as it is, since the entry is still usable.
func OperatorName(suffix string) string {
	for _, op := range Operators {
		if op.Suffix == suffix {
			return op.Name
		}
	}
	return "custom(" + suffix + ")"
}

// summaryListKeep is how many entries of a list the summary line names. The rest are
// counted: a configuration may hold thousands of ranges (a pasted block, a script), and
// the summary is one record in a log that rotates, so rendering them whole writes a line
// of tens of kilobytes that pushes everything else out of the ring.
const summaryListKeep = 4

// summaryList renders one list for the log line: the entries a reader can use, and how
// many were left out. An empty list is the empty string, which reads as "none" in the
// line rather than as a missing field.
func summaryList(list []string) string {
	if len(list) <= summaryListKeep {
		return strings.Join(list, " ")
	}
	return strings.Join(list[:summaryListKeep], " ") + fmt.Sprintf(" (+%d more)", len(list)-summaryListKeep)
}

// Summary describes the configured accounts and the settings that go with them,
// for the log. No password is included, so this is safe to print.
func (c *Config) Summary() string {
	entries := make([]string, 0, len(c.Accounts))
	for _, a := range c.Accounts {
		services := make([]string, 0, len(a.ISPs))
		for _, isp := range a.ISPs {
			services = append(services, OperatorName(isp))
		}
		state := "on"
		if a.Disabled {
			state = "off"
		}
		entries = append(entries, fmt.Sprintf("%s(%s,%s)", a.Username, strings.Join(services, ">"), state))
	}
	// Every setting the command line can write is here: a change nobody can read
	// back is a change nobody can check.
	line := fmt.Sprintf(
		"accounts=%q prefix=%q interval=%ds timeout=%ds autoLogin=%v checkInternet=%v verboseLog=%v logToFile=%v rememberPassword=%v switchToPreferredService=%v language=%q portal=%q eportal=%q passwordFile=%q probes=%q checkForUpdates=%v updateChannel=%q offCampusCheck=%ds preferredMoveLimit=%d campusCIDRs=%q",
		strings.Join(entries, " "), c.AccountPrefix,
		c.CheckIntervalSeconds, c.HTTPTimeoutSeconds, c.AutoLogin, c.CheckInternet,
		c.VerboseLog, c.LogToFile, c.RememberPassword, c.SwitchToPreferredService,
		c.Language, c.PortalBaseURL, c.EportalURL, c.PasswordFile,
		summaryList(c.ProbeURLs), c.CheckForUpdates, c.UpdateChannel,
		c.OffCampusCheckSeconds, c.PreferredMoveLimit, summaryList(c.CampusCIDRs))
	// Where the passwords go is part of what describes this configuration, so a line
	// that describes it says when that address is not the one this build was made
	// for.
	if notice := c.PortalNotice(); notice != "" {
		return line + " " + notice
	}
	return line
}

// PortalNotice says that the portal address is not the one this build ships with,
// which is where the passwords are submitted. It is a warning and not a refusal: a
// deployment on another campus is a real one, and the address is the operator's to
// set. Every line that describes the configuration carries it, so a change of
// address is recorded in the log the next start writes and in the line a save from
// the page writes, without one host being hard coded as the only one allowed.
func (c *Config) PortalNotice() string {
	same := defaultConfig()
	changed := make([]string, 0, 2)
	if host := urlHost(c.PortalBaseURL); host != urlHost(same.PortalBaseURL) {
		changed = append(changed, fmt.Sprintf("portalBaseUrl (host %q)", host))
	}
	if host := urlHost(c.EportalURL); host != urlHost(same.EportalURL) {
		changed = append(changed, fmt.Sprintf("eportalUrl (host %q)", host))
	}
	if len(changed) == 0 {
		return ""
	}
	return fmt.Sprintf("note: the portal address is not the one this build ships with: %s; the passwords are submitted there",
		strings.Join(changed, " and "))
}

// urlHost is the host of an address, or "" when it cannot be read as one.
func urlHost(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return u.Host
}

// Validate returns a field path to message key map, where the keys are looked up
// in the shared string table by the settings page. The paths address the login
// list by position, so the page can put every message next to the input it is
// about.
func (c *Config) Validate() map[string]string {
	errs := map[string]string{}
	if len(c.Accounts) == 0 {
		errs["accounts"] = "err.accountsRequired"
	}
	for i, a := range c.Accounts {
		// An entry that is disabled is not used, so it is not asked to be
		// complete: taking a half written one out of the running has to be
		// possible without deleting it.
		if a.Disabled {
			continue
		}
		at := "accounts." + strconv.Itoa(i)
		if strings.TrimSpace(a.Username) == "" {
			errs[at+".username"] = "err.accountRequired"
		}
		if a.Password == "" {
			// With a password file named, the entry may be missing from it rather
			// than missing a password, and renaming an account is the way that
			// happens. Saying so points at the file instead of at a field the page
			// has closed.
			if c.PasswordFile != "" {
				errs[at+".password"] = "err.passwordNotInFile"
			} else {
				errs[at+".password"] = "err.passwordRequired"
			}
		}
	}
	// Both ends of each range are asked here, and asked of the value the reader
	// typed rather than of what normalize makes of it: normalize repairs a value this
	// program cannot use, so a save that let it repair one would answer with a
	// success and write a number nobody asked for. The bounds are the constants
	// above, which are the ones normalize holds a file to.
	switch {
	case c.CheckIntervalSeconds < 5:
		errs["checkIntervalSeconds"] = "err.intervalTooSmall"
	case c.CheckIntervalSeconds > maxCheckIntervalSeconds:
		errs["checkIntervalSeconds"] = "err.intervalTooLarge"
	}
	switch {
	case c.HTTPTimeoutSeconds < 2:
		errs["httpTimeoutSeconds"] = "err.timeoutTooSmall"
	case c.HTTPTimeoutSeconds > maxHTTPTimeoutSeconds:
		errs["httpTimeoutSeconds"] = "err.timeoutTooLarge"
	}
	switch {
	case c.OffCampusCheckSeconds < minOffCampusCheckSeconds:
		errs["offCampusCheckSeconds"] = "err.offCampusTooSmall"
	case c.OffCampusCheckSeconds > maxOffCampusCheckSeconds:
		errs["offCampusCheckSeconds"] = "err.offCampusTooLarge"
	}
	// 0 is a value of its own - no limit - so only a count below it is refused.
	if c.PreferredMoveLimit < 0 {
		errs["preferredMoveLimit"] = "err.preferredMoveLimitInvalid"
	}
	if !ValidHTTPURL(c.PortalBaseURL) {
		errs["portalBaseUrl"] = "err.urlInvalid"
	}
	if !ValidHTTPURL(c.EportalURL) {
		errs["eportalUrl"] = "err.urlInvalid"
	}
	// The prefix is submitted as part of every account, so one that is empty or
	// that carries a character which changes the account string is refused rather
	// than turned into a sign-in that fails with nothing to show for it. The string
	// table has no key of its own for the prefix, so the generic one is used.
	if !validAccountPrefix(c.AccountPrefix) {
		errs["accountPrefix"] = "err.badRequest"
	}
	for i, probe := range c.ProbeURLs {
		if strings.TrimSpace(probe) == "" {
			continue
		}
		if !ValidHTTPURL(probe) {
			errs["probeUrls."+strconv.Itoa(i)] = "err.probeInvalid"
		}
	}
	// A range this program cannot read is refused rather than dropped: an empty row
	// of the settings page is not a range and is dropped before saving, but a value
	// that was written and is not a CIDR is one the reader has to see.
	for i, cidr := range c.CampusCIDRs {
		if strings.TrimSpace(cidr) == "" {
			continue
		}
		if !ValidCIDR(cidr) {
			errs["campusCIDRs."+strconv.Itoa(i)] = "err.cidrInvalid"
		}
	}
	return errs
}

// ValidHTTPURL reports whether raw is an absolute http or https address this program
// may submit an account to. A fragment is refused: a query is added to the address,
// and everything after a '#' is a fragment, so a '#' in the address silently drops
// every parameter that follows it. Whitespace and control characters are refused as
// well, since an address that carries one is not the address that was meant and
// cannot be read back as it stands.
func ValidHTTPURL(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	if strings.ContainsFunc(trimmed, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return false
	}
	if strings.ContainsRune(trimmed, '#') {
		return false
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	return u.Host != ""
}

// ValidCIDR reports whether raw is an address range written as CIDR, such as
// 10.9.0.0/16 or fd00::/8: the form net.ParseCIDR reads, which is what the
// campus-network criterion compares an address against. The address part is not
// required to be the first address of the range, since a reader writing the router
// address with the mask means the range it is in, and that is what ParseCIDR
// answers.
func ValidCIDR(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	_, _, err := net.ParseCIDR(trimmed)
	return err == nil
}

// validAccountPrefix reports whether the prefix that is put in front of an account
// before it is submitted is one this program can send as it stands. The account goes
// into the request as one value, so a space, a control character or a character that
// changes the shape of the address is refused here rather than becoming a sign-in
// that fails for a reason nobody can see.
func validAccountPrefix(prefix string) bool {
	if prefix == "" || strings.TrimSpace(prefix) != prefix {
		return false
	}
	for _, r := range prefix {
		if r < 0x20 || r == 0x7f {
			return false
		}
		if strings.ContainsRune(" #?&=/%", r) {
			return false
		}
	}
	return true
}

// CompactSuffixes drops blank repeat entries and trims the rest before saving,
// keeping the order the service types are tried in.
func CompactSuffixes(list []string) []string {
	out := make([]string, 0, len(list))
	seen := map[string]bool{}
	for _, suffix := range list {
		s := strings.TrimSpace(suffix)
		if seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// CompactProbes drops blank entries and trims the rest before saving.
func CompactProbes(list []string) []string {
	out := make([]string, 0, len(list))
	for _, probe := range list {
		if v := strings.TrimSpace(probe); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// CompactCIDRs trims the ranges before saving and drops the empty rows. A value
// that is not a CIDR is kept: Validate refuses it, and dropping it here would be
// the silent loss the refusal exists to avoid.
func CompactCIDRs(list []string) []string {
	out := make([]string, 0, len(list))
	for _, cidr := range list {
		if v := strings.TrimSpace(cidr); v != "" {
			out = append(out, v)
		}
	}
	return out
}
