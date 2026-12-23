//go:build !windows

package app

func programFilesDir() (string, error) { return "", errWatchUnsupported }
func adminOnly(string) error           { return errWatchUnsupported }
