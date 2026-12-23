package app

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

// programFilesDir is <Program Files>\GMKeep. It asks Windows for the folder:
// the ProgramFiles environment variable can be changed by the user.
func programFilesDir() (string, error) {
	base, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "GMKeep"), nil
}

// adminOnlyRights: owned by the administrators; SYSTEM and administrators
// write, users only read and run. Nothing comes from the parent folder. OW
// (owner rights) takes from the owner of a file the right to change these, in
// case Windows makes the user, and not the administrators, the owner.
const adminOnlyRights = "O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;GRGX;;;OW)(A;OICI;GRGX;;;BU)"

// adminOnly sets those rights on dir, which its files inherit.
func adminOnly(dir string) error {
	sd, err := windows.SecurityDescriptorFromString(adminOnlyRights)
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
	return windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		owner, nil, dacl, nil)
}
