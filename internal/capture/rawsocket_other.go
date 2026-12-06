//go:build !windows

package capture

import "errors"

// ErrNotAdmin means the raw socket needs the program to run as administrator.
var ErrNotAdmin = errors.New("administrator rights required")

// OpenRawSocket is only implemented on Windows; elsewhere use Npcap/libpcap.
func OpenRawSocket(port uint16, newHandler func() Handler) ([]Source, error) {
	return nil, errors.New("raw socket capture is only implemented on Windows")
}

// IsAdmin is always true outside Windows (capture permissions come from libpcap).
func IsAdmin() bool { return true }

// RelaunchElevated is a no-op outside Windows.
func RelaunchElevated() error { return errors.New("not supported") }
