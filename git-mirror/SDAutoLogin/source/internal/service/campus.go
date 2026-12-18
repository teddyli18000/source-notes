package service

import (
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"sdautologin/internal/config"
	"sdautologin/internal/logging"
	"sdautologin/internal/portal"
)

// campusProbeTimeout is how long the cheap pre-check waits for the portal page
// before it says this machine is not on the campus network.
//
// It is a bound of its own and not httpTimeoutSeconds: the pre-check is one
// request whose only question is whether the address answers at all, and off the
// campus network nothing answers, so waiting the timeout a round uses would make
// every off-campus wake-up cost that. It is a variable so that a test does not
// spend it.
var campusProbeTimeout = 2 * time.Second

// campusGate is what the cheap pre-check found before a round: whether this
// machine is on the campus network, and, when it is not, which half of the
// criterion said so. The two halves are kept because they mean different things to
// the reader: a machine that is away has nothing wrong with it, and a machine that
// is on the campus network while the portal does not answer has a portal to look
// at.
type campusGate struct {
	// OnCampus is the criterion itself: the portal answered and, when the
	// configuration names campus ranges, the way this machine goes to the portal is
	// across one of them - the address the route to the portal leaves from is inside a
	// range, and, only when that route cannot be asked, an address of this machine is.
	// Only a round that has this asks the portal anything further.
	OnCampus bool
	// AddressInRange is the half the portal cannot answer: this machine reaches the
	// portal over a network the ranges name. It is answered on the address the route to
	// the portal leaves from, and on every address of this machine only when that route
	// cannot be asked (see addressInCampusRanges). It is false when no ranges are named,
	// since there is then nothing that could have said yes.
	AddressInRange bool
	// RangesConfigured is whether the address half was asked at all.
	RangesConfigured bool
	// PortalAnswered is whether the portal page answered.
	PortalAnswered bool
	// Err is why it did not, for the line a reader is shown.
	Err error
	// Page is the portal page, kept when the pre-check read it whole for a round that
	// is going to read the session off it. That is how a round on the campus network
	// asks the portal for its page once instead of twice. It is nil when no page was
	// worth keeping - the round is not going to read the session, nothing answered, or
	// the page came back in a form the fetch cannot be replaced with (portal.Page says
	// which) - and then the round fetches the page as it always did.
	Page *portal.Page
}

// away reports whether the round has nothing to do: the machine is not on the
// campus network, by either half of the criterion.
func (g campusGate) away() bool { return !g.OnCampus && !g.AddressInRange }

// routeOutOfRanges is the half of an away sentence the campus ranges answer, in the
// words the narrowed criterion can hold. The criterion is the route: the address this
// machine would reach the portal from is the one that was measured, and it is the one
// outside the ranges. The sentence it replaces - "no address of this machine is in the
// campus ranges" - stopped being true when the criterion was pinned to that route: a
// machine whose phone carries the default route does have an address inside the ranges,
// it is simply not the one the portal is reached over, and a line saying otherwise sends
// the reader to look at ranges that are in fact right.
//
// It is one constant because two of the three away sentences carry it, and internal/app
// recognises the situation by it (wordNotInRanges): a rewording has to move both halves
// at once, or the reader is sent to look at the wrong thing.
const routeOutOfRanges = "no address this machine would reach the portal from is in the campus ranges"

// reason is the one line a reader is shown for a gate that kept the round from
// running. It names the half that failed, because the two have different fixes: one
// is where the machine is, the other is the portal.
func (g campusGate) reason(cfg *config.Config) string {
	switch {
	case !g.PortalAnswered && g.AddressInRange:
		// This machine is on the campus network and the portal is not answering. The
		// round reports it as the portal's own trouble, and this is the wording that
		// always meant it. The address is the one the error names, not the configured
		// string: a portal URL may carry credentials, and the copy of it in the error has
		// the password redacted by net/http where the configured string has it as written.
		return fmt.Sprintf("portal unreachable: %v", g.Err)
	case !g.PortalAnswered:
		out := fmt.Sprintf("not on the campus network: the portal did not answer (%v)", g.Err)
		if g.RangesConfigured {
			out += ", and " + routeOutOfRanges
		}
		return out
	default:
		// The measured half, and the route as its subject: this is the fragment internal/app
		// recognises the "away, and the ranges are why" situation by (wordNotInRanges), so a
		// rewording here has to move both halves at once (see routeOutOfRanges).
		return fmt.Sprintf("not on the campus network: %s (%s)", routeOutOfRanges,
			strings.Join(config.CompactCIDRs(cfg.CampusCIDRs), " "))
	}
}

// campusGateOf runs the cheap pre-check: one request to the portal page with a
// deadline of its own and, only when the configuration names campus ranges, a
// comparison of the way this machine reaches the portal against them: the address the
// route to the portal leaves from is the one the criterion is about, because a machine
// with more than one network on it is only on the campus network if the portal is
// reached over that one (see addressInCampusRanges). Only when that route cannot be
// asked are all of this machine's addresses walked, which is what this half did before
// the route was asked.
//
// The address half is asked first because it is local and costs nothing, and because
// it settles how much of the page the pre-check reads: only when the ranges say this
// machine is on the campus network is a whole page worth reading, since only such a
// machine has a session to read. A machine away from the campus network, and a round
// that is only looking (forSession is false: a change of the network while the
// portal's own failure is being waited out), read no more of the answer than they
// did before.
//
// Asking the addresses first does not change which half settles the verdict, and it
// does not change what a round that is away costs: with no route to the portal the
// request still fails on its own deadline, and the addresses are only read a moment
// earlier than they used to be.
func (s *Service) campusGateOf(cfg *config.Config, client *portal.Client, forSession bool) campusGate {
	ranges := cfg.CampusNetworks()
	gate := campusGate{RangesConfigured: len(ranges) > 0}
	if gate.RangesConfigured {
		gate.AddressInRange = addressInCampusRanges(cfg, ranges).InRange
	}
	// Read the page whole only when the round that follows is going to read the session
	// off it, and keep it for that round. Everything else reads what the away round has
	// always read.
	if forSession && (!gate.RangesConfigured || gate.AddressInRange) {
		page := client.ReachablePage(campusProbeTimeout)
		gate.PortalAnswered, gate.Err = page.Answered, page.Err
		if page.Answered {
			// Kept even when it cannot stand in for the fetch: the reading of the session
			// then says why it fetched the page again, which is what a reader who is
			// working out what a portal is doing needs.
			gate.Page = &page
		}
	} else {
		gate.PortalAnswered, gate.Err = client.Reachable(campusProbeTimeout)
	}
	// Which half settles the verdict depends on what came back. Nothing did: the round
	// cannot read the session either way, and whether this is a machine that went away or
	// one whose portal is down is then the address half's alone to say. Something did:
	// the ranges, where they are named, are what separates a portal reachable from
	// anywhere from one reached across the campus network.
	switch {
	case !gate.PortalAnswered:
	case gate.RangesConfigured:
		gate.OnCampus = gate.AddressInRange
	default:
		// No ranges named: the portal answering is the whole criterion, which is what a
		// campus with one address on the wired and the wireless side needs.
		gate.OnCampus = true
	}
	// The line says what the address half answered and not which seam answered it: the
	// route to the portal answers it, and the enumeration of this machine's addresses
	// answers it when the route cannot be asked. Naming the route here claimed one for the
	// other; the debug lines in addressInCampusRanges are what says which of them spoke.
	logging.Log.Debug("campus gate: portal answered=%v (%v), ranges=%q, the address half of the criterion says inside=%v, on campus=%v, page kept=%v",
		gate.PortalAnswered, gate.Err, cfg.CampusCIDRs, gate.AddressInRange, gate.OnCampus, gate.Page != nil)
	return gate
}

// interfaceAddrs is net.InterfaceAddrs, a variable so that a test can say what this
// machine's addresses are without this machine.
var interfaceAddrs = net.InterfaceAddrs

// outboundAddress is the address a route to hostPort leaves this machine from: the one
// the kernel would send from, which is the one the portal is reached over.
//
// It is a variable so that a test can say what the route picks without a routing table.
// The dial it stands for is over UDP: connecting a UDP socket resolves the name, asks the
// kernel for the source address and sends no packet, so the question changes nothing on
// the network and nothing in this program's own state. A real connection would send a SYN
// to the portal before every round, which is a request to the service this program is
// still only trying to place.
var outboundAddress = sourceAddressFor

// campusRouteTimeout bounds that question. It is short because the question is now asked
// before every request of a round, and nothing on the wire is waited for: the one thing
// that can take time is the portal's name being resolved.
const campusRouteTimeout = time.Second

// sourceAddressFor reports the address this machine would send from to reach hostPort.
func sourceAddressFor(hostPort string) (net.IP, error) {
	dialer := net.Dialer{Timeout: campusRouteTimeout}
	conn, err := dialer.Dial("udp", hostPort)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	local, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || local.IP == nil || local.IP.IsUnspecified() {
		return nil, fmt.Errorf("the route to %s names no source address", hostPort)
	}
	return local.IP, nil
}

// portalRouteAddress is the host:port whose route decides which of this machine's
// addresses counts: the portal page's own, which is the address the pre-check reads and
// the one the campus-range warnings in the configuration already describe the network
// from.
//
// The port is the URL's, or the scheme's default when it names none: a route is chosen by
// destination address, and the port is here so that the dial has one at all. ok is false
// when the configured URL names no host to ask about, or names port 0, which is no port;
// the caller then makes the comparison it made before the route was asked.
func portalRouteAddress(cfg *config.Config) (hostPort string, ok bool) {
	u, err := url.Parse(strings.TrimSpace(cfg.PortalBaseURL))
	if err != nil || u.Host == "" || u.Hostname() == "" {
		return "", false
	}
	port := u.Port()
	if port == "" {
		switch strings.ToLower(u.Scheme) {
		case "https":
			port = "443"
		case "http":
			port = "80"
		}
	}
	if port == "" || port == "0" {
		return "", false
	}
	return net.JoinHostPort(u.Hostname(), port), true
}

// campusAddresses is what the address half found: the answer, and which of this machine's
// addresses gave it.
type campusAddresses struct {
	// InRange is the half's answer: this machine is on a network the ranges name - the
	// network it reaches the portal over, or, when that route could not be asked, a
	// network it has an address on.
	InRange bool
	// Routed is whether the address the route to the portal picks could be found, and was
	// an address that says where the portal is reached from (see unsettledSourceKind).
	// False means the answer is the enumeration's, which is what it was before the route
	// was asked: not finding the route, and finding one that answers with a local or
	// unspecified address, are facts about this question and not about where the machine
	// is, and neither must turn into "away".
	Routed bool
	// SourceInRange is whether that address is the one inside: the answer is then held by
	// the network the portal is reached over, and not by some other network this machine
	// is also on.
	SourceInRange bool
	// Matched is the range that answered yes, and nil when none did. The range and not
	// the address: which of this machine's addresses is inside it is a fact about where
	// the reader is, and the criterion is answered either way.
	Matched *net.IPNet
}

// addressInCampusRanges answers the address half of the criterion and names the range
// that said so. The subject is the route to the portal, not the machine: a second card, a
// tethered phone or a VPN puts one machine on several networks, and only the network the
// portal is reached over decides (outboundAddress is local and sends no packet). No route
// to ask, a URL naming no host and port, or a source the kernel has not settled on (see
// unsettledSourceKind) fall back to every address, as before, and answer conservatively -
// the second a change of network settles must not read as away. Debug only, and an
// address list that cannot be read is answered "inside".
func addressInCampusRanges(cfg *config.Config, ranges []*net.IPNet) campusAddresses {
	addrs, err := interfaceAddrs()
	if err != nil {
		logging.Log.Warn("could not read this machine's addresses (%v), so the campus network is judged on the portal alone: campusCIDRs are not applied this round", err)
		return campusAddresses{InRange: true}
	}
	var source net.IP
	if hostPort, ok := portalRouteAddress(cfg); ok {
		found, routeErr := outboundAddress(hostPort)
		switch {
		case routeErr != nil:
			logging.Log.Debug("campus gate: the address this machine reaches the portal over could not be found (%v), so the campus ranges are compared against every address of this machine, as they were before the route was asked", routeErr)
		case unsettledSourceKind(found) != "":
			// The grace: an address the kernel has not settled on is a question that was not
			// answered, not an answer of "away". The kind and not the address, because which
			// of this machine's addresses it is is a fact about where the reader is.
			logging.Log.Debug("campus gate: the address the route to the portal picks is %s, which is an address the kernel has not settled on (a card that is up and has not been given one yet, a socket with no interface behind it) and not an answer about where the portal is reached from, so the question is treated as one that could not be asked: the campus ranges are compared against every address of this machine, as they are when the route cannot be found",
				unsettledSourceKind(found))
		default:
			source = found
		}
	} else {
		logging.Log.Debug("campus gate: portalBaseUrl=%q names no host and port a route to the portal could be found for, so the campus ranges are compared against every address of this machine", cfg.PortalBaseURL)
	}
	found := addressesInRanges(addrs, ranges, source)
	switch {
	case found.SourceInRange:
		logging.Log.Debug("campus gate: an address of this machine is inside %s, and it is the one the route to the portal picks: the way this machine goes to the portal is across the campus network", found.Matched)
	case found.Routed:
		// The narrowing: another address of this machine may be inside a range, and it
		// does not make the answer yes.
		logging.Log.Debug("campus gate: the address the route to the portal picks is in none of the campus ranges (%s), so this machine is not on the campus network, whatever other networks it has an address on",
			strings.Join(config.CompactCIDRs(cfg.CampusCIDRs), " "))
	case found.InRange:
		logging.Log.Debug("campus gate: the route to the portal cannot be asked, and an address of this machine is inside %s, so this machine counts as being on the campus network, as it did before the route was asked", found.Matched)
	}
	return found
}

// unsettledSourceKind names what the route to the portal picked when it is an address
// that says nothing about where the portal is reached from, and is "" when the address is
// a real one this machine is reachable at. The three kinds are the grace the narrowed
// criterion needs, because all three are what the question answers with *before* the
// routing is settled rather than after it:
//
//   - link-local, 169.254.0.0/16 and fe80::/10, which is a card that is up and has not
//     been given an address yet: the second a change of the network begins with;
//   - unspecified, 0.0.0.0 and ::, which is a socket the kernel has not bound to an
//     interface at all: a route that does not exist rather than one that leaves from here;
//   - loopback, 127.0.0.0/8 and ::1, which is the portal being this machine: the question
//     has no answer about the campus network either way.
//
// It answers with the kind and not with the address on purpose: which of this machine's
// addresses it is is a fact about where the reader is, and the gate's lines have never
// named one (see TestTheCampusGateLogNamesNoLocalAddress). A nil address is not one of
// the kinds and is not this function's business: the seam never answers with one, and
// addressesInRanges answers nil with the enumeration anyway.
func unsettledSourceKind(ip net.IP) string {
	switch {
	case ip.IsUnspecified():
		return "unspecified"
	case ip.IsLinkLocalUnicast():
		return "link-local"
	case ip.IsLoopback():
		return "loopback"
	}
	return ""
}

// addressesInRanges is the decision on its own: the answer, and which of this machine's
// addresses gave it. source is the address the route to the portal picks, and nil when it
// could not be found or was one the kernel has not settled on (see unsettledSourceKind) -
// the case in which the enumeration answers, because a question that could not be asked
// is not an answer and must not become "away".
func addressesInRanges(addrs []net.Addr, ranges []*net.IPNet, source net.IP) campusAddresses {
	if source == nil {
		if matched := firstAddressInRanges(addrs, ranges); matched != nil {
			return campusAddresses{InRange: true, Matched: matched}
		}
		return campusAddresses{}
	}
	// The route is the criterion: an address of this machine inside a range answers it
	// only when that is the address the portal is reached from, so the enumeration is not
	// consulted here.
	if matched := rangeOf(ranges, source); matched != nil {
		return campusAddresses{InRange: true, Routed: true, SourceInRange: true, Matched: matched}
	}
	return campusAddresses{Routed: true}
}

// rangeOf reports which of the ranges holds ip, and nil when none does.
func rangeOf(ranges []*net.IPNet, ip net.IP) *net.IPNet {
	for _, network := range ranges {
		if network != nil && network.Contains(ip) {
			return network
		}
	}
	return nil
}

// firstAddressInRanges reports the first of the ranges that holds an address of this
// machine, and nil when none does. It is the answer the half gave before the route was
// asked, kept for the rounds that cannot ask it.
func firstAddressInRanges(addrs []net.Addr, ranges []*net.IPNet) *net.IPNet {
	for _, addr := range addrs {
		var ip net.IP
		switch value := addr.(type) {
		case *net.IPNet:
			ip = value.IP
		case *net.IPAddr:
			ip = value.IP
		}
		if ip == nil || ip.IsUnspecified() {
			continue
		}
		if matched := rangeOf(ranges, ip); matched != nil {
			return matched
		}
	}
	return nil
}

// offCampusWaitBound is the wait the rounds away from the campus network grow to.
// A configuration built in memory without the field is taken at the ordinary
// interval rather than at zero, which would be a loop that never waits.
func offCampusWaitBound(cfg *config.Config) time.Duration {
	if bound := time.Duration(cfg.OffCampusCheckSeconds) * time.Second; bound > 0 {
		return bound
	}
	return time.Duration(cfg.CheckIntervalSeconds) * time.Second
}

// nextOffCampusWait is how long the loop waits before the next cheap look at a
// machine that is away: the interval doubled once for every round in a row, kept
// under the bound the configuration sets and never below the interval, and spread
// downwards at random.
//
// Downwards, and not upwards as the failure backoff is: offCampusCheckSeconds is the
// longest wait there is, and a wait that reached it and then added a quarter of it
// was 25% longer than the number the reader set - which is a promise about how often
// this program asks the portal, and about how old the reading it shows can be.
// Taking the spread out of the wait instead keeps the bound the bound, and keeps the
// dispersion a lecture hall full of laptops needs: once the growth has reached it the
// value is drawn from [bound*(1-fraction), bound], and never below the interval.
// rnd is a value in [0,1).
func nextOffCampusWait(base, bound time.Duration, streak int, rnd float64) time.Duration {
	return max(spreadDown(growWait(base, bound, streak), rnd), base)
}

// spreadDown removes up to backoffJitterFraction of wait from it. rnd is a value in
// [0,1). The direction is the sign of the spread addJitter is handed: the product is
// negated before the draw scales it, and the truncation is the same one, so this
// removes exactly what the upward form adds.
func spreadDown(wait time.Duration, rnd float64) time.Duration {
	return addJitter(wait, -float64(wait)*backoffJitterFraction, rnd)
}

// noteOffCampus is the away round's own record: how many rounds in a row found the
// machine away, and how long until the next cheap look. A round that asked the
// portal has already cleared the run, in tickOf.
func (s *Service) noteOffCampus(id uint64, base, bound time.Duration, rnd float64) (streak int, wait time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.liveLocked(id) {
		// The wait before the next check is the live loop's to set.
		return 0, 0
	}
	s.offCampusStreak++
	// The round asked the portal nothing, so it schedules no failure wait of its own -
	// and it does not clear the run of failures either. Clearing it looked tidy and was
	// wrong: an address that moves in and out of the campus ranges (a second network
	// card, a dock, a VPN route) kept a portal that really was failing at the shortest
	// wait there is, because every away round in between reset the count.
	s.backoffWait = 0
	s.offCampusWait = nextOffCampusWait(base, bound, s.offCampusStreak, rnd)
	return s.offCampusStreak, s.offCampusWait
}
