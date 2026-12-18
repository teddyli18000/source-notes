package config

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// withLookupHost says what the name server answers for the duration of one test: the
// names it knows and the addresses they have, so a warning about where the portal is can
// be checked without a network. A name the map does not hold fails, which is the case the
// warning has to stay quiet about - and the case a machine with no name server at all is
// in, which is why the failure branch is a branch and not an error to be avoided.
func withLookupHost(t *testing.T, names map[string][]string) *[]string {
	t.Helper()

	old := lookupHost
	var asked []string
	lookupHost = func(host string) ([]string, error) {
		asked = append(asked, host)
		if addrs, ok := names[host]; ok {
			return addrs, nil
		}
		return nil, fmt.Errorf("no such host %s", host)
	}
	t.Cleanup(func() { lookupHost = old })
	return &asked
}

// portalRangeConfig is the shape the warning is about: a campus range and the portal
// address the same configuration names.
func portalRangeConfig(ranges []string, portal string) *Config {
	cfg := defaultConfig()
	cfg.CampusCIDRs = ranges
	cfg.PortalBaseURL = portal
	return cfg
}

// portalWarnings is the one line SE-4 adds, or "" when the list holds none: the other
// warnings in this family are about a single range and are not what these tests are
// looking at, so they are left out by their prefix.
func portalWarnings(cfg *Config) []string {
	var out []string
	for _, line := range cfg.CampusRangeWarnings() {
		if strings.HasPrefix(line, "portalBaseUrl=") {
			out = append(out, line)
		}
	}
	return out
}

// TestAPortalInsideARangeIsNotWarnedAbout is the direction that keeps the warning
// worth reading: the configuration the feature is for - the campus range and the portal
// on the same network - says nothing.
func TestAPortalInsideARangeIsNotWarnedAbout(t *testing.T) {
	defer withLookupHost(t, nil)

	for _, c := range []struct {
		what   string
		ranges []string
		portal string
	}{
		{"the portal address inside the only range", []string{"10.9.0.0/16"}, "http://10.9.1.3/"},
		{"inside one of several ranges", []string{"192.168.0.0/16", "10.9.0.0/16"}, "http://10.9.1.3/"},
		{"inside a range wider than itself", []string{"10.0.0.0/8"}, "http://10.9.1.3/"},
		{"inside the range that matches every address", []string{"0.0.0.0/0"}, "http://10.9.1.3/"},
		{"an IPv6 portal inside an IPv6 range", []string{"fd00::/8"}, "http://[fd00::1]/"},
		{"a portal with a port, which is not part of its address", []string{"10.9.0.0/16"}, "http://10.9.1.3:801/"},
	} {
		if got := portalWarnings(portalRangeConfig(c.ranges, c.portal)); len(got) != 0 {
			t.Errorf("%s: %d warning(s), want none: %v", c.what, len(got), got)
		}
	}
}

// TestAPortalOutsideEveryRangeIsWarnedAboutOnce is the finding itself: the ranges and
// the portal name two different networks, the address half of the campus test therefore
// says nothing about the network the portal is reached over, and the reader is told which
// addresses and which ranges disagree - once, not once per range.
func TestAPortalOutsideEveryRangeIsWarnedAboutOnce(t *testing.T) {
	defer withLookupHost(t, nil)

	cfg := portalRangeConfig([]string{"10.9.0.0/16", "fd00::/8"}, "http://192.168.1.1:801/eportal/")
	got := portalWarnings(cfg)
	if len(got) != 1 {
		t.Fatalf("%d warning(s), want exactly one: %v", len(got), got)
	}
	line := got[0]
	for _, want := range []string{
		// The two facts the reader has to see together: which address, which ranges.
		"portalBaseUrl=http://192.168.1.1:801/eportal/",
		"192.168.1.1",
		"10.9.0.0/16 fd00::/8",
		// And what it costs them: the second half of the test is false and the long wait
		// takes over, which is the consequence rather than a preference.
		"address half of the campus test",
		"off the campus network",
		"off-campus bound",
	} {
		if !strings.Contains(line, want) {
			t.Errorf("the warning does not say %q: %s", want, line)
		}
	}
	// The line is one line: a log line that broke in two would be a different record.
	if strings.Contains(line, "\n") {
		t.Errorf("the warning is more than one line: %q", line)
	}
}

// TestAPortalNameIsResolvedBeforeItIsCompared is what "really look it up" means: a name
// is resolved and the addresses it answers with are what the ranges are asked about, so a
// portal written as a name inside the range says nothing and one outside it says the same
// line an address would.
func TestAPortalNameIsResolvedBeforeItIsCompared(t *testing.T) {
	asked := withLookupHost(t, map[string][]string{
		"portal.campus.example":    {"10.9.1.3", "fd00::1"},
		"portal.elsewhere.example": {"203.0.113.9"},
	})

	inside := portalRangeConfig([]string{"10.9.0.0/16"}, "http://portal.campus.example/")
	if got := portalWarnings(inside); len(got) != 0 {
		t.Errorf("a name that resolves into the range was warned about: %v", got)
	}
	// One address inside is enough, whatever the other one is: that is the address the
	// portal can be reached on, and the half of the test it settles can be true.
	mixed := portalRangeConfig([]string{"10.9.0.0/16"}, "http://portal.campus.example/")
	if got := portalWarnings(mixed); len(got) != 0 {
		t.Errorf("a name with one address inside the range was warned about: %v", got)
	}
	if len(*asked) == 0 {
		t.Fatal("the name was never resolved, so the comparison was against the text of the address")
	}

	outside := portalRangeConfig([]string{"10.9.0.0/16"}, "http://portal.elsewhere.example/")
	got := portalWarnings(outside)
	if len(got) != 1 {
		t.Fatalf("%d warning(s), want exactly one: %v", len(got), got)
	}
	for _, want := range []string{"portal.elsewhere.example", "203.0.113.9", "10.9.0.0/16", "address half of the campus test"} {
		if !strings.Contains(got[0], want) {
			t.Errorf("the warning does not say %q: %s", want, got[0])
		}
	}
}

// TestAPortalNameThatDoesNotResolveSaysNothing is the branch a machine with no name
// server takes: an address that cannot be found out is not an address outside the range,
// and a warning saying so would point at the wrong network. The lookup is attempted - the
// program does not decide from the shape of the name - and the whole thing stays quiet.
func TestAPortalNameThatDoesNotResolveSaysNothing(t *testing.T) {
	asked := withLookupHost(t, nil)

	cfg := portalRangeConfig([]string{"10.9.0.0/16"}, "http://portal.nowhere.example/")
	if got := portalWarnings(cfg); len(got) != 0 {
		t.Errorf("a name that does not resolve produced a warning: %v", got)
	}
	if len(*asked) != 1 || (*asked)[0] != "portal.nowhere.example" {
		t.Errorf("the name server was asked %v, want one question about portal.nowhere.example", *asked)
	}
}

// TestAPortalThatCannotBePlacedAtAllSaysNothing holds the other three ways the portal
// address can tell the program nothing: no address at all, an address this build cannot
// read, and a name answering with something that is not an address. None of them may
// panic, and none may be reported as being outside the ranges.
func TestAPortalThatCannotBePlacedAtAllSaysNothing(t *testing.T) {
	withLookupHost(t, map[string][]string{"portal.no-address.example": {"not-an-address"}})

	for _, c := range []struct {
		what   string
		portal string
	}{
		{"no portal address at all", ""},
		{"an address with no host in it", "http:///eportal/"},
		{"a value that is not an address", "not a url at all"},
		{"a name whose answers are not addresses", "http://portal.no-address.example/"},
	} {
		cfg := portalRangeConfig([]string{"10.9.0.0/16"}, c.portal)
		if got := portalWarnings(cfg); len(got) != 0 {
			t.Errorf("%s: %d warning(s), want none: %v", c.what, len(got), got)
		}
	}
}

// TestASaveAndALoadEachSayThePortalIsOutsideTheRanges is the three entries the warning has
// to reach. Two of them are here - a save, which is what both --save and the settings page
// go through, and a file read from disk - because the warning lives in the one list those
// entries already write out; the page's own path is the same Save under a different caller.
func TestASaveAndALoadEachSayThePortalIsOutsideTheRanges(t *testing.T) {
	defer withLookupHost(t, nil)

	// The save: a configuration the program is asked to write.
	lines := captureWarnings(t)
	cfg := defaultConfig()
	cfg.path = filepath.Join(t.TempDir(), "config.json")
	cfg.CampusCIDRs = []string{"10.9.0.0/16"}
	cfg.PortalBaseURL = "http://192.168.1.1/"
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if !strings.Contains(strings.Join(*lines, "\n"), "portalBaseUrl=http://192.168.1.1/ is 192.168.1.1") {
		t.Errorf("the save did not say the portal is outside the ranges: %v", *lines)
	}

	// The load: the same file read back by a program that did not write it.
	path := filepath.Join(t.TempDir(), "config.json")
	body := `{"accounts":[{"username":"s1234567","password":"p@ss","isps":[""]}],` +
		`"portalBaseUrl":"http://192.168.1.1/","campusCIDRs":["10.9.0.0/16"]}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	lines = captureWarnings(t)
	cfg, err := LoadConfig(path)
	if err != nil && !errors.Is(err, ErrLoadedWithRepairs) {
		t.Fatalf("LoadConfig: %v", err)
	}
	// The load reports what it found in the error it returns as well, which is the line a
	// caller that keeps going prints; either way the reader is told.
	said := strings.Join(*lines, "\n")
	if err != nil {
		said += "\n" + err.Error()
	}
	if !strings.Contains(said, "is 192.168.1.1") || !strings.Contains(said, "which is in none of the campus ranges") {
		t.Errorf("the load did not say the portal is outside the ranges: %s", said)
	}
	if cfg.PortalBaseURL != "http://192.168.1.1/" {
		t.Errorf("the load changed the portal address to %q", cfg.PortalBaseURL)
	}
}

// TestThePortalWarningIsNotARefusal holds the other half of the discipline: the
// value is written as it was, and the criterion is not changed by a warning. A refusal
// here would leave the deployment that really does reach its portal from off campus with
// no way to run at all.
func TestThePortalWarningIsNotARefusal(t *testing.T) {
	defer withLookupHost(t, nil)

	cfg := portalRangeConfig([]string{"10.9.0.0/16"}, "http://192.168.1.1/")
	cfg.Accounts = []Account{{Username: "s1234567", Password: "p@ss", ISPs: []string{""}}}
	if errs := cfg.Validate(); len(errs) != 0 {
		t.Errorf("the configuration was refused for a range list the portal is not in: %v", errs)
	}
	// And the ranges the criterion uses are the ones written: the warning says what the
	// pair will do, it does not edit the pair.
	ranges := cfg.CampusNetworks()
	if len(ranges) != 1 || ranges[0].String() != "10.9.0.0/16" {
		t.Errorf("CampusNetworks = %v, want the one range as written", ranges)
	}
	if ip := net.ParseIP("192.168.1.1"); len(ranges) == 1 && ranges[0].Contains(ip) {
		t.Error("the criterion now holds the portal address, which would be the warning changing the test")
	}
}
