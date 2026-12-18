package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"sdautologin/internal/service"
)

// apiFallbackReading is the part of the status payload these checks are about, in
// the json keys the page reads it with. The values are compared, not the presence
// of the keys: a payload that always answers "not degraded" is a page with nothing
// to show, and one that always answers the same pair of service types names an
// operator the session is not on.
type apiFallbackReading struct {
	Degraded          bool   `json:"degraded"`
	DegradedTo        string `json:"degradedTo"`
	Preferred         string `json:"preferred"`
	PreferredRefused  bool   `json:"preferredRefused"`
	PreferredRefusals int    `json:"preferredRefusals"`
}

// readingOf reads that part of the payload back out of the json a reply carries,
// so the keys are the ones the page actually receives.
func readingOf(t *testing.T, payload apiStatus) apiFallbackReading {
	t.Helper()

	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshalling the status payload: %v", err)
	}
	var present map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &present); err != nil {
		t.Fatalf("reading the status payload back: %v", err)
	}
	for _, key := range []string{"degraded", "degradedTo", "preferred", "preferredRefused", "preferredRefusals"} {
		if _, ok := present[key]; !ok {
			t.Errorf("the payload carries no %q: %s", key, encoded)
		}
	}
	var out apiFallbackReading
	if err := json.Unmarshal(encoded, &out); err != nil {
		t.Fatalf("reading the fallback fields back: %v", err)
	}
	return out
}

// TestThePayloadSaysWhereTheSessionFellBackTo holds the two directions a fallback
// can go, because the campus network is the empty suffix: off the campus network,
// and back onto it. It also holds the attempt counts, which are the difference
// between a move that will be tried again and one the program has given up on.
func TestThePayloadSaysWhereTheSessionFellBackTo(t *testing.T) {
	for _, c := range []struct {
		what string
		snap service.Snapshot
		want apiFallbackReading
	}{
		{
			what: "a session that fell back from the campus network onto an operator",
			snap: service.Snapshot{
				State: service.StateOnline, Degraded: true,
				DegradedTo: "@zgyd", Preferred: "",
				PreferredRefusals: 1,
			},
			want: apiFallbackReading{
				Degraded: true, DegradedTo: "@zgyd", Preferred: "",
				PreferredRefusals: 1,
			},
		},
		{
			what: "a session that fell back onto the campus network, with the attempts spent",
			snap: service.Snapshot{
				State: service.StateOnline, Degraded: true,
				DegradedTo: "", Preferred: "@ctc",
				PreferredRefused: true, PreferredRefusals: 3,
			},
			want: apiFallbackReading{
				Degraded: true, DegradedTo: "", Preferred: "@ctc",
				PreferredRefused: true, PreferredRefusals: 3,
			},
		},
		{
			what: "a session on the service type its entry puts first",
			snap: service.Snapshot{State: service.StateOnline, PreferredISP: "@cucc"},
			want: apiFallbackReading{},
		},
		{
			what: "a session nobody has read yet",
			snap: service.Snapshot{State: service.StateUnknown, EntryIndex: -1},
			want: apiFallbackReading{},
		},
	} {
		got := readingOf(t, statusPayload(c.snap))
		if got != c.want {
			t.Errorf("%s: the payload says %+v, want %+v", c.what, got, c.want)
		}
	}
	// The two readings above differ in the direction of the fallback, so a payload
	// that answered one of them for both would be caught by the comparison. This
	// names the reason it cannot be a constant either way.
	off, on := statusPayload(service.Snapshot{Degraded: true, DegradedTo: "@zgyd"}),
		statusPayload(service.Snapshot{Degraded: true, Preferred: "@zgyd"})
	if off.Preferred == on.Preferred && off.DegradedTo == on.DegradedTo {
		t.Fatalf("both directions of the fallback read %q -> %q, so the payload cannot tell them apart",
			off.DegradedTo, off.Preferred)
	}
}

// TestBothOutletsCarryTheFallback is the other half: the bootstrap a page opens
// with and the status it polls both have to carry the reading, or a page opened on
// a fallen-back session shows nothing until something else makes it poll. The two
// handlers are held to one reading rather than to two copies of it.
func TestBothOutletsCarryTheFallback(t *testing.T) {
	server, _, session := settingsServerOn(t, saveableConfig(t))

	statusReq := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	statusReq.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
	statusReq.Header.Set("X-Auth-Token", session)
	statusRec := httptest.NewRecorder()
	server.handleStatus(statusRec, statusReq)
	if statusRec.Code != http.StatusOK {
		t.Fatalf("/api/status: status = %d, want 200: %s", statusRec.Code, statusRec.Body.String())
	}

	bootReq := httptest.NewRequest(http.MethodGet, "/api/bootstrap", nil)
	bootReq.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
	bootReq.Header.Set("X-Auth-Token", session)
	bootRec := httptest.NewRecorder()
	server.handleBootstrap(bootRec, bootReq)
	if bootRec.Code != http.StatusOK {
		t.Fatalf("/api/bootstrap: status = %d, want 200: %s", bootRec.Code, bootRec.Body.String())
	}

	// The session of these servers has not been read: nothing has fallen back, and a
	// reply that says so is the truth about it. What this pins is that both outlets
	// say it, with the values in the json and not merely the names.
	for _, c := range []struct {
		what string
		body string
	}{{"/api/status", statusRec.Body.String()}, {"/api/bootstrap", bootRec.Body.String()}} {
		var shape struct {
			Status json.RawMessage `json:"status"`
		}
		if err := json.Unmarshal([]byte(c.body), &shape); err != nil {
			t.Fatalf("%s is not JSON: %v", c.what, err)
		}
		if len(shape.Status) == 0 {
			t.Fatalf("%s carries no status at all: %s", c.what, c.body)
		}
		var got apiFallbackReading
		if err := json.Unmarshal(shape.Status, &got); err != nil {
			t.Fatalf("%s: reading the status back: %v", c.what, err)
		}
		if got != (apiFallbackReading{}) {
			t.Errorf("%s says a session that nobody has read fell back: %+v", c.what, got)
		}
		var present map[string]json.RawMessage
		if err := json.Unmarshal(shape.Status, &present); err != nil {
			t.Fatalf("%s: reading the status back: %v", c.what, err)
		}
		for _, key := range []string{"degraded", "degradedTo", "preferred", "preferredRefused", "preferredRefusals"} {
			if _, ok := present[key]; !ok {
				t.Errorf("%s carries no %q in its status, so the page cannot tell this session from an older program's", c.what, key)
			}
		}
	}

	// One reading, two outlets: a second builder would let one of them drift into
	// saying something the other does not.
	source, err := os.ReadFile("settings.go")
	if err != nil {
		t.Fatalf("reading the handlers: %v", err)
	}
	if n := strings.Count(string(source), "statusPayload(s.state.Snapshot())"); n != 2 {
		t.Errorf("settings.go builds the status reading %d time(s), want the two outlets' one reading twice", n)
	}
}
