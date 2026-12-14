package tts

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

func testMP3Frame(bitrateIndex byte) []byte {
	bitrates := map[byte]int{5: 64, 7: 96, 9: 128, 11: 160}
	bitrate := bitrates[bitrateIndex]
	frameLen := 144 * bitrate * 1000 / 48000
	frame := make([]byte, frameLen)
	frame[0] = 0xFF
	frame[1] = 0xFB                   // MPEG1 Layer III, no CRC
	frame[2] = bitrateIndex<<4 | 0x04 // 48 kHz, no padding
	frame[3] = 0xC0                   // mono
	return frame
}

func validTestMP3(frames int) []byte {
	var buf bytes.Buffer
	for i := range frames {
		index := byte(9)
		if i%2 == 1 {
			index = 5
		}
		buf.Write(testMP3Frame(index))
	}
	return buf.Bytes()
}

func validTestMP3WithID3(frames int) []byte {
	var buf bytes.Buffer
	tagBody := bytes.Repeat([]byte{0}, 32)
	buf.WriteString("ID3")
	buf.Write([]byte{4, 0, 0})
	tagSize := len(tagBody)
	buf.Write([]byte{
		byte((tagSize >> 21) & 0x7F),
		byte((tagSize >> 14) & 0x7F),
		byte((tagSize >> 7) & 0x7F),
		byte(tagSize & 0x7F),
	})
	buf.Write(tagBody)
	buf.Write(validTestMP3(frames))
	return buf.Bytes()
}

func validTestMP3WithVBRHeader(kind string) []byte {
	first := testMP3Frame(9)
	switch kind {
	case "Xing", "Info":
		// Mono MPEG1 side info is 17 bytes, so Xing/Info starts at 4+17=21.
		copy(first[21:], []byte(kind))
		binary.BigEndian.PutUint32(first[25:29], 0x03) // frames + bytes fields
		binary.BigEndian.PutUint32(first[29:33], 10)   // frames
		binary.BigEndian.PutUint32(first[33:37], 1000) // bytes
	case "VBRI":
		// VBRI header starts 32 bytes after the 4-byte frame header.
		copy(first[36:], []byte("VBRI"))
		binary.BigEndian.PutUint16(first[36+18:36+20], 0) // toc entries
		binary.BigEndian.PutUint16(first[36+22:36+24], 0) // entry size
	}
	var buf bytes.Buffer
	buf.Write(first)
	buf.Write(testMP3Frame(5))
	buf.Write(testMP3Frame(7))
	return buf.Bytes()
}

func TestValidateMP3AudioAcceptsValidStreams(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		data []byte
	}{
		{name: "cbr no tag", data: validTestMP3(4)},
		{name: "cbr with id3v2", data: validTestMP3WithID3(4)},
		{name: "cbr with id3v1", data: append(validTestMP3(4), append([]byte("TAG"), make([]byte, 125)...)...)},
		{name: "xing vbr", data: validTestMP3WithVBRHeader("Xing")},
		{name: "info vbr", data: validTestMP3WithVBRHeader("Info")},
		{name: "vbri vbr", data: validTestMP3WithVBRHeader("VBRI")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateMP3Audio(tc.data); err != nil {
				t.Fatalf("validateMP3Audio() = %v", err)
			}
		})
	}
}

func TestValidateMP3AudioRejectsForgedAndMalformed(t *testing.T) {
	t.Parallel()
	valid := validTestMP3WithID3(3)

	illegalBitrate := testMP3Frame(9)
	illegalBitrate[2] = 0xF0 // bitrate index 15
	illegalSampleRate := testMP3Frame(9)
	illegalSampleRate[2] = 0x9C // sample rate index 3
	reservedVersion := testMP3Frame(7)
	reservedVersion[1] = 0xEB // version bits 01
	badLayer := testMP3Frame(7)
	badLayer[1] = 0xF9 // layer bits 00
	badEmphasis := testMP3Frame(9)
	badEmphasis[3] = 0xC2

	cases := []struct {
		name string
		data []byte
	}{
		{name: "only id3", data: []byte("ID3\x04\x00\x00\x00\x00\x00\x00")},
		{name: "id3 header only short", data: []byte("ID3")},
		{name: "id3 non synchsafe", data: append([]byte("ID3\x04\x00\x00\x80\x00\x00\x00"), validTestMP3(2)...)},
		{name: "id3 truncated tag", data: append([]byte("ID3\x04\x00\x00\x00\x00\x7f\x00"), validTestMP3(2)...)},
		{name: "forged sync prefix", data: []byte{0xFF, 0xE0, 0x00, 0x00, 0x00, 0x00}},
		{name: "only header", data: testMP3Frame(9)[:4]},
		{name: "truncated frame", data: valid[:len(valid)-10]},
		{name: "single frame", data: testMP3Frame(9)},
		{name: "illegal bitrate", data: append(illegalBitrate, testMP3Frame(9)...)},
		{name: "illegal sample rate", data: append(illegalSampleRate, testMP3Frame(9)...)},
		{name: "reserved version", data: append(reservedVersion, testMP3Frame(7)...)},
		{name: "bad layer", data: append(badLayer, testMP3Frame(7)...)},
		{name: "bad emphasis", data: append(badEmphasis, testMP3Frame(9)...)},
		{name: "trailing garbage", data: append(validTestMP3(2), []byte("garbage")...)},
		{name: "inconsistent sample rate", data: func() []byte {
			first := testMP3Frame(9)
			second := testMP3Frame(9)
			second[2] = 9<<4 | 0x00 // MPEG1 44.1 kHz (index 0)
			return append(first, second...)
		}()},
		{name: "truncated vbri table", data: func() []byte {
			frame := testMP3Frame(5)
			copy(frame[36:], []byte("VBRI"))
			binary.BigEndian.PutUint16(frame[36+18:36+20], 1000) // toc entries
			binary.BigEndian.PutUint16(frame[36+22:36+24], 2)    // entry size
			return append(frame, testMP3Frame(5)...)
		}()},
		{name: "plain text", data: []byte("plain text")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateMP3Audio(tc.data)
			if err == nil {
				t.Fatal("expected validation error")
			}
			if !strings.Contains(err.Error(), "not a valid MP3") {
				t.Fatalf("error = %v, want not a valid MP3", err)
			}
		})
	}
}
