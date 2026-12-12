package media

import (
	"bytes"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"math"
)

// PrepareModelImage optionally downsizes and re-encodes an image so the model
// copy fits the configured byte budget. The original file is never modified.
// When the source already fits, the original bytes and MIME are returned.
// Formats without a standard decoder (for example WebP) are returned unchanged
// and the caller decides whether to skip them.
func PrepareModelImage(data []byte, mime string, maxBytes int64) ([]byte, string, bool) {
	if maxBytes <= 0 || int64(len(data)) <= maxBytes {
		return data, mime, true
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		// Formats without a standard decoder (for example WebP) cannot be
		// resized here. Reject an oversized copy rather than silently sending
		// bytes above the configured budget.
		return nil, "", false
	}
	for _, maxDim := range []int{2048, 1600, 1280, 1024, 768, 512} {
		for _, quality := range []int{82, 72, 60} {
			out, encErr := encodeJPEGScaled(img, maxDim, quality)
			if encErr != nil {
				return data, mime, true
			}
			if int64(len(out)) <= maxBytes {
				return out, "image/jpeg", true
			}
		}
	}
	return nil, "", false
}

func encodeJPEGScaled(img image.Image, maxDim, quality int) ([]byte, error) {
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return nil, image.ErrFormat
	}
	scale := 1.0
	if w > maxDim || h > maxDim {
		scale = math.Min(float64(maxDim)/float64(w), float64(maxDim)/float64(h))
	}
	tw := int(math.Max(1, math.Round(float64(w)*scale)))
	th := int(math.Max(1, math.Round(float64(h)*scale)))
	dst := image.NewRGBA(image.Rect(0, 0, tw, th))
	// Bilinear sampling with alpha compositing over white for JPEG.
	for y := 0; y < th; y++ {
		sy := (float64(y)+0.5)/float64(th)*float64(h) - 0.5
		for x := 0; x < tw; x++ {
			sx := (float64(x)+0.5)/float64(tw)*float64(w) - 0.5
			r, g, b, a := bilinear(img, bounds, sx, sy)
			// Composite against white.
			alpha := float64(a) / 65535.0
			rr := uint8(math.Round(float64(r)*alpha + 255*(1-alpha)))
			gg := uint8(math.Round(float64(g)*alpha + 255*(1-alpha)))
			bb := uint8(math.Round(float64(b)*alpha + 255*(1-alpha)))
			i := dst.PixOffset(x, y)
			dst.Pix[i] = rr
			dst.Pix[i+1] = gg
			dst.Pix[i+2] = bb
			dst.Pix[i+3] = 255
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func bilinear(img image.Image, bounds image.Rectangle, x, y float64) (uint16, uint16, uint16, uint16) {
	x0 := int(math.Floor(x))
	y0 := int(math.Floor(y))
	x1 := x0 + 1
	y1 := y0 + 1
	x0 = clampInt(x0, bounds.Min.X, bounds.Max.X-1)
	x1 = clampInt(x1, bounds.Min.X, bounds.Max.X-1)
	y0 = clampInt(y0, bounds.Min.Y, bounds.Max.Y-1)
	y1 = clampInt(y1, bounds.Min.Y, bounds.Max.Y-1)
	fx := x - math.Floor(x)
	fy := y - math.Floor(y)
	// image.Image.At returns premultiplied values for RGBA; convert back for
	// stable colors across source formats.
	c00 := toNRGBA(img.At(x0, y0))
	c10 := toNRGBA(img.At(x1, y0))
	c01 := toNRGBA(img.At(x0, y1))
	c11 := toNRGBA(img.At(x1, y1))
	w00 := (1 - fx) * (1 - fy)
	w10 := fx * (1 - fy)
	w01 := (1 - fx) * fy
	w11 := fx * fy
	return uint16(float64(c00.R)*w00 + float64(c10.R)*w10 + float64(c01.R)*w01 + float64(c11.R)*w11 + 0.5),
		uint16(float64(c00.G)*w00 + float64(c10.G)*w10 + float64(c01.G)*w01 + float64(c11.G)*w11 + 0.5),
		uint16(float64(c00.B)*w00 + float64(c10.B)*w10 + float64(c01.B)*w01 + float64(c11.B)*w11 + 0.5),
		uint16(float64(c00.A)*w00 + float64(c10.A)*w10 + float64(c01.A)*w01 + float64(c11.A)*w11 + 0.5)
}

func toNRGBA(c interface {
	RGBA() (uint32, uint32, uint32, uint32)
}) struct{ R, G, B, A uint8 } {
	r, g, b, a := c.RGBA()
	if a == 0 {
		return struct{ R, G, B, A uint8 }{0, 0, 0, 0}
	}
	return struct{ R, G, B, A uint8 }{
		R: uint8((r * 0xffff / a) >> 8),
		G: uint8((g * 0xffff / a) >> 8),
		B: uint8((b * 0xffff / a) >> 8),
		A: uint8(a >> 8),
	}
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
