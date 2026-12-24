package imagegen

import (
	"context"
	"fmt"
	"strings"

	"github.com/sipeed/picoclaw/pkg/config"
)

// Request describes one image generation request.
type Request struct {
	Prompt      string
	Count       int
	AspectRatio string
	Quality     string
}

// Provider generates images from a text prompt and returns their URLs or data
// URIs. Downloads and media-store registration are owned by the tool layer.
type Provider interface {
	Name() string
	Generate(ctx context.Context, req Request) ([]string, error)
}

// ResolveProvider builds the configured active provider.
func ResolveProvider(cfg *config.Config) (Provider, string, error) {
	if cfg == nil {
		return nil, "", fmt.Errorf("image generation config is not loaded")
	}
	active := strings.TrimSpace(cfg.Tools.GenerateImage.ActiveProvider)
	if active == "" {
		return nil, "", fmt.Errorf("image generation active provider is not configured")
	}
	profile, ok := cfg.Tools.GenerateImage.Providers[active]
	if !ok {
		return nil, active, fmt.Errorf("image generation provider %q is not configured", active)
	}
	provider, err := NewProviderFromConfig(active, profile)
	if err != nil {
		return nil, active, err
	}
	return provider, active, nil
}

// NewProviderFromConfig builds a provider from an explicit profile. It is also
// used by the dashboard configuration surface.
func NewProviderFromConfig(providerID string, profile config.GenerateImageProviderConfig) (Provider, error) {
	switch providerID {
	case config.ImageProviderTeleAI:
		return NewTeleAIProvider(profile)
	case config.ImageProviderAgnes:
		return NewAgnesProvider(profile)
	default:
		return nil, fmt.Errorf("unsupported image generation provider %q", providerID)
	}
}
