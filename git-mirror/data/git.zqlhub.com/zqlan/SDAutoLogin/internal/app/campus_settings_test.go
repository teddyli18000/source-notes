package app

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"sdautologin/internal/logging"
)

// TestTheStartupLineSaysTheCampusTestIsThePortalAlone covers the one fact a reader
// could not find out without measuring: with no campus ranges the campus test is the
// portal answering, so the gate looks like it is in effect while the only thing it can
// notice is a portal that does not answer. A configuration that names a range has
// nothing to say here, and the line is written once for a run, at the start.
func TestTheStartupLineSaysTheCampusTestIsThePortalAlone(t *testing.T) {
	logging.Log.Init(t.TempDir(), true)
	t.Cleanup(logging.Log.CloseFile)

	empty := saveableConfig(t)
	console := captureStderr(t, func() { New(empty) })
	if !strings.Contains(console, "INFO") {
		t.Errorf("the line is not an INFO line: %q", console)
	}
	if !strings.Contains(console, "campusCIDRs is empty") ||
		!strings.Contains(console, "the portal answering is the whole campus test") {
		t.Errorf("a run with no ranges does not say what the campus test has become: %q", console)
	}

	named := saveableConfig(t)
	named.CampusCIDRs = []string{"10.9.0.0/16"}
	console = captureStderr(t, func() { New(named) })
	if strings.Contains(console, "campusCIDRs is empty") {
		t.Errorf("a run with a range still says the list is empty: %q", console)
	}
}

// TestASaveRefusesANumberOutsideTheRange covers the refusal that used to be a success:
// the page sent 999999, normalize replaced it with 86400 and the reply said the save
// was made. The save is answered as one that did not happen - 500, with the key in
// error, the way the command line refuses the same value with its own status - and the
// field path in errors is what puts the wording next to the input, since that is the
// shape this page reads beside a field.
func TestASaveRefusesANumberOutsideTheRange(t *testing.T) {
	for _, tc := range []struct {
		body  string
		field string
		key   string
	}{
		{`"checkIntervalSeconds":999999`, "checkIntervalSeconds", "err.intervalTooLarge"},
		{`"checkIntervalSeconds":1`, "checkIntervalSeconds", "err.intervalTooSmall"},
		{`"httpTimeoutSeconds":100000`, "httpTimeoutSeconds", "err.timeoutTooLarge"},
		{`"offCampusCheckSeconds":999999`, "offCampusCheckSeconds", "err.offCampusTooLarge"},
	} {
		cfg := saveableConfig(t)
		server, path, session := settingsServerOn(t, cfg)
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("reading the file before the save: %v", err)
		}

		rec := postConfig(t, server, session,
			`{"accounts":[{"username":"s1234567","password":"","isps":[""]}],`+
				`"rememberPassword":true,`+tc.body+`}`)

		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("%s: status = %d, want 500: %s", tc.body, rec.Code, rec.Body.String())
		}
		var answer struct {
			OK     bool              `json:"ok"`
			Error  string            `json:"error"`
			Errors map[string]string `json:"errors"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil {
			t.Fatalf("%s: the refusal is not JSON: %v: %s", tc.body, err, rec.Body.String())
		}
		if answer.OK {
			t.Errorf("%s: the refusal says ok", tc.body)
		}
		if answer.Error != tc.key {
			t.Errorf("%s: error = %q, want %q", tc.body, answer.Error, tc.key)
		}
		if answer.Errors[tc.field] != tc.key {
			t.Errorf("%s: the refusal does not put %q next to %q: %v", tc.body, tc.key, tc.field, answer.Errors)
		}

		// Nothing was written: the value normalize would have repaired is not in the
		// running configuration, and the file on disk is the one that was there.
		if got := server.state.Config(); got.CheckIntervalSeconds == 999999 ||
			got.HTTPTimeoutSeconds == 100000 || got.OffCampusCheckSeconds == 999999 {
			t.Errorf("%s: the refused save changed the running configuration: %+v", tc.body, got)
		}
		after, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("reading the file after the refused save: %v", err)
		}
		if string(after) != string(before) {
			t.Errorf("%s: the refused save wrote the file:\nbefore: %s\nafter: %s", tc.body, before, after)
		}
	}
}

// TestASaveOfTheLargestAllowedNumberIsAccepted is the other end of the same check: the
// bound itself is a value the program can use, so a page that asked for 86400 seconds is
// saved rather than refused. Without this the refusal test above would pass on a check
// that refused every number.
func TestASaveOfTheLargestAllowedNumberIsAccepted(t *testing.T) {
	cfg := saveableConfig(t)
	server, _, session := settingsServerOn(t, cfg)

	rec := postConfig(t, server, session,
		`{"accounts":[{"username":"s1234567","password":"","isps":[""]}],`+
			`"rememberPassword":true,"checkIntervalSeconds":86400,"offCampusCheckSeconds":86400}`)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	live := server.state.Config()
	if live.CheckIntervalSeconds != 86400 || live.OffCampusCheckSeconds != 86400 {
		t.Errorf("the save did not keep the largest allowed values: interval=%d offCampus=%d",
			live.CheckIntervalSeconds, live.OffCampusCheckSeconds)
	}
}
