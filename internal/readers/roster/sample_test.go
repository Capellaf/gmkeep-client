package roster

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/protocol"
)

// sampleLine is one message of testdata/ (see testdata/README.md).
type sampleLine struct {
	T      time.Time                  `json:"t"`
	Kind   string                     `json:"kind"`
	Code   uint16                     `json:"code"`
	Params map[string]json.RawMessage `json:"params"`
	Types  map[string]string          `json:"types"`
}

// loadSample rebuilds the messages of a testdata file with their original Go types.
func loadSample(t *testing.T, path string) []protocol.Message {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	kinds := map[string]protocol.Kind{"request": protocol.Request, "response": protocol.Response, "event": protocol.Event}
	var out []protocol.Message
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<22)
	for sc.Scan() {
		var l sampleLine
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		m := protocol.Message{Time: l.T, Kind: kinds[l.Kind], Code: l.Code, Params: map[byte]any{}}
		for k, raw := range l.Params {
			n, err := strconv.Atoi(k)
			if err != nil {
				t.Fatalf("%s: key %q", path, k)
			}
			m.Params[byte(n)] = typed(t, l.Types[k], raw)
		}
		out = append(out, m)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func typed(t *testing.T, typ string, raw json.RawMessage) any {
	t.Helper()
	dec := func(v any) {
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		if err := d.Decode(v); err != nil {
			t.Fatalf("%s %s: %v", typ, raw, err)
		}
	}
	switch typ {
	case "[]uint8":
		var s string
		dec(&s)
		b, err := hex.DecodeString(strings.TrimPrefix(s, "hex:"))
		if err != nil {
			t.Fatal(err)
		}
		return b
	case "[]int16":
		var v []int16
		dec(&v)
		return v
	case "[]int32":
		var v []int32
		dec(&v)
		return v
	case "[]int64":
		var v []int64
		dec(&v)
		return v
	case "[]float32":
		var v []float32
		dec(&v)
		return v
	case "[]float64":
		var v []float64
		dec(&v)
		return v
	case "[]bool":
		var v []bool
		dec(&v)
		return v
	case "[]string":
		var v []string
		dec(&v)
		return v
	case "string":
		var v string
		dec(&v)
		return v
	case "bool":
		var v bool
		dec(&v)
		return v
	}
	var v any
	dec(&v)
	n, ok := v.(json.Number)
	if !ok {
		return v
	}
	switch typ {
	case "uint8", "int16", "int32", "int64":
		i, err := n.Int64()
		if err != nil {
			t.Fatal(err)
		}
		switch typ {
		case "uint8":
			return byte(i)
		case "int16":
			return int16(i)
		case "int32":
			return int32(i)
		}
		return i
	case "float32":
		f, _ := n.Float64()
		return float32(f)
	}
	f, _ := n.Float64()
	return f
}
