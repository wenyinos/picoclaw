package tts

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/sipeed/picoclaw/pkg/config"
)

const (
	ProviderMimo        = "mimo"
	ProviderQwenAudio   = "qwen-audio-tts"
	ProviderVoiceStudio = "voice-studio"
	ProviderOpenAI      = "openai"

	ModePreset = "preset"
	ModeStyle  = "style"
	ModeDesign = "design"

	ModeSourceCustom = "custom"
	ModeSourceAuto   = "auto"

	VoiceDesignModeCustom = ModeSourceCustom
	VoiceDesignModeAuto   = ModeSourceAuto
	InstructionModeCustom = ModeSourceCustom
	InstructionModeAuto   = ModeSourceAuto
)

func normalizeModeSource(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", ModeSourceCustom:
		return ModeSourceCustom, nil
	case ModeSourceAuto:
		return ModeSourceAuto, nil
	default:
		return "", fmt.Errorf("unsupported custom/auto mode %q", value)
	}
}

func effectiveModeSource(value string) string {
	mode, err := normalizeModeSource(value)
	if err != nil {
		return ModeSourceCustom
	}
	return mode
}

func normalizeVoiceDesignMode(value string) (string, error) {
	return normalizeModeSource(value)
}

func effectiveVoiceDesignMode(value string) string {
	return effectiveModeSource(value)
}

func normalizeInstructionMode(value string) (string, error) {
	return normalizeModeSource(value)
}

func effectiveInstructionMode(value string) string {
	return effectiveModeSource(value)
}

// EffectiveVoiceDesignMode reports the normalized design-description source.
// An empty value keeps backward compatibility with the custom preset.
func EffectiveVoiceDesignMode(value string) string {
	return effectiveVoiceDesignMode(value)
}

// EffectiveInstructionMode reports the normalized Qwen style-instruction
// source. An empty value keeps backward compatibility with the custom preset.
func EffectiveInstructionMode(value string) string {
	return effectiveInstructionMode(value)
}

// ProviderPreset describes the editable defaults shown by the voice settings
// page. Runtime providers never use these values implicitly.
type ProviderPreset struct {
	ID             string                `json:"id"`
	BaseURL        string                `json:"base_url"`
	Model          string                `json:"model"`
	DesignModel    string                `json:"design_model,omitempty"`
	DefaultVoice   string                `json:"default_voice"`
	SampleRate     int                   `json:"sample_rate,omitempty"`
	SupportedModes []string              `json:"supported_modes"`
	Voices         []ProviderVoiceOption `json:"voices,omitempty"`
}

type ProviderVoiceOption struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Language string `json:"language,omitempty"`
	Gender   string `json:"gender,omitempty"`
}

func mimoVoiceOptions() []ProviderVoiceOption {
	return []ProviderVoiceOption{
		{ID: "mimo_default", Label: "MiMo Default"},
		{ID: "冰糖", Label: "冰糖", Language: "Chinese", Gender: "Female"},
		{ID: "茉莉", Label: "茉莉", Language: "Chinese", Gender: "Female"},
		{ID: "苏打", Label: "苏打", Language: "Chinese", Gender: "Male"},
		{ID: "白桦", Label: "白桦", Language: "Chinese", Gender: "Male"},
		{ID: "Mia", Label: "Mia", Language: "English", Gender: "Female"},
		{ID: "Chloe", Label: "Chloe", Language: "English", Gender: "Female"},
		{ID: "Milo", Label: "Milo", Language: "English", Gender: "Male"},
		{ID: "Dean", Label: "Dean", Language: "English", Gender: "Male"},
	}
}

func qwenAudioVoiceOptions() []ProviderVoiceOption {
	// Official qwen-audio-3.1-tts-flash system voices. The list is tied to the
	// configured model; the voice field remains freely editable for other models.
	return []ProviderVoiceOption{
		{ID: "longanhuan_v3.1", Label: "龙安欢_v3.1"},
		{ID: "longanlingxin_v3.1", Label: "龙安灵心_v3.1"},
		{ID: "longanfengyue_v3.1", Label: "龙安风悦_v3.1"},
		{ID: "xunanchuan_v3.1", Label: "许南川"},
		{ID: "yuxiaoyun_v3.1", Label: "于小云"},
		{ID: "qiaoxiaojiao_v3.1", Label: "乔小娇"},
		{ID: "xiaxiaochen_v3.1", Label: "夏小晨"},
		{ID: "anmingyuan_v3.1", Label: "安明远"},
		{ID: "wenhuaiqing_v3.1", Label: "温怀清"},
		{ID: "anxiaolan_v3.1", Label: "安小岚"},
		{ID: "xieshurou_v3.1", Label: "谢舒柔"},
		{ID: "baiqinglan_v3.1", Label: "白清岚"},
		{ID: "xuyuyuan_v3.1", Label: "许玉远"},
		{ID: "anruorou_v3.1", Label: "安若柔"},
		{ID: "wenhuaizhi_v3.1", Label: "闻怀之"},
		{ID: "xiaoxingzhi_v3.1", Label: "萧行之"},
		{ID: "guyunshu_v3.1", Label: "顾云舒"},
		{ID: "huozhuoshi_v3.1", Label: "霍拙石"},
		{ID: "yeqinghe_v3.1", Label: "叶清禾"},
		{ID: "yunhuanhuan_v3.1", Label: "云欢欢"},
		{ID: "xuxiaoqiao_v3.1", Label: "徐小俏"},
		{ID: "baianran_v3.1", Label: "白安然"},
		{ID: "xuyanchu_v3.1", Label: "许言初"},
		{ID: "yezhiqing_v3.1", Label: "叶知晴"},
		{ID: "andi_v3.1", Label: "安迪"},
		{ID: "anyuqing_v3.1", Label: "安语晴"},
		{ID: "linxiaoling_v3.1", Label: "林小灵"},
		{ID: "longfeifei_v3.1", Label: "龙菲菲_v3.1"},
		{ID: "longjing_v3.1", Label: "龙婧_v3.1"},
		{ID: "longqiang_v3.1", Label: "龙嫱_v3.1"},
		{ID: "longyan_v3.1", Label: "龙颜_v3.1"},
		{ID: "longxiaobai_v3.1", Label: "龙小白_v3.1"},
		{ID: "longyue_v3.1", Label: "龙悦_v3.1"},
		{ID: "longcheng_v3.1", Label: "龙橙_v3.1"},
		{ID: "longlaotie_v3.1", Label: "龙老铁_v3.1"},
		{ID: "longshao_v3.1", Label: "龙邵_v3.1"},
		{ID: "longshu_v3.1", Label: "龙书_v3.1"},
		{ID: "longze_v3.1", Label: "龙泽_v3.1"},
		{ID: "longhao_v3.1", Label: "龙浩_v3.1"},
		{ID: "longjin_v3.1", Label: "龙津_v3.1"},
		{ID: "longnan_v3.1", Label: "龙楠_v3.1"},
		{ID: "longshuo_v3.1", Label: "龙硕_v3.1"},
		{ID: "longtian_v3.1", Label: "龙天_v3.1"},
		{ID: "longxiaocheng_v3.1", Label: "龙小诚_v3.1"},
		{ID: "longke_v3.1", Label: "龙可_v3.1"},
		{ID: "loongbella_v3.1", Label: "Bella_v3.1"},
		{ID: "Emily_v3.1", Label: "Emily"},
		{ID: "Luna_v3.1", Label: "Luna"},
		{ID: "Eric_v3.1", Label: "Eric"},
		{ID: "Luca_v3.1", Label: "Luca"},
		{ID: "Abby_v3.1", Label: "Abby"},
		{ID: "Annie_v3.1", Label: "Annie"},
		{ID: "Ava_v3.1", Label: "Ava"},
		{ID: "Beth_v3.1", Label: "Beth"},
		{ID: "Betty_v3.1", Label: "Betty"},
		{ID: "Cally_v3.1", Label: "Cally"},
		{ID: "Cindy_v3.1", Label: "Cindy"},
		{ID: "Donna_v3.1", Label: "Donna"},
		{ID: "Andy_v3.1", Label: "Andy"},
		{ID: "Brian_v3.1", Label: "Brian"},
		{ID: "David_v3.1", Label: "David"},
		{ID: "longanyuanfei_v3.1", Label: "龙安元妃_v3.1"},
		{ID: "longjielidou_v3.1", Label: "龙杰力豆_v3.1"},
		{ID: "longanlingxi_v3.1", Label: "龙安灵希_v3.1"},
		{ID: "longhuohuo_v3.1", Label: "龙火火_v3.1"},
		{ID: "longyingtao_v3.1", Label: "龙应桃_v3.1"},
		{ID: "longanya_v3.1", Label: "龙安雅_v3.1"},
		{ID: "longwan_v3.1", Label: "龙婉_v3.1"},
		{ID: "longxing_v3.1", Label: "龙星_v3.1"},
		{ID: "longhua_v3.1", Label: "龙华_v3.1"},
		{ID: "longhan_v3.1", Label: "龙寒_v3.1"},
		{ID: "longanzhi_v3.1", Label: "龙安智_v3.1"},
		{ID: "longzhe_v3.1", Label: "龙哲_v3.1"},
		{ID: "longanyang_v3.1", Label: "龙安洋_v3.1"},
		{ID: "libai_v3.1", Label: "李白_v3.1"},
		{ID: "longling_v3.1", Label: "龙铃_v3.1"},
		{ID: "longniuniu_v3.1", Label: "龙牛牛_v3.1"},
		{ID: "longshanshan_v3.1", Label: "龙闪闪_v3.1"},
		{ID: "longpaopao_v3.1", Label: "龙泡泡_v3.1"},
		{ID: "loongstella_v3.1", Label: "loongstella_v3.1"},
		{ID: "longyuan_v3.1", Label: "龙媛_v3.1"},
		{ID: "longmiao_v3.1", Label: "龙妙_v3.1"},
		{ID: "longsanshu_v3.1", Label: "龙三叔_v3.1"},
		{ID: "longanli_v3.1", Label: "龙安莉_v3.1"},
		{ID: "longanwen_v3.1", Label: "龙安温_v3.1"},
		{ID: "longanlang_v3.1", Label: "龙安朗_v3.1"},
		{ID: "longxiaoxia_v3.1", Label: "龙小夏_v3.1"},
		{ID: "longanchong_v3.1", Label: "龙安冲_v3.1"},
	}
}

func openAIVoiceOptions() []ProviderVoiceOption {
	return []ProviderVoiceOption{
		{ID: "alloy", Label: "Alloy"},
		{ID: "ash", Label: "Ash"},
		{ID: "ballad", Label: "Ballad"},
		{ID: "coral", Label: "Coral"},
		{ID: "echo", Label: "Echo"},
		{ID: "fable", Label: "Fable"},
		{ID: "nova", Label: "Nova"},
		{ID: "onyx", Label: "Onyx"},
		{ID: "sage", Label: "Sage"},
		{ID: "shimmer", Label: "Shimmer"},
		{ID: "verse", Label: "Verse"},
	}
}

func ProviderPresets() []ProviderPreset {
	return []ProviderPreset{
		{
			ID:             ProviderMimo,
			BaseURL:        "https://api.xiaomimimo.com/v1",
			Model:          "mimo-v2.5-tts",
			DesignModel:    "mimo-v2.5-tts-voicedesign",
			DefaultVoice:   "mimo_default",
			SupportedModes: []string{ModePreset, ModeStyle, ModeDesign},
			Voices:         mimoVoiceOptions(),
		},
		{
			ID:             ProviderQwenAudio,
			BaseURL:        "https://dashscope.aliyuncs.com/compatible-mode/v1",
			Model:          "qwen-audio-3.1-tts-flash",
			DefaultVoice:   "longanhuan_v3.1",
			SampleRate:     24000,
			SupportedModes: []string{ModePreset, ModeStyle},
			Voices:         qwenAudioVoiceOptions(),
		},
		{
			ID:             ProviderVoiceStudio,
			BaseURL:        "https://convai-platform.aliyuncs.com",
			Model:          "cosyvoice-v3-flash",
			SampleRate:     24000,
			SupportedModes: []string{ModePreset, ModeStyle},
		},
		{
			ID:             ProviderOpenAI,
			BaseURL:        "https://api.openai.com/v1",
			Model:          "gpt-4o-mini-tts",
			DefaultVoice:   "alloy",
			SupportedModes: []string{ModePreset},
			Voices:         openAIVoiceOptions(),
		},
	}
}

func ProviderPresetByID(id string) (ProviderPreset, bool) {
	for _, preset := range ProviderPresets() {
		if preset.ID == id {
			return preset, true
		}
	}
	return ProviderPreset{}, false
}

func SupportedModes(providerID string) []string {
	preset, ok := ProviderPresetByID(providerID)
	if !ok {
		return nil
	}
	return append([]string(nil), preset.SupportedModes...)
}

func supportsMode(providerID, mode string) bool {
	for _, supported := range SupportedModes(providerID) {
		if supported == mode {
			return true
		}
	}
	return false
}

func validateAbsoluteBaseURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("base URL is required")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid base URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("base URL scheme must be http or https")
	}
	if u.Host == "" {
		return nil, fmt.Errorf("base URL host is required")
	}
	if u.User != nil {
		return nil, fmt.Errorf("base URL must not contain user information")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("base URL must not contain query or fragment")
	}
	return u, nil
}

func resolveMimoEndpoint(raw string) (string, error) {
	u, err := validateAbsoluteBaseURL(raw)
	if err != nil {
		return "", err
	}
	path := strings.TrimRight(u.Path, "/")
	if path == "" {
		return "", fmt.Errorf("MiMo base URL must include an API path such as /v1")
	}
	if strings.HasSuffix(path, "/chat/completions") {
		return "", fmt.Errorf("MiMo base URL must not include /chat/completions")
	}
	u.Path = path + "/chat/completions"
	u.RawPath = ""
	return u.String(), nil
}

func resolveQwenEndpoint(raw string) (string, error) {
	u, err := validateAbsoluteBaseURL(raw)
	if err != nil {
		return "", err
	}
	path := strings.TrimRight(u.Path, "/")
	if path != "/compatible-mode/v1" {
		return "", fmt.Errorf("Qwen-Audio-TTS base URL path must be /compatible-mode/v1")
	}
	u.Path = "/api/v1/services/audio/tts/SpeechSynthesizer"
	u.RawPath = ""
	return u.String(), nil
}

// resolveVoiceStudioEndpoint maps the Voice Studio origin to its single
// native TTS endpoint. The base URL must stay a bare origin; paths are not
// guessed or treated as alternative endpoints.
func resolveVoiceStudioEndpoint(raw string) (string, error) {
	u, err := validateAbsoluteBaseURL(raw)
	if err != nil {
		return "", err
	}
	if path := strings.TrimRight(u.Path, "/"); path != "" {
		return "", fmt.Errorf("Voice Studio base URL must be an origin without a path")
	}
	u.Path = "/v1/tts/synthesize"
	u.RawPath = ""
	return u.String(), nil
}

// resolveOpenAIEndpoint validates a standard HTTP(S) OpenAI-compatible TTS base
// URL and resolves its /audio/speech endpoint.
func resolveOpenAIEndpoint(raw string) (string, error) {
	u, err := validateAbsoluteBaseURL(raw)
	if err != nil {
		return "", err
	}
	path := strings.TrimRight(u.Path, "/")
	if !strings.HasSuffix(path, "/audio/speech") {
		if path == "" {
			path = "/v1/audio/speech"
		} else {
			path += "/audio/speech"
		}
	}
	u.Path = path
	u.RawPath = ""
	return u.String(), nil
}

// ValidateProviderBaseURL validates the provider-specific base URL contract.
func ValidateProviderBaseURL(providerID, raw string) error {
	var err error
	switch providerID {
	case ProviderMimo:
		_, err = resolveMimoEndpoint(raw)
	case ProviderQwenAudio:
		_, err = resolveQwenEndpoint(raw)
	case ProviderVoiceStudio:
		_, err = resolveVoiceStudioEndpoint(raw)
	case ProviderOpenAI:
		_, err = resolveOpenAIEndpoint(raw)
	default:
		return fmt.Errorf("unsupported voice tts provider %q", providerID)
	}
	return err
}

func providerAPIKey(profile config.VoiceTTSProviderConfig) string {
	return strings.TrimSpace(profile.APIKey.String())
}

func effectiveMode(providerID, configured string) (string, error) {
	mode := strings.ToLower(strings.TrimSpace(configured))
	if mode == "" {
		mode = ModePreset
	}
	if !supportsMode(providerID, mode) {
		return "", fmt.Errorf("mode %q is not supported by provider %q", mode, providerID)
	}
	return mode, nil
}

func validateProviderProfile(providerID string, profile config.VoiceTTSProviderConfig) error {
	if err := ValidateProviderBaseURL(providerID, profile.BaseURL); err != nil {
		return err
	}
	if strings.TrimSpace(profile.Model) == "" {
		return fmt.Errorf("voice tts model is required")
	}
	if strings.TrimSpace(profile.DefaultVoice) == "" {
		return fmt.Errorf("voice tts default voice is required")
	}
	mode, err := effectiveMode(providerID, profile.DefaultMode)
	if err != nil {
		return err
	}
	designMode, err := normalizeVoiceDesignMode(profile.VoiceDesignMode)
	if err != nil {
		return err
	}
	switch providerID {
	case ProviderMimo:
		if mode == ModeDesign && strings.TrimSpace(profile.DesignModel) == "" {
			return fmt.Errorf("MiMo design model is required for design mode")
		}
		if mode == ModeStyle && strings.TrimSpace(profile.DefaultStyle) == "" {
			return fmt.Errorf("MiMo default style is required for style mode")
		}
		if mode == ModeDesign &&
			designMode == VoiceDesignModeCustom &&
			strings.TrimSpace(profile.VoiceDesign) == "" {
			return fmt.Errorf("MiMo voice design description is required for custom-preset design mode")
		}
	case ProviderQwenAudio, ProviderVoiceStudio:
		instructionMode, err := normalizeInstructionMode(profile.InstructionMode)
		if err != nil {
			return err
		}
		if mode == ModeStyle &&
			instructionMode == InstructionModeCustom &&
			strings.TrimSpace(profile.DefaultInstruction) == "" {
			name := "Qwen"
			if providerID == ProviderVoiceStudio {
				name = "Voice Studio"
			}
			return fmt.Errorf("%s default instruction is required for custom-preset style mode", name)
		}
	case ProviderOpenAI:
		// OpenAI TTS preset mode requires only base URL, model, and voice,
		// all of which are validated above.
	}
	return nil
}

// ValidateConfiguredProvider validates the active direct provider, including
// its API key, without making an external request.
func ValidateConfiguredProvider(cfg *config.Config) error {
	if cfg == nil {
		return fmt.Errorf("config is nil")
	}
	active := strings.TrimSpace(cfg.Voice.TTS.ActiveProvider)
	if active == "" {
		return fmt.Errorf("voice tts provider is not configured")
	}
	profile, ok := cfg.Voice.TTS.Providers[active]
	if !ok {
		return fmt.Errorf("voice tts provider %q is not configured", active)
	}
	if err := validateProviderProfile(active, profile); err != nil {
		return err
	}
	if providerAPIKey(profile) == "" {
		return fmt.Errorf("voice tts API key is not configured")
	}
	return nil
}
