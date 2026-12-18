//go:build linux

package config

import (
	"errors"
	"syscall"
)

// aclAttribute is where Linux keeps the access list of a file. The nine mode bits are
// the owner, group and others entries; an access list set on top of them is what makes
// a file readable by somebody the mode does not name.
//
// The name is Linux's, and so is the call below: this is the one system this program
// can ask the question of without cgo. See acl_other.go for the rest.
const aclAttribute = "system.posix_acl_access"

// hasAccessList reports whether the file carries an access list of its own, which is
// what the nine mode bits do not show.
func hasAccessList(path string) accessListState {
	n, err := syscall.Getxattr(path, aclAttribute, nil)
	switch {
	case err == nil && n > 0:
		return accessListPresent
	case err == nil:
		return accessListNone
	case errors.Is(err, syscall.ENODATA), errors.Is(err, syscall.ENOTSUP):
		// No list, or a filesystem that cannot hold one: either way there is none.
		return accessListNone
	default:
		return accessListUnknown
	}
}
