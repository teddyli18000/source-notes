package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"sdautologin/internal/app"
	"sdautologin/internal/config"
	"sdautologin/internal/platform"
	"sdautologin/internal/portal"
	"sdautologin/internal/update"
)

func TestParseOptionsAcceptsBothForms(t *testing.T) {
	forms := [][]string{
		{"--username=s1234567", "--password=p@ss", "--isp=@zgyd"},
		{"--username", "s1234567", "--password", "p@ss", "--isp", "@zgyd"},
	}

	for _, args := range forms {
		opts, rest, err := parseOptions(args)
		if err != nil {
			t.Fatalf("parseOptions(%v): %v", args, err)
		}
		if len(rest) != 0 {
			t.Errorf("parseOptions(%v) left %v over", args, rest)
		}
		if opts.username == nil || *opts.username != "s1234567" {
			t.Errorf("parseOptions(%v) username = %v", args, opts.username)
		}
		if opts.password == nil || *opts.password != "p@ss" {
			t.Errorf("parseOptions(%v) password = %v", args, opts.password)
		}
		if opts.isp == nil || *opts.isp != "@zgyd" {
			t.Errorf("parseOptions(%v) isp = %v", args, opts.isp)
		}
		if !opts.given() {
			t.Errorf("parseOptions(%v) reported nothing as given", args)
		}
	}
}

func TestParseOptionsAcceptsThePasswordFileInBothForms(t *testing.T) {
	for _, args := range [][]string{
		{"--password-file=/etc/sdautologin/secret"},
		{"--password-file", "/etc/sdautologin/secret"},
	} {
		opts, rest, err := parseOptions(args)
		if err != nil {
			t.Fatalf("parseOptions(%v): %v", args, err)
		}
		if len(rest) != 0 {
			t.Errorf("parseOptions(%v) left %v over", args, rest)
		}
		if opts.passwordFile == nil || *opts.passwordFile != "/etc/sdautologin/secret" {
			t.Errorf("parseOptions(%v) passwordFile = %v", args, opts.passwordFile)
		}
		if !opts.given() {
			t.Errorf("parseOptions(%v) reported nothing as given", args)
		}
	}
}

func TestParseOptionsLeavesTheOtherArgumentsAlone(t *testing.T) {
	opts, rest, err := parseOptions([]string{"--show", "--username=s1234567", "extra"})
	if err != nil {
		t.Fatalf("parseOptions: %v", err)
	}

	if len(rest) != 2 || rest[0] != "--show" || rest[1] != "extra" {
		t.Errorf("rest = %v, want the arguments that are not options", rest)
	}
	if opts.username == nil || *opts.username != "s1234567" {
		t.Errorf("username = %v", opts.username)
	}
}

func TestParseOptionsRejectsAnUnknownOption(t *testing.T) {
	// A misspelled option has to fail, so a monitoring script that writes
	// --jason gets an error and no status report.
	for _, args := range [][]string{
		{"--jason"},
		{"--username=s1234567", "--savee"},
		{"-save"},
		{"status", "--jason"},
		{"--home=/var/lib/sdautologin", "--setings=127.0.0.1:8088"},
	} {
		if _, _, err := parseOptions(args); err == nil {
			t.Errorf("parseOptions(%v) accepted an option it does not define", args)
		}
	}
}

func TestParseOptionsKeepsTheShortcutsAndTheConfigFlag(t *testing.T) {
	// What begins with a dash without being an option belongs to the caller: the
	// shortcuts and the flag of the config command. The program reads those out of
	// what is left, and none of them may be mistaken for a typo.
	for _, args := range [][]string{
		{"-cli"}, {"--cli"}, {"-daemon"}, {"--daemon"}, {"-headless"},
		{"-h"}, {"--help"}, {"-help"}, {"-v"}, {"--version"},
		{"-test-login"}, {"--test-login"},
		{"config", "--show"}, {"config", "-show"},
	} {
		opts, rest, err := parseOptions(args)
		if err != nil {
			t.Errorf("parseOptions(%v): %v", args, err)
			continue
		}
		if len(rest) != len(args) {
			t.Errorf("parseOptions(%v) left %v over, want the arguments handed back", args, rest)
		}
		if !emptyOptions(opts) {
			t.Errorf("parseOptions(%v) read an option out of %v", args, rest)
		}
	}
}

// emptyOptions reports whether the arguments carried no option.
func emptyOptions(o options) bool {
	return o.home == nil && o.username == nil && o.password == nil && o.isp == nil &&
		len(o.accounts) == 0 && o.settings == nil && o.app == nil &&
		!o.save && !o.json && !o.noLog
}

func TestParseOptionsRejectsAMissingValue(t *testing.T) {
	for _, args := range [][]string{{"--password"}, {"--username", "--isp"}} {
		if _, _, err := parseOptions(args); err == nil {
			t.Errorf("parseOptions(%v) accepted an option without a value", args)
		}
	}
}

func TestParseOptionsAcceptsAValueThatLooksLikeADash(t *testing.T) {
	// A password may well start with a dash. Only the option names this program
	// defines are treated as a value that was forgotten.
	opts, _, err := parseOptions([]string{"--password", "--not-an-option"})
	if err != nil {
		t.Fatalf("parseOptions: %v", err)
	}

	if opts.password == nil || *opts.password != "--not-an-option" {
		t.Errorf("password = %v", opts.password)
	}
}

func TestParseOptionsTakesTheOptionsThatHaveNoValue(t *testing.T) {
	// --save takes no value, so it is recorded on its own and leaves no stray
	// argument behind.
	opts, rest, err := parseOptions([]string{"--username=u", "--save"})
	if err != nil {
		t.Fatalf("parseOptions: %v", err)
	}
	if !opts.save {
		t.Error("--save was not recorded")
	}
	if opts.username == nil || *opts.username != "u" {
		t.Errorf("username = %v", opts.username)
	}
	if len(rest) != 0 {
		t.Errorf("rest = %v, want nothing left over", rest)
	}

	if alone, _, err := parseOptions([]string{"--save"}); err != nil || !alone.save {
		t.Errorf("parseOptions([--save]) = %v, %v", alone, err)
	}
}

func TestParseOptionsSilencesTheLogFile(t *testing.T) {
	// --no-log takes no value, belongs to no command in particular, and a machine
	// with a small flash passes it on every start.
	opts, rest, err := parseOptions([]string{"run", "--home=/etc/sdautologin", "--no-log"})
	if err != nil {
		t.Fatalf("parseOptions: %v", err)
	}
	if !opts.noLog {
		t.Error("--no-log was not recorded")
	}
	if len(rest) != 1 || rest[0] != "run" {
		t.Errorf("rest = %v, want the command left alone", rest)
	}
	if !opts.given() {
		t.Error("--no-log is a value that was given, so --save writes it down")
	}
	if opts.accountGiven() {
		t.Error("--no-log is not an account value, so the reminder about --save is not for it")
	}

	cfg := &config.Config{LogToFile: true}
	opts.applyTo(cfg)
	if cfg.LogToFile {
		t.Error("--no-log did not turn the log file off")
	}
}

func TestParseOptionsKeepsAnExplicitlyEmptyValue(t *testing.T) {
	// An empty suffix asks for the campus network itself: it has no operator
	// suffix, and leaving the option out would keep the configured one.
	opts, _, err := parseOptions([]string{"--isp="})
	if err != nil {
		t.Fatalf("parseOptions: %v", err)
	}

	if opts.isp == nil {
		t.Fatal("isp was not recorded")
	}
	if *opts.isp != "" {
		t.Errorf("isp = %q, want an empty value", *opts.isp)
	}
	if !opts.given() {
		t.Error("an explicitly empty value still counts as given")
	}
}

func TestParseOptionsReportsNothingForNoOptions(t *testing.T) {
	t.Setenv("CREDENTIALS_DIRECTORY", "")
	var opts options
	if opts.given() {
		t.Error("empty options must not count as given")
	}
}

func TestApplyToOnlyChangesWhatWasGiven(t *testing.T) {
	// An option that was not given leaves the entry alone, so one secret can be
	// passed without repeating the rest.
	cfg := &config.Config{Accounts: []config.Account{
		{Username: "old", Password: "old", ISPs: []string{"@cucc"}},
	}}
	password := "new"

	if err := (options{password: &password}).applyTo(cfg); err != nil {
		t.Fatal(err)
	}

	if len(cfg.Accounts) != 1 {
		t.Fatalf("Accounts = %+v, want the one entry", cfg.Accounts)
	}
	entry := cfg.Accounts[0]
	if entry.Password != "new" {
		t.Errorf("Password = %q, want the override", entry.Password)
	}
	if entry.Username != "old" || len(entry.ISPs) != 1 || entry.ISPs[0] != "@cucc" {
		t.Errorf("an option that was not given changed the entry: %+v", entry)
	}
}

// writeSecret leaves a password in a file of its own, the way a service or a
// script hands one over.
func writeSecret(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "portal-password")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A password read from a file is the form a service uses: a process's command line
// is readable by every user that can see the process list, and the configuration
// file is the file the secret is kept out of.
func TestApplyToReadsThePasswordFromAFile(t *testing.T) {
	path := writeSecret(t, "fromthefile\n")
	cfg := &config.Config{Accounts: []config.Account{
		{Username: "s1234567", Password: "stale", ISPs: []string{"@zgyd"}},
	}}

	if err := (options{passwordFile: &path}).applyTo(cfg); err != nil {
		t.Fatalf("applyTo: %v", err)
	}

	entry := cfg.Accounts[0]
	if entry.Password != "fromthefile" {
		t.Errorf("Password = %q, want the one in the file", entry.Password)
	}
	if entry.Username != "s1234567" || len(entry.ISPs) != 1 || entry.ISPs[0] != "@zgyd" {
		t.Errorf("the entry was changed beyond its password: %+v", entry)
	}
}

// systemd hands a LoadCredential secret to the one service that asked for it,
// through a directory no other process on the machine can read, so a unit can
// keep the password out of every file the program writes.
func TestApplyToTakesThePasswordSystemdHandedOver(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, credentialName), []byte("fromsystemd\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREDENTIALS_DIRECTORY", dir)

	cfg := &config.Config{Accounts: []config.Account{
		{Username: "s1234567", Password: "stale", ISPs: []string{""}},
	}}
	if err := (options{}).applyTo(cfg); err != nil {
		t.Fatalf("applyTo: %v", err)
	}

	if got := cfg.Accounts[0].Password; got != "fromsystemd" {
		t.Errorf("Password = %q, want the credential", got)
	}
}

func TestARunWithoutACredentialKeepsTheConfiguredPassword(t *testing.T) {
	t.Setenv("CREDENTIALS_DIRECTORY", t.TempDir())
	cfg := &config.Config{Accounts: []config.Account{
		{Username: "s1234567", Password: "stored", ISPs: []string{""}},
	}}

	if err := (options{}).applyTo(cfg); err != nil {
		t.Fatalf("applyTo: %v", err)
	}
	if got := cfg.Accounts[0].Password; got != "stored" {
		t.Errorf("Password = %q, want the configured one", got)
	}
}

func TestACommandLinePasswordWinsOverACredential(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, credentialName), []byte("fromsystemd\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREDENTIALS_DIRECTORY", dir)

	password := "fromthecommandline"
	cfg := &config.Config{Accounts: []config.Account{{Username: "s1234567", ISPs: []string{""}}}}
	if err := (options{password: &password}).applyTo(cfg); err != nil {
		t.Fatalf("applyTo: %v", err)
	}
	if got := cfg.Accounts[0].Password; got != password {
		t.Errorf("Password = %q, want the one that was named", got)
	}
}

// A unit that hands the secret over names no account on its command line, so the
// credential is the only thing this run was given and the options have to be
// applied for it to be read.
func TestARunWithACredentialHasSomethingToApply(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, credentialName), []byte("fromsystemd\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREDENTIALS_DIRECTORY", dir)

	var opts options
	if !opts.given() {
		t.Error("the credential was not taken for something to apply")
	}
	if opts.accountGiven() {
		t.Error("the credential is not an account option, so the reminder about --save is not for it")
	}
}

// The whole way in, not applyTo alone: loadForCLI decides whether the options are
// applied, and a real start has to end up with the password the service manager
// handed over.
func TestLoadForCLITakesThePasswordSystemdHandedOver(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, credentialName), []byte("fromsystemd\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREDENTIALS_DIRECTORY", dir)

	// The account is written down without a password: the secret is handed over
	// separately.
	appDir := t.TempDir()
	stored, err := config.LoadConfig(filepath.Join(appDir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	stored.Accounts = []config.Account{{Username: "s1234567", ISPs: []string{""}}}
	if err := stored.Save(); err != nil {
		t.Fatal(err)
	}

	cfg, ok := loadForCLI(appDir, options{})
	if !ok {
		t.Fatal("a run that was handed a credential was refused")
	}
	if cfg.Accounts[0].Password != "fromsystemd" {
		t.Errorf("Password = %q, want the credential", cfg.Accounts[0].Password)
	}
	if !cfg.Configured() {
		t.Error("the run was left with nothing to sign in with")
	}
}

// An account named without a service type is the campus network and has to be
// usable as it stands: a run given this is not saved, so it never passes through
// the normalization that fills the service type in.
func TestAnAccountWithoutAServiceTypeCanSignIn(t *testing.T) {
	appDir := t.TempDir()
	cfg, ok := loadForCLI(appDir, options{accounts: []string{"s1234567:topsecret"}})
	if !ok {
		t.Fatal("the run was refused")
	}
	if !cfg.Configured() {
		t.Fatalf("the run has nothing to sign in with: %+v", cfg.Accounts)
	}
	attempts := cfg.Attempts()
	if len(attempts) != 1 {
		t.Fatalf("Attempts = %+v, want the one entry", attempts)
	}
	if attempts[0].Username != "s1234567" || attempts[0].ISP != "" {
		t.Errorf("the attempt is %+v, want the campus network", attempts[0])
	}
}

// A password on its own says nothing about the rest of the list, so the entries
// after the first are left where they are.
func TestAPasswordAloneLeavesTheRestOfTheListAlone(t *testing.T) {
	password := "onlythis"
	cfg := &config.Config{Accounts: []config.Account{
		{Username: "first", Password: "one", ISPs: []string{""}},
		{Username: "second", Password: "two", ISPs: []string{"@cucc"}},
	}}

	if err := (options{password: &password}).applyTo(cfg); err != nil {
		t.Fatalf("applyTo: %v", err)
	}
	if len(cfg.Accounts) != 2 {
		t.Fatalf("Accounts = %+v, want the list to be left as it was", cfg.Accounts)
	}
	if cfg.Accounts[0].Username != "first" || cfg.Accounts[0].Password != password {
		t.Errorf("the first entry = %+v, want it with the password that was named", cfg.Accounts[0])
	}
	if cfg.Accounts[1].Password != "two" {
		t.Errorf("the second entry = %+v, want it untouched", cfg.Accounts[1])
	}
}

// --save writes down what was named, and the setting that says whether passwords
// are kept in the file follows the secret this run holds: a password given on the
// command line is one, and writing it down is what --save is for. A password file
// names a path and holds no secret of its own: it leaves a configuration that says
// "not kept in the file" saying so.
func TestSavingRemembersThePasswordOnlyWhenTheRunWasGivenOne(t *testing.T) {
	t.Run("a password file leaves the setting as it was", func(t *testing.T) {
		secret := writeSecret(t, "fromthefile\n")

		appDir := t.TempDir()
		path := filepath.Join(appDir, "config.json")
		stored, err := config.LoadConfig(path)
		if err != nil {
			t.Fatal(err)
		}
		stored.Accounts = []config.Account{{Username: "s1234567", ISPs: []string{""}}}
		stored.RememberPassword = false
		if err := stored.Save(); err != nil {
			t.Fatal(err)
		}

		var ok bool
		_, stderr := captureOutput(t, func() {
			_, ok = loadForCLI(appDir, options{passwordFile: &secret, save: true})
		})
		if !ok {
			t.Fatal("the run was refused")
		}

		written, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(written), "fromthefile") {
			t.Errorf("--password-file --save wrote the secret into the configuration file, which is the one thing the file was named to keep it out of:\n%s", written)
		}
		// What the file records is read back rather than searched for as text: on
		// Windows the path is a name like C:\Users\... and JSON writes each
		// backslash twice, so a search for the path as it stands on disk would
		// report it missing while it is there.
		var recorded struct {
			PasswordFile string `json:"passwordFile"`
		}
		if err := json.Unmarshal(written, &recorded); err != nil {
			t.Fatalf("the configuration file must stay valid JSON: %v", err)
		}
		if recorded.PasswordFile != secret {
			t.Errorf("the password file recorded is %q, want %q:\n%s", recorded.PasswordFile, secret, written)
		}

		reread, err := config.LoadConfig(path)
		if err != nil {
			t.Fatal(err)
		}
		if reread.RememberPassword {
			t.Errorf("--password-file --save turned rememberPassword on, want the false the file held left alone: this run wrote a path and no secret, and the setting was somebody's deliberate choice")
		}
		if strings.Contains(stderr, "rememberPassword") {
			t.Errorf("--password-file --save announced a change of rememberPassword that it did not make:\n%s", stderr)
		}
		if len(reread.Accounts) != 1 || reread.Accounts[0].Password != "fromthefile" {
			t.Errorf("Accounts = %+v, want the password read back out of the file", reread.Accounts)
		}
		if got := reread.Accounts[0].PasswordSource; got != config.SourceFile {
			t.Errorf("PasswordSource = %q, want %q", got, config.SourceFile)
		}
		if !reread.Configured() {
			t.Error("the saved configuration has nothing to sign in with")
		}
	})

	t.Run("a password on the command line turns it on and says so", func(t *testing.T) {
		password := "fromthecommandline"

		appDir := t.TempDir()
		path := filepath.Join(appDir, "config.json")
		stored, err := config.LoadConfig(path)
		if err != nil {
			t.Fatal(err)
		}
		stored.Accounts = []config.Account{{Username: "s1234567", ISPs: []string{""}}}
		stored.RememberPassword = false
		if err := stored.Save(); err != nil {
			t.Fatal(err)
		}

		var ok bool
		_, stderr := captureOutput(t, func() {
			_, ok = loadForCLI(appDir, options{password: &password, save: true})
		})
		if !ok {
			t.Fatal("the run was refused")
		}

		written, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(written), password) {
			t.Errorf("--password --save left the password out of the configuration file, which is what it was asked to write:\n%s", written)
		}
		reread, err := config.LoadConfig(path)
		if err != nil {
			t.Fatal(err)
		}
		if !reread.RememberPassword {
			t.Error("--password --save wrote the password into the file and left rememberPassword off, so the next save drops it again")
		}
		if len(reread.Accounts) != 1 || reread.Accounts[0].Password != password {
			t.Errorf("Accounts = %+v, want the password that was given", reread.Accounts)
		}
		if !strings.Contains(stderr, "rememberPassword is now on") {
			t.Errorf("--password --save overruled the setting without saying so:\n%s", stderr)
		}
	})
}

func TestTwoPasswordsAreRefused(t *testing.T) {
	path := writeSecret(t, "fromthefile\n")
	password := "fromthecommandline"
	cfg := &config.Config{Accounts: []config.Account{
		{Username: "s1234567", Password: "stale", ISPs: []string{""}},
	}}

	if err := (options{password: &password, passwordFile: &path}).applyTo(cfg); err == nil {
		t.Error("two sources for one password were accepted")
	}
	if got := cfg.Accounts[0].Password; got != "stale" {
		t.Errorf("a run that was refused changed the entry: %q", got)
	}
}

// --account carries the password in the entry itself, so a password read from a
// file has nowhere to go and is refused.
func TestAnAccountWithAFilePasswordIsRefused(t *testing.T) {
	path := writeSecret(t, "fromthefile\n")
	cfg := &config.Config{}

	if err := (options{accounts: []string{"first:one"}, passwordFile: &path}).applyTo(cfg); err == nil {
		t.Error("--account was combined with a password from a file")
	}
}

func TestApplyToSetsEverythingThatWasGiven(t *testing.T) {
	cfg := &config.Config{AccountPrefix: ",0,"}
	username, password, isp := "s1234567", "p@ss", "@zgyd"

	if err := (options{username: &username, password: &password, isp: &isp}).applyTo(cfg); err != nil {
		t.Fatal(err)
	}

	if len(cfg.Accounts) != 1 {
		t.Fatalf("Accounts = %+v, want a single entry", cfg.Accounts)
	}
	entry := cfg.Accounts[0]
	if entry.Username != username || entry.Password != password {
		t.Errorf("entry = %+v", entry)
	}
	if len(entry.ISPs) != 1 || entry.ISPs[0] != isp {
		t.Errorf("ISPs = %v, want the service that was given", entry.ISPs)
	}
	if got := cfg.Account(username, isp); got != ",0,s1234567@zgyd" {
		t.Errorf("Account() = %q, want the overridden account", got)
	}
}

func TestApplyToReplacesTheListWithTheAccountsGiven(t *testing.T) {
	// A provisioning script names the accounts to use, in the order it names them,
	// and that list replaces whatever the file held.
	cfg := &config.Config{Accounts: []config.Account{
		{Username: "stale", Password: "stale", ISPs: []string{""}},
	}}
	opts := options{accounts: []string{"first:one@zgyd", "second:two@cucc+zgyd", "third:three"}}

	if err := opts.applyTo(cfg); err != nil {
		t.Fatal(err)
	}

	if len(cfg.Accounts) != 3 {
		t.Fatalf("Accounts = %+v, want the three that were given", cfg.Accounts)
	}
	if cfg.Accounts[0].Username != "first" || cfg.Accounts[0].Password != "one" {
		t.Errorf("the first entry is %+v", cfg.Accounts[0])
	}
	if got := cfg.Accounts[0].ISPs; len(got) != 1 || got[0] != "@zgyd" {
		t.Errorf("ISPs = %v, want the one service type", got)
	}
	// The order of the service types is the order they are tried in, so the
	// order they were written in has to survive.
	if got := cfg.Accounts[1].ISPs; len(got) != 2 || got[0] != "@cucc" || got[1] != "@zgyd" {
		t.Errorf("ISPs = %v, want both service types in the order they were given", got)
	}
	// No service type is the campus network, and the suffix is filled in here: a
	// run without --save skips the normalization that would supply it.
	if got := cfg.Accounts[2].ISPs; len(got) != 1 || got[0] != "" {
		t.Errorf("ISPs = %v, want the campus network for the entry that named no service", got)
	}
}

func TestParseAccount(t *testing.T) {
	cases := []struct {
		raw      string
		username string
		password string
		isps     []string
	}{
		// Naming no service is the campus network itself, written as an empty
		// suffix. An entry with no suffix cannot be submitted.
		{"s1234567:simple", "s1234567", "simple", []string{""}},
		{"s1234567:simple@zgyd", "s1234567", "simple", []string{"@zgyd"}},
		{"s1234567:simple@zgyd+cucc", "s1234567", "simple", []string{"@zgyd", "@cucc"}},
		// An empty element in front is the campus network itself, the way to name
		// it when another service type is to be tried after it.
		{"s1234567:simple@+zgyd", "s1234567", "simple", []string{"", "@zgyd"}},
		{"s1234567:@zgyd", "s1234567", "", []string{"@zgyd"}},
		{"s1234567:p:with:colons@zgyd", "s1234567", "p:with:colons", []string{"@zgyd"}},
		{"  s1234567  :simple", "s1234567", "simple", []string{""}},
	}
	for _, c := range cases {
		entry, err := parseAccount(c.raw)
		if err != nil {
			t.Errorf("parseAccount(%q): %v", c.raw, err)
			continue
		}
		if entry.Username != c.username || entry.Password != c.password {
			t.Errorf("parseAccount(%q) = %q/%q, want %q/%q",
				c.raw, entry.Username, entry.Password, c.username, c.password)
		}
		if len(entry.ISPs) != len(c.isps) {
			t.Errorf("parseAccount(%q) ISPs = %v, want %v", c.raw, entry.ISPs, c.isps)
			continue
		}
		for i := range c.isps {
			if entry.ISPs[i] != c.isps[i] {
				t.Errorf("parseAccount(%q) ISPs = %v, want %v", c.raw, entry.ISPs, c.isps)
			}
		}
	}

	// A value that names no account is refused, and so is one with two @ in it:
	// the second @ cannot be told apart from a password that holds one. The
	// message never repeats the value, since it holds the password.
	for _, bad := range []string{
		"", "s1234567", ":hunter2", "   :hunter2",
		"s1234567:hunter2@zgyd@cucc", "s1234567:@zgyd@cucc",
	} {
		_, err := parseAccount(bad)
		if err == nil {
			t.Errorf("parseAccount(%q) accepted a value it cannot read", bad)
			continue
		}
		if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("the error repeats the value it refused: %v", err)
		}
	}
}

func TestAccountCannotBeCombinedWithTheSingleAccountOptions(t *testing.T) {
	// The two say the same thing in different ways, and quietly preferring one
	// of them would leave a script with a configuration it did not ask for.
	username := "s1234567"
	cfg := &config.Config{}

	err := options{accounts: []string{"first:one"}, username: &username}.applyTo(cfg)

	if err == nil {
		t.Fatal("--account and --username were accepted together")
	}
	if len(cfg.Accounts) != 0 {
		t.Errorf("the configuration was changed anyway: %+v", cfg.Accounts)
	}
}

func TestParseOptionsTakesTheAccountOptionMoreThanOnce(t *testing.T) {
	opts, rest, err := parseOptions([]string{"--account=first:one", "--account=second:two"})
	if err != nil {
		t.Fatalf("parseOptions: %v", err)
	}
	if len(opts.accounts) != 2 || opts.accounts[0] != "first:one" || opts.accounts[1] != "second:two" {
		t.Errorf("accounts = %v, want both of them in order", opts.accounts)
	}
	if len(rest) != 0 {
		t.Errorf("rest = %v", rest)
	}
	if !opts.accountGiven() {
		t.Error("--account counts as an account option")
	}
}

func TestParseOptionsAcceptsAHomeDirectory(t *testing.T) {
	// A service or a container keeps its settings outside the directory the
	// executable was dropped in, so --home is read like any other option.
	for _, args := range [][]string{
		{"--home=/var/lib/sdautologin"},
		{"--home", "/var/lib/sdautologin"},
	} {
		opts, rest, err := parseOptions(args)
		if err != nil {
			t.Fatalf("parseOptions(%v): %v", args, err)
		}
		if len(rest) != 0 {
			t.Errorf("parseOptions(%v) left %v over", args, rest)
		}
		if opts.home == nil || *opts.home != "/var/lib/sdautologin" {
			t.Errorf("parseOptions(%v) home = %v", args, opts.home)
		}
	}
}

func TestResolveAppDirLetsHomeWin(t *testing.T) {
	dir := "/var/lib/sdautologin"
	if got := resolveAppDir(&dir); got != dir {
		t.Errorf("resolveAppDir = %q, want %q", got, dir)
	}

	// No --home, or an empty one, leaves the choice to the installation directory.
	// A portable copy relies on that.
	for _, home := range []*string{nil, new(string)} {
		switch got := resolveAppDir(home); got {
		case "":
			t.Errorf("resolveAppDir(%v) returned nothing", home)
		case dir:
			t.Errorf("resolveAppDir(%v) returned %q", home, got)
		}
	}
}

func TestParseOptionsTakesTheAppAddressWhenThereIsOne(t *testing.T) {
	// --app is the one option whose value is optional: the bare form is the
	// common one on a desktop, and an address is only named by a machine that
	// should serve the window somewhere specific.
	bare, rest, err := parseOptions([]string{"--app"})
	if err != nil {
		t.Fatalf("parseOptions(--app): %v", err)
	}
	if bare.app == nil {
		t.Fatal("--app was not recorded")
	}
	if *bare.app != "" {
		t.Errorf("app = %q, want an empty address", *bare.app)
	}
	if len(rest) != 0 {
		t.Errorf("rest = %v, want nothing left over", rest)
	}

	named, _, err := parseOptions([]string{"--app=0.0.0.0:8088"})
	if err != nil {
		t.Fatalf("parseOptions(--app=0.0.0.0:8088): %v", err)
	}
	if named.app == nil || *named.app != "0.0.0.0:8088" {
		t.Errorf("app = %v, want the address that was given", named.app)
	}

	// The spaced form belongs to the options that need a value, and --app is not
	// one of them, so the address is left over as a stray argument and reported.
	spaced, rest, err := parseOptions([]string{"--app", "0.0.0.0:8088"})
	if err != nil {
		t.Fatalf("parseOptions(--app 0.0.0.0:8088): %v", err)
	}
	if spaced.app == nil || *spaced.app != "" {
		t.Errorf("app = %v, want an empty address", spaced.app)
	}
	if len(rest) != 1 || rest[0] != "0.0.0.0:8088" {
		t.Errorf("rest = %v, want the address left over", rest)
	}
}

func TestCheckOnlyAcceptsAnOptionInTheModeItBelongsTo(t *testing.T) {
	addr := "127.0.0.1:8088"

	refused := []struct {
		what    string
		opts    options
		command string
	}{
		{"--settings where no page is served", options{settings: &addr}, "status"},
		{"--json where there is nothing to report", options{json: true}, "run"},
		{"--app where no window is opened", options{app: &addr}, "run"},
		{"--app where no window is opened", options{app: &addr}, "status"},
	}
	for _, c := range refused {
		if err := c.opts.check(c.command); err == nil {
			t.Errorf("%s: check(%s) accepted it", c.what, c.command)
		}
	}

	allowed := []struct {
		opts    options
		command string
	}{
		{options{settings: &addr}, "run"},
		{options{settings: &addr}, "daemon"},
		{options{json: true}, "status"},
		{options{}, "run"},
		// Every command may be told to keep the log on the console alone.
		{options{noLog: true}, "run"},
		{options{noLog: true}, "status"},
		// Asking what the program does is always answered, whatever else was
		// written next to it.
		{options{app: &addr}, "help"},
		{options{json: true}, "version"},
	}
	for _, c := range allowed {
		if err := c.opts.check(c.command); err != nil {
			t.Errorf("check(%s) = %v, want it accepted", c.command, err)
		}
	}
}

// TestTheAutostartEntryRepeatsOnlyTheOptionThatSaysWhereTheSettingsLive covers
// what an entry is allowed to carry. An entry outlives the run, in a place
// anyone can read, so the only thing repeated is --home.
func TestTheAutostartEntryRepeatsOnlyTheOptionThatSaysWhereTheSettingsLive(t *testing.T) {
	account, secret := "23D001", "hunter2"
	addr := "127.0.0.1:8088"

	// A run that was not told where the settings live has nothing to repeat: the
	// entry then starts the program as it was started.
	if got := autostartArguments(options{
		username: &account,
		password: &secret,
		accounts: []string{"23D001:hunter2@zgyd"},
		settings: &addr,
		app:      &addr,
		json:     true,
	}); len(got) != 0 {
		t.Errorf("autostartArguments() with no --home = %q, want nothing", got)
	}

	// A relative directory is made absolute, since an entry does not run in the
	// directory the option was written in.
	rel := filepath.Join("sub", "settings")
	abs, err := filepath.Abs(rel)
	if err != nil {
		t.Fatal(err)
	}
	got := autostartArguments(options{
		home:     &rel,
		username: &account,
		password: &secret,
		accounts: []string{"23D001:hunter2@zgyd"},
		settings: &addr,
		app:      &addr,
		json:     true,
		save:     true,
	})
	if len(got) != 1 {
		t.Fatalf("autostartArguments() = %q, want the one --home argument", got)
	}
	if want := "--home=" + abs; got[0] != want {
		t.Errorf("autostartArguments() = %q, want %q", got[0], want)
	}
	for _, arg := range got {
		if strings.Contains(arg, secret) || strings.Contains(arg, account) {
			t.Errorf("the entry would carry %q, and neither a secret nor an account belongs in a place that outlives the run", arg)
		}
	}

	// An empty --home is the same as none: it names no directory.
	empty := ""
	if got := autostartArguments(options{home: &empty}); got != nil {
		t.Errorf("autostartArguments(--home=) = %q, want nothing", got)
	}
}

// TestTheTrayRefusesAnOptionItCannotHonour covers the mode that names no command.
// --json and --settings belong to the status and run commands, and a tray run that
// quietly dropped them would leave a script waiting for a report that never comes.
func TestTheTrayRefusesAnOptionItCannotHonour(t *testing.T) {
	addr := "127.0.0.1:8088"
	dir := t.TempDir()

	for _, c := range []struct {
		option string
		opts   options
	}{
		{"--json", options{json: true}},
		{"--settings", options{settings: &addr}},
	} {
		err := c.opts.checkTrayOptions()
		if err == nil {
			t.Errorf("%s was accepted by the tray, which has nowhere to put it", c.option)
			continue
		}
		if !strings.Contains(err.Error(), strings.TrimPrefix(c.option, "--")) {
			t.Errorf("the refusal does not name %s: %v", c.option, err)
		}
	}

	// These are the options the tray honours: the ones it was started with, and
	// the two that describe the program itself.
	for _, c := range []options{
		{},
		{home: &dir},
		{noLog: true},
		{app: &addr},
		{home: &dir, noLog: true, app: &addr},
	} {
		if err := c.checkTrayOptions(); err != nil {
			t.Errorf("checkTrayOptions(%+v) = %v, want the tray's own options accepted", c, err)
		}
	}
}

func TestARunWithNothingToSignInWithNeedsTheSettingsPage(t *testing.T) {
	addr := "127.0.0.1:8088"
	empty := &config.Config{}

	// A service has nobody to answer the wizard, so a run that could only report
	// the same failure is refused.
	if err := checkAccountForRun(empty, options{}); err == nil {
		t.Error("a run with no account and no settings page was accepted")
	}

	// With the page served it is started: that page is the way in on a machine whose
	// operator has no other one.
	if err := checkAccountForRun(empty, options{settings: &addr}); err != nil {
		t.Errorf("a run serving the settings page was refused: %v", err)
	}

	// Anything to sign in with is enough, page or no page.
	configured := &config.Config{Accounts: []config.Account{
		{Username: "s1234567", Password: "p@ss", ISPs: []string{""}},
	}}
	if err := checkAccountForRun(configured, options{}); err != nil {
		t.Errorf("a configured run was refused: %v", err)
	}
}

func TestCheckTrayOnlyAllowsAppWhereThereIsATray(t *testing.T) {
	addr := "127.0.0.1:8088"

	// The tray opens a window of its own, so a build that has none refuses the
	// option instead of starting up and ignoring it.
	if err := checkTray(options{app: &addr}, false); err == nil {
		t.Error("--app was accepted in a build without a tray")
	}

	if err := checkTray(options{app: &addr}, true); err != nil {
		t.Errorf("checkTray in a build with a tray = %v, want it accepted", err)
	}

	if err := checkTray(options{}, false); err != nil {
		t.Errorf("checkTray without --app = %v, want it accepted", err)
	}
}

func TestStatusNamesWhatTheCheckFound(t *testing.T) {
	cases := []struct {
		what  string
		st    portal.Status
		state string
		code  int
	}{
		{
			"the portal says the session is up",
			portal.Status{Reachable: true, Known: true, Online: true},
			stateOnline, 0,
		},
		{
			"the portal says the client is not signed in",
			portal.Status{Reachable: true, Known: true},
			stateOffline, 3,
		},
		{
			"the portal answered nothing usable",
			portal.Status{Reachable: true},
			stateUnknown, 1,
		},
		{
			"the portal did not answer at all",
			portal.Status{},
			stateUnreachable, 1,
		},
	}

	for _, c := range cases {
		if got := statusState(c.st); got != c.state {
			t.Errorf("%s: state = %q, want %q", c.what, got, c.state)
		}
		if got := statusExitCode(c.st, campusUnknown); got != c.code {
			t.Errorf("%s: exit code = %d, want %d", c.what, got, c.code)
		}
	}
}

func TestStatusJSONCarriesTheFieldsAScriptNeeds(t *testing.T) {
	st := portal.Status{
		Reachable:   true,
		Known:       true,
		Online:      true,
		ClientIP:    "203.0.113.7",
		Account:     "s1234567",
		OnlineSince: "2026-01-01 00:00:00",
		Message:     "online",
	}

	data, err := json.Marshal(newStatusReport("http://10.9.1.3/", st, campusOn))
	if err != nil {
		t.Fatalf("the report is not encodable: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("the report is not JSON: %v", err)
	}

	// The field names are a promise to any monitoring script, so the whole set is
	// pinned down here.
	want := map[string]any{
		"portal":      "http://10.9.1.3/",
		"campus":      "on",
		"state":       "online",
		"reachable":   true,
		"known":       true,
		"online":      true,
		"clientIp":    "203.0.113.7",
		"account":     "s1234567",
		"onlineSince": "2026-01-01 00:00:00",
		"detail":      "online",
	}
	for key, value := range want {
		if got[key] != value {
			t.Errorf("%s = %v, want %v", key, got[key], value)
		}
	}
	if len(got) != len(want) {
		t.Errorf("the report has %d fields, want %d: %v", len(got), len(want), got)
	}
}

func TestStatusJSONOfAnEmptyAnswerStaysEmpty(t *testing.T) {
	// A missing value must not be turned into the dash the text form uses, since
	// a script would read that as a client address.
	data, err := json.Marshal(newStatusReport("http://10.9.1.3/", portal.Status{}, campusUnknown))
	if err != nil {
		t.Fatalf("the report is not encodable: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("the report is not JSON: %v", err)
	}

	if got["state"] != stateUnreachable {
		t.Errorf("state = %v, want %q", got["state"], stateUnreachable)
	}
	for _, key := range []string{"clientIp", "account", "onlineSince", "detail"} {
		if got[key] != "" {
			t.Errorf("%s = %v, want an empty string", key, got[key])
		}
	}
}

// --quiet is for a service whose console goes into the system log, where the
// detail of a check every fifteen seconds is most of what the log ring holds.
// It turns the verbose setting off without touching the file, so a unit can pass
// it on every start the way it passes --no-log.
func TestQuietTurnsOffThePerCheckDetail(t *testing.T) {
	opts, rest, err := parseOptions([]string{"--quiet"})
	if err != nil {
		t.Fatalf("parseOptions: %v", err)
	}
	if len(rest) != 0 {
		t.Errorf("parseOptions left %v over", rest)
	}
	if !opts.given() {
		t.Error("a run given --quiet reported nothing to apply")
	}

	cfg := &config.Config{VerboseLog: true, LogToFile: true}
	if err := opts.applyTo(cfg); err != nil {
		t.Fatalf("applyTo: %v", err)
	}
	if cfg.VerboseLog {
		t.Error("--quiet left the per check detail on")
	}
	// Two separate switches: a router passes both, and one must not imply the
	// other.
	if !cfg.LogToFile {
		t.Error("--quiet turned the log file off as well")
	}
}

func TestParseOptionsRecordsTheInstallFlag(t *testing.T) {
	// --install takes no value and belongs to the update command, which is the
	// only one that has anything to put in place.
	opts, rest, err := parseOptions([]string{"update", "--install"})
	if err != nil {
		t.Fatalf("parseOptions: %v", err)
	}
	if !opts.install {
		t.Error("--install was not recorded")
	}
	if len(rest) != 1 || rest[0] != "update" {
		t.Errorf("rest = %v, want the command left alone", rest)
	}
	if opts.given() {
		t.Error("--install is not a value --save writes down")
	}
}

func TestInstallAndJSONBelongToTheirCommands(t *testing.T) {
	cases := []struct {
		name    string
		opts    options
		command string
		refused bool
	}{
		{"--install with update", options{install: true}, "update", false},
		{"--install with status", options{install: true}, "status", true},
		{"--install with config", options{install: true}, "config", true},
		{"--json with update", options{json: true}, "update", false},
		{"--json with status", options{json: true}, "status", false},
		{"--json with login", options{json: true}, "login", true},
	}
	for _, c := range cases {
		err := c.opts.check(c.command)
		if (err != nil) != c.refused {
			t.Errorf("%s: check = %v, want it refused: %v", c.name, err, c.refused)
		}
	}

	// The tray names no command, so it has to refuse both, the way it refuses
	// --settings: a run that dropped them would leave a script waiting.
	if err := (options{install: true}).checkTrayOptions(); err == nil {
		t.Error("the tray accepted --install")
	}
	if err := (options{json: true}).checkTrayOptions(); err == nil {
		t.Error("the tray accepted --json")
	}
}

// fakeForge is a release page the tests drive. It answers the releases endpoint
// with the tags it was given and counts the requests, so a test can assert that
// the command did the asking.
type fakeForge struct {
	mu       sync.Mutex
	requests int
	// priv signs the checksum lists of the releases whose entry carries one. A
	// release is only offered when its list is signed, so a page a test wants a
	// release found on has to carry a signed list, and the key is made for the
	// test: the key this build carries has its private half nowhere in this
	// repository. The public half is handed to the client through VerifyKey.
	priv ed25519.PrivateKey
}

func (f *fakeForge) client(t *testing.T, releases string) *update.Client {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	f.priv = priv

	answer := func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requests++
		f.mu.Unlock()
		// The checksum list of one release, and its signature, at the address that
		// release names. The list of a release names that release's archives and
		// nothing else, so it is served per tag rather than for the page.
		if tag, ok := strings.CutPrefix(r.URL.Path, sumsPath); ok {
			sig := strings.HasSuffix(tag, update.SignatureSuffix)
			tag = strings.TrimSuffix(tag, update.SignatureSuffix)
			list := checksumList(tag)
			if sig {
				_, _ = io.WriteString(w, update.Sign(f.priv, list))
				return
			}
			_, _ = w.Write(list)
			return
		}
		if !strings.HasSuffix(r.URL.Path, "/releases") {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, strings.ReplaceAll(releases, baseOf, "http://"+r.Host))
	}
	srv := httptest.NewServer(http.HandlerFunc(answer))
	t.Cleanup(srv.Close)
	client := update.NewClient(srv.URL, "zqlan/SDAutoLogin")
	// The key the lists are signed with. See update.Client.VerifyKey: a program in
	// use leaves it nil and takes the key from its own bytes.
	client.VerifyKey = pub
	return client
}

const (
	// sumsPath is where the checksum lists are served, and baseOf is what a
	// release entry carries in front of them until the address of the test server
	// is known.
	sumsPath = "/sums/"
	baseOf   = "$BASE"
)

// checksumList is the signed list of one release: the digest of its archive, and
// the name that archive carries, which is where the version of the release is.
func checksumList(tag string) []byte {
	name := "SDAutoLogin-" + strings.TrimPrefix(tag, "v") + "-windows-amd64.zip"
	sum := sha256.Sum256([]byte(name))
	return []byte(hex.EncodeToString(sum[:]) + "  " + name + "\n")
}

// asked is how many times the releases were requested.
func (f *fakeForge) asked() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests
}

// releaseEntry is one release of the releases reply, in the shape the forge API
// answers with.
func releaseEntry(tag string, prerelease bool) string {
	return fmt.Sprintf(`{"tag_name":%q,"prerelease":%v,"draft":false,`+
		`"published_at":"2026-01-01T00:00:00Z","assets":[]}`, tag, prerelease)
}

// releasesAhead is a stable release and a pre-release, both numbered ahead of
// anything this tree carries, so the tests say the same thing whatever version
// the sources hold.
//
// The entries carry no files, which is what a page that names a tag and holds
// nothing behind it looks like: no version of such a release is signed.
func releasesAhead() string {
	return "[" + releaseEntry("v2.0.0", false) + "," +
		releaseEntry("v2.1.0-beta.1", true) + "]"
}

// signedReleaseEntry is one release carrying the checksum list of its archive and
// the signature of that list. baseOf is filled in with the address of the test
// server when the page is asked, since the address is not known before.
func signedReleaseEntry(tag string, prerelease bool) string {
	version := strings.TrimPrefix(tag, "v")
	return fmt.Sprintf(`{"tag_name":%q,"prerelease":%v,"draft":false,`+
		`"published_at":"2026-01-01T00:00:00Z","assets":[`+
		`{"name":"SHA256SUMS","size":100,"browser_download_url":%q},`+
		`{"name":"SHA256SUMS.sig","size":100,"browser_download_url":%q},`+
		`{"name":%q,"size":10,"browser_download_url":%q}]}`,
		tag, prerelease,
		baseOf+sumsPath+tag, baseOf+sumsPath+tag+update.SignatureSuffix,
		"SDAutoLogin-"+version+"-windows-amd64.zip", baseOf+"/archive/"+tag)
}

// signedReleasesAhead is the pair above, each with the list that names its
// version.
func signedReleasesAhead() string {
	return "[" + signedReleaseEntry("v2.0.0", false) + "," +
		signedReleaseEntry("v2.1.0-beta.1", true) + "]"
}

// useForge points the command at a release page of its own.
func useForge(t *testing.T, client *update.Client) {
	t.Helper()
	previous := updateClient
	updateClient = func() *update.Client { return client }
	t.Cleanup(func() { updateClient = previous })
}

// updateConfigFile writes the configuration the update command reads. The check
// is off, which is the state the manual command has to work in anyway, and the
// channel is the one the test names.
func updateConfigFile(t *testing.T, channel string, checkForUpdates bool) string {
	t.Helper()
	dir := t.TempDir()
	body := fmt.Sprintf(`{"checkForUpdates":%v,"updateChannel":%q}`,
		checkForUpdates, channel)
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// captureOutput runs f with stdout and stderr pointing at files, and returns
// what each was written. The commands print with fmt.Print and write their
// errors with fmt.Fprint, both of which read the files when they are called, so
// a swap here catches the output of a command run in a test.
func captureOutput(t *testing.T, f func()) (stdout, stderr string) {
	t.Helper()
	dir := t.TempDir()
	outPath := filepath.Join(dir, "stdout")
	errPath := filepath.Join(dir, "stderr")

	out, err := os.Create(outPath)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	errOut, err := os.Create(errPath)
	if err != nil {
		t.Fatal(err)
	}
	defer errOut.Close()

	previousOut, previousErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = out, errOut
	defer func() { os.Stdout, os.Stderr = previousOut, previousErr }()

	f()

	return readOutput(t, outPath), readOutput(t, errPath)
}

func readOutput(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// reportOf reads the line of JSON the update command prints. Every field the
// text form carries travels in it, so a script and a reader see one report.
func reportOf(t *testing.T, stdout string) updateReport {
	t.Helper()
	var report updateReport
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatalf("the report is not one line of JSON: %v, %q", err, stdout)
	}
	return report
}

func TestUpdateCommandAsksThePageWithTheCheckOff(t *testing.T) {
	// The command is the reader asking, so checkForUpdates does not gate it. The
	// configuration the test writes has the switch off, and the forge is still
	// asked.
	//
	// The page lists releases with nothing behind them, so no version of them is
	// signed: nothing is offered, and the line the reader is shown says that
	// rather than repeating the tag the page chose.
	forge := &fakeForge{}
	useForge(t, forge.client(t, releasesAhead()))
	dir := updateConfigFile(t, "stable", false)

	stdout, _ := captureOutput(t, func() {
		if code := runCommand([]string{"update"}, dir, options{}); code != 0 {
			t.Errorf("update = %d, want 0 for a check that ran", code)
		}
	})

	if got := forge.asked(); got != 1 {
		t.Errorf("the release page was asked %d times, want once", got)
	}
	for _, want := range []string{
		"channel      : stable",
		"current      : " + app.Version,
		// Nothing is offered: the tag is metadata and no signature names it.
		"latest       : -\n",
		"newer        : false",
		"detail       : the newest release carries no bytes this build can check",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("the report does not hold %q:\n%s", want, stdout)
		}
	}
}

func TestUpdateCommandPrintsTheSameAsOneLineOfJSON(t *testing.T) {
	// The page carries signed lists, so the version reported is the one the names
	// in the list carry, which is what a reader is shown.
	forge := &fakeForge{}
	useForge(t, forge.client(t, signedReleasesAhead()))
	dir := updateConfigFile(t, "stable", false)

	stdout, _ := captureOutput(t, func() {
		if code := cmdUpdate(dir, options{json: true}); code != 0 {
			t.Errorf("update --json = %d, want 0", code)
		}
	})

	report := reportOf(t, strings.TrimSpace(stdout))
	if report.Latest != "2.0.0" || !report.Newer || report.Channel != "stable" {
		t.Errorf("report = %+v, want the release it found on the stable channel", report)
	}
	// The line a reader is shown comes from the check, so the report has to carry
	// one; which line it is depends on what this build can check.
	if report.Detail == "" {
		t.Errorf("report = %+v, want the line a reader is shown", report)
	}
	// Whether this build can check what it downloads is a fact about the build,
	// and the report has to carry it as the check reports it.
	if report.Signed != (update.PublicKey != "") {
		t.Errorf("Signed = %v, want the state of the key this build carries", report.Signed)
	}
}

func TestUpdateCommandHonoursTheChannel(t *testing.T) {
	// The newest release is a pre-release, which the stable channel passes over.
	// The lists are signed, so each of the two is a release that can be reported.
	forge := &fakeForge{}
	useForge(t, forge.client(t, signedReleasesAhead()))

	cases := []struct {
		setting string
		want    string
	}{
		{"stable", "2.0.0"},
		{"prerelease", "2.1.0-beta.1"},
		// A name this program does not know reads as stable, so a file written by
		// hand cannot widen what the reader is offered.
		{"beta", "2.0.0"},
		{"", "2.0.0"},
	}
	for _, c := range cases {
		t.Run(fmt.Sprintf("updateChannel %q", c.setting), func(t *testing.T) {
			dir := updateConfigFile(t, c.setting, false)

			stdout, _ := captureOutput(t, func() {
				if code := cmdUpdate(dir, options{json: true}); code != 0 {
					t.Errorf("update = %d, want 0", code)
				}
			})

			report := reportOf(t, strings.TrimSpace(stdout))
			if report.Latest != c.want {
				t.Errorf("Latest = %q, want %q on channel %q", report.Latest, c.want, c.setting)
			}
		})
	}
}

// A release page can put any tag it likes on a release, and no signature covers a
// tag. A release carrying no checksum list is one whose version nothing vouches
// for, so the command reports no version and does not repeat the tag it was given.
func TestUpdateCommandDoesNotReportAVersionNothingSigns(t *testing.T) {
	forge := &fakeForge{}
	useForge(t, forge.client(t, "["+releaseEntry("v9.9.9", false)+"]"))
	dir := updateConfigFile(t, "stable", false)

	stdout, _ := captureOutput(t, func() {
		if code := cmdUpdate(dir, options{json: true}); code != 0 {
			t.Errorf("update --json = %d, want 0 for a check that ran", code)
		}
	})

	report := reportOf(t, strings.TrimSpace(stdout))
	if report.Latest != "" || report.Newer {
		t.Errorf("report = %+v, want nothing offered for a tag no signature names", report)
	}
	if strings.Contains(report.Detail, "v9.9.9") {
		t.Errorf("Detail = %q, and it repeats the tag nothing signs", report.Detail)
	}
	if !strings.Contains(report.Detail, "no bytes") {
		t.Errorf("Detail = %q, want it to say nothing in the release could be checked", report.Detail)
	}
}

func TestUpdateCommandReportsBeingUpToDate(t *testing.T) {
	// The releases a program that is current is offered, all older than this
	// build.
	forge := &fakeForge{}
	useForge(t, forge.client(t, "["+releaseEntry("v0.1.0", false)+"]"))
	dir := updateConfigFile(t, "stable", false)

	stdout, _ := captureOutput(t, func() {
		if code := cmdUpdate(dir, options{json: true}); code != 0 {
			t.Errorf("update = %d, want 0 while the check ran", code)
		}
	})

	report := reportOf(t, strings.TrimSpace(stdout))
	if report.Newer || report.Latest != "" {
		t.Errorf("report = %+v, want nothing newer than this build", report)
	}
	if !strings.Contains(report.Detail, "is the newest release") {
		t.Errorf("Detail = %q, want the line that says this build is current", report.Detail)
	}
}

func TestUpdateInstallSaysWhenTheBuildCarriesNoSigningKey(t *testing.T) {
	if update.PublicKey != "" {
		t.Skip("this build carries a signing key, so the missing key is the other case")
	}
	forge := &fakeForge{}
	useForge(t, forge.client(t, releasesAhead()))
	dir := updateConfigFile(t, "stable", false)

	stdout, stderr := captureOutput(t, func() {
		if code := cmdUpdate(dir, options{json: true, install: true}); code != 1 {
			t.Errorf("update --install = %d, want 1 while nothing can be installed", code)
		}
	})

	report := reportOf(t, strings.TrimSpace(stdout))
	if report.Installed != "" {
		t.Errorf("installed %q, want nothing written without a key", report.Installed)
	}
	if !strings.Contains(stderr, "no signing key") {
		t.Errorf("stderr = %q, want the missing key named", stderr)
	}
	// The check itself is still reported, and a build with no key cannot check a
	// release: the version on the screen has to be one a signature names, so none
	// is reported, and the line says why.
	if report.Latest != "" || report.Newer {
		t.Errorf("report = %+v, want no version offered by a build that cannot check one", report)
	}
	if !strings.Contains(report.Detail, "no signing key") {
		t.Errorf("Detail = %q, want the missing key named", report.Detail)
	}
}

func TestUpdateCommandReportsAReleasePageItCannotAsk(t *testing.T) {
	// A forge that has been shut down again is the release page a machine with no
	// route to the project sees.
	closed := func(http.ResponseWriter, *http.Request) {}
	srv := httptest.NewServer(http.HandlerFunc(closed))
	client := update.NewClient(srv.URL, "zqlan/SDAutoLogin")
	srv.Close()
	useForge(t, client)
	dir := updateConfigFile(t, "stable", false)

	stdout, stderr := captureOutput(t, func() {
		if code := cmdUpdate(dir, options{}); code != 1 {
			t.Errorf("update = %d, want 1 when the page cannot be asked", code)
		}
	})

	if strings.TrimSpace(stdout) != "" {
		t.Errorf("stdout = %q, want nothing reported when there was no answer", stdout)
	}
	if !strings.Contains(stderr, "release page could not be asked") {
		t.Errorf("stderr = %q, want the reason the check could not be made", stderr)
	}
}

// ---------------------------------------------------------------------------
// Running the program itself
//
// The tests above hand the functions under test slices of their own. The ones
// below start the program the way a user does, through os.Args and main, so what
// is asserted is the exit code, the text and the log file a script and a reader
// get rather than the shape of a call.

// mainChildEnv turns this test binary into the program itself: the value holds
// the arguments of one run, separated by argSep. An environment value cannot
// hold a NUL byte, so a control character no argument here spells is what divides
// them.
const (
	mainChildEnv = "SDAUTOLOGIN_TEST_MAIN"
	argSep       = "\x1f"
)

// TestMain runs main in a child of this test binary. That is the only way to see
// the real command line being read: the exit code, the output and the log file of
// a run that went through main.
func TestMain(m *testing.M) {
	if args, ok := os.LookupEnv(mainChildEnv); ok {
		os.Args = []string{"SDAutoLogin"}
		if args != "" {
			os.Args = append(os.Args, strings.Split(args, argSep)...)
		}
		main()
		os.Exit(0)
	}
	code := m.Run()
	if instanceDirForTests != "" {
		_ = os.RemoveAll(instanceDirForTests)
	}
	os.Exit(code)
}

// runMain starts the program as a child of this test binary and reports what it
// wrote and the code it ended with. dir is the working directory of the run, so a
// run that resolves a directory of its own cannot leave anything in the tree the
// tests live in. The child is given a deadline: a run that would not end by
// itself is a failure of the test, not a suite that hangs.
func runMain(t *testing.T, dir string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// The program is started by the path the system reports for the image that is
	// running, not by os.Args[0]: what started this test may be a name in the
	// current directory or a name found on PATH, and Windows refuses to start
	// either (exec.ErrDot), so a test that re-entered itself through argv[0]
	// would fail there with the program itself at no fault.
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("this test cannot say which program it is: %v", err)
	}
	cmd := exec.CommandContext(ctx, exe)
	cmd.Env = append(os.Environ(), mainChildEnv+"="+strings.Join(args, argSep))
	cmd.Dir = dir
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err = cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("the program did not end by itself with %v, so the command was never run: %s", args, errOut.String())
	}
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("running the program with %v: %v", args, err)
		}
		code = exit.ExitCode()
	}
	return out.String(), errOut.String(), code
}

// instanceDirForTests is the directory the single instance lock of this test
// process is in, instanceHomeForTests is the settings directory it holds the lock
// for, and instanceHeld says whether this process holds it. The lock cannot be
// given back, so every test that needs it has to talk about one directory.
var (
	instanceOnce         sync.Once
	instanceDirForTests  string
	instanceHomeForTests string
	instanceHeld         bool
)

// holdSingleInstance takes the lock of the single instance for one settings
// directory of its own and reports that directory. A directory of its own keeps
// the run under test away from the state of the account that started the tests,
// and a child started by runMain inherits the environment, so it finds the same
// lock held.
//
// The directory is what is reported because the lock is per settings directory:
// the copy a test starts has to be started with --home of that same directory to
// meet this process as a second copy, and a copy given any other --home is
// another instance now, which is a test of its own.
func holdSingleInstance(t *testing.T) string {
	t.Helper()
	instanceOnce.Do(func() {
		dir, err := os.MkdirTemp("", "sdautologin-instance-")
		if err != nil {
			t.Errorf("making a directory for the lock: %v", err)
			return
		}
		instanceDirForTests = dir
		// The first candidate for the lock is XDG_RUNTIME_DIR, and a private
		// directory of this process is what the code under test prefers.
		os.Setenv("XDG_RUNTIME_DIR", dir)
		os.Setenv("STATE_DIRECTORY", "")
		home := filepath.Join(dir, "settings")
		if err := os.Mkdir(home, 0o700); err != nil {
			t.Errorf("making the settings directory the lock is held for: %v", err)
			return
		}
		instanceHomeForTests = home
		instanceHeld, _ = platform.AcquireSingleInstance(home, false)
	})
	if instanceHomeForTests == "" || !instanceHeld {
		t.Skip("this process did not take the single instance lock")
	}
	return instanceHomeForTests
}

// A misspelled credential option used to be echoed whole and written into
// logs/app.log, which outlives the run: a typo turned a password from something
// in the process list into something on disk and in whatever collects the log.
// The program now reports the option name and nothing after the '='.
func TestAMisspelledCredentialOptionIsNotWrittenDownAnywhere(t *testing.T) {
	for _, arg := range []string{
		"--pasword=Hunter2",
		"-password=Hunter2",
		"--acount=23D001:Hunter2",
	} {
		home := t.TempDir()
		stdout, stderr, code := runMain(t, home, "--home="+home, arg)
		if code != 2 {
			t.Errorf("%s: the program ended with %d, want 2", arg, code)
		}
		if !strings.Contains(stderr, "unknown option") {
			t.Errorf("%s: the typo was not reported:\n%s", arg, stderr)
		}
		if strings.Contains(stdout+stderr, "Hunter2") || strings.Contains(stdout+stderr, "23D001") {
			t.Errorf("%s: the value of the option was echoed:\n%s%s", arg, stdout, stderr)
		}
		// The log file is the channel a Windows build has and a reader of a
		// service log has, and the run reached it: the error is in there.
		log := readOutput(t, filepath.Join(home, "logs", "app.log"))
		if !strings.Contains(log, "unknown option") {
			t.Errorf("%s: the error was not logged:\n%s", arg, log)
		}
		if strings.Contains(log, "Hunter2") || strings.Contains(log, "23D001") {
			t.Errorf("%s: the value of the option reached the log file:\n%s", arg, log)
		}
	}
}

// A command written after a shortcut word used to be dropped without a word:
// `-cli login` ran the background mode and never mentioned login, and
// `-show config` started the tray. Both are the requested action being replaced
// by another one, quietly.
func TestACommandAfterAShortcutWordIsNotDropped(t *testing.T) {
	home := t.TempDir()
	_, stderr, code := runMain(t, home, "--home="+home, "--no-log", "-cli", "login")
	if code != 2 {
		t.Errorf("-cli login ended with %d, want 2 for a line that names two commands:\n%s", code, stderr)
	}
	if !strings.Contains(stderr, "takes no further argument") {
		t.Errorf("the leftover word was not reported:\n%s", stderr)
	}

	// The config flag in front of its command is the form that has to work: the
	// flag is moved next to the command, so -show config and config --show are
	// one request.
	dir := t.TempDir()
	stdout, stderr, code := runMain(t, dir, "--home="+dir, "--no-log", "-show", "config")
	if code != 0 {
		t.Errorf("-show config ended with %d, want 0:\n%s", code, stderr)
	}
	if !strings.Contains(stdout, "config_file") {
		t.Errorf("-show config did not read the configuration:\n%s", stdout)
	}
	if strings.Contains(stdout, "Usage:") {
		t.Errorf("-show config answered with something else:\n%s", stdout)
	}

	// A word that belongs to a command, with no command named at all, is refused
	// rather than starting the tray without a word about it.
	other := t.TempDir()
	_, stderr, code = runMain(t, other, "--home="+other, "--no-log", "--show")
	if code != 2 || !strings.Contains(stderr, "config command") {
		t.Errorf("--show alone ended with %d, want 2 and a word about the config command:\n%s", code, stderr)
	}
}

// An address where a command belongs is what --app and --settings look like when
// the '=' was left out. Both ways of refusing it name it as an address.
func TestAnAddressWhereACommandBelongsIsNamedAsAnAddress(t *testing.T) {
	dir := t.TempDir()
	app := ""
	for _, c := range []struct {
		what string
		opts options
	}{
		{"an address on its own", options{}},
		{"an address after a bare --app", options{app: &app}},
	} {
		var code int
		_, stderr := captureOutput(t, func() { code = runCommand([]string{"0.0.0.0:8088"}, dir, c.opts) })
		if code != 2 {
			t.Errorf("%s: exit code %d, want 2:\n%s", c.what, code, stderr)
		}
		if !strings.Contains(stderr, "--app=0.0.0.0:8088") {
			t.Errorf("%s: the address was not named as an address:\n%s", c.what, stderr)
		}
	}
}

// ---------------------------------------------------------------------------
// The parser

// An unknown option is reported by its name alone. The value may be a mistyped
// password, and the log line outlives the terminal it was printed on.
func TestAnUnknownOptionIsReportedWithoutItsValue(t *testing.T) {
	for _, arg := range []string{
		"--pasword=Hunter2",
		"-password=Hunter2",
		"--acount=23D001:Hunter2",
		"--setings=0.0.0.0:8088",
	} {
		_, _, err := parseOptions([]string{arg})
		if err == nil {
			t.Errorf("parseOptions(%q) accepted an option it does not define", arg)
			continue
		}
		if strings.Contains(err.Error(), "Hunter2") || strings.Contains(err.Error(), "23D001") {
			t.Errorf("parseOptions(%q) echoed the value: %v", arg, err)
		}
		name, _, _ := strings.Cut(arg, "=")
		if !strings.Contains(err.Error(), name) {
			t.Errorf("parseOptions(%q) did not name the option: %v", arg, err)
		}
	}

	// A long argument is bounded: one line of the log cannot be filled with it.
	_, _, err := parseOptions([]string{"--" + strings.Repeat("x", 500) + "=SECRET"})
	if err == nil {
		t.Fatal("a long unknown option was accepted")
	}
	if strings.Contains(err.Error(), "SECRET") || len(err.Error()) > 120 {
		t.Errorf("the error carries too much of the argument: %d bytes: %v", len(err.Error()), err)
	}
}

// --save=false is how a script says a switch is off, and it used to be read as
// --save: the user wrote "do not keep the password" and the password was written
// into config.json. A value that is neither true nor false is now refused rather
// than read as "on".
func TestASwitchWrittenWithAValueIsReadAsThatValue(t *testing.T) {
	const off = "--save=false"
	for _, args := range [][]string{
		{"--save"}, {"--save=true"}, {"--save=1"}, {"--save=TRUE"},
	} {
		opts, _, err := parseOptions(args)
		if err != nil || !opts.save {
			t.Errorf("parseOptions(%v) save = %v, %v, want the switch on", args, opts.save, err)
		}
	}
	for _, args := range [][]string{
		{off}, {"--save=0"}, {"--save=False"}, {"--no-log=false"}, {"--quiet=false"},
		{"--json=false"}, {"--install=false"}, {"--save", off},
	} {
		opts, _, err := parseOptions(args)
		if err != nil {
			t.Errorf("parseOptions(%v): %v", args, err)
			continue
		}
		if opts.save || opts.noLog || opts.quiet || opts.json || opts.install {
			t.Errorf("parseOptions(%v) read a switch as on", args)
		}
	}
	for _, args := range [][]string{
		{"--save=maybe"}, {"--save="}, {"--install=yes"}, {"--quiet=2"},
	} {
		if _, _, err := parseOptions(args); err == nil {
			t.Errorf("parseOptions(%v) accepted a value it does not know", args)
		}
	}

	// --app keeps its own meaning: an address is a value there, not a switch.
	opts, _, err := parseOptions([]string{"--app=0.0.0.0:8088"})
	if err != nil || opts.app == nil || *opts.app != "0.0.0.0:8088" {
		t.Errorf("parseOptions(--app=0.0.0.0:8088) app = %v, %v", opts.app, err)
	}
}

// The whole way in: the options are parsed, applied and saved, which is the path
// that wrote the password down for --save=false.
func TestSayingNotToSaveDoesNotWriteThePasswordDown(t *testing.T) {
	dir := t.TempDir()
	opts, _, err := parseOptions([]string{"--account=s1234567:topsecret", "--save=false"})
	if err != nil {
		t.Fatalf("parseOptions: %v", err)
	}
	if _, ok := loadForCLI(dir, opts); !ok {
		t.Fatal("the run was refused")
	}
	written, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(written), "topsecret") {
		t.Errorf("--save=false wrote the password into the configuration:\n%s", written)
	}
}

// A lone -- ends the options, so a word that begins with a dash can be passed
// where a word is read, and - alone is a word rather than a typo.
func TestTheOptionsEndAtADoubleDash(t *testing.T) {
	opts, rest, err := parseOptions([]string{"--username=s1234567", "--", "--json", "-x", "status"})
	if err != nil {
		t.Fatalf("parseOptions: %v", err)
	}
	if opts.username == nil || *opts.username != "s1234567" {
		t.Errorf("username = %v, want the option before the terminator", opts.username)
	}
	if opts.json {
		t.Error("--json after -- was read as an option")
	}
	if len(rest) != 3 || rest[0] != "--json" || rest[1] != "-x" || rest[2] != "status" {
		t.Errorf("rest = %v, want the words handed back as they are", rest)
	}

	if _, rest, err := parseOptions([]string{"-"}); err != nil {
		t.Errorf("parseOptions(-): %v", err)
	} else if len(rest) != 1 || rest[0] != "-" {
		t.Errorf("rest = %v, want the - handed back", rest)
	}
}

// A directory named like an option is what a forgotten value makes: --home -cli
// kept the settings in a directory called -cli. The path that says what it means
// is accepted.
func TestAHomeDirectoryNamedLikeAnOptionIsRefused(t *testing.T) {
	for _, args := range [][]string{{"--home", "-cli"}, {"--home=-cli"}, {"--home", "-"}} {
		if _, _, err := parseOptions(args); err == nil {
			t.Errorf("parseOptions(%v) accepted a directory name read as an option", args)
		}
	}
	opts, _, err := parseOptions([]string{"--home=./-cli"})
	if err != nil {
		t.Fatalf("parseOptions: %v", err)
	}
	if opts.home == nil || *opts.home != "./-cli" {
		t.Errorf("home = %v, want the path that names a directory", opts.home)
	}
}

// The command is read wherever it was written, and a shortcut next to a different
// command is refused rather than one of them being preferred silently.
func TestTheCommandIsReadWhereverItWasWritten(t *testing.T) {
	for _, c := range []struct {
		args    []string
		command string
		want    []string
	}{
		{[]string{"status"}, "status", nil},
		{[]string{"login", "--json"}, "login", []string{"--json"}},
		{[]string{"-test-login"}, "login", nil},
		{[]string{"-cli"}, "run", nil},
		{[]string{"config", "--show"}, "config", []string{"--show"}},
		{[]string{"-show", "config"}, "config", []string{"-show"}},
		{[]string{"-cli", "login"}, "run", []string{"login"}},
		{[]string{"-cli", "status"}, "run", []string{"status"}},
		{[]string{"-h", "config"}, "help", nil},
		{[]string{"--version"}, "version", nil},
		{[]string{"--show"}, "", []string{"--show"}},
		{nil, "", nil},
	} {
		command, args, err := invocation(c.args)
		if err != nil {
			t.Errorf("invocation(%v): %v", c.args, err)
			continue
		}
		if command != c.command {
			t.Errorf("invocation(%v) command = %q, want %q", c.args, command, c.command)
		}
		if strings.Join(args, " ") != strings.Join(c.want, " ") {
			t.Errorf("invocation(%v) args = %v, want %v", c.args, args, c.want)
		}
	}

	for _, args := range [][]string{{"-cli", "-test-login"}, {"login", "-cli"}} {
		if _, _, err := invocation(args); err == nil {
			t.Errorf("invocation(%v) accepted two commands", args)
		}
	}

	// A shortcut and the command it stands for say the same thing, and the words
	// after them are what the command reads: this one is refused by the command
	// rather than by the dispatch, see checkCommandArgs.
	if command, args, err := invocation([]string{"-cli", "run"}); err != nil || command != "run" || len(args) != 0 {
		t.Errorf("invocation(-cli run) = %q, %v, %v", command, args, err)
	}
}

// A word after a command is either the one flag that command reads or a mistake:
// dropping it left a script waiting for a report that would never come.
func TestAWordAfterACommandIsRefused(t *testing.T) {
	for _, c := range []struct {
		command string
		args    []string
		ok      bool
	}{
		{"status", nil, true},
		{"status", []string{"extra"}, false},
		{"update", []string{"--install"}, false},
		{"config", []string{"--show"}, true},
		{"config", []string{"-show"}, true},
		{"config", []string{"--shwo"}, false},
		{"version", []string{"extra"}, true},
		{"help", []string{"extra"}, true},
		{"staus", []string{"extra"}, true},
	} {
		err := checkCommandArgs(c.command, c.args)
		if (err == nil) != c.ok {
			t.Errorf("checkCommandArgs(%q, %v) = %v, want ok=%v", c.command, c.args, err, c.ok)
		}
	}
}

// The exit code a script reads has to tell a refused password from a portal that
// could not be asked: only the second one is worth retrying, and retrying the
// first is what locks an account.
func TestTheLoginExitCodeTellsTheFailuresApart(t *testing.T) {
	refused := app.LoginTest{Result: portal.LoginResult{RetCode: "1", Message: "wrong account or password"},
		After: portal.Status{Reachable: true, Known: true}}
	answered := app.LoginTest{Result: portal.LoginResult{Message: "result=\"0\", HTTP 200"},
		After: portal.Status{Reachable: true, Known: true}}
	unanswered := app.LoginTest{Result: portal.LoginResult{Message: "request failed: dial"},
		After: portal.Status{Reachable: true}}
	silent := app.LoginTest{Result: portal.LoginResult{Message: "portal unreachable"}}

	for _, c := range []struct {
		what string
		test app.LoginTest
		want int
	}{
		{"the portal accepted the login", app.LoginTest{Result: portal.LoginResult{Success: true}}, loginSignedIn},
		{"the client was already online", app.LoginTest{AlreadyOnline: true}, loginSignedIn},
		{"the portal answered with its ret_code", refused, loginRefused},
		{"the portal answered a usable state and refused", answered, loginRefused},
		{"the portal could not answer at all", unanswered, loginUnreachable},
		{"the portal could not be asked", silent, loginUnreachable},
	} {
		if got := loginExitCode(c.test); got != c.want {
			t.Errorf("%s: loginExitCode = %d, want %d", c.what, got, c.want)
		}
	}
}

// The settings page is protected by the token in the address it is handed out
// with, so the addresses that other machines can reach have to be told from the
// ones that only this machine can.
func TestAnAddressBeyondThisMachineIsToldApart(t *testing.T) {
	for _, c := range []struct {
		addr string
		want bool
	}{
		{"127.0.0.1:8088", false},
		{"localhost:8088", false},
		{"[::1]:8088", false},
		{"0.0.0.0:8088", true},
		{":8088", true},
		{"10.0.0.5:8088", true},
		{"[2001:db8::1]:8088", true},
		{"somehost:8088", true},
		{"8088", true},
	} {
		if got := servesBeyondThisMachine(c.addr); got != c.want {
			t.Errorf("servesBeyondThisMachine(%q) = %v, want %v", c.addr, got, c.want)
		}
	}
}

// ---------------------------------------------------------------------------
// The password prompt

// A terminal that cannot hide what is typed is not the same thing as one that
// can, and the reader has to be told which one this is: the answer typed visibly
// stays in the scrollback and on whatever records the screen.
func TestThePasswordPromptSaysWhenItCannotHideTheAnswer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stdin")
	if err := os.WriteFile(path, []byte("s3cret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	previous := os.Stdin
	os.Stdin = f
	defer func() { os.Stdin = previous }()

	var secret string
	stdout, stderr := captureOutput(t, func() {
		secret = promptPassword(bufio.NewReader(f), "")
	})
	if secret != "s3cret" {
		t.Errorf("promptPassword = %q, want what was typed", secret)
	}
	if !strings.Contains(stdout, "password: ") {
		t.Errorf("the prompt does not ask for a password:\n%s", stdout)
	}
	if !strings.Contains(stderr, "cannot hide") || !strings.Contains(stderr, "visible") {
		t.Errorf("a prompt that cannot hide the answer said nothing about it:\n%s", stderr)
	}
	if strings.Contains(stdout+stderr, "s3cret") {
		t.Errorf("the password was printed:\n%s%s", stdout, stderr)
	}
}

// ---------------------------------------------------------------------------
// The credentials on the command line

// The password on the command line is readable from the process list by every
// user of the machine, and it is said once per run rather than per check.
func TestACommandLinePasswordIsWarnedAboutOnce(t *testing.T) {
	secret := "topsecret"
	for _, opts := range []options{
		{password: &secret},
		{accounts: []string{"s1234567:topsecret"}},
	} {
		dir := t.TempDir()
		_, stderr := captureOutput(t, func() {
			if _, ok := loadForCLI(dir, opts); !ok {
				t.Error("the run was refused")
			}
		})
		if got := strings.Count(stderr, "process list"); got != 1 {
			t.Errorf("the warning was printed %d times, want once:\n%s", got, stderr)
		}
		if strings.Contains(stderr, "topsecret") {
			t.Errorf("the warning carries the password:\n%s", stderr)
		}
	}

	// An account named without a password is not a secret.
	_, stderr := captureOutput(t, func() { loadForCLI(t.TempDir(), options{accounts: []string{"s1234567"}}) })
	if strings.Contains(stderr, "process list") {
		t.Errorf("a username on its own was warned about as a password:\n%s", stderr)
	}
}

// What systemd hands over belongs to this run and not to the account: the path is
// used, it is named out loud, and --save does not write the environment of this
// run into config.json where every later run would read it.
func TestTheCredentialSystemdHandedOverIsUsedAndNotWrittenDown(t *testing.T) {
	named := writeSecret(t, "fromthefile\n")
	dir := t.TempDir()
	body := fmt.Sprintf(`{"passwordFile":%q,"accounts":[{"username":"s1234567","isps":[""]}]}`, named)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	credDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(credDir, credentialName), []byte("fromsystemd\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREDENTIALS_DIRECTORY", credDir)

	var cfg *config.Config
	var ok bool
	_, stderr := captureOutput(t, func() { cfg, ok = loadForCLI(dir, options{save: true}) })
	if !ok {
		t.Fatal("a run that was handed a credential was refused")
	}
	if cfg.Accounts[0].Password != "fromsystemd" {
		t.Errorf("Password = %q, want the credential", cfg.Accounts[0].Password)
	}
	if !strings.Contains(stderr, credDir) {
		t.Errorf("the password file in use was not named:\n%s", stderr)
	}
	if !strings.Contains(stderr, "replaces the passwordFile") {
		t.Errorf("the file being replaced was not named:\n%s", stderr)
	}

	written, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(written), credDir) {
		t.Errorf("the credential directory of this run was written into config.json:\n%s", written)
	}
	reread, err := config.LoadConfig(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if reread.PasswordFile != named {
		t.Errorf("passwordFile = %q, want the configured %q", reread.PasswordFile, named)
	}
	if strings.Contains(string(written), "fromsystemd") {
		t.Errorf("the credential was written into config.json:\n%s", written)
	}
}

// A credential file any user of the machine can read is said so: it holds a
// password, and the run itself says which file it read it from instead of
// silently taking a secret from somewhere else.
func TestACredentialAnyUserCanReadIsWarnedAbout(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, credentialName)
	if err := os.WriteFile(path, []byte("fromsystemd\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREDENTIALS_DIRECTORY", dir)

	_, stderr := captureOutput(t, func() { loadForCLI(t.TempDir(), options{}) })
	if !strings.Contains(stderr, "any user") {
		t.Errorf("a credential readable by any user was not reported:\n%s", stderr)
	}
	if strings.Contains(stderr, "fromsystemd") {
		t.Errorf("the password was printed:\n%s", stderr)
	}
}

// ---------------------------------------------------------------------------
// The commands, against a portal of the test's own

// fakePortal answers the three requests the portal protocol makes, so a command
// can be run against a portal that is not there. login is the body the login
// request answers with, state the body of the session query.
func fakePortal(t *testing.T, login, state string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("a") {
		case "login":
			fmt.Fprint(w, login)
		case "online_list":
			fmt.Fprint(w, state)
		default:
			fmt.Fprint(w, "<script>v4ip = '10.1.2.3'</script>")
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// portalConfig points the configuration of a run at the portal named, with one
// account to sign in with.
func portalConfig(t *testing.T, dir, base string) {
	t.Helper()
	body := fmt.Sprintf(`{"portalBaseUrl":%q,"eportalUrl":%q,"accounts":[{"username":"s1234567","password":"topsecret","isps":[""]}]}`,
		base+"/", base+"/")
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The status command is the one a monitoring script reads, in both shapes.
func TestTheStatusCommandReadsThePortalAndItsExitCode(t *testing.T) {
	t.Setenv("CREDENTIALS_DIRECTORY", "")
	for _, c := range []struct {
		what  string
		state string
		code  int
		line  string
	}{
		{"this client is signed in", `{"result":1,"online_ip":"10.1.2.3"}`, 0, "online       : true"},
		{"this client is not signed in", `{"result":0,"online_ip":"10.1.2.3"}`, 3, "online       : false"},
		{"the portal answered nothing usable", `{}`, 1, "state_known  : false"},
	} {
		dir := t.TempDir()
		srv := fakePortal(t, `{"result":0}`, c.state)
		portalConfig(t, dir, srv.URL)

		var code int
		var stdout, stderr string
		captureOutput(t, func() {}) // keeps the swap of the streams in one place
		stdout, stderr = captureOutput(t, func() { code = cmdStatus(dir, options{}) })
		if code != c.code {
			t.Errorf("%s: exit code %d, want %d:\n%s", c.what, code, c.code, stderr)
		}
		if !strings.Contains(stdout, c.line) {
			t.Errorf("%s: the report does not hold %q:\n%s", c.what, c.line, stdout)
		}
	}

	// --json prints the same answer as one line, so a script needs no parser.
	dir := t.TempDir()
	srv := fakePortal(t, `{"result":0}`, `{"result":1,"online_ip":"10.1.2.3"}`)
	portalConfig(t, dir, srv.URL)
	var code int
	stdout, _ := captureOutput(t, func() { code = cmdStatus(dir, options{json: true}) })
	if code != 0 {
		t.Errorf("status --json = %d, want 0", code)
	}
	var report statusReport
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatalf("status --json is not one line of JSON: %v, %q", err, stdout)
	}
	if !report.Online || report.State != stateOnline {
		t.Errorf("the report is %+v, want this client online", report)
	}
}

// The login command is the one a retry loop runs, so its exit code has to say
// what to do next: 4 for a refused password, 5 for a portal that could not be
// asked, 1 for a run with nothing to sign in with.
func TestTheLoginCommandTellsTheFailuresApart(t *testing.T) {
	holdSingleInstance(t)
	t.Setenv("CREDENTIALS_DIRECTORY", "")

	dir := t.TempDir()
	srv := fakePortal(t, `{"result":0,"ret_code":1,"msg":"wrong account or password"}`, `{"result":0,"online_ip":"10.1.2.3"}`)
	portalConfig(t, dir, srv.URL)
	var code int
	var stdout, stderr string
	stdout, stderr = captureOutput(t, func() { code = cmdLogin(dir, options{}) })
	if code != loginRefused {
		t.Errorf("a refused password = %d, want %d:\n%s", code, loginRefused, stderr)
	}
	if !strings.Contains(stderr, "do not retry") {
		t.Errorf("the reader was not told not to retry:\n%s", stderr)
	}
	if strings.Contains(stdout+stderr, "topsecret") {
		t.Errorf("the password was printed:\n%s%s", stdout, stderr)
	}

	// Nothing answered: retrying later is the right thing to do, and 4 would stop
	// a monitoring script from trying again.
	other := t.TempDir()
	portalConfig(t, other, "http://127.0.0.1:1")
	stderr = ""
	stdout, stderr = captureOutput(t, func() { code = cmdLogin(other, options{}) })
	if code != loginUnreachable {
		t.Errorf("a portal that cannot be asked = %d, want %d:\n%s", code, loginUnreachable, stderr)
	}

	// No account is a run that cannot start, not a portal problem.
	empty := t.TempDir()
	_, stderr = captureOutput(t, func() { code = cmdLogin(empty, options{}) })
	if code != loginCannotRun {
		t.Errorf("a login with no account = %d, want %d:\n%s", code, loginCannotRun, stderr)
	}
}

// A copy that is already running owns the login: a second request from here would
// race its check loop over one session, which the portal keeps one of per address.
func TestALoginStopsWhenAnotherCopyOwnsIt(t *testing.T) {
	home := holdSingleInstance(t)
	_, stderr, code := runMain(t, home, "--home="+home, "--no-log", "-test-login")
	if code != loginAlreadyRunning {
		t.Errorf("a login next to a running copy = %d, want %d:\n%s", code, loginAlreadyRunning, stderr)
	}
	if !strings.Contains(stderr, "another copy") {
		t.Errorf("the reader was not told which copy signs in:\n%s", stderr)
	}
	// The copy that owns the login is described, not just counted: the settings
	// directory this test holds the lock for, the config.json in it, and - on the
	// systems whose lock can carry one - the pid of the process holding it, which
	// is this test process. Windows names no process: the name of the single copy
	// there is a kernel mutex, see platform/singleinst_windows.go.
	for _, want := range []string{home, filepath.Join(home, "config.json")} {
		if !strings.Contains(stderr, want) {
			t.Errorf("the reader was not told %q:\n%s", want, stderr)
		}
	}
	if runtime.GOOS != "windows" {
		if want := fmt.Sprintf("pid %d", os.Getpid()); !strings.Contains(stderr, want) {
			t.Errorf("the reader was not told %q, the process that owns the login:\n%s", want, stderr)
		}
	}
}

// The run command refuses to start with nothing to sign in with, and refuses a
// configuration it cannot read, both before anything is submitted.
func TestTheRunCommandRefusesToStartWithoutSomethingToSignInWith(t *testing.T) {
	holdSingleInstance(t)
	t.Setenv("CREDENTIALS_DIRECTORY", "")

	dir := t.TempDir()
	var code int
	_, stderr := captureOutput(t, func() { code = cmdRun(dir, options{}) })
	if code != 1 {
		t.Errorf("a run with no account = %d, want 1:\n%s", code, stderr)
	}
	if !strings.Contains(stderr, "no account") {
		t.Errorf("the run did not say what it is missing:\n%s", stderr)
	}

	broken := t.TempDir()
	if err := os.WriteFile(filepath.Join(broken, "config.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, stderr = captureOutput(t, func() { code = cmdRun(broken, options{}) })
	if code != 1 {
		t.Errorf("a run with a configuration that cannot be read = %d, want 1:\n%s", code, stderr)
	}
	if !strings.Contains(stderr, "config error") {
		t.Errorf("the run did not report the configuration:\n%s", stderr)
	}
}

// runCommand is what every command word goes through, so each of them is answered
// here, and a word that names no command is refused rather than run.
func TestRunCommandAnswersEachCommand(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct {
		args []string
		code int
		out  string
		what string
	}{
		{[]string{"version"}, 0, "SDAutoLogin", "version"},
		{[]string{"help"}, 0, "Usage:", "help"},
		{[]string{"staus"}, 2, "unknown command", "a misspelled command"},
		{[]string{"status", "extra"}, 2, "takes no further argument", "a command with a word after it"},
		{[]string{"config", "--show"}, 0, "config_file", "config --show"},
		{[]string{"config", "--shwo"}, 2, "config reads --show", "config with a flag it does not read"},
	} {
		var code int
		var stdout, stderr string
		stdout, stderr = captureOutput(t, func() { code = runCommand(c.args, dir, options{}) })
		if code != c.code {
			t.Errorf("%s: exit code %d, want %d:\n%s", c.what, code, c.code, stderr)
		}
		if !strings.Contains(stdout+stderr, c.out) {
			t.Errorf("%s: %q is not in the answer:\n%s%s", c.what, c.out, stdout, stderr)
		}
	}
}

// refusedWord runs a command line whose only word is word and returns what was
// said about it without the usage text that follows. The usage lists the
// commands, so it holds words and parts of words the assertion would otherwise
// find, and the refusal is what has to keep the word out.
func refusedWord(t *testing.T, word string) (string, int) {
	t.Helper()
	var code int
	var stdout, stderr string
	stdout, stderr = captureOutput(t, func() { code = runCommand([]string{word}, t.TempDir(), options{}) })
	var usage strings.Builder
	printUsage(&usage)
	refusal, _, _ := strings.Cut(stdout+stderr, usage.String())
	return refusal, code
}

// The word a refused command line used to echo is the one a password becomes
// when its option is left out, so the answer names a likely misspelling instead
// of the word: a terminal keeps a scrollback, the log is copied around and the
// journal outlives the token.
func TestABareWordResemblingACommandIsSuggestedAndNotPrinted(t *testing.T) {
	for _, c := range []struct {
		word string
		want string
	}{
		{"runn", `did you mean "run"?`},
		{"staus", `did you mean "status"?`},
		{"updates", `did you mean "update"?`},
	} {
		refusal, code := refusedWord(t, c.word)
		if code != 2 {
			t.Errorf("%q: exit code %d, want 2:\n%s", c.word, code, refusal)
		}
		if !strings.Contains(refusal, c.want) {
			t.Errorf("%q: %q is not in the answer:\n%s", c.word, c.want, refusal)
		}
		if strings.Contains(refusal, c.word) {
			t.Errorf("%q: the word was printed back:\n%s", c.word, refusal)
		}
	}
}

// A word that resembles no command is not printed either. The reader gets what
// happened, where such a word comes from, and the commands, so there is
// something to type without the value being written down.
func TestABareWordNamingNothingIsExplainedWithoutBeingPrinted(t *testing.T) {
	for _, word := range []string{"frobnicate", "zzzz"} {
		refusal, code := refusedWord(t, word)
		if code != 2 {
			t.Errorf("%q: exit code %d, want 2:\n%s", word, code, refusal)
		}
		if strings.Contains(refusal, word) {
			t.Errorf("%q: the word was printed back:\n%s", word, refusal)
		}
		if !strings.Contains(refusal, "a value typed without its option lands here") {
			t.Errorf("%q: the answer does not say what such a word is:\n%s", word, refusal)
		}
		for _, command := range commandWords {
			if !strings.Contains(refusal, command) {
				t.Errorf("%q: the commands offered do not include %q:\n%s", word, command, refusal)
			}
		}
	}
}

// A password typed without its option leaves the password as the only word on
// the line, as in `--username s1234567 SECRET`, and that is the word the
// refusal used to print. Not one byte of the value may reach the output.
func TestAPasswordTypedWithoutItsOptionIsNotPrinted(t *testing.T) {
	dir := t.TempDir()
	const secret = "hunter2-SECRET"
	stdout, stderr, code := runMain(t, dir, "--home="+dir, "--no-log", "--username", "s1234567", secret)
	if code != 2 {
		t.Errorf("a password typed without its option = %d, want 2:\n%s%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout+stderr, "unknown command") {
		t.Errorf("the line was not refused as a command line:\n%s%s", stdout, stderr)
	}
	if strings.Contains(stdout+stderr, secret) || strings.Contains(stdout+stderr, "hunter2") {
		t.Errorf("the password reached the output:\n%s%s", stdout, stderr)
	}
}

// ---------------------------------------------------------------------------
// The configuration directory and the wizard

// MkdirAll leaves a directory that is there alone, and this path comes from
// $XDG_CONFIG_HOME and $HOME on the Unix-like systems and from %AppData% on
// Windows: a directory another user can read is not a place for a configuration
// that may hold a password, and what decides whether it is reachable by another
// user is the mode on one platform and the access list on the other (see
// assertDirectoryIsPrivate).
func TestThePerUserConfigDirectoryIsMadePrivate(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "sdautologin")
	if err := os.MkdirAll(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	// Both spellings of the same place: os.UserConfigDir reads $XDG_CONFIG_HOME
	// on the Unix-like systems and %AppData% on Windows, so a test that set only
	// one of them would read the account's own directory on the other and write
	// into it.
	t.Setenv("XDG_CONFIG_HOME", base)
	t.Setenv("AppData", base)

	got, err := perUserDir()
	if err != nil {
		t.Fatalf("perUserDir: %v", err)
	}
	if got != dir {
		t.Errorf("perUserDir = %q, want %q", got, dir)
	}
	assertDirectoryIsPrivate(t, dir)
}

// The directory checks answer what they find, including the case where the name
// is not a directory at all.
func TestTheDirectoryChecksAnswerWhatTheyFind(t *testing.T) {
	if err := writableDir(t.TempDir()); err != nil {
		t.Errorf("a directory of this test was not writable: %v", err)
	}
	if err := writableDir("/proc/self/not-there"); err == nil {
		t.Error("a directory that cannot be written in was accepted")
	}
	// The list systemBinDir holds is the one a POSIX package installs into. There
	// is no equivalent list on Windows: a copy installed under C:\Program Files is
	// refused for a different reason, that the directory cannot be written in (see
	// writableDir), which is what sends it to the per-user directory, so there is
	// nothing for this function to answer there.
	if runtime.GOOS != "windows" {
		for _, c := range []struct {
			dir  string
			want bool
		}{
			{"/usr/bin", true}, {"/usr/local/sbin", true}, {"/opt/sdautologin", false}, {"/usr", false},
		} {
			if got := systemBinDir(c.dir); got != c.want {
				t.Errorf("systemBinDir(%q) = %v, want %v", c.dir, got, c.want)
			}
		}
	}

	file := filepath.Join(t.TempDir(), "sdautologin")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := makePrivate(file); err == nil {
		t.Errorf("makePrivate(%s) accepted a name that is not a directory", file)
	}
}

// runWizardWithAnswers is the way in on a machine with neither desktop nor
// browser. Its answers are read from stdin, so the whole wizard can be run here.
func runWizardWithAnswers(t *testing.T, dir, answers string) (stdout, stderr string, err error) {
	t.Helper()
	path := filepath.Join(dir, "stdin")
	if err := os.WriteFile(path, []byte(answers), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	previous := os.Stdin
	os.Stdin = f
	defer func() { os.Stdin = previous }()

	cfg, err := config.LoadConfig(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	stdout, stderr = captureOutput(t, func() { err = runSetupWizard(cfg) })
	return stdout, stderr, err
}

// The wizard used to turn the password back on whatever the configuration said: a
// run that came here to change the check interval wrote a plain text password
// into config.json. It now asks, and Enter keeps what is in force.
func TestTheWizardAsksBeforeItWritesThePasswordDown(t *testing.T) {
	dir := t.TempDir()
	stdout, stderr, err := runWizardWithAnswers(t, dir, "3\ns1234567\ntopsecret\n1\n\nn\n")
	if err != nil {
		t.Fatalf("the wizard failed: %v", err)
	}
	if !strings.Contains(stderr, "not written down") {
		t.Errorf("the wizard did not say what the answer means:\n%s", stderr)
	}
	written, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(written), "topsecret") {
		t.Errorf("the answer no still wrote the password into the configuration:\n%s", written)
	}
	reread, err := config.LoadConfig(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if reread.RememberPassword {
		t.Error("the wizard turned the password back on")
	}

	// Enter keeps the answer that is in force, which on a first run is the yes
	// the wizard needs: the same run without an answer writes the password down.
	other := t.TempDir()
	if _, _, err := runWizardWithAnswers(t, other, "3\ns1234567\ntopsecret\n1\n\n\n"); err != nil {
		t.Fatalf("the wizard failed: %v", err)
	}
	saved, err := config.LoadConfig(filepath.Join(other, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !saved.RememberPassword {
		t.Error("Enter at the question turned the password off")
	}
	if saved.Accounts[0].Password != "topsecret" {
		t.Errorf("the wizard did not write the password it was given: %+v", saved.Accounts)
	}

	// The password itself is never printed.
	if strings.Contains(stdout, "topsecret") {
		t.Errorf("the wizard printed the password:\n%s", stdout)
	}
}

// An account that is missing one of the two halves is not written down at all:
// the run it would leave behind reports that there is no account to sign in with,
// pointing at the wizard that just answered that all is well.
func TestTheWizardRefusesAnAccountItCannotSignInWith(t *testing.T) {
	dir := t.TempDir()
	_, stderr, err := runWizardWithAnswers(t, dir, "3\n\n\n1\n\n\n")
	if err == nil {
		t.Fatal("the wizard accepted an account with neither a username nor a password")
	}
	if !strings.Contains(stderr, "a username and a password") {
		t.Errorf("the wizard did not say what the account is missing:\n%s", stderr)
	}
	wrote, readErr := os.ReadFile(filepath.Join(dir, "config.json"))
	if readErr != nil {
		t.Fatal(readErr)
	}
	if strings.Contains(string(wrote), `"username"`) {
		t.Errorf("an account that cannot sign in was written down:\n%s", wrote)
	}
}

// A yes or no question keeps what is in force on anything it does not understand,
// which is what Enter and a mistyped answer have in common.
func TestAYesOrNoQuestionKeepsTheAnswerInForce(t *testing.T) {
	for _, c := range []struct {
		answer  string
		current bool
		want    bool
	}{
		{"y\n", false, true},
		{"yes\n", false, true},
		{"Y\n", true, true},
		{"n\n", true, false},
		{"no\n", false, false},
		{"\n", true, true},
		{"\n", false, false},
		{"maybe\n", false, false},
		{"maybe\n", true, true},
	} {
		in := bufio.NewReader(strings.NewReader(c.answer))
		var got bool
		captureOutput(t, func() { got = promptBool(in, "write it down", c.current) })
		if got != c.want {
			t.Errorf("promptBool(%q, %v) = %v, want %v", c.answer, c.current, got, c.want)
		}
	}
}

// accountGap names what an entry is missing, so the wizard can say which half.
func TestAnAccountGapNamesWhatIsMissing(t *testing.T) {
	for _, c := range []struct {
		username string
		password string
		want     string
	}{
		{"", "", "a username and a password"},
		{"", "secret", "a username"},
		{"s1234567", "", "a password"},
		{"s1234567", "secret", ""},
	} {
		if got := accountGap(config.Account{Username: c.username, Password: c.password}); got != c.want {
			t.Errorf("accountGap(%q, %q) = %q, want %q", c.username, c.password, got, c.want)
		}
	}
}

// ---------------------------------------------------------------------------
// A configuration this build had to repair

// TestARepairedConfigurationLetsTheRunStart: run is the command every package starts
// at boot with nobody to answer it. One probe this build cannot use used to end that
// run with exit 1 before anything was started, so the machine never signed in again.
// The repair is in memory, it is enough to go on with, and the file is left alone.
func TestARepairedConfigurationLetsTheRunStart(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	body := `{
  "accounts": [{"username": "s1234567", "password": "topsecret", "isps": [""]}],
  "probeUrls": ["ftp://example.invalid/probe", "http://probe.example/"]
}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	var cfg *config.Config
	var ok bool
	_, stderr := captureOutput(t, func() { cfg, ok = loadForCLI(dir, options{}) })
	if !ok {
		t.Fatalf("a run with one unusable probe was refused:\n%s", stderr)
	}
	if len(cfg.ProbeURLs) != 1 || cfg.ProbeURLs[0] != "http://probe.example/" {
		t.Errorf("ProbeURLs = %v, want only the entry this build can use", cfg.ProbeURLs)
	}
	for _, want := range []string{"probeUrls[0]", "ftp://example.invalid/probe", "in memory"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("the run did not say %q about the repair:\n%s", want, stderr)
		}
	}
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(stored) != body {
		t.Errorf("a run that repaired the configuration wrote the file:\n--- before\n%s\n--- after\n%s", body, stored)
	}
}

// --save on a repaired load writes the values the run was actually given, since
// those are the ones it uses from now on. The entries this build could not use are
// gone from the file rather than written back into it.
func TestSaveWritesWhatTheRepairLeft(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	body := `{"probeUrls": ["ftp://example.invalid/probe", "http://probe.example/"]}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	var ok bool
	_, stderr := captureOutput(t, func() {
		_, ok = loadForCLI(dir, options{accounts: []string{"s1234567:topsecret"}, save: true})
	})
	if !ok {
		t.Fatalf("--save on a repaired load was refused:\n%s", stderr)
	}
	if !strings.Contains(stderr, "config updated") {
		t.Errorf("the save was not reported:\n%s", stderr)
	}
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var written struct {
		ProbeURLs []string `json:"probeUrls"`
	}
	if err := json.Unmarshal(stored, &written); err != nil {
		t.Fatalf("the saved file cannot be read: %v", err)
	}
	if len(written.ProbeURLs) != 1 || written.ProbeURLs[0] != "http://probe.example/" {
		t.Errorf("probeUrls = %v in the saved file, want only the entry this build can use", written.ProbeURLs)
	}
	if strings.Contains(string(stored), "ftp://example.invalid/probe") {
		t.Errorf("the entry this build could not use was written back into the file:\n%s", stored)
	}
}

// A save writes the file and nothing else: the copy that is already running keeps the
// configuration it read, and on a machine with no tray and no settings page nothing
// else would say so. The line names the reload the way docs/DEPLOYMENT.md does, in the
// three steps it gives for changing a setting on a running service.
func TestASaveSaysThatARunningCopyNeedsAReload(t *testing.T) {
	dir := t.TempDir()
	var ok bool
	_, stderr := captureOutput(t, func() {
		_, ok = loadForCLI(dir, options{accounts: []string{"s1234567:topsecret"}, save: true})
	})
	if !ok {
		t.Fatalf("--save was refused:\n%s", stderr)
	}
	for _, want := range []string{
		"config updated",
		"keeps the settings it read until it is reloaded",
		"systemctl reload sdautologin",
		"kill -HUP <pid>",
	} {
		if !strings.Contains(stderr, want) {
			t.Errorf("the save does not say %q:\n%s", want, stderr)
		}
	}
	// One line, and one line only: a note repeated per saved entry would bury the
	// sentence a reader has to act on.
	if n := strings.Count(stderr, "until it is reloaded"); n != 1 {
		t.Errorf("the note about the running copy is printed %d times, want once:\n%s", n, stderr)
	}

	// A run that saves nothing has nothing to reload, so the line is not there.
	_, stderr = captureOutput(t, func() {
		_, ok = loadForCLI(dir, options{accounts: []string{"s1234567:topsecret"}})
	})
	if !ok {
		t.Fatalf("the run without --save was refused:\n%s", stderr)
	}
	if strings.Contains(stderr, "until it is reloaded") {
		t.Errorf("a run that wrote nothing still asks for a reload:\n%s", stderr)
	}
}

// --save on a file from a newer version is the place the two reasons meet: the run
// goes on with the values it could use, and the write is still refused, so nothing
// may be reported as saved.
func TestSaveIsRefusedOnARepairedFileFromANewerVersion(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	body := `{"schemaVersion": 9, "probeUrls": ["ftp://example.invalid/probe"]}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	var ok bool
	_, stderr := captureOutput(t, func() {
		_, ok = loadForCLI(dir, options{accounts: []string{"s1234567:topsecret"}, save: true})
	})
	if ok {
		t.Fatalf("a save over a file written by a newer version was reported as a run:\n%s", stderr)
	}
	for _, want := range []string{"newer version", "writing the config"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("the refusal does not say %q:\n%s", want, stderr)
		}
	}
	if strings.Contains(stderr, "config updated") {
		t.Errorf("a refused save was reported as a saved configuration:\n%s", stderr)
	}
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(stored) != body {
		t.Errorf("a refused save wrote the file:\n--- before\n%s\n--- after\n%s", body, stored)
	}
}

// A file this build cannot read at all is the other side of the line the repair
// draws: there is nothing in it to go on with, so the run is still refused.
func TestAConfigurationThatCannotBeReadIsStillRefused(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte("{\n  this is not JSON\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := loadForCLI(dir, options{}); ok {
		t.Fatal("a configuration that cannot be read was taken for a repaired one and the run went on")
	}
}

// The settings a machine with no browser would otherwise have to open the settings
// page for are read from the command line, in both the --name=value and the
// --name value spelling.
func TestParseOptionsReadsTheSettingsOptions(t *testing.T) {
	opts, rest, err := parseOptions([]string{
		"--interval=30", "--timeout", "4",
		"--auto-login=false", "--check-internet=0",
		"--verbose-log", "true", "--log-to-file=1",
		"--switch-to-preferred-service=false", "--check-for-updates=true",
		"--update-channel=prerelease", "--language=en",
	})
	if err != nil {
		t.Fatalf("parseOptions: %v", err)
	}
	if len(rest) != 0 {
		t.Fatalf("rest = %q, want nothing left", rest)
	}
	if opts.interval == nil || *opts.interval != 30 {
		t.Errorf("interval = %v, want 30", opts.interval)
	}
	if opts.timeout == nil || *opts.timeout != 4 {
		t.Errorf("timeout = %v, want 4", opts.timeout)
	}
	if opts.autoLogin == nil || *opts.autoLogin {
		t.Errorf("autoLogin = %v, want false", opts.autoLogin)
	}
	if opts.checkInternet == nil || *opts.checkInternet {
		t.Errorf("checkInternet = %v, want false", opts.checkInternet)
	}
	if opts.verboseLog == nil || !*opts.verboseLog {
		t.Errorf("verboseLog = %v, want true", opts.verboseLog)
	}
	if opts.logToFile == nil || !*opts.logToFile {
		t.Errorf("logToFile = %v, want true", opts.logToFile)
	}
	if opts.switchToPreferred == nil || *opts.switchToPreferred {
		t.Errorf("switchToPreferred = %v, want false", opts.switchToPreferred)
	}
	if opts.checkForUpdates == nil || !*opts.checkForUpdates {
		t.Errorf("checkForUpdates = %v, want true", opts.checkForUpdates)
	}
	if opts.updateChannel == nil || *opts.updateChannel != config.UpdateChannelPrerelease {
		t.Errorf("updateChannel = %v, want %q", opts.updateChannel, config.UpdateChannelPrerelease)
	}
	if opts.language == nil || *opts.language != "en" {
		t.Errorf("language = %v, want en", opts.language)
	}
	if !opts.settingsGiven() || !opts.given() {
		t.Error("a line that names settings has nothing to apply")
	}
}

// A value the configuration would silently hold to something else is refused
// while the line is read, so a script hears about it instead of finding a
// different value in the file.
func TestParseOptionsRefusesASettingOutsideItsRange(t *testing.T) {
	for _, args := range [][]string{
		{"--interval=4"},
		{"--interval=86401"},
		{"--interval=fifteen"},
		{"--timeout=1"},
		{"--timeout=901"},
		{"--auto-login=perhaps"},
		{"--verbose-log="},
		{"--update-channel=beta"},
		{"--language=fr"},
	} {
		if _, _, err := parseOptions(args); err == nil {
			t.Errorf("%q was accepted, want it refused", args)
		}
	}

	// The ends of both ranges are taken, and the two names of the channel are read
	// the way the configuration stores them.
	for _, args := range [][]string{
		{"--interval=5"}, {"--interval=86400"}, {"--timeout=2"}, {"--timeout=900"},
		{"--update-channel=stable"}, {"--language=auto"},
	} {
		if _, _, err := parseOptions(args); err != nil {
			t.Errorf("%q was refused: %v", args, err)
		}
	}
}

// optionValueExamples is every option that carries a value, with a value of the
// shape it takes. It is written down once: the check that each one is recorded and
// the check that the usage text names it both read this, so an option added without
// either is one failure rather than an omission nobody notices.
var optionValueExamples = map[string]string{
	"--home":                        "/tmp/sda",
	"--username":                    "s1234567",
	"--password":                    "secret",
	"--password-file":               "/tmp/sda/password",
	"--isp":                         "@zgyd",
	"--account":                     "s1234567:secret@zgyd",
	"--settings":                    "127.0.0.1:8088",
	"--add-account":                 "s7654321:other@cucc",
	"--remove-account":              "s7654321",
	"--set-password":                "s7654321:other",
	"--set-isp":                     "s7654321:@cucc+zgyd",
	"--disable-account":             "s7654321",
	"--enable-account":              "s7654321",
	"--interval":                    "30",
	"--timeout":                     "4",
	"--auto-login":                  "false",
	"--check-internet":              "false",
	"--verbose-log":                 "true",
	"--log-to-file":                 "false",
	"--switch-to-preferred-service": "true",
	"--check-for-updates":           "true",
	"--update-channel":              "prerelease",
	"--language":                    "zh",
	"--portal":                      "http://portal.example/",
	"--eportal":                     "http://eportal.example:801/eportal/",
	"--account-prefix":              ",1,",
	"--probe-url":                   "http://probe.example/generate_204",
	"--off-campus-interval":         "600",
	"--preferred-move-limit":        "3",
	"--campus-cidr":                 "10.9.0.0/16",
}

// knownOption, takesValue, flagOption and the two readers are five lists of the
// same names, and a name added to one of them alone is accepted and then quietly
// does nothing.
func TestEveryOptionThisBuildKnowsIsRecorded(t *testing.T) {
	for name, value := range optionValueExamples {
		if !knownOption(name + "=" + value) {
			t.Errorf("%s is not known, and a value that begins with a dash is read as another option", name)
			continue
		}
		if !takesValue(name) {
			t.Errorf("%s takes no value, so it would be read as a switch", name)
		}
		var opts options
		recorded, err := opts.set(name, value)
		if err != nil {
			t.Errorf("%s was refused: %v", name, err)
		}
		if !recorded {
			t.Errorf("%s is known and does not take a value, and nothing records it", name)
		}
	}

	// --app is the one option whose value is optional, so it is written with an
	// '=' and is not read as a switch.
	var appOptions options
	if !knownOption("--app=127.0.0.1:8088") || takesValue("--app") {
		t.Error("--app is not read as the option whose address may be left out")
	}
	if recorded, err := appOptions.set("--app", "127.0.0.1:8088"); err != nil || !recorded {
		t.Errorf("--app was not recorded: recorded=%v err=%v", recorded, err)
	}

	for _, name := range []string{"--save", "--json", "--install", "--no-log", "--quiet"} {
		if takesValue(name) {
			t.Errorf("%s takes a value, want a switch", name)
		}
		if !knownOption(name) || !flagOption(name) {
			t.Errorf("%s is not read as a switch", name)
		}
		var opts options
		if !opts.setFlag(name, true) {
			t.Errorf("%s is known and no switch records it", name)
		}
	}
}

// The settings are copied onto the configuration, and one that was not given
// leaves what the file holds alone.
func TestApplyToSetsTheSettingsThatWereGiven(t *testing.T) {
	interval, timeout := 30, 4
	autoLogin, checkInternet, verboseLog, logToFile := false, false, true, false
	preferred, updates := false, true
	channel, language := config.UpdateChannelPrerelease, "en"

	cfg := &config.Config{
		CheckIntervalSeconds: 15,
		HTTPTimeoutSeconds:   6,
		AutoLogin:            true,
		CheckInternet:        true,
		VerboseLog:           true,
		LogToFile:            true,
		UpdateChannel:        config.UpdateChannelStable,
		Language:             "auto",
	}
	opts := options{
		interval: &interval, timeout: &timeout,
		autoLogin: &autoLogin, checkInternet: &checkInternet,
		verboseLog: &verboseLog, logToFile: &logToFile,
		switchToPreferred: &preferred, checkForUpdates: &updates,
		updateChannel: &channel, language: &language,
	}
	if err := opts.applyTo(cfg); err != nil {
		t.Fatalf("applyTo: %v", err)
	}
	if cfg.CheckIntervalSeconds != interval || cfg.HTTPTimeoutSeconds != timeout {
		t.Errorf("interval/timeout = %d/%d, want %d/%d",
			cfg.CheckIntervalSeconds, cfg.HTTPTimeoutSeconds, interval, timeout)
	}
	if cfg.AutoLogin || cfg.CheckInternet || !cfg.VerboseLog || cfg.LogToFile {
		t.Errorf("the four switches were not applied: %+v", cfg)
	}
	if cfg.SwitchToPreferredService || !cfg.CheckForUpdates {
		t.Errorf("preferred/updates = %v/%v, want false/true",
			cfg.SwitchToPreferredService, cfg.CheckForUpdates)
	}
	if cfg.UpdateChannel != channel || cfg.Language != language {
		t.Errorf("channel/language = %q/%q, want %q/%q", cfg.UpdateChannel, cfg.Language, channel, language)
	}

	// Nothing given changes nothing: the page and the file are the two other ways
	// to set these, and a run that says nothing about them must not overwrite them.
	snapshot := *cfg
	if err := (options{}).applyTo(cfg); err != nil {
		t.Fatalf("applyTo: %v", err)
	}
	if !reflect.DeepEqual(&snapshot, cfg) {
		t.Errorf("a run that named no setting changed it: %+v, want %+v", cfg, &snapshot)
	}
}

// Each of the settings is applied on its own: a machine is provisioned with the
// one line that names what it needs, and the settings it did not name keep what
// the file holds.
func TestEachSettingIsAppliedOnItsOwn(t *testing.T) {
	interval, timeout := 30, 4
	autoLogin, checkInternet, verboseLog, logToFile := false, false, false, false
	preferred, updates := false, true
	channel, language := config.UpdateChannelPrerelease, "en"

	cases := []struct {
		setting string
		opts    options
		got     func(*config.Config) any
		want    any
	}{
		{"--interval", options{interval: &interval},
			func(c *config.Config) any { return c.CheckIntervalSeconds }, 30},
		{"--timeout", options{timeout: &timeout},
			func(c *config.Config) any { return c.HTTPTimeoutSeconds }, 4},
		{"--auto-login", options{autoLogin: &autoLogin},
			func(c *config.Config) any { return c.AutoLogin }, false},
		{"--check-internet", options{checkInternet: &checkInternet},
			func(c *config.Config) any { return c.CheckInternet }, false},
		{"--verbose-log", options{verboseLog: &verboseLog},
			func(c *config.Config) any { return c.VerboseLog }, false},
		{"--log-to-file", options{logToFile: &logToFile},
			func(c *config.Config) any { return c.LogToFile }, false},
		{"--switch-to-preferred-service", options{switchToPreferred: &preferred},
			func(c *config.Config) any { return c.SwitchToPreferredService }, false},
		{"--check-for-updates", options{checkForUpdates: &updates},
			func(c *config.Config) any { return c.CheckForUpdates }, true},
		{"--update-channel", options{updateChannel: &channel},
			func(c *config.Config) any { return c.UpdateChannel }, config.UpdateChannelPrerelease},
		{"--language", options{language: &language},
			func(c *config.Config) any { return c.Language }, "en"},
	}

	for _, c := range cases {
		cfg := &config.Config{
			CheckIntervalSeconds:     15,
			HTTPTimeoutSeconds:       6,
			AutoLogin:                true,
			CheckInternet:            true,
			VerboseLog:               true,
			LogToFile:                true,
			SwitchToPreferredService: true,
			UpdateChannel:            config.UpdateChannelStable,
			Language:                 "auto",
		}
		if err := c.opts.applyTo(cfg); err != nil {
			t.Errorf("%s: %v", c.setting, err)
			continue
		}
		if got := c.got(cfg); got != c.want {
			t.Errorf("%s: got %v, want %v", c.setting, got, c.want)
		}
	}
}

// Adding an account appends to the list that is there, which is what --account
// cannot do: that option writes the whole list.
func TestAddAccountKeepsTheListThatIsThere(t *testing.T) {
	cfg := &config.Config{Accounts: []config.Account{
		{Username: "first", Password: "one", ISPs: []string{"@zgyd"}},
	}}

	if err := (options{addAccounts: []string{"second:two@cucc+zgyd"}}).applyTo(cfg); err != nil {
		t.Fatalf("applyTo: %v", err)
	}

	if len(cfg.Accounts) != 2 {
		t.Fatalf("Accounts = %+v, want the two entries", cfg.Accounts)
	}
	if got := cfg.Accounts[0]; got.Username != "first" || got.Password != "one" || got.ISPs[0] != "@zgyd" {
		t.Errorf("the entry that was there changed: %+v", got)
	}
	added := cfg.Accounts[1]
	if added.Username != "second" || added.Password != "two" {
		t.Errorf("the added entry is %+v", added)
	}
	if got := added.ISPs; len(got) != 2 || got[0] != "@cucc" || got[1] != "@zgyd" {
		t.Errorf("ISPs = %v, want both service types in the order they were given", got)
	}
	if added.PasswordSource != config.SourceRun {
		t.Errorf("PasswordSource = %q, want %q", added.PasswordSource, config.SourceRun)
	}
}

// An account that is already in the list is refused rather than added twice: the
// one that is there would never be reached.
func TestAddAccountRefusesOneThatIsAlreadyThere(t *testing.T) {
	cfg := &config.Config{Accounts: []config.Account{{Username: "s1234567", ISPs: []string{""}}}}

	err := (options{addAccounts: []string{"s1234567:other"}}).applyTo(cfg)
	if err == nil {
		t.Fatal("the duplicate account was accepted")
	}
	if !strings.Contains(err.Error(), "already in the list") {
		t.Errorf("err = %v, want the one that says the account is already there", err)
	}
	if len(cfg.Accounts) != 1 {
		t.Errorf("Accounts = %+v, want the one entry", cfg.Accounts)
	}
}

// Deleting an entry leaves the rest of the list, passwords and order included.
func TestRemoveAccountLeavesTheOthersAlone(t *testing.T) {
	cfg := &config.Config{Accounts: []config.Account{
		{Username: "first", Password: "one", ISPs: []string{""}},
		{Username: "second", Password: "two", ISPs: []string{"@cucc"}},
		{Username: "third", Password: "three", ISPs: []string{""}},
	}}

	if err := (options{removeAccounts: []string{"second"}}).applyTo(cfg); err != nil {
		t.Fatalf("applyTo: %v", err)
	}

	if len(cfg.Accounts) != 2 {
		t.Fatalf("Accounts = %+v, want the two that were not named", cfg.Accounts)
	}
	if cfg.Accounts[0].Username != "first" || cfg.Accounts[1].Username != "third" {
		t.Errorf("Accounts = %+v, want first and third in that order", cfg.Accounts)
	}
	if cfg.Accounts[1].Password != "three" {
		t.Errorf("the entry after the one removed lost its password: %+v", cfg.Accounts[1])
	}
}

// An account the list does not have is reported by name: silently doing nothing
// leaves a script believing it deleted something.
func TestAnAccountEditRefusesAnAccountThatIsNotThere(t *testing.T) {
	cases := []struct {
		what string
		opts options
		want string
	}{
		{"removing", options{removeAccounts: []string{"nobody"}}, "--remove-account"},
		{"setting a password", options{setPasswords: []string{"nobody:x"}}, "--set-password"},
		{"setting the service types", options{setISPs: []string{"nobody:@zgyd"}}, "--set-isp"},
		{"disabling", options{disabledAccounts: []string{"nobody"}}, "--disable-account"},
		{"enabling", options{enabledAccounts: []string{"nobody"}}, "--enable-account"},
	}

	for _, c := range cases {
		cfg := &config.Config{Accounts: []config.Account{{Username: "s1234567", ISPs: []string{""}}}}
		err := c.opts.applyTo(cfg)
		if err == nil {
			t.Errorf("%s an account that is not there was accepted", c.what)
			continue
		}
		if !strings.Contains(err.Error(), "no account named") || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want it to name %s and the account", c.what, err, c.want)
		}
	}

	// A value that is not written the way the option says is refused here rather
	// than read as an account with an empty password.
	for _, opts := range []options{
		{setPasswords: []string{"s1234567"}},
		{setISPs: []string{"s1234567"}},
		{setPasswords: []string{":secret"}},
	} {
		cfg := &config.Config{Accounts: []config.Account{{Username: "s1234567", ISPs: []string{""}}}}
		if err := opts.applyTo(cfg); err == nil {
			t.Errorf("%+v was accepted, want it refused", opts)
		}
	}
}

// Changing the password of a named account changes that entry and no other, which
// is the reason the option exists: --username writes the list as one entry.
func TestSetPasswordChangesThatEntryOnly(t *testing.T) {
	cfg := &config.Config{Accounts: []config.Account{
		{Username: "first", Password: "one", ISPs: []string{""}},
		{Username: "second", Password: "two", ISPs: []string{"@cucc"}},
	}}

	if err := (options{setPasswords: []string{"second:changed"}}).applyTo(cfg); err != nil {
		t.Fatalf("applyTo: %v", err)
	}

	if cfg.Accounts[0].Password != "one" {
		t.Errorf("the first entry changed: %+v", cfg.Accounts[0])
	}
	second := cfg.Accounts[1]
	if second.Password != "changed" {
		t.Errorf("Password = %q, want the one that was given", second.Password)
	}
	if second.Username != "second" || len(second.ISPs) != 1 || second.ISPs[0] != "@cucc" {
		t.Errorf("the rest of the entry changed: %+v", second)
	}
	if second.PasswordSource != config.SourceRun {
		t.Errorf("PasswordSource = %q, want %q", second.PasswordSource, config.SourceRun)
	}
	// A password holding no colon is one password: the first colon divides it.
	if err := (options{setPasswords: []string{"second:with:colon"}}).applyTo(cfg); err != nil {
		t.Fatalf("applyTo: %v", err)
	}
	if got := cfg.Accounts[1].Password; got != "with:colon" {
		t.Errorf("Password = %q, want the whole value after the account", got)
	}
}

// The service types of one entry, in the order they are to be tried, and the
// campus network as the empty one.
func TestSetISPsChangesThatEntryOnly(t *testing.T) {
	cfg := &config.Config{Accounts: []config.Account{
		{Username: "first", Password: "one", ISPs: []string{"@zgyd"}},
		{Username: "second", Password: "two", ISPs: []string{""}},
	}}

	if err := (options{setISPs: []string{"second:@cucc+zgyd"}}).applyTo(cfg); err != nil {
		t.Fatalf("applyTo: %v", err)
	}

	if got := cfg.Accounts[0].ISPs; len(got) != 1 || got[0] != "@zgyd" {
		t.Errorf("the first entry changed: %v", got)
	}
	if got := cfg.Accounts[1].ISPs; len(got) != 2 || got[0] != "@cucc" || got[1] != "@zgyd" {
		t.Errorf("ISPs = %v, want both types in the order they were given", got)
	}

	// An empty value is the campus network, which is one empty suffix and not an
	// entry that cannot be submitted.
	if err := (options{setISPs: []string{"second:"}}).applyTo(cfg); err != nil {
		t.Fatalf("applyTo: %v", err)
	}
	if got := cfg.Accounts[1].ISPs; len(got) != 1 || got[0] != "" {
		t.Errorf("ISPs = %v, want the campus network", got)
	}
}

// An entry that is suspended keeps its password: that is what the switch is for,
// and deleting the entry to stop it signing in would lose it.
func TestDisablingAnAccountKeepsItsPassword(t *testing.T) {
	cfg := &config.Config{Accounts: []config.Account{
		{Username: "first", Password: "one", ISPs: []string{""}},
		{Username: "second", Password: "two", ISPs: []string{""}},
	}}

	if err := (options{disabledAccounts: []string{"first"}}).applyTo(cfg); err != nil {
		t.Fatalf("applyTo: %v", err)
	}
	if !cfg.Accounts[0].Disabled {
		t.Error("the entry was not suspended")
	}
	if cfg.Accounts[0].Password != "one" {
		t.Errorf("the suspended entry lost its password: %+v", cfg.Accounts[0])
	}
	if cfg.Accounts[1].Disabled {
		t.Error("the entry that was not named was suspended")
	}

	if err := (options{enabledAccounts: []string{"first"}}).applyTo(cfg); err != nil {
		t.Fatalf("applyTo: %v", err)
	}
	if cfg.Accounts[0].Disabled {
		t.Error("the entry was not put back into the list")
	}
}

// --account writes the whole list, so an option that changes one entry of it has
// nothing to be applied to, and which of the two was meant cannot be told.
func TestAnAccountEditIsRefusedWithTheWholeList(t *testing.T) {
	cfg := &config.Config{}
	err := (options{
		accounts:    []string{"first:one"},
		addAccounts: []string{"second:two"},
	}).applyTo(cfg)
	if err == nil {
		t.Fatal("the two were accepted together")
	}
	if !strings.Contains(err.Error(), "writes the whole list") {
		t.Errorf("err = %v, want the one that says --account writes the whole list", err)
	}
}

// A password given to one of the edits is a secret on the command line, and the
// run says so once, as it does for --password.
func TestAPasswordGivenToAnEditIsASecretOnTheCommandLine(t *testing.T) {
	if !(options{addAccounts: []string{"second:two"}}).secretOnTheCommandLine() {
		t.Error("the password of --add-account is not reported as a secret")
	}
	if !(options{setPasswords: []string{"second:two"}}).secretOnTheCommandLine() {
		t.Error("the password of --set-password is not reported as a secret")
	}
	// An account named without a password is not one: the edits are the way to
	// suspend or remove an entry, and that carries no secret.
	if (options{removeAccounts: []string{"second"}}).secretOnTheCommandLine() {
		t.Error("--remove-account carries no password")
	}
}

// What the line asked for is what the next run reads: the password of a new
// account is written down with --save, the way --password's is.
func TestSavingAnAccountEditWritesItDown(t *testing.T) {
	appDir := t.TempDir()
	path := filepath.Join(appDir, "config.json")
	stored, err := config.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	stored.Accounts = []config.Account{{Username: "first", Password: "one", ISPs: []string{""}}}
	stored.RememberPassword = true
	if err := stored.Save(); err != nil {
		t.Fatal(err)
	}

	opts := options{
		addAccounts:      []string{"second:two@cucc"},
		setPasswords:     []string{"first:changed"},
		disabledAccounts: []string{"second"},
		save:             true,
	}
	if _, ok := loadForCLI(appDir, opts); !ok {
		t.Fatal("the run was refused")
	}

	reread, err := config.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(reread.Accounts) != 2 {
		t.Fatalf("Accounts = %+v, want the two entries", reread.Accounts)
	}
	if reread.Accounts[0].Password != "changed" {
		t.Errorf("the first entry kept %q, want the password that was given", reread.Accounts[0].Password)
	}
	second := reread.Accounts[1]
	if second.Username != "second" || second.Password != "two" {
		t.Errorf("the added entry is %+v, want its password written down", second)
	}
	if !second.Disabled {
		t.Error("the suspension was not written down")
	}
}

// The setting a machine with no browser was given without --save is used for this
// run only, and the run says so rather than leaving the reader to find the old
// value in the file.
func TestASettingWithoutSaveIsUsedForThisRunOnly(t *testing.T) {
	appDir := t.TempDir()
	path := filepath.Join(appDir, "config.json")
	stored, err := config.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	stored.Accounts = []config.Account{{Username: "first", Password: "one", ISPs: []string{""}}}
	if err := stored.Save(); err != nil {
		t.Fatal(err)
	}

	interval := 40
	cfg, ok := loadForCLI(appDir, options{interval: &interval})
	if !ok {
		t.Fatal("the run was refused")
	}
	if cfg.CheckIntervalSeconds != interval {
		t.Errorf("interval = %d, want %d for this run", cfg.CheckIntervalSeconds, interval)
	}

	reread, err := config.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if reread.CheckIntervalSeconds == interval {
		t.Errorf("interval = %d, want the file left as it was without --save", reread.CheckIntervalSeconds)
	}
}

// A saved setting is the one the next run reads, and the config command writes it
// and stops there instead of asking the questions the wizard asks: its password
// prompt cannot offer a stored secret without printing it.
func TestSavingASettingWritesItToTheFile(t *testing.T) {
	appDir := t.TempDir()
	path := filepath.Join(appDir, "config.json")
	stored, err := config.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	stored.Accounts = []config.Account{{Username: "first", Password: "one", ISPs: []string{""}}}
	if err := stored.Save(); err != nil {
		t.Fatal(err)
	}

	interval, language, updates := 30, "en", true
	channel := config.UpdateChannelPrerelease
	opts := options{
		interval: &interval, language: &language, checkForUpdates: &updates,
		updateChannel: &channel, save: true,
	}
	if code := cmdConfig(appDir, nil, opts); code != 0 {
		t.Fatalf("cmdConfig = %d, want 0", code)
	}

	reread, err := config.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if reread.CheckIntervalSeconds != interval {
		t.Errorf("interval = %d, want %d", reread.CheckIntervalSeconds, interval)
	}
	if reread.Language != language {
		t.Errorf("language = %q, want %q", reread.Language, language)
	}
	if !reread.CheckForUpdates || reread.UpdateChannel != channel {
		t.Errorf("updates = %v/%q, want true/%q", reread.CheckForUpdates, reread.UpdateChannel, channel)
	}
	if len(reread.Accounts) != 1 || reread.Accounts[0].Password != "one" {
		t.Errorf("Accounts = %+v, want the entry the wizard would have asked about again", reread.Accounts)
	}
}

// The two portal addresses, the account prefix and the probe list are read from
// the command line the way the rest of the page's settings are: a machine with no
// browser and no display is provisioned with one line, and these four were the
// ones left to a hand written config.json.
func TestParseOptionsReadsThePortalSettings(t *testing.T) {
	opts, rest, err := parseOptions([]string{
		"--portal=http://portal.example/",
		"--eportal", "http://eportal.example:801/eportal/",
		"--account-prefix=,1,",
		"--probe-url=http://probe.example/generate_204",
		"--probe-url", "http://other.example/connecttest.txt",
	})
	if err != nil {
		t.Fatalf("parseOptions: %v", err)
	}
	if len(rest) != 0 {
		t.Fatalf("rest = %q, want nothing left", rest)
	}
	if opts.portal == nil || *opts.portal != "http://portal.example/" {
		t.Errorf("portal = %v, want the address that was given", opts.portal)
	}
	if opts.eportal == nil || *opts.eportal != "http://eportal.example:801/eportal/" {
		t.Errorf("eportal = %v, want the address that was given", opts.eportal)
	}
	if opts.accountPrefix == nil || *opts.accountPrefix != ",1," {
		t.Errorf("accountPrefix = %v, want the prefix that was given", opts.accountPrefix)
	}
	want := []string{"http://probe.example/generate_204", "http://other.example/connecttest.txt"}
	if !reflect.DeepEqual(opts.probeURLs, want) || !opts.probesGiven {
		t.Errorf("probeURLs = %v (given %v), want %v", opts.probeURLs, opts.probesGiven, want)
	}
	if !opts.settingsGiven() || !opts.given() {
		t.Error("a line that names these settings has nothing to apply")
	}
}

// Each of the four is applied on its own, and the settings it was not given keep
// what the file holds: a machine is provisioned with the one line that names what
// it needs.
func TestEachPortalSettingIsAppliedOnItsOwn(t *testing.T) {
	portal, eportal, prefix := "http://portal.example/", "http://eportal.example/", ",1,"
	probes := []string{"http://probe.example/generate_204"}

	cases := []struct {
		setting string
		opts    options
		got     func(*config.Config) any
		want    any
	}{
		{"--portal", options{portal: &portal},
			func(c *config.Config) any { return c.PortalBaseURL }, portal},
		{"--eportal", options{eportal: &eportal},
			func(c *config.Config) any { return c.EportalURL }, eportal},
		{"--account-prefix", options{accountPrefix: &prefix},
			func(c *config.Config) any { return c.AccountPrefix }, prefix},
		{"--probe-url", options{probeURLs: probes, probesGiven: true},
			func(c *config.Config) any { return c.ProbeURLs }, probes},
	}

	for _, c := range cases {
		cfg := &config.Config{
			PortalBaseURL: "http://10.9.1.3/",
			EportalURL:    "http://10.9.1.3:801/eportal/",
			AccountPrefix: ",0,",
			ProbeURLs:     []string{"http://a.example/", "http://b.example/"},
		}
		if err := c.opts.applyTo(cfg); err != nil {
			t.Errorf("%s: %v", c.setting, err)
			continue
		}
		if got := c.got(cfg); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.setting, got, c.want)
		}
		if !c.opts.settingsGiven() {
			t.Errorf("%s: a setting that was given is not recorded as one", c.setting)
		}
	}
}

// A value the configuration would replace in memory is refused while the line is
// read, so a script hears about it instead of finding the shipped default in the
// file after a save that reported success.
func TestParseOptionsRefusesAnAddressTheConfigurationWouldReplace(t *testing.T) {
	for _, c := range []struct {
		what  string
		arg   string
		names string
	}{
		{"--portal with no value", "--portal=", "--portal"},
		{"--portal with no scheme", "--portal=10.9.1.3", "--portal"},
		{"--portal with a fragment", "--portal=http://10.9.1.3/#portal", "--portal"},
		{"--eportal on another scheme", "--eportal=ftp://10.9.1.3/eportal/", "--eportal"},
		{"--eportal with a control character", "--eportal=http://10.9.1.3/\x7f", "--eportal"},
		{"--account-prefix empty", "--account-prefix=", "--account-prefix"},
		{"--account-prefix with a space", "--account-prefix=,0 ,", "--account-prefix"},
		{"--account-prefix with a query character", "--account-prefix=,0,?", "--account-prefix"},
		{"--account-prefix with a tab", "--account-prefix=,\t0,", "--account-prefix"},
		{"--probe-url with a control character", "--probe-url=http://10.9.1.3/\x01", "--probe-url"},
	} {
		_, _, err := parseOptions([]string{c.arg})
		if err == nil {
			t.Errorf("%s (%q) was accepted, want it refused", c.what, c.arg)
			continue
		}
		if !strings.Contains(err.Error(), c.names) {
			t.Errorf("%s: err = %v, want it to name %s", c.what, err, c.names)
		}
	}

	// What the configuration does keep is taken, the ends of the prefix rule and
	// the two schemes included.
	for _, arg := range []string{
		"--portal=https://10.9.1.3/",
		"--eportal=http://10.9.1.3:801/eportal/",
		"--account-prefix=,0,",
		"--account-prefix=,",
		"--probe-url=http://connectivitycheck.gstatic.com/generate_204",
	} {
		if _, _, err := parseOptions([]string{arg}); err != nil {
			t.Errorf("%q was refused: %v", arg, err)
		}
	}
}

// The refusal is the exit code a script reads, and it comes before anything is
// written: a value that only failed at Save would be in the file as the shipped
// default with the run having reported success.
func TestAnUnusablePortalSettingEndsTheRunWithTwo(t *testing.T) {
	for _, c := range []struct{ arg, want string }{
		{"--portal=http://10.9.1.3/#fragment", "--portal"},
		{"--eportal=10.9.1.3", "--eportal"},
		{"--account-prefix=,0,?x", "--account-prefix"},
		{"--probe-url=10.9.1.3", "--probe-url 1"},
	} {
		home := t.TempDir()
		_, stderr, code := runMain(t, home, "--home="+home, "--no-log", "config", "--show", c.arg)
		if code != 2 {
			t.Errorf("%s: the program ended with %d, want 2", c.arg, code)
		}
		if !strings.Contains(stderr, c.want) {
			t.Errorf("%s: the refusal does not name %s:\n%s", c.arg, c.want, stderr)
		}
		if _, err := os.Stat(filepath.Join(home, "config.json")); !os.IsNotExist(err) {
			t.Errorf("%s: a configuration file was written by a line that was refused (%v)", c.arg, err)
		}
	}
}

// --probe-url names the whole list, the way --account names the whole login list:
// what it names replaces the configured addresses, and leaving the option out
// leaves them alone.
func TestTheProbeUrlsGivenReplaceTheList(t *testing.T) {
	configured := []string{"http://a.example/", "http://b.example/", "http://c.example/"}
	cfg := &config.Config{ProbeURLs: configured}

	given := options{probeURLs: []string{"http://d.example/generate_204", "http://e.example/"}, probesGiven: true}
	if err := given.applyTo(cfg); err != nil {
		t.Fatalf("applyTo: %v", err)
	}
	if want := given.probeURLs; !reflect.DeepEqual(cfg.ProbeURLs, want) {
		t.Errorf("ProbeURLs = %v, want %v", cfg.ProbeURLs, want)
	}

	kept := &config.Config{ProbeURLs: append([]string{}, configured...)}
	if err := (options{}).applyTo(kept); err != nil {
		t.Fatalf("applyTo: %v", err)
	}
	if !reflect.DeepEqual(kept.ProbeURLs, configured) {
		t.Errorf("ProbeURLs = %v, want the configured %v left alone", kept.ProbeURLs, configured)
	}
}

// An empty value is a value: it says no probe is made, which is a state the
// configuration keeps (ProbeInternet answers true with no address to ask), and it
// is written as an empty list rather than as a missing key.
func TestAnEmptyProbeUrlListMeansNoProbe(t *testing.T) {
	opts, rest, err := parseOptions([]string{"--probe-url="})
	if err != nil || len(rest) != 0 {
		t.Fatalf("parseOptions(--probe-url=) = %v, %v, want an empty list read", err, rest)
	}
	if !opts.probesGiven {
		t.Errorf("probeURLs = %v (given %v), want the empty value recorded as one that was given", opts.probeURLs, opts.probesGiven)
	}

	appDir := t.TempDir()
	path := filepath.Join(appDir, "config.json")
	stored, err := config.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	stored.Accounts = []config.Account{{Username: "first", Password: "one", ISPs: []string{""}}}
	stored.ProbeURLs = []string{"http://a.example/", "http://b.example/"}
	if err := stored.Save(); err != nil {
		t.Fatal(err)
	}

	opts.save = true
	cfg, ok := loadForCLI(appDir, opts)
	if !ok {
		t.Fatal("the run was refused")
	}
	if len(cfg.ProbeURLs) != 0 || cfg.ProbeURLs == nil {
		t.Fatalf("ProbeURLs = %#v, want the empty list this run asked for", cfg.ProbeURLs)
	}

	raw := readOutput(t, path)
	if !strings.Contains(raw, `"probeUrls": []`) {
		t.Errorf("the file does not hold an empty list:\n%s", raw)
	}
	reread, err := config.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(reread.ProbeURLs) != 0 {
		t.Errorf("ProbeURLs = %v, want none on the next start either", reread.ProbeURLs)
	}
}

// A list is written on one line, so the refusal says which of its entries is not
// an address: "one of these is wrong" leaves the reader counting.
func TestABadProbeUrlNamesWhichEntryItIs(t *testing.T) {
	_, _, err := parseOptions([]string{
		"--probe-url=http://ok.example/",
		"--probe-url=10.9.1.3",
		"--probe-url=http://later.example/",
	})
	if err == nil {
		t.Fatal("a bad address in the middle of the list was accepted")
	}
	if !strings.Contains(err.Error(), "--probe-url 2") {
		t.Errorf("err = %v, want the second entry named", err)
	}
	if strings.Contains(err.Error(), "--probe-url 1 ") || strings.Contains(err.Error(), "--probe-url 3") {
		t.Errorf("err = %v, want only the entry that is wrong", err)
	}
}

// The four settings on one line, written down by --save, read back by the command
// that prints the configuration. This is the assertion that covers both halves at
// once: a value that only passed the parse would be replaced on the way in, and a
// value that only passed the write would not have been refused at all.
func TestSavingThePortalSettingsWritesThemDown(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "config.json")
	stored, err := config.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	stored.Accounts = []config.Account{{Username: "first", Password: "one", ISPs: []string{""}}}
	if err := stored.Save(); err != nil {
		t.Fatal(err)
	}

	const (
		portal  = "http://portal.example/"
		eportal = "http://eportal.example:801/eportal/"
		prefix  = ",1,"
		probeA  = "http://probe.example/generate_204"
		probeB  = "http://other.example/connecttest.txt"
	)
	_, stderr, code := runMain(t, home, "--home="+home, "--no-log", "config", "--show", "--save",
		"--portal="+portal, "--eportal="+eportal, "--account-prefix="+prefix,
		"--probe-url="+probeA, "--probe-url="+probeB)
	if code != 0 {
		t.Fatalf("the run ended with %d, want 0:\n%s", code, stderr)
	}

	out, readErr, code := runMain(t, home, "--home="+home, "--no-log", "config", "--show")
	if code != 0 {
		t.Fatalf("reading the configuration back ended with %d:\n%s", code, readErr)
	}
	for _, want := range []string{
		`prefix=",1,"`,
		`portal="http://portal.example/"`,
		`eportal="http://eportal.example:801/eportal/"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the configuration reads back without %s:\n%s", want, out)
		}
	}

	// The probe list has no column of its own in that print, so it is read from the
	// file the run wrote, and through the reader the next start uses.
	reread, err := config.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{probeA, probeB}; !reflect.DeepEqual(reread.ProbeURLs, want) {
		t.Errorf("ProbeURLs = %v, want %v", reread.ProbeURLs, want)
	}
	if reread.PortalBaseURL != portal || reread.EportalURL != eportal || reread.AccountPrefix != prefix {
		t.Errorf("the file holds portal=%q eportal=%q prefix=%q, want the values that were given",
			reread.PortalBaseURL, reread.EportalURL, reread.AccountPrefix)
	}
}

// The three settings of the campus gate are read off the command line the way the
// settings page writes them, so a machine with no browser can be provisioned with
// them.
func TestParseOptionsReadsTheGateSettings(t *testing.T) {
	opts, rest, err := parseOptions([]string{
		"--off-campus-interval=600",
		"--preferred-move-limit", "0",
		"--campus-cidr=10.9.0.0/16",
		"--campus-cidr", "fd00::/8",
	})
	if err != nil {
		t.Fatalf("parseOptions: %v", err)
	}
	if len(rest) != 0 {
		t.Fatalf("rest = %q, want nothing left", rest)
	}
	if opts.offCampusInterval == nil || *opts.offCampusInterval != 600 {
		t.Errorf("offCampusInterval = %v, want 600", opts.offCampusInterval)
	}
	if opts.preferredMoveLimit == nil || *opts.preferredMoveLimit != 0 {
		t.Errorf("preferredMoveLimit = %v, want the 0 that means no limit", opts.preferredMoveLimit)
	}
	want := []string{"10.9.0.0/16", "fd00::/8"}
	if !reflect.DeepEqual(opts.campusCIDRs, want) || !opts.cidrsGiven {
		t.Errorf("campusCIDRs = %v (given %v), want %v", opts.campusCIDRs, opts.cidrsGiven, want)
	}
	if !opts.settingsGiven() || !opts.given() {
		t.Error("a line that names these settings has nothing to apply")
	}
}

// A value the configuration would hold to something else is refused while the line
// is read, so a script hears about it instead of finding a different value in the
// file: the wait is held to the interval's range, and a count of attempts below
// zero is not a count.
func TestParseOptionsRefusesAGateSettingOutsideItsRange(t *testing.T) {
	for _, args := range [][]string{
		{"--off-campus-interval=4"},
		{"--off-campus-interval=86401"},
		{"--off-campus-interval=ten"},
		{"--preferred-move-limit=-1"},
		{"--preferred-move-limit=three"},
		{"--campus-cidr=10.9.1.3"},
		{"--campus-cidr=not-a-range"},
	} {
		if _, _, err := parseOptions(args); err == nil {
			t.Errorf("%q was accepted, want it refused", args)
		}
	}

	// The ends of the range are taken, and an empty range is the value that says no
	// range is used.
	for _, args := range [][]string{
		{"--off-campus-interval=5"}, {"--off-campus-interval=86400"},
		{"--preferred-move-limit=0"}, {"--campus-cidr="},
	} {
		if _, _, err := parseOptions(args); err != nil {
			t.Errorf("%q was refused: %v", args, err)
		}
	}
}

// The values arrive where the configuration keeps them, and an option that was not
// given leaves what the file holds alone.
func TestApplyToSetsTheGateSettings(t *testing.T) {
	offCampus, limit := 900, 5
	cidrs := []string{"10.9.0.0/16", "fd00::/8"}
	opts := options{offCampusInterval: &offCampus, preferredMoveLimit: &limit, campusCIDRs: cidrs, cidrsGiven: true}

	cfg := &config.Config{OffCampusCheckSeconds: 600, PreferredMoveLimit: 3, CampusCIDRs: []string{"192.168.0.0/16"}}
	if err := opts.applyTo(cfg); err != nil {
		t.Fatalf("applyTo: %v", err)
	}
	if cfg.OffCampusCheckSeconds != offCampus || cfg.PreferredMoveLimit != limit {
		t.Errorf("offCampus=%d preferredMoveLimit=%d, want %d and %d",
			cfg.OffCampusCheckSeconds, cfg.PreferredMoveLimit, offCampus, limit)
	}
	if !reflect.DeepEqual(cfg.CampusCIDRs, cidrs) {
		t.Errorf("CampusCIDRs = %q, want the list the line named: %q", cfg.CampusCIDRs, cidrs)
	}

	// No option at all is not the same as an empty list: what the file holds stays.
	cfg.CampusCIDRs = []string{"192.168.0.0/16"}
	var none options
	if err := none.applyTo(cfg); err != nil {
		t.Fatalf("applyTo with nothing given: %v", err)
	}
	if !reflect.DeepEqual(cfg.CampusCIDRs, []string{"192.168.0.0/16"}) {
		t.Errorf("a line that names no range changed the list to %q", cfg.CampusCIDRs)
	}
	if cfg.OffCampusCheckSeconds != offCampus || cfg.PreferredMoveLimit != limit {
		t.Errorf("a line that names neither count changed them: offCampus=%d preferredMoveLimit=%d",
			cfg.OffCampusCheckSeconds, cfg.PreferredMoveLimit)
	}
}

// An empty range is a state of its own, the way an empty probe is: it says the
// criterion is the portal alone, so the list is replaced with nothing rather than
// left as it was.
func TestAnEmptyCampusRangeClearsTheList(t *testing.T) {
	opts, _, err := parseOptions([]string{"--campus-cidr="})
	if err != nil {
		t.Fatalf("parseOptions: %v", err)
	}
	cfg := &config.Config{CampusCIDRs: []string{"192.168.0.0/16"}}
	if err := opts.applyTo(cfg); err != nil {
		t.Fatalf("applyTo: %v", err)
	}
	if len(cfg.CampusCIDRs) != 0 {
		t.Errorf("CampusCIDRs = %q, want the list cleared", cfg.CampusCIDRs)
	}
}

// The usage text and the program have to describe the same budget: the limit counts
// the refusals the portal answers with, and a sign-in that times out or cannot be made
// costs nothing of it. See preferredMoveLimit in internal/service, and the page's own
// hint, which the fifth pass already held to this.
func TestTheUsageSaysARefusalIsWhatSpendsTheMoveLimit(t *testing.T) {
	text := usageText(t)
	at := strings.Index(text, "--preferred-move-limit=N")
	if at < 0 {
		t.Fatal("the usage text does not name --preferred-move-limit")
	}
	option := text[at:]
	if end := strings.Index(option, "\n  --campus-cidr"); end > 0 {
		option = option[:end]
	}
	for _, want := range []struct{ what, word string }{
		{"that the portal is what refuses", "portal"},
		{"that a refusal is what is counted", "refusals"},
		{"that a timeout is not one of them", "times out"},
		{"that the program stops on its own", "stops asking"},
		{"that a session which does not move is left to the reader", "left to the reader"},
	} {
		if !strings.Contains(option, want.word) {
			t.Errorf("the option's line does not say %s (%q):\n%s", want.what, want.word, option)
		}
	}
	// The wording this replaced counted sign-ins spent, which is not what the program
	// counts, and a reader budgeting logins from it reads the wrong number.
	if strings.Contains(option, "may be spent") {
		t.Errorf("the option's line counts sign-ins again:\n%s", option)
	}
}

// The usage text is the only list of options a reader has without opening the
// documentation, so an option this build reads and the text does not name is one
// nobody finds. The names come from the one list optionValueExamples holds, plus the
// switches and the option whose address may be left out.
func TestTheUsageNamesEveryOptionThisBuildKnows(t *testing.T) {
	var usage strings.Builder
	printUsage(&usage)
	text := usage.String()

	checked := 0
	for name := range optionValueExamples {
		checked++
		if !strings.Contains(text, name) {
			t.Errorf("the usage text does not name %s, so a reader cannot find it", name)
		}
	}
	for _, name := range []string{"--save", "--json", "--install", "--no-log", "--quiet", "--app"} {
		if !strings.Contains(text, name) {
			t.Errorf("the usage text does not name the switch %s", name)
		}
	}
	if checked == 0 {
		t.Fatal("not one option was compared against the usage text")
	}
}
