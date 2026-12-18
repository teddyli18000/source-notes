package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"testing"

	"sdautologin/internal/config"
	"sdautologin/internal/portal"
)

// withLocalAddresses makes this machine's addresses the ones a test names, for the
// duration of one test.
func withLocalAddresses(t *testing.T, addrs ...string) {
	t.Helper()
	old := interfaceAddrs
	t.Cleanup(func() { interfaceAddrs = old })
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
	interfaceAddrs = func() ([]net.Addr, error) { return list, nil }
}

// TestTheCampusVerdictSaysOnOffOrUnknown holds the three answers the status report has
// to tell apart. The rule is the check loop's: with campusCIDRs naming any range, one of
// this machine's own addresses inside one of them is what puts the machine on the campus
// network; with none named, the portal answering is the whole test and a portal that does
// not answer says nothing about where the machine is.
func TestTheCampusVerdictSaysOnOffOrUnknown(t *testing.T) {
	withLocalAddresses(t, "10.9.1.23")

	for _, c := range []struct {
		what     string
		ranges   []string
		answered bool
		want     string
	}{
		{"no ranges and the portal answered: on the campus network", nil, true, campusOn},
		{"no ranges and no answer: nothing can tell", nil, false, campusUnknown},
		{"a range holding this address: on the campus network", []string{"10.9.0.0/16"}, true, campusOn},
		{"that range and no answer: still on it, the portal is the trouble", []string{"10.9.0.0/16"}, false, campusOn},
		{"a range that does not hold it: away, portal or not", []string{"172.16.0.0/12"}, true, campusOff},
		{"the same, the portal silent", []string{"172.16.0.0/12"}, false, campusOff},
	} {
		cfg := &config.Config{CampusCIDRs: c.ranges}
		if got := campusVerdict(cfg, c.answered); got != c.want {
			t.Errorf("%s: campus = %q, want %q", c.what, got, c.want)
		}
	}
}

// TestAnAddressListThatCannotBeReadIsUnknownNotOnCampus: a machine whose interfaces
// cannot be listed has not said where it is, and the report says that rather than
// guessing either way.
func TestAnAddressListThatCannotBeReadIsUnknownNotOnCampus(t *testing.T) {
	old := interfaceAddrs
	t.Cleanup(func() { interfaceAddrs = old })
	interfaceAddrs = func() ([]net.Addr, error) { return nil, errors.New("no interfaces here") }

	cfg := &config.Config{CampusCIDRs: []string{"10.9.0.0/16"}}
	if got := campusVerdict(cfg, true); got != campusUnknown {
		t.Errorf("campus = %q, want %q", got, campusUnknown)
	}
}

// TestStatusExitCodeKeepsItsOldAnswersAndAddsTheAwayOne pins the promise to existing
// scripts: 0 online, 1 unknown, 3 not signed in are unchanged for every report that is
// not away, and away gets a code of its own.
func TestStatusExitCodeKeepsItsOldAnswersAndAddsTheAwayOne(t *testing.T) {
	cases := []struct {
		what   string
		st     portal.Status
		campus string
		want   int
	}{
		{"online", portal.Status{Reachable: true, Known: true, Online: true}, campusOn, 0},
		{"the portal says this client is not signed in", portal.Status{Reachable: true, Known: true}, campusOn, 3},
		{"the portal answered nothing usable", portal.Status{Reachable: true}, campusOn, 1},
		{"the portal did not answer and nothing can tell why", portal.Status{}, campusUnknown, 1},
		{"away and the portal silent", portal.Status{}, campusOff, exitOffCampus},
		{"away and the portal answered", portal.Status{Reachable: true, Known: true}, campusOff, exitOffCampus},
		{"away even though the portal says not signed in", portal.Status{Reachable: true, Known: true}, campusOff, exitOffCampus},
	}
	for _, c := range cases {
		if got := statusExitCode(c.st, c.campus); got != c.want {
			t.Errorf("%s: exit code = %d, want %d", c.what, got, c.want)
		}
	}
	// The full comparison with the login command's codes is exit_codes_test.go; this
	// holds the away answer against the ones the status command itself already gave.
	for _, taken := range []int{0, 1, 2, 3} {
		if exitOffCampus == taken {
			t.Errorf("the away code is %d, which is one of the codes a script already reads", exitOffCampus)
		}
	}
}

// TestStatusJSONCarriesTheCampusField holds the field a monitor reads: the same three
// words the text form prints, under a name that does not change.
func TestStatusJSONCarriesTheCampusField(t *testing.T) {
	for _, campus := range []string{campusOn, campusOff, campusUnknown} {
		report := newStatusReport("http://10.9.1.3/", portal.Status{}, campus)
		if report.Campus != campus {
			t.Errorf("the report says campus=%q, want %q", report.Campus, campus)
		}
	}
}

// TestTheUsageNamesTheAwayExitCodeAndTheCampusField keeps the two things a reader of the
// help text needs to use the new answer: the code itself, and the JSON field.
func TestTheUsageNamesTheAwayExitCodeAndTheCampusField(t *testing.T) {
	var usage strings.Builder
	printUsage(&usage)
	text := usage.String()

	for _, want := range []string{
		"this machine is not on the campus network",
		`"campus" field is "on", "off" or "unknown"`,
		fmt.Sprintf("%d   this machine is not on the campus network", exitOffCampus),
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the usage text does not say %q", want)
		}
	}
}

// TestTheHealthCheckCountsBeingAwayAsHealthy reads the Dockerfile the image is built
// from: the health check has to read the away code rather than hand the portal answer to
// the probe, or a container carried off the campus network is unhealthy for ever.
func TestTheHealthCheckCountsBeingAwayAsHealthy(t *testing.T) {
	data, err := os.ReadFile("../../Dockerfile")
	if err != nil {
		t.Fatalf("reading the Dockerfile: %v", err)
	}
	text := string(data)
	at := strings.Index(text, "HEALTHCHECK")
	if at < 0 {
		t.Fatal("the Dockerfile has no HEALTHCHECK")
	}
	check := text[at:]
	if end := strings.Index(check, "\n\n"); end > 0 {
		check = check[:end]
	}

	if !strings.Contains(check, "status") {
		t.Errorf("the health check does not run the status command:\n%s", check)
	}
	// The number comes from the constant, so a change of the away code that the
	// Dockerfile does not follow fails here rather than leaving an image whose health
	// check reads a code status no longer answers.
	if want := fmt.Sprintf("-eq %d", exitOffCampus); !strings.Contains(check, want) {
		t.Errorf("the health check does not count the away code as healthy (%s):\n%s", want, check)
	}
	// The form it replaced handed the exit code straight to the probe, so an away
	// machine was unhealthy. Pinned by name so it cannot come back.
	if strings.Contains(check, `CMD ["/usr/local/bin/SDAutoLogin", "--home=/data", "status"]`) {
		t.Errorf("the health check hands the portal answer to the probe again:\n%s", check)
	}
}
