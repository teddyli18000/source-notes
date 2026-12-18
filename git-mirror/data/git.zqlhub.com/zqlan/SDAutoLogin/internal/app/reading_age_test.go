package app

import (
	"encoding/json"
	"testing"

	"sdautologin/internal/service"
)

// readingAge is the part of the status payload the page says the age of a reading with,
// in the json keys the page reads it with.
type readingAge struct {
	CheckedAt   string `json:"checkedAt"`
	CheckedAgoS int    `json:"checkedAgoS"`
	OnlineSince string `json:"onlineSince"`
}

// TestThePayloadCarriesTheMonotonicAgeOfTheReading holds CV-09②③ on the wire: the age
// of a reading travels as the count the service measured, beside the stamp and not
// derivable from it, so a page (or a reader) whose machine's clock was set has nothing
// to subtract. The stamp stays: it is what the log and a report quote.
func TestThePayloadCarriesTheMonotonicAgeOfTheReading(t *testing.T) {
	snap := service.Snapshot{
		State:       service.StateOnline,
		CheckedAt:   "2026-10-30T12:00:00Z",
		CheckedAgoS: 42,
		OnlineSince: "2026-10-30 09:00:00",
	}
	encoded, err := json.Marshal(statusPayload(snap))
	if err != nil {
		t.Fatalf("marshalling the status payload: %v", err)
	}
	var present map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &present); err != nil {
		t.Fatalf("reading the status payload back: %v", err)
	}
	for _, key := range []string{"checkedAt", "checkedAgoS", "onlineSince"} {
		if _, ok := present[key]; !ok {
			t.Errorf("the payload carries no %q: %s", key, encoded)
		}
	}
	var got readingAge
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatalf("reading the age back: %v", err)
	}
	want := readingAge{
		CheckedAt:   "2026-10-30T12:00:00Z",
		CheckedAgoS: 42,
		OnlineSince: "2026-10-30 09:00:00",
	}
	if got != want {
		t.Errorf("the payload says %+v, want %+v", got, want)
	}

	// The count is what the service measured and not something this layer works out: a
	// builder that re-derived it would have to read the stamp against the clock of
	// whoever asked, which is the defect. A snapshot whose count is zero therefore
	// travels as zero, even with a stamp an hour old.
	old := statusPayload(service.Snapshot{CheckedAt: "2026-10-30T11:00:00Z"})
	if old.CheckedAgoS != 0 {
		t.Errorf("CheckedAgoS = %d for a snapshot that carried none, want 0: the payload must not invent an age",
			old.CheckedAgoS)
	}
}
