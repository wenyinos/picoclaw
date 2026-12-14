package agent

import (
	"errors"
	"fmt"
	"os"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/media"
)

// errImagePixelBudget marks a cumulative pixel-budget rejection that happens
// before any full image decode.
var errImagePixelBudget = errors.New("image pixel budget exceeded")

// imageInputPolicy is the runtime view of tools.image_input. Zero values keep
// the legacy behavior for callers that never pass a policy.
type imageInputPolicy struct {
	enabled        bool
	maxSource      int64
	maxModel       int64
	maxTotal       int64
	maxPerTurn     int
	maxTotalPixels int64
}

func defaultImageInputPolicy() imageInputPolicy {
	return imageInputPolicy{
		enabled:        true,
		maxSource:      config.DefaultImageMaxSourceBytes,
		maxModel:       config.DefaultImageMaxModelBytes,
		maxTotal:       config.DefaultImageMaxTotalModelBytes,
		maxPerTurn:     config.DefaultImageMaxPerMessage,
		maxTotalPixels: media.MaxTotalImagePixels,
	}
}

func imagePolicyFromConfig(cfg *config.Config) imageInputPolicy {
	if cfg == nil {
		return defaultImageInputPolicy()
	}
	ic := cfg.Tools.ImageInput
	if !ic.IsEnabled() {
		return imageInputPolicy{}
	}
	return imageInputPolicy{
		enabled:        true,
		maxSource:      ic.EffectiveMaxSourceBytes(),
		maxModel:       ic.EffectiveMaxModelImageBytes(),
		maxTotal:       ic.EffectiveMaxTotalModelBytes(),
		maxPerTurn:     ic.EffectiveMaxImagesPerMessage(),
		maxTotalPixels: media.MaxTotalImagePixels,
	}
}

type imageBudget struct {
	count  int
	bytes  int64
	pixels int64
}

// prepare reads, validates and optionally compresses one image for the model.
func (p imageInputPolicy) prepare(
	localPath, mime string,
	info os.FileInfo,
	hardLimit int,
) ([]byte, string, bool) {
	if !p.enabled {
		return nil, "", true
	}
	data, outMime, _, err := p.prepareWithBudget(localPath, mime, info, hardLimit, nil)
	if err != nil {
		return nil, "", false
	}
	return data, outMime, true
}

// prepareWithBudget validates source bytes, header dimensions and the
// cumulative pixel budget before reading/decoding the full image.
func (p imageInputPolicy) prepareWithBudget(
	localPath, mime string,
	info os.FileInfo,
	hardLimit int,
	budget *imageBudget,
) ([]byte, string, int64, error) {
	if !p.enabled {
		return nil, "", 0, nil
	}
	if info.Size() > p.maxSource {
		return nil, "", 0, fmt.Errorf("source image too large: %d bytes (max %d)", info.Size(), p.maxSource)
	}
	if hardLimit > 0 && info.Size() > int64(hardLimit) {
		return nil, "", 0, fmt.Errorf("image exceeds media limit: %d bytes (max %d)", info.Size(), hardLimit)
	}

	dims, err := media.InspectImageFile(localPath)
	if err != nil {
		return nil, "", 0, err
	}
	if err := media.ValidateImageDimensions(dims, media.MaxImagePixels); err != nil {
		return nil, "", 0, err
	}
	maxTotalPixels := p.maxTotalPixels
	if maxTotalPixels <= 0 {
		maxTotalPixels = media.MaxTotalImagePixels
	}
	if budget != nil && budget.pixels+dims.Pixels > maxTotalPixels {
		return nil, "", 0, fmt.Errorf(
			"%w: used=%d current=%d max=%d",
			errImagePixelBudget,
			budget.pixels,
			dims.Pixels,
			maxTotalPixels,
		)
	}

	data, err := os.ReadFile(localPath)
	if err != nil {
		return nil, "", 0, err
	}
	out, outMime, ok := media.PrepareModelImage(data, mime, p.maxModel)
	if !ok {
		return nil, "", 0, fmt.Errorf("image cannot be prepared within policy limits")
	}
	return out, outMime, dims.Pixels, nil
}
