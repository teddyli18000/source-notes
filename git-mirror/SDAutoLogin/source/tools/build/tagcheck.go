// Whether a tag is one a release may be cut from, and how the release job asks.
//
// A tag is signed with the repository key, and every installed copy accepts what
// that key signed. The job that holds the key decides which refs sign, and the
// decision it needs is not "is this commit on the default branch" but "is this
// commit the default branch": a commit that main has moved past is still on
// main, and a tag on one would rebuild the sources from before whatever came
// after it - before a fix, say - and sign them under a version the tagger chose.
// The version is read from the tag, so the tagger chooses that too, and an
// installed copy has nothing to compare it against: it is moved to a version it
// has never seen, made of code from before the fix it is running.
//
// The rule is here rather than in the workflow so that a test can hold it with
// two commit ids and no repository, and so that the wording of the refusal is
// written once.

package main

import (
	"fmt"
	"os"
	"regexp"
	"strings"
)

const (
	// tagCommitEnv is the commit the tag names, and mainCommitEnv the commit the
	// default branch is at. The release job reads both from its own checkout,
	// which is where the token is, and hands them over here: nothing in this task
	// reaches the network, so it cannot be made to compare two commits neither of
	// which is the tag's.
	tagCommitEnv  = "TAG_COMMIT"
	mainCommitEnv = "MAIN_COMMIT"
)

// reCommitID is a commit id: forty hexadecimal characters for the object format
// repositories have used so far, and sixty four for the one they are moving to.
var reCommitID = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// tagNamesMainTip is the rule: the commit a tag names has to be the commit the
// default branch is at.
//
// "On main" would not do, and the difference is the whole point of this: every
// commit in the history is on main, so a tag on any of them would pass. The two
// ids are compared as written - not by asking git whether one is an ancestor of
// the other, which is the question that let an older tree through - so a branch
// that has moved on, in either direction, is refused with both ids named. Which
// of them is older is not something this can say without a history to walk, and
// it does not need to: neither ordering is a release.
func tagNamesMainTip(tagCommit, mainCommit string) error {
	tagCommit = strings.ToLower(strings.TrimSpace(tagCommit))
	mainCommit = strings.ToLower(strings.TrimSpace(mainCommit))
	switch {
	case tagCommit == "":
		return fmt.Errorf("%s is empty, so the commit the tag names was not read", tagCommitEnv)
	case mainCommit == "":
		return fmt.Errorf("%s is empty, so the commit the default branch is at was not read", mainCommitEnv)
	}
	if !reCommitID.MatchString(tagCommit) {
		return fmt.Errorf("%s holds %q, which is not a commit id", tagCommitEnv, tagCommit)
	}
	if !reCommitID.MatchString(mainCommit) {
		return fmt.Errorf("%s holds %q, which is not a commit id", mainCommitEnv, mainCommit)
	}
	if tagCommit != mainCommit {
		return fmt.Errorf("the tag names %s and main is at %s, so this is not a release of what main holds: "+
			"a release is cut from the tip of main. A tag on a commit main has moved past would build the "+
			"sources of that commit, sign them with the key every installed copy trusts, and give them the "+
			"version this tag spells - which is how code from before a fix reaches a machine that has it",
			tagCommit, mainCommit)
	}
	return nil
}

// taskTagGate is the rule with the two ids taken from the environment, which is
// how the release job passes them: it has the checkout and the token, and this
// has the rule.
//
// A run started by hand is not a tag and is not this job's business: the job
// that signs on a manual run does not publish, and this task is only reached
// from the step guarded on a tag.
func taskTagGate(_ string) error {
	if err := tagNamesMainTip(os.Getenv(tagCommitEnv), os.Getenv(mainCommitEnv)); err != nil {
		return err
	}
	fmt.Printf("  ok  the tag names %s, which is where main is\n", strings.ToLower(strings.TrimSpace(os.Getenv(tagCommitEnv))))
	return nil
}
