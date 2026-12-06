package meter

// Photon parameter helpers. The game leaves out parameters with the default
// value, so a missing number means zero to the caller when that makes sense.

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

func floatParam(p map[byte]any, k byte) (float64, bool) {
	switch v := p[k].(type) {
	case float32:
		return float64(v), true
	case float64:
		return v, true
	}
	n, ok := intParam(p, k)
	return float64(n), ok
}

func strParam(p map[byte]any, k byte) string {
	s, _ := p[k].(string)
	return s
}

// nums is a numeric Photon array read as float64.
type nums []float64

// at returns element i, or 0 when the list is shorter.
func (n nums) at(i int) float64 {
	if i < len(n) {
		return n[i]
	}
	return 0
}

// listParam reads a numeric array of any Photon element type.
func listParam(p map[byte]any, k byte) nums {
	switch v := p[k].(type) {
	case []byte:
		return conv(v)
	case []int16:
		return conv(v)
	case []int32:
		return conv(v)
	case []int64:
		return conv(v)
	case []float32:
		return conv(v)
	case []float64:
		return v
	}
	return nil
}

func conv[T byte | int16 | int32 | int64 | float32](in []T) nums {
	out := make(nums, len(in))
	for i, v := range in {
		out[i] = float64(v)
	}
	return out
}
