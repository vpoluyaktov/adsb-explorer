package modes

import (
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Kinds of message.
const (
	KindPosition       = "position"
	KindVelocity       = "velocity"
	KindIdentification = "identification"
	KindStatus         = "status"
	KindAllCall        = "all_call"
	KindAltitude       = "altitude"
	KindSquawk         = "squawk"
	KindAirToAir       = "air_to_air"
	KindOther          = "other"
)

// Kinds lists every kind.
var Kinds = []string{
	KindPosition, KindVelocity, KindIdentification, KindStatus, KindAllCall,
	KindAltitude, KindSquawk, KindAirToAir, KindOther,
}

// Field is a run of bits of a message.
type Field struct {
	Name string `json:"name"`
	// Bits are the first and last bit, counted from 1.
	Bits [2]int `json:"bits"`
	// Value is what the bits hold.
	Value string `json:"value"`
	// Text is what that means, in plain words.
	Text string `json:"text,omitempty"`
}

// Message is an explained message.
type Message struct {
	Hex string `json:"hex"`
	DF  int    `json:"df"`
	// TC is the type code of extended squitter messages.
	TC   *int   `json:"tc,omitempty"`
	ICAO string `json:"icao,omitempty"`
	// Kind is one of Kinds.
	Kind string `json:"kind"`
	Text string `json:"text"`
	// Emergency is "general", "radio_failure" or "hijack" when the message
	// reports one.
	Emergency string  `json:"emergency,omitempty"`
	Fields    []Field `json:"fields"`
}

// Position is the receiver position.
type Position struct{ Lat, Lon float64 }

// Context is what decoding needs beyond the message.
type Context struct {
	// Receiver resolves aircraft positions; nil leaves them undecoded.
	Receiver *Position
	// Known reports whether an aircraft is currently received. It confirms the
	// addresses that are mixed with the checksum.
	Known func(icao string) bool
}

// bits returns bits first to last of data, counted from 1; at most 64.
func bits(data []byte, first, last int) uint64 {
	var v uint64
	for i := first - 1; i < last; i++ {
		v = v<<1 | uint64(data[i/8]>>(7-i%8)&1)
	}
	return v
}

// crc is the Mode S remainder of data followed by 24 zero bits.
func crc(data []byte) uint32 {
	var r uint32
	for _, b := range data {
		r ^= uint32(b) << 16
		for range 8 {
			r <<= 1
			if r&0x1000000 != 0 {
				r ^= 0x1fff409
			}
		}
	}
	return r
}

// format is the downlink format. 24 to 31 share the first two bits and mean 24.
func format(data []byte) int { return min(int(data[0]>>3), 24) }

// valid reports whether the length matches the downlink format.
func valid(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	if format(data) >= 16 {
		return len(data) == 14
	}
	return len(data) == 7
}

// meaningful reports whether the ME field of a DF17/18 message has the ADS-B
// layout.
func adsb(data []byte) bool {
	cf := data[0] & 7
	return format(data) == 17 || cf == 0 || cf == 1 || cf == 6
}

// Kind classifies a message without explaining it.
func Kind(data []byte) string {
	if !valid(data) {
		return KindOther
	}
	switch format(data) {
	case 0, 16:
		return KindAirToAir
	case 4, 20:
		return KindAltitude
	case 5, 21:
		return KindSquawk
	case 11:
		return KindAllCall
	case 17, 18:
		if !adsb(data) {
			return KindOther
		}
		switch tc := data[4] >> 3; {
		case tc >= 1 && tc <= 4:
			return KindIdentification
		case tc == 19:
			return KindVelocity
		case tc <= 18 || tc >= 20 && tc <= 22:
			return KindPosition
		case tc == 28 || tc == 29 || tc == 31:
			return KindStatus
		}
	}
	return KindOther
}

// decoder collects the explanation of one message.
type decoder struct {
	data []byte
	ctx  Context
	m    *Message
}

func (d *decoder) bits(first, last int) uint64 { return bits(d.data, first, last) }

func (d *decoder) field(name string, first, last int, value, text string) {
	d.m.Fields = append(d.m.Fields, Field{Name: name, Bits: [2]int{first, last}, Value: value, Text: text})
}

// number adds a field whose value is shown in decimal.
func (d *decoder) number(name string, first, last int, text string) {
	d.field(name, first, last, strconv.FormatUint(d.bits(first, last), 10), text)
}

// flag adds a one bit field, described by what its value says.
func (d *decoder) flag(name string, bit int, zero, one string) {
	text := zero
	if d.bits(bit, bit) == 1 {
		text = one
	}
	d.number(name, bit, bit, text)
}

// hexadecimal adds a field, possibly longer than 64 bits, shown in hex.
func (d *decoder) hexadecimal(name string, first, last int, text string) {
	var out strings.Builder
	for start := first; start <= last; {
		// The first digit takes the bits left over.
		n := (last-start)%4 + 1
		fmt.Fprintf(&out, "%X", bits(d.data, start, start+n-1))
		start += n
	}
	d.field(name, first, last, out.String(), text)
}

// Decode explains a message. Every input yields a Message.
func Decode(data []byte, ctx Context) Message {
	m := Message{Hex: strings.ToUpper(hex.EncodeToString(data)), Kind: Kind(data), Fields: []Field{}}
	if !valid(data) {
		if len(data) > 0 {
			m.DF = format(data)
		}
		m.Text = "Message with an unexpected length"
		if len(data) > 0 {
			(&decoder{data: data, m: &m}).hexadecimal("Data", 1, 8*len(data), "")
		}
		return m
	}
	m.DF = format(data)
	d := &decoder{data: data, ctx: ctx, m: &m}
	switch m.DF {
	case 0, 16:
		d.airToAir()
	case 4, 5, 20, 21:
		d.surveillance()
	case 11:
		d.allCall()
	case 17, 18:
		d.extended()
	default:
		d.other()
	}
	return m
}

// address is the address that the checksum of a reply is mixed with. It is
// shown only for an aircraft that is currently received.
func (d *decoder) address() {
	n := len(d.data)
	last := bits(d.data, 8*n-23, 8*n)
	icao := fmt.Sprintf("%06x", crc(d.data[:n-3])^uint32(last))
	text := "Checksum mixed with the address; not an aircraft seen right now"
	if d.ctx.Known != nil && d.ctx.Known(icao) {
		d.m.ICAO = icao
		text = "Checksum mixed with the address " + strings.ToUpper(icao)
	}
	d.hexadecimal("Address and checksum", 8*n-23, 8*n, text)
}

func (d *decoder) other() {
	name := map[int]string{19: "Military message", 24: "Long data message"}[d.m.DF]
	if name == "" {
		name = fmt.Sprintf("Reserved type %d", d.m.DF)
	}
	d.m.Text = name + ", not decoded"
	n := 5
	if d.m.DF == 24 {
		n = 2
	}
	d.number("Format", 1, n, name)
	d.hexadecimal("Data", n+1, 8*len(d.data), "Not decoded")
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

// SignalDBFS converts a Beast signal byte to dB below full scale, or nil when
// unknown.
func SignalDBFS(signal byte) *float64 {
	if signal == 0 {
		return nil
	}
	v := round1(20 * math.Log10(float64(signal)/255))
	return &v
}
