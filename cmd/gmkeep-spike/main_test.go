package main

import (
	"encoding/json"
	"math"
	"testing"
)

func TestSanitizeMakesPhotonValuesJSONSafe(t *testing.T) {
	p := map[byte]any{
		0: []byte{0xde, 0xad},
		1: map[any]any{int16(3): "x"},
		2: []int32{1, 2},
		3: float32(math.NaN()),
		4: []any{map[byte]any{7: "y"}},
	}
	b, err := json.Marshal(sanitizeParams(p))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"0":"hex:dead","1":{"3":"x"},"2":[1,2],"3":"NaN","4":[{"7":"y"}]}`
	if string(b) != want {
		t.Fatalf("got %s want %s", b, want)
	}
}

func TestCodeOfPrefersParamOverPhotonCode(t *testing.T) {
	if got := codeOf(map[byte]any{252: int16(410)}, 252, 1); got != 410 {
		t.Fatalf("got %d", got)
	}
	if got := codeOf(map[byte]any{}, 252, 9); got != 9 {
		t.Fatalf("fallback got %d", got)
	}
}
