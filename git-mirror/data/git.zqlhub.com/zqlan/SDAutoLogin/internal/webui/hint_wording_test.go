package webui_test

// A hint is the one line under a control; the reason a rule exists is folded under it.
// The page is one column of 920px now, and a field in it is half of that - about 430px
// at the body step - so a paragraph under a number box is still read as the page talking
// rather than as something about the field. The length below is the one line both
// languages fit in that field.
//
// The fold is the control the status card already uses for the program's own sentence,
// so a reader meets one fold and not two.

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"sdautologin/internal/i18n"
)

// foldedFields are the fields whose reason is longer than the line under the box takes:
// the hint is <field>.hint and the reason is <field>.why, folded under it in the page.
var foldedFields = []string{
	"field.rememberPassword",
	"field.passwordFile",
	"field.switchService",
	"field.checkUpdates",
	"field.offCampusInterval",
	"field.preferredMoveLimit",
	"field.campusCIDRs",
}

// hintRoom is what one line of a field holds at the body step of the page: a field is
// half of the 920px column, about 430px at 12px, which is between sixty and seventy Latin
// characters, and a Chinese character is twice as wide, so the cap is set where both
// languages still fit one line.
const hintRoom = 64

// assetOf reads one file of the settings page. The page is compiled into the executable
// by internal/webui, which this package cannot import without a cycle, so it is read from
// the tree the test runs in - the way unused_test.go reads it.
func assetOf(t *testing.T, name string) string {
	t.Helper()

	path := filepath.Join(moduleRoot(t), "internal", "webui", "assets", name)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	return string(data)
}

// TestEveryHintIsOneLineAndItsReasonIsFolded holds the two halves of that wording to each
// other: the line a reader needs before typing, and the reason they open when they want
// it. A hint that grew back into a paragraph would pass any check on the key's name, so
// the length is what is asked here, in both languages - a line that is one line in English
// and four in Chinese is the same defect in one language only.
func TestEveryHintIsOneLineAndItsReasonIsFolded(t *testing.T) {
	page := assetOf(t, "index.html")

	checked := 0
	for _, field := range foldedFields {
		hintKey, whyKey := field+".hint", field+".why"
		for _, lang := range []i18n.Lang{i18n.LangZH, i18n.LangEN} {
			zh, en, ok := i18n.Both(hintKey)
			if !ok {
				t.Errorf("the string table has no %q", hintKey)
				break
			}
			line := en
			if lang == i18n.LangZH {
				line = zh
			}
			if strings.TrimSpace(line) == "" {
				t.Errorf("%s has no wording for %q", lang, hintKey)
				continue
			}
			checked++
			if n := utf8.RuneCountInString(line); n > hintRoom {
				t.Errorf("%s: the hint of %q is %d characters, more than the one line it is given: %q",
					lang, field, n, line)
			}
			if strings.Contains(line, "\n") {
				t.Errorf("%s: the hint of %q holds a line break: %q", lang, field, line)
			}

			// The reason, folded under the hint: it has to be there, in the same two
			// languages, and it has to be the longer of the two - a "why" no longer than
			// the line above it is that line said twice.
			whyZH, whyEN, hasWhy := i18n.Both(whyKey)
			if !hasWhy {
				t.Errorf("the string table has no %q, so the hint has no reason to fold", whyKey)
				continue
			}
			why := whyEN
			if lang == i18n.LangZH {
				why = whyZH
			}
			if strings.TrimSpace(why) == "" {
				t.Errorf("%s has no wording for %q", lang, whyKey)
				continue
			}
			if utf8.RuneCountInString(why) <= utf8.RuneCountInString(line) {
				t.Errorf("%s: %q is no longer than the hint it is folded under, so the fold carries nothing",
					lang, whyKey)
			}
		}
		for _, key := range []string{hintKey, whyKey} {
			if !strings.Contains(page, "data-i18n=\""+key+"\"") {
				t.Errorf("index.html does not name %q, so the wording has nowhere to be shown", key)
			}
		}
	}
	if checked == 0 {
		t.Fatal("not one hint was compared, so this test checked nothing")
	}

	// One fold per field, and the fold's own label is wording of the table rather than a
	// literal in the page.
	if n := strings.Count(page, "class=\"why\""); n != len(foldedFields) {
		t.Errorf("index.html draws %d folds for the %d fields with a reason to fold", n, len(foldedFields))
	}
	if zh, en, ok := i18n.Both("field.why"); !ok || strings.TrimSpace(zh) == "" || strings.TrimSpace(en) == "" {
		t.Errorf("the fold's own label is not written in both languages: zh=%q en=%q", zh, en)
	}
	if !strings.Contains(page, "<summary data-i18n=\"field.why\">") {
		t.Error("index.html draws no summary for the fold, so a reader cannot open the reason")
	}

	// Each fold is in the same field as a one-line hint, under it: the line is what a
	// reader needs before typing, and the fold is the reason they open when they want
	// it. A fold in a field of its own is a paragraph under a control, which is the
	// shape the grouping replaced.
	folds := allIndexes(page, "class=\"why\"")
	if len(folds) != len(foldedFields) {
		t.Fatalf("index.html draws %d folds for the %d fields with a reason to fold",
			len(folds), len(foldedFields))
	}
	for _, at := range folds {
		field := strings.LastIndex(page[:at], "<div class=\"field")
		if field < 0 {
			t.Errorf("the fold at %d is not in a field, so it is a paragraph of the card's own", at)
			continue
		}
		if !strings.Contains(page[field:at], "<p class=\"hint\"") {
			t.Errorf("the field at %d folds a reason with no one line of hint above it", field)
		}
	}
}

// TestTheEmptyListIsOneLineHigh is the box a first run shows before any account is added.
// It used to be padded to the height of a card's paragraph, which made an empty list look
// like a panel waiting to be filled: the review measured about 200px and asked for 64-80.
func TestTheEmptyListIsOneLineHigh(t *testing.T) {
	css := assetOf(t, "app.css")

	rule := regexp.MustCompile("(?s)\\.empty \\{[^}]*\\}").FindString(css)
	if rule == "" {
		t.Fatal("app.css has no .empty rule, so this test reads nothing")
	}
	flat := strings.Join(strings.Fields(rule), " ")
	if !strings.Contains(flat, "min-height: 64px") {
		t.Errorf("the empty list keeps no floor of its own: %s", flat)
	}
	if !strings.Contains(flat, "padding: var(--sp-2) var(--sp-3)") {
		t.Errorf("the empty list is padded like a paragraph again: %s", flat)
	}
	for _, tall := range []string{"var(--sp-4)", "var(--sp-5)", "var(--sp-6)"} {
		if strings.Contains(flat, tall) {
			t.Errorf("the empty list is padded with %s: %s", tall, flat)
		}
	}
}

// moduleRoot walks up to the directory holding go.mod, so these tests read the
// page the way the build does wherever the test binary happens to run from.
func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("no go.mod above %s", dir)
		}
		dir = parent
	}
}
