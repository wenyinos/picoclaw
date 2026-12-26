package config

import "strings"

type WhatsAppSettings struct {
	BridgeURL        string `json:"bridge_url"         yaml:"-" env:"PICOCLAW_CHANNELS_WHATSAPP_BRIDGE_URL"`
	UseNative        bool   `json:"use_native"         yaml:"-" env:"PICOCLAW_CHANNELS_WHATSAPP_USE_NATIVE"`
	SessionStorePath string `json:"session_store_path" yaml:"-" env:"PICOCLAW_CHANNELS_WHATSAPP_SESSION_STORE_PATH"`
	// Mode is self|contacts|open for the native implementation. The bridge
	// implementation keeps its existing behavior.
	Mode                string              `json:"mode,omitempty"                  yaml:"-" env:"PICOCLAW_CHANNELS_WHATSAPP_MODE"`
	Contacts            FlexibleStringSlice `json:"contacts,omitempty"              yaml:"-" env:"PICOCLAW_CHANNELS_WHATSAPP_CONTACTS"`
	EditStreaming       bool                `json:"edit_streaming,omitempty"        yaml:"-" env:"PICOCLAW_CHANNELS_WHATSAPP_EDIT_STREAMING"`
	RememberBotMessages bool                `json:"remember_bot_messages,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_WHATSAPP_REMEMBER_BOT_MESSAGES"`
	MaxAttachmentBytes  int64               `json:"max_attachment_bytes,omitempty"  yaml:"-" env:"PICOCLAW_CHANNELS_WHATSAPP_MAX_ATTACHMENT_BYTES"`
}

type TelegramSettings struct {
	Token             SecureString    `json:"token,omitzero"       yaml:"token,omitempty" env:"PICOCLAW_CHANNELS_TELEGRAM_TOKEN"`
	BaseURL           string          `json:"base_url"             yaml:"-"               env:"PICOCLAW_CHANNELS_TELEGRAM_BASE_URL"`
	Proxy             string          `json:"proxy"                yaml:"-"               env:"PICOCLAW_CHANNELS_TELEGRAM_PROXY"`
	Streaming         StreamingConfig `json:"streaming,omitzero"   yaml:"-"`
	UseMarkdownV2     bool            `json:"use_markdown_v2"      yaml:"-"               env:"PICOCLAW_CHANNELS_TELEGRAM_USE_MARKDOWN_V2"`
	UseRichMessages   bool            `json:"use_rich_messages"    yaml:"-"               env:"PICOCLAW_CHANNELS_TELEGRAM_USE_RICH_MESSAGES"`
	MediaGroupDelayMS int             `json:"media_group_delay_ms" yaml:"-"               env:"PICOCLAW_CHANNELS_TELEGRAM_MEDIA_GROUP_DELAY_MS"`
	// DMAllowFrom / GroupAllowFrom restrict direct and group messages
	// separately. When either is empty, the channel-level allow_from list
	// applies to that chat type.
	DMAllowFrom    FlexibleStringSlice `json:"dm_allow_from,omitempty"    yaml:"-" env:"PICOCLAW_CHANNELS_TELEGRAM_DM_ALLOW_FROM"`
	GroupAllowFrom FlexibleStringSlice `json:"group_allow_from,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_TELEGRAM_GROUP_ALLOW_FROM"`
	// CommandAllowFrom restricts who may run bot commands. Empty keeps the
	// historical behavior where every allowed sender may run commands.
	CommandAllowFrom FlexibleStringSlice `json:"command_allow_from,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_TELEGRAM_COMMAND_ALLOW_FROM"`
}

type FeishuSettings struct {
	AppID               string              `json:"app_id"                      yaml:"-"                            env:"PICOCLAW_CHANNELS_FEISHU_APP_ID"`
	AppSecret           SecureString        `json:"app_secret,omitzero"         yaml:"app_secret,omitempty"         env:"PICOCLAW_CHANNELS_FEISHU_APP_SECRET"`
	EncryptKey          SecureString        `json:"encrypt_key,omitzero"        yaml:"encrypt_key,omitempty"        env:"PICOCLAW_CHANNELS_FEISHU_ENCRYPT_KEY"`
	VerificationToken   SecureString        `json:"verification_token,omitzero" yaml:"verification_token,omitempty" env:"PICOCLAW_CHANNELS_FEISHU_VERIFICATION_TOKEN"`
	RandomReactionEmoji FlexibleStringSlice `json:"random_reaction_emoji"       yaml:"-"                            env:"PICOCLAW_CHANNELS_FEISHU_RANDOM_REACTION_EMOJI"`
	IsLark              bool                `json:"is_lark"                     yaml:"-"                            env:"PICOCLAW_CHANNELS_FEISHU_IS_LARK"`
	Streaming           StreamingConfig     `json:"streaming,omitzero"          yaml:"-"`
	// StepPushMode selects how task progress is shown: messages, card, live.
	StepPushMode  string `json:"step_push_mode,omitempty"  yaml:"-" env:"PICOCLAW_CHANNELS_FEISHU_STEP_PUSH_MODE"`
	ReplyInThread bool   `json:"reply_in_thread,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_FEISHU_REPLY_IN_THREAD"`
	CardMenu      bool   `json:"card_menu,omitempty"       yaml:"-" env:"PICOCLAW_CHANNELS_FEISHU_CARD_MENU"`
	// AutoTopicOnMention opens a thread when a group message mentions the bot
	// and treats later messages in that thread as mentions.
	AutoTopicOnMention bool `json:"auto_topic_on_mention,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_FEISHU_AUTO_TOPIC_ON_MENTION"`
	// NativeCommandPanel wires /menu card buttons to command callbacks.
	NativeCommandPanel bool `json:"native_command_panel,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_FEISHU_NATIVE_COMMAND_PANEL"`
	// AssistantCenterCard sends the menu card after /new.
	AssistantCenterCard bool `json:"assistant_center_card,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_FEISHU_ASSISTANT_CENTER_CARD"`
	// VoiceEnabled is kept for backwards compatibility; the dashboard and
	// runtime use the channel-level voice_enabled switch.
	VoiceEnabled  bool   `json:"voice_enabled,omitempty"   yaml:"-" env:"PICOCLAW_CHANNELS_FEISHU_VOICE_ENABLED"`
	VoiceModel    string `json:"voice_model,omitempty"     yaml:"-" env:"PICOCLAW_CHANNELS_FEISHU_VOICE_MODEL"`
	VoiceTTSModel string `json:"voice_tts_model,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_FEISHU_VOICE_TTS_MODEL"`
}

type DiscordSettings struct {
	Token       SecureString    `json:"token,omitzero"        yaml:"token,omitempty" env:"PICOCLAW_CHANNELS_DISCORD_TOKEN"`
	Proxy       string          `json:"proxy"                 yaml:"-"               env:"PICOCLAW_CHANNELS_DISCORD_PROXY"`
	MentionOnly bool            `json:"mention_only"          yaml:"-"               env:"PICOCLAW_CHANNELS_DISCORD_MENTION_ONLY"`
	AutoThread  bool            `json:"auto_thread,omitempty" yaml:"-"               env:"PICOCLAW_CHANNELS_DISCORD_AUTO_THREAD"`
	Streaming   StreamingConfig `json:"streaming,omitzero"    yaml:"-"`
}

type MaixCamSettings struct {
	Host string `json:"host" yaml:"-" env:"PICOCLAW_CHANNELS_MAIXCAM_HOST"`
	Port int    `json:"port" yaml:"-" env:"PICOCLAW_CHANNELS_MAIXCAM_PORT"`
	// Devices lists optional per-device authentication entries. Each entry
	// pairs a unique device ID with a pre-shared secret used for the HMAC
	// challenge handshake. Connections from unknown or unauthenticated devices
	// are closed before they can send messages or receive replies.
	Devices []MaixCamDeviceSettings `json:"devices,omitempty" yaml:"-"`
}

// MaixCamDeviceSettings is one authenticated MaixCam device. Secret is the
// pre-shared HMAC-SHA256 key for the connection challenge.
type MaixCamDeviceSettings struct {
	DeviceID string       `json:"device_id"       yaml:"-"`
	Secret   SecureString `json:"secret,omitzero" yaml:"secret,omitempty"`
}

type QQSettings struct {
	AppID                   string              `json:"app_id"                     yaml:"-"                    env:"PICOCLAW_CHANNELS_QQ_APP_ID"`
	AppSecret               SecureString        `json:"app_secret,omitzero"        yaml:"app_secret,omitempty" env:"PICOCLAW_CHANNELS_QQ_APP_SECRET"`
	MaxMessageLength        int                 `json:"max_message_length"         yaml:"-"                    env:"PICOCLAW_CHANNELS_QQ_MAX_MESSAGE_LENGTH"`
	MaxBase64FileSizeMiB    int64               `json:"max_base64_file_size_mib"   yaml:"-"                    env:"PICOCLAW_CHANNELS_QQ_MAX_BASE64_FILE_SIZE_MIB"`
	SendMarkdown            bool                `json:"send_markdown"              yaml:"-"                    env:"PICOCLAW_CHANNELS_QQ_SEND_MARKDOWN"`
	MenuKeyboard            bool                `json:"menu_keyboard"              yaml:"-"                    env:"PICOCLAW_CHANNELS_QQ_MENU_KEYBOARD"`
	ReceiveAllGroupMessages bool                `json:"receive_all_group_messages" yaml:"-"                    env:"PICOCLAW_CHANNELS_QQ_RECEIVE_ALL_GROUP_MESSAGES"`
	NotifyGroupEvents       bool                `json:"notify_group_events"        yaml:"-"                    env:"PICOCLAW_CHANNELS_QQ_NOTIFY_GROUP_EVENTS"`
	AllowedGroups           FlexibleStringSlice `json:"allowed_groups,omitempty"   yaml:"-"                    env:"PICOCLAW_CHANNELS_QQ_ALLOWED_GROUPS"`
	Transport               string              `json:"transport,omitempty"        yaml:"-"                    env:"PICOCLAW_CHANNELS_QQ_TRANSPORT"`
	WebhookPath             string              `json:"webhook_path,omitempty"     yaml:"-"                    env:"PICOCLAW_CHANNELS_QQ_WEBHOOK_PATH"`
	// Deprecated: SILK outbound was removed in 1.1.2. The fields remain so
	// existing config.json files still load; their values are ignored.
	VoiceSilkEnabled bool `json:"voice_silk_enabled,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_QQ_VOICE_SILK_ENABLED"`
	VoiceMaxSeconds  int  `json:"voice_max_seconds,omitempty"  yaml:"-" env:"PICOCLAW_CHANNELS_QQ_VOICE_MAX_SECONDS"`
}

// QQWebhookMode reports whether the QQ channel should receive events over HTTP
// webhooks instead of the WebSocket gateway.
func (c *QQSettings) QQWebhookMode() bool {
	return c != nil && strings.EqualFold(strings.TrimSpace(c.Transport), "webhook")
}

// QQWebhookPath returns the configured webhook path, falling back to the
// default shared-gateway path.
func (c *QQSettings) QQWebhookPath() string {
	if c != nil {
		if path := strings.TrimSpace(c.WebhookPath); path != "" {
			if !strings.HasPrefix(path, "/") {
				path = "/" + path
			}
			return path
		}
	}
	return "/webhook/qq"
}

// IsGroupAllowed reports whether a QQ group OpenID may interact with the bot.
// An empty allowlist keeps the historical allow-all behavior; entries may use
// the raw OpenID or the session-scoped "group:<id>" form.
func (c *QQSettings) IsGroupAllowed(groupID string) bool {
	if c == nil || len(c.AllowedGroups) == 0 {
		return true
	}
	groupID = strings.TrimSpace(groupID)
	if groupID == "" {
		return false
	}
	if lower := strings.ToLower(groupID); strings.HasPrefix(lower, "group:") {
		groupID = strings.TrimSpace(groupID[len("group:"):])
	}
	for _, entry := range c.AllowedGroups {
		entry = strings.TrimSpace(entry)
		if lower := strings.ToLower(entry); strings.HasPrefix(lower, "group:") {
			entry = strings.TrimSpace(entry[len("group:"):])
		}
		if entry != "" && strings.EqualFold(entry, groupID) {
			return true
		}
	}
	return false
}

type DingTalkSettings struct {
	ClientID     string       `json:"client_id"              yaml:"-"                       env:"PICOCLAW_CHANNELS_DINGTALK_CLIENT_ID"`
	ClientSecret SecureString `json:"client_secret,omitzero" yaml:"client_secret,omitempty" env:"PICOCLAW_CHANNELS_DINGTALK_CLIENT_SECRET"`
	RobotCode    string       `json:"robot_code,omitempty"   yaml:"-"                       env:"PICOCLAW_CHANNELS_DINGTALK_ROBOT_CODE"`
	// CardTemplateID enables AI Card streaming. Empty falls back to markdown /
	// plain text messages.
	CardTemplateID string          `json:"card_template_id,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_DINGTALK_CARD_TEMPLATE_ID"`
	Streaming      StreamingConfig `json:"streaming,omitzero"         yaml:"-"`
	// ReplyFormat selects how final answers are delivered: "card" sends
	// markdown, "text" sends plain text. Empty behaves like "card".
	ReplyFormat string `json:"reply_format,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_DINGTALK_REPLY_FORMAT"`
	// CardMenu renders /menu as an AI Card when card_template_id and
	// robot_code are configured. Failures fall back to the text menu.
	CardMenu bool `json:"card_menu,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_DINGTALK_CARD_MENU"`
}

type SlackSettings struct {
	BotToken SecureString `json:"bot_token,omitzero" yaml:"bot_token,omitempty" env:"PICOCLAW_CHANNELS_SLACK_BOT_TOKEN"`
	AppToken SecureString `json:"app_token,omitzero" yaml:"app_token,omitempty" env:"PICOCLAW_CHANNELS_SLACK_APP_TOKEN"`
	// BotMessageChannels and BotMessageSenders form a two-key allowlist for
	// bot/app messages. Both must match; empty keeps the default filter.
	BotMessageChannels FlexibleStringSlice `json:"bot_message_channels,omitempty" yaml:"-"`
	BotMessageSenders  FlexibleStringSlice `json:"bot_message_senders,omitempty"  yaml:"-"`
	Streaming          StreamingConfig     `json:"streaming,omitzero"             yaml:"-"`
}

// MatrixSettings configures the Matrix CS API channel. Older PicoClaw
// releases temporarily removed the channel; the fields are kept stable so a
// pre-removal config.json still loads unchanged.
type MatrixSettings struct {
	Homeserver         string       `json:"homeserver"                     yaml:"-"`
	UserID             string       `json:"user_id"                        yaml:"-"`
	AccessToken        SecureString `json:"access_token,omitzero"          yaml:"access_token,omitempty"`
	Password           SecureString `json:"password,omitzero"              yaml:"password,omitempty"`
	DeviceID           string       `json:"device_id,omitempty"            yaml:"-"`
	JoinOnInvite       bool         `json:"join_on_invite"                 yaml:"-"`
	MessageFormat      string       `json:"message_format,omitempty"       yaml:"-"`
	CryptoDatabasePath string       `json:"crypto_database_path,omitempty" yaml:"-"`
	CryptoPassphrase   SecureString `json:"crypto_passphrase,omitzero"     yaml:"crypto_passphrase,omitempty"`
	// E2EEMode is off|optional|required. Optional tries to start the crypto
	// engine and skips encrypted events when unavailable; required refuses to
	// connect without it.
	E2EEMode           string `json:"e2ee_mode,omitempty"            yaml:"-"`
	ThreadsMode        string `json:"threads_mode,omitempty"         yaml:"-"`
	TriggerOnReply     string `json:"trigger_on_reply,omitempty"     yaml:"-"`
	SyncStorePath      string `json:"sync_store_path,omitempty"      yaml:"-"`
	MaxAttachmentBytes int64  `json:"max_attachment_bytes,omitempty" yaml:"-"`
}

// WeComAppSettings configures a WeCom self-built application. Messages arrive
// over an HTTP callback and replies use the WeCom message API.
type WeComAppSettings struct {
	CorpID              string          `json:"corp_id"                        yaml:"-"                          env:"PICOCLAW_CHANNELS_WECOM_APP_CORP_ID"`
	AgentID             string          `json:"agent_id"                       yaml:"-"                          env:"PICOCLAW_CHANNELS_WECOM_APP_AGENT_ID"`
	Secret              SecureString    `json:"secret,omitzero"                yaml:"secret,omitempty"           env:"PICOCLAW_CHANNELS_WECOM_APP_SECRET"`
	Token               SecureString    `json:"token,omitzero"                 yaml:"token,omitempty"            env:"PICOCLAW_CHANNELS_WECOM_APP_TOKEN"`
	EncodingAESKey      SecureString    `json:"encoding_aes_key,omitzero"      yaml:"encoding_aes_key,omitempty" env:"PICOCLAW_CHANNELS_WECOM_APP_ENCODING_AES_KEY"`
	Proxy               string          `json:"proxy,omitempty"                yaml:"-"                          env:"PICOCLAW_CHANNELS_WECOM_APP_PROXY"`
	WebhookPath         string          `json:"webhook_path,omitempty"         yaml:"-"                          env:"PICOCLAW_CHANNELS_WECOM_APP_WEBHOOK_PATH"`
	APIBaseURL          string          `json:"api_base_url,omitempty"         yaml:"-"                          env:"PICOCLAW_CHANNELS_WECOM_APP_API_BASE_URL"`
	Streaming           StreamingConfig `json:"streaming,omitzero"             yaml:"-"`
	SendThinkingMessage bool            `json:"send_thinking_message"          yaml:"-"                          env:"PICOCLAW_CHANNELS_WECOM_APP_SEND_THINKING_MESSAGE"`
	MaxAttachmentBytes  int64           `json:"max_attachment_bytes,omitempty" yaml:"-"`
}

// EmailSettings configures the IMAP/SMTP email channel.
type EmailSettings struct {
	IMAPHost           string       `json:"imap_host"                      yaml:"-"                  env:"PICOCLAW_CHANNELS_EMAIL_IMAP_HOST"`
	IMAPPort           int          `json:"imap_port"                      yaml:"-"                  env:"PICOCLAW_CHANNELS_EMAIL_IMAP_PORT"`
	IMAPTLS            bool         `json:"imap_tls"                       yaml:"-"                  env:"PICOCLAW_CHANNELS_EMAIL_IMAP_TLS"`
	IMAPStartTLS       bool         `json:"imap_starttls"                  yaml:"-"                  env:"PICOCLAW_CHANNELS_EMAIL_IMAP_STARTTLS"`
	SMTPHost           string       `json:"smtp_host"                      yaml:"-"                  env:"PICOCLAW_CHANNELS_EMAIL_SMTP_HOST"`
	SMTPPort           int          `json:"smtp_port"                      yaml:"-"                  env:"PICOCLAW_CHANNELS_EMAIL_SMTP_PORT"`
	SMTPSsl            bool         `json:"smtp_ssl"                       yaml:"-"                  env:"PICOCLAW_CHANNELS_EMAIL_SMTP_SSL"`
	SMTPStartTLS       bool         `json:"smtp_starttls"                  yaml:"-"                  env:"PICOCLAW_CHANNELS_EMAIL_SMTP_STARTTLS"`
	Username           string       `json:"username"                       yaml:"-"                  env:"PICOCLAW_CHANNELS_EMAIL_USERNAME"`
	Password           SecureString `json:"password,omitzero"              yaml:"password,omitempty" env:"PICOCLAW_CHANNELS_EMAIL_PASSWORD"`
	From               string       `json:"from,omitempty"                 yaml:"-"                  env:"PICOCLAW_CHANNELS_EMAIL_FROM"`
	Folder             string       `json:"folder,omitempty"               yaml:"-"                  env:"PICOCLAW_CHANNELS_EMAIL_FOLDER"`
	PollIntervalSecs   int          `json:"poll_interval_secs,omitempty"   yaml:"-"                  env:"PICOCLAW_CHANNELS_EMAIL_POLL_INTERVAL_SECS"`
	SubjectPrefix      string       `json:"subject_prefix,omitempty"       yaml:"-"                  env:"PICOCLAW_CHANNELS_EMAIL_SUBJECT_PREFIX"`
	MaxAttachmentBytes int64        `json:"max_attachment_bytes,omitempty" yaml:"-"                  env:"PICOCLAW_CHANNELS_EMAIL_MAX_ATTACHMENT_BYTES"`
	// AuthservID is the Authentication-Results authserv-id trusted as the
	// local mail gateway. Inbound mail is only accepted when its
	// Authentication-Results were added by this service.
	AuthservID string `json:"authserv_id,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_EMAIL_AUTHSERV_ID"`
	// AllowedAuthResults lists the authentication methods that must pass and
	// align with the From domain. Empty defaults to dmarc, dkim, spf.
	AllowedAuthResults FlexibleStringSlice `json:"allowed_auth_results,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_EMAIL_ALLOWED_AUTH_RESULTS"`
}

// IMessageSettings configures the Messages.app channel. The channel is built
// into every platform; macOS talks to Messages.app directly, while other
// platforms can point BridgeCommand at a compatible local bridge executable.
type IMessageSettings struct {
	Service            string `json:"service,omitempty"              yaml:"-" env:"PICOCLAW_CHANNELS_IMESSAGE_SERVICE"`
	PollIntervalSecs   int    `json:"poll_interval_secs,omitempty"   yaml:"-" env:"PICOCLAW_CHANNELS_IMESSAGE_POLL_INTERVAL_SECS"`
	DatabasePath       string `json:"database_path,omitempty"        yaml:"-" env:"PICOCLAW_CHANNELS_IMESSAGE_DATABASE_PATH"`
	FromAddress        string `json:"from_address,omitempty"         yaml:"-" env:"PICOCLAW_CHANNELS_IMESSAGE_FROM_ADDRESS"`
	BridgeCommand      string `json:"bridge_command,omitempty"       yaml:"-" env:"PICOCLAW_CHANNELS_IMESSAGE_BRIDGE_COMMAND"`
	MaxAttachmentBytes int64  `json:"max_attachment_bytes,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_IMESSAGE_MAX_ATTACHMENT_BYTES"`
}

// DeltaChatSettings configures the Delta Chat channel. Delta Chat is an
// email-based, end-to-end encrypted messenger; PicoClaw talks to a local
// `deltachat-rpc-server` process over JSON-RPC (stdio).
//
// Email is the only required setting. A full address selects an already
// configured account in DataDir; a first-run marker such as "@nine.testrun.org"
// creates a chatmail account and tells the user which full email to save.
// Mailbox credentials stay in the Delta Chat account store. DisplayName and
// AvatarImage are optional profile settings applied on startup. Password remains
// only for legacy PicoClaw-managed email configuration.
type DeltaChatSettings struct {
	Email          string       `json:"email"                     yaml:"-"                  env:"PICOCLAW_CHANNELS_DELTACHAT_EMAIL"`
	Password       SecureString `json:"password,omitzero"         yaml:"password,omitempty" env:"PICOCLAW_CHANNELS_DELTACHAT_PASSWORD"`
	DisplayName    string       `json:"display_name,omitempty"    yaml:"-"                  env:"PICOCLAW_CHANNELS_DELTACHAT_DISPLAY_NAME"`
	AvatarImage    string       `json:"avatar_image,omitempty"    yaml:"-"                  env:"PICOCLAW_CHANNELS_DELTACHAT_AVATAR_IMAGE"`
	DataDir        string       `json:"data_dir,omitempty"        yaml:"-"                  env:"PICOCLAW_CHANNELS_DELTACHAT_DATA_DIR"`
	RPCServerPath  string       `json:"rpc_server_path,omitempty" yaml:"-"                  env:"PICOCLAW_CHANNELS_DELTACHAT_RPC_SERVER_PATH"`
	InviteLink     string       `json:"invite_link,omitempty"     yaml:"-"                  env:"PICOCLAW_CHANNELS_DELTACHAT_INVITE_LINK"`
	AllowCrosspost bool         `json:"allow_crosspost,omitempty" yaml:"-"                  env:"PICOCLAW_CHANNELS_DELTACHAT_ALLOW_CROSSPOST"`
	IMAPServer     string       `json:"imap_server,omitempty"     yaml:"-"`
	IMAPPort       int          `json:"imap_port,omitempty"       yaml:"-"`
	SMTPServer     string       `json:"smtp_server,omitempty"     yaml:"-"`
	SMTPPort       int          `json:"smtp_port,omitempty"       yaml:"-"`
}

type LINESettings struct {
	ChannelSecret      SecureString `json:"channel_secret,omitzero"       yaml:"channel_secret,omitempty"       env:"PICOCLAW_CHANNELS_LINE_CHANNEL_SECRET"`
	ChannelAccessToken SecureString `json:"channel_access_token,omitzero" yaml:"channel_access_token,omitempty" env:"PICOCLAW_CHANNELS_LINE_CHANNEL_ACCESS_TOKEN"`
	WebhookHost        string       `json:"webhook_host"                  yaml:"-"                              env:"PICOCLAW_CHANNELS_LINE_WEBHOOK_HOST"`
	WebhookPort        int          `json:"webhook_port"                  yaml:"-"                              env:"PICOCLAW_CHANNELS_LINE_WEBHOOK_PORT"`
	WebhookPath        string       `json:"webhook_path"                  yaml:"-"                              env:"PICOCLAW_CHANNELS_LINE_WEBHOOK_PATH"`
}

type OneBotSettings struct {
	WSUrl              string       `json:"ws_url"                yaml:"-"                      env:"PICOCLAW_CHANNELS_ONEBOT_WS_URL"`
	AccessToken        SecureString `json:"access_token,omitzero" yaml:"access_token,omitempty" env:"PICOCLAW_CHANNELS_ONEBOT_ACCESS_TOKEN"`
	ReconnectInterval  int          `json:"reconnect_interval"    yaml:"-"                      env:"PICOCLAW_CHANNELS_ONEBOT_RECONNECT_INTERVAL"`
	GroupTriggerPrefix []string     `json:"group_trigger_prefix"  yaml:"-"                      env:"PICOCLAW_CHANNELS_ONEBOT_GROUP_TRIGGER_PREFIX"`
}

type WeComGroupConfig struct {
	AllowFrom FlexibleStringSlice `json:"allow_from,omitempty"`
}

type WeComSettings struct {
	BotID               string          `json:"bot_id"                  yaml:"-"                env:"BOT_ID"`
	Secret              SecureString    `json:"secret,omitzero"         yaml:"secret,omitempty" env:"SECRET"`
	WebSocketURL        string          `json:"websocket_url,omitempty" yaml:"-"                env:"WEBSOCKET_URL"`
	SendThinkingMessage bool            `json:"send_thinking_message"   yaml:"-"                env:"SEND_THINKING_MESSAGE"`
	Streaming           StreamingConfig `json:"streaming,omitzero"      yaml:"-"`
}

func (c *WeComSettings) SetSecret(secret string) {
	c.Secret = *NewSecureString(secret)
}

type WeixinSettings struct {
	Token      SecureString `json:"token,omitzero"       yaml:"token,omitempty" env:"PICOCLAW_CHANNELS_WEIXIN_TOKEN"`
	AccountID  string       `json:"account_id,omitempty" yaml:"-"               env:"PICOCLAW_CHANNELS_WEIXIN_ACCOUNT_ID"`
	BaseURL    string       `json:"base_url"             yaml:"-"               env:"PICOCLAW_CHANNELS_WEIXIN_BASE_URL"`
	CDNBaseURL string       `json:"cdn_base_url"         yaml:"-"               env:"PICOCLAW_CHANNELS_WEIXIN_CDN_BASE_URL"`
	Proxy      string       `json:"proxy"                yaml:"-"               env:"PICOCLAW_CHANNELS_WEIXIN_PROXY"`
	// Deprecated: SILK outbound was removed in 1.1.2. The fields remain so
	// existing config.json files still load; their values are ignored.
	VoiceSilkEnabled bool `json:"voice_silk_enabled,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_WEIXIN_VOICE_SILK_ENABLED"`
	VoiceMaxSeconds  int  `json:"voice_max_seconds,omitempty"  yaml:"-" env:"PICOCLAW_CHANNELS_WEIXIN_VOICE_MAX_SECONDS"`
}

// SetToken sets the Weixin token and marks it as dirty for security saving
func (c *WeixinSettings) SetToken(token string) {
	c.Token = *NewSecureString(token)
}

type PicoSettings struct {
	Token           SecureString    `json:"token,omitzero"              yaml:"token,omitempty" env:"PICOCLAW_CHANNELS_PICO_TOKEN"`
	AllowTokenQuery bool            `json:"allow_token_query,omitempty" yaml:"-"`
	AllowOrigins    []string        `json:"allow_origins,omitempty"     yaml:"-"`
	Streaming       StreamingConfig `json:"streaming,omitzero"          yaml:"-"`
	PingInterval    int             `json:"ping_interval,omitempty"     yaml:"-"`
	ReadTimeout     int             `json:"read_timeout,omitempty"      yaml:"-"`
	WriteTimeout    int             `json:"write_timeout,omitempty"     yaml:"-"`
	MaxConnections  int             `json:"max_connections,omitempty"   yaml:"-"`
}

// SetToken sets the Pico token and marks it as dirty for security saving
func (c *PicoSettings) SetToken(token string) {
	c.Token = *NewSecureString(token)
}

type PicoClientSettings struct {
	URL          string       `json:"url"                     yaml:"-"               env:"PICOCLAW_CHANNELS_PICO_CLIENT_URL"`
	Token        SecureString `json:"token,omitzero"          yaml:"token,omitempty" env:"PICOCLAW_CHANNELS_PICO_CLIENT_TOKEN"`
	SessionID    string       `json:"session_id,omitempty"    yaml:"-"`
	PingInterval int          `json:"ping_interval,omitempty" yaml:"-"`
	ReadTimeout  int          `json:"read_timeout,omitempty"  yaml:"-"`
}

type IRCSettings struct {
	Server           string              `json:"server"                     yaml:"-"                           env:"PICOCLAW_CHANNELS_IRC_SERVER"`
	TLS              bool                `json:"tls"                        yaml:"-"                           env:"PICOCLAW_CHANNELS_IRC_TLS"`
	Nick             string              `json:"nick"                       yaml:"-"                           env:"PICOCLAW_CHANNELS_IRC_NICK"`
	User             string              `json:"user,omitempty"             yaml:"-"                           env:"PICOCLAW_CHANNELS_IRC_USER"`
	RealName         string              `json:"real_name,omitempty"        yaml:"-"`
	Password         SecureString        `json:"password,omitzero"          yaml:"password,omitempty"          env:"PICOCLAW_CHANNELS_IRC_PASSWORD"`
	NickServPassword SecureString        `json:"nickserv_password,omitzero" yaml:"nickserv_password,omitempty" env:"PICOCLAW_CHANNELS_IRC_NICKSERV_PASSWORD"`
	SASLUser         string              `json:"sasl_user"                  yaml:"-"                           env:"PICOCLAW_CHANNELS_IRC_SASL_USER"`
	SASLPassword     SecureString        `json:"sasl_password,omitzero"     yaml:"sasl_password,omitempty"     env:"PICOCLAW_CHANNELS_IRC_SASL_PASSWORD"`
	Channels         FlexibleStringSlice `json:"channels"                   yaml:"-"                           env:"PICOCLAW_CHANNELS_IRC_CHANNELS"`
	RequestCaps      FlexibleStringSlice `json:"request_caps,omitempty"     yaml:"-"`
}

type VKSettings struct {
	Token   SecureString `json:"token,omitzero" yaml:"token,omitempty" env:"PICOCLAW_CHANNELS_VK_TOKEN"`
	GroupID int          `json:"group_id"       yaml:"-"               env:"PICOCLAW_CHANNELS_VK_GROUP_ID"`
}

func (c *VKSettings) SetToken(token string) {
	c.Token = *NewSecureString(token)
}

// TeamsWebhookSettings configures the output-only Microsoft Teams webhook channel.
// Multiple webhook targets can be configured and selected via ChatID at send time.
type TeamsWebhookSettings struct {
	Webhooks map[string]TeamsWebhookTarget `json:"webhooks" yaml:"webhooks,omitempty"`
}

// TeamsWebhookTarget represents a single Teams webhook destination.
type TeamsWebhookTarget struct {
	WebhookURL SecureString `json:"webhook_url,omitzero" yaml:"webhook_url,omitempty"`
	Title      string       `json:"title,omitempty"      yaml:"-"`
}

type MQTTSettings struct {
	Broker      string       `json:"broker"                 yaml:"-"                  env:"PICOCLAW_CHANNELS_MQTT_BROKER"`
	AgentID     string       `json:"agent_id"               yaml:"-"                  env:"PICOCLAW_CHANNELS_MQTT_AGENT_ID"`
	TopicPrefix string       `json:"topic_prefix,omitempty" yaml:"-"                  env:"PICOCLAW_CHANNELS_MQTT_TOPIC_PREFIX"`
	Username    SecureString `json:"username,omitzero"      yaml:"username,omitempty" env:"PICOCLAW_CHANNELS_MQTT_USERNAME"`
	Password    SecureString `json:"password,omitzero"      yaml:"password,omitempty" env:"PICOCLAW_CHANNELS_MQTT_PASSWORD"`
	ClientID    string       `json:"client_id,omitempty"    yaml:"-"                  env:"PICOCLAW_CHANNELS_MQTT_CLIENT_ID"`
	KeepAlive   int          `json:"keep_alive,omitempty"   yaml:"-"                  env:"PICOCLAW_CHANNELS_MQTT_KEEP_ALIVE"`
	QoS         int          `json:"qos,omitempty"          yaml:"-"                  env:"PICOCLAW_CHANNELS_MQTT_QOS"`
	// TLSCAFile optionally overrides the trust roots for TLS brokers. When
	// empty, the system roots are used. Certificate verification is always on.
	TLSCAFile string `json:"tls_ca_file,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_MQTT_TLS_CA_FILE"`
	// TLSClientCertFile and TLSClientKeyFile configure an optional client
	// certificate for mutually authenticated TLS brokers.
	TLSClientCertFile string `json:"tls_client_cert_file,omitempty" yaml:"-" env:"PICOCLAW_CHANNELS_MQTT_TLS_CLIENT_CERT_FILE"`
	TLSClientKeyFile  string `json:"tls_client_key_file,omitempty"  yaml:"-" env:"PICOCLAW_CHANNELS_MQTT_TLS_CLIENT_KEY_FILE"`
}

// SlackWebhookSettings configures the output-only Slack webhook channel.
type SlackWebhookSettings struct {
	Webhooks map[string]SlackWebhookTarget `json:"webhooks" yaml:"webhooks,omitempty"`
}

// SlackWebhookTarget represents a single Slack Incoming Webhook destination.
type SlackWebhookTarget struct {
	WebhookURL SecureString `json:"webhook_url,omitzero" yaml:"webhook_url,omitempty"`
	Username   string       `json:"username,omitempty"   yaml:"-"`
	IconEmoji  string       `json:"icon_emoji,omitempty" yaml:"-"`
}

type HeartbeatConfig struct {
	Enabled    bool              `json:"enabled"               env:"PICOCLAW_HEARTBEAT_ENABLED"`
	Interval   int               `json:"interval"              env:"PICOCLAW_HEARTBEAT_INTERVAL"` // minutes, min 5
	QuietHours *QuietHoursConfig `json:"quiet_hours,omitempty"                                   yaml:"-"`
}

type DevicesConfig struct {
	Enabled       bool   `json:"enabled"        env:"PICOCLAW_DEVICES_ENABLED"`
	MonitorUSB    bool   `json:"monitor_usb"    env:"PICOCLAW_DEVICES_MONITOR_USB"`
	NotifyChannel string `json:"notify_channel" env:"PICOCLAW_DEVICES_NOTIFY_CHANNEL"`
	NotifyChatID  string `json:"notify_chat_id" env:"PICOCLAW_DEVICES_NOTIFY_CHAT_ID"`
	RevealSerial  bool   `json:"reveal_serial"  env:"PICOCLAW_DEVICES_REVEAL_SERIAL"`
}
