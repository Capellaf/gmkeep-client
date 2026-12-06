//go:build !windows

package app

import "errors"

// UserRegistry only exists on Windows.
type UserRegistry struct{}

// SetString always fails outside Windows.
func (UserRegistry) SetString(string, string, string) error {
	return errors.New("registry is only available on Windows")
}
