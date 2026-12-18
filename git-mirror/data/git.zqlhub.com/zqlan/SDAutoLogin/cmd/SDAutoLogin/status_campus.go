package main

import (
	"net"

	"sdautologin/internal/config"
)

// interfaceAddrs is net.InterfaceAddrs, a variable so a test can say what this
// machine's addresses are without this machine.
var interfaceAddrs = net.InterfaceAddrs

// The three answers the campus half of the status report gives. They are the words the
// JSON field carries, so a monitoring script reads one of them and nothing else.
const (
	// campusOn: the campus test puts this machine on the campus network.
	campusOn = "on"
	// campusOff: the campus test puts it away from the campus network. That is a state
	// of its own, not a failure: the program is idle by design there.
	campusOff = "off"
	// campusUnknown: the configuration cannot tell. With no campus ranges named, a portal
	// that does not answer may be a machine that left or a portal that is down, and
	// nothing here can say which.
	campusUnknown = "unknown"
)

// exitOffCampus is the exit code status answers when this machine is away from the
// campus network. It is a code of its own because that state is not the one the other
// codes describe: 1 says the portal could not be asked, and off the campus network it
// could not be asked for a reason nothing is wrong with.
//
// 7, and not the 4 this first used: 4 is the login command's answer for a portal that
// refused the credentials, and one number with two meanings on one command line is a
// script that reads the wrong one - a retry loop built on "4 is away, try again later"
// would hammer a portal that has already refused the password. See
// exit_codes_test.go: the codes of the two commands are compared on every run of the
// tests, so the next new answer picks a number neither of them uses.
const exitOffCampus = 7

// campusVerdict is whether this machine is on the campus network, in the terms the check
// loop uses: when campusCIDRs names any range, one of this machine's own addresses is
// inside one of them; when none is named, the portal answering is the whole test.
//
// It is the same rule as the loop's (see internal/service/campus.go), evaluated on the
// answer the status command already has: the portal has been asked once, so only the
// address half is left to look at, and the answer is the verdict rather than a second
// question to the portal. Nothing is signed in and no session list is read, which is what
// makes it usable from a container health check.
func campusVerdict(cfg *config.Config, portalAnswered bool) string {
	ranges := cfg.CampusNetworks()
	if len(ranges) == 0 {
		if portalAnswered {
			return campusOn
		}
		return campusUnknown
	}
	inRange, known := addressInCampusRanges(ranges)
	if !known {
		return campusUnknown
	}
	if inRange {
		return campusOn
	}
	return campusOff
}

// addressInCampusRanges reports whether one of this machine's own addresses is inside one
// of the ranges, and whether that could be found out at all. An address list that cannot
// be read says nothing about where the machine is, and the verdict is then unknown rather
// than a guess: this is the report, not a decision the program acts on.
func addressInCampusRanges(ranges []*net.IPNet) (bool, bool) {
	addrs, err := interfaceAddrs()
	if err != nil {
		return false, false
	}
	for _, addr := range addrs {
		var ip net.IP
		switch a := addr.(type) {
		case *net.IPNet:
			ip = a.IP
		case *net.IPAddr:
			ip = a.IP
		}
		if ip == nil {
			continue
		}
		for _, network := range ranges {
			if network.Contains(ip) {
				return true, true
			}
		}
	}
	return false, true
}
