package platform

import "errors"

// errEntryAbsent is what reading the autostart entry reports when the place it
// would be in holds none: no Run value, no desktop entry file. It is a failure
// rather than an empty entry because whether one is missing is a fact, and a
// caller acts on it - there is nothing to rewrite, and nothing to report.
var errEntryAbsent = errors.New("there is no autostart entry")

// errNotCommandLine is what a value of another type reads back as: the entry is
// there, and what is in it is not the command line this program writes.
var errNotCommandLine = errors.New("the value is not a command line this program writes")

// autostartStateOf classifies what reading the autostart entry returned, in the
// three answers a caller has to be able to tell apart: an entry is there, there
// is none, and it could not be found out. The third one is why the answer is not a
// bool. Reading fails for reasons that are not absence - a policy, a profile being
// rebuilt, a directory where a file belongs - and a single bool reports all of
// them as "autostart is off", which draws the tray switch unchecked over an entry
// that may well be there and invites a caller to write over what it never read.
//
// Both platforms read their entry in their own way and hand the failure over in
// one of these three shapes: nil for an entry that read back, errNotCommandLine
// for one that is there holding something else, errEntryAbsent for none at all,
// and anything else for a read that failed.
func autostartStateOf(err error) (enabled, known bool) {
	switch {
	case err == nil, errors.Is(err, errNotCommandLine):
		return true, true
	case errors.Is(err, errEntryAbsent):
		return false, true
	default:
		return false, false
	}
}
