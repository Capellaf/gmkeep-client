package app

import (
	"errors"

	"golang.org/x/sys/windows"
)

// acquireInstance takes a per-user named mutex so only one reading runs at a time.
func acquireInstance() (release func(), ok bool) {
	name, _ := windows.UTF16PtrFromString(`Local\GMKeepClientReading`)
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
