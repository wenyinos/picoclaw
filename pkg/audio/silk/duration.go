package silk

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"time"
)

// Duration returns the duration of a Tencent/standard SILK stream by counting
// its 20 ms frames. It validates the header and frame lengths.
func Duration(data []byte) (time.Duration, error) {
	if len(data) == 0 {
		return 0, ErrInvalidAudio
	}
	reader := bytes.NewReader(data)
	first, err := reader.ReadByte()
	if err != nil {
		return 0, ErrInvalidAudio
	}
	switch first {
	case 0x02:
		header := make([]byte, 9)
		if _, err := io.ReadFull(reader, header); err != nil || string(header) != "#!SILK_V3" {
			return 0, ErrInvalidAudio
		}
	case '#':
		header := make([]byte, 8)
		if _, err := io.ReadFull(reader, header); err != nil || string(header) != "!SILK_V3" {
			return 0, ErrInvalidAudio
		}
	default:
		return 0, ErrInvalidAudio
	}

	frames := 0
	for {
		var size int16
		if err := binary.Read(reader, binary.LittleEndian, &size); err != nil {
			if err == io.EOF {
				break
			}
			return 0, fmt.Errorf("%w: read frame", ErrInvalidAudio)
		}
		if size < 0 {
			break
		}
		if size == 0 || int(size) > reader.Len() {
			return 0, fmt.Errorf("%w: invalid frame length %d", ErrInvalidAudio, size)
		}
		if _, err := io.CopyN(io.Discard, reader, int64(size)); err != nil {
			return 0, fmt.Errorf("%w: truncated frame", ErrInvalidAudio)
		}
		frames++
	}
	if frames == 0 {
		return 0, ErrInvalidAudio
	}
	return time.Duration(frames) * 20 * time.Millisecond, nil
}
