package matroska

import (
	"bytes"
	"encoding/binary"
	"testing"
)

var randomAccessCases = []struct {
	name  string
	sei   int
	slice byte
	want  bool
}{
	{"idr", 16, avcIDR, true},
	{"recovery point", 16, avcSlice, false},
	{"idr behind a large sei", 3 * blockPeek, avcIDR, true},
	{"recovery point behind a large sei", 3 * blockPeek, avcSlice, false},
}

func TestStartsCleanly(t *testing.T) {
	for _, c := range randomAccessCases {
		t.Run(c.name, startsCleanly(c.sei, c.slice, c.want))
	}
}

func startsCleanly(sei int, slice byte, want bool) func(*testing.T) {
	return func(t *testing.T) {
		t.Helper()
		timestamp := []byte{0xE7, 0x81, 0x00}
		file := element(idCluster, append(timestamp, element(idSimpleBlock, block(sei, slice))...))
		s := &segment{
			r:       newReader(bytes.NewReader(file)),
			codec:   codecAVC,
			private: []byte{1, 0x64, 0, 0x29, 0xFF},
		}

		clean, err := s.startsCleanly(cue{relative: uint64(len(timestamp)), video: true})
		if err != nil || clean != want {
			t.Errorf("startsCleanly = %v, %v, want %v", clean, err, want)
		}
	}
}

func block(sei int, slice byte) []byte {
	frame := []byte{0x81, 0, 0, 0x80}
	frame = append(frame, nal(append([]byte{6}, make([]byte, sei)...))...)

	return append(frame, nal([]byte{slice, 0x88, 0x84, 0x00})...)
}

func nal(payload []byte) []byte {
	return append(binary.BigEndian.AppendUint32(nil, uint32(len(payload))), payload...)
}

func element(id uint32, body []byte) []byte {
	head := bytes.TrimLeft(binary.BigEndian.AppendUint32(nil, id), "\x00")
	size := binary.BigEndian.AppendUint64(nil, uint64(len(body)))
	size[0] = 0x01

	return append(append(head, size...), body...)
}
