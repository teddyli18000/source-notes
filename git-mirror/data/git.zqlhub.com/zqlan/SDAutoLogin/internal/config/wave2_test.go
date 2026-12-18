package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// withLocalAddresses makes this machine's addresses the ones a test names, and
// captureWarnings collects what a save or a load writes, for the duration of one test.
func withLocalAddresses(t *testing.T, addrs ...string) {
	t.Helper()
	old := localAddresses
	t.Cleanup(func() { localAddresses = old })
	list := make([]net.Addr, 0, len(addrs))
	for _, raw := range addrs {
		ip := net.ParseIP(raw)
		if ip == nil {
			t.Fatalf("%q is not an address", raw)
		}
		mask := net.CIDRMask(32, 32)
		if ip.To4() == nil {
			mask = net.CIDRMask(128, 128)
		}
		list = append(list, &net.IPNet{IP: ip, Mask: mask})
	}
	localAddresses = func() ([]net.Addr, error) { return list, nil }
}

func captureWarnings(t *testing.T) *[]string {
	t.Helper()
	old := warnf
	var lines []string
	warnf = func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	t.Cleanup(func() { warnf = old })
	return &lines
}

// TestTheCampusRangeWarningsNameTheRangesThatDisableTheGate is the warning R-4 asks for:
// a range that matches every address, or that holds an address this machine carries
// wherever it goes, turns the second half of the campus test into a constant. Each of
// those gets one line, and a range of campus size holding this machine's address - the
// configuration the feature is for - gets none.
func TestTheCampusRangeWarningsNameTheRangesThatDisableTheGate(t *testing.T) {
	withLocalAddresses(t, "127.0.0.1", "10.9.1.23", "fe80::1")

	for _, c := range []struct {
		what   string
		ranges []string
		want   int
		names  []string
	}{
		{"no ranges at all", nil, 0, nil},
		{"a campus range holding this machine's address", []string{"10.9.0.0/16"}, 0, nil},
		{"the whole IPv4 space", []string{"0.0.0.0/0"}, 1, []string{"matches every address"}},
		{"the whole IPv6 space", []string{"::/0"}, 1, []string{"matches every address"}},
		{"the loopback network", []string{"127.0.0.0/8"}, 1, []string{"loopback address 127.0.0.1"}},
		{"a whole private block", []string{"10.0.0.0/8"}, 1, []string{"(10.9.1.23)", "broader than a campus network"}},
		{"a link-local block", []string{"fe80::/10"}, 1, []string{"link-local address fe80::1"}},
		{"a value that is not a range is Validate's business", []string{"10.9.1.3"}, 0, nil},
		{"blank rows are dropped on save", []string{""}, 0, nil},
	} {
		cfg := &Config{CampusCIDRs: c.ranges}
		got := cfg.CampusRangeWarnings()
		if len(got) != c.want {
			t.Errorf("%s: %d warning(s), want %d: %v", c.what, len(got), c.want, got)
			continue
		}
		for _, name := range c.names {
			if !strings.Contains(got[0], name) {
				t.Errorf("%s: the warning does not name %q: %s", c.what, name, got[0])
			}
		}
		for _, line := range got {
			// The wording has to say what the reader loses: the gate cannot tell an away
			// machine any more, so the long wait and the off-campus state do not happen.
			if !strings.Contains(line, "campus test") {
				t.Errorf("%s: the warning does not say what the campus test will do: %s", c.what, line)
			}
			if !strings.Contains(line, "will not happen") && !strings.Contains(line, "can never say") &&
				!strings.Contains(line, "may not happen") {
				t.Errorf("%s: the warning does not say the gate stops working: %s", c.what, line)
			}
		}
	}
}

// TestASaveSaysWhatItChangedAndWhatTheRangesWillDo is the page's side of R-4 and R-6: the
// save happens, the value the program will use is the one that reaches the file, and the
// two things the reader cannot see otherwise - a number that was changed and a range that
// disables the gate - are written out.
func TestASaveSaysWhatItChangedAndWhatTheRangesWillDo(t *testing.T) {
	withLocalAddresses(t, "127.0.0.1")
	lines := captureWarnings(t)

	cfg := defaultConfig()
	cfg.path = filepath.Join(t.TempDir(), "config.json")
	cfg.CheckIntervalSeconds = 999999
	cfg.CampusCIDRs = []string{"127.0.0.0/8"}

	if err := cfg.Save(); err != nil {
		t.Fatalf("a configuration with a value out of range was not saved: %v", err)
	}

	joined := strings.Join(*lines, "\n")
	if !strings.Contains(joined, "checkIntervalSeconds=999999 was replaced in memory with 86400") {
		t.Errorf("the save did not say it changed the interval: %v", *lines)
	}
	if !strings.Contains(joined, "loopback address 127.0.0.1") {
		t.Errorf("the save did not say what the range does to the campus test: %v", *lines)
	}

	// What the file holds is what the program uses: the point of saying it is that the two
	// agree, not that the reader is told about a value nothing uses.
	stored, err := os.ReadFile(cfg.path)
	if err != nil {
		t.Fatal(err)
	}
	var onDisk struct {
		CheckIntervalSeconds int `json:"checkIntervalSeconds"`
	}
	if err := json.Unmarshal(stored, &onDisk); err != nil {
		t.Fatal(err)
	}
	if onDisk.CheckIntervalSeconds != maxCheckIntervalSeconds {
		t.Errorf("the file holds checkIntervalSeconds=%d, want %d", onDisk.CheckIntervalSeconds, maxCheckIntervalSeconds)
	}
}

// TestALoadReportsTheNumbersItChanged is the file's side of R-6: a hand edited 1 is run at
// 5 and a -1 is run at 3, and both are named in the report that already exists for a
// repaired file, so a reader finds out instead of measuring. The campus range is warned
// about on the same read.
func TestALoadReportsTheNumbersItChanged(t *testing.T) {
	withLocalAddresses(t, "127.0.0.1")
	lines := captureWarnings(t)

	path := filepath.Join(t.TempDir(), "config.json")
	body := `{"accounts":[{"username":"s1234567","password":"p@ss","isps":[""]}],` +
		`"checkIntervalSeconds":1,"offCampusCheckSeconds":999999,"preferredMoveLimit":-1,` +
		`"campusCIDRs":["127.0.0.0/8"]}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadConfig(path)
	if err == nil {
		t.Fatal("a file whose numbers were changed in memory was read without a report")
	}
	if !errors.Is(err, ErrLoadedWithRepairs) {
		t.Fatalf("the load did not report the repairs as repairs: %v", err)
	}
	for _, want := range []string{
		"checkIntervalSeconds=1 was replaced in memory with 5",
		"offCampusCheckSeconds=999999 was replaced in memory with 86400",
		"preferredMoveLimit=-1 was replaced in memory with 3",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the report does not say %q: %v", want, err)
		}
	}
	if cfg.CheckIntervalSeconds != 5 || cfg.OffCampusCheckSeconds != maxOffCampusCheckSeconds || cfg.PreferredMoveLimit != 3 {
		t.Errorf("the values were not the repaired ones: interval=%d offCampus=%d moveLimit=%d",
			cfg.CheckIntervalSeconds, cfg.OffCampusCheckSeconds, cfg.PreferredMoveLimit)
	}
	if !strings.Contains(strings.Join(*lines, "\n"), "loopback address 127.0.0.1") {
		t.Errorf("the load did not warn about the range: %v", *lines)
	}
}

// TestTheSummaryDoesNotWriteEveryRangeIntoOneLine is SE-5: a configuration may hold
// thousands of ranges, and the summary is one record of a log that rotates. The line names
// a few and counts the rest.
func TestTheSummaryDoesNotWriteEveryRangeIntoOneLine(t *testing.T) {
	cfg := defaultConfig()
	cfg.CampusCIDRs = make([]string, 4000)
	for i := range cfg.CampusCIDRs {
		cfg.CampusCIDRs[i] = fmt.Sprintf("10.%d.%d.0/24", i/256, i%256)
	}

	line := cfg.Summary()
	if len(line) >= 1024 {
		t.Errorf("the summary of 4000 ranges is %d bytes, want less than 1 KiB", len(line))
	}
	if !strings.Contains(line, "(+3996 more)") {
		t.Errorf("the summary does not say how many ranges it left out: %s", line)
	}
	// A short list is still written whole: the count is what changes, not the format.
	cfg.CampusCIDRs = []string{"10.9.0.0/16", "fd00::/8"}
	if line := cfg.Summary(); !strings.Contains(line, `campusCIDRs="10.9.0.0/16 fd00::/8"`) {
		t.Errorf("a short list is no longer written whole: %s", line)
	}
	if line := cfg.Summary(); !strings.Contains(line, "more") && strings.Contains(line, "(+") {
		t.Errorf("a short list was counted: %s", line)
	}
}
