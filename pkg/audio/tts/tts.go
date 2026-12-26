package tts

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/media"
	"github.com/sipeed/picoclaw/pkg/providers"
)

type TTSProvider interface {
	Name() string
	Synthesize(ctx context.Context, text string) (io.ReadCloser, error)
}

// RequestTTSProvider is implemented by providers that support voice-specific
// modes without mutating shared state between calls.
type RequestTTSProvider interface {
	SynthesizeWithRequest(ctx context.Context, req SynthesisRequest) (*SynthesisResult, error)
}

// VoiceDesignModeProvider reports how MiMo design-mode descriptions are chosen.
type VoiceDesignModeProvider interface {
	VoiceDesignMode() string
}

// VoiceInstructionModeProvider reports how Qwen style instructions are chosen.
type VoiceInstructionModeProvider interface {
	VoiceInstructionMode() string
}

// VoiceModeProvider reports the provider's configured default synthesis mode.
type VoiceModeProvider interface {
	DefaultVoiceMode() string
}

type SynthesisRequest struct {
	Mode                string
	Text                string
	Voice               string
	Style               string
	VoiceDescription    string
	OptimizeTextPreview *bool
}

type SynthesisResult struct {
	Stream           io.ReadCloser
	FileExt          string
	ContentType      string
	FinalTextPreview string
}

type ttsAudioMetaProvider interface {
	AudioFileMeta() (fileExt string, contentType string)
}

func providerFromModelConfig(mc *config.ModelConfig) TTSProvider {
	if mc == nil || mc.APIKey() == "" {
		return nil
	}

	protocol, modelID := providers.ExtractProtocol(mc)
	if modelID == "" {
		modelID = strings.TrimSpace(mc.Model)
	}

	switch protocol {
	case "mimo":
		return NewMimoTTSProvider(mc.APIKey(), providers.ResolveAPIBase(mc), modelID, mc.Proxy)
	default:
		return NewOpenAITTSProviderWithOptions(
			mc.APIKey(),
			providers.ResolveAPIBase(mc),
			mc.Proxy,
			modelID,
			openAITTSOptionsFromModelConfig(mc),
		)
	}
}

func openAITTSOptionsFromModelConfig(mc *config.ModelConfig) OpenAITTSOptions {
	options := OpenAITTSOptions{}
	if mc == nil || mc.ExtraBody == nil {
		return options
	}

	if voice, ok := mc.ExtraBody["voice"].(string); ok {
		options.Voice = strings.TrimSpace(voice)
	}
	if responseFormat, ok := mc.ExtraBody["response_format"].(string); ok {
		options.ResponseFormat = strings.TrimSpace(responseFormat)
	}
	return options
}

// ResolveTTS returns the configured direct-provider TTS instance. If the new
// active_provider is empty, it falls back to the legacy model_list path.
func ResolveTTS(cfg *config.Config) (TTSProvider, error) {
	if cfg == nil {
		return nil, nil
	}

	active := strings.TrimSpace(cfg.Voice.TTS.ActiveProvider)
	if active != "" {
		profile, ok := cfg.Voice.TTS.Providers[active]
		if !ok {
			return nil, fmt.Errorf("voice tts provider %q is not configured", active)
		}
		return NewProviderFromProfile(active, profile)
	}

	return detectLegacyTTS(cfg), nil
}

// NewProviderFromProfile builds a direct provider from an explicit profile.
// It is also used by the explicit configuration test endpoint and never makes
// an external request by itself.
func NewProviderFromProfile(
	providerID string,
	profile config.VoiceTTSProviderConfig,
) (TTSProvider, error) {
	switch providerID {
	case ProviderMimo:
		return NewMimoTTSProviderFromConfig(profile)
	case ProviderQwenAudio:
		return NewQwenTTSProviderFromConfig(profile)
	case ProviderVoiceStudio:
		return NewVoiceStudioTTSProviderFromConfig(profile)
	case ProviderOpenAI:
		return NewOpenAITTSProviderFromConfig(profile)
	default:
		return nil, fmt.Errorf("unsupported voice tts provider %q", providerID)
	}
}

func detectLegacyTTS(cfg *config.Config) TTSProvider {
	if cfg == nil {
		return nil
	}

	if modelName := strings.TrimSpace(cfg.Voice.TTSModelName); modelName != "" {
		if mc, err := cfg.GetModelConfig(modelName); err == nil {
			if provider := providerFromModelConfig(mc); provider != nil {
				return provider
			}
		}
	}

	for _, mc := range cfg.ModelList {
		if strings.Contains(strings.ToLower(mc.Model), "tts") && mc.APIKey() != "" {
			if provider := providerFromModelConfig(mc); provider != nil {
				return provider
			}
		}
	}
	return nil
}

// DetectTTS is the compatibility wrapper used by startup availability checks.
func DetectTTS(cfg *config.Config) TTSProvider {
	provider, _ := ResolveTTS(cfg)
	return provider
}

// SynthesizeAndStore synthesizes text to speech and registers it in the media store.
func SynthesizeAndStore(
	ctx context.Context,
	provider TTSProvider,
	store media.MediaStore,
	text string,
	filename string,
	channel string,
	chatID string,
) (string, error) {
	if provider == nil {
		return "", fmt.Errorf("tts provider is not configured")
	}

	stream, err := provider.Synthesize(ctx, text)
	if err != nil {
		return "", fmt.Errorf("tts synthesize failed: %w", err)
	}

	fileExt := ".ogg"
	contentType := "audio/ogg"
	if provider.Name() == "mimo-tts" {
		fileExt = ".mp3"
		contentType = "audio/mpeg"
	}
	if metaProvider, ok := stream.(ttsAudioMetaProvider); ok {
		if ext, ct := metaProvider.AudioFileMeta(); ext != "" && ct != "" {
			fileExt = ext
			contentType = ct
		}
	}

	return storeAudioStream(stream, store, filename, channel, chatID, fileExt, contentType)
}

// StoreSynthesisResult validates and stores a request-based synthesis result.
func StoreSynthesisResult(
	result *SynthesisResult,
	store media.MediaStore,
	filename string,
	channel string,
	chatID string,
) (string, error) {
	if result == nil || result.Stream == nil {
		return "", fmt.Errorf("tts synthesis result is empty")
	}
	if strings.TrimSpace(result.FileExt) == "" || strings.TrimSpace(result.ContentType) == "" {
		_ = result.Stream.Close()
		return "", fmt.Errorf("tts synthesis result is missing audio metadata")
	}
	return storeAudioStream(result.Stream, store, filename, channel, chatID, result.FileExt, result.ContentType)
}

func mediaWriteDir(store media.MediaStore) string {
	if provider, ok := store.(interface{ Dir() string }); ok {
		if dir := strings.TrimSpace(provider.Dir()); dir != "" {
			return dir
		}
	}
	return media.TempDir()
}

func storeAudioStream(
	stream io.ReadCloser,
	store media.MediaStore,
	filename string,
	channel string,
	chatID string,
	fileExt string,
	contentType string,
) (string, error) {
	if stream == nil {
		return "", fmt.Errorf("tts synthesis result is empty")
	}
	defer stream.Close()

	if store == nil {
		return "", fmt.Errorf("media store not configured")
	}
	if channel == "" || chatID == "" {
		return "", fmt.Errorf("no target channel/chat available")
	}

	dir := mediaWriteDir(store)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("failed to create media cache dir: %w", err)
	}

	file, err := os.CreateTemp(dir, "tts-*"+fileExt)
	if err != nil {
		return "", fmt.Errorf("failed to create temp file: %w", err)
	}

	removeTemp := true
	defer func() {
		if removeTemp {
			_ = os.Remove(file.Name())
		}
	}()

	written, err := io.Copy(file, io.LimitReader(stream, maxAudioBytes+1))
	if err != nil {
		_ = file.Close()
		return "", fmt.Errorf("failed to write tts audio: %w", err)
	}
	if written > maxAudioBytes {
		_ = file.Close()
		return "", fmt.Errorf("tts audio exceeds %d byte limit", maxAudioBytes)
	}

	err = file.Close()
	if err != nil {
		return "", fmt.Errorf("failed to close tts audio file: %w", err)
	}

	filename = strings.TrimSpace(filename)
	if filename == "" {
		filename = fmt.Sprintf("tts-%d%s", time.Now().Unix(), fileExt)
	}

	ext := strings.ToLower(filepath.Ext(filename))
	if ext == "" {
		filename += fileExt
	} else if ext != fileExt {
		filename = strings.TrimSuffix(filename, filepath.Ext(filename)) + fileExt
	}

	scope := fmt.Sprintf("tool:send_tts:%s:%s:%d", channel, chatID, time.Now().UnixNano())
	ref, err := store.Store(file.Name(), media.MediaMeta{
		Filename:      filename,
		ContentType:   contentType,
		Source:        "tool:send_tts",
		CleanupPolicy: media.CleanupPolicyDeleteOnCleanup,
	}, scope)
	if err != nil {
		return "", fmt.Errorf("failed to register audio: %w", err)
	}
	removeTemp = false

	return ref, nil
}
