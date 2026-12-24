// Package modestest builds synthetic Mode S messages and serves them like the
// decoder's Beast port.
package modestest

import (
	"encoding/hex"
	"math"
	"net"
	"sync"

	"adsb-explorer/internal/modes"
)

// Builder writes the bits of a message.
type Builder []byte

// Short and Long return empty messages of the given format.
func Short(df int) Builder { return Builder(make([]byte, 7)).Set(1, 5, uint64(df)) }

// Long returns an empty 112 bit message.
func Long(df int) Builder { return Builder(make([]byte, 14)).Set(1, 5, uint64(df)) }

// Set writes v into bits first to last, counted from 1.
func (b Builder) Set(first, last int, v uint64) Builder {
	for i := last - 1; i >= first-1; i-- {
		b[i/8] = b[i/8]&^(1<<(7-i%8)) | byte(v&1)<<(7-i%8)
		v >>= 1
	}
	return b
}

// Seal writes the checksum, mixed with address, into the last 24 bits.
func (b Builder) Seal(address uint32) []byte {
	n := len(b)
	var r uint32
	for _, c := range b[:n-3] {
		r ^= uint32(c) << 16
		for range 8 {
			r <<= 1
			if r&0x1000000 != 0 {
				r ^= 0x1fff409
			}
		}
	}
	return b.Set(8*n-23, 8*n, uint64(r^address))
}

// Position writes the compact position fields of an airborne position.
func (b Builder) Position(lat, lon float64, odd int) Builder {
	mod := func(a, m float64) float64 { return a - m*math.Floor(a/m) }
	dlat := 360 / float64(60-odd)
	y := math.Floor(131072*mod(lat, dlat)/dlat + 0.5)
	rlat := dlat * (y/131072 + math.Floor(lat/dlat))
	dlon := 360 / float64(max(modes.NL(rlat)-odd, 1))
	x := math.Floor(131072*mod(lon, dlon)/dlon + 0.5)
	return b.Set(54, 54, uint64(odd)).Set(55, 71, uint64(y)%131072).Set(72, 88, uint64(x)%131072)
}

// Addresses of the two synthetic aircraft.
const (
	First  = 0xabc123
	Second = 0xdef456
)

// Samples returns messages of every kind, from two aircraft near latitude 10,
// longitude 20.
func Samples() [][]byte {
	es := func(address uint64, tc int) Builder {
		return Long(17).Set(6, 8, 5).Set(9, 32, address).Set(33, 37, uint64(tc))
	}
	// Altitude in 25 ft steps with the Q bit: 12 and 13 bit codes.
	ac12 := func(feet int) uint64 { n := uint64((feet + 1000) / 25); return n>>4<<5 | 1<<4 | n&15 }
	ac13 := func(feet int) uint64 { v := ac12(feet); return v>>6<<7 | v&63 }

	name := es(First, 4).Set(38, 40, 3)
	for i, c := range "TEST123 " {
		code := uint64(c)
		if c >= 'A' && c <= 'Z' {
			code = uint64(c - 'A' + 1)
		}
		name.Set(41+6*i, 46+6*i, code)
	}
	// 250 kt east, 250 kt south, climbing 640 ft/min.
	velocity := es(First, 19).Set(38, 40, 1).Set(47, 56, 251).Set(57, 57, 1).Set(58, 67, 251).Set(70, 78, 11)
	ground := Long(17).Set(6, 8, 4).Set(9, 32, Second).Set(33, 37, 7).Set(38, 44, 20).Set(45, 45, 1).Set(46, 52, 32)
	emergency := es(Second, 28).Set(38, 40, 1).Set(41, 43, 1).Set(44, 56, 0x0aaa)
	return [][]byte{
		es(First, 11).Set(41, 52, ac12(12000)).Position(10.2, 20.3, 0).Seal(0),
		es(First, 11).Set(41, 52, ac12(12025)).Position(10.201, 20.301, 1).Seal(0),
		velocity.Seal(0),
		name.Seal(0),
		ground.Seal(0),
		emergency.Seal(0),
		es(First, 31).Set(73, 75, 2).Seal(0),
		es(First, 29).Set(38, 40, 1).Seal(0),
		es(First, 24).Seal(0),
		Short(11).Set(6, 8, 5).Set(9, 32, First).Seal(0),
		Short(4).Set(20, 32, ac13(12000)).Seal(First),
		Long(20).Set(20, 32, ac13(12000)).Set(33, 88, 0x10020304050607).Seal(First),
		// Squawk 1200.
		Short(5).Set(20, 32, 0x0808).Seal(Second),
		Long(21).Set(20, 32, 0x0808).Set(33, 88, 0x20000000000000).Seal(Second),
		Short(0).Set(20, 32, ac13(12000)).Seal(First),
		Long(16).Set(20, 32, ac13(12000)).Seal(First),
		// An aircraft that is not known: no address is shown.
		Short(4).Set(20, 32, ac13(3000)).Seal(0x123456),
		Long(24).Seal(0),
	}
}

// Beast encodes one message as a Beast frame.
func Beast(data []byte, signal byte) []byte {
	typ := byte('2')
	if len(data) == 14 {
		typ = '3'
	}
	out := []byte{0x1a, typ}
	for _, c := range append([]byte{0, 0, 0, 0, 0, 1, signal}, data...) {
		out = append(out, c)
		if c == 0x1a {
			out = append(out, c)
		}
	}
	return out
}

// Decoded returns the bytes of a message written in hex.
func Decoded(s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return b
}

// Server is a fake Beast port.
type Server struct {
	listener net.Listener

	mu    sync.Mutex
	conns map[net.Conn]bool
}

// Listen starts a Server on a free local port.
func Listen() (*Server, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &Server{listener: l, conns: make(map[net.Conn]bool)}
	go s.accept()
	return s, nil
}

func (s *Server) accept() {
	for {
		c, err := s.listener.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		s.conns[c] = true
		s.mu.Unlock()
		go func() {
			// Nothing is expected; a read fails when the client leaves.
			_, _ = c.Read(make([]byte, 1))
			s.drop(c)
		}()
	}
}

func (s *Server) drop(c net.Conn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conns[c] {
		delete(s.conns, c)
		_ = c.Close()
	}
}

// Address is host:port.
func (s *Server) Address() string { return s.listener.Addr().String() }

// Clients is the number of connections.
func (s *Server) Clients() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.conns)
}

// Send writes bytes to every client.
func (s *Server) Send(data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.conns {
		if _, err := c.Write(data); err != nil {
			delete(s.conns, c)
			_ = c.Close()
		}
	}
}

// Close stops the server and drops its clients.
func (s *Server) Close() {
	_ = s.listener.Close()
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.conns {
		delete(s.conns, c)
		_ = c.Close()
	}
}
