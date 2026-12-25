package media

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"strings"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

const (
	// MaxImageDimension is the maximum width or height accepted for an image.
	// Header dimensions are checked before any full pixel decode.
	MaxImageDimension = 16384
	// MaxImagePixels is the per-image pixel ceiling (40 megapixels).
	MaxImagePixels int64 = 40_000_000
	// MaxTotalImagePixels is the cumulative pixel budget for one turn.
	MaxTotalImagePixels int64 = 80_000_000
)

var (
	ErrInvalidImageDimensions  = errors.New("invalid image dimensions")
	ErrImageDimensionsTooLarge = errors.New("image dimensions exceed limit")
	ErrUnsupportedImageFormat  = errors.New("unsupported or unrecognized image format")
)

// ImageDimensions is the lightweight metadata read from an image header
// without decoding the full pixel buffer.
type ImageDimensions struct {
	Width  int
	Height int
	Format string
	Pixels int64
}

// InspectImageReader reads only the image header using image.DecodeConfig and
// reports its dimensions. Unknown formats fail closed instead of being
// accepted without a pixel bound.
func InspectImageReader(r io.Reader) (ImageDimensions, error) {
	cfg, format, err := image.DecodeConfig(r)
	if err != nil {
		return ImageDimensions{}, fmt.Errorf("%w: %v", ErrUnsupportedImageFormat, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return ImageDimensions{}, fmt.Errorf("%w: %dx%d", ErrInvalidImageDimensions, cfg.Width, cfg.Height)
	}
	w, h := int64(cfg.Width), int64(cfg.Height)
	return ImageDimensions{
		Width:  cfg.Width,
		Height: cfg.Height,
		Format: format,
		Pixels: w * h,
	}, nil
}

// InspectImageBytes reads the image header from in-memory bytes.
func InspectImageBytes(data []byte) (ImageDimensions, error) {
	return InspectImageReader(bytes.NewReader(data))
}

// InspectImageFile reads the image header from a local file without decoding
// the full image.
func InspectImageFile(path string) (ImageDimensions, error) {
	f, err := os.Open(path)
	if err != nil {
		return ImageDimensions{}, err
	}
	defer f.Close()
	return InspectImageReader(f)
}

// ValidateImageDimensions enforces single-edge and total pixel limits.
func ValidateImageDimensions(dims ImageDimensions, maxPixels int64) error {
	if dims.Width <= 0 || dims.Height <= 0 {
		return fmt.Errorf("%w: %dx%d", ErrInvalidImageDimensions, dims.Width, dims.Height)
	}
	if dims.Width > MaxImageDimension || dims.Height > MaxImageDimension {
		return fmt.Errorf(
			"%w: %dx%d exceeds max dimension %d",
			ErrImageDimensionsTooLarge,
			dims.Width,
			dims.Height,
			MaxImageDimension,
		)
	}
	if maxPixels <= 0 {
		maxPixels = MaxImagePixels
	}
	pixels := int64(dims.Width) * int64(dims.Height)
	if pixels > maxPixels {
		return fmt.Errorf(
			"%w: %dx%d (%d pixels) exceeds max %d pixels",
			ErrImageDimensionsTooLarge,
			dims.Width,
			dims.Height,
			pixels,
			maxPixels,
		)
	}
	return nil
}

// PrepareModelImage optionally downsizes and re-encodes an image so the model
// copy fits the configured byte budget. The original file is never modified.
// Dimensions and pixel budget are validated from the header before any full
// decode; oversized or unrecognized images are rejected rather than passed
// through. BMP images are always re-encoded to JPEG because vision model APIs
// generally reject image/bmp. When another source format already fits, the
// original bytes and MIME are returned.
func PrepareModelImage(data []byte, mime string, maxBytes int64) ([]byte, string, bool) {
	dims, err := InspectImageBytes(data)
	if err != nil {
		return nil, "", false
	}
	if err := ValidateImageDimensions(dims, MaxImagePixels); err != nil {
		return nil, "", false
	}
	// Validate that the image can actually be decoded. Corrupt or truncated
	// images are rejected instead of being passed through unchanged.
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", false
	}
	trimmedMIME := strings.TrimSpace(mime)
	forceJPEG := dims.Format == "bmp" ||
		strings.EqualFold(trimmedMIME, "image/bmp") ||
		strings.EqualFold(trimmedMIME, "image/x-ms-bmp")
	if !forceJPEG && (maxBytes <= 0 || int64(len(data)) <= maxBytes) {
		return data, mime, true
	}
	for _, maxDim := range []int{2048, 1600, 1280, 1024, 768, 512} {
		dst, scaleErr := scaleImageOverWhite(img, maxDim)
		if scaleErr != nil {
			if forceJPEG {
				return nil, "", false
			}
			return data, mime, true
		}
		for _, quality := range []int{82, 72, 60} {
			var buf bytes.Buffer
			if encErr := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: quality}); encErr != nil {
				if forceJPEG {
					return nil, "", false
				}
				return data, mime, true
			}
			out := buf.Bytes()
			if maxBytes <= 0 || int64(len(out)) <= maxBytes {
				return out, "image/jpeg", true
			}
		}
	}
	return nil, "", false
}

func scaleImageOverWhite(img image.Image, maxDim int) (*image.RGBA, error) {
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
			// bilinear returns 8-bit NRGBA channels stored in uint16.
			alpha := float64(a) / 255.0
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
	return dst, nil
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
},
) struct{ R, G, B, A uint8 } {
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
