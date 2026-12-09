package app

import (
	"errors"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
)

// watchTask is the Windows scheduled task that opens the guild watch at logon.
const (
	watchTask  = `GMKeep Vigia`
	watchMutex = `Local\GMKeepClientWatch`
)

// enableWatchTask creates (or replaces) the logon task, elevated, so the
// watch opens without a UAC prompt at each logon. Needs administrator.
func enableWatchTask(exe string) error {
	run := `"` + exe + `" ` + Scheme + `://watch`
	return schtasks("/Create", "/F", "/TN", watchTask, "/SC", "ONLOGON", "/RL", "HIGHEST", "/TR", run)
}

// disableWatchTask removes the logon task.
func disableWatchTask() error {
	return schtasks("/Delete", "/F", "/TN", watchTask)
}

func schtasks(args ...string) error {
	cmd := exec.Command("schtasks.exe", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run()
}

// installedExe is the installed copy of the client, which the task runs.
func installedExe(dir string) (string, error) {
	return filepath.Join(dir, ExeName), nil
}

// acquireWatch takes a per-user named mutex so only one watch runs; readings
// have their own.
func acquireWatch() (release func(), ok bool) {
	name, _ := windows.UTF16PtrFromString(watchMutex)
	h, err := windows.CreateMutex(nil, true, name)
	if err != nil {
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) && h != 0 {
			windows.CloseHandle(h)
		}
		return func() {}, false
	}
	return func() {
		windows.ReleaseMutex(h)
		windows.CloseHandle(h)
	}, true
}
