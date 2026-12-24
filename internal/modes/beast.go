// Package modes reads the decoder's Beast stream and explains Mode S messages.
//
// References: "The 1090 Megahertz Riddle" (mode-s.org) and ICAO Annex 10.
package modes

import (
	"bufio"
	"io"
)

const escape = 0x1a

// Frame is one Mode S message as received.
type Frame struct {
	// Data is 7 or 14 bytes.
	Data []byte
	// Signal is the amplitude as a fraction of full scale times 255, 0 when
	// unknown.
	Signal byte
}

// payload lengths by frame type: time stamp 6, signal 1, message.
var beastLengths = map[byte]int{'1': 9, '2': 14, '3': 21}

// Reader splits a Beast stream into Mode S frames. Mode A/C frames, which the
// decoder also uses as a heartbeat, and unknown bytes are skipped.
type Reader struct {
	r *bufio.Reader
	// typ is the type of a frame whose start was already read.
	typ byte
}

// NewReader returns a Reader.
func NewReader(r io.Reader) *Reader { return &Reader{r: bufio.NewReader(r)} }

// Next returns the next frame, or the error of the underlying reader.
func (b *Reader) Next() (Frame, error) {
	for {
		typ, err := b.start()
		if err != nil {
			return Frame{}, err
		}
		n := beastLengths[typ]
		if n == 0 {
			continue
		}
		payload, ok, err := b.payload(n)
		if err != nil {
			return Frame{}, err
		}
		if ok && typ != '1' {
			return Frame{Signal: payload[6], Data: payload[7:]}, nil
		}
	}
}

// start skips to the next frame and returns its type.
func (b *Reader) start() (byte, error) {
	if typ := b.typ; typ != 0 {
		b.typ = 0
		return typ, nil
	}
	for {
		c, err := b.r.ReadByte()
		if err != nil {
			return 0, err
		}
		if c != escape {
			continue
		}
		if c, err = b.r.ReadByte(); err != nil {
			return 0, err
		}
		// A doubled escape is data of a frame whose start was missed.
		if c != escape {
			return c, nil
		}
	}
}

// payload reads n bytes, undoubling escapes. ok is false when another frame
// started first, which is then the next one.
func (b *Reader) payload(n int) (out []byte, ok bool, err error) {
	out = make([]byte, 0, n)
	for len(out) < n {
		c, err := b.r.ReadByte()
		if err != nil {
			return nil, false, err
		}
		if c == escape {
			next, err := b.r.ReadByte()
			if err != nil {
				return nil, false, err
			}
			if next != escape {
				b.typ = next
				return nil, false, nil
			}
		}
		out = append(out, c)
	}
	return out, true, nil
}
