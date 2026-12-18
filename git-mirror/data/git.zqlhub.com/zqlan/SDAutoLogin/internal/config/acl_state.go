//go:build !windows

package config

// accessListState is what could be read about a file's access list of its own.
//
// The answer is asked for by hasAccessList, and which file that is depends on the
// system: acl_linux.go reads the list Linux keeps in an extended attribute, and
// acl_other.go answers for the systems where this program cannot read one. The
// two are build tagged apart because the question is answered by a system call
// that only one of them has, and a build that named it everywhere would not
// compile where it does not exist.
type accessListState int

const (
	// accessListNone: the file has no list beyond its mode bits.
	accessListNone accessListState = iota
	// accessListPresent: the file carries one, so who can read it cannot be told from
	// the nine mode bits.
	accessListPresent
	// accessListUnknown: the question could not be asked, which is not the same as an
	// answer of no.
	accessListUnknown
)
