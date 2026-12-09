//go:build !windows

package app

import "errors"

var errWatchUnsupported = errors.New("guild watch: Windows only")

func enableWatchTask(string) error            { return errWatchUnsupported }
func disableWatchTask() error                 { return errWatchUnsupported }
func installedExe(string) (string, error)     { return "", errWatchUnsupported }
func acquireWatch() (release func(), ok bool) { return func() {}, true }
