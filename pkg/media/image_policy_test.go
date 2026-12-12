package media

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func TestPrepareModelImageCompressesOversized(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 2400, 1600))
	for y := 0; y < 1600; y++ {
		for x := 0; x < 2400; x++ {
			src.Set(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 120, A: 255})
		}
	}
	var raw bytes.Buffer
	if err := jpeg.Encode(&raw, src, &jpeg.Options{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	maxBytes := int64(120 << 10)
	if int64(raw.Len()) <= maxBytes {
		t.Fatalf("test source is too small: %d", raw.Len())
	}
	out, mime, ok := PrepareModelImage(raw.Bytes(), "image/jpeg", maxBytes)
	if !ok {
		t.Fatal("expected compression to succeed")
	}
	if int64(len(out)) > maxBytes {
		t.Fatalf("output = %d bytes, want <= %d", len(out), maxBytes)
	}
	if mime != "image/jpeg" {
		t.Fatalf("mime = %q", mime)
	}
	if _, _, err := image.Decode(bytes.NewReader(out)); err != nil {
		t.Fatalf("compressed output does not decode: %v", err)
	}
}

func TestPrepareModelImageKeepsSmallImage(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 20, 20))
	var raw bytes.Buffer
	if err := jpeg.Encode(&raw, src, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	out, mime, ok := PrepareModelImage(raw.Bytes(), "image/jpeg", 1<<20)
	if !ok || mime != "image/jpeg" || !bytes.Equal(out, raw.Bytes()) {
		t.Fatalf("small image should be returned unchanged, ok=%v mime=%q", ok, mime)
	}
}
