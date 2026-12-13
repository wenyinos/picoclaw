// Package silk provides a CGO-free SILK encoder for Tencent voice messages.
//
// The encoder is intentionally limited to 24 kHz, 16-bit mono PCM. Callers
// must fall back to a normal file when Available is false, when the input is
// not 24 kHz, or when the clip exceeds MaxVoiceDuration.
package silk

import (
	"errors"
	"time"
)

const (
	// MaxVoiceDuration is the hard platform limit for QQ and WeChat voice
	// bubbles. Configuration may only lower this value.
	MaxVoiceDuration = 60 * time.Second
	// SampleRate is the only input rate accepted by the first release.
	SampleRate = 24000
	// MaxMP3Bytes bounds decoding work before duration validation.
	MaxMP3Bytes = 16 << 20
)

var (
	ErrUnsupported  = errors.New("silk: encoder unavailable on this build")
	ErrTooLong      = errors.New("silk: voice exceeds 60 seconds")
	ErrInvalidAudio = errors.New("silk: invalid audio")
)

// Result is one encoded SILK attachment.
type Result struct {
	Data     []byte
	Duration time.Duration
}

// Available reports whether this build can encode SILK.
func Available() bool {
	return available
}
