package i18n

import (
	"strings"
	"testing"
)

// TestEveryKeyTheTableHoldsIsWrittenInBothLanguages is the whole of what "the
// interface is bilingual" means, asked of every entry rather than of the keys a
// test happens to name. A wording that is only English is not a fallback: the
// page and the tray print it in a Chinese interface, and nothing else notices.
//
// The check reads the entries themselves (Both/MissingBoth) rather than ALL,
// which answers a missing Chinese line with the English one.
func TestEveryKeyTheTableHoldsIsWrittenInBothLanguages(t *testing.T) {
	if missing := MissingBoth(); len(missing) > 0 {
		for _, key := range missing {
			zh, en, _ := Both(key)
			t.Errorf("%q is not written in both languages: zh=%q en=%q", key, zh, en)
		}
		t.Fatalf("%d key(s) are missing a wording in one of the two languages", len(missing))
	}
	if len(uiText) == 0 {
		t.Fatal("the wording table is empty, so this test compared nothing")
	}
}

// TestEveryKeyIsReadInTheLanguageThatWasSet holds L to the entry of the language
// that is set, for every key: the fallback for a missing wording is a safety
// net, not the answer. A Chinese branch that always takes the English wording
// leaves a Chinese interface reading English while every other check stays
// green, since the text it compares is the text it read.
func TestEveryKeyIsReadInTheLanguageThatWasSet(t *testing.T) {
	t.Cleanup(func() { SetLang(LangAuto) })

	for _, lang := range []Lang{LangZH, LangEN} {
		SetLang(lang)
		for key, entry := range uiText {
			want := entry.en
			if lang == LangZH {
				want = entry.zh
			}
			if want == "" {
				// The first test says this cannot happen; naming it here keeps the
				// failure of this one about the language rather than about the entry.
				continue
			}
			if got := L(key); got != want {
				t.Errorf("%s: L(%q) = %q, want the wording of %s: %q", lang, key, got, lang, want)
			}
		}
	}
}

// TestAKeyTheTableDoesNotHoldComesBackAsItself is the other side of the reading:
// a misspelled key reaches the reader as the key, which is what makes a typo
// visible instead of blank.
func TestAKeyTheTableDoesNotHoldComesBackAsItself(t *testing.T) {
	t.Cleanup(func() { SetLang(LangAuto) })

	const key = "err.noSuchKeyInTheTable"
	SetLang(LangEN)
	if got := L(key); got != key {
		t.Errorf("L(%q) = %q, want the key back", key, got)
	}
	if _, _, ok := Both(key); ok {
		t.Errorf("Both(%q) found an entry the table does not hold", key)
	}
}

// TestALfSubstitutionIsTheActiveLanguage holds Lf to the same entry L returns:
// the arguments are filled into the wording of the language that is set, not
// into a pattern of its own.
func TestALfSubstitutionIsTheActiveLanguage(t *testing.T) {
	t.Cleanup(func() { SetLang(LangAuto) })

	const key = "tray.status"
	for _, lang := range []Lang{LangZH, LangEN} {
		SetLang(lang)
		zh, en, ok := Both(key)
		if !ok {
			t.Fatalf("the table holds no %q", key)
		}
		want := strings.ReplaceAll(en, "{0}", "X")
		if lang == LangZH {
			want = strings.ReplaceAll(zh, "{0}", "X")
		}
		if got := Lf(key, "X"); got != want {
			t.Errorf("%s: Lf(%q) = %q, want %q", lang, key, got, want)
		}
	}
}
