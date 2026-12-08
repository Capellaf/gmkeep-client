package app

import (
	"errors"

	"golang.org/x/sys/windows"
)

const (
	instanceMutex = `Local\GMKeepClientReading`
	checkEvent    = `Local\GMKeepClientCheck`
)

// acquireInstance takes a per-user named mutex so only one reading runs at a time.
func acquireInstance() (release func(), ok bool) {
	name, _ := windows.UTF16PtrFromString(instanceMutex)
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

// listenCheck lets a later start ask the running reading to check with GMKeep now (ADR 0115 §4): every signal of
// the named event sends on the channel. stop ends the listener.
func listenCheck() (check <-chan struct{}, stop func()) {
	name, _ := windows.UTF16PtrFromString(checkEvent)
	h, err := windows.CreateEvent(nil, 0, 0, name) // auto-reset
	if err != nil && h == 0 {
		return nil, func() {}
	}
	ch := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		for {
			ev, _ := windows.WaitForSingleObject(h, 500)
			select {
			case <-done:
				windows.CloseHandle(h)
				return
			default:
			}
			if ev == windows.WAIT_OBJECT_0 {
				select {
				case ch <- struct{}{}:
				default:
				}
			}
		}
	}()
	var stopped bool
	return ch, func() {
		if !stopped {
			stopped = true
			close(done)
		}
	}
}

// signalCheck asks the running reading, if any, to check with GMKeep now.
func signalCheck() {
	name, _ := windows.UTF16PtrFromString(checkEvent)
	h, err := windows.CreateEvent(nil, 0, 0, name)
	if err != nil && h == 0 {
		return
	}
	windows.SetEvent(h)
	windows.CloseHandle(h)
}
