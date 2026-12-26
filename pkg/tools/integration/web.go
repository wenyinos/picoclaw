package integrationtools

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/utils"
)

const (
	userAgent       = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"
	userAgentHonest = "picoclaw/%s (+https://github.com/wenyinos/picoclaw; AI assistant bot)"

	// HTTP client timeouts for web tool providers.
	searchTimeout         = 10 * time.Second // Tavily, SerpAPI, Zhihu Search
	deepSeekSearchTimeout = 30 * time.Second // DeepSeek Search
	fetchTimeout          = 60 * time.Second // WebFetchTool

	defaultMaxChars        = 50000
	maxWebFetchChars       = 200000
	defaultFetchLimitBytes = 10 << 20
	maxRedirects           = 5
)

// Pre-compiled regexes for HTML text extraction
var (
	reScript     = regexp.MustCompile(`(?i)<script[\s\S]*?</script>`)
	reStyle      = regexp.MustCompile(`(?i)<style[\s\S]*?</style>`)
	reTags       = regexp.MustCompile(`<[^>]+>`)
	reWhitespace = regexp.MustCompile(`[^\S\n]+`)
	reBlankLines = regexp.MustCompile(`\n{3,}`)
)

type APIKeyPool struct {
	keys    []string
	current uint32
}

func NewAPIKeyPool(keys []string) *APIKeyPool {
	return &APIKeyPool{
		keys: keys,
	}
}

type APIKeyIterator struct {
	pool     *APIKeyPool
	startIdx uint32
	attempt  uint32
}

func (p *APIKeyPool) NewIterator() *APIKeyIterator {
	if len(p.keys) == 0 {
		return &APIKeyIterator{pool: p}
	}
	idx := atomic.AddUint32(&p.current, 1) - 1
	return &APIKeyIterator{
		pool:     p,
		startIdx: idx,
	}
}

func (it *APIKeyIterator) Next() (string, bool) {
	length := uint32(len(it.pool.keys))
	if length == 0 || it.attempt >= length {
		return "", false
	}
	key := it.pool.keys[(it.startIdx+it.attempt)%length]
	it.attempt++
	return key, true
}

type SearchProvider interface {
	Search(ctx context.Context, query string, count int, rangeCode string) (string, error)
}

type SearchResultItem struct {
	Title     string
	URL       string
	Snippet   string
	Published string
}

type WebSearchTool struct {
	provider         SearchProvider
	maxResults       int
	providerResolver func(query string) (SearchProvider, int)
}

type WebSearchToolOptions struct {
	Provider                 string
	TavilyAPIKeys            []string
	TavilyBaseURL            string
	TavilyMaxResults         int
	TavilyEnabled            bool
	SerpAPIAPIKey            string
	SerpAPIBaseURL           string
	SerpAPIMaxResults        int
	SerpAPIEnabled           bool
	DeepSeekSearchAPIKey     string
	DeepSeekSearchBaseURL    string
	DeepSeekSearchMaxResults int
	DeepSeekSearchEnabled    bool
	ZhihuSearchAccessSecret  string
	ZhihuSearchBaseURL       string
	ZhihuSearchMaxResults    int
	ZhihuSearchEnabled       bool
	Proxy                    string
}

func WebSearchToolOptionsFromConfig(cfg *config.Config) WebSearchToolOptions {
	return WebSearchToolOptions{
		Provider:                 cfg.Tools.Web.Provider,
		TavilyAPIKeys:            cfg.Tools.Web.Tavily.APIKeys.Values(),
		TavilyBaseURL:            cfg.Tools.Web.Tavily.BaseURL,
		TavilyMaxResults:         cfg.Tools.Web.Tavily.MaxResults,
		TavilyEnabled:            cfg.Tools.Web.Tavily.Enabled,
		SerpAPIAPIKey:            cfg.Tools.Web.SerpAPI.APIKey.String(),
		SerpAPIBaseURL:           cfg.Tools.Web.SerpAPI.BaseURL,
		SerpAPIMaxResults:        cfg.Tools.Web.SerpAPI.MaxResults,
		SerpAPIEnabled:           cfg.Tools.Web.SerpAPI.Enabled,
		DeepSeekSearchAPIKey:     cfg.Tools.Web.DeepSeekSearch.APIKey.String(),
		DeepSeekSearchBaseURL:    cfg.Tools.Web.DeepSeekSearch.BaseURL,
		DeepSeekSearchMaxResults: cfg.Tools.Web.DeepSeekSearch.MaxResults,
		DeepSeekSearchEnabled:    cfg.Tools.Web.DeepSeekSearch.Enabled,
		ZhihuSearchAccessSecret:  cfg.Tools.Web.ZhihuSearch.AccessSecret.String(),
		ZhihuSearchBaseURL:       cfg.Tools.Web.ZhihuSearch.BaseURL,
		ZhihuSearchMaxResults:    cfg.Tools.Web.ZhihuSearch.MaxResults,
		ZhihuSearchEnabled:       cfg.Tools.Web.ZhihuSearch.Enabled,
		Proxy:                    cfg.Tools.Web.Proxy,
	}
}

func WebSearchProviderReady(opts WebSearchToolOptions, name string) bool {
	return opts.providerReady(name)
}

func ResolveWebSearchProviderName(opts WebSearchToolOptions, query string) (string, error) {
	return opts.resolveProviderName(query)
}

var (
	knownWebSearchProviders = []string{
		"tavily",
		"serpapi",
		"deepseek_search",
		"zhihu_search",
	}
	autoWebSearchProviders = []string{"deepseek_search", "tavily", "serpapi", "zhihu_search"}
)

func isKnownWebSearchProvider(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, known := range knownWebSearchProviders {
		if name == known {
			return true
		}
	}
	return false
}

func (opts WebSearchToolOptions) providerReady(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "tavily":
		return opts.TavilyEnabled && len(opts.TavilyAPIKeys) > 0
	case "serpapi":
		return opts.SerpAPIEnabled && strings.TrimSpace(opts.SerpAPIAPIKey) != ""
	case "deepseek_search":
		return opts.DeepSeekSearchEnabled && strings.TrimSpace(opts.DeepSeekSearchAPIKey) != ""
	case "zhihu_search":
		return opts.ZhihuSearchEnabled && strings.TrimSpace(opts.ZhihuSearchAccessSecret) != ""
	default:
		return false
	}
}

func (opts WebSearchToolOptions) normalizedProviderName() string {
	providerName := strings.ToLower(strings.TrimSpace(opts.Provider))
	if providerName != "" && providerName != "auto" && !isKnownWebSearchProvider(providerName) {
		// Tolerate stale or manually edited config values at runtime by
		// treating them as "auto" and falling back to the next ready provider.
		return "auto"
	}
	return providerName
}

func (opts WebSearchToolOptions) resolveProviderName(query string) (string, error) {
	_ = query
	providerName := opts.normalizedProviderName()
	if providerName != "" && providerName != "auto" && opts.providerReady(providerName) {
		return providerName, nil
	}

	for _, name := range autoWebSearchProviders {
		if opts.providerReady(name) {
			return name, nil
		}
	}

	return "", nil
}

func (opts WebSearchToolOptions) providerByName(name string) (SearchProvider, int, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "auto":
		return nil, 0, nil
	case "serpapi":
		if !opts.providerReady("serpapi") {
			return nil, 0, nil
		}
		client, err := utils.CreateHTTPClient(opts.Proxy, searchTimeout)
		if err != nil {
			return nil, 0, fmt.Errorf("failed to create HTTP client for SerpAPI: %w", err)
		}
		maxResults := 10
		if opts.SerpAPIMaxResults > 0 {
			maxResults = min(opts.SerpAPIMaxResults, 10)
		}
		return &SerpAPISearchProvider{
			apiKey:  opts.SerpAPIAPIKey,
			baseURL: opts.SerpAPIBaseURL,
			proxy:   opts.Proxy,
			client:  client,
		}, maxResults, nil
	case "tavily":
		if !opts.providerReady("tavily") {
			return nil, 0, nil
		}
		client, err := utils.CreateHTTPClient(opts.Proxy, searchTimeout)
		if err != nil {
			return nil, 0, fmt.Errorf("failed to create HTTP client for Tavily: %w", err)
		}
		maxResults := 10
		if opts.TavilyMaxResults > 0 {
			maxResults = min(opts.TavilyMaxResults, 10)
		}
		return &TavilySearchProvider{
			keyPool: NewAPIKeyPool(opts.TavilyAPIKeys),
			baseURL: opts.TavilyBaseURL,
			proxy:   opts.Proxy,
			client:  client,
		}, maxResults, nil
	case "deepseek_search":
		if !opts.providerReady("deepseek_search") {
			return nil, 0, nil
		}
		client, err := utils.CreateHTTPClient(opts.Proxy, deepSeekSearchTimeout)
		if err != nil {
			return nil, 0, fmt.Errorf("failed to create HTTP client for DeepSeek Search: %w", err)
		}
		maxResults := 10
		if opts.DeepSeekSearchMaxResults > 0 {
			maxResults = min(opts.DeepSeekSearchMaxResults, 50)
		}
		return &DeepSeekSearchProvider{
			apiKey:  opts.DeepSeekSearchAPIKey,
			baseURL: opts.DeepSeekSearchBaseURL,
			proxy:   opts.Proxy,
			client:  client,
		}, maxResults, nil
	case "zhihu_search":
		if !opts.providerReady("zhihu_search") {
			return nil, 0, nil
		}
		client, err := utils.CreateHTTPClient(opts.Proxy, searchTimeout)
		if err != nil {
			return nil, 0, fmt.Errorf("failed to create HTTP client for Zhihu Search: %w", err)
		}
		maxResults := 10
		if opts.ZhihuSearchMaxResults > 0 {
			maxResults = min(opts.ZhihuSearchMaxResults, 10)
		}
		return &ZhihuSearchProvider{
			accessSecret: opts.ZhihuSearchAccessSecret,
			baseURL:      opts.ZhihuSearchBaseURL,
			proxy:        opts.Proxy,
			client:       client,
		}, maxResults, nil
	default:
		return nil, 0, fmt.Errorf("unknown web search provider %q", name)
	}
}

func (opts WebSearchToolOptions) buildProviderResolver() (func(query string) (SearchProvider, int), error) {
	providersByName := make(map[string]SearchProvider, len(knownWebSearchProviders))
	maxResultsByName := make(map[string]int, len(knownWebSearchProviders))

	for _, name := range knownWebSearchProviders {
		if !opts.providerReady(name) {
			continue
		}
		provider, maxResults, err := opts.providerByName(name)
		if err != nil {
			return nil, err
		}
		if provider == nil {
			continue
		}
		providersByName[name] = provider
		maxResultsByName[name] = maxResults
	}

	return func(query string) (SearchProvider, int) {
		name, err := opts.resolveProviderName(query)
		if err != nil {
			return nil, 0
		}
		provider, ok := providersByName[name]
		if !ok {
			return nil, 0
		}
		return provider, maxResultsByName[name]
	}, nil
}

func NewWebSearchTool(opts WebSearchToolOptions) (*WebSearchTool, error) {
	resolver, err := opts.buildProviderResolver()
	if err != nil {
		return nil, err
	}
	provider, maxResults := resolver("")
	if provider == nil {
		return nil, nil
	}

	return &WebSearchTool{
		provider:         provider,
		maxResults:       maxResults,
		providerResolver: resolver,
	}, nil
}

func (t *WebSearchTool) Name() string {
	return "web_search"
}

func (t *WebSearchTool) Description() string {
	return "Search the web for current information. Supports query, count, and an optional temporal range filter. Returns titles, URLs, and snippets from search results."
}

func (t *WebSearchTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"query": map[string]any{
				"type":        "string",
				"description": "Search query",
			},
			"count": map[string]any{
				"type":        "integer",
				"description": "Number of results (default: 10, max: 10)",
				"minimum":     1.0,
				"maximum":     10.0,
			},
			"range": map[string]any{
				"type":        "string",
				"description": "Optional time filter: d (day), w (week), m (month), y (year)",
				"enum":        []string{"d", "w", "m", "y"},
			},
		},
		"required": []string{"query"},
	}
}

func (t *WebSearchTool) Execute(ctx context.Context, args map[string]any) *ToolResult {
	query, ok := args["query"].(string)
	if !ok || strings.TrimSpace(query) == "" {
		return ErrorResult("query is required")
	}
	query = strings.TrimSpace(query)

	provider := t.provider
	maxResults := t.maxResults
	if t.providerResolver != nil {
		provider, maxResults = t.providerResolver(query)
	}
	if provider == nil {
		return ErrorResult("search provider is not configured")
	}

	count64, err := getInt64Arg(args, "count", int64(maxResults))
	if err != nil {
		return ErrorResult(err.Error())
	}
	count := maxResults
	if count64 > 0 && count64 <= 10 {
		count = min(int(count64), maxResults)
	}

	rangeCode, err := normalizeSearchRange("")
	if err != nil {
		return ErrorResult(err.Error())
	}
	if rawRange, exists := args["range"]; exists {
		rangeStr, ok := rawRange.(string)
		if !ok {
			return ErrorResult("range must be a string")
		}
		rangeCode, err = normalizeSearchRange(rangeStr)
		if err != nil {
			return ErrorResult(err.Error())
		}
	}

	result, err := provider.Search(ctx, query, count, rangeCode)
	if err != nil {
		return ErrorResult(fmt.Sprintf("search failed: %v", err))
	}

	return &ToolResult{
		ForLLM:  result,
		ForUser: result,
	}
}
