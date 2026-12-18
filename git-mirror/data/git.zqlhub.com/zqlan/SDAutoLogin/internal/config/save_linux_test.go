//go:build linux

package config

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// TestAnAccessListOfItsOwnIsReported covers the file that is described by more than its
// nine mode bits. A list that names a user cannot be read off the mode, so a check that
// says nothing about one is a check that cannot be trusted. The list is written by hand
// here, since setfacl is not part of every system this runs on: the mask entry is what
// the group bits of the mode are taken from, so a mask of none leaves the mode reading
// 0600 while the entries are the part that does not.
func TestAnAccessListOfItsOwnIsReported(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	acl := []byte{
		0x02, 0x00, 0x00, 0x00, // version 2
		0x01, 0x00, 0x06, 0x00, 0xff, 0xff, 0xff, 0xff, // owner: read and write
		0x02, 0x00, 0x04, 0x00, 0x00, 0x00, 0x00, 0x00, // the user root: read
		0x04, 0x00, 0x00, 0x00, 0xff, 0xff, 0xff, 0xff, // the group: nothing
		0x10, 0x00, 0x00, 0x00, 0xff, 0xff, 0xff, 0xff, // the mask: nothing
		0x20, 0x00, 0x00, 0x00, 0xff, 0xff, 0xff, 0xff, // others: nothing
	}
	if err := syscall.Setxattr(path, aclAttribute, acl, 0); err != nil {
		t.Skipf("this filesystem does not take an access list: %v", err)
	}
	if got := fileMode(t, path); got != 0o600 {
		t.Fatalf("the mode reads %04o, and this test needs a file whose mode alone says it is the owner's", got)
	}

	report := cfg.Protect()
	if !strings.Contains(report, "access list") {
		t.Errorf("a file carrying an access list of its own was reported as %q", report)
	}
}
