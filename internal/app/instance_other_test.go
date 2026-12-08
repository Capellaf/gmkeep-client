//go:build !windows

package app

import (
	"io"
	"log/slog"
	"testing"
	"time"
)

func TestWaitInstanceTakesTheLockOnceTheOtherReadingEnds(t *testing.T) {
	oldAcquire, oldSignal, oldWait, oldPoll := acquireInstance, signalCheck, instanceWait, instancePoll
	t.Cleanup(func() {
		acquireInstance, signalCheck, instanceWait, instancePoll = oldAcquire, oldSignal, oldWait, oldPoll
	})
	instanceWait, instancePoll = time.Second, time.Millisecond

	signals, tries := 0, 0
	signalCheck = func() { signals++ }
	acquireInstance = func() (func(), bool) {
		tries++
		return func() {}, tries >= 3 // the running reading ends after the check
	}
	a := &App{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if _, ok := a.waitInstance(); !ok || signals != 1 {
		t.Fatalf("ok=%v signals=%d", ok, signals)
	}

	acquireInstance = func() (func(), bool) { return func() {}, false } // still open in GMKeep
	instanceWait = 20 * time.Millisecond
	if _, ok := a.waitInstance(); ok {
		t.Fatal("took the lock of a reading still running")
	}
}
