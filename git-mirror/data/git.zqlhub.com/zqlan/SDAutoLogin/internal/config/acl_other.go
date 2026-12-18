//go:build !linux && !windows

package config

// hasAccessList answers that the question cannot be asked on this system.
//
// The check the configuration file is put through is a Linux one: the list is read
// from the extended attribute Linux keeps it in, with a call that only Linux's
// syscall package has (see acl_linux.go). The systems that compile this file have
// access lists of their own - Darwin and the BSDs both do - but reading one takes
// either a different system call per family or the platform's ACL library, and the
// library is cgo, which this program cannot use and still be one static binary for
// every target. Writing a system call number per family from here would be a claim
// that this program can read those lists, made without a machine to try it on.
//
// So the answer is accessListUnknown and not accessListNone: the mode bits are not
// the whole story on these systems, and saying "no list" would be the silent pass
// that the check exists to prevent. What the caller does with it is say so - the
// report names the file and says who can read it cannot be confirmed from here -
// which is the honest answer, and the one a reader can act on.
func hasAccessList(string) accessListState { return accessListUnknown }
