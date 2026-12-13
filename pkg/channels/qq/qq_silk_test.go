package qq

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sipeed/picoclaw/pkg/audio/silk"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/media"
)

func TestConvertVoiceToSilk(t *testing.T) {
	if !silk.Available() {
		t.Skip("SILK unavailable on this build")
	}
	ch, _ := newTestQQChannel(t, &config.QQSettings{VoiceSilkEnabled: true, VoiceMaxSeconds: 60})
	ch.SetMediaStore(media.NewFileMediaStoreWithCleanup(media.MediaCleanerConfig{Dir: t.TempDir()}))

	source, err := filepath.Abs("../../audio/silk/testdata/voice.mp3")
	if err != nil {
		t.Fatalf("Abs: %v", err)
	}
	if _, err := os.Stat(source); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	part, convertedPath, err := ch.convertVoiceToSilk(bus.MediaPart{
		Type:        "audio",
		Filename:    "voice.mp3",
		ContentType: "audio/mpeg",
	}, source)
	if err != nil {
		t.Fatalf("convertVoiceToSilk: %v", err)
	}
	if part.ContentType != "audio/silk" || filepath.Ext(part.Filename) != ".silk" {
		t.Fatalf("part = %+v", part)
	}
	data, err := os.ReadFile(convertedPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	duration, err := silk.Duration(data)
	if err != nil || duration <= 0 {
		t.Fatalf("Duration = %v, %v", duration, err)
	}
}

func TestConvertVoiceToSilkRespectsConfiguredLimit(t *testing.T) {
	if !silk.Available() {
		t.Skip("SILK unavailable on this build")
	}
	ch, _ := newTestQQChannel(t, &config.QQSettings{VoiceSilkEnabled: true, VoiceMaxSeconds: 5})
	ch.SetMediaStore(media.NewFileMediaStoreWithCleanup(media.MediaCleanerConfig{Dir: t.TempDir()}))
	source, _ := filepath.Abs("../../audio/silk/testdata/voice.mp3")
	if _, _, err := ch.convertVoiceToSilk(bus.MediaPart{Type: "audio", ContentType: "audio/mpeg"}, source); err != nil {
		// The fixture is roughly one second, so a five-second limit must pass.
		t.Fatalf("unexpected error: %v", err)
	}
}
