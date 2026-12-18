package app

import (
	"encoding/json"
	"runtime"
	"strings"
	"testing"

	"sdautologin/internal/config"
	"sdautologin/internal/i18n"
	"sdautologin/internal/service"
)

// TestArchIsTheArchitectureTheBuildIsFrom holds the arch the version line and the
// About tab report to the architecture this build was made for. It is read
// through the variable the program answers from, because a constant answer and
// the real one are the same string on the machine the tests run on: swapping the
// value is what tells a hardcoded answer from one that follows the build.
func TestArchIsTheArchitectureTheBuildIsFrom(t *testing.T) {
	t.Cleanup(func() { goarch = runtime.GOARCH })

	if got := Arch(); got != runtime.GOARCH {
		t.Errorf("Arch() = %q, want the architecture this test was built for: %q", got, runtime.GOARCH)
	}
	for _, other := range []string{"386", "mipsle", "arm64"} {
		goarch = other
		if got := Arch(); got != other {
			t.Errorf("with the build made for %q, Arch() = %q", other, got)
		}
	}
}

// TestTheWaitingLineTravelsAsAWordingKey is E-2 on the program's side. The one
// message the service words itself is the line about a program that has not finished
// a round yet, and it reached the page as the English sentence the log carries: a page
// set to Chinese showed "waiting for first check", and once the strip became a live
// region it read it out in English as well.
//
// The sentence stays, because the log and a report keep it; what the page is given is
// the key of the wording, which it localises from the table the bootstrap carries -
// the same way a situation travels. A key and not a recognised sentence, so that a
// rewording in the service cannot leave the page showing English again.
func TestTheWaitingLineTravelsAsAWordingKey(t *testing.T) {
	snap := service.NewService(&config.Config{}).Snapshot()

	if snap.MessageKey == "" {
		t.Fatalf("the first snapshot carries no key, so the page shows its English sentence: %q", snap.Message)
	}
	if strings.TrimSpace(snap.Message) == "" {
		t.Error("the first snapshot lost the sentence of its own, which is what the log of a program without a table keeps")
	}

	// Both languages, or the key reaches the reader as the key.
	for _, lang := range []i18n.Lang{i18n.LangZH, i18n.LangEN} {
		if wording := i18n.ALL(lang)[snap.MessageKey]; strings.TrimSpace(wording) == "" {
			t.Errorf("%s: the string table has no wording for %q", lang, snap.MessageKey)
		}
	}

	// And it reaches the page: the field the page reads is messageKey.
	wire, err := json.Marshal(statusPayload(snap))
	if err != nil {
		t.Fatalf("marshalling the status of a program that has not checked yet: %v", err)
	}
	if !strings.Contains(string(wire), "\"messageKey\":\""+snap.MessageKey+"\"") {
		t.Errorf("the payload does not carry the key the page localises: %s", wire)
	}
}
