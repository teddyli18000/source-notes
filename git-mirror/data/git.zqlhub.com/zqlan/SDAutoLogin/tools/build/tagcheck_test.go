// The rule the release job asks before anything is signed, held with two commit
// ids and no repository.
//
// What it has to catch is the case the older rule let through: a tag on a commit
// the default branch has moved past. That commit is still "on main", so a check
// that asked whether it was an ancestor of main answered yes for every commit in
// the history, and the run went on to build that tree and sign it.

package main

import (
	"strings"
	"testing"
)

func TestATagOnTheTipOfMainIsAccepted(t *testing.T) {
	const commit = "23fb901352124129a86698ad14e945318ea149d5"
	if err := tagNamesMainTip(commit, commit); err != nil {
		t.Fatalf("a tag on the tip of main was refused: %v", err)
	}
	// The same two ids in another case, which is how a value copied out of a
	// terminal or a message arrives, are the same two commits.
	if err := tagNamesMainTip(strings.ToUpper(commit), commit); err != nil {
		t.Fatalf("a tag on the tip of main was refused for the case of its id: %v", err)
	}
}

// The case the rule exists for: the tag names a commit, and main is at another.
// Neither ordering is a release, so both are refused - and the refusal has to
// name both ids, since which of them to move is the decision that follows.
func TestATagOnACommitMainHasMovedPastIsRefused(t *testing.T) {
	const older = "75907deedb1587c0e8d08d0145ee3a63e80edbc6"
	const main = "23fb901352124129a86698ad14e945318ea149d5"
	for _, c := range []struct {
		name      string
		tag, main string
	}{
		{"the tag is behind main", older, main},
		{"the tag is ahead of main", main, older},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := tagNamesMainTip(c.tag, c.main)
			if err == nil {
				t.Fatalf("a tag naming %s was accepted while main is at %s", c.tag, c.main)
			}
			for _, want := range []string{c.tag, c.main, "tip of main"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the refusal reads %q, and it does not name %q", err, want)
				}
			}
		})
	}
}

// A run that reached this with nothing to compare is a job whose two values were
// not filled in, and a gate that treats an empty value as "nothing to check"
// passes everything. It is refused instead, with the variable named.
func TestAValueThatWasNotReadIsRefusedRatherThanPassed(t *testing.T) {
	const commit = "23fb901352124129a86698ad14e945318ea149d5"
	for _, c := range []struct {
		name            string
		tag, main       string
		namesTheMissing string
	}{
		{"no tag commit", "", commit, tagCommitEnv},
		{"no main commit", commit, "", mainCommitEnv},
		{"two empty values", "", "", tagCommitEnv},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := tagNamesMainTip(c.tag, c.main)
			if err == nil {
				t.Fatal("an empty commit id was accepted")
			}
			if !strings.Contains(err.Error(), c.namesTheMissing) {
				t.Errorf("the refusal reads %q, and it does not name %s", err, c.namesTheMissing)
			}
		})
	}
}

// A value that is not a commit id is refused rather than compared: "not equal"
// would refuse it too, but with a message about two commits where one of them is
// a branch name or a ref.
func TestAValueThatIsNotACommitIDIsRefused(t *testing.T) {
	for _, bad := range []string{"HEAD", "refs/heads/main", "23fb901", "23fb901352124129a86698ad14e945318ea149d5x"} {
		err := tagNamesMainTip(bad, "23fb901352124129a86698ad14e945318ea149d5")
		if err == nil {
			t.Errorf("%q was taken for a commit id", bad)
			continue
		}
		if !strings.Contains(err.Error(), "not a commit id") {
			t.Errorf("%q was refused as %q, which does not say what is wrong with it", bad, err)
		}
	}
}
