//go:build windows

package config

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// This file reads back the access list protect() and passwordFileAccess() put on a file,
// which is the only record of whether the passwords are kept from the other accounts:
// os.Stat reports 0777 on NTFS, and deleting PROTECTED_DACL_SECURITY_INFORMATION left
// every gate green (T-03). Wine and some filesystems accept these calls and remember
// nothing, so the test first shows with its own calls that an inheritable entry reaches a
// child file and that a list set with the protected flag reads back as protected - the
// second half being the mutation it exists to catch; a missing fact is a skip that names
// itself, not a skip list. cmd/SDAutoLogin reads its directory apart, on purpose.

// readDACL asks the object for its access list and the flags that describe it. The
// descriptor hangs off the returned list, so it is deliberately not freed: a test
// process is short lived, and the list is read through the same pointer.
func readDACL(path string) (*windows.ACL, windows.SECURITY_DESCRIPTOR_CONTROL, error) {
	descriptor, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return nil, 0, fmt.Errorf("reading the access list of %s: %w", path, err)
	}
	dacl, _, err := descriptor.DACL()
	if err != nil {
		return nil, 0, fmt.Errorf("%s has no access list to read back, which leaves it open to every account: %w", path, err)
	}
	control, _, err := descriptor.Control()
	if err != nil {
		return nil, 0, fmt.Errorf("reading the flags of the access list of %s: %w", path, err)
	}
	return dacl, control, nil
}

// aceAt is entry index of the list. Every entry is read as an allowed one: the
// header says what it really is, and the SID sits in the same place for the types
// this program writes.
func aceAt(dacl *windows.ACL, index int) (*windows.ACCESS_ALLOWED_ACE, error) {
	var ace *windows.ACCESS_ALLOWED_ACE
	if err := windows.GetAce(dacl, uint32(index), &ace); err != nil {
		return nil, fmt.Errorf("reading entry %d of the access list: %w", index, err)
	}
	return ace, nil
}

// currentUserSID is the account this program runs as, read from the process token
// rather than from the environment.
func currentUserSID(t *testing.T) *windows.SID {
	t.Helper()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatalf("the account this program runs as: %v", err)
	}
	return user.User.Sid
}

// inheritanceIsNotExpressed returns why an inheritable entry cannot be shown to
// reach a child here, or "" when it can. The entry is Everyone with read access,
// marked to be inherited by files and directories; a file created in the directory
// must then carry an entry flagged INHERITED_ACE.
func inheritanceIsNotExpressed(t *testing.T, dir string) string {
	t.Helper()
	if err := os.Mkdir(dir, 0o700); err != nil {
		return fmt.Sprintf("creating %s: %v", dir, err)
	}
	everyone, err := windows.CreateWellKnownSid(windows.WinWorldSid)
	if err != nil {
		return fmt.Sprintf("the Everyone SID: %v", err)
	}
	acl, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{
		AccessPermissions: windows.GENERIC_READ,
		AccessMode:        windows.GRANT_ACCESS,
		Inheritance:       windows.OBJECT_INHERIT_ACE | windows.CONTAINER_INHERIT_ACE,
		Trustee: windows.TRUSTEE{
			TrusteeForm:  windows.TRUSTEE_IS_SID,
			TrusteeType:  windows.TRUSTEE_IS_WELL_KNOWN_GROUP,
			TrusteeValue: windows.TrusteeValueFromSID(everyone),
		},
	}}, nil)
	if err != nil {
		return fmt.Sprintf("building an inheritable entry: %v", err)
	}
	if err := windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		return fmt.Sprintf("putting an inheritable entry on %s: %v", dir, err)
	}

	child := filepath.Join(dir, "inherited.txt")
	if err := os.WriteFile(child, []byte("x"), 0o600); err != nil {
		return fmt.Sprintf("creating a file in %s: %v", dir, err)
	}
	dacl, _, err := readDACL(child)
	if err != nil {
		return err.Error()
	}
	if dacl == nil {
		return "the file created in the directory has no access list at all"
	}
	for i := 0; i < int(dacl.AceCount); i++ {
		ace, err := aceAt(dacl, i)
		if err != nil {
			return err.Error()
		}
		if ace.Header.AceFlags&windows.INHERITED_ACE != 0 {
			return ""
		}
	}
	return "an inheritable entry on the directory did not reach a file created in it"
}

// protectedFlagIsNotExpressed returns why the protected flag cannot be shown to mean
// anything here, or "" when it can. The same list is set twice on one file: once with
// PROTECTED_DACL_SECURITY_INFORMATION and once with
// UNPROTECTED_DACL_SECURITY_INFORMATION, and the flag that is read back has to
// follow. The second of the two is the state a build without the flag would leave,
// so an environment that passes this probe cannot report the mutation as correct.
func protectedFlagIsNotExpressed(t *testing.T, path string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		return fmt.Sprintf("creating %s: %v", path, err)
	}
	user := currentUserSID(t)
	acl, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{
		AccessPermissions: windows.GENERIC_ALL,
		AccessMode:        windows.GRANT_ACCESS,
		Trustee: windows.TRUSTEE{
			TrusteeForm:  windows.TRUSTEE_IS_SID,
			TrusteeType:  windows.TRUSTEE_IS_USER,
			TrusteeValue: windows.TrusteeValueFromSID(user),
		},
	}}, nil)
	if err != nil {
		return fmt.Sprintf("building an entry for the account this program runs as: %v", err)
	}

	apply := func(information windows.SECURITY_INFORMATION) string {
		if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, information, nil, nil, acl, nil); err != nil {
			return fmt.Sprintf("setting the access list of %s: %v", path, err)
		}
		_, control, err := readDACL(path)
		if err != nil {
			return err.Error()
		}
		if control&windows.SE_DACL_PROTECTED != 0 {
			return "protected"
		}
		return "inheriting"
	}

	if got := apply(windows.DACL_SECURITY_INFORMATION | windows.PROTECTED_DACL_SECURITY_INFORMATION); got != "protected" {
		return fmt.Sprintf("a list set with the protected flag reads back as %q", got)
	}
	if got := apply(windows.DACL_SECURITY_INFORMATION | windows.UNPROTECTED_DACL_SECURITY_INFORMATION); got != "inheriting" {
		return fmt.Sprintf("a list set without the protected flag reads back as %q, so the flag cannot tell the two apart", got)
	}
	return ""
}

// requireAnEnvironmentThatExpressesAccessLists skips the test where the two facts it
// asserts cannot be shown at all, naming the one that could not. It is a runtime
// probe: no test name is skipped anywhere, and a Windows machine that does express
// access lists runs everything below.
func requireAnEnvironmentThatExpressesAccessLists(t *testing.T, scratch string) {
	t.Helper()
	if why := inheritanceIsNotExpressed(t, filepath.Join(scratch, "inherit")); why != "" {
		t.Skipf("this environment does not express access lists, so the assertion could not be told from its absence: %s", why)
	}
	if why := protectedFlagIsNotExpressed(t, filepath.Join(scratch, "protected.txt")); why != "" {
		t.Skipf("this environment does not express access lists, so the assertion could not be told from its absence: %s", why)
	}
}

// assertOnlyThisUserCanReach reads path's access list back and checks the three
// things that make it private: it is a list of its own (no inherited entries can
// reach it), every entry names the account this program runs as, and that account
// keeps read and write access (a list that locks the owner out is not a fix).
func assertOnlyThisUserCanReach(t *testing.T, path string) {
	t.Helper()
	dacl, control, err := readDACL(path)
	if err != nil {
		t.Fatalf("%v", err)
	}
	if control&windows.SE_DACL_PROTECTED == 0 {
		t.Errorf("%s does not carry an access list of its own: the entries of the directory around it are inherited into it, so account names the program never wrote can read it", path)
	}
	if dacl == nil || dacl.AceCount == 0 {
		t.Fatalf("%s carries an empty access list, or none at all, which every account may reach through", path)
	}
	if dacl.AceCount != 1 {
		t.Errorf("%s names %d accounts, want only the one this program runs as: a list with more than one entry is one the program did not replace", path, dacl.AceCount)
	}
	user := currentUserSID(t)
	for i := 0; i < int(dacl.AceCount); i++ {
		ace, err := aceAt(dacl, i)
		if err != nil {
			t.Fatalf("%v", err)
		}
		if ace.Header.AceFlags&windows.INHERITED_ACE != 0 {
			t.Errorf("%s inherits entry %d from its directory: the list this program set is not the whole list", path, i)
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			t.Errorf("%s has an entry of type %d, want only allowed entries the program wrote", path, ace.Header.AceType)
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if !windows.EqualSid(sid, user) {
			t.Errorf("%s names %v, which is not the account this program runs as", path, sid)
		}
		if i == 0 && ace.Mask&(windows.FILE_READ_DATA|windows.FILE_WRITE_DATA) != windows.FILE_READ_DATA|windows.FILE_WRITE_DATA {
			t.Errorf("%s gives its owner mask %#x, which does not include reading and writing it", path, ace.Mask)
		}
	}
}

// TestTheConfigFileIsGivenAnAccessListOfItsOwn is protect() itself: the file is
// written, put through the check the program runs at every start, and read back.
func TestTheConfigFileIsGivenAnAccessListOfItsOwn(t *testing.T) {
	scratch := t.TempDir()
	requireAnEnvironmentThatExpressesAccessLists(t, scratch)

	path := filepath.Join(scratch, "config.json")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Accounts = []Account{{Username: "s1234567", Password: "topsecret", ISPs: []string{""}}}
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if report := cfg.Protect(); report != "" {
		t.Errorf("protect reported %q after setting the list, want nothing to say", report)
	}
	assertOnlyThisUserCanReach(t, path)
}

// TestThePasswordFileIsGivenAnAccessListOfItsOwn is passwordFileAccess(): the file
// the deployment put the passwords in is given a list of its own before it is read.
func TestThePasswordFileIsGivenAnAccessListOfItsOwn(t *testing.T) {
	scratch := t.TempDir()
	requireAnEnvironmentThatExpressesAccessLists(t, scratch)

	path := filepath.Join(scratch, "passwords.txt")
	if err := os.WriteFile(path, []byte("s1234567:topsecret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := &Config{
		PasswordFile: path,
		Accounts:     []Account{{Username: "s1234567", ISPs: []string{""}}},
	}
	if notice := cfg.LoadPasswords(); notice != "" {
		t.Errorf("the password file was reported as %q, want it read without a word", notice)
	}
	assertOnlyThisUserCanReach(t, path)
}

// TestTheDirectoryHoldingTheSettingsCanBeMadeTheUsersOwn covers the other call the
// program makes: RestrictToOwner on the per-user directory, which cmd/SDAutoLogin
// does before anything is written into it. It is exercised here because the same
// function is what the two files above rely on.
func TestTheDirectoryHoldingTheSettingsCanBeMadeTheUsersOwn(t *testing.T) {
	scratch := t.TempDir()
	requireAnEnvironmentThatExpressesAccessLists(t, scratch)

	dir := filepath.Join(scratch, "appdir")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := RestrictToOwner(dir); err != nil {
		t.Fatalf("RestrictToOwner(%s): %v", dir, err)
	}
	assertOnlyThisUserCanReach(t, dir)
}
