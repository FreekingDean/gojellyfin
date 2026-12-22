package matroska

import (
	"bytes"
	"errors"
	"io"
)

const (
	idBlockGroup  = 0xA0
	idBlock       = 0xA1
	idSimpleBlock = 0xA3
	codecAVC      = "V_MPEG4/ISO/AVC"
	codecHEVC     = "V_MPEGH/ISO/HEVC"
	headerPeek    = 16
	blockPeek     = 16 * 1024
	blockGrowth   = 8
	blockLimit    = 8 << 20
	lacingFlags   = 0x06
	avcIDR        = 5
	avcSlice      = 1
	hevcFirstIRAP = 16
	hevcLastIRAP  = 21
	hevcFirstNon  = 32
)

type cue struct {
	time     uint64
	cluster  uint64
	relative uint64
	video    bool
}

func (s *segment) startsCleanly(at cue) (bool, error) {
	lengthSize := s.lengthSize()
	if lengthSize == 0 || at.relative == 0 {
		return true, nil
	}

	head, err := s.r.peek(s.start+int64(at.cluster), headerPeek)
	if err != nil {
		return false, err
	}
	cluster, err := newReader(bytes.NewReader(head)).header()
	if err != nil {
		return true, nil
	}

	offset := s.start + int64(at.cluster) + (cluster.data - cluster.offset) + int64(at.relative)
	for size := blockPeek; ; size *= blockGrowth {
		block, err := s.r.peek(offset, size)
		if err != nil {
			return false, err
		}
		frame, whole, ok := frameData(block)
		if !ok {
			return true, nil
		}
		if clean, decided := random(frame, s.codec, lengthSize); decided {
			return clean, nil
		}
		if whole || len(block) < size || size >= blockLimit {
			return true, nil
		}
	}
}

func (s *segment) lengthSize() int {
	switch {
	case s.codec == codecAVC && len(s.private) > 4:
		return int(s.private[4]&3) + 1
	case s.codec == codecHEVC && len(s.private) > 21:
		return int(s.private[21]&3) + 1
	default:
		return 0
	}
}

func frameData(block []byte) ([]byte, bool, bool) {
	r := newReader(bytes.NewReader(block))
	element, err := r.header()
	if err != nil {
		return nil, false, false
	}
	if element.id == idBlockGroup {
		element, err = firstBlock(r, element)
		if err != nil {
			return nil, false, false
		}
	}
	if element.id != idSimpleBlock && element.id != idBlock {
		return nil, false, false
	}
	if _, _, err := r.vint(false); err != nil {
		return nil, false, false
	}
	at := int(r.at) + 3
	if at > len(block) || block[at-1]&lacingFlags != 0 {
		return nil, false, false
	}
	whole := element.sized() && element.end() <= int64(len(block))
	if whole {
		block = block[:element.end()]
	}

	return block[at:], whole, true
}

func firstBlock(r *reader, group header) (header, error) {
	errFound := errors.New("found")
	var block header
	err := r.children(group, func(child header) error {
		if child.id == idBlock {
			block = child

			return errFound
		}

		return nil
	})
	if errors.Is(err, errFound) {
		return block, nil
	}

	return header{}, errors.Join(err, errMalformed)
}

func random(frame []byte, codec string, lengthSize int) (bool, bool) {
	for len(frame) > lengthSize {
		var size uint64
		for _, b := range frame[:lengthSize] {
			size = size<<8 | uint64(b)
		}
		if clean, decided := randomAccess(frame[lengthSize], codec); decided {
			return clean, true
		}
		if size > uint64(len(frame)-lengthSize) {
			return false, false
		}
		frame = frame[lengthSize+int(size):]
	}

	return false, false
}

func randomAccess(nal byte, codec string) (bool, bool) {
	if codec == codecHEVC {
		kind := nal >> 1 & 0x3f
		if kind >= hevcFirstNon {
			return false, false
		}

		return kind >= hevcFirstIRAP && kind <= hevcLastIRAP, true
	}

	switch nal & 0x1f {
	case avcIDR:
		return true, true
	case avcSlice:
		return false, true
	default:
		return false, false
	}
}

func (r *reader) peek(offset int64, n int) ([]byte, error) {
	if _, err := r.file.Seek(offset, io.SeekStart); err != nil {
		return nil, err
	}
	r.at = -1
	buf := make([]byte, n)
	read, err := io.ReadFull(r.file, buf)
	if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
		err = nil
	}

	return buf[:read], err
}
