package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"sdautologin/internal/config"
	"sdautologin/internal/i18n"
	"sdautologin/internal/logging"
)

// These are about the one setting the settings page saves on its own. A save is
// the whole configuration and is refused as a whole, so a language waiting for one
// waited for an account to exist: on a first run the page could be in a language
// the reader could not read and could not change. The language is saved by itself
// now, and the rest of what a save is stays refused the way it was.

// languageServer starts a settings server on a configuration that is already
// loaded, and hands back the server and the shared state both read from.
func languageServer(t *testing.T, cfg *config.Config) (*Server, *AppState) {
	t.Helper()

	state := New(cfg)
	server := NewServer(state, "", nil)
	t.Cleanup(server.Stop)
	t.Cleanup(state.Stop)
	if _, err := server.URL(); err != nil {
		t.Fatalf("URL: %v", err)
	}
	// Which language the interface is in is one variable for the whole process, so a
	// test that changes it puts it back for the ones after it.
	t.Cleanup(func() { i18n.SetLang(i18n.LangAuto) })
	return server, state
}

// fileKeys reads a configuration file as the JSON document it is, so that a test
// can say what a write did to the keys of it rather than to the fields of it.
func fileKeys(t *testing.T, path string) map[string]any {
	t.Helper()

	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	out := map[string]any{}
	if err := json.Unmarshal(text, &out); err != nil {
		t.Fatalf("the file is not a JSON document: %v\n%s", err, text)
	}
	return out
}

// postSave is the save the page makes for every other field: the whole
// configuration, posted at once.
func postSave(t *testing.T, server *Server, body string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequest(http.MethodPost, "/api/config", bytes.NewReader([]byte(body)))
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: server.session})
	req.Header.Set("X-Auth-Token", server.session)
	rec := httptest.NewRecorder()
	server.handleConfig(rec, req)
	return rec
}

// TestTheLanguageIsSavedOnFirstRun covers the case the whole-save refusal left a
// reader in: a first run has no account in the list, so nothing can be saved, and
// the language is not a setting that waits for an account to exist. The save is
// still refused as a whole - that answer does not change - and the language goes
// through on its own.
func TestTheLanguageIsSavedOnFirstRun(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg, err := config.LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	server, state := languageServer(t, cfg)

	rec := postSave(t, server, `{"accounts":[]}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("the whole save: status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "err.accountsRequired") {
		t.Fatalf("the whole save was refused without naming the account list: %s", rec.Body.String())
	}

	rec = postAction(t, server, `{"action":"setLanguage","lang":"zh"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("the language save: status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var reply struct {
		OK          bool   `json:"ok"`
		Lang        string `json:"lang"`
		LangSetting string `json:"langSetting"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil {
		t.Fatalf("the reply is not JSON: %v (body %s)", err, rec.Body.String())
	}
	if !reply.OK || reply.LangSetting != "zh" || reply.Lang != "zh" {
		t.Errorf("the reply is %+v, want the language that was saved and the one showing", reply)
	}
	if got := state.Config().Language; got != "zh" {
		t.Errorf("the running configuration holds language %q, want zh", got)
	}
	if got := i18n.CurrentLang(); got != i18n.LangZH {
		t.Errorf("the interface is in %q, want zh: the change was saved and not applied", got)
	}
	if got := fileKeys(t, path)["language"]; got != "zh" {
		t.Errorf("the file holds language %v, want zh: the next start would not know", got)
	}

	// The page words itself from the bootstrap, so that is where the change has to
	// be readable as well.
	req := httptest.NewRequest(http.MethodGet, "/api/bootstrap", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: server.session})
	req.Header.Set("X-Auth-Token", server.session)
	opened := httptest.NewRecorder()
	server.handleBootstrap(opened, req)
	if opened.Code != http.StatusOK {
		t.Fatalf("bootstrap: status = %d, want 200: %s", opened.Code, opened.Body.String())
	}
	if !strings.Contains(opened.Body.String(), `"langSetting":"zh"`) {
		t.Errorf("the page is not told the language that is saved: %s", opened.Body.String())
	}
}

// TestSavingAutoAnswersWhatItShows covers the difference the page needs told
// apart: what is kept ("auto") and what is showing are two answers, since auto is
// resolved against the machine when it is applied. The page words itself from the
// second one.
func TestSavingAutoAnswersWhatItShows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg, err := config.LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	cfg.Language = string(i18n.LangZH)
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	cfg, err = config.LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	server, _ := languageServer(t, cfg)

	rec := postAction(t, server, `{"action":"setLanguage","lang":"auto"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var reply struct {
		Lang        string `json:"lang"`
		LangSetting string `json:"langSetting"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil {
		t.Fatalf("the reply is not JSON: %v (body %s)", err, rec.Body.String())
	}
	if reply.LangSetting != "auto" {
		t.Errorf("the reply keeps %q, want auto", reply.LangSetting)
	}
	if got := string(i18n.CurrentLang()); reply.Lang != got {
		t.Errorf("the reply says %q is showing, want %q: that is what the page applies", reply.Lang, got)
	}
	if reply.Lang != string(i18n.LangZH) && reply.Lang != string(i18n.LangEN) {
		t.Errorf("the reply says %q is showing, want zh or en: auto never shows as auto", reply.Lang)
	}
	if got := fileKeys(t, path)["language"]; got != "auto" {
		t.Errorf("the file holds language %v, want auto", got)
	}
}

// TestALanguageSaveWritesNothingElse is what makes saving the language alone safe:
// the file comes out as it went in with the language set on top of it, down to the
// keys this build has no field for and the password the reader asked to keep.
func TestALanguageSaveWritesNothingElse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg, err := config.LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	// A value of its own in every kind of field, so a write of something other than
	// the language shows up as a difference rather than as a default that happens to
	// be the same on both sides.
	cfg.CheckIntervalSeconds = 37
	cfg.HTTPTimeoutSeconds = 9
	cfg.OffCampusCheckSeconds = 601
	cfg.PreferredMoveLimit = 3
	cfg.VerboseLog = true
	cfg.RememberPassword = true
	cfg.PortalBaseURL = "http://10.9.1.3/"
	cfg.CampusCIDRs = []string{"10.0.0.0/8"}
	cfg.ProbeURLs = []string{"http://example.com/generate_204"}
	cfg.Accounts = []config.Account{{Username: "s1234567", Password: "p@ss", ISPs: []string{"", "@cucc"}}}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}

	// A key a version after this one added: the file keeps it, and a write made from
	// the fields of this build alone would drop it.
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const future = `"aKeyAFutureBuildAdded": "keep me",`
	patched := strings.Replace(string(stored), `"language": "auto",`,
		`"language": "auto",`+"\n  "+future, 1)
	if patched == string(stored) {
		t.Fatalf("the file has no language line to put a key beside:\n%s", stored)
	}
	if err := os.WriteFile(path, []byte(patched), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = config.LoadConfig(path)
	if err != nil {
		t.Fatalf("a file with a key this build has no field for still has to load: %v", err)
	}
	server, state := languageServer(t, cfg)
	before := fileKeys(t, path)

	rec := postAction(t, server, `{"action":"setLanguage","lang":"en"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	after := fileKeys(t, path)
	if got := after["language"]; got != "en" {
		t.Errorf("the file holds language %v, want en", got)
	}
	// The language and nothing else: the two documents are compared key by key, so a
	// field that came back as a zero value, a list that lost its order or a key this
	// build cannot read is a difference and not a rewriting nobody looks at.
	delete(before, "language")
	delete(after, "language")
	if !reflect.DeepEqual(before, after) {
		t.Errorf("the language save changed the rest of the file:\nbefore %v\nafter  %v", before, after)
	}
	if kept, err := os.ReadFile(path); err != nil {
		t.Fatal(err)
	} else if !strings.Contains(string(kept), "p@ss") {
		t.Errorf("the file lost the password the reader asked to keep:\n%s", kept)
	}
	// What the program runs on afterwards is the same configuration with the language
	// set, and not a copy of the defaults the save happened to build.
	if got := state.Config().CheckIntervalSeconds; got != 37 {
		t.Errorf("checkIntervalSeconds = %d after the language save, want 37", got)
	}
	if got := state.Config().Accounts; len(got) != 1 || got[0].Username != "s1234567" {
		t.Errorf("Accounts = %+v after the language save, want the entry that was there", got)
	}
}

// TestALanguageTheProgramDoesNotHaveIsRefused covers the other half of taking the
// value on its own: the action has the three values the string table has, and a
// request naming anything else is answered with a refusal the page can word. The
// file is not touched: a request that is not understood is not a change.
func TestALanguageTheProgramDoesNotHaveIsRefused(t *testing.T) {
	for _, body := range []string{
		`{"action":"setLanguage","lang":"de"}`,
		`{"action":"setLanguage","lang":""}`,
		`{"action":"setLanguage"}`,
	} {
		t.Run(body, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			cfg, err := config.LoadConfig(path)
			if err != nil {
				t.Fatalf("LoadConfig: %v", err)
			}
			cfg.Language = string(i18n.LangZH)
			if err := cfg.Save(); err != nil {
				t.Fatal(err)
			}
			cfg, err = config.LoadConfig(path)
			if err != nil {
				t.Fatalf("LoadConfig: %v", err)
			}
			server, state := languageServer(t, cfg)
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			showing := i18n.CurrentLang()

			rec := postAction(t, server, body)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), "err.badRequest") {
				t.Errorf("the refusal names no wording the page has: %s", rec.Body.String())
			}
			after, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, after) {
				t.Error("a request that was refused was written to the file")
			}
			if got := state.Config().Language; got != string(i18n.LangZH) {
				t.Errorf("the running configuration holds %q, want the zh it had", got)
			}
			if got := i18n.CurrentLang(); got != showing {
				t.Errorf("the interface is in %q, want the %q it was in", got, showing)
			}
		})
	}
}

// TestTheWholeOfASaveIsStillRefusedAsOne covers what the language's own action must
// not change: the request the audit reports is answered with the same two keys it
// was answered with, as one refusal of the save, and it leaves the language the
// reader chose exactly where it was.
func TestTheWholeOfASaveIsStillRefusedAsOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg, err := config.LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	cfg.Language = string(i18n.LangZH)
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	cfg, err = config.LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	server, state := languageServer(t, cfg)

	// The two refusals at once, which is what the reader saw: no account, and an
	// interval this program cannot use. It is one refusal of the save, answered with
	// the number-range key and both field paths.
	rec := postSave(t, server, `{"accounts":[],"checkIntervalSeconds":999999}`)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500: %s", rec.Code, rec.Body.String())
	}
	var answer struct {
		OK     bool              `json:"ok"`
		Error  string            `json:"error"`
		Errors map[string]string `json:"errors"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil {
		t.Fatalf("the refusal is not JSON: %v (body %s)", err, rec.Body.String())
	}
	if answer.OK {
		t.Error("a refused save answered ok")
	}
	if answer.Error != "err.intervalTooLarge" {
		t.Errorf("error = %q, want err.intervalTooLarge", answer.Error)
	}
	if got := answer.Errors["accounts"]; got != "err.accountsRequired" {
		t.Errorf("errors[accounts] = %q, want err.accountsRequired", got)
	}
	if got := answer.Errors["checkIntervalSeconds"]; got != "err.intervalTooLarge" {
		t.Errorf("errors[checkIntervalSeconds] = %q, want err.intervalTooLarge", got)
	}
	// The refused save changed nothing, and the language it was refused without is
	// still the one that is set.
	if got := fileKeys(t, path)["language"]; got != "zh" {
		t.Errorf("the refused save wrote language %v into the file, want the zh that was there", got)
	}
	if got := state.Config().Language; got != "zh" {
		t.Errorf("the refused save left language %q running, want zh", got)
	}

	// The language alone is asked for in the same moment, and goes through: that is
	// the whole point of having it on its own.
	rec = postAction(t, server, `{"action":"setLanguage","lang":"en"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("the language save after a refused save: status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if got := fileKeys(t, path)["language"]; got != "en" {
		t.Errorf("the file holds language %v, want en", got)
	}
	if got := state.Config().Language; got != "en" {
		t.Errorf("the running configuration holds language %q, want en", got)
	}

	// The whole save still carries a language of its own when it is accepted, so
	// the two writes agree on the field rather than the new one having taken it
	// over.
	rec = postSave(t, server, `{"accounts":[{"username":"s1234567","password":"p@ss","isps":[""]}],"language":"zh"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("the whole save with an account: status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if got := fileKeys(t, path)["language"]; got != "zh" {
		t.Errorf("the file holds language %v after a whole save, want the zh it carried", got)
	}
	if got := state.Config().Language; got != "zh" {
		t.Errorf("the running configuration holds language %q after a whole save, want zh", got)
	}
}

// TestALanguageSaveOfANewerFileIsRefused covers the one save failure the reader can
// do something about, on the path the language takes: a file written by a newer
// version is read and run but never written over, and it is answered with the same
// key the whole save answers with, so the page says the same thing about it.
func TestALanguageSaveOfANewerFileIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	future := `{"schemaVersion":9,"language":"zh"}`
	if err := os.WriteFile(path, []byte(future), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfig(path)
	if err != nil {
		t.Fatalf("a file from a newer version has to be readable: %v", err)
	}
	server, state := languageServer(t, cfg)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	rec := postAction(t, server, `{"action":"setLanguage","lang":"en"}`)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "err.newerVersion") {
		t.Errorf("the refusal does not name the reason the reader can act on: %s", rec.Body.String())
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Error("the file was written over by a save that was refused")
	}
	if got := state.Config().Language; got != "zh" {
		t.Errorf("the running configuration holds %q, want the zh the file has", got)
	}
}

// restarted reports whether the check loop was started on new settings, which is
// the line Service.Restart writes and the only trace it leaves.
func restarted(t *testing.T, path string) bool {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the log: %v", err)
	}
	return strings.Contains(string(data), "restarting the check loop on new settings:")
}

// TestALanguageSaveLeavesTheCheckLoopAlone covers what a language change does not
// do. A restart applies the settings again, gives every entry the loop had refused
// another chance and asks the portal for a session, and none of that is what a
// reader picking a language asked for. The line a restart writes is what the test
// reads, so nothing here depends on how long a round takes.
func TestALanguageSaveLeavesTheCheckLoopAlone(t *testing.T) {
	logDir := t.TempDir()
	logging.Log.Init(logDir, true)
	t.Cleanup(logging.Log.CloseFile)

	state, path := lockState(t, "seed")
	// A program that is running, which is the state in which a save restarts the
	// loop.
	state.started = true
	defer state.Stop()

	if err := state.SetLanguage(string(i18n.LangZH)); err != nil {
		t.Fatalf("SetLanguage: %v", err)
	}
	if restarted(t, logging.Log.Path()) {
		t.Error("the language save restarted the check loop")
	}
	// The save that does restart it, so that the check above is known to read the
	// line it looks for rather than a log that never held one.
	if err := state.Update(state.Config().Clone()); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if !restarted(t, logging.Log.Path()) {
		t.Error("a save of the configuration did not restart the check loop, so the check above read nothing")
	}

	// What the language save did do: the running configuration and the file.
	if got := state.Config().Language; got != string(i18n.LangZH) {
		t.Errorf("the running configuration holds language %q, want zh", got)
	}
	if got := fileKeys(t, path)["language"]; got != "zh" {
		t.Errorf("the file holds language %v, want zh", got)
	}
}

// These are about what a language save must not write. The command line can give a
// run values that belong to it alone - a password with --password, addresses and
// counts with --portal and --interval - and a start without --save writes none of
// them to the file. A language change is not the reader asking for them either: the
// write base is the configuration the file itself holds, not the running one.

// TestALanguageSaveDoesNotWriteASecretTheCommandLineGave is the regression this
// path had: the file was written from the running configuration, which carries the
// password --password gave for this run, so picking a language wrote the secret
// into config.json and the account with it.
func TestALanguageSaveDoesNotWriteASecretTheCommandLineGave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg, err := config.LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	// The file as a first start leaves it: there, and with no account in it.
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	// What the command line puts on top of it without --save, the way the options are
	// copied over: the account, and a password that belongs to this run alone.
	cfg.Accounts = []config.Account{{Username: "alice", Password: "SUPERSECRETVALUE",
		PasswordSource: config.SourceRun, ISPs: []string{""}}}
	server, state := languageServer(t, cfg)

	rec := postAction(t, server, `{"action":"setLanguage","lang":"zh"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stored), "SUPERSECRETVALUE") {
		t.Errorf("the language save wrote the password the run was given:\n%s", stored)
	}
	// The entry around the password was given for this run too, and the file had no
	// login list at all.
	if got := fileKeys(t, path)["accounts"]; !reflect.DeepEqual(got, []any{}) {
		t.Errorf("the file's login list is %v, want the empty one it had", got)
	}
	// The run itself keeps the secret, or the next check signs in with nothing.
	live := state.Config().Accounts
	if len(live) != 1 || live[0].Password != "SUPERSECRETVALUE" || live[0].PasswordSource != config.SourceRun {
		t.Errorf("the running configuration is %+v, want the secret of this run kept in memory", live)
	}
	if got := state.Config().Language; got != "zh" {
		t.Errorf("the running configuration holds language %q, want zh", got)
	}
	if got := fileKeys(t, path)["language"]; got != "zh" {
		t.Errorf("the file holds language %v, want zh", got)
	}
}

// TestALanguageSaveDoesNotWriteTheOtherValuesTheCommandLineGave covers the rest of
// what a start with options puts on the running configuration: the addresses, the
// counts and the lists are given for this start, and the file keeps its own.
func TestALanguageSaveDoesNotWriteTheOtherValuesTheCommandLineGave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg, err := config.LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	before := fileKeys(t, path)
	// The command line on top of it, the way options.applyTo copies it over.
	cfg.PortalBaseURL = "http://10.9.9.9/"
	cfg.EportalURL = "http://10.9.9.9/eportal/"
	cfg.CheckIntervalSeconds = 23
	cfg.HTTPTimeoutSeconds = 7
	cfg.OffCampusCheckSeconds = 900
	cfg.CampusCIDRs = []string{"192.168.0.0/16"}
	cfg.ProbeURLs = []string{"http://probe.invalid/generate_204"}
	server, state := languageServer(t, cfg)

	rec := postAction(t, server, `{"action":"setLanguage","lang":"zh"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	after := fileKeys(t, path)
	if got := after["language"]; got != "zh" {
		t.Errorf("the file holds language %v, want zh", got)
	}
	delete(before, "language")
	delete(after, "language")
	if !reflect.DeepEqual(before, after) {
		t.Errorf("the language save wrote the values the command line gave:\nbefore %v\nafter  %v", before, after)
	}
	// The run goes on with what it was given: the file is where the language changed,
	// and the settings the loop reads are the run's own.
	if got := state.Config().CheckIntervalSeconds; got != 23 {
		t.Errorf("checkIntervalSeconds = %d after the language save, want the 23 this run was given", got)
	}
	if got := state.Config().PortalBaseURL; got != "http://10.9.9.9/" {
		t.Errorf("portalBaseUrl = %q after the language save, want the address this run was given", got)
	}
}

// TestALanguageSaveLeavesTheAccountInTheFileAsItWas covers a file that already holds
// an entry: the run may be signing in with a password the command line gave instead,
// and the file keeps the one it has - the name, the password and the service types
// come out of a language save exactly as they went in.
func TestALanguageSaveLeavesTheAccountInTheFileAsItWas(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg, err := config.LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	cfg.Accounts = []config.Account{{Username: "s1234567", Password: "stored-one", ISPs: []string{"", "@cucc"}}}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	// The same entry in the run, with a password given for this run alone.
	running, err := config.LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	running.Accounts = []config.Account{{Username: "s1234567", Password: "SUPERSECRETVALUE",
		PasswordSource: config.SourceRun, ISPs: []string{"", "@cucc"}}}
	server, state := languageServer(t, running)

	rec := postAction(t, server, `{"action":"setLanguage","lang":"en"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stored), "SUPERSECRETVALUE") {
		t.Errorf("the language save wrote the password the run was given:\n%s", stored)
	}
	entries, ok := fileKeys(t, path)["accounts"].([]any)
	if !ok || len(entries) != 1 {
		t.Fatalf("the file's login list is %v, want the one entry it had", fileKeys(t, path)["accounts"])
	}
	entry, ok := entries[0].(map[string]any)
	if !ok {
		t.Fatalf("the entry is %v, want an object", entries[0])
	}
	want := map[string]any{"username": "s1234567", "password": "stored-one", "isps": []any{"", "@cucc"}}
	for field, value := range want {
		if !reflect.DeepEqual(entry[field], value) {
			t.Errorf("the file's %s is %v, want %v", field, entry[field], value)
		}
	}
	// And the run signs in with what it was given for this run.
	live := state.Config().Accounts
	if len(live) != 1 || live[0].Password != "SUPERSECRETVALUE" {
		t.Errorf("the running configuration is %+v, want the password this run was given", live)
	}
}
