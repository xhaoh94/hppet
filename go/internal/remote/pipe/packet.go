// Package pipe frames the private byte streams between the Android viewer
// and the separate TailRTC receiver. No passwords or registration data cross it.
package pipe

import (
	"encoding/binary"
	"errors"
	"io"
)

const (
	Offer byte = iota + 1
	Answer
	KeyFrame
	DeltaFrame
	Input
	Stats
	Refresh
)

type Packet struct {
	Kind byte
	Data []byte
}

type Counters struct {
	Packets, Lost, Bytes uint64
	RTT                  float64
}

func valid(kind byte, size int) bool {
	if size < 1 {
		return false
	}
	switch kind {
	case KeyFrame, DeltaFrame:
		return size <= 8<<20
	case Offer, Answer:
		return size <= 16384
	case Input, Stats:
		return size <= 512
	case Refresh:
		return size == 1
	}
	return false
}

var errFrame = errors.New("远程组件返回了无效的数据包")

func Read(r io.Reader) (Packet, error) {
	var h [5]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return Packet{}, err
	}
	n := int(binary.BigEndian.Uint32(h[1:]))
	if !valid(h[0], n) {
		return Packet{}, errFrame
	}
	p := Packet{h[0], make([]byte, n)}
	_, err := io.ReadFull(r, p.Data)
	return p, err
}

func Write(w io.Writer, kind byte, data []byte) error {
	if !valid(kind, len(data)) {
		return errFrame
	}
	var h [5]byte
	h[0] = kind
	binary.BigEndian.PutUint32(h[1:], uint32(len(data)))
	if _, err := w.Write(h[:]); err != nil {
		return err
	}
	_, err := w.Write(data)
	return err
}
