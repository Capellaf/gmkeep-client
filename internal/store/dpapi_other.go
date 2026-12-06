//go:build !windows

package store

import "errors"

// DPAPI is only available on Windows; elsewhere the client cannot keep a token.
type DPAPI struct{}

var errNoDPAPI = errors.New("DPAPI is only available on Windows")

// Protect always fails outside Windows.
func (DPAPI) Protect([]byte) ([]byte, error) { return nil, errNoDPAPI }

// Unprotect always fails outside Windows.
func (DPAPI) Unprotect([]byte) ([]byte, error) { return nil, errNoDPAPI }
