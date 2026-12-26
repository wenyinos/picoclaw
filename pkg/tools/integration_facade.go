package tools

import (
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/sipeed/picoclaw/pkg/audio/asr"
	"github.com/sipeed/picoclaw/pkg/audio/tts"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/grouphistory"
	"github.com/sipeed/picoclaw/pkg/imagegen"
	"github.com/sipeed/picoclaw/pkg/media"
	"github.com/sipeed/picoclaw/pkg/skills"
	integrationtools "github.com/sipeed/picoclaw/pkg/tools/integration"
)

type (
	SendCallbackWithContext = integrationtools.SendCallbackWithContext
	ReactionCallback        = integrationtools.ReactionCallback
	MCPManager              = integrationtools.MCPManager
	MCPTool                 = integrationtools.MCPTool
	FindSkillsTool          = integrationtools.FindSkillsTool
	GroupFileTool           = integrationtools.GroupFileTool
	GroupHistoryTool        = integrationtools.GroupHistoryTool
	InstallSkillTool        = integrationtools.InstallSkillTool
	MessageTool             = integrationtools.MessageTool
	QuestionTool            = integrationtools.QuestionTool
	QuestionRequest         = integrationtools.QuestionRequest
	ReactionTool            = integrationtools.ReactionTool
	SendImageTool           = integrationtools.SendImageTool
	SendTTSTool             = integrationtools.SendTTSTool
	GenerateImageTool       = integrationtools.GenerateImageTool
	TranscribeAudioTool     = integrationtools.TranscribeAudioTool
	TodoTool                = integrationtools.TodoTool
	APIKeyPool              = integrationtools.APIKeyPool
	APIKeyIterator          = integrationtools.APIKeyIterator
	SearchProvider          = integrationtools.SearchProvider
	SearchResultItem        = integrationtools.SearchResultItem
	TavilySearchProvider    = integrationtools.TavilySearchProvider
	SerpAPISearchProvider   = integrationtools.SerpAPISearchProvider
	WebSearchTool           = integrationtools.WebSearchTool
	WebSearchToolOptions    = integrationtools.WebSearchToolOptions
	WebFetchTool            = integrationtools.WebFetchTool
	ZhihuKnowledgeTool      = integrationtools.ZhihuKnowledgeTool
	ZhihuToolsTool          = integrationtools.ZhihuToolsTool
	ZhihuSiteSearchTool     = integrationtools.ZhihuSiteSearchTool
	ZhihuHotlistTool        = integrationtools.ZhihuHotlistTool
	ZhihuZhidaTool          = integrationtools.ZhihuZhidaTool
	BilibiliTool            = integrationtools.BilibiliTool
	XiaohongshuTool         = integrationtools.XiaohongshuTool
)

func NewMCPTool(manager MCPManager, serverName string, tool *mcp.Tool) *MCPTool {
	return integrationtools.NewMCPTool(manager, serverName, tool)
}

func NewFindSkillsTool(registryMgr *skills.RegistryManager, cache *skills.SearchCache) *FindSkillsTool {
	return integrationtools.NewFindSkillsTool(registryMgr, cache)
}

func NewInstallSkillTool(registryMgr *skills.RegistryManager, workspace string) *InstallSkillTool {
	return integrationtools.NewInstallSkillTool(registryMgr, workspace)
}

func NewMessageTool() *MessageTool {
	return integrationtools.NewMessageTool()
}

func NewReactionTool() *ReactionTool {
	return integrationtools.NewReactionTool()
}

func NewQuestionTool() *QuestionTool {
	return integrationtools.NewQuestionTool()
}

func NewSendTTSTool(provider tts.TTSProvider, store media.MediaStore) *SendTTSTool {
	return integrationtools.NewSendTTSTool(provider, store)
}

func NewTodoTool() *TodoTool {
	return integrationtools.NewTodoTool()
}

func NewTodoToolWithStorePath(storePath string) *TodoTool {
	return integrationtools.NewTodoToolWithStorePath(storePath)
}

func NewGroupHistoryTool(store *grouphistory.Store) *GroupHistoryTool {
	return integrationtools.NewGroupHistoryTool(store)
}

func NewGroupFileTool(store *grouphistory.Store, workspace string) *GroupFileTool {
	return integrationtools.NewGroupFileTool(store, workspace)
}

func NewSendImageTool(
	workspace string,
	maxFileSize int,
	store media.MediaStore,
	proxy string,
) (*SendImageTool, error) {
	return integrationtools.NewSendImageTool(workspace, maxFileSize, store, proxy)
}

func NewGenerateImageTool(
	workspace string,
	maxFileSize int,
	store media.MediaStore,
	proxy string,
	provider imagegen.Provider,
) (*GenerateImageTool, error) {
	return integrationtools.NewGenerateImageTool(workspace, maxFileSize, store, proxy, provider)
}

func NewTranscribeAudioTool(
	workspace string,
	provider asr.FileTranscriber,
) *TranscribeAudioTool {
	return integrationtools.NewTranscribeAudioTool(workspace, provider)
}

func NewZhihuKnowledgeTool(
	workspace, secret, baseURL, proxy string,
	maxUploadBytes int64,
) (*ZhihuKnowledgeTool, error) {
	return integrationtools.NewZhihuKnowledgeTool(workspace, secret, baseURL, proxy, maxUploadBytes)
}

func NewZhihuToolsTool(
	workspace, secret, baseURL, proxy string,
	maxDownloadBytes int64,
) (*ZhihuToolsTool, error) {
	return integrationtools.NewZhihuToolsTool(workspace, secret, baseURL, proxy, maxDownloadBytes)
}

func NewZhihuSiteSearchTool(secret, baseURL, proxy string) (*ZhihuSiteSearchTool, error) {
	return integrationtools.NewZhihuSiteSearchTool(secret, baseURL, proxy)
}

func NewZhihuHotlistTool(secret, baseURL, proxy string) (*ZhihuHotlistTool, error) {
	return integrationtools.NewZhihuHotlistTool(secret, baseURL, proxy)
}

func NewZhihuZhidaTool(secret, baseURL, proxy string) (*ZhihuZhidaTool, error) {
	return integrationtools.NewZhihuZhidaTool(secret, baseURL, proxy)
}

func NewBilibiliTool(workspace string) *BilibiliTool {
	return integrationtools.NewBilibiliTool(workspace)
}

func NewXiaohongshuTool(workspace string) *XiaohongshuTool {
	return integrationtools.NewXiaohongshuTool(workspace)
}

// ResolveCLIBinary finds a CLI command on PATH or in standard uv user-install
// locations (~/.local/bin, ~/.local/share/uv/tools/bin).
func ResolveCLIBinary(name string) (string, error) {
	return integrationtools.ResolveCLIBinary(name)
}

func NewAPIKeyPool(keys []string) *APIKeyPool {
	return integrationtools.NewAPIKeyPool(keys)
}

func WebSearchToolOptionsFromConfig(cfg *config.Config) WebSearchToolOptions {
	return integrationtools.WebSearchToolOptionsFromConfig(cfg)
}

func WebSearchProviderReady(opts WebSearchToolOptions, name string) bool {
	return integrationtools.WebSearchProviderReady(opts, name)
}

func ResolveWebSearchProviderName(opts WebSearchToolOptions, query string) (string, error) {
	return integrationtools.ResolveWebSearchProviderName(opts, query)
}

func NewWebSearchTool(opts WebSearchToolOptions) (*WebSearchTool, error) {
	return integrationtools.NewWebSearchTool(opts)
}

func NewWebFetchTool(maxChars int, format string, fetchLimitBytes int64) (*WebFetchTool, error) {
	return integrationtools.NewWebFetchTool(maxChars, format, fetchLimitBytes)
}

func NewWebFetchToolWithProxy(
	maxChars int,
	proxy string,
	format string,
	fetchLimitBytes int64,
	privateHostWhitelist []string,
) (*WebFetchTool, error) {
	return integrationtools.NewWebFetchToolWithProxy(maxChars, proxy, format, fetchLimitBytes, privateHostWhitelist)
}

func NewWebFetchToolWithConfig(
	maxChars int,
	proxy string,
	format string,
	fetchLimitBytes int64,
	privateHostWhitelist []string,
) (*WebFetchTool, error) {
	return integrationtools.NewWebFetchToolWithConfig(maxChars, proxy, format, fetchLimitBytes, privateHostWhitelist)
}
