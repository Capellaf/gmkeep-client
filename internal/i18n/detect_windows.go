//go:build windows

package i18n

import "syscall"

// detect reads the Windows display language (GetUserDefaultUILanguage): the primary language id is the low 10 bits.
func detect() Lang {
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage")
	if proc.Find() != nil {
		return EN
	}
	id, _, _ := proc.Call()
	switch id & 0x3ff {
	case 0x16:
		return PT
	case 0x0a:
		return ES
	}
	return EN
}
