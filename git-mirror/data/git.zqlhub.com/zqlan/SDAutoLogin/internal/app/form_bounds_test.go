package app

import (
	"io/fs"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"sdautologin/internal/config"
	"sdautologin/internal/webui"
)

// numberInput is one number field of the settings page, as the markup draws it.
type numberInput struct {
	// id is the input's id, and field the path config.Validate answers a refusal about
	// it with: the page puts the program's message beside the box by that path.
	id    string
	field string
	// set writes a value into the configuration field, so the program's own bound for it
	// can be asked.
	set func(cfg *config.Config, v int)
}

// The three number fields whose bounds the configuration enforces. The fourth,
// preferredMoveLimit, is left out on purpose: the program refuses only a count below
// zero and sets no upper bound, so there is no upper bound for the page to offer.
var boundedNumberInputs = []numberInput{
	{"f-interval", "checkIntervalSeconds", func(cfg *config.Config, v int) { cfg.CheckIntervalSeconds = v }},
	{"f-offcampus", "offCampusCheckSeconds", func(cfg *config.Config, v int) { cfg.OffCampusCheckSeconds = v }},
	{"f-timeout", "httpTimeoutSeconds", func(cfg *config.Config, v int) { cfg.HTTPTimeoutSeconds = v }},
}

// attributeOf reads one attribute out of the tag the markup draws an input with, and
// reports whether it is there at all: an absent max is what the page had before this
// test existed, and the two have to be told apart from an empty one.
func attributeOf(t *testing.T, markup, id, name string) (int, bool) {
	t.Helper()

	tag := regexp.MustCompile(`<input id="` + regexp.QuoteMeta(id) + `"[^>]*>`).FindString(markup)
	if tag == "" {
		t.Fatalf("index.html draws no input %s, so this test reads nothing", id)
	}
	value := regexp.MustCompile(`\b` + name + `="(-?\d+)"`).FindStringSubmatch(tag)
	if value == nil {
		return 0, false
	}
	n, err := strconv.Atoi(value[1])
	if err != nil {
		t.Fatalf("%s: %s=%q is not a number: %v", id, name, value[1], err)
	}
	return n, true
}

// TestTheNumberInputsOfferTheBoundsTheProgramEnforces holds the settings page's number
// fields to the bounds the configuration refuses outside of, and asks the program for
// them rather than comparing two copies of a number: a bound moved in internal/config
// and left behind in the markup fails here.
//
// It is worth a test because the page used to offer a floor and no ceiling, so a reader
// learned the ceiling by being refused after a save; and because this is exactly the
// place where the same fact is written twice - once in the configuration, once in the
// markup - which is what the rest of this round is about.
func TestTheNumberInputsOfferTheBoundsTheProgramEnforces(t *testing.T) {
	page, err := fs.ReadFile(webui.Assets(), "index.html")
	if err != nil {
		t.Fatalf("reading index.html out of the embedded page: %v", err)
	}
	markup := string(page)

	// accepted asks the program whether a value of the field is one it would save.
	accepted := func(c numberInput, v int) bool {
		cfg := saveableConfig(t)
		c.set(cfg, v)
		_, refused := cfg.Validate()[c.field]
		return !refused
	}

	for _, c := range boundedNumberInputs {
		low, hasLow := attributeOf(t, markup, c.id, "min")
		if !hasLow {
			t.Errorf("%s offers no min, so the page accepts a value the program refuses", c.id)
		} else {
			if !accepted(c, low) {
				t.Errorf("%s offers min=%d, and the program refuses it (%s)", c.id, low, cfgRefusal(t, c, low))
			}
			if low > 0 && accepted(c, low-1) {
				t.Errorf("%s offers min=%d, and the program accepts %d: the page is refusing a value that would be saved",
					c.id, low, low-1)
			}
		}

		high, hasHigh := attributeOf(t, markup, c.id, "max")
		if !hasHigh {
			t.Errorf("%s offers no max, so a reader learns the ceiling by being refused after a save", c.id)
			continue
		}
		if !accepted(c, high) {
			t.Errorf("%s offers max=%d, and the program refuses it (%s)", c.id, high, cfgRefusal(t, c, high))
		}
		// The value just past it is refused: a page offering a ceiling one below the
		// program's own would be refusing something the save would have taken.
		if accepted(c, high+1) {
			t.Errorf("%s offers max=%d, and the program accepts %d: the page's ceiling is below the program's",
				c.id, high, high+1)
		}
	}
}

// cfgRefusal names the refusal the program answers a value with, for the failure
// message: the key alone says which bound was hit.
func cfgRefusal(t *testing.T, c numberInput, v int) string {
	t.Helper()

	cfg := saveableConfig(t)
	c.set(cfg, v)
	if key, refused := cfg.Validate()[c.field]; refused {
		return key
	}
	return "none"
}

// TestTheNumberInputsAreOnesThePageCanRead is the other half of the same fact: the ids
// this test finds the bounds by are read by the script, so a rename in the markup alone
// shows up here rather than as a box nothing fills.
func TestTheNumberInputsAreOnesThePageCanRead(t *testing.T) {
	script := pageScript(t)
	for _, c := range boundedNumberInputs {
		if n := strings.Count(script, `"`+c.id+`"`); n == 0 {
			t.Errorf("app.js never names %q, so the bound this test finds is read off a box the page does not fill", c.id)
		}
	}
}
