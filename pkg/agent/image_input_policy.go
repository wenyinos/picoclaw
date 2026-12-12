package agent

import (
	"os"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/media"
)

// imageInputPolicy is the runtime view of tools.image_input. Zero values keep
// the legacy behavior for callers that never pass a policy.
type imageInputPolicy struct {
	enabled    bool
	maxSource  int64
	maxModel   int64
	maxTotal   int64
	maxPerTurn int
}

func defaultImageInputPolicy() imageInputPolicy {
	return imageInputPolicy{
		enabled:    true,
		maxSource:  config.DefaultImageMaxSourceBytes,
		maxModel:   config.DefaultImageMaxModelBytes,
		maxTotal:   config.DefaultImageMaxTotalModelBytes,
		maxPerTurn: config.DefaultImageMaxPerMessage,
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
		enabled:    true,
		maxSource:  ic.EffectiveMaxSourceBytes(),
		maxModel:   ic.EffectiveMaxModelImageBytes(),
		maxTotal:   ic.EffectiveMaxTotalModelBytes(),
		maxPerTurn: ic.EffectiveMaxImagesPerMessage(),
	}
}

type imageBudget struct {
	count int
	bytes int64
}

// prepare reads, validates and optionally compresses one image for the model.
func (p imageInputPolicy) prepare(localPath, mime string, info os.FileInfo, hardLimit int) ([]byte, string, bool) {
	if !p.enabled {
		return nil, "", true
	}
	if info.Size() > p.maxSource {
		return nil, "", false
	}
	if hardLimit > 0 && info.Size() > int64(hardLimit) {
		return nil, "", false
	}
	data, err := os.ReadFile(localPath)
	if err != nil {
		return nil, "", false
	}
	return media.PrepareModelImage(data, mime, p.maxModel)
}
