package silk

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"time"

	"github.com/hajimehoshi/go-mp3"
)

// EncodeMP3 decodes a 24 kHz MP3 and encodes it as Tencent SILK. The decoder
// always returns stereo, so the channels are mixed to mono before encoding.
func EncodeMP3(data []byte) (Result, error) {
	if !available {
		return Result{}, ErrUnsupported
	}
	if len(data) == 0 {
		return Result{}, ErrInvalidAudio
	}
	if len(data) > MaxMP3Bytes {
		return Result{}, fmt.Errorf("%w: MP3 is too large", ErrInvalidAudio)
	}
	decoder, err := mp3.NewDecoder(bytes.NewReader(data))
	if err != nil {
		return Result{}, fmt.Errorf("%w: decode MP3: %v", ErrInvalidAudio, err)
	}
	if decoder.SampleRate() != SampleRate {
		return Result{}, fmt.Errorf("%w: MP3 sample rate %d, want %d", ErrInvalidAudio, decoder.SampleRate(), SampleRate)
	}

	maxBytes := int64(MaxVoiceDuration/time.Second) * SampleRate * 2 * 2 // stereo bytes
	pcm, err := io.ReadAll(io.LimitReader(decoder, maxBytes+2))
	if err != nil {
		return Result{}, fmt.Errorf("%w: read MP3: %v", ErrInvalidAudio, err)
	}
	if int64(len(pcm)) > maxBytes {
		return Result{}, ErrTooLong
	}
	mono := make([]byte, len(pcm)/2)
	for i := 0; i+3 < len(pcm); i += 4 {
		left := int32(int16(binary.LittleEndian.Uint16(pcm[i:])))
		right := int32(int16(binary.LittleEndian.Uint16(pcm[i+2:])))
		binary.LittleEndian.PutUint16(mono[i/2:], uint16(int16((left+right)/2)))
	}
	if len(mono) == 0 {
		return Result{}, ErrInvalidAudio
	}
	encoded, err := encodePCM(mono)
	if err != nil {
		return Result{}, err
	}
	return Result{Data: encoded, Duration: time.Duration(len(mono)/2) * time.Second / SampleRate}, nil
}

// EncodePCM encodes 24 kHz, 16-bit mono PCM as Tencent SILK.
func EncodePCM(pcm []byte) (Result, error) {
	if !available {
		return Result{}, ErrUnsupported
	}
	if len(pcm) == 0 || len(pcm)%2 != 0 {
		return Result{}, ErrInvalidAudio
	}
	if time.Duration(len(pcm)/2)*time.Second/SampleRate > MaxVoiceDuration {
		return Result{}, ErrTooLong
	}
	encoded, err := encodePCM(pcm)
	if err != nil {
		return Result{}, err
	}
	return Result{Data: encoded, Duration: time.Duration(len(pcm)/2) * time.Second / SampleRate}, nil
}
