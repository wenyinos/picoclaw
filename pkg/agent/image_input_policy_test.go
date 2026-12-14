package agent

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/media"
	"github.com/sipeed/picoclaw/pkg/providers"
)

func writeTestPNG(t *testing.T, dir, name string, w, h int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 100, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func writePNGHeaderOnly(t *testing.T, dir, name string, w, h uint32) string {
	t.Helper()
	sig := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], w)
	binary.BigEndian.PutUint32(ihdr[4:8], h)
	ihdr[8] = 8
	ihdr[9] = 2
	chunk := []byte{0, 0, 0, 13, 'I', 'H', 'D', 'R'}
	chunk = append(chunk, ihdr...)
	crc := crc32.ChecksumIEEE(chunk[4:])
	var crcBuf [4]byte
	binary.BigEndian.PutUint32(crcBuf[:], crc)
	chunk = append(chunk, crcBuf[:]...)
	data := append(sig, chunk...)
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestImagePolicyPreparesSmallImage(t *testing.T) {
	dir := t.TempDir()
	path := writeTestPNG(t, dir, "small.png", 20, 20)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	policy := defaultImageInputPolicy()
	budget := &imageBudget{}
	data, mime, pixels, err := policy.prepareWithBudget(path, "image/png", info, 0, budget)
	if err != nil {
		t.Fatalf("prepareWithBudget: %v", err)
	}
	if len(data) == 0 || mime != "image/png" || pixels != 400 {
		t.Fatalf("prepareWithBudget = len %d mime %q pixels %d", len(data), mime, pixels)
	}
}

func TestImagePolicyRejectsHugeDimensionsBeforeRead(t *testing.T) {
	dir := t.TempDir()
	path := writePNGHeaderOnly(t, dir, "huge.png", 50000, 50000)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	policy := defaultImageInputPolicy()
	_, _, _, err = policy.prepareWithBudget(path, "image/png", info, 0, &imageBudget{})
	if err == nil {
		t.Fatal("expected huge dimensions to be rejected")
	}
	if !errors.Is(err, media.ErrImageDimensionsTooLarge) {
		t.Fatalf("error = %v, want ErrImageDimensionsTooLarge", err)
	}
}

func TestImagePolicyCumulativePixelBudgetCheckedBeforeDecode(t *testing.T) {
	dir := t.TempDir()
	first := writeTestPNG(t, dir, "first.png", 100, 100)
	// Valid header (100x100) but truncated PNG body: if the pixel budget were
	// checked after decode, the error would be a decode failure instead.
	second := writePNGHeaderOnly(t, dir, "second.png", 100, 100)
	firstInfo, _ := os.Stat(first)
	secondInfo, _ := os.Stat(second)

	policy := defaultImageInputPolicy()
	policy.maxTotalPixels = 15_000
	budget := &imageBudget{pixels: 10_000}
	_, _, _, err := policy.prepareWithBudget(second, "image/png", secondInfo, 0, budget)
	if !errors.Is(err, errImagePixelBudget) {
		t.Fatalf("error = %v, want errImagePixelBudget before decode", err)
	}

	budget = &imageBudget{}
	_, _, pixels, err := policy.prepareWithBudget(first, "image/png", firstInfo, 0, budget)
	if err != nil {
		t.Fatalf("first prepare: %v", err)
	}
	if pixels != 10_000 {
		t.Fatalf("pixels = %d", pixels)
	}
	budget.pixels += pixels
}

func TestResolveMediaRefsRespectsCumulativePixelBudget(t *testing.T) {
	store := media.NewFileMediaStore()
	dir := t.TempDir()
	first := writeTestPNG(t, dir, "first.png", 100, 100)
	second := writeTestPNG(t, dir, "second.png", 100, 100)
	ref1, err := store.Store(first, media.MediaMeta{ContentType: "image/png"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	ref2, err := store.Store(second, media.MediaMeta{ContentType: "image/png"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	policy := defaultImageInputPolicy()
	policy.maxTotalPixels = 15_000
	messages := []providers.Message{
		toolResultPromptMessage("first", "call_1", []string{ref1}),
		toolResultPromptMessage("second", "call_2", []string{ref2}),
	}
	result := resolveMediaRefs(messages, store, config.DefaultMaxMediaSize, 0, policy)
	var synthetic *providers.Message
	for i := range result {
		if result[i].Role == "user" && len(result[i].Media) > 0 {
			synthetic = &result[i]
		}
	}
	if synthetic == nil {
		t.Fatal("expected a synthetic image follow-up message")
	}
	if len(synthetic.Media) != 1 {
		t.Fatalf("media count = %d, want 1 (second rejected by pixel budget)", len(synthetic.Media))
	}
}

func testValidPNGBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	img.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
