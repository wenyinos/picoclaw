package qq

import (
	"bufio"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/audio/silk"
)

const qqVoiceMaxDuration = 60 * time.Second

func qqAudioDuration(localPath, filename, contentType string) (time.Duration, bool, error) {
	if localPath == "" {
		return 0, false, nil
	}

	switch qqAudioDurationFormat(localPath, filename, contentType) {
	case "wav":
		return qqWAVDuration(localPath)
	case "ogg":
		return qqOggDuration(localPath)
	case "mp3":
		return qqMP3Duration(localPath)
	case "silk":
		return qqSilkDuration(localPath)
	default:
		return 0, false, nil
	}
}

func qqAudioDurationFormat(localPath, filename, contentType string) string {
	contentType = strings.ToLower(contentType)

	switch {
	case strings.HasPrefix(contentType, "audio/wav"), strings.HasPrefix(contentType, "audio/x-wav"):
		return "wav"
	case strings.HasPrefix(contentType, "audio/mpeg"), strings.HasPrefix(contentType, "audio/mp3"):
		return "mp3"
	case contentType == "audio/silk":
		return "silk"
	case strings.HasPrefix(contentType, "audio/ogg"),
		contentType == "application/ogg",
		contentType == "application/x-ogg":
		return "ogg"
	}

	switch filepath.Ext(strings.ToLower(filename)) {
	case ".wav":
		return "wav"
	case ".mp3":
		return "mp3"
	case ".silk":
		return "silk"
	case ".ogg", ".opus":
		return "ogg"
	}

	switch filepath.Ext(strings.ToLower(localPath)) {
	case ".wav":
		return "wav"
	case ".mp3":
		return "mp3"
	case ".silk":
		return "silk"
	case ".ogg", ".opus":
		return "ogg"
	}

	return ""
}

func qqWAVDuration(localPath string) (time.Duration, bool, error) {
	file, err := os.Open(localPath)
	if err != nil {
		return 0, false, err
	}
	defer file.Close()

	var header [12]byte
	if _, err := io.ReadFull(file, header[:]); err != nil {
		return 0, false, err
	}

	var order binary.ByteOrder
	switch string(header[:4]) {
	case "RIFF":
		order = binary.LittleEndian
	case "RIFX":
		order = binary.BigEndian
	default:
		return 0, false, nil
	}

	if string(header[8:12]) != "WAVE" {
		return 0, false, nil
	}

	var byteRate uint32
	var dataSize uint32
	var foundFmt bool
	var foundData bool

	for {
		var chunkHeader [8]byte
		if _, err := io.ReadFull(file, chunkHeader[:]); err != nil {
			if err == io.EOF {
				break
			}
			return 0, false, err
		}

		chunkSize := order.Uint32(chunkHeader[4:8])
		switch string(chunkHeader[:4]) {
		case "fmt ":
			chunkData := make([]byte, chunkSize)
			if _, err := io.ReadFull(file, chunkData); err != nil {
				return 0, false, err
			}
			if len(chunkData) >= 12 {
				byteRate = order.Uint32(chunkData[8:12])
				foundFmt = true
			}
		case "data":
			dataSize = chunkSize
			foundData = true
			if _, err := io.CopyN(io.Discard, file, int64(chunkSize)); err != nil {
				return 0, false, err
			}
		default:
			if _, err := io.CopyN(io.Discard, file, int64(chunkSize)); err != nil {
				return 0, false, err
			}
		}

		if chunkSize%2 == 1 {
			if _, err := io.CopyN(io.Discard, file, 1); err != nil {
				return 0, false, err
			}
		}

		if foundFmt && foundData {
			break
		}
	}

	if !foundFmt || !foundData || byteRate == 0 {
		return 0, false, nil
	}

	durationNS := int64(dataSize) * int64(time.Second) / int64(byteRate)
	return time.Duration(durationNS), true, nil
}

func qqOggDuration(localPath string) (time.Duration, bool, error) {
	file, err := os.Open(localPath)
	if err != nil {
		return 0, false, err
	}
	defer file.Close()

	var firstPacket []byte
	var codec string
	var sampleRate uint32
	var lastGranule uint64
	var haveGranule bool

	for {
		var header [27]byte
		if _, err := io.ReadFull(file, header[:]); err != nil {
			if err == io.EOF {
				break
			}
			return 0, false, err
		}

		if string(header[:4]) != "OggS" {
			return 0, false, nil
		}

		pageSegments := int(header[26])
		segments := make([]byte, pageSegments)
		if _, err := io.ReadFull(file, segments); err != nil {
			return 0, false, err
		}

		payloadLen := 0
		for _, segLen := range segments {
			payloadLen += int(segLen)
		}

		payload := make([]byte, payloadLen)
		if _, err := io.ReadFull(file, payload); err != nil {
			return 0, false, err
		}

		granule := binary.LittleEndian.Uint64(header[6:14])
		if granule != ^uint64(0) {
			lastGranule = granule
			haveGranule = true
		}

		if codec == "" {
			offset := 0
			for _, segLen := range segments {
				firstPacket = append(firstPacket, payload[offset:offset+int(segLen)]...)
				offset += int(segLen)
				if segLen < 255 {
					codec, sampleRate = qqParseOggCodec(firstPacket)
					break
				}
			}
		}
	}

	if !haveGranule || codec == "" {
		return 0, false, nil
	}

	switch codec {
	case "opus":
		return time.Duration(lastGranule) * time.Second / 48000, true, nil
	case "vorbis":
		if sampleRate == 0 {
			return 0, false, nil
		}
		return time.Duration(lastGranule) * time.Second / time.Duration(sampleRate), true, nil
	default:
		return 0, false, nil
	}
}

func qqParseOggCodec(packet []byte) (string, uint32) {
	if len(packet) >= 8 && string(packet[:8]) == "OpusHead" {
		return "opus", 48000
	}

	if len(packet) >= 16 && packet[0] == 0x01 && string(packet[1:7]) == "vorbis" {
		sampleRate := binary.LittleEndian.Uint32(packet[12:16])
		if sampleRate > 0 {
			return "vorbis", sampleRate
		}
	}

	return "", 0
}

const qqMP3MaxHeaderScan = 1 << 20

type qqMP3FrameHeader struct {
	version    int
	sampleRate int
	frameLen   int
	samples    int64
}

func qqMP3Duration(localPath string) (time.Duration, bool, error) {
	file, err := os.Open(localPath)
	if err != nil {
		return 0, false, err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return 0, false, err
	}
	if info.Size() < 8 {
		return 0, false, nil
	}

	start := int64(0)
	var id3 [10]byte
	if n, readErr := io.ReadFull(file, id3[:]); readErr == nil && n == len(id3) && string(id3[:3]) == "ID3" {
		tagSize := qqID3SyncSafeSize(id3[6:10])
		start = 10 + int64(tagSize)
		if id3[5]&0x10 != 0 {
			start += 10
		}
		if start >= info.Size() {
			return 0, false, nil
		}
	}
	if _, err := file.Seek(start, io.SeekStart); err != nil {
		return 0, false, err
	}

	reader := bufio.NewReaderSize(file, 64*1024)
	offset := start
	header, found, err := qqScanMP3Header(reader, &offset, min(int64(qqMP3MaxHeaderScan), info.Size()-start))
	if err != nil {
		return 0, false, err
	}
	if !found {
		return 0, false, nil
	}

	var (
		frameCount   int64
		totalSamples int64
		sampleRate   int
	)
	for {
		frameStart := offset - 4
		if header.frameLen < 4 || frameStart+int64(header.frameLen) > info.Size() {
			break
		}
		if sampleRate != 0 && sampleRate != header.sampleRate {
			break
		}
		sampleRate = header.sampleRate
		frameCount++
		totalSamples += header.samples

		remaining := int64(header.frameLen - 4)
		if remaining > 0 {
			n, discardErr := io.CopyN(io.Discard, reader, remaining)
			offset += n
			if discardErr != nil {
				break
			}
		}

		var next [4]byte
		if _, err := io.ReadFull(reader, next[:]); err != nil {
			break
		}
		offset += 4
		nextHeader, ok := qqParseMP3FrameHeader(next[:])
		if !ok || nextHeader.version != header.version || nextHeader.sampleRate != header.sampleRate {
			break
		}
		header = nextHeader
	}

	if frameCount < 2 || sampleRate == 0 || totalSamples <= 0 {
		return 0, false, nil
	}
	return time.Duration(totalSamples) * time.Second / time.Duration(sampleRate), true, nil
}

func qqID3SyncSafeSize(raw []byte) uint32 {
	if len(raw) < 4 {
		return 0
	}
	return uint32(raw[0]&0x7F)<<21 |
		uint32(raw[1]&0x7F)<<14 |
		uint32(raw[2]&0x7F)<<7 |
		uint32(raw[3]&0x7F)
}

func qqScanMP3Header(
	reader *bufio.Reader,
	offset *int64,
	maxScan int64,
) (qqMP3FrameHeader, bool, error) {
	var scanned int64
	for scanned < maxScan {
		first, err := reader.ReadByte()
		if err != nil {
			if err == io.EOF {
				return qqMP3FrameHeader{}, false, nil
			}
			return qqMP3FrameHeader{}, false, err
		}
		*offset++
		scanned++
		if first != 0xFF {
			continue
		}

		next, err := reader.Peek(3)
		if err != nil {
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				return qqMP3FrameHeader{}, false, nil
			}
			return qqMP3FrameHeader{}, false, err
		}
		raw := []byte{first, next[0], next[1], next[2]}
		header, ok := qqParseMP3FrameHeader(raw)
		if !ok {
			continue
		}
		if _, err := reader.Discard(3); err != nil {
			return qqMP3FrameHeader{}, false, err
		}
		*offset += 3
		return header, true, nil
	}
	return qqMP3FrameHeader{}, false, nil
}

func qqParseMP3FrameHeader(raw []byte) (qqMP3FrameHeader, bool) {
	if len(raw) < 4 || raw[0] != 0xFF || raw[1]&0xE0 != 0xE0 {
		return qqMP3FrameHeader{}, false
	}

	versionBits := (raw[1] >> 3) & 0x03
	layerBits := (raw[1] >> 1) & 0x03
	if versionBits == 1 || layerBits != 1 {
		return qqMP3FrameHeader{}, false
	}

	bitrateIndex := int(raw[2] >> 4)
	sampleRateIndex := int((raw[2] >> 2) & 0x03)
	if bitrateIndex == 0 || bitrateIndex == 15 || sampleRateIndex == 3 {
		return qqMP3FrameHeader{}, false
	}

	mpeg1Bitrates := [...]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}
	mpeg2Bitrates := [...]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}
	sampleRates := [...]int{44100, 48000, 32000}

	version := 1
	bitrate := mpeg1Bitrates[bitrateIndex]
	frameCoefficient := 144
	samples := int64(1152)
	sampleRate := sampleRates[sampleRateIndex]
	switch versionBits {
	case 0:
		version = 25
		bitrate = mpeg2Bitrates[bitrateIndex]
		frameCoefficient = 72
		samples = 576
		sampleRate /= 4
	case 2:
		version = 2
		bitrate = mpeg2Bitrates[bitrateIndex]
		frameCoefficient = 72
		samples = 576
		sampleRate /= 2
	}

	padding := int((raw[2] >> 1) & 0x01)
	frameLength := (frameCoefficient*bitrate*1000)/sampleRate + padding
	if frameLength < 4 {
		return qqMP3FrameHeader{}, false
	}

	return qqMP3FrameHeader{
		version:    version,
		sampleRate: sampleRate,
		frameLen:   frameLength,
		samples:    samples,
	}, true
}

func qqSilkDuration(localPath string) (time.Duration, bool, error) {
	data, err := os.ReadFile(localPath)
	if err != nil {
		return 0, false, err
	}
	duration, err := silk.Duration(data)
	if err != nil {
		return 0, false, err
	}
	return duration, true, nil
}
