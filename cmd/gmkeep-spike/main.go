// Command gmkeep-spike passively records the Albion Online network traffic
// (Photon, port 5056) to files, so the chest events can be mapped after a
// game patch. It only reads packets: it never sends, changes or injects anything.
package main

import (
	"bufio"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/capture"
	"github.com/Capellaf/gmkeep-client/internal/codes"
	"github.com/Capellaf/gmkeep-client/internal/photon"
)

const gamePort = 5056

// chestHints mark lines worth echoing to the console while recording.
var chestHints = []string{"Container", "Chest", "Vault", "Bank", "SimpleItem", "EquipmentItem", "FurnitureItem"}

type recorder struct {
	mu       sync.Mutex
	readable *bufio.Writer
	raw      *bufio.Writer
	verbose  bool
	packets  atomic.Int64
	messages atomic.Int64
	chest    atomic.Int64
	errors   atomic.Int64
}

type line struct {
	Time       string            `json:"t"`
	Kind       string            `json:"kind"`
	Code       uint16            `json:"code"`
	Name       string            `json:"name,omitempty"`
	PhotonCode byte              `json:"photonCode,omitempty"`
	ReturnCode int16             `json:"returnCode,omitempty"`
	Debug      string            `json:"debug,omitempty"`
	Note       string            `json:"note,omitempty"`
	Params     map[string]any    `json:"params,omitempty"`
	Types      map[string]string `json:"types,omitempty"`
}

func main() {
	outDir := flag.String("out", "", "folder for the capture files (default: next to the .exe)")
	all := flag.Bool("all", false, "also write high-frequency events (movement, health) to the readable log")
	verbose := flag.Bool("v", false, "echo every message to the console")
	method := flag.String("captura", "auto", "capture method: auto (native socket, then Npcap), socket or npcap")
	flag.Parse()

	if *method != "npcap" && !capture.IsAdmin() {
		fmt.Println("A captura nativa precisa de administrador. Pedindo permissão ao Windows...")
		if err := capture.RelaunchElevated(); err == nil {
			return
		}
		fmt.Println("Sem permissão de administrador: vou tentar pelo Npcap.")
		*method = "npcap"
	}

	dir := *outDir
	if dir == "" {
		if exe, err := os.Executable(); err == nil {
			dir = filepath.Dir(exe)
		} else {
			dir = "."
		}
	}
	stamp := time.Now().Format("20060102-150405")
	readablePath := filepath.Join(dir, "gmkeep-spike-"+stamp+".jsonl")
	rawPath := filepath.Join(dir, "gmkeep-spike-"+stamp+".raw.jsonl")

	rf, err := os.Create(readablePath)
	exitOn(err, "Não consegui criar o arquivo de captura")
	defer rf.Close()
	wf, err := os.Create(rawPath)
	exitOn(err, "Não consegui criar o arquivo bruto")
	defer wf.Close()

	rec := &recorder{readable: bufio.NewWriterSize(rf, 1<<20), raw: bufio.NewWriterSize(wf, 1<<20), verbose: *verbose}
	defer rec.flush()

	capture.OnError = func(err error) {
		rec.errors.Add(1)
		rec.write(line{Kind: "capture-error", Debug: err.Error()}, true)
		msg := err.Error()
		if i := strings.IndexByte(msg, '\n'); i > 0 {
			msg = msg[:i]
		}
		fmt.Println("  ! Erro na captura (a gravação continua):", msg)
	}
	sources, err := openCapture(*method, rec, *all)
	if err != nil {
		fmt.Println("Não consegui iniciar a captura:", err)
		if errors.Is(err, capture.ErrNoNpcap) {
			fmt.Println("Rode como administrador (captura nativa) ou instale o Npcap: https://npcap.com")
		}
		waitEnter()
		os.Exit(1)
	}

	fmt.Println("GMKeep spike: gravando o tráfego do Albion (só leitura).")
	fmt.Printf("Captura: %s em %d placa(s)\n", sources[0].Method, len(sources))
	for _, src := range sources {
		fmt.Println("  -", src.Name)
	}
	fmt.Printf("Arquivos:\n  %s\n  %s\n\n", readablePath, rawPath)
	rec.write(line{Kind: "capture", Note: fmt.Sprintf("%s %d", sources[0].Method, len(sources))}, true)
	fmt.Println("Antes de cada ação, escreva aqui o que vai fazer e tecle Enter (ex.: \"abrindo baú do HO\").")
	fmt.Println("Para terminar, escreva sair e tecle Enter (ou feche com Ctrl+C).")
	fmt.Println()

	done := make(chan struct{})
	go func() {
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			text := strings.TrimSpace(sc.Text())
			if strings.EqualFold(text, "sair") {
				break
			}
			if text != "" {
				rec.write(line{Kind: "note", Note: text}, true)
				fmt.Println("  ✓ marcado")
			}
		}
		close(done)
	}()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)

	started := time.Now()
	var lastPackets int64
	idle := 0
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-done:
			rec.finish(readablePath)
			return
		case <-sig:
			rec.finish(readablePath)
			return
		case <-tick.C:
			rec.flush()
			now := rec.packets.Load()
			if now > 0 && now == lastPackets {
				idle++
				if idle == 4 {
					fmt.Println("  ! Nenhum pacote do jogo há 1 minuto. Se o jogo está aberto e você está jogando, anote aqui o que aconteceu.")
					rec.write(line{Kind: "capture-idle", Note: "no packets for 1 minute"}, true)
				}
			} else {
				idle = 0
			}
			lastPackets = now
			if rec.packets.Load() == 0 && time.Since(started) > time.Minute {
				fmt.Println("  ! Nenhum pacote do jogo até agora. Com o Albion aberto, feche e rode de novo com a outra captura")
				fmt.Println("    (gmkeep-spike.exe -captura=npcap, ou -captura=socket). Se o Firewall perguntar, permita.")
			}
			fmt.Printf("  … pacotes %d · mensagens %d · ligadas a baú/itens %d\n", rec.packets.Load(), rec.messages.Load(), rec.chest.Load())
		}
	}
}

func (r *recorder) finish(path string) {
	r.flush()
	fmt.Printf("\nPronto. Mensagens gravadas: %d (ligadas a baú/itens: %d).\n", r.messages.Load(), r.chest.Load())
	fmt.Println("Mande os dois arquivos .jsonl desta pasta:", filepath.Dir(path))
	waitEnter()
}

func openCapture(method string, r *recorder, all bool) ([]capture.Source, error) {
	newHandler := func() capture.Handler { return r.handler(all) }
	switch method {
	case "socket":
		return capture.OpenRawSocket(gamePort, newHandler)
	case "npcap":
		return capture.OpenNpcap(gamePort, newHandler)
	}
	sources, err := capture.OpenRawSocket(gamePort, newHandler)
	if err == nil {
		return sources, nil
	}
	fmt.Printf("Captura nativa indisponível (%v); tentando o Npcap.\n", err)
	return capture.OpenNpcap(gamePort, newHandler)
}

// handler returns a capture handler with its own Photon parser.
func (r *recorder) handler(all bool) capture.Handler {
	parser := photon.NewPhotonParser(
		func(op byte, p map[byte]any) {
			code := codeOf(p, 253, op)
			if !all && codes.IsNoisyOperation(code) {
				return
			}
			r.write(line{Kind: "request", Code: code, Name: codes.OperationName(code), PhotonCode: op, Params: sanitizeParams(p), Types: typesOf(p)}, false)
		},
		func(op byte, rc int16, dbg string, p map[byte]any) {
			code := codeOf(p, 253, op)
			if !all && codes.IsNoisyOperation(code) {
				return
			}
			r.write(line{Kind: "response", Code: code, Name: codes.OperationName(code), PhotonCode: op, ReturnCode: rc, Debug: dbg, Params: sanitizeParams(p), Types: typesOf(p)}, false)
		},
		func(ev byte, p map[byte]any) {
			code := codeOf(p, 252, ev)
			if !all && codes.IsNoisyEvent(code) {
				return
			}
			r.write(line{Kind: "event", Code: code, Name: codes.EventName(code), PhotonCode: ev, Params: sanitizeParams(p), Types: typesOf(p)}, false)
		},
	)
	parser.OnEncrypted = func() { r.write(line{Kind: "encrypted"}, false) }
	var mu sync.Mutex
	return func(ts time.Time, from string, payload []byte) {
		r.packets.Add(1)
		r.writeRaw(ts, from, payload)
		mu.Lock()
		defer mu.Unlock() // a recovered parser panic must not leave the parser locked
		parser.ReceivePacket(payload)
	}
}

func (r *recorder) write(l line, force bool) {
	l.Time = time.Now().Format(time.RFC3339Nano)
	b, err := json.Marshal(l)
	if err != nil {
		b, _ = json.Marshal(line{Time: l.Time, Kind: "marshal-error", Code: l.Code, Name: l.Name, Debug: err.Error()})
	}
	isChest := l.Kind != "note" && hasChestHint(l.Name)
	r.mu.Lock()
	r.readable.Write(b)
	r.readable.WriteByte('\n')
	r.mu.Unlock()
	if l.Kind == "note" {
		return
	}
	r.messages.Add(1)
	if isChest {
		r.chest.Add(1)
	}
	if r.verbose || (isChest && !force) {
		fmt.Printf("  [%s] %s (%d)\n", l.Kind, l.Name, l.Code)
	}
}

func (r *recorder) writeRaw(ts time.Time, from string, payload []byte) {
	b, _ := json.Marshal(map[string]string{"t": ts.Format(time.RFC3339Nano), "from": from, "b64": base64.StdEncoding.EncodeToString(payload)})
	r.mu.Lock()
	r.raw.Write(b)
	r.raw.WriteByte('\n')
	r.mu.Unlock()
}

func (r *recorder) flush() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.readable.Flush()
	r.raw.Flush()
}

func codeOf(p map[byte]any, key byte, fallback byte) uint16 {
	switch v := p[key].(type) {
	case int16:
		return uint16(v)
	case uint16:
		return v
	case int32:
		return uint16(v)
	case int64:
		return uint16(v)
	case byte:
		return uint16(v)
	}
	return uint16(fallback)
}

func hasChestHint(name string) bool {
	for _, h := range chestHints {
		if strings.Contains(name, h) {
			return true
		}
	}
	return false
}

func sanitizeParams(p map[byte]any) map[string]any {
	out := make(map[string]any, len(p))
	for k, v := range p {
		out[fmt.Sprint(k)] = sanitize(v, 0)
	}
	return out
}

func typesOf(p map[byte]any) map[string]string {
	out := make(map[string]string, len(p))
	keys := make([]int, 0, len(p))
	for k := range p {
		keys = append(keys, int(k))
	}
	sort.Ints(keys)
	for _, k := range keys {
		out[fmt.Sprint(k)] = fmt.Sprintf("%T", p[byte(k)])
	}
	return out
}

// sanitize turns Photon values into JSON-safe values: maps with non-string
// keys get string keys, byte slices become hex, and NaN/Inf become strings.
func sanitize(v any, depth int) any {
	if depth > 12 || v == nil {
		return v
	}
	switch t := v.(type) {
	case []byte:
		return "hex:" + hex.EncodeToString(t)
	case map[any]any:
		m := make(map[string]any, len(t))
		for k, val := range t {
			m[fmt.Sprint(k)] = sanitize(val, depth+1)
		}
		return m
	case map[byte]any:
		m := make(map[string]any, len(t))
		for k, val := range t {
			m[fmt.Sprint(k)] = sanitize(val, depth+1)
		}
		return m
	case float32, float64:
		s := fmt.Sprint(t)
		if s == "NaN" || strings.Contains(s, "Inf") {
			return s
		}
		return t
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Slice, reflect.Array:
		out := make([]any, rv.Len())
		for i := range out {
			out[i] = sanitize(rv.Index(i).Interface(), depth+1)
		}
		return out
	case reflect.Map:
		m := make(map[string]any, rv.Len())
		for _, k := range rv.MapKeys() {
			m[fmt.Sprint(k.Interface())] = sanitize(rv.MapIndex(k).Interface(), depth+1)
		}
		return m
	case reflect.Struct, reflect.Ptr:
		return fmt.Sprintf("%T:%+v", v, v)
	}
	return v
}

func exitOn(err error, msg string) {
	if err != nil {
		fmt.Println(msg+":", err)
		waitEnter()
		os.Exit(1)
	}
}

func waitEnter() {
	fmt.Println("Tecle Enter para fechar.")
	bufio.NewReader(os.Stdin).ReadString('\n')
}
