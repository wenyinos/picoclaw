package qq

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tencent-connect/botgo/dto"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/media"
)

const testMP3FrameLength = 192

func testMP3Frame(bitrateIndex byte) []byte {
	header := []byte{0xFF, 0xFB, bitrateIndex<<4 | 0x04, 0xC0}
	frameLen := testMP3FrameLength
	if bitrateIndex == 9 {
		frameLen = 384
	}
	frame := make([]byte, frameLen)
	copy(frame, header)
	return frame
}

func writeTestMP3(t *testing.T, dir, name string, frames int, withID3 bool) string {
	t.Helper()
	var buf bytes.Buffer
	if withID3 {
		tag := []byte("ID3")
		tag = append(tag, 4, 0, 0)
		tagSize := uint32(20)
		tag = append(tag,
			byte((tagSize>>21)&0x7F),
			byte((tagSize>>14)&0x7F),
			byte((tagSize>>7)&0x7F),
			byte(tagSize&0x7F),
		)
		buf.Write(tag)
		buf.Write(make([]byte, tagSize))
	}
	for range frames {
		buf.Write(testMP3Frame(5))
	}
	return writeTempFile(t, dir, name, buf.Bytes())
}

func TestQQMP3Duration(t *testing.T) {
	t.Parallel()
	path := writeTestMP3(t, t.TempDir(), "voice.mp3", 2500, true)
	duration, ok, err := qqMP3Duration(path)
	if err != nil {
		t.Fatalf("qqMP3Duration: %v", err)
	}
	if !ok || duration != 60*time.Second {
		t.Fatalf("duration = %v, ok = %v", duration, ok)
	}

	frameLen := len(testMP3Frame(5))
	if got := testMP3Frame(5); len(got) != frameLen || binary.BigEndian.Uint16(got[:2]) != 0xFFFB {
		t.Fatal("invalid MP3 fixture header")
	}
}

func TestQQMP3DurationVBR(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	for i := range 200 {
		index := byte(5)
		if i%2 == 1 {
			index = 9
		}
		buf.Write(testMP3Frame(index))
	}
	path := writeTempFile(t, t.TempDir(), "vbr.mp3", buf.Bytes())
	duration, ok, err := qqMP3Duration(path)
	if err != nil || !ok {
		t.Fatalf("qqMP3Duration VBR: duration=%v ok=%v err=%v", duration, ok, err)
	}
	// All frames carry 1152 samples at 48 kHz regardless of bitrate.
	want := 200 * 1152 * time.Second / 48000
	if duration != want {
		t.Fatalf("VBR duration = %v, want %v", duration, want)
	}
}

func assertQQMP3UploadType(t *testing.T, duration time.Duration, wantFileType uint64) {
	t.Helper()
	frames := int(duration * 48000 / (1152 * time.Second))
	path := writeTestMP3(t, t.TempDir(), "voice.mp3", frames, true)
	store := media.NewFileMediaStore()
	ref, err := store.Store(path, media.MediaMeta{
		Filename:    "voice.mp3",
		ContentType: "audio/mpeg",
	}, "qq:test")
	if err != nil {
		t.Fatalf("Store: %v", err)
	}
	api := &fakeQQAPI{transportResp: mustJSON(t, dto.Message{FileInfo: []byte("file-info")})}
	ch := &QQChannel{
		BaseChannel: channels.NewBaseChannel("qq", nil, bus.NewMessageBus(), nil),
		config:      &config.QQSettings{},
		api:         api,
		dedup:       make(map[string]time.Time),
		done:        make(chan struct{}),
		ctx:         context.Background(),
	}
	ch.SetRunning(true)
	ch.SetMediaStore(store)
	ch.chatType.Store("group-1", "group")

	_, err = ch.SendMedia(context.Background(), bus.OutboundMediaMessage{
		ChatID: "group-1",
		Parts: []bus.MediaPart{{
			Type: "audio",
			Ref:  ref,
		}},
	})
	if err != nil {
		t.Fatalf("SendMedia: %v", err)
	}
	if len(api.transportCalls) != 1 {
		t.Fatalf("transport calls = %d", len(api.transportCalls))
	}
	upload := api.transportCalls[0].body
	if upload.FileType != wantFileType {
		t.Fatalf("file_type = %d, want %d", upload.FileType, wantFileType)
	}
	if upload.FileName != "voice.mp3" {
		t.Fatalf("file_name = %q, want voice.mp3", upload.FileName)
	}
	if upload.FileData == "" {
		t.Fatal("local MP3 upload must use file_data")
	}
}

func TestSendMedia_MP3At60SecondsUsesVoiceUpload(t *testing.T) {
	assertQQMP3UploadType(t, 60*time.Second, 3)
}

func TestSendMedia_MP3Over60SecondsFallsBackToFile(t *testing.T) {
	assertQQMP3UploadType(t, 60024*time.Millisecond, 4)
}

func TestSendMedia_MP3C2CUsesVoiceUpload(t *testing.T) {
	path := writeTestMP3(t, t.TempDir(), "voice.mp3", 2500, false)
	store := media.NewFileMediaStore()
	ref, err := store.Store(path, media.MediaMeta{
		Filename:    "voice.mp3",
		ContentType: "audio/mpeg",
	}, "qq:test")
	if err != nil {
		t.Fatalf("Store: %v", err)
	}
	api := &fakeQQAPI{transportResp: mustJSON(t, dto.Message{FileInfo: []byte("file-info")})}
	ch := &QQChannel{
		BaseChannel: channels.NewBaseChannel("qq", nil, bus.NewMessageBus(), nil),
		config:      &config.QQSettings{},
		api:         api,
		dedup:       make(map[string]time.Time),
		done:        make(chan struct{}),
		ctx:         context.Background(),
	}
	ch.SetRunning(true)
	ch.SetMediaStore(store)
	ch.chatType.Store("user-1", "direct")

	_, err = ch.SendMedia(context.Background(), bus.OutboundMediaMessage{
		ChatID: "user-1",
		Parts:  []bus.MediaPart{{Type: "audio", Ref: ref}},
	})
	if err != nil {
		t.Fatalf("SendMedia: %v", err)
	}
	if len(api.transportCalls) != 1 {
		t.Fatalf("transport calls = %d", len(api.transportCalls))
	}
	call := api.transportCalls[0]
	if call.url != "https://api.sgroup.qq.com/v2/users/user-1/files" {
		t.Fatalf("upload URL = %q", call.url)
	}
	if call.body.FileType != 3 || call.body.FileName != "voice.mp3" {
		t.Fatalf("upload = %#v", call.body)
	}
}

func TestSendMedia_CorruptMP3FallsBackToFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.mp3")
	if err := os.WriteFile(path, []byte("not-an-mp3"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	store := media.NewFileMediaStore()
	ref, err := store.Store(path, media.MediaMeta{
		Filename:    "bad.mp3",
		ContentType: "audio/mpeg",
	}, "qq:test")
	if err != nil {
		t.Fatalf("Store: %v", err)
	}
	api := &fakeQQAPI{transportResp: mustJSON(t, dto.Message{FileInfo: []byte("file-info")})}
	ch := &QQChannel{
		BaseChannel: channels.NewBaseChannel("qq", nil, bus.NewMessageBus(), nil),
		config:      &config.QQSettings{},
		api:         api,
		dedup:       make(map[string]time.Time),
		done:        make(chan struct{}),
		ctx:         context.Background(),
	}
	ch.SetRunning(true)
	ch.SetMediaStore(store)
	ch.chatType.Store("group-1", "group")

	_, err = ch.SendMedia(context.Background(), bus.OutboundMediaMessage{
		ChatID: "group-1",
		Parts:  []bus.MediaPart{{Type: "audio", Ref: ref}},
	})
	if err != nil {
		t.Fatalf("SendMedia: %v", err)
	}
	if got := api.transportCalls[0].body.FileType; got != 4 {
		t.Fatalf("file_type = %d, want 4", got)
	}
}
