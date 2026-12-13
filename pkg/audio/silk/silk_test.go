package silk

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"testing"
)

func testPCM(seconds int) []byte {
	pcm := make([]byte, SampleRate*2*seconds)
	for i := range pcm {
		pcm[i] = byte(i % 251)
	}
	return pcm
}

func TestEncodePCMHeaderAndDuration(t *testing.T) {
	if !Available() {
		t.Skip("SILK unavailable on this build")
	}
	result, err := EncodePCM(testPCM(1))
	if err != nil {
		t.Fatalf("EncodePCM: %v", err)
	}
	if !bytes.HasPrefix(result.Data, []byte("\x02#!SILK_V3")) {
		t.Fatalf("header = %q", result.Data[:10])
	}
	if result.Duration < 900*1e6 || result.Duration > 1100*1e6 {
		t.Fatalf("duration = %v", result.Duration)
	}
	got, err := Duration(result.Data)
	if err != nil {
		t.Fatalf("Duration: %v", err)
	}
	if got != result.Duration {
		t.Fatalf("Duration = %v, want %v", got, result.Duration)
	}
}

func TestEncodeMP3Fixture(t *testing.T) {
	if !Available() {
		t.Skip("SILK unavailable on this build")
	}
	data, err := os.ReadFile("testdata/voice.mp3")
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	result, err := EncodeMP3(data)
	if err != nil {
		t.Fatalf("EncodeMP3: %v", err)
	}
	if !bytes.HasPrefix(result.Data, []byte("\x02#!SILK_V3")) {
		t.Fatalf("header = %q", result.Data[:10])
	}
	if result.Duration < 800*1e6 || result.Duration > 1200*1e6 {
		t.Fatalf("duration = %v", result.Duration)
	}
}

func TestEncodePCMRejectsOverLimit(t *testing.T) {
	if !Available() {
		t.Skip("SILK unavailable on this build")
	}
	_, err := EncodePCM(testPCM(61))
	if !errors.Is(err, ErrTooLong) {
		t.Fatalf("err = %v, want ErrTooLong", err)
	}
}

func TestEncodePCMRejectsInvalidInput(t *testing.T) {
	if !Available() {
		t.Skip("SILK unavailable on this build")
	}
	if _, err := EncodePCM(nil); !errors.Is(err, ErrInvalidAudio) {
		t.Fatalf("empty err = %v", err)
	}
	if _, err := EncodePCM([]byte{1}); !errors.Is(err, ErrInvalidAudio) {
		t.Fatalf("odd err = %v", err)
	}
	if _, err := Duration([]byte("garbage")); err == nil {
		t.Fatal("Duration accepted garbage")
	}
}

func TestDurationRejectsBadFrame(t *testing.T) {
	data := append([]byte("\x02#!SILK_V3"), 0, 0)
	if _, err := Duration(data); err == nil {
		t.Fatal("Duration accepted zero-length frame")
	}
	var size int16 = 4
	buf := new(bytes.Buffer)
	buf.WriteString("\x02#!SILK_V3")
	_ = binary.Write(buf, binary.LittleEndian, size)
	buf.Write([]byte{1, 2})
	if _, err := Duration(buf.Bytes()); err == nil {
		t.Fatal("Duration accepted truncated frame")
	}
}
