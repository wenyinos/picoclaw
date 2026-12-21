package media

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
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

func makePNGHeaderOnly(width, height uint32) []byte {
	sig := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], width)
	binary.BigEndian.PutUint32(ihdr[4:8], height)
	ihdr[8] = 8 // bit depth
	ihdr[9] = 2 // RGB
	chunk := make([]byte, 0, 4+4+13+4)
	chunk = append(chunk, 0, 0, 0, 13)
	chunk = append(chunk, []byte("IHDR")...)
	chunk = append(chunk, ihdr...)
	crc := crc32.ChecksumIEEE(chunk[4:])
	var crcBuf [4]byte
	binary.BigEndian.PutUint32(crcBuf[:], crc)
	chunk = append(chunk, crcBuf[:]...)
	out := append([]byte{}, sig...)
	return append(out, chunk...)
}

func makeJPEGHeaderOnly(t *testing.T, width, height uint16) []byte {
	t.Helper()
	var raw bytes.Buffer
	if err := jpeg.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 2, 2)), &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	data := raw.Bytes()
	// Locate a SOF0/SOF2 marker (0xFFC0/0xFFC2) and patch height/width.
	for i := 0; i+9 < len(data); i++ {
		if data[i] != 0xFF || (data[i+1] != 0xC0 && data[i+1] != 0xC2) {
			continue
		}
		binary.BigEndian.PutUint16(data[i+5:i+7], height)
		binary.BigEndian.PutUint16(data[i+7:i+9], width)
		return data
	}
	t.Fatal("JPEG SOF marker not found")
	return nil
}

func TestPrepareModelImageRejectsTinyHeaderWithHugeDimensions(t *testing.T) {
	t.Parallel()

	pngData := makePNGHeaderOnly(50000, 50000)
	dims, err := InspectImageBytes(pngData)
	if err != nil {
		t.Fatalf("InspectImageBytes(PNG): %v", err)
	}
	if dims.Width != 50000 || dims.Height != 50000 {
		t.Fatalf("PNG dims = %dx%d", dims.Width, dims.Height)
	}
	if _, _, ok := PrepareModelImage(pngData, "image/png", 1<<20); ok {
		t.Fatal("50000x50000 PNG header must be rejected without returning original bytes")
	}

	jpegData := makeJPEGHeaderOnly(t, 50000, 50000)
	dims, err = InspectImageBytes(jpegData)
	if err != nil {
		t.Fatalf("InspectImageBytes(JPEG): %v", err)
	}
	if dims.Width != 50000 || dims.Height != 50000 {
		t.Fatalf("JPEG dims = %dx%d", dims.Width, dims.Height)
	}
	if _, _, ok := PrepareModelImage(jpegData, "image/jpeg", 1<<20); ok {
		t.Fatal("50000x50000 JPEG header must be rejected without returning original bytes")
	}
}

func TestValidateImageDimensionsBoundaries(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		w, h    int
		wantErr bool
	}{
		{name: "exact total pixels", w: 16000, h: 2500, wantErr: false},
		{name: "total pixels plus one", w: 16000, h: 2501, wantErr: true},
		{name: "exact max edge", w: MaxImageDimension, h: 1, wantErr: false},
		{name: "max edge plus one", w: MaxImageDimension + 1, h: 1, wantErr: true},
		{name: "zero dimension", w: 0, h: 10, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := ValidateImageDimensions(ImageDimensions{Width: tc.w, Height: tc.h}, MaxImagePixels)
			if tc.wantErr && err == nil {
				t.Fatalf("expected error for %dx%d", tc.w, tc.h)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error for %dx%d: %v", tc.w, tc.h, err)
			}
		})
	}
}

func TestPrepareModelImageRejectsCorruptAndUnknownData(t *testing.T) {
	t.Parallel()

	if _, _, ok := PrepareModelImage([]byte("not an image"), "image/png", 1<<20); ok {
		t.Fatal("corrupt image must be rejected")
	}
	if _, _, ok := PrepareModelImage([]byte("RIFF\x00\x00\x00\x00WEBP"), "image/webp", 1<<20); ok {
		t.Fatal("unrecognized format without decodable dimensions must fail closed")
	}
	corrupt := makePNGHeaderOnly(10, 10)
	corrupt = append(corrupt, 0x00, 0x01)
	if _, _, ok := PrepareModelImage(corrupt, "image/png", 1<<20); ok {
		t.Fatal("PNG with invalid/truncated body must be rejected")
	}
}

func TestPrepareModelImageAcceptsSmallValidBoundary(t *testing.T) {
	t.Parallel()
	src := image.NewRGBA(image.Rect(0, 0, 2, 2))
	var raw bytes.Buffer
	if err := png.Encode(&raw, src); err != nil {
		t.Fatal(err)
	}
	out, mime, ok := PrepareModelImage(raw.Bytes(), "image/png", 1<<20)
	if !ok || mime != "image/png" || !bytes.Equal(out, raw.Bytes()) {
		t.Fatalf("valid small PNG should pass, ok=%v mime=%q", ok, mime)
	}
}

func TestPrepareModelImagePreservesOpaqueColorsOnDownscale(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		src  color.RGBA
	}{
		{name: "dark red", src: color.RGBA{R: 160, G: 20, B: 20, A: 255}},
		{name: "dark blue", src: color.RGBA{R: 20, G: 30, B: 160, A: 255}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			img := image.NewRGBA(image.Rect(0, 0, 2200, 1400))
			for y := 0; y < 1400; y++ {
				for x := 0; x < 2200; x++ {
					img.SetRGBA(x, y, tc.src)
				}
			}
			var raw bytes.Buffer
			if err := png.Encode(&raw, img); err != nil {
				t.Fatal(err)
			}
			// Force downscale/re-encode to JPEG.
			maxBytes := int64(raw.Len() - 1)
			if maxBytes <= 1024 {
				maxBytes = 1024
			}
			// Ensure source exceeds maxBytes by using a smaller budget if PNG compressed tightly.
			if int64(raw.Len()) <= 50000 {
				maxBytes = int64(raw.Len() - 1)
			} else {
				maxBytes = 50000
			}
			out, mime, ok := PrepareModelImage(raw.Bytes(), "image/png", maxBytes)
			if !ok {
				t.Fatal("expected compression to succeed")
			}
			if mime != "image/jpeg" {
				t.Fatalf("mime = %q, want image/jpeg", mime)
			}
			decoded, _, err := image.Decode(bytes.NewReader(out))
			if err != nil {
				t.Fatalf("decode output: %v", err)
			}
			b := decoded.Bounds()
			cr, cg, cb, _ := decoded.At(b.Dx()/2, b.Dy()/2).RGBA()
			r, g, bl := int(cr>>8), int(cg>>8), int(cb>>8)
			diff := absInt(r-int(tc.src.R)) + absInt(g-int(tc.src.G)) + absInt(bl-int(tc.src.B))
			if diff > 30 {
				t.Fatalf("center pixel = (%d,%d,%d), want close to (%d,%d,%d)", r, g, bl, tc.src.R, tc.src.G, tc.src.B)
			}
		})
	}
}

func TestScaleImageOverWhiteCompositesSemiTransparentPNG(t *testing.T) {
	t.Parallel()

	// NRGBA solid red at ~50% opacity (A=128) should composite over white to
	// roughly (255, 127, 127).
	src := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: 255, G: 0, B: 0, A: 128})
		}
	}
	var raw bytes.Buffer
	if err := png.Encode(&raw, src); err != nil {
		t.Fatal(err)
	}
	decoded, _, err := image.Decode(bytes.NewReader(raw.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	dst, err := scaleImageOverWhite(decoded, 8)
	if err != nil {
		t.Fatal(err)
	}
	c := dst.RGBAAt(4, 4)
	if c.A != 255 {
		t.Fatalf("alpha = %d, want 255", c.A)
	}
	if absInt(int(c.R)-255) > 2 || absInt(int(c.G)-127) > 3 || absInt(int(c.B)-127) > 3 {
		t.Fatalf("composited pixel = (%d,%d,%d), want close to (255,127,127)", c.R, c.G, c.B)
	}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
