package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"sdautologin/internal/config"
)

// This file holds the usage text to the ranges the program really refuses a value
// outside of. Two numbers for one bound is what this round kept finding: the text said
// one thing, the refusal another, and the configuration a third. The text now prints
// the range from the constants (see rangeWords in cli.go), and those constants are
// compared here with the range internal/config accepts - asked of Config.Validate
// rather than read out of a copy, since those bounds are not exported and a copy in
// this package is exactly what must not drift.

// optionRange is one numeric option, the field it sets, and the bounds this package
// refuses a value with.
type optionRange struct {
	option string
	field  string
	set    func(*config.Config, int)
	low    int
	high   int
}

// optionRanges is the three ranges the usage text prints, read from the constants
// rather than written out here.
func optionRanges() []optionRange {
	return []optionRange{
		{"--interval=", "checkIntervalSeconds", func(c *config.Config, v int) { c.CheckIntervalSeconds = v }, minCheckIntervalSeconds, maxCheckIntervalSeconds},
		{"--timeout=", "httpTimeoutSeconds", func(c *config.Config, v int) { c.HTTPTimeoutSeconds = v }, minHTTPTimeoutSeconds, maxHTTPTimeoutSeconds},
		{"--off-campus-interval=", "offCampusCheckSeconds", func(c *config.Config, v int) { c.OffCampusCheckSeconds = v }, minOffCampusCheckSeconds, maxOffCampusCheckSeconds},
	}
}

// configTakes reports whether a configuration holding value in field passes its own
// validation. The rest of the configuration is one whose other fields are valid, so
// nothing but the field under test can be what a refusal is about.
func configTakes(field string, value int, set func(*config.Config, int)) bool {
	cfg := &config.Config{
		PortalBaseURL: "http://10.9.1.3/",
		EportalURL:    "http://10.9.1.3:801/eportal/",
		AccountPrefix: ",0,",
	}
	set(cfg, value)
	_, refused := cfg.Validate()[field]
	return !refused
}

// rangeWalkLimit is how far the walk in configRange goes before giving up: every bound
// this program holds is far below it, and it has to fit an int on the 32-bit targets the
// build gate compiles for, which the 1<<31 of a plain 32-bit walk does not - windows/386
// is one of the targets and its vet is what said so.
const rangeWalkLimit = 1 << 20

// configRange returns the smallest and the largest value the configuration accepts for
// field, found by asking it. Accepted values are one run - nothing below the low bound,
// everything between the two, nothing above the high one - so the ends are found by
// walking up to the run and then bisecting its two edges.
func configRange(t *testing.T, field string, set func(*config.Config, int)) (int, int) {
	t.Helper()
	// Any accepted value: the refused ones below the run are walked over by doubling.
	seed := 1
	for seed < rangeWalkLimit && !configTakes(field, seed, set) {
		seed *= 2
	}
	if seed >= rangeWalkLimit {
		t.Fatalf("%s: the configuration accepted nothing this test offered, so its range was not found", field)
	}
	// The largest accepted one: doubling up until a value is refused, then bisecting
	// the gap that is left.
	taken, refused := seed, 0
	for v := seed * 2; v < rangeWalkLimit; v *= 2 {
		if configTakes(field, v, set) {
			taken = v
			continue
		}
		refused = v
		break
	}
	if refused == 0 {
		t.Fatalf("%s: no upper bound was found, so the scan no longer matches how the bound is written", field)
	}
	for refused-taken > 1 {
		mid := (taken + refused) / 2
		if configTakes(field, mid, set) {
			taken = mid
		} else {
			refused = mid
		}
	}
	high := taken
	// The smallest accepted one: between 0, which these options do not take, and high,
	// where acceptance turns on once and stays on.
	if configTakes(field, 0, set) {
		t.Fatalf("%s: the configuration accepts 0, so a lower bound is not what this test looks for", field)
	}
	low, high2 := 0, high
	for high2-low > 1 {
		mid := (low + high2) / 2
		if configTakes(field, mid, set) {
			high2 = mid
		} else {
			low = mid
		}
	}
	return high2, high
}

// usageOptionBlock returns the lines the usage text gives one option, with the
// wrapping turned back into single spaces, so a range split across two lines is still
// one phrase.
func usageOptionBlock(t *testing.T, text, option string) string {
	t.Helper()
	at := strings.Index(text, "\n  "+option)
	if at < 0 {
		t.Fatalf("the usage text does not name %s", option)
	}
	lines := strings.Split(text[at+1:], "\n")
	block := []string{lines[0]}
	for _, line := range lines[1:] {
		// A new option starts in the second column, a continuation line is indented
		// further, and anything else (a blank line, a heading) ends this option.
		if !strings.HasPrefix(line, "     ") {
			break
		}
		block = append(block, line)
	}
	return strings.Join(strings.Fields(strings.Join(block, " ")), " ")
}

// TestTheUsageNamesTheSameRangesTheConfigurationHolds is the assertion this task
// exists for: what the usage text says an option accepts, and what the configuration
// accepts, are the same two numbers. It fails on either side - a digit typed into the
// usage text, a bound moved in this package, or a bound moved in internal/config - so
// neither copy can drift on its own.
func TestTheUsageNamesTheSameRangesTheConfigurationHolds(t *testing.T) {
	text := usageText(t)
	for _, c := range optionRanges() {
		low, high := configRange(t, c.field, c.set)
		if low <= 0 || high <= low {
			t.Fatalf("%s: the scan found %d to %d, which is no range: it no longer follows how the bound is written", c.option, low, high)
		}
		block := usageOptionBlock(t, text, c.option)

		// 1. The text gives the range the configuration holds a file to.
		if want := fmt.Sprintf("%d to %d", low, high); !strings.Contains(block, want) {
			t.Errorf("the usage text does not give %s... the range the configuration accepts (%s):\n%s", c.option, want, block)
		}

		// 2. This package refuses with those same bounds.
		if c.low != low || c.high != high {
			t.Errorf("%s: the command line refuses %d to %d, and the configuration accepts %d to %d: one of the two numbers is written twice and has drifted",
				c.option, c.low, c.high, low, high)
		}

		// 3. And it refuses exactly there: both ends are taken, one past each end is not.
		for _, v := range []int{low, high} {
			if _, err := secondsValue(c.option, strconv.Itoa(v), c.low, c.high); err != nil {
				t.Errorf("%s: the configuration accepts %d and the command line refused it: %v", c.option, v, err)
			}
		}
		for _, v := range []int{low - 1, high + 1} {
			if v <= 0 {
				continue
			}
			if _, err := secondsValue(c.option, strconv.Itoa(v), c.low, c.high); err == nil {
				t.Errorf("%s: the configuration refuses %d and the command line took it", c.option, v)
			}
		}
	}
}

// usageFormat returns the format string printUsage writes through: the text before
// substitution, which is where a range would have to be typed by hand.
func usageFormat(t *testing.T) string {
	t.Helper()
	source, err := os.ReadFile("cli.go")
	if err != nil {
		t.Fatalf("reading cli.go: %v", err)
	}
	const start = "fmt.Fprintf(w, `"
	at := strings.Index(string(source), start)
	if at < 0 {
		t.Fatal("cli.go no longer writes the usage text through fmt.Fprintf with one literal, so this scan no longer matches how it is written")
	}
	rest := string(source)[at+len(start):]
	end := strings.Index(rest, "`,")
	if end < 0 {
		t.Fatal("the usage literal is not closed where this scan expects it")
	}
	return rest[:end]
}

// TestTheUsagePrintsTheUpperBoundsInsteadOfTypingThem holds the other half of the same
// rule: the upper end of each range is not in the text at all. It used to be, and a
// number typed into prose is a number that can be typed wrong; the lower ends are
// single digits that occur all over the text, so what is checked is that each of them
// is substituted as well - every range arrives through a %s.
func TestTheUsagePrintsTheUpperBoundsInsteadOfTypingThem(t *testing.T) {
	format := usageFormat(t)
	for _, c := range optionRanges() {
		if digits := strconv.Itoa(c.high); strings.Contains(format, digits) {
			t.Errorf("the usage text carries %s, which is the upper end of %s: it is printed from the constant, so the number belongs in the constant alone",
				digits, c.option)
		}
	}
	// The version and the three ranges: one substitution each. A range added to the
	// text without one is the hand-typed number this test is about.
	if got, want := strings.Count(format, "%s"), 1+len(optionRanges()); got != want {
		t.Errorf("the usage text has %d %%s substitutions, want %d: the version and one per printed range", got, want)
	}
}
