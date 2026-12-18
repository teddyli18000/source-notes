package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"sdautologin/internal/update"
)

func TestLoadConfigCreatesAFileWithDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Path() != path {
		t.Errorf("Path() = %q, want %q", cfg.Path(), path)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("the default config was not written: %v", err)
	}
	if cfg.PortalBaseURL != "http://10.9.1.3/" || cfg.EportalURL != "http://10.9.1.3:801/eportal/" {
		t.Errorf("unexpected endpoints: %q %q", cfg.PortalBaseURL, cfg.EportalURL)
	}
	if cfg.CheckIntervalSeconds != 15 || cfg.HTTPTimeoutSeconds != 6 {
		t.Errorf("unexpected timeouts: interval=%d timeout=%d", cfg.CheckIntervalSeconds, cfg.HTTPTimeoutSeconds)
	}
	if !cfg.AutoLogin || !cfg.CheckInternet || !cfg.VerboseLog || !cfg.RememberPassword || !cfg.LogToFile {
		t.Errorf("every boolean default is meant to be on: %+v", cfg)
	}
	if !cfg.SwitchToPreferredService {
		t.Error("SwitchToPreferredService is off by default, so the order of an entry's service types would not be followed for a session that is already up")
	}
	if len(cfg.ProbeURLs) != 3 {
		t.Errorf("ProbeURLs = %v, want the three default probes", cfg.ProbeURLs)
	}
	if cfg.Language != "auto" {
		t.Errorf("Language = %q, want auto", cfg.Language)
	}
}

func TestLoadConfigReadsAFileWithABOM(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	body := append([]byte{0xEF, 0xBB, 0xBF}, []byte(`{"username":"s1234567","password":"p@ss"}`)...)
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("a UTF-8 BOM must not stop the parse: %v", err)
	}
	if len(cfg.Accounts) != 1 || cfg.Accounts[0].Username != "s1234567" || cfg.Accounts[0].Password != "p@ss" {
		t.Errorf("the account in the file was not read: %+v", cfg.Accounts)
	}
	// Fields the file leaves out keep their default, so an older file survives
	// a new release.
	if cfg.CheckIntervalSeconds != 15 {
		t.Errorf("CheckIntervalSeconds = %d, want the default 15", cfg.CheckIntervalSeconds)
	}
}

func TestLoadConfigMovesTheOneAccountOfAnOlderFileIntoTheList(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	old := `{"username":"s1234567","password":"p@ss","accountSuffix":"@zgyd"}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Accounts) != 1 {
		t.Fatalf("Accounts = %+v, want the one account of the old file", cfg.Accounts)
	}
	entry := cfg.Accounts[0]
	if entry.Username != "s1234567" || entry.Password != "p@ss" {
		t.Errorf("the account was not carried over: %+v", entry)
	}
	// The suffix of the old file was the one service type of that account.
	if len(entry.ISPs) != 1 || entry.ISPs[0] != "@zgyd" {
		t.Errorf("ISPs = %v, want the suffix of the old file", entry.ISPs)
	}

	// Saving it again writes the list and drops the old fields, so a file is
	// never half in one shape and half in the other.
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var stored map[string]any
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatalf("the file must stay valid JSON: %v", err)
	}
	for _, gone := range []string{"username", "password", "accountSuffix"} {
		if _, ok := stored[gone]; ok {
			t.Errorf("the top level field %q of the old shape is still written: %s", gone, data)
		}
	}
	if _, ok := stored["accounts"]; !ok {
		t.Errorf("the login list was not written: %s", data)
	}
}

// TestAnOlderFileSignsInAsItDidBefore pins the upgrade path: a file written by
// a version that kept one account has to yield the same user_account and the
// same verdict on whether it can sign in. An upgrade that changed either would
// leave a working installation signing in as the wrong account, or as none.
func TestAnOlderFileSignsInAsItDidBefore(t *testing.T) {
	cases := []struct {
		name string
		file string
		// submitted is the user_account the older version sent:
		// AccountPrefix + username + accountSuffix.
		submitted  string
		password   string
		configured bool
	}{
		{
			"with a service type",
			`{"username":"s1234567","password":"p@ss","accountSuffix":"@zgyd"}`,
			",0,s1234567@zgyd", "p@ss", true,
		},
		{
			"on the campus network itself",
			`{"username":"s1234567","password":"p@ss","accountSuffix":""}`,
			",0,s1234567", "p@ss", true,
		},
		{
			"from a file that never had the suffix field",
			`{"username":"s1234567","password":"p@ss"}`,
			",0,s1234567", "p@ss", true,
		},
		{
			"with a password that was not remembered",
			`{"username":"s1234567","password":"","rememberPassword":false,"accountSuffix":"@cucc"}`,
			"", "", false,
		},
		{
			"with an account that was never filled in",
			`{"username":"","password":"","accountSuffix":""}`,
			"", "", false,
		},
	}

	for _, c := range cases {
		path := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(path, []byte(c.file), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadConfig(path)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}

		if got := cfg.Configured(); got != c.configured {
			t.Errorf("%s: Configured() = %v, want %v", c.name, got, c.configured)
		}
		attempts := cfg.Attempts()
		if !c.configured {
			if len(attempts) != 0 {
				t.Errorf("%s: Attempts() = %+v, want none", c.name, attempts)
			}
			continue
		}
		if len(attempts) != 1 {
			t.Fatalf("%s: Attempts() = %+v, want the one entry of the old file", c.name, attempts)
		}
		a := attempts[0]
		if got := cfg.Account(a.Username, a.ISP); got != c.submitted {
			t.Errorf("%s: user_account = %q, want %q, the value the old version submitted",
				c.name, got, c.submitted)
		}
		if a.Index != 0 {
			t.Errorf("%s: Index = %d, want the first entry", c.name, a.Index)
		}
		if a.Password != c.password {
			t.Errorf("%s: Password = %q, want %q", c.name, a.Password, c.password)
		}
	}
}

// TestReadingAnOlderFileLeavesItAlone keeps an upgrade reversible: the list is
// only written when something is saved, so a file a newer version has read can
// still be read by the version that wrote it.
func TestReadingAnOlderFileLeavesItAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	older := `{"username":"s1234567","password":"p@ss","accountSuffix":"@zgyd"}`
	if err := os.WriteFile(path, []byte(older), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(stored) != older {
		t.Errorf("reading rewrote the file:\n got %s\nwant %s", stored, older)
	}

	// Saving is what rewrites it, so the file ends up in one shape.
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	stored, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(stored) == older {
		t.Error("saving left the file in the old shape")
	}
}

func TestLoadConfigRejectsBrokenJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(path); err == nil {
		t.Error("LoadConfig accepted a file that is not JSON")
	}
}

func TestNormalizeClampsOutOfRangeValues(t *testing.T) {
	cfg := &Config{CheckIntervalSeconds: 1, HTTPTimeoutSeconds: 0, Language: "de"}

	cfg.normalize()

	if cfg.CheckIntervalSeconds != 5 {
		t.Errorf("CheckIntervalSeconds = %d, want the minimum 5", cfg.CheckIntervalSeconds)
	}
	if cfg.HTTPTimeoutSeconds != 2 {
		t.Errorf("HTTPTimeoutSeconds = %d, want the minimum 2", cfg.HTTPTimeoutSeconds)
	}
	if cfg.Language != "auto" {
		t.Errorf("Language = %q, want an unknown language to fall back to auto", cfg.Language)
	}
	if cfg.PortalBaseURL == "" || cfg.EportalURL == "" || cfg.JsVersion == "" {
		t.Errorf("empty addresses must fall back to the defaults: %+v", cfg)
	}
	if cfg.Accounts == nil {
		t.Error("Accounts must be an empty list so the page can render it")
	}
}

// TestNormalizeClampsValuesThatWouldWrapTheDuration covers the other end of the
// range: the upper bounds, whose reason is given at their definitions.
func TestNormalizeClampsValuesThatWouldWrapTheDuration(t *testing.T) {
	// A value far past the bound that still fits in an int on every platform
	// the program is built for, so the clamp is what has to hold here.
	const tooLarge = 1 << 30
	cfg := &Config{CheckIntervalSeconds: tooLarge, HTTPTimeoutSeconds: tooLarge}

	cfg.normalize()

	if cfg.CheckIntervalSeconds != maxCheckIntervalSeconds {
		t.Errorf("CheckIntervalSeconds = %d, want it held to %d", cfg.CheckIntervalSeconds, maxCheckIntervalSeconds)
	}
	if cfg.HTTPTimeoutSeconds != maxHTTPTimeoutSeconds {
		t.Errorf("HTTPTimeoutSeconds = %d, want it held to %d", cfg.HTTPTimeoutSeconds, maxHTTPTimeoutSeconds)
	}
}

func TestNormalizeGivesAnEntryAServiceType(t *testing.T) {
	// An entry that names no service is the campus network itself, the portal
	// dropdown's first choice.
	cfg := &Config{Accounts: []Account{{Username: " s1234567 ", ISPs: nil}}}
	cfg.normalize()

	entry := cfg.Accounts[0]
	if entry.Username != "s1234567" {
		t.Errorf("Username = %q, want the trimmed account", entry.Username)
	}
	if len(entry.ISPs) != 1 || entry.ISPs[0] != "" {
		t.Errorf("ISPs = %v, want one empty suffix for the campus network", entry.ISPs)
	}
}

func TestValidateReportsEveryProblem(t *testing.T) {
	errs := (&Config{}).Validate()

	for _, field := range []string{
		"accounts", "checkIntervalSeconds",
		"httpTimeoutSeconds", "portalBaseUrl", "eportalUrl",
	} {
		if errs[field] == "" {
			t.Errorf("Validate() did not report %s, got %v", field, errs)
		}
	}
}

func TestValidateAddressesTheEntryItComplainsAbout(t *testing.T) {
	// The keys carry the position of the entry, so the settings page can put the
	// message next to the input it is about.
	cfg := defaultConfig()
	cfg.Accounts = []Account{
		{Username: "s1234567", Password: "p@ss", ISPs: []string{""}},
		{Username: "  ", Password: "", ISPs: []string{""}},
	}

	errs := cfg.Validate()

	if errs["accounts.0.username"] != "" || errs["accounts.0.password"] != "" {
		t.Errorf("the first entry is complete but was reported: %v", errs)
	}
	if errs["accounts.1.username"] == "" {
		t.Errorf("the blank account of the second entry was not reported: %v", errs)
	}
	if errs["accounts.1.password"] == "" {
		t.Errorf("the missing password of the second entry was not reported: %v", errs)
	}
}

func TestValidateLeavesADisabledEntryAlone(t *testing.T) {
	// Taking a half written entry out of the running has to be possible without
	// deleting it, so an entry that is disabled is not asked to be complete.
	cfg := defaultConfig()
	cfg.Accounts = []Account{{Username: "", Password: "", Disabled: true, ISPs: []string{""}}}

	if errs := cfg.Validate(); len(errs) != 0 {
		t.Errorf("Validate() = %v, want no errors for a disabled entry", errs)
	}
}

func TestValidateAcceptsTheDefaults(t *testing.T) {
	cfg := defaultConfig()
	cfg.Accounts = []Account{{Username: "s1234567", Password: "p@ss", ISPs: []string{""}}}

	if errs := cfg.Validate(); len(errs) != 0 {
		t.Errorf("Validate() = %v, want no errors", errs)
	}
}

func TestValidateSkipsBlankProbesAndReportsTheBadOnes(t *testing.T) {
	cfg := defaultConfig()
	cfg.Accounts = []Account{{Username: "s1234567", Password: "p@ss", ISPs: []string{""}}}
	// A blank entry is an empty row in the settings page, and it is dropped
	// before saving.
	cfg.ProbeURLs = []string{"http://ok.example/", "http://", "", "@@@"}

	errs := cfg.Validate()

	if _, ok := errs["probeUrls.0"]; ok {
		t.Errorf("the first probe is valid: %v", errs)
	}
	for _, field := range []string{"probeUrls.1", "probeUrls.3"} {
		if errs[field] == "" {
			t.Errorf("Validate() did not report %s, got %v", field, errs)
		}
	}
	if _, ok := errs["probeUrls.2"]; ok {
		t.Errorf("a blank probe is skipped, not reported: %v", errs)
	}
}

func TestValidHTTPURL(t *testing.T) {
	valid := []string{
		"http://10.9.1.3/",
		"https://example.com/path?q=1",
		"  http://padded.example  ",
	}
	for _, raw := range valid {
		if !ValidHTTPURL(raw) {
			t.Errorf("ValidHTTPURL(%q) = false, want true", raw)
		}
	}

	invalid := []string{
		"",
		"   ",
		"/relative/path",
		"example.com",
		"http://",
		"ftp://example.com/",
	}
	for _, raw := range invalid {
		if ValidHTTPURL(raw) {
			t.Errorf("ValidHTTPURL(%q) = true, want false", raw)
		}
	}
}

func TestCompactProbesTrimsAndDropsBlanks(t *testing.T) {
	got := CompactProbes([]string{"  http://a/  ", "", "   ", "http://b/"})
	want := []string{"http://a/", "http://b/"}

	if len(got) != len(want) {
		t.Fatalf("CompactProbes = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("CompactProbes[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	if len(CompactProbes(nil)) != 0 {
		t.Error("CompactProbes(nil) should be empty")
	}
}

func TestCompactSuffixesKeepsTheOrderAndDropsTheRepeats(t *testing.T) {
	got := CompactSuffixes([]string{" @zgyd ", "", "@cucc", "@zgyd", ""})
	want := []string{"@zgyd", "", "@cucc"}

	if len(got) != len(want) {
		t.Fatalf("CompactSuffixes = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("CompactSuffixes[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestAccountAndOperatorName(t *testing.T) {
	cfg := &Config{AccountPrefix: ",0,"}

	if got := cfg.Account("s1234567", "@zgyd"); got != ",0,s1234567@zgyd" {
		t.Errorf("Account() = %q", got)
	}
	if got := OperatorName("@zgyd"); got != "China Mobile" {
		t.Errorf("OperatorName() = %q, want the operator the suffix belongs to", got)
	}
	if got := OperatorName("@unknown"); got != "custom(@unknown)" {
		t.Errorf("OperatorName() = %q, want a custom suffix to be shown as is", got)
	}
}

func TestAttemptsAreFlattenedInPriorityOrder(t *testing.T) {
	cfg := &Config{Accounts: []Account{
		{Username: "first", Password: "p", ISPs: []string{"@zgyd", "@cucc"}},
		{Username: "second", Password: "p", ISPs: []string{""}},
		// An entry that is disabled takes no part, and neither does one that
		// cannot sign in.
		{Username: "disabled", Password: "p", Disabled: true, ISPs: []string{""}},
		{Username: "nopassword", ISPs: []string{""}},
	}}

	got := cfg.Attempts()
	want := []struct {
		index int
		isp   string
	}{
		{0, "@zgyd"}, {0, "@cucc"}, {1, ""},
	}
	if len(got) != len(want) {
		t.Fatalf("Attempts() = %+v, want %d of them", got, len(want))
	}
	for i, w := range want {
		if got[i].Index != w.index || got[i].ISP != w.isp {
			t.Errorf("Attempts()[%d] = entry %d %q, want entry %d %q",
				i, got[i].Index, got[i].ISP, w.index, w.isp)
		}
	}
	if got[0].Key() == got[1].Key() {
		t.Error("two service types of one account must not share a key")
	}
	if got[0].Entry() != "first (China Mobile)" {
		t.Errorf("Entry() = %q", got[0].Entry())
	}
}

func TestMatchFindsTheEntryAnOnlineAccountBelongsTo(t *testing.T) {
	cfg := &Config{AccountPrefix: ",0,", Accounts: []Account{
		{Username: "first", Password: "p", ISPs: []string{"@zgyd", "@cucc"}},
		{Username: "second", Password: "p", ISPs: []string{""}},
	}}

	cases := []struct {
		reported string
		index    int
		isp      string
	}{
		{",0,first@zgyd", 0, "@zgyd"},
		{",0,first@cucc", 0, "@cucc"},
		{",0,second", 1, ""},
		{"first@zgyd", 0, "@zgyd"},
		{",0,stranger@zgyd", -1, ""},
		{"", -1, ""},
	}
	for _, c := range cases {
		index, isp := cfg.Match(c.reported)
		if index != c.index || isp != c.isp {
			t.Errorf("Match(%q) = %d %q, want %d %q", c.reported, index, isp, c.index, c.isp)
		}
	}
}

// TestMatchIsNotFooledByAnEntryWithoutAService covers the entry the command line
// can leave behind, one that names an account and no service type. It cannot be
// submitted, but the portal still reports the account as the one signed in, and
// matching it must not read a service type that is not there.
func TestMatchIsNotFooledByAnEntryWithoutAService(t *testing.T) {
	cfg := &Config{AccountPrefix: ",0,", Accounts: []Account{
		{Username: "23D001", Password: "p"},
	}}

	index, isp := cfg.Match("23D001")
	if index != 0 || isp != "" {
		t.Errorf("Match = %d %q, want the entry and no service type", index, isp)
	}
	if index, isp := cfg.Match(",0,23D001@zgyd"); index != -1 || isp != "" {
		t.Errorf("Match of a suffixed account = %d %q, want no match", index, isp)
	}
}

// TestMatchReadsABareAccountAsTheServiceTypeWithoutASuffix covers what the portal
// echoes: the account a login was submitted with, written back as it was sent. A
// bare account is the campus network itself, so reading it as the entry's first
// service type would label the session with the wrong operator.
func TestMatchReadsABareAccountAsTheServiceTypeWithoutASuffix(t *testing.T) {
	cfg := &Config{AccountPrefix: ",0,", Accounts: []Account{
		{Username: "23D001", Password: "p", ISPs: []string{"@zgyd", ""}},
	}}

	if index, isp := cfg.Match("23D001"); index != 0 || isp != "" {
		t.Errorf("Match of a bare account = %d %q, want the entry and the campus network", index, isp)
	}
	if index, isp := cfg.Match(",0,23D001@zgyd"); index != 0 || isp != "@zgyd" {
		t.Errorf("Match of a suffixed account = %d %q, want that service type", index, isp)
	}
}

// TestPreferredForNamesWhatASessionShouldBeMovedOnto covers what the order of an
// entry's service types means for a session that is already up: the first one of
// that entry. Nothing is named when there is nothing to move onto, so a working
// session is not signed in again for no reason.
func TestPreferredForNamesWhatASessionShouldBeMovedOnto(t *testing.T) {
	campus := func() Account {
		return Account{Username: "23D001", Password: "p", ISPs: []string{"", "@zgyd"}}
	}
	mobile := func() Account {
		return Account{Username: "23D001", Password: "p", ISPs: []string{"@zgyd", ""}}
	}

	cases := []struct {
		name     string
		entry    Account
		reported string
		want     string
		moved    bool
	}{
		{"a session on the campus network, China Mobile first", mobile(), "23D001", "@zgyd", true},
		{"a session on China Mobile, the campus network first", campus(), "23D001@zgyd", "", true},
		{"a session already on the first one", mobile(), "23D001@zgyd", "", false},
		{"an entry with one service type, so nothing to move onto", Account{
			Username: "23D001", Password: "p", ISPs: []string{"@zgyd"},
		}, "23D001", "", false},
		{"an entry with no password", Account{
			Username: "23D001", ISPs: []string{"@zgyd", ""},
		}, "23D001", "", false},
		{"an entry that is switched off", Account{
			Username: "23D001", Password: "p", Disabled: true, ISPs: []string{"@zgyd", ""},
		}, "23D001", "", false},
		{"an account the list does not name", mobile(), "stranger", "", false},
		{"no account reported at all", mobile(), "", "", false},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := &Config{AccountPrefix: ",0,", Accounts: []Account{c.entry}}

			got, ok := cfg.PreferredFor(c.reported)
			if ok != c.moved {
				t.Fatalf("PreferredFor(%q) moved = %v, want %v", c.reported, ok, c.moved)
			}
			if !c.moved {
				return
			}
			if got.Index != 0 || got.Username != c.entry.Username || got.ISP != c.want {
				t.Errorf("PreferredFor(%q) = %+v, want entry 0 as %s", c.reported, got, c.want)
			}
			if got.Password != c.entry.Password {
				t.Errorf("PreferredFor(%q) = %+v, want the entry's own password", c.reported, got)
			}
		})
	}
}

func TestConfiguredNeedsOneEntryThatCanSignIn(t *testing.T) {
	cfg := &Config{}
	if cfg.Configured() {
		t.Error("an empty configuration counts as configured")
	}

	cfg.Accounts = []Account{{Username: "   ", Password: "p@ss", ISPs: []string{""}}}
	if cfg.Configured() {
		t.Error("a blank user name counts as configured")
	}

	cfg.Accounts = []Account{{Username: "s1234567", Password: "", ISPs: []string{""}}}
	if cfg.Configured() {
		t.Error("a missing password counts as configured")
	}

	cfg.Accounts = []Account{{Username: "s1234567", Password: "p@ss", Disabled: true, ISPs: []string{""}}}
	if cfg.Configured() {
		t.Error("an entry that is disabled counts as configured")
	}

	cfg.Accounts = append(cfg.Accounts, Account{Username: "s7654321", Password: "p@ss", ISPs: []string{""}})
	if !cfg.Configured() {
		t.Error("a usable entry does not count as configured")
	}
}

// See KeepPasswordsFrom: an empty password from the page means "the password
// already stored", and it survives a reordering of the list, so the entries are
// matched up by their account.
func TestAnEntryKeepsThePasswordThePageDidNotSend(t *testing.T) {
	stored := &Config{Accounts: []Account{
		{Username: "first", Password: "one", ISPs: []string{""}},
		{Username: "second", Password: "two", ISPs: []string{""}},
		{Username: "third", Password: "three", ISPs: []string{""}},
	}}

	cases := []struct {
		name string
		sent []Account
		want []string
	}{
		{
			"a list nothing was done to",
			[]Account{
				{Username: "first", ISPs: []string{""}},
				{Username: "second", ISPs: []string{""}},
				{Username: "third", ISPs: []string{""}},
			},
			[]string{"one", "two", "three"},
		},
		{
			"a list that was reordered",
			[]Account{
				{Username: "third", ISPs: []string{""}},
				{Username: "first", ISPs: []string{""}},
				{Username: "second", ISPs: []string{""}},
			},
			[]string{"three", "one", "two"},
		},
		{
			"a list an entry was taken out of",
			[]Account{
				{Username: "second", ISPs: []string{""}},
				{Username: "third", ISPs: []string{""}},
			},
			[]string{"two", "three"},
		},
		{
			"a password the reader typed",
			[]Account{
				{Username: "first", Password: "typed", ISPs: []string{""}},
				{Username: "second", ISPs: []string{""}},
			},
			[]string{"typed", "two"},
		},
		{
			"an entry that was added",
			[]Account{
				{Username: "first", ISPs: []string{""}},
				{Username: "newcomer", ISPs: []string{""}},
			},
			[]string{"one", ""},
		},
		{
			"an entry whose account was renamed",
			[]Account{
				{Username: "renamed", ISPs: []string{""}},
				{Username: "second", ISPs: []string{""}},
			},
			[]string{"", "two"},
		},
		{
			"a second entry of an account that is already used",
			[]Account{
				{Username: "first", ISPs: []string{""}},
				{Username: "first", ISPs: []string{""}},
			},
			[]string{"one", ""},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			next := &Config{Accounts: append([]Account(nil), c.sent...)}
			next.KeepPasswordsFrom(stored)
			if len(next.Accounts) != len(c.want) {
				t.Fatalf("Accounts = %+v, want %d entries", next.Accounts, len(c.want))
			}
			for i, want := range c.want {
				if got := next.Accounts[i].Password; got != want {
					t.Errorf("entry %d: password = %q, want %q", i, got, want)
				}
			}
		})
	}
}

// The source is what the page is told in place of a password, and the file is
// not a place for it: a file that carried it would be a file that says a secret
// is in it, which the file already shows by carrying the secret.
func TestTheFlagThePageIsToldIsNotWritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Accounts = []Account{{
		Username:       "s1234567",
		Password:       "topsecret",
		PasswordSource: SourceConfig,
		ISPs:           []string{""},
	}}

	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "PasswordSource") || strings.Contains(string(data), "passwordSource") {
		t.Errorf("the flag meant for the page was written:\n%s", data)
	}
}

func TestSaveOmitsThePasswordsWhenTheyAreNotRemembered(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Accounts = []Account{
		{Username: "s1234567", Password: "topsecret", ISPs: []string{""}},
		{Username: "s7654321", Password: "also-secret", ISPs: []string{""}},
	}
	cfg.RememberPassword = false

	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"topsecret", "also-secret"} {
		if strings.Contains(string(data), secret) {
			t.Errorf("%s was written although rememberPassword is false", secret)
		}
	}
	var stored struct {
		Accounts []Account `json:"accounts"`
	}
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatalf("the file must stay valid JSON: %v", err)
	}
	if len(stored.Accounts) != 2 {
		t.Fatalf("the entries themselves have to stay: %+v", stored.Accounts)
	}
	for _, entry := range stored.Accounts {
		if entry.Password != "" {
			t.Errorf("stored password = %q, want an empty string", entry.Password)
		}
	}
	// The configuration in memory keeps them, since the program still has to be
	// able to sign in until it stops.
	if cfg.Accounts[0].Password != "topsecret" {
		t.Error("Save() emptied the password in memory as well")
	}
}

func TestSaveKeepsTheFileToItsOwner(t *testing.T) {
	// The passwords are in the file in clear text, so the file belongs to the
	// user the program runs as alone. Windows has no permission bits of its own:
	// Go reports 0666 for a writable file there whatever the ACL says.
	if runtime.GOOS == "windows" {
		t.Skip("permission bits are a Unix thing")
	}

	path := filepath.Join(t.TempDir(), "config.json")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Accounts = []Account{{Username: "s1234567", Password: "topsecret", ISPs: []string{""}}}

	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if got := fileMode(t, path); got != 0o600 {
		t.Errorf("config.json is %#o, want 0600", got)
	}

	// A file an earlier version left readable by everyone is tightened when it
	// is written again.
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if got := fileMode(t, path); got != 0o600 {
		t.Errorf("a file that was readable by everyone is %#o after Save, want 0600", got)
	}
}

// TestALooseModeIsPutRightAndReported covers the file that is already on disk, a
// file an older version made or a copy a reader moved around: nothing has
// tightened it yet, and the check that runs at startup is what does.
func TestALooseModeIsPutRightAndReported(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the mode bits are a Unix thing; Windows is given an access list instead")
	}

	path := filepath.Join(t.TempDir(), "config.json")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Accounts = []Account{{Username: "s1234567", Password: "topsecret", ISPs: []string{""}}}
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}

	report := cfg.Protect()
	if report == "" {
		t.Fatal("a file readable by everyone was not reported")
	}
	if !strings.Contains(report, "0644") {
		t.Errorf("the report does not name the mode it found: %q", report)
	}
	if got := fileMode(t, path); got != 0o600 {
		t.Errorf("the loose file is %#o after Protect, want 0600", got)
	}

	// Nothing left to say once it is right, so a run that finds one of these
	// does not repeat itself on every start.
	if again := cfg.Protect(); again != "" {
		t.Errorf("a file its owner alone can read was reported again: %q", again)
	}
}

// fileMode is the permission bits of a file.
func fileMode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	return info.Mode().Perm()
}

func TestSaveRoundTrips(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Accounts = []Account{
		{Username: "s1234567", Password: "topsecret", ISPs: []string{"@cucc", "@zgyd"}},
		{Username: "s7654321", Password: "other", Disabled: true, ISPs: []string{""}},
	}
	cfg.CheckIntervalSeconds = 30

	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	reloaded, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}

	if len(reloaded.Accounts) != 2 {
		t.Fatalf("Accounts = %+v, want both entries", reloaded.Accounts)
	}
	first := reloaded.Accounts[0]
	if first.Username != "s1234567" || first.Password != "topsecret" {
		t.Errorf("the account did not survive: %+v", first)
	}
	// The order of the service types is the order they are tried in, so it has
	// to survive as well.
	if len(first.ISPs) != 2 || first.ISPs[0] != "@cucc" || first.ISPs[1] != "@zgyd" {
		t.Errorf("ISPs = %v, want the order they were saved in", first.ISPs)
	}
	if !reloaded.Accounts[1].Disabled {
		t.Error("the disabled entry came back in the running")
	}
	if reloaded.CheckIntervalSeconds != 30 {
		t.Errorf("CheckIntervalSeconds = %d, want 30", reloaded.CheckIntervalSeconds)
	}
}

func TestSummaryNeverContainsThePassword(t *testing.T) {
	cfg := defaultConfig()
	cfg.Accounts = []Account{
		{Username: "s1234567", Password: "topsecret", ISPs: []string{"@zgyd", ""}},
		{Username: "s7654321", Password: "also-secret", Disabled: true, ISPs: []string{""}},
	}

	summary := cfg.Summary()
	for _, secret := range []string{"topsecret", "also-secret"} {
		if strings.Contains(summary, secret) {
			t.Errorf("the summary leaks a password: %s", summary)
		}
	}
	// It does say which accounts there are, in which order, and whether they are
	// in the running.
	if !strings.Contains(summary, "s1234567") || !strings.Contains(summary, "China Mobile") {
		t.Errorf("the summary does not describe the accounts: %s", summary)
	}
	if !strings.Contains(summary, "off") {
		t.Errorf("the summary does not say that an entry is disabled: %s", summary)
	}
}

// TestCloneSharesNothingWithTheOriginal walks the whole configuration and
// checks that no part of the copy shares storage with the original: a list
// still shared with the running configuration would be written into by a
// refused request. It walks the type, so a list added later counts too.
func TestCloneSharesNothingWithTheOriginal(t *testing.T) {
	cfg := &Config{
		Accounts: []Account{
			{Username: "s1234567", Password: "one", ISPs: []string{"@zgyd", "@cucc"}},
			{Username: "s7654321", Password: "two", Disabled: true, ISPs: []string{""}},
		},
		ProbeURLs:            []string{"http://probe.example/", "http://other.example/"},
		CampusCIDRs:          []string{"10.9.0.0/16", "fd00::/8"},
		PortalBaseURL:        "http://10.9.1.3/",
		EportalURL:           "http://10.9.1.3:801/eportal/",
		AccountPrefix:        ",0,",
		CheckIntervalSeconds: 15,
		HTTPTimeoutSeconds:   6,
		RememberPassword:     true,
		AutoLogin:            true,
		JsVersion:            "3.3.3",
		Language:             "auto",
	}

	var walk func(orig, dup reflect.Value, path string)
	walk = func(orig, dup reflect.Value, path string) {
		if orig.Type() != dup.Type() {
			t.Errorf("%s: the copy is a %s where the original is a %s", path, dup.Type(), orig.Type())
			return
		}
		switch orig.Kind() {
		// The kinds that hold their value elsewhere, where sharing would show
		// up.
		case reflect.Slice, reflect.Map, reflect.Pointer:
			if !orig.IsNil() && !dup.IsNil() && orig.Pointer() == dup.Pointer() {
				t.Errorf("%s: the copy is the same storage as the original", path)
				return
			}
		}
		switch orig.Kind() {
		case reflect.Slice, reflect.Array:
			if orig.Len() != dup.Len() {
				t.Errorf("%s: the copy holds %d of the %d", path, dup.Len(), orig.Len())
				return
			}
			for i := 0; i < orig.Len(); i++ {
				walk(orig.Index(i), dup.Index(i), fmt.Sprintf("%s[%d]", path, i))
			}
		case reflect.Map:
			for _, key := range orig.MapKeys() {
				walk(orig.MapIndex(key), dup.MapIndex(key), fmt.Sprintf("%s[%v]", path, key))
			}
		case reflect.Pointer, reflect.Interface:
			if !orig.IsNil() && !dup.IsNil() {
				walk(orig.Elem(), dup.Elem(), path)
			}
		case reflect.Struct:
			for i := 0; i < orig.NumField(); i++ {
				// Unexported fields are not decoded into, and the strings among
				// them share storage as strings do.
				if !orig.Type().Field(i).IsExported() {
					continue
				}
				walk(orig.Field(i), dup.Field(i), path+"."+orig.Type().Field(i).Name)
			}
		}
	}

	clone := cfg.Clone()
	walk(reflect.ValueOf(*cfg), reflect.ValueOf(*clone), "Config")

	// The walk above says the two do not point at the same place; writing
	// through one of them shows it the way the settings page would.
	clone.Accounts[0].Username = "someone-else"
	clone.Accounts[0].ISPs[0] = "@ctc"
	clone.Accounts = append(clone.Accounts, Account{Username: "third"})
	clone.ProbeURLs[0] = "http://changed.example/"
	clone.CampusCIDRs[0] = "192.168.0.0/16"

	if cfg.Accounts[0].Username != "s1234567" {
		t.Errorf("writing to the copy changed the original's account: %q", cfg.Accounts[0].Username)
	}
	if cfg.Accounts[0].ISPs[0] != "@zgyd" {
		t.Errorf("writing to the copy changed the original's service types: %v", cfg.Accounts[0].ISPs)
	}
	if len(cfg.Accounts) != 2 {
		t.Errorf("appending to the copy changed the original: %+v", cfg.Accounts)
	}
	if cfg.ProbeURLs[0] != "http://probe.example/" {
		t.Errorf("writing to the copy changed the original's probes: %v", cfg.ProbeURLs)
	}
}

// "Something has been written down" and "there is something to sign in with"
// are two questions. Reading them as one made every start of a configuration
// that stores no password look like a first run.
func TestWrittenDownIsNotTheSameAsAbleToSignIn(t *testing.T) {
	cases := []struct {
		name         string
		cfg          *Config
		wantAccounts bool
		wantUsable   bool
	}{
		{
			name:         "nothing at all",
			cfg:          &Config{Accounts: []Account{}},
			wantAccounts: false,
			wantUsable:   false,
		},
		{
			name:         "the account without the password",
			cfg:          &Config{Accounts: []Account{{Username: "s1234567", ISPs: []string{""}}}},
			wantAccounts: true,
			wantUsable:   false,
		},
		{
			name:         "both",
			cfg:          &Config{Accounts: []Account{{Username: "s1234567", Password: "p", ISPs: []string{""}}}},
			wantAccounts: true,
			wantUsable:   true,
		},
		{
			name:         "an entry with a password and no account",
			cfg:          &Config{Accounts: []Account{{Password: "p", ISPs: []string{""}}}},
			wantAccounts: false,
			wantUsable:   false,
		},
		{
			name:         "an entry that is switched off",
			cfg:          &Config{Accounts: []Account{{Username: "s1234567", Password: "p", Disabled: true, ISPs: []string{""}}}},
			wantAccounts: true,
			wantUsable:   false,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.cfg.HasAccounts(); got != c.wantAccounts {
				t.Errorf("HasAccounts = %v, want %v", got, c.wantAccounts)
			}
			if got := c.cfg.Configured(); got != c.wantUsable {
				t.Errorf("Configured = %v, want %v", got, c.wantUsable)
			}
		})
	}
}

// The update check is off until the reader turns it on: it is a request to a
// server they did not choose this run, and the channel that cannot surprise
// anyone is what it starts on.
func TestTheUpdateCheckStartsOffOnTheStableChannel(t *testing.T) {
	cfg := defaultConfig()
	if cfg.CheckForUpdates {
		t.Error("CheckForUpdates is on in a configuration that has just been made")
	}
	if cfg.UpdateChannel != UpdateChannelStable {
		t.Errorf("UpdateChannel = %q, want %q", cfg.UpdateChannel, UpdateChannelStable)
	}
}

// Both keys travel through the file and through the settings page, which decodes
// the whole configuration back onto a copy of the running one.
func TestTheUpdateKeysSurviveTheFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	body := `{"accounts":[],"checkForUpdates":true,"updateChannel":"prerelease"}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if !cfg.CheckForUpdates {
		t.Error("checkForUpdates did not survive the file")
	}
	if cfg.UpdateChannel != UpdateChannelPrerelease {
		t.Errorf("updateChannel = %q, want %q", cfg.UpdateChannel, UpdateChannelPrerelease)
	}
}

// TestLoadConfigChecksWhatItRead: a file that no page wrote still has to be one this
// program can work with. The settings page checks what the page sends; a file written
// by hand, by an installer or by an older version has no page, so the loading path
// reports it and takes the addresses out of its own hands.
func TestLoadConfigChecksWhatItRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	body := `{"accounts":[{"username":"s1234567","password":"p@ss","isps":[""]}],` +
		`"portalBaseUrl":"ftp://portal.example/",` +
		`"eportalUrl":"http://10.9.1.3:801/eportal/#",` +
		`"probeUrls":["http://ok.example/","http://bad.example/#x"]}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadConfig(path)
	if err == nil {
		t.Fatal("a configuration this program cannot work with was accepted")
	}
	for _, want := range []string{"portalBaseUrl", "eportalUrl", "probeUrls[1]"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the report does not name %s: %v", want, err)
		}
	}
	// What did not pass is not what this run would hand the passwords to.
	if cfg.PortalBaseURL != defaultConfig().PortalBaseURL || cfg.EportalURL != defaultConfig().EportalURL {
		t.Errorf("the addresses that did not pass were kept: %q %q", cfg.PortalBaseURL, cfg.EportalURL)
	}
	// The file itself is left as it was: a load reports, it does not rewrite.
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(stored) != body {
		t.Errorf("the file was rewritten by a load that refused it:\n%s", stored)
	}
}

// TestValidHTTPURLRefusesWhatAnAddressCannotCarry covers the addresses that read like
// a URL but cannot be submitted to: a fragment swallows every parameter that is added
// after it, and whitespace or a control character is not part of an address.
func TestValidHTTPURLRefusesWhatAnAddressCannotCarry(t *testing.T) {
	invalid := []string{
		"http://10.9.1.3:801/eportal/#",
		"http://10.9.1.3:801/eportal/#x",
		"http://10.9.1.3/eportal/ #",
		"http://10.9.1.3/\tportal/",
		"http://10.9.1.3/p\nortal/",
		"http://10.9.1.3/por tal/",
		"http://10.9.1.3/portal\x00/",
		"http://10.9.1.3/portal/\x7f",
	}
	for _, raw := range invalid {
		if ValidHTTPURL(raw) {
			t.Errorf("ValidHTTPURL(%q) = true, want false", raw)
		}
	}
	// What is still an address: the space a hand edited file may carry around the value
	// is taken off before the address is read.
	for _, raw := range []string{"http://10.9.1.3:801/eportal/", "  https://portal.example/eportal/  "} {
		if !ValidHTTPURL(raw) {
			t.Errorf("ValidHTTPURL(%q) = false, want true", raw)
		}
	}
}

// TestSaveRefusesASymbolicLinkInPlaceOfTheConfigFile: the write, the chmod and the
// access list all follow a link, so the passwords would land in whatever it points at.
func TestSaveRefusesASymbolicLinkInPlaceOfTheConfigFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("making a symbolic link needs a privilege on Windows")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Accounts = []Account{{Username: "s1234567", Password: "topsecret", ISPs: []string{""}}}

	target := filepath.Join(dir, "victim.txt")
	if err := os.WriteFile(target, []byte("do not touch\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("cannot make a symbolic link here: %v", err)
	}

	err = cfg.Save()
	if err == nil {
		t.Fatal("a save through a symbolic link was accepted")
	}
	if !strings.Contains(err.Error(), "symbolic link") {
		t.Errorf("the refusal does not say what is wrong: %v", err)
	}
	// What the link points at is untouched, and so is its mode.
	kept, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(kept) != "do not touch\n" {
		t.Errorf("the file behind the link was written: %q", kept)
	}
	if mode := fileMode(t, target); mode != 0o600 {
		t.Errorf("the file behind the link is %04o, want 0600", mode)
	}
}

// TestSaveRefusesADirectoryReachedThroughASymbolicLink: a linked directory is where a
// file written through it lands, and MkdirAll says nothing about it.
func TestSaveRefusesADirectoryReachedThroughASymbolicLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("making a symbolic link needs a privilege on Windows")
	}
	base := t.TempDir()
	elsewhere := filepath.Join(base, "elsewhere")
	if err := os.Mkdir(elsewhere, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "configdir")
	if err := os.Symlink(elsewhere, link); err != nil {
		t.Skipf("cannot make a symbolic link here: %v", err)
	}

	cfg, err := LoadConfig(filepath.Join(elsewhere, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	through := cfg.Clone()
	through.path = filepath.Join(link, "config.json")
	through.Accounts = []Account{{Username: "s1234567", Password: "topsecret", ISPs: []string{""}}}

	err = through.Save()
	if err == nil {
		t.Fatal("a save through a linked directory was accepted")
	}
	if !strings.Contains(err.Error(), "symbolic link") {
		t.Errorf("the refusal does not say what is wrong: %v", err)
	}
	entries, err := os.ReadDir(elsewhere)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "config.json" {
			t.Errorf("a refused save left %s in the directory the link points at", e.Name())
		}
	}
	stored, err := os.ReadFile(filepath.Join(elsewhere, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stored), "topsecret") {
		t.Errorf("the passwords were written through the link:\n%s", stored)
	}
}

// TestSaveRefusesADirectoryOthersCanWrite: the mode of the file cannot keep anybody
// with write access to the directory from moving it away and putting their own in its
// place, so such a directory is not one the passwords are written into.
func TestSaveRefusesADirectoryOthersCanWrite(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the mode bits are a Unix thing; Windows is given an access list instead")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Accounts = []Account{{Username: "s1234567", Password: "topsecret", ISPs: []string{""}}}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })

	err = cfg.Save()
	if err == nil {
		t.Fatal("a save into a directory everybody can write in was accepted")
	}
	if !strings.Contains(err.Error(), "writable") {
		t.Errorf("the refusal does not say what is wrong: %v", err)
	}
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stored), "topsecret") {
		t.Errorf("the passwords were written into a directory others can write in:\n%s", stored)
	}
}

// TestASaveThatCannotBeMadeLeavesTheFileThatIsThere covers the failure that comes
// before any write: the configuration on disk stays the one written last, whole and
// loadable, with nothing half written left beside it.
func TestASaveThatCannotBeMadeLeavesTheFileThatIsThere(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the mode bits are a Unix thing")
	}
	if os.Geteuid() == 0 {
		t.Skip("a root process writes into a directory whatever its mode says")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Accounts = []Account{{Username: "s1234567", Password: "keep-me", ISPs: []string{""}}}
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })

	cfg.Accounts[0].Password = "replacement"
	if err := cfg.Save(); err == nil {
		t.Fatal("a save into a directory that cannot be written was accepted")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the configuration that was there is gone: %v", err)
	}
	if string(after) != string(before) {
		t.Errorf("a save that failed changed the file:\n--- before\n%s\n--- after\n%s", before, after)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "config.json" {
			t.Errorf("a save that failed left %s behind", e.Name())
		}
	}
	reloaded, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("the configuration that survived a failed save does not load: %v", err)
	}
	if len(reloaded.Accounts) != 1 || reloaded.Accounts[0].Password != "keep-me" {
		t.Errorf("the surviving configuration is not the one that was written: %+v", reloaded.Accounts)
	}
}

// TestASecretGivenToTheRunIsNotWrittenByASaveFromThePage is the promise --password
// makes: the value is for this run, so a save that comes out of the settings page
// leaves it out of the file, while the account keeps working until the program stops.
func TestASecretGivenToTheRunIsNotWrittenByASaveFromThePage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Accounts = []Account{{Username: "s1234567", Password: "run-only", PasswordSource: SourceRun, ISPs: []string{""}}}

	// An ordinary save writes it: that is the path --save takes, and it is the operator
	// asking for the value to be written down.
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(stored), "run-only") {
		t.Fatalf("an ordinary save did not write the password of this run:\n%s", stored)
	}

	// What the page sends back for an entry whose password field was left alone: the
	// account and the service type, and no password.
	next := cfg.PageBase()
	next.Accounts = []Account{{Username: "s1234567", Password: "", ISPs: []string{""}}}
	if notice := next.ReconcilePasswords(cfg); notice != "" {
		t.Fatalf("ReconcilePasswords: %s", notice)
	}
	if next.Accounts[0].Password != "run-only" || next.Accounts[0].PasswordSource != SourceRun {
		t.Errorf("entry = %+v, want the secret of this run kept for this run", next.Accounts[0])
	}
	if err := next.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	stored, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stored), "run-only") {
		t.Errorf("a save from the page wrote the secret that was given to the run:\n%s", stored)
	}
	if next.Accounts[0].Password != "run-only" {
		t.Errorf("Save emptied the password the run still has to sign in with: %+v", next.Accounts[0])
	}
}

// TestAnUnknownUpdateChannelIsNotWidened covers the setting that says which releases
// the program may move to. The file is written by hand as often as by the page, so a
// value this program does not know - a name from a version that is not this one, a
// misspelling, whatever a page was told to send - must not widen what it takes. The
// fallback is the channel that cannot surprise anyone, and the two names are compared
// as they are written: reading "Prerelease" or " prerelease" as the prerelease channel
// would hand the reader releases they did not sign up for.
func TestAnUnknownUpdateChannelIsNotWidened(t *testing.T) {
	cases := []struct {
		name    string
		channel string
		want    update.Channel
	}{
		{"nothing written down", "", update.Stable},
		{"the stable channel", UpdateChannelStable, update.Stable},
		{"the prerelease channel", UpdateChannelPrerelease, update.Prerelease},
		{"a name this program does not know", "beta", update.Stable},
		{"another name this program does not know", "nightly", update.Stable},
		{"a path where a channel belongs", "../etc", update.Stable},
		{"the prerelease channel in another case", "Prerelease", update.Stable},
		{"the prerelease channel in capitals", "PRERELEASE", update.Stable},
		{"the prerelease channel with a space in front of it", " prerelease", update.Stable},
		{"the prerelease channel with a space behind it", "prerelease ", update.Stable},
		{"the prerelease channel with a newline behind it", "prerelease\n", update.Stable},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := &Config{UpdateChannel: c.channel}
			got := cfg.UpdateChannelValue()
			if got != c.want {
				t.Fatalf("UpdateChannelValue() with %q = %q, want %q", c.channel, got, c.want)
			}
			if !update.ValidChannel(string(got)) {
				t.Errorf("UpdateChannelValue() with %q = %q, which is not a channel this program knows", c.channel, got)
			}
		})
	}

	// The same question asked of a file, which is the shape a hand-written or an
	// older configuration arrives in.
	path := filepath.Join(t.TempDir(), "config.json")
	body := `{"accounts":[],"checkForUpdates":true,"updateChannel":"beta"}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.UpdateChannel != "beta" {
		t.Fatalf("updateChannel = %q, so this test is not reading the value the file holds", cfg.UpdateChannel)
	}
	if got := cfg.UpdateChannelValue(); got != update.Stable {
		t.Errorf("a file naming the channel %q reads as %q, want %q", cfg.UpdateChannel, got, update.Stable)
	}
}

// TestPortalNoticeNamesTheAddressThatIsNotThisBuilds covers the line that describes
// where the passwords are submitted. A deployment on another campus is a real one and
// the address is the operator's to set, so this is a warning and not a refusal - but it
// has to be said, because the log the next start writes and the line a save from the
// page writes both carry it, and a change of address is what is looked for afterwards.
func TestPortalNoticeNamesTheAddressThatIsNotThisBuilds(t *testing.T) {
	shipped := defaultConfig()

	cases := []struct {
		name    string
		portal  string
		eportal string
		// want is every piece that has to appear; an empty one means nothing is said.
		want []string
		// absent is every piece that must not appear: the field that did not move.
		absent []string
	}{
		{
			name:    "the address this build was made for",
			portal:  shipped.PortalBaseURL,
			eportal: shipped.EportalURL,
		},
		{
			name:    "the portal home page moved to another campus",
			portal:  "http://portal.other.example/",
			eportal: shipped.EportalURL,
			want:    []string{"portalBaseUrl", `"portal.other.example"`},
			absent:  []string{"eportalUrl"},
		},
		{
			name:    "the eportal moved to another campus",
			portal:  shipped.PortalBaseURL,
			eportal: "http://eportal.other.example:801/eportal/",
			want:    []string{"eportalUrl", `"eportal.other.example:801"`},
			absent:  []string{"portalBaseUrl"},
		},
		{
			name:    "both addresses moved",
			portal:  "http://portal.other.example/",
			eportal: "http://eportal.other.example:801/eportal/",
			want:    []string{"portalBaseUrl", "eportalUrl"},
		},
		{
			// The address is read as host and port together, because that is what a
			// request is sent to and where the passwords are submitted: a portal
			// moved to another port of the same machine is another address, and the
			// line says which one with the port in it.
			name:    "the same host on another port",
			portal:  "http://10.9.1.3:8443/",
			eportal: shipped.EportalURL,
			want:    []string{"portalBaseUrl", `"10.9.1.3:8443"`},
			absent:  []string{"eportalUrl"},
		},
		{
			// An address that cannot be read as one is not the address this build
			// was made for either, so it is reported with nothing where the host
			// would be rather than passed over as unchanged.
			name:    "an address that cannot be parsed at all",
			portal:  "http://\x7f/",
			eportal: shipped.EportalURL,
			want:    []string{"portalBaseUrl", `(host "")`},
			absent:  []string{"eportalUrl"},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := &Config{PortalBaseURL: c.portal, EportalURL: c.eportal}
			notice := cfg.PortalNotice()
			if len(c.want) == 0 && notice != "" {
				t.Fatalf("PortalNotice() = %q, want nothing said about the address this build ships with", notice)
			}
			for _, want := range c.want {
				if !strings.Contains(notice, want) {
					t.Errorf("PortalNotice() = %q, want it to name %s", notice, want)
				}
			}
			for _, absent := range c.absent {
				if strings.Contains(notice, absent) {
					t.Errorf("PortalNotice() = %q, which names %s although that address did not move", notice, absent)
				}
			}
		})
	}
}

// TestTheSummaryOfAChangedAddressCarriesTheNotice covers where the notice has to reach:
// every line that describes the configuration carries it, so the log the next start
// writes records the address the passwords went to without one host being hard coded as
// the only one allowed.
func TestTheSummaryOfAChangedAddressCarriesTheNotice(t *testing.T) {
	cfg := defaultConfig()
	cfg.Accounts = []Account{{Username: "s1234567", Password: "topsecret", ISPs: []string{"@zgyd"}}}

	summary := cfg.Summary()
	if strings.Contains(summary, "portalBaseUrl") {
		t.Errorf("the summary of the address this build ships with carries a notice: %q", summary)
	}
	if !strings.Contains(summary, "http://10.9.1.3/") {
		t.Errorf("the summary does not carry the address in use: %q", summary)
	}

	cfg.PortalBaseURL = "http://portal.other.example/"
	summary = cfg.Summary()
	if !strings.Contains(summary, "portalBaseUrl") {
		t.Errorf("the summary of a changed address does not say so: %q", summary)
	}
	if !strings.Contains(summary, "portal.other.example") {
		t.Errorf("the notice does not name the address the passwords go to: %q", summary)
	}
	if !strings.Contains(summary, "http://portal.other.example/") {
		t.Errorf("the summary lost the address itself: %q", summary)
	}
	if strings.Contains(summary, "topsecret") {
		t.Error("the line the notice is added to carries the password")
	}
}

// TestSwitchToMovesTheSessionOntoAnotherServiceType covers what the settings page asks
// when the reader picks a service type for the session that is up. A sign-in drops the
// session that is working, so nothing is attempted for nothing: a session already on the
// service type asked for, an account the list does not name, an entry that is switched
// off or cannot sign in, and a service type the entry does not list all answer that
// there is no attempt, and the answer is empty rather than a half filled one.
func TestSwitchToMovesTheSessionOntoAnotherServiceType(t *testing.T) {
	accounts := []Account{
		{Username: "23D001", Password: "p@ss", ISPs: []string{"", "@zgyd"}},
		{Username: "off", Password: "p@ss", Disabled: true, ISPs: []string{"@zgyd", "@cucc"}},
		{Username: "nopass", ISPs: []string{"@zgyd", "@cucc"}},
	}
	cfg := &Config{AccountPrefix: ",0,", Accounts: accounts}

	cases := []struct {
		name     string
		reported string
		isp      string
		moved    bool
		index    int
	}{
		{"the campus network moved onto China Mobile", "23D001", "@zgyd", true, 0},
		{"a session on China Mobile moved back onto the campus network", ",0,23D001@zgyd", "", true, 0},
		{"a session already on the service type asked for", ",0,23D001@zgyd", "@zgyd", false, 0},
		{"a service type the entry does not list", ",0,23D001@zgyd", "@cucc", false, 0},
		{"a service type no entry lists", ",0,23D001@zgyd", "@ctc", false, 0},
		{"an account the list does not name", ",0,stranger@zgyd", "@cucc", false, 0},
		{"no account reported at all", "", "@zgyd", false, 0},
		{"an entry that is switched off", ",0,off@zgyd", "@cucc", false, 1},
		{"an entry that cannot sign in", ",0,nopass@zgyd", "@cucc", false, 2},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := cfg.SwitchTo(c.reported, c.isp)
			if ok != c.moved {
				t.Fatalf("SwitchTo(%q, %q) moved = %v (got %+v), want %v", c.reported, c.isp, ok, got, c.moved)
			}
			if !c.moved {
				if got != (Attempt{}) {
					t.Errorf("SwitchTo(%q, %q) answered no attempt and still returned %+v", c.reported, c.isp, got)
				}
				return
			}
			if got.Index != c.index || got.ISP != c.isp {
				t.Errorf("SwitchTo(%q, %q) = %+v, want entry %d submitted as %q", c.reported, c.isp, got, c.index, c.isp)
			}
			if want := accounts[c.index]; got.Username != want.Username || got.Password != want.Password {
				t.Errorf("SwitchTo(%q, %q) = %+v, want the entry's own account and password", c.reported, c.isp, got)
			}
		})
	}
}

// TestEntryLabelNamesTheEntryOrNothing covers the name an entry and a service type are
// written as, in the log and in the interface. Both the page and the log ask for it by
// position, so a position that names no entry answers with nothing instead of reading
// past the end of the list.
func TestEntryLabelNamesTheEntryOrNothing(t *testing.T) {
	cfg := &Config{Accounts: []Account{
		{Username: "23D001"},
		{Username: "s7654321"},
	}}

	cases := []struct {
		name  string
		index int
		isp   string
		want  string
	}{
		{"an entry and a service type of the dropdown", 0, "@zgyd", "23D001 (China Mobile)"},
		{"an entry and the campus network", 0, "", "23D001 (Campus network)"},
		{"the second entry", 1, "@cucc", "s7654321 (China Unicom)"},
		{"a service type the dropdown does not name", 0, "@xyz", "23D001 (custom(@xyz))"},
		{"a position before the first entry", -1, "@zgyd", ""},
		{"a position past the last entry", 2, "@zgyd", ""},
		{"a position far past the last entry", 99, "@zgyd", ""},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := cfg.EntryLabel(c.index, c.isp); got != c.want {
				t.Errorf("EntryLabel(%d, %q) = %q, want %q", c.index, c.isp, got, c.want)
			}
		})
	}

	empty := &Config{}
	if got := empty.EntryLabel(0, "@zgyd"); got != "" {
		t.Errorf("EntryLabel(0, ...) on a configuration with no entries = %q, want nothing", got)
	}
}

// TestValidatePointsAtThePasswordFile covers what the page is told about an entry that
// has no password while a password file is named: the password is not missing, it is not
// in that file, and renaming an account is the way that happens. Saying the password is
// required instead would send the reader to a field the page has closed.
func TestValidatePointsAtThePasswordFile(t *testing.T) {
	cfg := &Config{
		Accounts:             []Account{{Username: "s1234567", ISPs: []string{""}}},
		CheckIntervalSeconds: 15,
		HTTPTimeoutSeconds:   6,
	}
	if got := cfg.Validate()["accounts.0.password"]; got != "err.passwordRequired" {
		t.Errorf("an entry with no password and no password file is reported as %q, want %q", got, "err.passwordRequired")
	}

	cfg.PasswordFile = filepath.Join(t.TempDir(), "passwords")
	if got := cfg.Validate()["accounts.0.password"]; got != "err.passwordNotInFile" {
		t.Errorf("an entry with no password and a password file named is reported as %q, want %q", got, "err.passwordNotInFile")
	}
}

// TestAFileNamingAnAccountPrefixThisProgramCannotSend covers the prefix put in front of
// an account before it is submitted. The account is sent as one value, so a space, a
// control character or a character that changes the shape of the address is refused
// here: & starts another parameter, ? and = cut the value in two, and # and % are read
// by the decoder as something other than themselves. A file has no page to refuse these,
// so loading one reports the field and keeps the prefix this build ships with rather
// than submitting something whose shape nobody can see.
func TestAFileNamingAnAccountPrefixThisProgramCannotSend(t *testing.T) {
	cases := []struct {
		name   string
		prefix string
		// reported is whether loading the file is expected to complain about the field.
		reported bool
		// want is what the prefix reads afterwards: the one in the file when it can be
		// sent, the one this build ships with when it cannot or was left out.
		want string
	}{
		{"the prefix this build ships with", ",0,", false, ",0,"},
		{"the prefix left out of the file", "", false, ",0,"},
		{"a prefix with nothing but spaces in it", "   ", false, ",0,"},
		{"a prefix with a parameter separator in it", ",0,&", true, ",0,"},
		{"a prefix with a space in it", " ,0,", true, ",0,"},
		{"a prefix with a tab in it", "\t,0,", true, ",0,"},
		{"a prefix with a control character in it", ",0,\u007f", true, ",0,"},
		{"a prefix with a percent sign in it", ",0,%2C", true, ",0,"},
		{"a prefix with a sharp in it", ",0,#", true, ",0,"},
		{"a prefix with a question mark in it", "a?b", true, ",0,"},
		{"a prefix with an equals sign in it", "a=b", true, ",0,"},
		{"a prefix with a slash in it", ",0,/", true, ",0,"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			prefix, err := json.Marshal(c.prefix)
			if err != nil {
				t.Fatal(err)
			}
			body := fmt.Sprintf(
				`{"accountPrefix":%s,"accounts":[{"username":"s1234567","password":"p@ss","isps":[""]}]}`,
				prefix)
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}

			cfg, err := LoadConfig(path)
			if c.reported {
				if err == nil {
					t.Errorf("a file naming the account prefix %q was accepted", c.prefix)
				} else if !strings.Contains(err.Error(), "accountPrefix") {
					t.Errorf("the report does not name the field: %v", err)
				}
			} else if err != nil {
				t.Fatalf("a prefix this program can send was refused: %v", err)
			}
			if cfg == nil {
				t.Fatal("no configuration came back for a file that could not be used")
			}
			if cfg.AccountPrefix != c.want {
				t.Errorf("accountPrefix reads %q after loading %q, want %q", cfg.AccountPrefix, c.prefix, c.want)
			}
		})
	}
}

// futureShape is a configuration file carrying keys this build has no field for:
// the kind of thing a version that comes after this one keeps in the file. One
// of them is a nested value with a shape of its own, one is named like a secret,
// and one is written with escapes, which a re-encoding of the value would lose.
// The version is this build's, so that what is tested is the keys and not the
// refusal a file of a newer version gets.
const futureShape = `{
  "schemaVersion": 1,
  "rememberPassword": true,
  "accounts": [{"username": "s1234567", "password": "p@ss", "isps": [""]}],
  "someFutureSetting": { "nested" : [1, 2,   3] },
  "futureCredential": "future\u0043redential",
  "anotherFutureKey": { "deep": { "deeper": "a value with an \u00e9 and a \u0041" } }
}`

// keysOf is the top level keys of a configuration file or of any other JSON
// object, as the write produced it.
func keysOf(t *testing.T, data []byte) map[string]json.RawMessage {
	t.Helper()
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(data, &keys); err != nil {
		t.Fatalf("the configuration is not valid JSON: %v\n%s", err, data)
	}
	return keys
}

// sameJSON compares two JSON values as values: the text of a file is the
// writer's business, what it holds is the reader's. Only whitespace may differ:
// a value this build does not understand is written back as the value it was read
// as, and re-indenting and re-escaping it is what writing the file does.
func sameJSON(t *testing.T, a, b []byte) bool {
	t.Helper()
	var left, right any
	if err := json.Unmarshal(a, &left); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, a)
	}
	if err := json.Unmarshal(b, &right); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, b)
	}
	return reflect.DeepEqual(left, right)
}

// valueAt reads one value out of a JSON object by path, so that a value written
// back is compared as a value and not as text: what the file looks like is the
// writer's business, what it holds is the reader's.
func valueAt(t *testing.T, data []byte, path ...string) any {
	t.Helper()
	var node any
	if err := json.Unmarshal(data, &node); err != nil {
		t.Fatalf("the configuration is not valid JSON: %v\n%s", err, data)
	}
	for _, step := range path {
		object, ok := node.(map[string]any)
		if !ok {
			t.Fatalf("%q is not inside an object in:\n%s", step, data)
		}
		node, ok = object[step]
		if !ok {
			t.Fatalf("no key %q in:\n%s", step, data)
		}
	}
	return node
}

// TestUnknownKeysSurviveALoadAndSave is the promise the extra keys of a newer
// version are given: reading a file this build does not fully understand and
// writing it back does not drop what it could not read. Without this, a reader
// who installs an older version and then changes one unrelated setting loses
// every setting the newer version had put in the file.
func TestUnknownKeysSurviveALoadAndSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(futureShape), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("a file with keys this build does not know must still load: %v", err)
	}
	want := json.RawMessage(`{ "nested" : [1, 2,   3] }`)
	for name, value := range map[string]json.RawMessage{
		"someFutureSetting": want,
		"futureCredential":  json.RawMessage(`"future\u0043redential"`),
		"anotherFutureKey":  json.RawMessage(`{ "deep": { "deeper": "a value with an \u00e9 and a \u0041" } }`),
	} {
		if got, ok := cfg.unknownKeys[name]; !ok {
			t.Errorf("%s was not kept for the write: unknownKeys = %v", name, cfg.unknownKeys)
		} else if string(got) != string(value) {
			// The bytes of the value are the bytes of the file, whitespace
			// inside them included: this is the one place nothing re-encodes.
			t.Errorf("%s kept as %s, want the bytes of the file %s", name, got, value)
		}
	}
	// What this build does read out of the same file is read as always.
	if len(cfg.Accounts) != 1 || cfg.Accounts[0].Username != "s1234567" {
		t.Errorf("the account was not read: %+v", cfg.Accounts)
	}

	// A save, as the settings page makes one after one unrelated setting was
	// changed.
	cfg.VerboseLog = false
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	keys := keysOf(t, stored)
	for _, name := range []string{"someFutureSetting", "futureCredential", "anotherFutureKey"} {
		if _, ok := keys[name]; !ok {
			t.Errorf("%s was dropped by the save:\n%s", name, stored)
		}
	}
	if got := keys["someFutureSetting"]; !sameJSON(t, got, want) {
		t.Errorf("someFutureSetting = %s, want the value of the file %s", got, want)
	}
	if got := valueAt(t, stored, "futureCredential"); got != "futureCredential" {
		t.Errorf("futureCredential = %v, want the value of the file", got)
	}
	if got := valueAt(t, stored, "anotherFutureKey", "deep", "deeper"); got != "a value with an \u00e9 and a \u0041" {
		t.Errorf("a value nested two levels deep came back as %v", got)
	}
	// What comes back is the value and not the text of it: the write decodes these
	// members and encodes them again, so a file's own escape survives only where
	// there is nothing for the encoder to escape. What a later version reads is the
	// decoded value, which is what the checks above assert; how far the text may
	// differ, and that a character encoding/json escapes comes back as an escape, is
	// pinned in TestAnUnknownValueComesBackDecodedEqualAndNotByteForByte.
	// The shape of the file is this build's again, and the version is written.
	if _, ok := keys["schemaVersion"]; !ok {
		t.Errorf("the schema version was not written:\n%s", stored)
	}
	if _, ok := keys["username"]; ok {
		t.Errorf("a field of the old shape came back:\n%s", stored)
	}

	// Read back, the keys are still there: what one save preserves is not lost by
	// the next one.
	again, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := again.unknownKeys["someFutureSetting"]; !ok {
		t.Errorf("the key did not survive a second read: %v", again.unknownKeys)
	}
	if err := again.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	stored2, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]json.RawMessage{
		"someFutureSetting": want,
		"anotherFutureKey":  json.RawMessage(`{ "deep": { "deeper": "a value with an \u00e9 and a \u0041" } }`),
	} {
		if got := keysOf(t, stored2)[name]; !sameJSON(t, got, value) {
			t.Errorf("%s = %s after the second save, want the value %s", name, got, value)
		}
	}
}

// An entry of "accounts" is decoded into Account and written from it again, so a key
// it holds that this build has no field for is data the next save drops. That is what
// the schema version comment means when it says a field added to an entry needs a
// bump, and this pins the other half of the correction: the loss is not silent. The
// load reports it as a repaired load, names the entry and the key, names no value, and
// the account goes on being usable.
func TestAnUnknownKeyInAnAccountEntryIsReportedAsLost(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	body := `{
  "schemaVersion": 1,
  "rememberPassword": true,
  "accounts": [
    {"username": "s1234567", "password": "p@ss", "isps": [""], "futureField": "SECRET-LOOKING-VALUE"}
  ]
}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadConfig(path)
	if err == nil {
		t.Fatal("a key inside an account entry that this build has no field for was loaded without a word")
	}
	if !errors.Is(err, ErrLoadedWithRepairs) {
		t.Fatalf("the error cannot be read as the repaired load it is: %v", err)
	}
	if errors.Is(err, ErrNewerVersion) {
		t.Errorf("a file of this build's own version is reported as a newer one: %v", err)
	}
	// Not fatal, and nothing about the account was repaired: the run goes on with the
	// entry as it was written.
	if len(cfg.Accounts) != 1 || cfg.Accounts[0].Username != "s1234567" || cfg.Accounts[0].Password != "p@ss" {
		t.Fatalf("the account was not loaded as it was written: %+v", cfg.Accounts)
	}
	message := err.Error()
	for _, want := range []string{"accounts[0]", `"s1234567"`, "futureField", "the next save drops", "only the top level"} {
		if !strings.Contains(message, want) {
			t.Errorf("the report does not say %q: %v", want, message)
		}
	}
	// No value: the key is one this build cannot read, and what is under it may be a
	// secret a later version keeps there.
	if strings.Contains(message, "SECRET-LOOKING-VALUE") {
		t.Errorf("the report printed the value under the key: %v", message)
	}
	// The load wrote nothing: what it is about is still in the file, and the account
	// that uses it is still whole.
	stored, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(stored) != body {
		t.Errorf("a load that reported the key wrote the file:\n--- before\n%s\n--- after\n%s", body, stored)
	}

	// And the save the report was about is that drop: the field goes, the entry stays.
	// This is the part the report must not be read as undoing.
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	stored, readErr = os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if bytes.Contains(stored, []byte("futureField")) {
		t.Errorf("the key was kept across a save, which is the one thing the report does not promise:\n%s", stored)
	}
	var kept struct {
		Accounts []struct {
			Username string `json:"username"`
			Password string `json:"password"`
		} `json:"accounts"`
	}
	if err := json.Unmarshal(stored, &kept); err != nil {
		t.Fatalf("the saved configuration is not valid JSON: %v\n%s", err, stored)
	}
	if len(kept.Accounts) != 1 || kept.Accounts[0].Username != "s1234567" || kept.Accounts[0].Password != "p@ss" {
		t.Errorf("the account did not survive the save: %+v", kept.Accounts)
	}
}

// The other half: nothing is reported about a file this build can read whole. A key of
// an entry that differs from a field only in case is that field, as it is at the top
// level, so it is not a key to report — and reporting it would write the spelling of
// the password key into a log.
func TestAKnownAccountKeyIsNotReportedAsLost(t *testing.T) {
	for name, body := range map[string]string{
		"the shape this build writes":      `{"schemaVersion":1,"accounts":[{"username":"s1","password":"p@ss","isps":[""]}]}`,
		"keys of an entry in another case": `{"schemaVersion":1,"accounts":[{"Username":"s1","PASSWORD":"p@ss","ISPs":[""]}]}`,
		"a file with no entries":           `{"schemaVersion":1,"accounts":[]}`,
		"a file with no list at all":       `{"schemaVersion":1}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg, err := LoadConfig(path)
			if err != nil {
				t.Fatalf("a file this build can read whole was reported: %v", err)
			}
			if len(cfg.accountUnknownKeys) != 0 {
				t.Errorf("accountUnknownKeys = %v, want nothing", cfg.accountUnknownKeys)
			}
		})
	}
}

// A key at the top level this build has no field for is still preserved, so there is
// nothing to report about it: the correction to the comment is about entries of
// "accounts" alone, and this says the top level did not become a loss as well.
func TestAnUnknownTopLevelKeyIsNotReportedAsLost(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	body := `{"schemaVersion":1,"someFutureSetting":{"nested":[1,2]},"accounts":[{"username":"s1","isps":[""]}]}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("a top level key this build has no field for was reported as lost: %v", err)
	}
	if _, ok := cfg.unknownKeys["someFutureSetting"]; !ok {
		t.Fatalf("unknownKeys = %v, want someFutureSetting kept", cfg.unknownKeys)
	}
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := keysOf(t, stored)["someFutureSetting"]; !sameJSON(t, got, []byte(`{"nested":[1,2]}`)) {
		t.Errorf("someFutureSetting = %s, want it kept: the top level is preserved, and nothing may report it as lost", got)
	}
}

// What keeping a key this build has no field for promises is the value, not the text
// of it. mergeUnknownKeys decodes the member and encodes it again, and encoding/json
// escapes <, > and & wherever it writes a string, so a value the file held as "a & b"
// comes back as "a \u0026 b": decoded-equal, not byte for byte. The comment on
// unknownKeys and the one on mergeUnknownKeys say exactly this.
func TestAnUnknownValueComesBackDecodedEqualAndNotByteForByte(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	value := "a & b <b>c</b>"
	body := fmt.Sprintf(`{"schemaVersion":1,"accounts":[{"username":"s1","isps":[""]}],"futureSetting":%q}`, value)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	// Decoded-equal: the value a later version reads is the value the file held.
	if got := valueAt(t, stored, "futureSetting"); got != value {
		t.Errorf("futureSetting = %v, want the value the file held, %q", got, value)
	}
	// Not byte for byte: the characters the encoder escapes are escapes in what it
	// writes, so the text of the file is not the text that was read.
	for _, escaped := range []string{`\u0026`, `\u003cb\u003e`} {
		if !bytes.Contains(stored, []byte(escaped)) {
			t.Errorf("%s is not in the file the save wrote:\n%s", escaped, stored)
		}
	}
	if bytes.Contains(stored, []byte(value)) {
		t.Errorf("the value came back byte for byte, which is what the comment used to claim:\n%s", stored)
	}
}

// TestUnknownKeysNeverReachTheSettingsPayload is the other half of keeping them:
// the page is handed the configuration, and a key this build does not understand
// may be a secret a later version keeps there. Nothing that is encoded from this
// configuration may carry it.
//
// What is asserted is json.Marshal of the configuration, and the encoding that
// the settings page actually goes through is the same encoder on the same value:
// the bootstrap answer is built with json.NewEncoder(w).Encode over a
// map[string]any holding pageConfig(cfg), which is this type. A page payload that
// cannot carry the keys through any of those is the property that matters, and it
// follows from the map being unexported: the json package encodes the exported
// fields alone.
func TestUnknownKeysNeverReachTheSettingsPayload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(futureShape), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.unknownKeys) == 0 {
		t.Fatal("the file has keys this build does not know, and none was kept")
	}

	// PageBase is what a settings request is decoded onto, so it is the copy that
	// reaches the page and the copy a page's save is written from.
	for name, value := range map[string]*Config{"the configuration": cfg, "PageBase": cfg.PageBase()} {
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("json.Marshal(%s): %v", name, err)
		}
		for _, key := range []string{"someFutureSetting", "futureCredential", "future-secret-value"} {
			if strings.Contains(string(encoded), key) {
				t.Errorf("%s carried %q into what the page is handed:\n%s", name, key, encoded)
			}
		}
		// The fields the page is meant to be given are still there: what is kept
		// out is the extra keys, not the settings.
		if !strings.Contains(string(encoded), `"rememberPassword"`) {
			t.Errorf("%s lost the settings the page needs:\n%s", name, encoded)
		}
	}
}

// TestASaveOfANewerFilesConfigurationIsRefused: the file is not this build's to
// write, and the refusal has to say so and say what to do about it. Reading and
// running it is what this build goes on doing; it is the write that is refused.
func TestASaveOfANewerFilesConfigurationIsRefused(t *testing.T) {
	for _, version := range []int{currentSchemaVersion + 1, currentSchemaVersion + 40} {
		path := filepath.Join(t.TempDir(), "config.json")
		body := fmt.Sprintf(`{"schemaVersion":%d,"rememberPassword":true}`, version)
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}

		cfg, err := LoadConfig(path)
		if err != nil {
			t.Fatalf("a newer file with nothing wrong in it must load: %v", err)
		}
		if cfg.SchemaVersion != version || !cfg.needsNewerBuild {
			t.Fatalf("schemaVersion=%d needsNewerBuild=%v, want %d/true", cfg.SchemaVersion, cfg.needsNewerBuild, version)
		}
		// Running with it is the point: the settings are read.
		if !cfg.RememberPassword {
			t.Error("the settings of the newer file were not read")
		}

		cfg.VerboseLog = false
		err = cfg.Save()
		if err == nil {
			t.Fatalf("a save of a version %d file was accepted", version)
		}
		message := err.Error()
		for _, want := range []string{"newer version", "schemaVersion", "update this program", "remove"} {
			if !strings.Contains(message, want) {
				t.Errorf("the refusal does not say %q, so it does not say what to do: %v", want, message)
			}
		}
		stored, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(stored) != body {
			t.Errorf("a refused save changed the file:\n--- before\n%s\n--- after\n%s", body, stored)
		}
	}
}

// TestAFileWithNoSchemaVersionIsThisVersion: every configuration written before
// the key existed is one of them, and it is read, run and written back as always.
func TestAFileWithNoSchemaVersionIsThisVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	body := `{"username":"s1234567","accountSuffix":"@zgyd"}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("a file with no schemaVersion must load: %v", err)
	}
	if cfg.SchemaVersion != currentSchemaVersion || cfg.needsNewerBuild {
		t.Fatalf("schemaVersion=%d needsNewerBuild=%v, want the current version and no refusal",
			cfg.SchemaVersion, cfg.needsNewerBuild)
	}
	if len(cfg.Accounts) != 1 || cfg.Accounts[0].Username != "s1234567" {
		t.Fatalf("the account of the older file was not read: %+v", cfg.Accounts)
	}
	if err := cfg.Save(); err != nil {
		t.Fatalf("a save of a file with no version must be accepted: %v", err)
	}
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := valueAt(t, stored, "schemaVersion"); got != float64(currentSchemaVersion) {
		t.Errorf("schemaVersion = %v, want %d", got, currentSchemaVersion)
	}
	if len(keysOf(t, stored)) == 0 {
		t.Fatal("nothing was written")
	}
}

// TestSchemaVersionsAtOrBelowThisBuildAreItsOwn covers the numbers that are not
// the current one: a version this build is newer than, and a file with a value
// no version was ever published as. All of them are read as the oldest shape this
// build knows, which is what loses nothing, and all of them are written.
func TestSchemaVersionsAtOrBelowThisBuildAreItsOwn(t *testing.T) {
	for _, body := range []string{
		`{"schemaVersion":1,"rememberPassword":true}`,
		`{"schemaVersion":0,"rememberPassword":true}`,
		`{"schemaVersion":-3,"rememberPassword":true}`,
	} {
		path := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadConfig(path)
		if err != nil {
			t.Fatalf("%s must load: %v", body, err)
		}
		if cfg.needsNewerBuild {
			t.Errorf("%s: this build refuses its own version", body)
		}
		if cfg.SchemaVersion != currentSchemaVersion {
			t.Errorf("%s: schemaVersion = %d, want the current version", body, cfg.SchemaVersion)
		}
		if err := cfg.Save(); err != nil {
			t.Errorf("%s must be written: %v", body, err)
		}
	}
}

// TestASchemaVersionThatIsNotANumberIsRefused: the key is read before anything
// else, and a value that is not a whole number says the file is not one this
// build can tell the age of. Writing it back could destroy a file belonging to a
// version that keeps something else under that name.
func TestASchemaVersionThatIsNotANumberIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"schemaVersion":"two"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(path); err == nil {
		t.Fatal("a file whose schemaVersion is not a number was accepted")
	} else if !strings.Contains(err.Error(), "schemaVersion") {
		t.Errorf("the refusal does not name the key: %v", err)
	}
}

// TestANewerFileWithAValueThisBuildCannotUseIsNotRewritten: the addresses are put
// back in memory, because a password goes to an address this build checked whatever
// version wrote the file, and the file itself is left exactly as it was. The error
// has to be readable as the case where the file is from a newer version, since the
// reader's next move is different from the one a plain invalid value calls for.
func TestANewerFileWithAValueThisBuildCannotUseIsNotRewritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	body := `{
  "schemaVersion": 9,
  "portalBaseUrl": "http://portal.example.edu/",
  "eportalUrl": "not an address at all",
  "accountPrefix": ",0,",
  "rememberPassword": true
}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadConfig(path)
	if err == nil {
		t.Fatal("a newer file with an address this build cannot use was accepted without a word")
	}
	message := err.Error()
	if !strings.Contains(message, "newer version") {
		t.Errorf("the error does not say the file is from a newer version, so it reads as a plain bad value: %v", message)
	}
	for _, want := range []string{"eportalUrl", "does not write the file"} {
		if !strings.Contains(message, want) {
			t.Errorf("the error does not say %q: %v", want, message)
		}
	}
	if strings.Contains(message, "put back to the defaults") {
		t.Errorf("a newer file is reported as if its values had been put back, which is the one thing this path does not do: %v", message)
	}
	// The password cannot go to an address this build did not check, so the values
	// it cannot use are its own defaults in memory.
	if cfg.EportalURL != defaultConfig().EportalURL {
		t.Errorf("EportalURL = %q in memory, want the address this build ships with", cfg.EportalURL)
	}
	// What the reader set in the newer version is untouched on disk.
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(stored) != body {
		t.Errorf("the file of the newer version was written:\n--- before\n%s\n--- after\n%s", body, stored)
	}
	// And a save, from the settings page or from --save, does not write it either.
	if err := cfg.Save(); err != nil {
		if !strings.Contains(err.Error(), "newer version") {
			t.Errorf("the save was refused for another reason: %v", err)
		}
	} else {
		t.Error("the configuration of a newer file was written back")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != body {
		t.Errorf("a save wrote the file of the newer version:\n--- before\n%s\n--- after\n%s", body, after)
	}
}

// TestAnUnusableProbeIsDroppedInMemory: probeUrls was the one value the load
// reported without touching, so the report said the values had been put back while
// they had not, and the list the program was given still held the address it had
// just called unusable. It is dropped now, and the error that says so is the one a
// caller can tell apart from every other way a load can fail.
func TestAnUnusableProbeIsDroppedInMemory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	body := `{
  "probeUrls": ["ftp://example.invalid/probe", "http://probe.example/"]
}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadConfig(path)
	if err == nil {
		t.Fatal("a configuration with a probe this build cannot use was accepted without a word")
	}
	if !errors.Is(err, ErrLoadedWithRepairs) {
		t.Errorf("the error cannot be read as the repaired load it is: %v", err)
	}
	if errors.Is(err, ErrNewerVersion) {
		t.Errorf("a file of this build's own version is reported as a newer one: %v", err)
	}
	if want := []string{"http://probe.example/"}; !reflect.DeepEqual(cfg.ProbeURLs, want) {
		t.Errorf("ProbeURLs = %v, want %v: the value that was reported is still in the list", cfg.ProbeURLs, want)
	}
	message := err.Error()
	for _, want := range []string{"probeUrls[0]", "ftp://example.invalid/probe", "in memory", "not changed"} {
		if !strings.Contains(message, want) {
			t.Errorf("the error does not say %q: %v", want, message)
		}
	}
	// What is said about the values and what was done to the file are two
	// different sentences now: nothing was put back in it, so nothing may be
	// reported as if it had been.
	if strings.Contains(message, "put back to the defaults") {
		t.Errorf("the repaired load still claims the file's values were put back: %v", message)
	}
	stored, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(stored) != body {
		t.Errorf("a load that repaired the configuration in memory wrote the file:\n--- before\n%s\n--- after\n%s", body, stored)
	}
}

// An empty probeUrls is the setting "nothing to probe", so a list whose every entry
// was unusable ends up empty instead of being filled in with the shipped probes:
// dropping a value is not the same as replacing it.
func TestDroppingEveryProbeLeavesNothingToProbe(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	body := `{"probeUrls": ["ftp://example.invalid/probe", "not an address at all"]}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadConfig(path)
	if err == nil {
		t.Fatal("a configuration whose probes are all unusable was accepted without a word")
	}
	if !errors.Is(err, ErrLoadedWithRepairs) {
		t.Errorf("the error cannot be read as the repaired load it is: %v", err)
	}
	if len(cfg.ProbeURLs) != 0 {
		t.Errorf("ProbeURLs = %v, want the empty list that means no probe is made", cfg.ProbeURLs)
	}
}

// A file from a newer version that also holds a value this build cannot use is both
// things at once, and a caller has to be able to read either reason off the one
// error: the value was repaired in memory, and the file is not this build's to write.
func TestANewerFileWithARepairCarriesBothReasons(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	body := `{
  "schemaVersion": 9,
  "probeUrls": ["ftp://example.invalid/probe"]
}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadConfig(path)
	if err == nil {
		t.Fatal("a newer file with a probe this build cannot use was accepted without a word")
	}
	if !errors.Is(err, ErrLoadedWithRepairs) {
		t.Errorf("the error does not say a value was repaired: %v", err)
	}
	if !errors.Is(err, ErrNewerVersion) {
		t.Errorf("the error does not say the file is from a newer version: %v", err)
	}
	if len(cfg.ProbeURLs) != 0 {
		t.Errorf("ProbeURLs = %v, want the unusable entry dropped", cfg.ProbeURLs)
	}
	// The repair is in memory only, and the write stays refused: one reason does
	// not buy the other one away.
	if saveErr := cfg.Save(); saveErr == nil {
		t.Fatal("a save was accepted over a file written by a newer version")
	} else if !errors.Is(saveErr, ErrNewerVersion) {
		t.Errorf("the save was refused for another reason: %v", saveErr)
	}
	stored, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(stored) != body {
		t.Errorf("the file of the newer version was written:\n--- before\n%s\n--- after\n%s", body, stored)
	}
}

// A file this build cannot read at all is not a repaired load: there is nothing in
// it that could be used, so a caller that goes on with what it could read must not
// take this one for that case.
func TestAFileThatCannotBeReadIsNotARepairedLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{\n  this is not JSON\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := LoadConfig(path)
	if err == nil {
		t.Fatal("a file that cannot be read was accepted")
	}
	if errors.Is(err, ErrLoadedWithRepairs) {
		t.Errorf("a file that cannot be read is reported as one repaired in memory: %v", err)
	}
}

// savedAfterLoad reads body as a configuration file, saves it the way the settings
// page does, and returns what the file holds afterwards with the configuration it
// was read into.
func savedAfterLoad(t *testing.T, body string) (string, *Config) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(stored), cfg
}

// spellingsOf returns the keys of data that are name whatever their case, so that a
// test can tell one key written once from one key written in two spellings.
func spellingsOf(t *testing.T, data []byte, name string) []string {
	t.Helper()
	found := make([]string, 0, 2)
	for key := range keysOf(t, data) {
		if strings.EqualFold(key, name) {
			found = append(found, key)
		}
	}
	return found
}

// The keys of the file are compared with the fields of the struct by name, and json
// reads a key that differs from a field only in case as that field: the value under
// Password is the password. The file must not also keep the text of that key, or
// rememberPassword=false would leave the password in the file it was told to keep it
// out of, under a spelling this build does read.
func TestAPasswordUnderACapitalisedKeyIsNotWrittenWhenItIsNotRemembered(t *testing.T) {
	for _, key := range []string{"Password", "PASSWORD"} {
		t.Run(key, func(t *testing.T) {
			body := fmt.Sprintf(`{"schemaVersion":1,"rememberPassword":false,%q:"LEAKME","accounts":[{"username":"s1"}]}`, key)
			stored, cfg := savedAfterLoad(t, body)
			if strings.Contains(stored, "LEAKME") {
				t.Errorf("the password was written back in the spelling of the file: %s", stored)
			}
			if found := spellingsOf(t, []byte(stored), "password"); len(found) != 0 {
				t.Errorf("the file has the keys %v, and rememberPassword is false: %s", found, stored)
			}
			if len(cfg.unknownKeys) != 0 {
				t.Errorf("unknownKeys = %v, want nothing: %s is the password field in another case", cfg.unknownKeys, key)
			}
		})
	}
}

// The same for the whole list: a key that differs from accounts only in case is the
// list, and its entries were read with the passwords that came with them. One key of
// that name is written, in the spelling of the field, and no password is left in the
// file.
func TestAnAccountsKeyInAnotherCaseIsNotWrittenBesideTheField(t *testing.T) {
	body := `{"schemaVersion":1,"rememberPassword":false,"Accounts":[{"username":"s1","password":"SECRET-A"}]}`
	stored, _ := savedAfterLoad(t, body)
	if strings.Contains(stored, "SECRET-A") {
		t.Errorf("the password of the list was written back in the spelling of the file: %s", stored)
	}
	if found := spellingsOf(t, []byte(stored), "accounts"); len(found) != 1 || found[0] != "accounts" {
		t.Errorf("the file has the keys %v, want exactly the one accounts: %s", found, stored)
	}
}

// Not only a secret: a key that differs from a field only in case gives way to the
// spelling of the field whatever it holds, because one file holding two keys of one
// meaning with different values says two things at once. The value that is written
// is the one json read, which for a key written twice is the last occurrence in the
// file.
func TestAKeyInAnotherCaseIsNotWrittenBesideItsField(t *testing.T) {
	cases := []struct{ name, body, want, dropped string }{
		{
			name:    "the spelling of the field last",
			body:    `{"schemaVersion":1,"PortalBaseUrl":"http://variant.example/","portalBaseUrl":"http://canonical.example/"}`,
			want:    "http://canonical.example/",
			dropped: "http://variant.example/",
		},
		{
			name:    "the other spelling last",
			body:    `{"schemaVersion":1,"portalBaseUrl":"http://canonical.example/","PortalBaseUrl":"http://variant.example/"}`,
			want:    "http://variant.example/",
			dropped: "http://canonical.example/",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			stored, _ := savedAfterLoad(t, c.body)
			if found := spellingsOf(t, []byte(stored), "portalBaseUrl"); len(found) != 1 || found[0] != "portalBaseUrl" {
				t.Errorf("the file has the keys %v, want exactly the one portalBaseUrl: %s", found, stored)
			}
			if got := valueAt(t, []byte(stored), "portalBaseUrl"); got != c.want {
				t.Errorf("portalBaseUrl = %v, want %v, the value of the last occurrence", got, c.want)
			}
			if strings.Contains(stored, c.dropped) {
				t.Errorf("the value under the other spelling is still in the file: %s", stored)
			}
		})
	}
}

// A field of the struct that holds nothing is still a key of the file: an empty value
// is what a save leaves out, and it is not a setting a later version put there.
// Reading it as one would write an empty copy of it back beside the field.
func TestAKeyOfAnEmptyFieldIsNotAnUnknownKey(t *testing.T) {
	body := `{"schemaVersion":1,"passwordFile":"","username":""}`
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if len(cfg.unknownKeys) != 0 {
		t.Errorf("unknownKeys = %v, want nothing: both keys are fields of the configuration", cfg.unknownKeys)
	}
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"passwordFile", "username"} {
		if found := spellingsOf(t, stored, name); len(found) != 0 {
			t.Errorf("%s was written back empty, want it left out like any empty field: %v in %s", name, found, stored)
		}
	}
}

// The other half of the same rule: a key this build has no field for is the reader's
// setting and is written back, so that a change to the way the keys of the struct are
// worked out cannot pass by dropping what it cannot place.
func TestAKeyThisBuildHasNoFieldForIsStillKept(t *testing.T) {
	body := `{"schemaVersion":1,"someFutureSetting":{"nested":[1,2]},"accounts":[{"username":"s1"}]}`
	stored, cfg := savedAfterLoad(t, body)
	if _, ok := cfg.unknownKeys["someFutureSetting"]; !ok {
		t.Fatalf("unknownKeys = %v, want someFutureSetting kept", cfg.unknownKeys)
	}
	got, ok := keysOf(t, []byte(stored))["someFutureSetting"]
	if !ok {
		t.Fatalf("the key was dropped by the save: %s", stored)
	}
	if !sameJSON(t, got, []byte(`{"nested":[1,2]}`)) {
		t.Errorf("someFutureSetting = %s, want the value of the file", got)
	}
}

// schemaVersion is a field of the configuration and this build writes it on every
// save, so it is not a key this build does not understand: a file it wrote, read
// back, has no unknown key at all.
func TestTheSchemaVersionIsNotAnUnknownKey(t *testing.T) {
	body := `{"rememberPassword":true,"accounts":[{"username":"s1"}]}`
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if _, ok := cfg.unknownKeys["schemaVersion"]; ok {
		t.Fatal("schemaVersion was kept as a key this build has no field for")
	}
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	again, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig after the save: %v", err)
	}
	if len(again.unknownKeys) != 0 {
		t.Errorf("a file this build wrote has the unknown keys %v", again.unknownKeys)
	}
}

// The set the keys of a file are compared with is the fields of the struct, taken
// from their json tags. A field added without a tag is a key the file has and this
// set would not, and every save would then copy it back as if a later version had
// put it there. This pins the set, so that adding such a field is seen.
func TestTheKeySetIsTheFieldsOfTheFile(t *testing.T) {
	want := []string{
		"accountPrefix", "accountSuffix", "accounts", "autoLogin", "campusCIDRs",
		"checkForUpdates",
		"checkIntervalSeconds", "checkInternet", "eportalUrl", "httpTimeoutSeconds",
		"jsVersion", "language", "logToFile", "offCampusCheckSeconds", "password",
		"passwordFile", "portalBaseUrl", "preferredMoveLimit", "probeUrls",
		"rememberPassword", "schemaVersion",
		"switchToPreferredService", "updateChannel", "username", "verboseLog",
	}
	if len(persistKeys) != len(want) {
		t.Fatalf("%d keys, want %d: %v", len(persistKeys), len(want), persistKeys)
	}
	for _, name := range want {
		if _, ok := persistKeys[name]; !ok {
			t.Errorf("%s is a key of the file and not in the set: %v", name, persistKeys)
		}
	}
}

// The rule the set of keys follows is exercised here against a type that has one
// field of each kind: a key of the file, one tagged "-", one with no tag at all and
// an unexported one. Config has no field of the last three kinds, so the rule would
// otherwise be a claim no run of the tests could contradict.
func TestTheKeySetLeavesOutWhatTheFileDoesNotHold(t *testing.T) {
	type shape struct {
		Named      string `json:"named"`
		Hidden     string `json:"-"`
		Untagged   string
		unexported string
	}
	got := keysOfType(reflect.TypeOf(shape{}))
	if len(got) != 1 {
		t.Fatalf("keys = %v, want only named", got)
	}
	if _, ok := got["named"]; !ok {
		t.Errorf("keys = %v, want named", got)
	}
}

// The question Save has to answer about the access list is whether the file could hold
// a secret, and it is asked of the configuration rather than of the text it just
// encoded: text only shows the field names this build knows. Each way a password
// reaches the file, and each way it does not, is one case here, and each case also
// checks that the answer is what marshal actually wrote.
func TestWhatCountsAsASecretInTheFile(t *testing.T) {
	written := Config{RememberPassword: true, Accounts: []Account{{Username: "s1234567", Password: "topsecret", ISPs: []string{""}}}}

	forgotten := Config{RememberPassword: false, Accounts: []Account{{Username: "s1234567", Password: "topsecret", ISPs: []string{""}}}}

	fromPasswordFile := Config{RememberPassword: true, Accounts: []Account{{
		Username: "s1234567", Password: "fromthefile", PasswordSource: SourceFile, ISPs: []string{""},
	}}}

	givenToThisRun := Config{RememberPassword: true, Accounts: []Account{{Username: "s1234567", Password: "foroncerun", ISPs: []string{""}}}}
	givenToThisRun.runSecrets = []string{"foroncerun"}

	noPassword := Config{RememberPassword: true, Accounts: []Account{{Username: "s1234567", ISPs: []string{""}}}}

	futureKey := Config{RememberPassword: false, Accounts: []Account{{Username: "s1234567", ISPs: []string{""}}}}
	futureKey.unknownKeys = map[string]json.RawMessage{"futureCredential": json.RawMessage(`"kept"`)}

	cases := []struct {
		name string
		cfg  *Config
		// secret is in the file exactly when the configuration is said to hold one.
		secret string
		want   bool
	}{
		{name: "a password that is written", cfg: &written, secret: "topsecret", want: true},
		{name: "a password rememberPassword says to leave out", cfg: &forgotten, secret: "topsecret", want: false},
		{name: "a password that came from the password file", cfg: &fromPasswordFile, secret: "fromthefile", want: false},
		{name: "a password given to this run alone", cfg: &givenToThisRun, secret: "foroncerun", want: false},
		{name: "no password at all", cfg: &noPassword, secret: "password", want: false},
		{name: "a key this build has no field for", cfg: &futureKey, secret: "futureCredential", want: true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.cfg.fileHoldsSecret(); got != c.want {
				t.Errorf("fileHoldsSecret() = %v, want %v", got, c.want)
			}
			text, err := c.cfg.marshal()
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if found := strings.Contains(string(text), c.secret); found != c.want {
				t.Errorf("%q is in the file: %v, while fileHoldsSecret said %v; the file is %s", c.secret, found, c.want, text)
			}
		})
	}
}

// A password of the versions before the list is a secret of the list by the time Save
// asks: migrate moves it there, and the predicate reads the list.
func TestALegacyPasswordCountsAsASecret(t *testing.T) {
	cfg := defaultConfig()
	cfg.Username = "s1234567"
	cfg.Password = "topsecret"
	cfg.RememberPassword = true
	cfg.normalize()
	if !cfg.fileHoldsSecret() {
		t.Error("a password of the versions before the list is not counted as a secret of the file")
	}
}

// A file that cannot be kept from the accounts on the machine is not written when it
// could hold a secret, and is written when it could not: a filesystem with no access
// lists would otherwise be unable to save any setting at all. The failure has to be
// injected, since the call never fails on this platform.
func TestASaveThatCannotRestrictTheFileHoldsBackOnlyASecret(t *testing.T) {
	restore := restrictToOwner
	defer func() { restrictToOwner = restore }()
	restrictToOwner = func(string) error { return errors.New("this filesystem holds no access lists") }

	path := filepath.Join(t.TempDir(), "config.json")
	// Nothing secret: the settings are saved.
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("a file with nothing secret in it was refused: %v", err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	// A password that would be written: nothing is written and the file that was
	// there stays as it was.
	cfg.Accounts = []Account{{Username: "s1234567", Password: "topsecret", ISPs: []string{""}}}
	cfg.RememberPassword = true
	if err := cfg.Save(); err == nil {
		t.Fatal("a file that would hold a password was written where every account can read it")
	} else if !strings.Contains(err.Error(), "access list") {
		t.Errorf("the refusal does not say what went wrong: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Error("the configuration on disk changed while the save was being refused")
	}

	// A key this build has no field for may hold what a later version keeps there, so
	// it is a secret for this decision even though no password would be written.
	cfg.RememberPassword = false
	cfg.unknownKeys = map[string]json.RawMessage{"futureCredential": json.RawMessage(`"kept"`)}
	if err := cfg.Save(); err == nil {
		t.Fatal("a file holding a key this build cannot read was written where every account can read it")
	}

	// With nothing secret left, the same configuration is saved.
	cfg.unknownKeys = nil
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
}

// A save that cannot put the keys this build has no field for back has to fail: the
// whole reason they are kept is that a save must not drop what a later version put in
// the file, and handing back the text without them is that drop with the save reported
// as done. Nothing reachable asks for it today — the text comes from MarshalIndent —
// so the failure is provoked at the function itself.
func TestKeysThatCannotBePutBackFailTheSave(t *testing.T) {
	unknown := map[string]json.RawMessage{"someFutureSetting": json.RawMessage(`{"nested":[1,2]}`)}
	data, err := mergeUnknownKeys([]byte(`{"accounts": [}`), unknown)
	if err == nil {
		t.Fatalf("the keys were reported as kept in %s", data)
	}
	if data != nil {
		t.Errorf("the unmerged text came back with the error: %s", data)
	}

	// Nothing to put back, nothing to fail: the text is the file, to the byte.
	text := []byte("{\n  \"a\": 1\n}\n")
	kept, err := mergeUnknownKeys(text, nil)
	if err != nil {
		t.Fatalf("mergeUnknownKeys with nothing to merge: %v", err)
	}
	if !bytes.Equal(kept, text) {
		t.Errorf("the text was rewritten with nothing to add: %q", kept)
	}
}

// TestTheSummaryNamesEverySettingTheCommandLineCanWrite keeps the line a person
// reads back in step with the settings they can set: a change nobody can read
// back is a change nobody can check.
func TestTheSummaryNamesEverySettingTheCommandLineCanWrite(t *testing.T) {
	cfg := defaultConfig()
	cfg.ProbeURLs = []string{"http://probe.example/generate_204", "http://other.example/"}
	cfg.PasswordFile = "/run/credentials/sdautologin/password"
	cfg.CheckForUpdates = true
	cfg.UpdateChannel = UpdateChannelPrerelease

	line := cfg.Summary()
	for _, want := range []string{
		`passwordFile="/run/credentials/sdautologin/password"`,
		`probes="http://probe.example/generate_204 http://other.example/"`,
		"checkForUpdates=true",
		`updateChannel="prerelease"`,
	} {
		if !strings.Contains(line, want) {
			t.Errorf("the summary does not say %s, so a setting written from the command line cannot be read back: %s", want, line)
		}
	}

	// An empty probe list is a real state (no probe is made), and it has to be
	// visible as one rather than as a missing field.
	cfg.ProbeURLs = nil
	if line := cfg.Summary(); !strings.Contains(line, `probes=""`) {
		t.Errorf("an empty probe list does not read as empty: %s", line)
	}
}

// The three settings the campus gate is decided by are settings of the file like
// any other: a value written there is read into the field and written back, and it
// is a key this build knows rather than one it keeps for a later version.
func TestTheGateSettingsAreReadFromTheFileAndWrittenBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	body := `{"accounts":[{"username":"s1234567","password":"p@ss","isps":[""]}],` +
		`"campusCIDRs":["10.9.0.0/16","fd00::/8"],` +
		`"offCampusCheckSeconds":900,"preferredMoveLimit":0}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if !slices.Equal(cfg.CampusCIDRs, []string{"10.9.0.0/16", "fd00::/8"}) {
		t.Errorf("CampusCIDRs = %q, want the two ranges the file names", cfg.CampusCIDRs)
	}
	if cfg.OffCampusCheckSeconds != 900 {
		t.Errorf("OffCampusCheckSeconds = %d, want 900", cfg.OffCampusCheckSeconds)
	}
	// 0 is a value of its own - no limit - and a load that read it as "not set"
	// would put the shipped count back.
	if cfg.PreferredMoveLimit != 0 {
		t.Errorf("PreferredMoveLimit = %d, want the 0 the file holds", cfg.PreferredMoveLimit)
	}
	if len(cfg.unknownKeys) != 0 {
		t.Errorf("a key this build has a field for was kept as an unknown one: %v", cfg.unknownKeys)
	}

	// The value goes back out through a save, which is what --save and the page do.
	cfg.OffCampusCheckSeconds = 1200
	cfg.PreferredMoveLimit = 5
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	again, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig after Save: %v", err)
	}
	if !slices.Equal(again.CampusCIDRs, []string{"10.9.0.0/16", "fd00::/8"}) {
		t.Errorf("the ranges did not survive a save: %q", again.CampusCIDRs)
	}
	if again.OffCampusCheckSeconds != 1200 || again.PreferredMoveLimit != 5 {
		t.Errorf("the two counts did not survive a save: offCampus=%d preferredMoveLimit=%d",
			again.OffCampusCheckSeconds, again.PreferredMoveLimit)
	}
}

// The off-campus wait starts at ten minutes and is held to the check interval's
// range: below it the wait is shorter than one round, and above it a value would
// wrap the time.Duration the loop builds from it.
func TestOffCampusCheckStartsAtTenMinutesAndIsHeldToTheRange(t *testing.T) {
	if got := defaultConfig().OffCampusCheckSeconds; got != 600 {
		t.Errorf("the shipped off-campus wait is %d, want 600", got)
	}

	for _, c := range []struct {
		what string
		in   int
		want int
	}{
		{"below the minimum", 1, minOffCampusCheckSeconds},
		{"zero, which a file without the key does not mean", 0, minOffCampusCheckSeconds},
		{"past the maximum", 1 << 30, maxOffCampusCheckSeconds},
		{"the minimum itself", minOffCampusCheckSeconds, minOffCampusCheckSeconds},
		{"the maximum itself", maxOffCampusCheckSeconds, maxOffCampusCheckSeconds},
	} {
		cfg := &Config{OffCampusCheckSeconds: c.in}
		cfg.normalize()
		if cfg.OffCampusCheckSeconds != c.want {
			t.Errorf("%s: OffCampusCheckSeconds = %d, want %d", c.what, cfg.OffCampusCheckSeconds, c.want)
		}
	}
}

// The move limit starts at three, and a count below zero is not read as "no limit":
// that is what 0 says, and a negative number asks for the opposite of it.
func TestThePreferredMoveLimitStartsAtThreeAndIsNeverNegative(t *testing.T) {
	if got := defaultConfig().PreferredMoveLimit; got != 3 {
		t.Errorf("the shipped move limit is %d, want 3", got)
	}
	for _, in := range []int{-1, -100} {
		cfg := &Config{PreferredMoveLimit: in}
		cfg.normalize()
		if cfg.PreferredMoveLimit != defaultPreferredMoveLimit {
			t.Errorf("normalize(%d) = %d, want the shipped default %d, not 0 which means no limit",
				in, cfg.PreferredMoveLimit, defaultPreferredMoveLimit)
		}
	}
	// 0 is not repaired: it is the value that says no limit.
	cfg := &Config{PreferredMoveLimit: 0}
	cfg.normalize()
	if cfg.PreferredMoveLimit != 0 {
		t.Errorf("the value that means no limit was changed to %d", cfg.PreferredMoveLimit)
	}
}

// The page is refused field by field for the two counts, so the reader is told
// which box is wrong rather than getting a whole save that failed.
func TestValidateNamesTheGateCountsItRefuses(t *testing.T) {
	base := func() *Config {
		cfg := defaultConfig()
		cfg.Accounts = []Account{{Username: "s1234567", Password: "p@ss", ISPs: []string{""}}}
		return cfg
	}

	if errs := base().Validate(); len(errs) != 0 {
		t.Fatalf("Validate() of the defaults = %v, want no errors", errs)
	}

	cfg := base()
	cfg.OffCampusCheckSeconds = minOffCampusCheckSeconds - 1
	errs := cfg.Validate()
	if errs["offCampusCheckSeconds"] != "err.offCampusTooSmall" {
		t.Errorf("a wait below the minimum was not refused: %v", errs)
	}

	cfg = base()
	cfg.PreferredMoveLimit = -1
	errs = cfg.Validate()
	if errs["preferredMoveLimit"] != "err.preferredMoveLimitInvalid" {
		t.Errorf("a count below zero was not refused: %v", errs)
	}

	// The two values that are settings rather than mistakes pass.
	cfg = base()
	cfg.PreferredMoveLimit = 0
	cfg.OffCampusCheckSeconds = minOffCampusCheckSeconds
	if errs := cfg.Validate(); len(errs) != 0 {
		t.Errorf("0 attempts (no limit) and the minimum wait were refused: %v", errs)
	}
}

// A range that is not a CIDR is refused rather than dropped, and it is refused by
// position so the message lands next to the row it is about. A blank row is not a
// range and is dropped before saving, the way a blank probe is.
func TestValidateRefusesARangeThatIsNotACIDR(t *testing.T) {
	cfg := defaultConfig()
	cfg.Accounts = []Account{{Username: "s1234567", Password: "p@ss", ISPs: []string{""}}}
	cfg.CampusCIDRs = []string{"10.9.0.0/16", "", "10.9.1.3", "nope", "fd00::/8", "10.9.0.0/33"}

	errs := cfg.Validate()

	for _, field := range []string{"campusCIDRs.2", "campusCIDRs.3", "campusCIDRs.5"} {
		if errs[field] != "err.cidrInvalid" {
			t.Errorf("%s was not refused: %v", field, errs)
		}
	}
	for _, field := range []string{"campusCIDRs.0", "campusCIDRs.1", "campusCIDRs.4"} {
		if _, ok := errs[field]; ok {
			t.Errorf("%s is a range or a blank row and was refused: %v", field, errs)
		}
	}
}

// Compaction is where a value can be lost without a word: it trims the rows and
// drops the empty ones, and keeps what Validate refuses, so the refusal is what
// the reader sees.
func TestCompactCIDRsKeepsWhatValidateRefuses(t *testing.T) {
	got := CompactCIDRs([]string{" 10.9.0.0/16 ", "", "not-a-cidr", "   "})
	want := []string{"10.9.0.0/16", "not-a-cidr"}
	if !slices.Equal(got, want) {
		t.Errorf("CompactCIDRs = %q, want %q", got, want)
	}
	if got := CompactCIDRs(nil); len(got) != 0 {
		t.Errorf("CompactCIDRs(nil) = %q, want an empty list the page can render", got)
	}
}

// A range a file holds and this build cannot read is reported by the load and left
// in the file's own terms: it is not one of the ranges in use, and the value the
// reader wrote is still there to be corrected.
func TestARangeThisBuildCannotReadIsReportedAndKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	body := `{"accounts":[{"username":"s1234567","password":"p@ss","isps":[""]}],` +
		`"campusCIDRs":["10.9.0.0/16","10.9.1.3"]}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadConfig(path)
	if err == nil {
		t.Fatal("a range that is not a CIDR was accepted in silence")
	}
	if !errors.Is(err, ErrLoadedWithRepairs) {
		t.Fatalf("the load did not report the range as one it cannot use: %v", err)
	}
	if !strings.Contains(err.Error(), "campusCIDRs[1]") || !strings.Contains(err.Error(), "10.9.1.3") {
		t.Errorf("the report does not name the range that is wrong: %v", err)
	}
	if !slices.Equal(cfg.CampusCIDRs, []string{"10.9.0.0/16", "10.9.1.3"}) {
		t.Errorf("CampusCIDRs = %q, want the values as they were written", cfg.CampusCIDRs)
	}
	// The ranges the criterion uses are the ones this build could read.
	networks := cfg.CampusNetworks()
	if len(networks) != 1 || networks[0].String() != "10.9.0.0/16" {
		t.Errorf("CampusNetworks = %v, want the one range that could be read", networks)
	}
}

// CampusNetworks is the list the gate compares an address against, in the order
// the file writes it. No ranges at all is the criterion without them, which is a
// nil answer rather than an empty one that reads like a mistake.
func TestCampusNetworksNamesTheRangesInTheOrderTheyAreWritten(t *testing.T) {
	cfg := defaultConfig()
	if got := cfg.CampusNetworks(); got != nil {
		t.Errorf("CampusNetworks of a configuration with no ranges = %v, want nil", got)
	}

	cfg.CampusCIDRs = []string{"fd00::/8", "10.9.0.0/16"}
	got := make([]string, 0, 2)
	for _, network := range cfg.CampusNetworks() {
		got = append(got, network.String())
	}
	if !slices.Equal(got, []string{"fd00::/8", "10.9.0.0/16"}) {
		t.Errorf("CampusNetworks = %q, want the ranges in the order they are written", got)
	}
}

// A setting the command line writes has to be readable back, which is what the
// summary line is for.
func TestTheSummaryNamesTheGateSettings(t *testing.T) {
	cfg := defaultConfig()
	cfg.CampusCIDRs = []string{"10.9.0.0/16"}

	line := cfg.Summary()
	for _, want := range []string{"offCampusCheck=600s", "preferredMoveLimit=3", `campusCIDRs="10.9.0.0/16"`} {
		if !strings.Contains(line, want) {
			t.Errorf("the summary does not say %s: %s", want, line)
		}
	}

	cfg.CampusCIDRs = nil
	if line := cfg.Summary(); !strings.Contains(line, `campusCIDRs=""`) {
		t.Errorf("a configuration with no range does not read as having none: %s", line)
	}
}

// The upper end of each range is refused as well, and refused rather than repaired
// by the save: normalize replaces a value this program cannot use, so a save that let
// one through answered with a success and wrote a number nobody had typed. The audit's
// own example is 999999 seconds for the interval, which used to be stored as 86400.
func TestValidateRefusesANumberAboveItsRange(t *testing.T) {
	base := func() *Config {
		cfg := defaultConfig()
		cfg.Accounts = []Account{{Username: "s1234567", Password: "p@ss", ISPs: []string{""}}}
		return cfg
	}

	// The value the audit measured, and the bound itself one past each end.
	for _, tc := range []struct {
		field string
		value int
		key   string
	}{
		{"checkIntervalSeconds", 999999, "err.intervalTooLarge"},
		{"checkIntervalSeconds", maxCheckIntervalSeconds + 1, "err.intervalTooLarge"},
		{"httpTimeoutSeconds", maxHTTPTimeoutSeconds + 1, "err.timeoutTooLarge"},
		{"offCampusCheckSeconds", maxOffCampusCheckSeconds + 1, "err.offCampusTooLarge"},
	} {
		cfg := base()
		switch tc.field {
		case "checkIntervalSeconds":
			cfg.CheckIntervalSeconds = tc.value
		case "httpTimeoutSeconds":
			cfg.HTTPTimeoutSeconds = tc.value
		case "offCampusCheckSeconds":
			cfg.OffCampusCheckSeconds = tc.value
		}
		if got := cfg.Validate()[tc.field]; got != tc.key {
			t.Errorf("%s=%d = %q, want %q", tc.field, tc.value, got, tc.key)
		}
	}

	// The largest value each range allows is inside it: the refusal is the bound one
	// past the end, not the bound itself.
	cfg := base()
	cfg.CheckIntervalSeconds = maxCheckIntervalSeconds
	cfg.HTTPTimeoutSeconds = maxHTTPTimeoutSeconds
	cfg.OffCampusCheckSeconds = maxOffCampusCheckSeconds
	if errs := cfg.Validate(); len(errs) != 0 {
		t.Errorf("the largest values of the three ranges were refused: %v", errs)
	}
}

// A fresh file says "no campus ranges" the way a save from the page does and not as
// null: one fact in two spellings is a difference a reader has to interpret, and the
// file is where it showed.
func TestAFreshFileWritesTheEmptyRangeListAndNotNull(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	assertEmptyRangeList(t, path)
	if cfg.CampusCIDRs == nil {
		t.Error("a fresh configuration has nil ranges, which is the spelling the file must not carry")
	}

	// A save that dropped every row is the same fact and gets the same spelling, which
	// is also the one the page's save writes: CompactCIDRs always answers a list.
	cfg.CampusCIDRs = nil
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	assertEmptyRangeList(t, path)
}

// assertEmptyRangeList holds the file to the one spelling of "no ranges".
func assertEmptyRangeList(t *testing.T, path string) {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the file back: %v", err)
	}
	if strings.Contains(string(data), `"campusCIDRs": null`) {
		t.Errorf("the file spells no ranges as null: %s", data)
	}
	if !strings.Contains(string(data), `"campusCIDRs": []`) {
		t.Errorf("the file does not spell no ranges as the empty list: %s", data)
	}
}

// The line a run with no ranges says once, at the start: the campus test is the portal
// answering and nothing else, which is the half of the criterion the reader would
// otherwise have to measure. A configuration with a range has nothing to say here.
func TestCampusRangeNoticeNamesWhatAnEmptyRangeListMeans(t *testing.T) {
	for _, list := range [][]string{nil, {}, {"  ", ""}} {
		notice := (&Config{CampusCIDRs: list}).CampusRangeNotice()
		if !strings.Contains(notice, "campusCIDRs is empty") {
			t.Errorf("the notice for %q does not name the empty list: %q", list, notice)
		}
		if !strings.Contains(notice, "the portal answering is the whole campus test") {
			t.Errorf("the notice for %q does not say what the criterion has become: %q", list, notice)
		}
	}

	for _, list := range [][]string{{"10.9.0.0/16"}, {" 10.9.0.0/16 ", "fd00::/8"}} {
		if notice := (&Config{CampusCIDRs: list}).CampusRangeNotice(); notice != "" {
			t.Errorf("a configuration with the ranges %q still says %q", list, notice)
		}
	}
}
