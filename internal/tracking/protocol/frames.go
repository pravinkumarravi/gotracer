package protocol

import (
	"bytes"
	"encoding/binary"
	"fmt"
)

// LineFrameDecoder splits ASCII protocols on '\n' (stripping optional '\r').
type LineFrameDecoder struct {
	MaxBytes int
}

func NewLineFrameDecoder(maxBytes int) *LineFrameDecoder {
	return &LineFrameDecoder{MaxBytes: maxBytes}
}

func (d *LineFrameDecoder) ExtractFrame(buf []byte) ([]byte, int, error) {
	idx := bytes.IndexByte(buf, '\n')
	if idx < 0 {
		if d.MaxBytes > 0 && len(buf) > d.MaxBytes {
			return nil, 0, ErrFrameTooLarge
		}
		return nil, 0, nil
	}
	if d.MaxBytes > 0 && idx > d.MaxBytes {
		return nil, 0, ErrFrameTooLarge
	}
	line := buf[:idx]
	if len(line) > 0 && line[len(line)-1] == '\r' {
		line = line[:len(line)-1]
	}
	out := make([]byte, len(line))
	copy(out, line)
	return out, idx + 1, nil
}

// DelimiterFrameDecoder extracts frames bounded by StartSeq and EndSeq.
type DelimiterFrameDecoder struct {
	StartSeq         []byte
	EndSeq           []byte
	MaxBytes         int
	DropLeadingNoise bool
	MaxNoiseBytes    int
}

func (d *DelimiterFrameDecoder) ExtractFrame(buf []byte) ([]byte, int, error) {
	if len(d.EndSeq) == 0 {
		return nil, 0, ErrInvalidFrame
	}

	startIdx := 0
	if len(d.StartSeq) > 0 {
		pos := bytes.Index(buf, d.StartSeq)
		if pos < 0 {
			if !d.DropLeadingNoise {
				if len(buf) >= len(d.StartSeq) {
					return nil, 0, ErrInvalidFrame
				}
				return nil, 0, nil
			}
			if d.MaxNoiseBytes > 0 && len(buf) > d.MaxNoiseBytes {
				return nil, 0, ErrInvalidFrame
			}
			return nil, 0, nil
		}
		if pos > 0 {
			if !d.DropLeadingNoise {
				return nil, 0, ErrInvalidFrame
			}
			if d.MaxNoiseBytes > 0 && pos > d.MaxNoiseBytes {
				return nil, 0, ErrInvalidFrame
			}
			startIdx = pos
		}
	}

	searchFrom := startIdx + len(d.StartSeq)
	relEnd := bytes.Index(buf[searchFrom:], d.EndSeq)
	if relEnd < 0 {
		if d.MaxBytes > 0 && len(buf)-startIdx > d.MaxBytes {
			return nil, 0, ErrFrameTooLarge
		}
		return nil, 0, nil
	}

	endIdx := searchFrom + relEnd + len(d.EndSeq)
	frameLen := endIdx - startIdx
	if d.MaxBytes > 0 && frameLen > d.MaxBytes {
		return nil, 0, ErrFrameTooLarge
	}

	out := make([]byte, frameLen)
	copy(out, buf[startIdx:endIdx])
	return out, endIdx, nil
}

// LengthPrefixFrameDecoder extracts big-endian uint16 or uint32 length-prefixed frames.
// Total frame bytes = HeaderOverhead + declared length.
type LengthPrefixFrameDecoder struct {
	LengthOffset   int
	LengthBytes    int // 2 or 4
	HeaderOverhead int
	MaxBytes       int
}

func (d *LengthPrefixFrameDecoder) ExtractFrame(buf []byte) ([]byte, int, error) {
	if d.LengthBytes != 2 && d.LengthBytes != 4 {
		return nil, 0, fmt.Errorf("%w: length bytes must be 2 or 4", ErrInvalidFrame)
	}
	minHeader := d.LengthOffset + d.LengthBytes
	if len(buf) < minHeader {
		return nil, 0, nil
	}

	var dataLen uint64
	if d.LengthBytes == 2 {
		dataLen = uint64(binary.BigEndian.Uint16(buf[d.LengthOffset : d.LengthOffset+2]))
	} else {
		dataLen = uint64(binary.BigEndian.Uint32(buf[d.LengthOffset : d.LengthOffset+4]))
	}

	totalLen := uint64(d.HeaderOverhead) + dataLen
	if totalLen < uint64(minHeader) {
		return nil, 0, ErrInvalidFrame
	}
	if d.MaxBytes > 0 && totalLen > uint64(d.MaxBytes) {
		return nil, 0, ErrFrameTooLarge
	}
	if uint64(len(buf)) < totalLen {
		return nil, 0, nil
	}

	out := make([]byte, totalLen)
	copy(out, buf[:totalLen])
	return out, int(totalLen), nil
}
