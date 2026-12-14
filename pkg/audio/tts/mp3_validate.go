package tts

import (
	"bytes"
	"encoding/binary"
	"fmt"
)

const (
	mp3VersionMPEG1  = 1
	mp3VersionMPEG2  = 2
	mp3VersionMPEG25 = 25

	mp3LayerIII = 3
)

var (
	mpeg1Layer3Bitrates = [16]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}
	mpeg2Layer3Bitrates = [16]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0}
	mpegSampleRates     = [3]int{44100, 48000, 32000}
)

type mp3FrameHeader struct {
	version     int
	layer       int
	bitrate     int
	sampleRate  int
	padding     int
	channelMode int
	frameLen    int
	samples     int64
}

func invalidMP3(format string, args ...any) error {
	detail := fmt.Sprintf(format, args...)
	return fmt.Errorf("TTS audio is not a valid MP3: %s", detail)
}

// skipID3v2 returns the byte offset immediately after an ID3v2 header/tag.
// It validates the synchsafe size and footer boundary so a forged or
// truncated tag cannot hide arbitrary trailing bytes.
func skipID3v2(data []byte) (int, error) {
	if len(data) < 3 || !bytes.Equal(data[:3], []byte("ID3")) {
		return 0, nil
	}
	if len(data) < 10 {
		return 0, invalidMP3("truncated ID3v2 header")
	}
	if data[3] < 2 || data[3] > 4 {
		return 0, invalidMP3("unsupported ID3v2 version %d.%d", data[3], data[4])
	}
	if data[3] == 0xFF || data[4] == 0xFF {
		return 0, invalidMP3("invalid ID3v2 revision")
	}
	for _, b := range data[6:10] {
		if b&0x80 != 0 {
			return 0, invalidMP3("non-synchsafe ID3v2 size")
		}
	}
	tagSize := int64(data[6]&0x7F)<<21 |
		int64(data[7]&0x7F)<<14 |
		int64(data[8]&0x7F)<<7 |
		int64(data[9]&0x7F)
	total := int64(10) + tagSize
	if data[5]&0x10 != 0 { // ID3v2.4 footer present
		total += 10
	}
	if total > int64(len(data)) {
		return 0, invalidMP3("ID3v2 tag exceeds input (%d > %d)", total, len(data))
	}
	return int(total), nil
}

func parseMP3FrameHeader(raw []byte) (mp3FrameHeader, error) {
	if len(raw) < 4 {
		return mp3FrameHeader{}, invalidMP3("frame header too short")
	}
	if raw[0] != 0xFF || raw[1]&0xE0 != 0xE0 {
		return mp3FrameHeader{}, invalidMP3("missing MPEG sync")
	}

	versionBits := (raw[1] >> 3) & 0x03
	layerBits := (raw[1] >> 1) & 0x03
	if versionBits == 1 {
		return mp3FrameHeader{}, invalidMP3("reserved MPEG version")
	}
	if layerBits != 0x01 {
		return mp3FrameHeader{}, invalidMP3("unsupported MPEG layer bits %#x", layerBits)
	}
	if raw[3]&0x03 == 0x02 {
		return mp3FrameHeader{}, invalidMP3("reserved emphasis field")
	}

	bitrateIndex := int(raw[2] >> 4)
	sampleRateIndex := int((raw[2] >> 2) & 0x03)
	if bitrateIndex == 0 || bitrateIndex == 15 {
		return mp3FrameHeader{}, invalidMP3("invalid bitrate index %d", bitrateIndex)
	}
	if sampleRateIndex == 3 {
		return mp3FrameHeader{}, invalidMP3("invalid sample rate index")
	}

	version := mp3VersionMPEG1
	bitrate := mpeg1Layer3Bitrates[bitrateIndex]
	sampleRate := mpegSampleRates[sampleRateIndex]
	frameCoefficient := 144
	samples := int64(1152)
	switch versionBits {
	case 0:
		version = mp3VersionMPEG25
		bitrate = mpeg2Layer3Bitrates[bitrateIndex]
		frameCoefficient = 72
		samples = 576
		sampleRate /= 4
	case 2:
		version = mp3VersionMPEG2
		bitrate = mpeg2Layer3Bitrates[bitrateIndex]
		frameCoefficient = 72
		samples = 576
		sampleRate /= 2
	}

	padding := int((raw[2] >> 1) & 0x01)
	channelMode := int((raw[3] >> 6) & 0x03)
	frameLen := (frameCoefficient*bitrate*1000)/sampleRate + padding
	sideInfoSize := 32
	if version != mp3VersionMPEG1 {
		sideInfoSize = 17
	}
	if channelMode == 3 {
		if version == mp3VersionMPEG1 {
			sideInfoSize = 17
		} else {
			sideInfoSize = 9
		}
	}
	if frameLen < 4+sideInfoSize {
		return mp3FrameHeader{}, invalidMP3("invalid frame length %d", frameLen)
	}

	return mp3FrameHeader{
		version:     version,
		layer:       mp3LayerIII,
		bitrate:     bitrate,
		sampleRate:  sampleRate,
		padding:     padding,
		channelMode: channelMode,
		frameLen:    frameLen,
		samples:     samples,
	}, nil
}

func validateMP3VBRHeader(frame []byte, h mp3FrameHeader) error {
	sideInfoSize := 32
	if h.version != mp3VersionMPEG1 {
		sideInfoSize = 17
	}
	if h.channelMode == 3 {
		if h.version == mp3VersionMPEG1 {
			sideInfoSize = 17
		} else {
			sideInfoSize = 9
		}
	}
	xingOff := 4 + sideInfoSize
	if xingOff+4 <= len(frame) {
		sig := string(frame[xingOff : xingOff+4])
		if sig == "Xing" || sig == "Info" {
			if xingOff+8 > len(frame) {
				return invalidMP3("truncated %s header", sig)
			}
			flags := binary.BigEndian.Uint32(frame[xingOff+4 : xingOff+8])
			need := xingOff + 8
			if flags&0x1 != 0 {
				need += 4
			}
			if flags&0x2 != 0 {
				need += 4
			}
			if flags&0x4 != 0 {
				need += 100
			}
			if flags&0x8 != 0 {
				need += 4
			}
			if need > len(frame) {
				return invalidMP3("truncated %s fields", sig)
			}
			return nil
		}
	}

	vbriOff := 4 + 32
	if vbriOff+4 <= len(frame) && string(frame[vbriOff:vbriOff+4]) == "VBRI" {
		if vbriOff+26 > len(frame) {
			return invalidMP3("truncated VBRI header")
		}
		entries := int(binary.BigEndian.Uint16(frame[vbriOff+18 : vbriOff+20]))
		entrySize := int(binary.BigEndian.Uint16(frame[vbriOff+22 : vbriOff+24]))
		if entries > 0 && entrySize > 0 && vbriOff+26+entries*entrySize > len(frame) {
			return invalidMP3("truncated VBRI table")
		}
	}
	return nil
}

// validateMP3Audio verifies MPEG audio structure rather than just a leading
// magic prefix: ID3v2/ID3v1 handling, valid MP3 frame headers, contiguous
// complete frames (CBR or VBR) and optional Xing/Info/VBRI VBR headers.
func validateMP3Audio(data []byte) error {
	if len(data) < 4 {
		return invalidMP3("audio too short")
	}
	offset, err := skipID3v2(data)
	if err != nil {
		return err
	}
	if offset >= len(data) {
		return invalidMP3("ID3 tag has no audio frames")
	}

	pos := offset
	frames := 0
	var first mp3FrameHeader
	for pos < len(data) {
		// ID3v1 tag is exactly 128 bytes at the end after complete frames.
		if len(data)-pos == 128 && bytes.Equal(data[pos:pos+3], []byte("TAG")) {
			break
		}
		if len(data)-pos < 4 {
			return invalidMP3("truncated frame header at offset %d", pos)
		}
		header, parseErr := parseMP3FrameHeader(data[pos : pos+4])
		if parseErr != nil {
			if frames == 0 {
				return parseErr
			}
			return invalidMP3("invalid frame at offset %d: %v", pos, parseErr)
		}
		if frames == 0 {
			first = header
		} else if header.version != first.version ||
			header.layer != first.layer ||
			header.sampleRate != first.sampleRate {
			return invalidMP3("inconsistent stream parameters at offset %d", pos)
		}
		if header.frameLen > len(data)-pos {
			return invalidMP3(
				"truncated frame at offset %d (need %d bytes, have %d)",
				pos,
				header.frameLen,
				len(data)-pos,
			)
		}
		if frames == 0 {
			if err := validateMP3VBRHeader(data[pos:pos+header.frameLen], header); err != nil {
				return err
			}
		}
		pos += header.frameLen
		frames++
	}
	if frames < 2 {
		return invalidMP3("no complete consecutive frames")
	}
	return nil
}
