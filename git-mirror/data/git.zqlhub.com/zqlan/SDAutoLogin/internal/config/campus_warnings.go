package config

import (
	"fmt"
	"net"
	"net/url"
	"strings"

	"sdautologin/internal/logging"
)

// localAddresses is net.InterfaceAddrs, a variable so a test can say what this
// machine's addresses are without this machine.
var localAddresses = net.InterfaceAddrs

// lookupHost is net.LookupHost, a variable so that a test can say what a name resolves
// to, or that it does not resolve at all, without a name server. It is only asked when
// the portal is written as a name and campus ranges are configured, so a configuration
// that names neither - the shipped default - never reaches it.
var lookupHost = net.LookupHost

// warnf is where a warning about this configuration goes. It is a variable so a test
// can read what a save or a load says without a terminal; in the program it is the log,
// which every package may write to and which outlives the run.
var warnf = logging.Log.Warn

// CampusRangeNotice is the one line a run with no campus ranges is worth: the second
// half of the campus test is not being asked at all, so the portal answering is the
// whole criterion. It exists because an empty list is the shipped default and looks
// like a gate that is in effect: the long wait and the off-campus state do happen,
// but only when the portal does not answer, and a reader who expected the ranges to
// be part of that judgement finds out by measuring. See campusGateOf in
// internal/service, which is where the criterion is applied.
//
// It returns "" when at least one usable range is named. The line is news and not a
// warning: nothing is wrong with this configuration, and the file it came from is
// not one the program may change.
func (c *Config) CampusRangeNotice() string {
	if len(CompactCIDRs(c.CampusCIDRs)) > 0 {
		return ""
	}
	// One sentence, since a log line is one line: what the criterion is now, and the
	// one consequence a reader would otherwise have to measure.
	return "campusCIDRs is empty, so the portal answering is the whole campus test: " +
		"with no range named, nothing but the portal not answering can tell this machine " +
		"it is away, and the long wait and the off-campus state start when it does not answer"
}

// CampusRangeWarnings is what the campus ranges in this configuration would do to the
// campus test: one line per range that makes its second half unable to say this machine
// is away.
//
// The test has two halves, the portal answering and - when ranges are named - an address
// of this machine inside one. A range that matches every address, or that holds an
// address this machine keeps wherever it goes (the loopback one, a link-local one), turns
// the second half into a constant: the machine then reads as being on the campus network
// wherever it is, so the long wait and the off-campus state never happen and every round
// asks the portal - which is the behaviour this whole feature removed.
//
// A warning and not a refusal. A campus whose addresses really are inside a broad range
// exists, and refusing the configuration would leave that machine with no way to sign in;
// what it gets instead is a line that says what the range will do. The three places a
// reader meets it are the command line's --save, a save from the settings page, and a
// file read from disk (see Save and checkLoaded).
func (c *Config) CampusRangeWarnings() []string {
	if len(c.CampusCIDRs) == 0 {
		return nil
	}
	addrs := c.localIPs()
	var out []string
	// The ranges that could be read, kept for the one warning below that is about the
	// list as a whole and not about any single row. A range this build cannot read is
	// not one of them: Validate refuses it where it is written, and nothing can be said
	// about a list that does not yet parse.
	networks := make([]*net.IPNet, 0, len(c.CampusCIDRs))
	for i, raw := range c.CampusCIDRs {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		// A range this build cannot read is refused where it is written and reported when
		// the file is read; there is nothing to warn about in a value that is not used.
		_, network, err := net.ParseCIDR(trimmed)
		if err != nil {
			continue
		}
		networks = append(networks, network)
		if ones, _ := network.Mask.Size(); ones == 0 {
			out = append(out, fmt.Sprintf(
				"campusCIDRs[%d]=%s matches every address: the campus test can never say this machine is away, so the long wait and the off-campus state will not happen and every round asks the portal",
				i, trimmed))
			continue
		}
		address, kind := matchedLocalAddress(network, addrs)
		switch kind {
		case localLoopback:
			out = append(out, fmt.Sprintf(
				"campusCIDRs[%d]=%s holds the loopback address %s, which this machine has on every network: the campus test will read this machine as being on the campus network wherever it is, so the long wait and the off-campus state will not happen",
				i, trimmed, address))
		case localLink:
			out = append(out, fmt.Sprintf(
				"campusCIDRs[%d]=%s holds the link-local address %s, which this machine has on any link that is up: the campus test will read this machine as being on the campus network wherever that link is, so the long wait and the off-campus state may not happen",
				i, trimmed, address))
		case localBroad:
			out = append(out, fmt.Sprintf(
				"campusCIDRs[%d]=%s holds an address of this machine (%s) and is broader than a campus network: the campus test will read this machine as being on the campus network wherever it carries that address, so the long wait and the off-campus state may not happen",
				i, trimmed, address))
		}
	}
	// The one warning about the list as a whole: the portal is the only campus address
	// this configuration names besides the ranges, and when it is in none of them the
	// two are describing different networks.
	if warning := c.portalOutsideRanges(networks); warning != "" {
		out = append(out, warning)
	}
	return out
}

// portalOutsideRanges is SE-4: the one warning about the ranges and the portal
// describing two different networks, or "" when the portal is inside one of them or
// when nothing can be said about where it is.
//
// The two halves of the campus test are the portal answering and an address of this
// machine inside one of the ranges. Those are meant to be two views of one network -
// the portal is on the campus network, and so is the machine when it is there - and a
// range list that does not hold the portal is the shape of a list that quietly does
// nothing: the address half is then decided by a network the portal is not on, so a
// round in which the portal answers is judged to be off the campus network, the wait
// grows to the off-campus bound, and the reader who configured the ranges by hand is
// left with no line saying why. It is the same defect as a range that matches every
// address or holds the loopback one - a configuration that looks like a gate and is
// not - and it is answered the same way: a line, never a refusal.
//
// The portal is taken from portalBaseUrl by what it is, not by what it looks like: an
// address is compared as one, and a name is resolved (once per read or save, and only
// when ranges are configured) and every address it answers with is compared. A name
// that does not resolve says nothing about where the portal is, and a warning built on
// that would be about a network nobody named, so it is left to the debug line - the
// reader who is already looking at the log is the one who can act on it.
func (c *Config) portalOutsideRanges(networks []*net.IPNet) string {
	if len(networks) == 0 {
		// Every range in the list is one this build cannot read. Validate refuses those
		// where they are written and checkLoaded reports them, so there is no list here to
		// compare anything against.
		return ""
	}
	fact := c.portalOutsideFact(networks)
	if fact == "" {
		return ""
	}
	return fact + ": " + portalOutsideRangesConsequence
}

// portalOutsideRangesConsequence is what follows the fact, written once because it is
// the same sentence for one address and for several. It says what the reader loses
// rather than what would be nicer to configure, and it leaves room for the one
// deployment where two networks really are meant: a portal reached from off campus.
const portalOutsideRangesConsequence = "these are two different networks, so the address half of the campus test cannot be about the network this portal is reached over - a machine that reaches it is judged to be off the campus network and the wait grows to the off-campus bound - which is right only if this portal is meant to be reached from outside the campus network"

// portalOutsideFact is the observation the warning is built on - which address the
// portal is, and that none of the ranges holds it - or "" when the portal is inside one
// of them or cannot be placed at all.
func (c *Config) portalOutsideFact(networks []*net.IPNet) string {
	addresses, written := c.portalHostAddresses()
	if len(addresses) == 0 {
		return ""
	}
	for _, ip := range addresses {
		// One address inside a range is enough: the portal answered on it, so the half of
		// the test this warning is about can be true for the machine that reaches the
		// portal there, and nothing is silently broken.
		if anyNetworkContains(networks, ip) {
			return ""
		}
	}
	ranges := strings.Join(CompactCIDRs(c.CampusCIDRs), " ")
	if len(addresses) == 1 && written == addresses[0].String() {
		return fmt.Sprintf("portalBaseUrl=%s is %s, which is in none of the campus ranges (%s)",
			c.PortalBaseURL, addresses[0], ranges)
	}
	shown := make([]string, 0, len(addresses))
	for _, ip := range addresses {
		shown = append(shown, ip.String())
	}
	return fmt.Sprintf("portalBaseUrl=%s names %s (%s), none of which is in the campus ranges (%s)",
		c.PortalBaseURL, written, strings.Join(shown, ", "), ranges)
}

// portalHostAddresses is where the portal is: the addresses to compare, and the host
// they came from - the address itself, or the name the name server answered for.
//
// It answers nothing when the portal address cannot be read or a name does not resolve.
// A line that guessed would be about a network nobody configured, which is worse than
// the silence it replaces.
func (c *Config) portalHostAddresses() (addresses []net.IP, written string) {
	u, err := url.Parse(strings.TrimSpace(c.PortalBaseURL))
	if err != nil || u.Host == "" {
		return nil, ""
	}
	host := u.Hostname()
	if host == "" {
		return nil, ""
	}
	// An address is compared as one: a portal written as 10.9.1.3 has no name to resolve,
	// and asking the name server a question about a literal address is a question it
	// answers differently - a trailing dot, a rebinding search domain - than the network
	// stack that will connect to it.
	if ip := net.ParseIP(host); ip != nil {
		return []net.IP{ip}, ip.String()
	}
	found, err := lookupHost(host)
	if err != nil {
		logging.Log.Debug("the portal host %q could not be resolved, so whether it is inside the campus ranges is unknown and nothing is said about it: %v", host, err)
		return nil, ""
	}
	for _, raw := range found {
		ip := net.ParseIP(raw)
		if ip == nil {
			continue
		}
		addresses = append(addresses, ip)
	}
	if len(addresses) == 0 {
		return nil, ""
	}
	return addresses, host
}

// anyNetworkContains reports whether ip is inside one of networks.
func anyNetworkContains(networks []*net.IPNet, ip net.IP) bool {
	for _, network := range networks {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

// The kinds of local address a campus range can hold, strongest first.
const (
	localNone = iota
	localBroad
	localLink
	localLoopback
)

// matchedLocalAddress is the first address of this machine inside network, with how
// telling that address is: the loopback one is on every network, a link-local one on
// every link that is up, and any other address only says what this machine carries - which
// still makes the range unable to notice it leaving, but only for a range broad enough
// that a campus could plausibly be inside it.
func matchedLocalAddress(network *net.IPNet, addrs []net.IP) (string, int) {
	best, bestKind := "", localNone
	for _, ip := range addrs {
		if ip == nil || !network.Contains(ip) {
			continue
		}
		kind := localBroad
		switch {
		case ip.IsLoopback():
			kind = localLoopback
		case ip.IsLinkLocalUnicast():
			kind = localLink
		case !broadRange(network):
			// A range of campus size that holds this machine's address is what the
			// configuration is for: it says where the machine is, and it stops saying so
			// when the machine leaves. Nothing to warn about.
			continue
		}
		if kind > bestKind {
			best, bestKind = ip.String(), kind
		}
	}
	return best, bestKind
}

// broadRange reports whether network is wider than a campus network is likely to be:
// an IPv4 range of /8 or less, or an IPv6 one of /16 or less. The shipped parser accepts
// any width, and a whole private block named as the campus is the shape that makes the
// second half of the test a constant for a machine that carries an address in it.
func broadRange(network *net.IPNet) bool {
	ones, bits := network.Mask.Size()
	if bits == 32 {
		return ones <= 8
	}
	return ones <= 16
}

// localIPs is the addresses of this machine, or none when they cannot be read: a warning
// that needs them is left out rather than guessed at.
func (c *Config) localIPs() []net.IP {
	found, err := localAddresses()
	if err != nil {
		return nil
	}
	out := make([]net.IP, 0, len(found))
	for _, addr := range found {
		switch a := addr.(type) {
		case *net.IPNet:
			out = append(out, a.IP)
		case *net.IPAddr:
			out = append(out, a.IP)
		}
	}
	return out
}
