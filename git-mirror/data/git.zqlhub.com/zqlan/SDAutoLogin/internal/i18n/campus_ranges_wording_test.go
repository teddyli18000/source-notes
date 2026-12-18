// Package i18n_test holds the checks that tie the string table to the rest of the
// program. They are an external test package because the check loop depends on
// i18n, so reaching for it from inside the package would be an import cycle.
package i18n_test

import "testing"

// campusRangesWording is the hint of the one field the second half of the campus test
// is set in. It has to say what an empty list makes the criterion, and - the half that
// was missing - when filling it in is what tightens it: a reader whose portal answers
// from off campus as well had nothing telling them this field was the thing to set, so
// the gate looked like one that was in effect and the long wait never started where
// they expected it to.
//
// The three needs are separate on purpose: a hint that said "with none the portal
// decides, and ranges tighten it" would satisfy one broad need while still leaving the
// reader to work out whether their machine is one of those. The situation is named,
// since it is the reader's to recognise.
var campusRangesWording = []wordingLine{
	{
		// The one line under the box: the shape of the list, and what an empty one makes
		// the criterion. Which situation the field is worth filling in for is the reason,
		// folded under it.
		key: "field.campusCIDRs.hint",
		needs: []capNeed{
			{
				what: "what an empty list does",
				zh:   []string{"留空"},
				en:   []string{"With none", "with none", "left empty", "leave them out"},
			},
			{
				what: "the portal it then decides on",
				zh:   []string{"门户"},
				en:   []string{"portal"},
			},
		},
	},
	{
		key: "field.campusCIDRs.why",
		needs: []capNeed{
			{
				what: "the situation in which a range is worth naming",
				zh:   []string{"网卡", "热点", "VPN"},
				en:   []string{"network card", "hotspot", "VPN"},
			},
		},
	},
}

// TestTheCampusRangeHintSaysWhenTheFieldIsWorthFillingIn is the wording's side of the
// reader's question. It is the same class of defect as a line claiming a check ran when
// it did not: the field was documented for what it does when empty and not for the case
// it exists for.
func TestTheCampusRangeHintSaysWhenTheFieldIsWorthFillingIn(t *testing.T) {
	checkWordingLines(t, campusRangesWording)
}
