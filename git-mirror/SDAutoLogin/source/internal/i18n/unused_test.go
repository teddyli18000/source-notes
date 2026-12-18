// Package i18n_test holds the checks that tie the string table to the rest of
// the program. They are an external test package because the check loop depends
// on i18n, so reaching for it from inside the package would be an import cycle.
package i18n_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sdautologin/internal/i18n"
)

// constructedPrefix are the families the program builds at the point of use and
// so never names: "state." with the state code, "retcode." with the number the
// portal answered, and "lang." with the language setting. A key in one of them
// has no literal anywhere by design, and asking for one would be asking the
// wrong question.
var constructedPrefix = []string{"state.", "retcode.", "lang."}

// TestEveryKeyIsReachedByTheProgram asks, for every key the table holds, that
// something outside the table names it: a menu line, a page element, a label.
// A key nothing names is wording no reader can reach - dead text that looks
// translated and is not shown anywhere - and the four that had accumulated by
// the fourth pass were found by hand.
//
// The scan reads the program's own sources and the settings page. Test files are
// left out: a key named only by a test's list of keys is still dead.
func TestEveryKeyIsReachedByTheProgram(t *testing.T) {
	root := moduleRoot(t)
	corpus, files := programText(t, root)
	if files < 20 {
		t.Fatalf("the scan read %d files, which is too few to have read the program", files)
	}

	checked := 0
	for key := range i18n.ALL(i18n.LangEN) {
		if hasOneOfThePrefixes(key, constructedPrefix) {
			continue
		}
		checked++
		if !strings.Contains(corpus, `"`+key+`"`) && !strings.Contains(corpus, `'`+key+`'`) {
			t.Errorf("%q is in the wording table and nothing in the program names it: drop the entry, or name it where it is shown", key)
		}
	}
	if checked == 0 {
		t.Fatal("not one key was checked, so the scan compared nothing")
	}
}

// hasOneOfThePrefixes reports whether key belongs to a family built at the point
// of use.
func hasOneOfThePrefixes(key string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return false
}

// moduleRoot finds the directory holding go.mod, walking up from the package
// directory a test runs in.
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

// programText is the text of every source file the program is built from, and
// how many files that was: the Go files of internal/ and cmd/ that are not tests
// and not the wording table itself, plus the settings page's own files.
func programText(t *testing.T, root string) (string, int) {
	t.Helper()

	var b strings.Builder
	files := 0
	add := func(path string) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("reading %s: %v", path, err)
		}
		b.Write(data)
		b.WriteByte('\n')
		files++
	}

	for _, tree := range []string{filepath.Join(root, "internal"), filepath.Join(root, "cmd")} {
		err := filepath.WalkDir(tree, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			if strings.HasPrefix(path, filepath.Join(root, "internal", "i18n")+string(os.PathSeparator)) {
				return nil
			}
			add(path)
			return nil
		})
		if err != nil {
			t.Fatalf("walking %s: %v", tree, err)
		}
	}

	assets := filepath.Join(root, "internal", "webui", "assets")
	entries, err := os.ReadDir(assets)
	if err != nil {
		t.Fatalf("reading %s: %v", assets, err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		add(filepath.Join(assets, entry.Name()))
	}
	return b.String(), files
}
