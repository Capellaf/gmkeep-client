package update

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

// Release signature (GMKeep ADR 0266). checksums.txt sits next to the .exe, so
// whoever controls the public repository controls both. The signature comes
// from a key that never goes to GitHub, and the client only opens a download
// signed by one of the keys below.

// releaseKeys are the public keys (base64) of the accepted release signers.
// To rotate, ship a version that knows both keys before signing with the new
// one. With no key the client never updates itself.
var releaseKeys = []string{
	"Vdrs6g4azRaaNzGgA/yHx1k4e0sFdzkRNlff36+ZDt8=", // 2026-12-21
}

// SigSuffix is added to the .exe name to get the signature asset's name.
const SigSuffix = ".sig"

// ErrNotSigned means the release has no signature (yet): it is not installed.
var ErrNotSigned = errors.New("release without a signature")

// ErrBadSignature means no accepted key signed this .exe as this version.
var ErrBadSignature = errors.New("release signature does not match")

// Keys returns the accepted public keys; an entry that is not a key is an error.
func Keys() ([]ed25519.PublicKey, error) {
	keys := make([]ed25519.PublicKey, 0, len(releaseKeys))
	for _, s := range releaseKeys {
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil || len(b) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("release key %q is not an Ed25519 public key", s)
		}
		keys = append(keys, ed25519.PublicKey(b))
	}
	return keys, nil
}

// signedMessage is what gets signed. The version is part of it, so an old
// signed .exe cannot be published again under a newer number.
func signedMessage(version string, exe []byte) []byte {
	return fmt.Appendf(nil, "gmkeep-client release\nversion %s\nsha256 %x\n", version, sha256.Sum256(exe))
}

// Sign returns the content of the signature asset of exe, released as version.
func Sign(key ed25519.PrivateKey, version string, exe []byte) []byte {
	sig := ed25519.Sign(key, signedMessage(version, exe))
	return []byte(base64.StdEncoding.EncodeToString(sig) + "\n")
}

// Verify checks a signature asset against the accepted keys.
func Verify(version string, exe, sigFile []byte) error {
	keys, err := Keys()
	if err != nil {
		return err
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sigFile)))
	if err != nil {
		return ErrBadSignature
	}
	msg := signedMessage(version, exe)
	for _, k := range keys {
		if ed25519.Verify(k, msg, sig) {
			return nil
		}
	}
	return ErrBadSignature
}
