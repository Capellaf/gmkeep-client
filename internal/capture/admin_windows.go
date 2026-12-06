package capture

import (
	"errors"
	"os"
	"strings"

	"golang.org/x/sys/windows"
)

// ErrNotAdmin means the raw socket needs the program to run as administrator.
var ErrNotAdmin = errors.New("administrator rights required")

// IsAdmin reports whether the process runs elevated.
func IsAdmin() bool { return windows.GetCurrentProcessToken().IsElevated() }

// RelaunchElevated starts this program again through the UAC prompt with the
// same arguments. The caller should exit when it returns nil.
func RelaunchElevated() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cwd, _ := os.Getwd()
	args := strings.Join(os.Args[1:], " ")
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(exe)
	params, _ := windows.UTF16PtrFromString(args)
	dir, _ := windows.UTF16PtrFromString(cwd)
	return windows.ShellExecute(0, verb, file, params, dir, windows.SW_NORMAL)
}
