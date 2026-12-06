package store

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// entropy ties the blobs to this program: another app of the same user
// calling DPAPI without it cannot decrypt the token.
var entropy = []byte("gmkeep-client device token v1")

// DPAPI protects data with the current user's Windows Data Protection API.
type DPAPI struct{}

const cryptprotectUIForbidden = 0x1

func blobOf(b []byte) *windows.DataBlob {
	if len(b) == 0 {
		return &windows.DataBlob{}
	}
	return &windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
}

func takeBlob(out *windows.DataBlob) []byte {
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...)
}

// Protect encrypts plain for the current user.
func (DPAPI) Protect(plain []byte) ([]byte, error) {
	var out windows.DataBlob
	if err := windows.CryptProtectData(blobOf(plain), nil, blobOf(entropy), 0, nil, cryptprotectUIForbidden, &out); err != nil {
		return nil, err
	}
	return takeBlob(&out), nil
}

// Unprotect decrypts a blob made by Protect for the same user.
func (DPAPI) Unprotect(blob []byte) ([]byte, error) {
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(blobOf(blob), nil, blobOf(entropy), 0, nil, cryptprotectUIForbidden, &out); err != nil {
		return nil, err
	}
	return takeBlob(&out), nil
}
