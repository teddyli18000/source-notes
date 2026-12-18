package app

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"sdautologin/internal/config"
	"sdautologin/internal/i18n"
	"sdautologin/internal/webui"
)

// This file is the cross-check between the two hand-written field lists of the
// settings page: the keys app.js sends and reads, and the json keys of
// config.Config. Either side changing alone fails it. A field added to Go has no
// control on the page, and a field renamed or removed there turns every save into
// err.badRequest with the reason only in the log.

// pageScript returns app.js out of the page compiled into the executable.
func pageScript(t *testing.T) string {
	t.Helper()
	script, err := fs.ReadFile(webui.Assets(), "app.js")
	if err != nil {
		t.Fatalf("reading app.js out of the embedded page: %v", err)
	}
	return string(script)
}

// pageFunction returns the source of a top-level function of app.js, from its
// `function` line to the closing brace in the first column.
func pageFunction(t *testing.T, script, name string) string {
	t.Helper()
	found := regexp.MustCompile(`(?ms)^function ` + regexp.QuoteMeta(name) + `\([^)]*\) \{.*?^\}`).FindString(script)
	if found == "" {
		t.Fatalf("app.js has no function %s", name)
	}
	return found
}

// collectKeys is what a save sends: the keys of the object literal collect()
// returns, read line by line.
func collectKeys(t *testing.T, body string) []string {
	t.Helper()
	at := strings.Index(body, "return {")
	if at < 0 {
		t.Fatal("collect() no longer returns an object literal, so this test cannot read what a save sends")
	}
	var keys []string
	for _, line := range strings.Split(body[at+len("return {"):], "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if line == "};" {
			break
		}
		name := strings.TrimSuffix(line, ",")
		if i := strings.IndexByte(name, ':'); i >= 0 {
			name = name[:i]
		}
		if name = strings.TrimSpace(name); name != "" {
			keys = append(keys, name)
		}
	}
	if len(keys) == 0 {
		t.Fatal("no key could be read out of the object collect() returns")
	}
	return keys
}

// readField is how applyConfig names a field of the configuration it is handed.
var readField = regexp.MustCompile(`\bcfg\.([A-Za-z0-9_]+)`)

// fieldsRead is what the page reads back out of an answer: every field of the
// configuration applyConfig names.
func fieldsRead(t *testing.T, body string) []string {
	t.Helper()
	seen := make(map[string]bool)
	var keys []string
	for _, m := range readField.FindAllStringSubmatch(body, -1) {
		if seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		keys = append(keys, m[1])
	}
	if len(keys) == 0 {
		t.Fatal("applyConfig() reads no field of the configuration")
	}
	return keys
}

// pageExceptions are the keys that sit on one side of the comparison and not on
// the other on purpose. Every other key has to be on both, or the two sides are
// describing different configurations.
var pageExceptions = map[string]string{
	"schemaVersion": "the version of the file is the program's own word about it, not a setting: handleConfig puts the running value back over whatever a request carried, so the page neither sends nor reads it",
	"logToFile":     "no control on the page: it is decided on the command line, and by the service that runs the program",
	"username":      "the single account of the version before the login list: read once and moved into accounts, never written again",
	"password":      "the same older single account's password, moved into accounts when the file is read",
	"accountSuffix": "the same older single account's suffix, moved into accounts when the file is read",
}

// configKeys is the key set config.Config owns, taken from the struct's own json
// tags. A marshalled zero value is not used for it: passwordFile and the three
// fields of the older single account are omitempty, so a configuration with none
// of them set would leave them out of the comparison and passwordFile would look
// like a key the page had invented.
func configKeys() []string {
	typ := reflect.TypeOf(config.Config{})
	keys := make([]string, 0, typ.NumField())
	for i := 0; i < typ.NumField(); i++ {
		name, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
		if name == "" || name == "-" {
			continue
		}
		keys = append(keys, name)
	}
	return keys
}

// comparePageKeys holds one hand-written list to the other and names every key
// that is on one side only.
func comparePageKeys(t *testing.T, what string, pageKeys []string) {
	t.Helper()
	inPage := make(map[string]bool, len(pageKeys))
	for _, key := range pageKeys {
		inPage[key] = true
	}
	inConfig := make(map[string]bool)
	compared := 0
	for _, key := range configKeys() {
		inConfig[key] = true
		if _, ok := pageExceptions[key]; ok {
			continue
		}
		compared++
		if !inPage[key] {
			t.Errorf("%s has no %q, which config.Config has: a setting added to the program and not to the page is silently kept as it is", what, key)
		}
	}
	for _, key := range pageKeys {
		if _, ok := pageExceptions[key]; ok {
			continue
		}
		if !inConfig[key] {
			t.Errorf("%s carries %q, which config.Config has no field for: the program refuses the whole save with err.badRequest over a key it does not know", what, key)
		}
	}
	for key := range pageExceptions {
		if !inPage[key] && !inConfig[key] {
			t.Errorf("the exception table names %q, which is neither a field of config.Config nor a key of %s: drop the row", key, what)
		}
	}
	if compared == 0 {
		t.Errorf("not one key was compared for %s", what)
	}
}

// TestThePageAndTheConfigCarryTheSameKeys is the cross-check itself: the keys a
// save sends, and the fields the page reads back, against the json keys of
// config.Config.
func TestThePageAndTheConfigCarryTheSameKeys(t *testing.T) {
	script := pageScript(t)
	comparePageKeys(t, "the object collect() sends", collectKeys(t, pageFunction(t, script, "collect")))
	comparePageKeys(t, "the fields applyConfig() reads", fieldsRead(t, pageFunction(t, script, "applyConfig")))
}

// postConfig sends a save the way the page sends one, with the cookie and the
// token header the session it was served with handed out.
func postConfig(t *testing.T, server *Server, session, body string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequest(http.MethodPost, "/api/config", bytes.NewReader([]byte(body)))
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
	req.Header.Set("X-Auth-Token", session)
	rec := httptest.NewRecorder()
	server.handleConfig(rec, req)
	return rec
}

// oneLineScript is a function body with its layout taken out, so an assertion on
// it reads as the expression and not as the indentation inside it.
func oneLineScript(body string) string {
	return strings.Join(strings.Fields(body), " ")
}

// pagePayload is the configuration the page is handed: pageConfig, through the
// same JSON the bootstrap and the save reply send it in. The tests below read
// values out of it, because a key that is present with the wrong value is
// exactly what comparing the two name lists cannot see.
func pagePayload(t *testing.T, cfg *config.Config) map[string]any {
	t.Helper()

	encoded, err := json.Marshal(pageConfig(cfg))
	if err != nil {
		t.Fatalf("marshalling the configuration the page is handed: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatalf("reading it back: %v", err)
	}
	return payload
}

// saveableConfig is a configuration both halves of these tests can work from:
// one account with a password, so the fields they read are all filled in.
func saveableConfig(t *testing.T) *config.Config {
	t.Helper()

	cfg, err := config.LoadConfig(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Accounts = []config.Account{{Username: "s1234567", Password: "p@ss", ISPs: []string{""}}}
	return cfg
}

// TestThePageIsHandedRememberPasswordAsItIs holds the value, not the key: a
// pageConfig that always says true leaves the page switching the passwords on for
// a reader who turned them off.
func TestThePageIsHandedRememberPasswordAsItIs(t *testing.T) {
	for _, on := range []bool{true, false} {
		cfg := saveableConfig(t)
		cfg.RememberPassword = on

		payload := pagePayload(t, cfg)

		got, ok := payload["rememberPassword"]
		if !ok {
			t.Fatalf("the page is handed no rememberPassword at all: %v", payload)
		}
		if got != on {
			t.Errorf("the page is handed rememberPassword=%v for a configuration that says %v", got, on)
		}
	}
}

// TestASaveKeepsRememberPasswordOff is the way back: the page sends the switch as
// it stands, and a save that turns it on anyway would write passwords to disk for
// a reader who asked for them not to be.
func TestASaveKeepsRememberPasswordOff(t *testing.T) {
	cfg := saveableConfig(t)
	cfg.RememberPassword = false
	server, _, session := settingsServerOn(t, cfg)

	rec := postConfig(t, server, session, `{"accounts":[{"username":"s1234567","password":"","isps":[""]}],"rememberPassword":false}`)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if server.state.Config().RememberPassword {
		t.Error("the save turned rememberPassword on, and the answer the reader gets is that passwords are kept")
	}
	// The reply is what the page is redrawn from, so it has to say off as well.
	payload := pagePayload(t, server.state.Config())
	if payload["rememberPassword"] != false {
		t.Errorf("the reply the page is redrawn from says rememberPassword=%v, want false", payload["rememberPassword"])
	}
}

// TestThePageIsHandedTheProbeList holds the list itself: a pageConfig that always
// sends an empty one leaves the page unable to show - or keep - the addresses the
// check tries first.
func TestThePageIsHandedTheProbeList(t *testing.T) {
	cfg := saveableConfig(t)
	cfg.ProbeURLs = []string{"http://www.gstatic.com/generate_204", "http://10.9.1.1/"}

	payload := pagePayload(t, cfg)

	raw, ok := payload["probeUrls"].([]any)
	if !ok {
		t.Fatalf("the page is handed probeUrls=%v, want a list of two", payload["probeUrls"])
	}
	got := make([]string, 0, len(raw))
	for _, entry := range raw {
		got = append(got, entry.(string))
	}
	if !slices.Equal(got, cfg.ProbeURLs) {
		t.Errorf("the page is handed probeUrls=%q, want %q", got, cfg.ProbeURLs)
	}
}

// TestThePageIsNeverHandedAStoredPassword holds what the page is promised about
// the password field: it writes it and never reads it back. What says so is not
// that the key is there but that no field of the same payload carries the secret,
// since one that did would reach the page just as well under another name.
func TestThePageIsNeverHandedAStoredPassword(t *testing.T) {
	const secret = "s3cret-that-must-not-be-sent"

	cfg := saveableConfig(t)
	cfg.RememberPassword = true
	cfg.Accounts[0].Password = secret
	cfg.Accounts[0].PasswordSource = config.SourceConfig

	payload := pagePayload(t, cfg)

	accounts, ok := payload["accounts"].([]any)
	if !ok || len(accounts) != 1 {
		t.Fatalf("the page is handed accounts=%v, want the one", payload["accounts"])
	}
	if got := accounts[0].(map[string]any)["password"]; got != nil && got != "" {
		t.Errorf("the page is handed the stored password %q", got)
	}
	// Where that password came from is not the secret itself, and the page needs
	// it: it says "keep" beside the field instead of asking again.
	if got := accounts[0].(map[string]any)["passwordSource"]; got != string(config.SourceConfig) {
		t.Errorf("the page is handed passwordSource=%v, want %q", got, config.SourceConfig)
	}

	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), secret) {
		t.Errorf("the payload carries the stored password somewhere: %s", encoded)
	}
}

// TestTheSaveSendsThePasswordTheReaderTyped is the other direction of that field:
// collect() has to read the password out of the card's own input. Sending a
// constant empty string would look the same in the name comparison and would
// silently save no password at all, since an empty field means "keep the stored
// one".
func TestTheSaveSendsThePasswordTheReaderTyped(t *testing.T) {
	body := oneLineScript(pageFunction(t, pageScript(t), "collect"))

	want := `password: card.querySelector('[data-field="password"]').value`
	if !strings.Contains(body, want) {
		t.Errorf("collect() does not take the password from the card's field (%s); it sends:\n%s", want, body)
	}
}

// refusalLiteral is one message key written anywhere in the settings service or
// in internal/config. It is not read after "error": and it is not anchored to a
// call: a key reaches the page through error, through errors._ and through the
// field errors of a save, and the branch that names it may hold it in a variable
// first. What the scan asks is that the key is written down somewhere, and then
// that refusalKeys carries it.
var refusalLiteral = regexp.MustCompile(`"(err\.[A-Za-z0-9_.]+)"`)

// TestEveryRefusalNamesWordingThePageHas holds the keys the settings service
// answers with to the string table, in both directions:
//
//   - every key in refusalKeys is written in both languages, or the page prints
//     a key like "err.openLog" at the reader;
//   - every message key written in settings.go or in internal/config is in
//     refusalKeys, so a branch added with a key of its own fails here instead of
//     reaching the page unwritten;
//   - every key in refusalKeys is written somewhere in those two files, so the
//     list cannot keep asking for wording of an answer nothing gives.
//
// The key set comes from the one list and from the files that produce the keys,
// not from a pattern over how a branch happens to be spelled: the three ways the
// fourth pass walked past this check were errors._/a variable/a key with an
// underscore in it, and a check that read the source by its shape could see none
// of them.
func TestEveryRefusalNamesWordingThePageHas(t *testing.T) {
	if len(refusalKeys) == 0 {
		t.Fatal("refusalKeys is empty, so the settings service has no refusals to check")
	}
	named := make(map[string]bool, len(refusalKeys))
	for _, key := range refusalKeys {
		if named[key] {
			t.Errorf("%q is in refusalKeys twice", key)
		}
		named[key] = true
		zh, en, ok := i18n.Both(key)
		if !ok {
			t.Errorf("%q is in refusalKeys, which the string table does not hold", key)
			continue
		}
		if strings.TrimSpace(zh) == "" || strings.TrimSpace(en) == "" {
			t.Errorf("%q is not written in both languages: zh=%q en=%q", key, zh, en)
		}
	}

	files := []string{"settings.go", filepath.Join("..", "config", "config.go")}
	written := make(map[string]bool)
	for _, name := range files {
		source, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("reading %s: %v", name, err)
		}
		found := 0
		for _, m := range refusalLiteral.FindAllStringSubmatch(string(source), -1) {
			key := m[1]
			written[key] = true
			found++
			if !named[key] {
				t.Errorf("%s answers with %q, which refusalKeys does not carry: add it there, so its wording is checked", name, key)
			}
		}
		if found == 0 {
			t.Errorf("no message key was found in %s: the scan no longer matches how the keys are written", name)
		}
	}

	for _, key := range refusalKeys {
		if !written[key] {
			t.Errorf("%q is in refusalKeys, and neither settings.go nor internal/config answers with it: drop it, or name it where it is answered", key)
		}
	}
}

// bootstrapFrom is the answer the page is opened with, from a server whose
// reading of the startup entry is the one given. The entry lives on the machine
// and not in the configuration, so a test reaches it the way it reaches the file
// the configuration names: through the one field the handlers read.
func bootstrapFrom(t *testing.T, autostart func() (bool, bool)) string {
	t.Helper()
	return bootstrapFor(t, &config.Config{}, autostart)
}

// bootstrapFor is the same answer from a server on the configuration given, for
// the checks about what the page is told of a machine rather than about the
// startup entry.
func bootstrapFor(t *testing.T, cfg *config.Config, autostart func() (bool, bool)) string {
	t.Helper()

	server := NewServer(New(cfg), "", nil)
	t.Cleanup(server.Stop)
	if _, err := server.URL(); err != nil {
		t.Fatalf("URL: %v", err)
	}
	server.autostartState = autostart

	req := httptest.NewRequest(http.MethodGet, "/api/bootstrap", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: server.session})
	req.Header.Set("X-Auth-Token", server.session)
	rec := httptest.NewRecorder()
	server.handleBootstrap(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("bootstrap: status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

// TestTheStartupEntryIsHandedToThePageInThreeAnswers covers the shape the page
// draws the autostart box from. The bool this payload used to carry answered
// "there is no entry" and "the entry could not be read" the same way, which is
// what told a reader autostart was off while it was only unreadable.
func TestTheStartupEntryIsHandedToThePageInThreeAnswers(t *testing.T) {
	answers := []struct {
		what           string
		enabled, known bool
	}{
		{"an entry that is there", true, true},
		{"a machine without an entry", false, true},
		{"an entry that could not be read", false, false},
	}
	for _, c := range answers {
		body := bootstrapFrom(t, func() (bool, bool) { return c.enabled, c.known })
		var payload struct {
			Autostart apiAutostart `json:"autostart"`
		}
		if err := json.Unmarshal([]byte(body), &payload); err != nil {
			t.Fatalf("%s: the bootstrap is not JSON: %v", c.what, err)
		}
		if payload.Autostart.Enabled != c.enabled || payload.Autostart.Known != c.known {
			t.Errorf("%s: the page is told autostart=%+v, want enabled=%v known=%v",
				c.what, payload.Autostart, c.enabled, c.known)
		}
	}

	// The one-answer accessor is what collapsed the three answers into a bool: no
	// handler may read it again, or one of the outlets goes back to saying "off"
	// for an entry nobody could read.
	source, err := os.ReadFile("settings.go")
	if err != nil {
		t.Fatalf("reading the handlers: %v", err)
	}
	if strings.Contains(string(source), "platform.AutostartEnabled()") {
		t.Error("a handler reads platform.AutostartEnabled again, which answers on/off for an entry that could not be read")
	}
}

// TestThePageIsToldWhetherAnythingIsConfigured covers the answer the page opens
// the first run wizard on. A page told "configured" on a machine with nothing
// written down never offers the wizard, and one told not configured on a machine
// that has an account asks for the account again: both are wrong answers the
// reader has to work around, and neither shows up in a comparison of key names.
func TestThePageIsToldWhetherAnythingIsConfigured(t *testing.T) {
	for _, c := range []struct {
		name string
		cfg  *config.Config
		want bool
	}{
		{"a machine with nothing written down", &config.Config{}, false},
		{"a machine with one account", &config.Config{Accounts: []config.Account{{Username: "s1234567", Password: "p@ss"}}}, true},
		{"a machine whose password is read from a file", &config.Config{Accounts: []config.Account{{Username: "s1234567", PasswordSource: config.SourceFile}}}, true},
	} {
		body := bootstrapFor(t, c.cfg, func() (bool, bool) { return false, true })

		var payload struct {
			Configured bool `json:"configured"`
		}
		if err := json.Unmarshal([]byte(body), &payload); err != nil {
			t.Fatalf("%s: the bootstrap is not JSON: %v", c.name, err)
		}
		if payload.Configured != c.want {
			t.Errorf("%s: the page is told configured=%v, want %v", c.name, payload.Configured, c.want)
		}
	}
}

// flat is a piece of the page's source with its layout taken out, so the
// assertions below read as the decision and not as the indentation inside it.
func flat(body string) string { return strings.Join(strings.Fields(body), " ") }

// TestThePageDrawsAnEntryItCannotReadAsNeither holds the page half of the third
// answer: the box asserts no value, the line under it says why, and a click is
// reported through the refusal path the rest of the page uses.
func TestThePageDrawsAnEntryItCannotReadAsNeither(t *testing.T) {
	script := pageScript(t)

	draw := flat(pageFunction(t, script, "applyAutostart"))
	if strings.Contains(draw, "typeof on") {
		t.Errorf("applyAutostart still takes a bool, so the three answers are collapsed in it:\n%s", draw)
	}
	for _, want := range []string{"entry.known", "indeterminate", `"f-autostart-unknown"`} {
		if !strings.Contains(draw, want) {
			t.Errorf("applyAutostart does not use %s, so an entry that cannot be read is drawn as on or off:\n%s", want, draw)
		}
	}

	// The line under the box is wording of its own, and it is in the page rather
	// than made up by the script.
	page, err := fs.ReadFile(webui.Assets(), "index.html")
	if err != nil {
		t.Fatalf("reading index.html out of the embedded page: %v", err)
	}
	if !strings.Contains(string(page), `data-i18n="field.autostart.unknown"`) {
		t.Error("index.html has no line for a startup entry that could not be read")
	}

	// A click that the program refused is not said by the box claiming the other
	// value: it goes through the refusal reading the page uses everywhere.
	if !strings.Contains(script, `toastRefusal(res, "err.autostartFailed")`) {
		t.Error("a refused change of the startup entry does not reach toastRefusal")
	}
}

// TestThePageIsHandedTheCampusRangesAndTheGateCounts holds the values, not the
// keys: a pageConfig that always answers with no ranges leaves the reader unable
// to see the criterion the program is using, and one that answers 0 for the two
// counts would make a save that turns both off look like a save that changed
// nothing.
func TestThePageIsHandedTheCampusRangesAndTheGateCounts(t *testing.T) {
	cfg := saveableConfig(t)
	cfg.CampusCIDRs = []string{"10.9.0.0/16", "fd00::/8"}
	cfg.OffCampusCheckSeconds = 900
	cfg.PreferredMoveLimit = 0

	payload := pagePayload(t, cfg)

	raw, ok := payload["campusCIDRs"].([]any)
	if !ok {
		t.Fatalf("the page is handed campusCIDRs=%v, want the list of two", payload["campusCIDRs"])
	}
	got := make([]string, 0, len(raw))
	for _, entry := range raw {
		got = append(got, entry.(string))
	}
	if !slices.Equal(got, cfg.CampusCIDRs) {
		t.Errorf("the page is handed campusCIDRs=%q, want %q", got, cfg.CampusCIDRs)
	}
	if v, ok := payload["offCampusCheckSeconds"]; !ok || v != float64(900) {
		t.Errorf("the page is handed offCampusCheckSeconds=%v, want 900", payload["offCampusCheckSeconds"])
	}
	if v, ok := payload["preferredMoveLimit"]; !ok || v != float64(0) {
		t.Errorf("the page is handed preferredMoveLimit=%v, want the 0 that means no limit", payload["preferredMoveLimit"])
	}
}

// TestASaveCarriesTheCampusRangesAndDropsTheEmptyRows is the way back: what the
// page posts is what the running configuration and the file end up with, and the
// empty rows a reader leaves behind are not written down as ranges.
func TestASaveCarriesTheCampusRangesAndDropsTheEmptyRows(t *testing.T) {
	cfg := saveableConfig(t)
	server, _, session := settingsServerOn(t, cfg)

	rec := postConfig(t, server, session, `{"accounts":[{"username":"s1234567","password":"","isps":[""]}],`+
		`"rememberPassword":true,"campusCIDRs":[" 10.9.0.0/16 ","","fd00::/8"],`+
		`"offCampusCheckSeconds":900,"preferredMoveLimit":5}`)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	live := server.state.Config()
	if !slices.Equal(live.CampusCIDRs, []string{"10.9.0.0/16", "fd00::/8"}) {
		t.Errorf("CampusCIDRs = %q, want the two ranges without the empty row", live.CampusCIDRs)
	}
	if live.OffCampusCheckSeconds != 900 || live.PreferredMoveLimit != 5 {
		t.Errorf("the counts were not carried: offCampus=%d preferredMoveLimit=%d",
			live.OffCampusCheckSeconds, live.PreferredMoveLimit)
	}
	// The reply is what the page is redrawn from, so it has to say the same.
	payload := pagePayload(t, live)
	if v, ok := payload["offCampusCheckSeconds"]; !ok || v != float64(900) {
		t.Errorf("the reply says offCampusCheckSeconds=%v, want 900", payload["offCampusCheckSeconds"])
	}
}

// TestASaveRefusesARangeThatIsNotACIDR covers the refusal the reader sees: the
// value is answered with a key and a field path, so it lands next to the row that
// is wrong instead of disappearing from the file.
func TestASaveRefusesARangeThatIsNotACIDR(t *testing.T) {
	cfg := saveableConfig(t)
	server, _, session := settingsServerOn(t, cfg)

	rec := postConfig(t, server, session, `{"accounts":[{"username":"s1234567","password":"","isps":[""]}],`+
		`"rememberPassword":true,"campusCIDRs":["10.9.0.0/16","10.9.1.3"]}`)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "err.cidrInvalid") ||
		!strings.Contains(rec.Body.String(), "campusCIDRs.1") {
		t.Errorf("the refusal does not name the row that is wrong: %s", rec.Body.String())
	}
	if len(server.state.Config().CampusCIDRs) != 0 {
		t.Errorf("the refused save wrote ranges into the running configuration: %q",
			server.state.Config().CampusCIDRs)
	}
}
