//go:build windows

package agent

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// restrictTree gives path and what is below it to SYSTEM, the
// administrators and the user of this process alone. It changes only
// what is open to others, from the top down, and follows no links.
func restrictTree(path string) error {
	allowed, err := stateSIDs()
	if err != nil {
		return err
	}
	var errs []error
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type()&(fs.ModeSymlink|fs.ModeIrregular) == 0 {
			err = restrict(p, d.IsDir(), allowed)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p, err))
		}
		return nil
	})
	return errors.Join(errs...)
}

// stateSIDs are the accounts that may use the state; the first is the
// user of this process.
func stateSIDs() ([]*windows.SID, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	sids := []*windows.SID{user.User.Sid}
	admins, err := adminSIDs()
	if err != nil {
		return nil, err
	}
	for _, sid := range admins {
		if !sid.Equals(sids[0]) {
			sids = append(sids, sid)
		}
	}
	return sids, nil
}

// adminSIDs are SYSTEM and the administrators.
func adminSIDs() ([]*windows.SID, error) {
	var sids []*windows.SID
	for _, known := range []windows.WELL_KNOWN_SID_TYPE{windows.WinLocalSystemSid, windows.WinBuiltinAdministratorsSid} {
		sid, err := windows.CreateWellKnownSid(known)
		if err != nil {
			return nil, err
		}
		sids = append(sids, sid)
	}
	return sids, nil
}

func contains(sids []*windows.SID, sid *windows.SID) bool {
	for _, s := range sids {
		if s.Equals(sid) {
			return true
		}
	}
	return false
}

// restrict sets the owner and the access list of one file or directory,
// unless both are right already.
func restrict(path string, dir bool, allowed []*windows.SID) error {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return err
	}
	if !contains(allowed, owner) {
		// An owner can always give itself access again.
		if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION, allowed[0], nil, nil, nil); err != nil {
			return fmt.Errorf("take ownership: %w", err)
		}
	}
	if dacl, _, err := sd.DACL(); err == nil && onlyAllows(dacl, allowed) {
		return nil
	}
	inherit := uint32(windows.NO_INHERITANCE)
	if dir {
		inherit = windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT
	}
	entries := make([]windows.EXPLICIT_ACCESS, len(allowed))
	for i, sid := range allowed {
		entries[i] = windows.EXPLICIT_ACCESS{
			AccessPermissions: windows.GENERIC_ALL, AccessMode: windows.SET_ACCESS, Inheritance: inherit,
			Trustee: windows.TRUSTEE{TrusteeForm: windows.TRUSTEE_IS_SID, TrusteeValue: windows.TrusteeValueFromSID(sid)},
		}
	}
	acl, err := windows.ACLFromEntries(entries, nil)
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
}

// onlyAllows reports whether acl lets in the first of allowed and none but
// the allowed. No list at all lets in everybody.
func onlyAllows(acl *windows.ACL, allowed []*windows.SID) bool {
	if acl == nil {
		return false
	}
	user := false
	for i := range uint32(acl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if windows.GetAce(acl, i, &ace) != nil || ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			return false
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if !contains(allowed, sid) {
			return false
		}
		user = user || sid.Equals(allowed[0])
	}
	return user
}

// PrivateDir creates the directory path, below one that exists, for SYSTEM
// and the administrators alone. One that is there already must be like that:
// ordinary users may create folders in ProgramData, and what somebody else
// made, or can write to, is refused and not adopted.
func PrivateDir(path string) error {
	sd, err := windows.SecurityDescriptorFromString("O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
	if err != nil {
		return err
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	sa := &windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(*sa))
	err = windows.CreateDirectory(name, sa)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		if err = checkPrivateDir(name, adminSIDs); err != nil {
			err = fmt.Errorf("%w; look at what is in it, then delete or rename it and try again", err)
		}
	}
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// OwnDir makes the directory path, below one that exists, for the accounts of
// the state alone. One that others can use is deleted first, with all in it:
// what they put there must not be run.
func OwnDir(path string) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	if checkPrivateDir(name, stateSIDs) == nil {
		return nil
	}
	if err := os.RemoveAll(path); err != nil {
		return err
	}
	allowed, err := stateSIDs()
	if err != nil {
		return err
	}
	access := "O:" + allowed[0].String() + "D:P"
	for _, sid := range allowed {
		access += "(A;OICI;FA;;;" + sid.String() + ")"
	}
	sd, err := windows.SecurityDescriptorFromString(access)
	if err != nil {
		return err
	}
	sa := &windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(*sa))
	if err := windows.CreateDirectory(name, sa); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	// A file system without access lists takes them and keeps none.
	if err := checkPrivateDir(name, stateSIDs); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// checkPrivateDir looks at one handle, so that the directory cannot be
// exchanged between two questions.
func checkPrivateDir(name *uint16, accounts func() ([]*windows.SID, error)) error {
	h, err := windows.CreateFile(name, windows.READ_CONTROL|windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(h) }()
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return err
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return errors.New("exists and is a link or a file, not a directory")
	}
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	allowed, err := accounts()
	if err != nil {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	if !contains(allowed, owner) || !onlyAllows(dacl, allowed) {
		return errors.New("exists, and others than the agent, SYSTEM and the administrators own it or have access to it")
	}
	return nil
}
