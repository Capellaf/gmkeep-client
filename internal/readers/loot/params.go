package loot

import "encoding/hex"

// Photon parameter helpers. The game leaves out parameters with the default
// value, so callers pick the default with intOr.

func intParam(p map[byte]any, k byte) (int64, bool) {
	switch v := p[k].(type) {
	case byte:
		return int64(v), true
	case int16:
		return int64(v), true
	case int32:
		return int64(v), true
	case int64:
		return v, true
	}
	return 0, false
}

func intOr(p map[byte]any, k byte, def int64) int64 {
	if v, ok := intParam(p, k); ok {
		return v
	}
	return def
}

func strParam(p map[byte]any, k byte) string {
	s, _ := p[k].(string)
	return s
}

// bytesParam returns a byte array (a container GUID) as hex, usable as a key.
func bytesParam(p map[byte]any, k byte) string {
	b, _ := p[k].([]byte)
	return hex.EncodeToString(b)
}

// listParam reads an integer array (objectIds) of any Photon element type.
func listParam(p map[byte]any, k byte) []int64 {
	switch v := p[k].(type) {
	case []byte:
		return conv(v)
	case []int16:
		return conv(v)
	case []int32:
		return conv(v)
	case []int64:
		return v
	}
	return nil
}

func conv[T byte | int16 | int32](in []T) []int64 {
	out := make([]int64, len(in))
	for i, v := range in {
		out[i] = int64(v)
	}
	return out
}
