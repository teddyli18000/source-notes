//go:build !windows

package config

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"
)

// aFileOwnedBy describes a file as belonging to uid, whatever the file itself says. The
// owner is read from Sys(), which is where this platform keeps it; a test cannot count
// on a second account existing to own a file, so the answer is supplied here. Everything
// else about the file — its type, its mode, its size — is the real file's.
type aFileOwnedBy struct {
	os.FileInfo
	uid uint32
}

func (a aFileOwnedBy) Sys() any { return &syscall.Stat_t{Uid: a.uid} }

// TestAPasswordFileOfAnotherUserIsNotRead covers the one judgement that refuses a
// password file outright: a file another account owns is not this user's to read, since
// nothing in it can be kept from that account. The judgement is asked directly, with the
// owner supplied, because the alternative is a second account on the machine running the
// test. The same file described as this user's own is read without a word, so what the
// case above turns on is the owner and not a file that is refused for some other reason.
func TestAPasswordFileOfAnotherUserIsNotRead(t *testing.T) {
	path := secretFile(t, "s1234567:topsecret\n")
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}

	self := os.Geteuid()
	other := uint32(self) + 1

	notice, read := passwordFileAccess(path, aFileOwnedBy{FileInfo: info, uid: other}, f)
	if read {
		t.Fatalf("a password file owned by uid %d was read by uid %d, want it refused: nothing in it can be kept from its owner", other, self)
	}
	if want := fmt.Sprintf("belongs to another user (uid %d)", other); !strings.Contains(notice, want) {
		t.Errorf("the notice about a file owned by uid %d is %q, want it to say %q", other, notice, want)
	}
	if !strings.Contains(notice, "not read") {
		t.Errorf("the notice about a file owned by uid %d is %q, want it to say the file is not read", other, notice)
	}

	notice, read = passwordFileAccess(path, aFileOwnedBy{FileInfo: info, uid: uint32(self)}, f)
	if !read || notice != "" {
		t.Errorf("a password file owned by uid %d was reported as %q with read = %v, want it read without a word", self, notice, read)
	}
}
