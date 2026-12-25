package media

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"golang.org/x/image/bmp"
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
		t.Fatal("corrupt or truncated WebP must fail closed")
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
			// Ensure source exceeds maxBytes by using a smaller budget if PNG compressed tightly.
			var maxBytes int64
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

// tinyStaticWebP is a valid 2x2 lossless RGBA WebP (VP8L) image.
var tinyStaticWebP = []byte{
	82, 73, 70, 70, 30, 0, 0, 0, 87, 69, 66, 80, 86, 80, 56, 76, 17, 0, 0, 0,
	47, 1, 64, 0, 0, 7, 80, 148, 34, 23, 165, 255, 129, 136, 232, 127, 0, 0,
}

// noisyStaticWebPB64 is a valid 32x32 lossless WebP (3176 bytes) whose JPEG q82
// encoding is ~1337 bytes, used to test budget-driven WebP -> JPEG conversion.
const noisyStaticWebPB64 = "" +
	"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"

func makeBMPHeaderOnly(width, height int32) []byte {
	hdr := make([]byte, 54)
	copy(hdr[0:2], "BM")
	binary.LittleEndian.PutUint32(hdr[2:6], uint32(len(hdr)))
	binary.LittleEndian.PutUint32(hdr[10:14], 54)
	binary.LittleEndian.PutUint32(hdr[14:18], 40) // BITMAPINFOHEADER
	binary.LittleEndian.PutUint32(hdr[18:22], uint32(width))
	binary.LittleEndian.PutUint32(hdr[22:26], uint32(height))
	binary.LittleEndian.PutUint16(hdr[26:28], 1)  // planes
	binary.LittleEndian.PutUint16(hdr[28:30], 24) // bpp
	return hdr
}

func makeBMP32BitV4(width, height int, r, g, b, a uint8) []byte {
	const headerSize = 14 + 108
	pixelBytes := width * height * 4
	out := make([]byte, headerSize+pixelBytes)
	copy(out[0:2], "BM")
	binary.LittleEndian.PutUint32(out[2:6], uint32(len(out)))
	binary.LittleEndian.PutUint32(out[10:14], headerSize)
	binary.LittleEndian.PutUint32(out[14:18], 108) // BITMAPV4HEADER
	binary.LittleEndian.PutUint32(out[18:22], uint32(width))
	binary.LittleEndian.PutUint32(out[22:26], uint32(height))
	binary.LittleEndian.PutUint16(out[26:28], 1)
	binary.LittleEndian.PutUint16(out[28:30], 32)
	binary.LittleEndian.PutUint32(out[30:34], 3) // BI_BITFIELDS
	binary.LittleEndian.PutUint32(out[34:38], uint32(pixelBytes))
	// RGBA bitmasks in BGRA byte order (little-endian uint32 masks).
	binary.LittleEndian.PutUint32(out[54:58], 0x00FF0000) // R
	binary.LittleEndian.PutUint32(out[58:62], 0x0000FF00) // G
	binary.LittleEndian.PutUint32(out[62:66], 0x000000FF) // B
	binary.LittleEndian.PutUint32(out[66:70], 0xFF000000) // A
	for i := headerSize; i < len(out); i += 4 {
		out[i] = b
		out[i+1] = g
		out[i+2] = r
		out[i+3] = a
	}
	return out
}

func makeAnimatedWebPHeader() []byte {
	// RIFF + size + WEBP + VP8X (ANIM flag 0x02) + ANIM chunk
	buf := make([]byte, 12+18+14)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(len(buf)-8))
	copy(buf[8:12], "WEBP")
	copy(buf[12:16], "VP8X")
	binary.LittleEndian.PutUint32(buf[16:20], 10)
	buf[20] = 0x02 // animation flag
	// Canvas width - 1 = 9 (10px), height - 1 = 9 (10px)
	buf[24] = 9
	buf[27] = 9
	copy(buf[30:34], "ANIM")
	binary.LittleEndian.PutUint32(buf[34:38], 6)
	return buf
}

func makeVP8XHeaderOnly(width, height int) []byte {
	w := width - 1
	h := height - 1
	buf := make([]byte, 12+18)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(len(buf)-8))
	copy(buf[8:12], "WEBP")
	copy(buf[12:16], "VP8X")
	binary.LittleEndian.PutUint32(buf[16:20], 10)
	buf[24] = byte(w)
	buf[25] = byte(w >> 8)
	buf[26] = byte(w >> 16)
	buf[27] = byte(h)
	buf[28] = byte(h >> 8)
	buf[29] = byte(h >> 16)
	return buf
}

func TestInspectAndPrepareWebP(t *testing.T) {
	t.Parallel()

	dims, err := InspectImageBytes(tinyStaticWebP)
	if err != nil {
		t.Fatalf("InspectImageBytes(static WebP): %v", err)
	}
	if dims.Format != "webp" || dims.Width != 2 || dims.Height != 2 || dims.Pixels != 4 {
		t.Fatalf("unexpected WebP dims: %+v", dims)
	}
	out, mime, ok := PrepareModelImage(tinyStaticWebP, "image/webp", 1<<20)
	if !ok || mime != "image/webp" || !bytes.Equal(out, tinyStaticWebP) {
		t.Fatalf("small static WebP should pass through, ok=%v mime=%q", ok, mime)
	}

	// Oversized WebP compresses/re-encodes to JPEG.
	noisy, err := base64.StdEncoding.DecodeString(noisyStaticWebPB64)
	if err != nil {
		t.Fatal(err)
	}
	out, mime, ok = PrepareModelImage(noisy, "image/webp", 2500)
	if !ok || mime != "image/jpeg" || len(out) > 2500 {
		t.Fatalf("oversized WebP compression failed: ok=%v mime=%q len=%d", ok, mime, len(out))
	}
	if _, _, err := image.Decode(bytes.NewReader(out)); err != nil {
		t.Fatalf("re-encoded WebP->JPEG does not decode: %v", err)
	}

	// Oversized WebP dimensions fail closed.
	huge := makeVP8XHeaderOnly(MaxImageDimension+1, 10)
	if _, _, ok := PrepareModelImage(huge, "image/webp", 1<<20); ok {
		t.Fatal("oversized WebP header must be rejected")
	}

	// Animated WebP (VP8X + ANIM) is unsupported by x/image/webp and must fail closed.
	anim := makeAnimatedWebPHeader()
	if _, _, ok := PrepareModelImage(anim, "image/webp", 1<<20); ok {
		t.Fatal("animated WebP must fail closed")
	}
}

func TestInspectAndPrepareBMP(t *testing.T) {
	t.Parallel()

	src := image.NewRGBA(image.Rect(0, 0, 20, 20))
	want := color.RGBA{R: 180, G: 40, B: 60, A: 255}
	for y := 0; y < 20; y++ {
		for x := 0; x < 20; x++ {
			src.SetRGBA(x, y, want)
		}
	}
	var raw bytes.Buffer
	if err := bmp.Encode(&raw, src); err != nil {
		t.Fatal(err)
	}

	dims, err := InspectImageBytes(raw.Bytes())
	if err != nil {
		t.Fatalf("InspectImageBytes(BMP): %v", err)
	}
	if dims.Format != "bmp" || dims.Width != 20 || dims.Height != 20 {
		t.Fatalf("unexpected BMP dims: %+v", dims)
	}

	for _, tc := range []struct {
		name     string
		mime     string
		maxBytes int64
	}{
		{name: "small BMP within budget", mime: "image/bmp", maxBytes: 1 << 20},
		{name: "unlimited budget", mime: "image/bmp", maxBytes: 0},
		{name: "empty mime fallback", mime: "", maxBytes: 1 << 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			out, mime, ok := PrepareModelImage(raw.Bytes(), tc.mime, tc.maxBytes)
			if !ok || mime != "image/jpeg" {
				t.Fatalf("BMP must transcode to JPEG: ok=%v mime=%q", ok, mime)
			}
			decoded, format, err := image.Decode(bytes.NewReader(out))
			if err != nil || format != "jpeg" {
				t.Fatalf("decoded format=%q err=%v", format, err)
			}
			cr, cg, cb, _ := decoded.At(10, 10).RGBA()
			diff := absInt(int(cr>>8)-int(want.R)) +
				absInt(int(cg>>8)-int(want.G)) +
				absInt(int(cb>>8)-int(want.B))
			if diff > 30 {
				t.Fatalf("center pixel = (%d,%d,%d), want close to (%d,%d,%d)",
					cr>>8, cg>>8, cb>>8, want.R, want.G, want.B)
			}
		})
	}

	// 32-bit semi-transparent BMP composites over white when converting to JPEG.
	alphaBMP := makeBMP32BitV4(16, 16, 255, 0, 0, 128)
	out, mime, ok := PrepareModelImage(alphaBMP, "image/bmp", 1<<20)
	if !ok || mime != "image/jpeg" {
		t.Fatalf("32-bit alpha BMP must transcode to JPEG: ok=%v mime=%q", ok, mime)
	}
	decoded, _, err := image.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode alpha BMP output: %v", err)
	}
	cr, cg, cb, _ := decoded.At(8, 8).RGBA()
	if absInt(int(cr>>8)-255) > 8 || absInt(int(cg>>8)-127) > 8 || absInt(int(cb>>8)-127) > 8 {
		t.Fatalf("composited BMP pixel = (%d,%d,%d), want close to (255,127,127)", cr>>8, cg>>8, cb>>8)
	}

	// Huge BMP header and truncated BMP body must fail closed.
	huge := makeBMPHeaderOnly(50000, 50000)
	if _, _, ok := PrepareModelImage(huge, "image/bmp", 1<<20); ok {
		t.Fatal("50000x50000 BMP header must be rejected")
	}
	truncated := makeBMPHeaderOnly(10, 10)
	if _, _, ok := PrepareModelImage(truncated, "image/bmp", 1<<20); ok {
		t.Fatal("truncated BMP body must be rejected")
	}
	if _, _, ok := PrepareModelImage([]byte("BM"), "image/bmp", 1<<20); ok {
		t.Fatal("2-byte BMP header must be rejected")
	}
}
