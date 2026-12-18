// What the signed list says, held against what is in the directory it was
// written in.
//
// The signature covers the list and nothing else, so a signature that checks out
// says only "this list is the one the project wrote". What a release carries is
// whatever the publish step uploads, and that was a glob over the directory: a
// file no line of the list named - an earlier build's package for an
// architecture that is no longer built, a stray, a note - was attached and could
// not be checked by anyone who downloaded it.
//
// So the list is read here and used as the definition of the release, in both
// directions: every file in the directory is named by it, and every name in it is
// a file with the digest it carries. The second direction is the one that makes
// the first mean something: without it, a package replaced after the list was
// signed would still be "named", and the digest a reader checks would be one no
// gate had ever compared with the bytes.

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"sdautologin/internal/update"
)

// verifySignedList reads SHA256SUMS out of the directory and holds the directory
// against it.
//
// The two files that are not packages are the pair itself: the list cannot name
// itself, and a list that named its signature would change the moment it was
// signed, so both are left out on both sides. Every other file has to be named,
// and the refusal names it, since which file to remove or to pack is the thing
// that has to be decided.
func verifySignedList(dir string) error {
	sumsPath := filepath.Join(dir, checksumsFile)
	data, err := os.ReadFile(sumsPath)
	if err != nil {
		return fmt.Errorf("%s: %w (the sign task writes it, and nothing is published without it)",
			filepath.Base(sumsPath), err)
	}
	list, err := update.ParseChecksums(data)
	if err != nil {
		return fmt.Errorf("%s: %w", checksumsFile, err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	unlisted := make([]string, 0, 1)
	for _, e := range entries {
		// A directory is not an attachment: the publish step walks the files, and
		// the one directory here, manifests, is written from the archives rather
		// than shipped beside them.
		if e.IsDir() || e.Name() == checksumsFile || strings.HasSuffix(e.Name(), update.SignatureSuffix) {
			continue
		}
		if _, ok := list.Sum(e.Name()); !ok {
			unlisted = append(unlisted, e.Name())
		}
	}
	if len(unlisted) > 0 {
		return fmt.Errorf("%s does not name %d file(s) that are in the directory: %s. "+
			"A release carries what the signature covers and nothing else, so a file no line names is "+
			"either packed by the wrong build or left there by an earlier one",
			checksumsFile, len(unlisted), strings.Join(unlisted, ", "))
	}

	// The digests, which is the check a reader makes with "sha256sum -c" and the
	// one that says the list still describes these bytes rather than the bytes
	// they were before something was packed again.
	names := make([]string, 0, len(list))
	for name := range list {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("%s names %s, and it is not there: %w", checksumsFile, name, err)
		}
		if got := sha256Hex(data); got != list[name] {
			return fmt.Errorf("%s is %s and %s carries %s: the file was written again after the list was",
				name, got, checksumsFile, list[name])
		}
	}

	fmt.Printf("  ok  %s names all %d file(s) here, and every digest matches the bytes on disk\n",
		checksumsFile, len(names))
	return nil
}
