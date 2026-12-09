//go:build !windows

package i18n

import "os"

// detect reads the POSIX locale of the console client (development only); Portuguese when unset.
func detect() Lang {
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(key); v != "" && v != "C" && v != "POSIX" {
			return FromTag(v)
		}
	}
	return PT
}
