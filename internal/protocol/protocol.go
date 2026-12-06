// Package protocol turns recorded game packets into decoded Photon messages
// and defines the Reader interface every reading (chests, loot, meter) implements.
package protocol

import (
	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/codes"
	"github.com/Capellaf/gmkeep-client/internal/photon"

	"time"
)

// GamePort is the Photon port of Albion Online.
const GamePort = 5056

// Kind of a decoded message.
type Kind int

const (
	Request Kind = iota + 1
	Response
	Event
)

// Message is one decoded Photon request, response or event.
type Message struct {
	Time       time.Time
	Kind       Kind
	Code       uint16 // game code (operation or event), from param 253/252
	ReturnCode int16  // responses only
	Params     map[byte]any
}

// EventName returns the known name of an event message code.
func (m Message) EventName() string { return codes.EventName(m.Code) }

// OperationName returns the known name of a request/response message code.
func (m Message) OperationName() string { return codes.OperationName(m.Code) }

// Reader reads one kind of data from the decoded messages of a session and
// adds its part to the batch.
type Reader interface {
	// Mode is the session mode that turns this reader on (api.ModeChests or api.ModeZvZ).
	Mode() string
	// Handle receives every decoded message, in capture order.
	Handle(Message)
	// Contribute adds what the reader found to the batch.
	Contribute(*api.Batch)
}

// Decoder feeds raw packet payloads to a Photon parser and calls emit for
// each decoded message. It is not safe for concurrent use.
type Decoder struct {
	parser *photon.PhotonParser
	now    time.Time
}

// NewDecoder returns a decoder that calls emit for every message.
func NewDecoder(emit func(Message)) *Decoder {
	d := &Decoder{}
	d.parser = photon.NewPhotonParser(
		func(op byte, p map[byte]any) {
			emit(Message{Time: d.now, Kind: Request, Code: CodeOf(p, 253, op), Params: p})
		},
		func(op byte, rc int16, _ string, p map[byte]any) {
			emit(Message{Time: d.now, Kind: Response, Code: CodeOf(p, 253, op), ReturnCode: rc, Params: p})
		},
		func(ev byte, p map[byte]any) {
			emit(Message{Time: d.now, Kind: Event, Code: CodeOf(p, 252, ev), Params: p})
		},
	)
	return d
}

// Feed decodes one packet payload captured at ts. A malformed packet is
// skipped; its panic never escapes.
func (d *Decoder) Feed(ts time.Time, payload []byte) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	d.now = ts
	return d.parser.ReceivePacket(payload)
}

// CodeOf reads the game code Albion puts in a Photon parameter, falling back
// to the Photon code.
func CodeOf(p map[byte]any, key byte, fallback byte) uint16 {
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
