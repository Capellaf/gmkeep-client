package app

import "golang.org/x/sys/windows/registry"

// UserRegistry writes to HKEY_CURRENT_USER.
type UserRegistry struct{}

// SetString creates key if needed and sets one string value.
func (UserRegistry) SetString(key, name, value string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, key, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(name, value)
}
