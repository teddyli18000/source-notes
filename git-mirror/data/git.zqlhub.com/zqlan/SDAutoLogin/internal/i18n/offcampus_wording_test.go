// Package i18n_test holds the checks that tie the string table to the rest of the
// program. They are an external test package because the check loop depends on
// i18n, so reaching for it from inside the package would be an import cycle.
package i18n_test

import (
	"strings"
	"testing"

	"sdautologin/internal/i18n"
	"sdautologin/internal/service"
)

// assertedOffCampus is what the state used to be called: the wording of a fact
// about where the machine is. It is kept here as the thing the line may not go
// back to saying on its own, not as a translation to match.
var assertedOffCampus = map[i18n.Lang]string{
	i18n.LangZH: "不在校园网",
	i18n.LangEN: "Off campus",
}

// measuredOffCampus is what the two states this line has to cover are told apart
// by: the portal, and the hedge that keeps the line from claiming where the
// machine is. With no campus ranges configured, "the portal did not answer" is
// also what a machine that is still on campus with a portal that is down looks
// like, so a line saying "off campus" is a claim this program cannot make.
var measuredOffCampus = map[i18n.Lang][]string{
	i18n.LangZH: {"门户", "可能"},
	i18n.LangEN: {"portal", "may"},
}

// TestTheOffCampusWordingSaysWhatWasMeasured holds that line to what the round
// actually knows. The state is entered on two different facts - this machine's
// address being outside the campus ranges, and the portal not answering - and only
// the first of them is about where the machine is, so the wording names the portal
// and leaves the location open. It is the same class of defect as a status line
// that claims a check ran when it did not.
func TestTheOffCampusWordingSaysWhatWasMeasured(t *testing.T) {
	key := "state." + service.StateOffCampus.Code()

	for _, lang := range []i18n.Lang{i18n.LangZH, i18n.LangEN} {
		line := i18n.ALL(lang)[key]
		if strings.TrimSpace(line) == "" {
			t.Fatalf("%s has no wording for %q", lang, key)
		}
		if line == assertedOffCampus[lang] {
			t.Errorf("%s: %q says where the machine is, which this state does not know", lang, line)
		}
		for _, want := range measuredOffCampus[lang] {
			if !strings.Contains(line, want) {
				t.Errorf("%s: %q does not say what was measured (%q is missing)", lang, line, want)
			}
		}
	}
}

// capNeed is one thing a line has to say, with the wordings that say it: one of
// them is enough, in the language the line is written in. A set rather than a
// single string, so a later rewording that says the same thing is not called a
// regression by this test.
type capNeed struct {
	what string
	zh   []string
	en   []string
}

// saysAny reports whether the line carries one of the wordings.
func saysAny(line string, options []string) bool {
	for _, option := range options {
		if strings.Contains(line, option) {
			return true
		}
	}
	return false
}

// wordingLine is one piece of interface text, what it has to say, and what it may
// not say. Both are checked in both languages, since a line that is only honest in
// one of them is a line that lies to half the readers.
type wordingLine struct {
	key    string
	needs  []capNeed
	forbid []string
}

// checkWordingLines holds every line to its needs and its refusals, and reports
// whether it compared anything at all.
func checkWordingLines(t *testing.T, lines []wordingLine) {
	t.Helper()

	checked := 0
	for _, line := range lines {
		for _, lang := range []i18n.Lang{i18n.LangZH, i18n.LangEN} {
			text := i18n.ALL(lang)[line.key]
			if strings.TrimSpace(text) == "" {
				t.Errorf("%s has no wording for %q", lang, line.key)
				continue
			}
			checked++
			for _, need := range line.needs {
				options := need.en
				if lang == i18n.LangZH {
					options = need.zh
				}
				if !saysAny(text, options) {
					t.Errorf("%s, %s: %q does not say %s (none of %q)", line.key, lang, text, need.what, options)
				}
			}
			for _, bad := range line.forbid {
				if strings.Contains(text, bad) {
					t.Errorf("%s, %s: %q says %q, and this line is not where the machine's location is stated", line.key, lang, text, bad)
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("no wording was compared, so this test checked nothing")
	}
}

// campusCapWording are the three pieces of wording about the off-campus interval:
// the field's title, its hint, and the refusal of a value that is too small. They
// came out of the configuration work still saying "off the campus network" as a
// fact, which is the same claim state.offCampus had to give up: with no campus
// ranges configured the pre-check judges this machine away on the portal not
// answering, and a portal that is down is a portal that is down, not a machine that
// moved.
//
// So the title has to say it is the pre-check's judgement (or name the portal it
// could not reach), the reason folded under the hint has to name both halves of that
// judgement and the cheap question a round then costs, and the refusal beside the
// field is not the place to say where the machine is at all.
var campusCapWording = []wordingLine{
	{
		key: "field.offCampusInterval",
		needs: []capNeed{{
			what: "that the wait follows the pre-check's judgement, or the portal it could not reach",
			zh:   []string{"判定", "判断", "门户"},
			en:   []string{"judged", "judges", "portal"},
		}},
	},
	{
		// The hint is the one line under the box, and it keeps the range: that is what
		// the refusal beside the box is about. The four claims below it are the reason,
		// folded under the hint for a reader who wants it.
		key: "field.offCampusInterval.hint",
		needs: []capNeed{{
			what: "the two ends of the range the refusal beside the box is about",
			zh:   []string{"86400"},
			en:   []string{"86400"},
		}},
	},
	{
		key: "field.offCampusInterval.why",
		needs: []capNeed{
			{what: "the portal", zh: []string{"门户"}, en: []string{"portal"}},
			{
				what: "that the portal is what did not answer",
				zh:   []string{"连不到", "不可达", "不应答", "没应答", "打不开"},
				en:   []string{"not answering", "unreachable", "cannot be reached", "does not answer", "no answer"},
			},
			{what: "the campus ranges half of the judgement", zh: []string{"网段"}, en: []string{"range"}},
			{what: "that a round signs nothing in", zh: []string{"不登录"}, en: []string{"no sign-in", "signs nothing in"}},
		},
	},
	{
		key: "err.offCampusTooSmall",
		needs: []capNeed{{
			what: "the size the value has to reach",
			zh:   []string{"5 秒"},
			en:   []string{"5 seconds"},
		}},
		// The refusal stands beside a field whose title and hint already say what the
		// wait is about; repeating the location here is the claim without the room to
		// qualify it.
		forbid: []string{"校园网", "campus"},
	},
}

// TestTheCampusCapWordingSaysWhatWasMeasured is the same judgement as the state
// line's, asked of the field that setting belongs to. The three lines are what a
// reader meets when they look at it, and the fact behind them is the pre-check's,
// not the machine's.
func TestTheCampusCapWordingSaysWhatWasMeasured(t *testing.T) {
	checkWordingLines(t, campusCapWording)
}

// refusedMoveWording are the two lines of the other new field. The count is of the
// portal's refusals and not of the attempts - a sign-in that times out is tried
// again and costs nothing of that budget - so a title saying "attempts" while the
// hint counts refusals leaves the two lines describing two different things, and a
// hint that did not say what happens once the count is spent would drop the last
// paragraph of the behaviour.
var refusedMoveWording = []wordingLine{
	{
		key: "field.preferredMoveLimit",
		needs: []capNeed{
			{what: "that a refusal is what is counted", zh: []string{"拒"}, en: []string{"refus"}},
			{what: "the value that means no limit", zh: []string{"0"}, en: []string{"0", "no limit"}},
		},
	},
	{
		// The hint carries what is counted and what is not, since that is what the box
		// asks for; what happens once the count is spent is the reason, folded under it.
		key: "field.preferredMoveLimit.hint",
		needs: []capNeed{
			{what: "the portal", zh: []string{"门户"}, en: []string{"portal"}},
			{what: "that its refusals are what count", zh: []string{"拒绝"}, en: []string{"refus"}},
			{what: "that a timeout is not one of them", zh: []string{"超时"}, en: []string{"timeout"}},
		},
	},
	{
		key: "field.preferredMoveLimit.why",
		needs: []capNeed{
			{what: "that the program stops on its own once the count is spent", zh: []string{"不再自动"}, en: []string{"stops trying"}},
		},
	},
}

// TestTheRefusedMoveCountSaysWhatIsCounted holds those two lines to the behaviour
// they describe, and to each other: one of them saying "attempts" where the count
// is refusals is what this catches.
func TestTheRefusedMoveCountSaysWhatIsCounted(t *testing.T) {
	checkWordingLines(t, refusedMoveWording)
}
