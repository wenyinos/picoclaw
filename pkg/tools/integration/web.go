package integrationtools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/utils"
)

const (
	userAgent       = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"
	userAgentHonest = "picoclaw/%s (+https://github.com/sipeed/picoclaw; AI assistant bot)"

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

func normalizeSearchRange(raw string) (string, error) {
	rangeCode := strings.ToLower(strings.TrimSpace(raw))
	switch rangeCode {
	case "", "d", "w", "m", "y":
		return rangeCode, nil
	default:
		return "", fmt.Errorf("range must be one of: d, w, m, y")
	}
}

func mapTavilyTimeRange(rangeCode string) string {
	switch rangeCode {
	case "d":
		return "day"
	case "w":
		return "week"
	case "m":
		return "month"
	case "y":
		return "year"
	default:
		return ""
	}
}

type TavilySearchProvider struct {
	keyPool *APIKeyPool
	baseURL string
	proxy   string
	client  *http.Client
}

func (p *TavilySearchProvider) Search(
	ctx context.Context,
	query string,
	count int,
	rangeCode string,
) (string, error) {
	if p.keyPool == nil || len(p.keyPool.keys) == 0 {
		return "", errors.New("no API key provided")
	}

	searchURL := p.baseURL
	if searchURL == "" {
		searchURL = "https://api.tavily.com/search"
	}

	var lastErr error
	iter := p.keyPool.NewIterator()

	for {
		apiKey, ok := iter.Next()
		if !ok {
			break
		}

		payload := map[string]any{
			"api_key":             apiKey,
			"query":               query,
			"search_depth":        "advanced",
			"include_answer":      false,
			"include_images":      false,
			"include_raw_content": false,
			"max_results":         count,
		}
		if timeRange := mapTavilyTimeRange(rangeCode); timeRange != "" {
			payload["time_range"] = timeRange
		}

		bodyBytes, err := json.Marshal(payload)
		if err != nil {
			return "", fmt.Errorf("failed to marshal payload: %w", err)
		}

		req, err := http.NewRequestWithContext(ctx, "POST", searchURL, bytes.NewBuffer(bodyBytes))
		if err != nil {
			return "", fmt.Errorf("failed to create request: %w", err)
		}

		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", userAgent)

		resp, err := p.client.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("request failed: %w", err)
			continue
		}

		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()

		if err != nil {
			lastErr = fmt.Errorf("failed to read response: %w", err)
			continue
		}

		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("tavily api error (status %d): %s", resp.StatusCode, string(body))
			if resp.StatusCode == http.StatusTooManyRequests ||
				resp.StatusCode == http.StatusUnauthorized ||
				resp.StatusCode == http.StatusForbidden ||
				resp.StatusCode >= 500 {
				continue
			}
			return "", lastErr
		}

		var searchResp struct {
			Results []struct {
				Title   string `json:"title"`
				URL     string `json:"url"`
				Content string `json:"content"`
			} `json:"results"`
		}

		if err := json.Unmarshal(body, &searchResp); err != nil {
			return "", fmt.Errorf("failed to parse response: %w", err)
		}

		results := searchResp.Results
		if len(results) == 0 {
			return fmt.Sprintf("No results for: %s", query), nil
		}

		var lines []string
		lines = append(lines, fmt.Sprintf("Results for: %s (via Tavily)", query))
		for i, item := range results {
			if i >= count {
				break
			}
			lines = append(lines, fmt.Sprintf("%d. %s\n   %s", i+1, item.Title, item.URL))
			if item.Content != "" {
				lines = append(lines, fmt.Sprintf("   %s", item.Content))
			}
		}

		return strings.Join(lines, "\n"), nil
	}

	return "", fmt.Errorf("all api keys failed, last error: %w", lastErr)
}

func mapSerpAPITimeRange(rangeCode string) string {
	switch rangeCode {
	case "d":
		return "qdr:d"
	case "w":
		return "qdr:w"
	case "m":
		return "qdr:m"
	case "y":
		return "qdr:y"
	default:
		return ""
	}
}

type SerpAPISearchProvider struct {
	apiKey  string
	baseURL string
	proxy   string
	client  *http.Client
}

func (p *SerpAPISearchProvider) Search(
	ctx context.Context,
	query string,
	count int,
	rangeCode string,
) (string, error) {
	if strings.TrimSpace(p.apiKey) == "" {
		return "", errors.New("no API key provided")
	}
	if count < 1 {
		count = 10
	}
	if count > 10 {
		count = 10
	}
	endpoint := strings.TrimSpace(p.baseURL)
	if endpoint == "" {
		endpoint = "https://serpapi.com/search.json"
	}
	params := url.Values{}
	params.Set("engine", "google")
	params.Set("q", query)
	params.Set("api_key", p.apiKey)
	params.Set("num", strconv.Itoa(count))
	if tbs := mapSerpAPITimeRange(rangeCode); tbs != "" {
		params.Set("tbs", tbs)
	}
	separator := "?"
	if strings.Contains(endpoint, "?") {
		separator = "&"
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		endpoint+separator+params.Encode(),
		nil,
	)
	if err != nil {
		return "", fmt.Errorf("create SerpAPI request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := p.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("SerpAPI request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", fmt.Errorf("read SerpAPI response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("SerpAPI error (status %d): %s", resp.StatusCode, string(body))
	}

	var result struct {
		OrganicResults []struct {
			Title   string `json:"title"`
			Link    string `json:"link"`
			Snippet string `json:"snippet"`
			Date    string `json:"date"`
			Source  string `json:"source"`
		} `json:"organic_results"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", fmt.Errorf("parse SerpAPI response: %w", err)
	}
	if strings.TrimSpace(result.Error) != "" {
		return "", fmt.Errorf("SerpAPI error: %s", result.Error)
	}
	if len(result.OrganicResults) == 0 {
		return fmt.Sprintf("No results for: %s", query), nil
	}

	lines := []string{fmt.Sprintf("Results for: %s (via SerpAPI)", query)}
	for i, item := range result.OrganicResults {
		if i >= count {
			break
		}
		title := cleanSearchText(item.Title)
		if title == "" {
			title = item.Link
		}
		lines = append(lines, fmt.Sprintf("%d. %s\n   %s", i+1, title, item.Link))
		if snippet := cleanSearchText(item.Snippet); snippet != "" {
			lines = append(lines, "   "+snippet)
		}
		if item.Date != "" {
			lines = append(lines, "   Published: "+item.Date)
		}
		if item.Source != "" {
			lines = append(lines, "   Source: "+item.Source)
		}
	}
	return strings.Join(lines, "\n"), nil
}

func cleanSearchText(content string) string {
	return strings.TrimSpace(html.UnescapeString(stripTags(content)))
}

func stripTags(content string) string {
	return reTags.ReplaceAllString(content, "")
}

type DeepSeekSearchProvider struct {
	apiKey  string
	baseURL string
	proxy   string
	client  *http.Client
}

func applyDeepSeekRangeHint(query, rangeCode string) string {
	if rangeCode == "" {
		return query
	}
	lower := strings.ToLower(query)
	if strings.Contains(lower, " after:") || strings.Contains(lower, " before:") {
		return query
	}

	now := time.Now().UTC()
	var cutoff time.Time
	switch rangeCode {
	case "d":
		cutoff = now.AddDate(0, 0, -1)
	case "w":
		cutoff = now.AddDate(0, 0, -7)
	case "m":
		cutoff = now.AddDate(0, -1, 0)
	case "y":
		cutoff = now.AddDate(-1, 0, 0)
	default:
		return query
	}
	return query + " after:" + cutoff.Format("2006-01-02")
}

func (p *DeepSeekSearchProvider) Search(
	ctx context.Context,
	query string,
	count int,
	rangeCode string,
) (string, error) {
	if p.apiKey == "" {
		return "", errors.New("no API key provided")
	}

	searchURL := p.baseURL
	if searchURL == "" {
		searchURL = "https://api.deepseek.com/v1/tools/search"
	}

	if count < 1 {
		count = 10
	}
	if count > 50 {
		count = 50
	}

	payload := map[string]any{
		"query": applyDeepSeekRangeHint(query, rangeCode),
		"count": count,
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("failed to marshal payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", searchURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)

	resp, err := p.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("deepseek search request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("failed to read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("deepseek search API error %d: %s", resp.StatusCode, string(body))
	}

	var result struct {
		Results []struct {
			Title    string `json:"title"`
			URL      string `json:"url"`
			Snippet  string `json:"snippet"`
			Summary  string `json:"summary"`
			Date     string `json:"date"`
			SiteName string `json:"site_name"`
		} `json:"results"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", fmt.Errorf("failed to parse response: %w", err)
	}
	if len(result.Results) == 0 {
		return fmt.Sprintf("No results for: %s", query), nil
	}

	lines := []string{fmt.Sprintf("Results for: %s (via DeepSeek Search)", query)}
	for i, item := range result.Results {
		if i >= count {
			break
		}
		title := cleanSearchText(item.Title)
		if title == "" {
			title = item.URL
		}
		lines = append(lines, fmt.Sprintf("%d. %s\n   %s", i+1, title, item.URL))
		detail := cleanSearchText(item.Snippet)
		if detail == "" {
			detail = cleanSearchText(item.Summary)
		}
		if detail != "" {
			lines = append(lines, "   "+detail)
		}
		if item.Date != "" {
			lines = append(lines, "   Published: "+item.Date)
		}
		if item.SiteName != "" {
			lines = append(lines, "   Site: "+item.SiteName)
		}
	}

	return strings.Join(lines, "\n"), nil
}

func mapZhihuTimeRange(rangeCode string) string {
	now := time.Now().Unix()
	var cutoff int64
	switch rangeCode {
	case "d":
		cutoff = now - 24*60*60
	case "w":
		cutoff = now - 7*24*60*60
	case "m":
		cutoff = now - 30*24*60*60
	case "y":
		cutoff = now - 365*24*60*60
	default:
		return ""
	}
	return fmt.Sprintf("publish_time>=%d", cutoff)
}

func truncateSearchSnippet(content string, maxRunes int) string {
	if maxRunes <= 0 {
		return content
	}
	runes := []rune(content)
	if len(runes) <= maxRunes {
		return content
	}
	return strings.TrimSpace(string(runes[:maxRunes])) + "…"
}

const zhihuSnippetMaxRunes = 400

// ZhihuSearchProvider calls Zhihu's global search API. Zhihu authenticates
// with an Access Secret (Bearer token) plus a signed timestamp header.
type ZhihuSearchProvider struct {
	accessSecret string
	baseURL      string
	proxy        string
	client       *http.Client
}

func (p *ZhihuSearchProvider) Search(
	ctx context.Context,
	query string,
	count int,
	rangeCode string,
) (string, error) {
	if strings.TrimSpace(p.accessSecret) == "" {
		return "", errors.New("no access secret provided")
	}
	if count < 1 {
		count = 10
	}
	if count > 20 {
		count = 20
	}
	endpoint := strings.TrimSpace(p.baseURL)
	if endpoint == "" {
		endpoint = "https://developer.zhihu.com/api/v1/content/global_search"
	}
	params := url.Values{}
	params.Set("Query", query)
	params.Set("Count", strconv.Itoa(count))
	params.Set("SearchDB", "all")
	if filter := mapZhihuTimeRange(rangeCode); filter != "" {
		params.Set("Filter", filter)
	}
	separator := "?"
	if strings.Contains(endpoint, "?") {
		separator = "&"
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		endpoint+separator+params.Encode(),
		nil,
	)
	if err != nil {
		return "", fmt.Errorf("create Zhihu search request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+p.accessSecret)
	req.Header.Set("X-Request-Timestamp", strconv.FormatInt(time.Now().Unix(), 10))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)

	resp, err := p.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("Zhihu search request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", fmt.Errorf("read Zhihu search response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Zhihu search error (status %d): %s", resp.StatusCode, string(body))
	}

	var result struct {
		Code    int    `json:"Code"`
		Message string `json:"Message"`
		Data    struct {
			HasMore bool `json:"HasMore"`
			Items   []struct {
				Title          string `json:"Title"`
				ContentType    string `json:"ContentType"`
				ContentID      string `json:"ContentID"`
				ContentText    string `json:"ContentText"`
				URL            string `json:"Url"`
				CommentCount   int    `json:"CommentCount"`
				VoteUpCount    int    `json:"VoteUpCount"`
				AuthorName     string `json:"AuthorName"`
				EditTime       int64  `json:"EditTime"`
				AuthorityLevel string `json:"AuthorityLevel"`
			} `json:"Items"`
		} `json:"Data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", fmt.Errorf("parse Zhihu search response: %w", err)
	}
	if result.Code != 0 {
		return "", fmt.Errorf("Zhihu search error (code %d): %s", result.Code, result.Message)
	}

	items := result.Data.Items
	if len(items) == 0 {
		return fmt.Sprintf("No results for: %s", query), nil
	}

	lines := []string{fmt.Sprintf("Results for: %s (via Zhihu Search)", query)}
	for i, item := range items {
		if i >= count {
			break
		}
		title := cleanSearchText(item.Title)
		if title == "" {
			title = item.URL
		}
		lines = append(lines, fmt.Sprintf("%d. %s\n   %s", i+1, title, item.URL))

		meta := make([]string, 0, 5)
		if item.ContentType != "" {
			meta = append(meta, "Type: "+item.ContentType)
		}
		if item.AuthorName != "" {
			meta = append(meta, "Author: "+item.AuthorName)
		}
		if item.VoteUpCount > 0 {
			meta = append(meta, fmt.Sprintf("Votes: %d", item.VoteUpCount))
		}
		if item.CommentCount > 0 {
			meta = append(meta, fmt.Sprintf("Comments: %d", item.CommentCount))
		}
		if item.AuthorityLevel != "" {
			meta = append(meta, "Authority: "+item.AuthorityLevel)
		}
		if len(meta) > 0 {
			lines = append(lines, "   "+strings.Join(meta, " · "))
		}
		if item.EditTime > 0 {
			lines = append(
				lines,
				"   Published: "+time.Unix(item.EditTime, 0).UTC().Format("2006-01-02"),
			)
		}
		if snippet := cleanSearchText(item.ContentText); snippet != "" {
			lines = append(lines, "   "+truncateSearchSnippet(snippet, zhihuSnippetMaxRunes))
		}
	}

	return strings.Join(lines, "\n"), nil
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

type WebFetchTool struct {
	maxChars        int
	proxy           string
	client          *http.Client
	format          string
	fetchLimitBytes int64
	whitelist       *utils.PrivateHostWhitelist
}

func NewWebFetchTool(maxChars int, format string, fetchLimitBytes int64) (*WebFetchTool, error) {
	// createHTTPClient cannot fail with an empty proxy string.
	return NewWebFetchToolWithConfig(maxChars, "", format, fetchLimitBytes, nil)
}

// allowPrivateWebFetchHosts controls whether loopback/private hosts are allowed.
// This is false in normal runtime to reduce SSRF exposure, and tests can override it temporarily.
var allowPrivateWebFetchHosts atomic.Bool

func NewWebFetchToolWithProxy(
	maxChars int,
	proxy string,
	format string,
	fetchLimitBytes int64,
	privateHostWhitelist []string,
) (*WebFetchTool, error) {
	return NewWebFetchToolWithConfig(maxChars, proxy, format, fetchLimitBytes, privateHostWhitelist)
}

func NewWebFetchToolWithConfig(
	maxChars int,
	proxy string,
	format string,
	fetchLimitBytes int64,
	privateHostWhitelist []string,
) (*WebFetchTool, error) {
	if maxChars <= 0 {
		maxChars = defaultMaxChars
	}
	whitelist, err := utils.NewPrivateHostWhitelist(privateHostWhitelist)
	if err != nil {
		return nil, fmt.Errorf("failed to parse web fetch private host whitelist: %w", err)
	}
	client, err := utils.CreateSafeHTTPClient(utils.SafeHTTPClientOptions{
		ProxyURL:             proxy,
		Timeout:              fetchTimeout,
		PrivateHostWhitelist: privateHostWhitelist,
		AllowPrivateHosts: func() bool {
			return allowPrivateWebFetchHosts.Load()
		},
		MaxRedirects: maxRedirects,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create HTTP client for web fetch: %w", err)
	}
	if fetchLimitBytes <= 0 {
		fetchLimitBytes = 10 * 1024 * 1024 // Security Fallback
	}
	return &WebFetchTool{
		maxChars:        maxChars,
		proxy:           proxy,
		client:          client,
		format:          format,
		fetchLimitBytes: fetchLimitBytes,
		whitelist:       whitelist,
	}, nil
}

func (t *WebFetchTool) Name() string {
	return "web_fetch"
}

func (t *WebFetchTool) Description() string {
	return "Fetch a URL and extract readable content (HTML to text). Use this to get weather info, news, articles, or any web content."
}

func (t *WebFetchTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"url": map[string]any{
				"type":        "string",
				"description": "URL to fetch",
			},
			"maxChars": map[string]any{
				"type":        "integer",
				"description": "Maximum characters to extract",
				"minimum":     100.0,
			},
		},
		"required": []string{"url"},
	}
}

func (t *WebFetchTool) Execute(ctx context.Context, args map[string]any) *ToolResult {
	urlStr, ok := args["url"].(string)
	if !ok {
		return ErrorResult("url is required")
	}

	parsedURL, err := url.Parse(urlStr)
	if err != nil {
		return ErrorResult(fmt.Sprintf("invalid URL: %v", err))
	}

	if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
		return ErrorResult("only http/https URLs are allowed")
	}

	if parsedURL.Host == "" {
		return ErrorResult("missing domain in URL")
	}

	// Lightweight pre-flight: block obvious localhost/literal-IP without DNS resolution.
	// The real SSRF guard is newSafeDialContext at connect time.
	hostname := parsedURL.Hostname()
	if utils.IsObviousPrivateHost(hostname, t.whitelist, func() bool {
		return allowPrivateWebFetchHosts.Load()
	}) {
		return ErrorResult("fetching private or local network hosts is not allowed")
	}

	maxChars := t.maxChars
	if mc, ok := args["maxChars"].(float64); ok {
		if int(mc) > 100 {
			maxChars = int(mc)
		}
	}
	if maxChars > maxWebFetchChars {
		maxChars = maxWebFetchChars
	}

	limit := t.fetchLimitBytes
	if limit <= 0 {
		limit = defaultFetchLimitBytes
	}
	doFetch := func(ua string) (*http.Response, []byte, error) {
		req, reqErr := http.NewRequestWithContext(ctx, "GET", urlStr, nil)
		if reqErr != nil {
			return nil, nil, fmt.Errorf("failed to create request: %w", reqErr)
		}
		utils.AllowConfiguredProxyFirstHop(req, t.client.Transport)
		req.Header.Set("User-Agent", ua)
		resp, doErr := t.client.Do(req)
		if doErr != nil {
			return nil, nil, fmt.Errorf("request failed: %w", doErr)
		}
		resp.Body = http.MaxBytesReader(nil, resp.Body, limit)

		b, readErr := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		if readErr == nil && int64(len(b)) > limit {
			return resp, nil, &http.MaxBytesError{Limit: limit}
		}
		return resp, b, readErr
	}

	resp, body, err := doFetch(userAgent)
	if resp != nil && resp.Body != nil {
		defer resp.Body.Close()
	}

	if err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			return ErrorResult(
				fmt.Sprintf(
					"failed to read response: size exceeded %d bytes limit",
					t.fetchLimitBytes,
				),
			)
		}
		return ErrorResult(err.Error())
	}

	// Cloudflare (and similar WAFs) signal bot challenges with 403 + cf-mitigated: challenge.
	// Retry once with an honest User-Agent that identifies picoclaw, which some
	// operators explicitly allow-list for AI assistants.
	if resp.StatusCode == http.StatusForbidden && resp.Header.Get("Cf-Mitigated") == "challenge" {
		logger.DebugCF("tool", "Cloudflare challenge detected, retrying with honest User-Agent",
			map[string]any{"url": urlStr})
		honestUA := fmt.Sprintf(userAgentHonest, config.Version)
		resp2, body2, err2 := doFetch(honestUA)
		if resp2 != nil && resp2.Body != nil {
			defer resp2.Body.Close()
		}

		if err2 == nil {
			resp, body = resp2, body2
		} else {
			var maxBytesErr *http.MaxBytesError
			if errors.As(err2, &maxBytesErr) {
				return ErrorResult(
					fmt.Sprintf("failed to read response: size exceeded %d bytes limit", t.fetchLimitBytes),
				)
			}
			return ErrorResult(err2.Error())
		}
	}

	bodyStr := string(body)
	contentType := resp.Header.Get("Content-Type")

	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		// The most common error here is "mime: no media type" if the header is empty.
		logger.WarnCF("tool", "Failed to parse Content-Type", map[string]any{
			"raw_header": contentType,
			"error":      err.Error(),
		})

		// security fallback
		mediaType = "application/octet-stream"
	}

	charset, hasCharset := params["charset"]
	if hasCharset {
		// If the charset is not utf-8, we might have to convert the bodyStr
		// before passing it to the HTML/Markdown parser
		if strings.ToLower(charset) != "utf-8" {
			logger.WarnCF(
				"tool",
				"Note: the content is not in UTF-8",
				map[string]any{"charset": charset},
			)
		}
	}

	var text, extractor string

	switch {
	case mediaType == "application/json":
		var jsonData any
		if err := json.Unmarshal(body, &jsonData); err != nil {
			text = bodyStr
			extractor = "raw"
			break
		}

		formatted, err := json.MarshalIndent(jsonData, "", "  ")
		if err != nil {
			text = bodyStr
			extractor = "raw"
			break
		}

		text = string(formatted)
		extractor = "json"

	case mediaType == "text/html" || looksLikeHTML(bodyStr):
		switch strings.ToLower(t.format) {
		case "markdown":
			var err error
			text, err = utils.HtmlToMarkdown(bodyStr)
			if err != nil {
				return ErrorResult(fmt.Sprintf("failed to HTML to markdown: %v", err))
			}
			extractor = "markdown"

		default:
			text = t.extractText(bodyStr)
			extractor = "text"
		}

	default:
		text = bodyStr
		extractor = "raw"
	}

	runes := []rune(text)
	truncated := len(runes) > maxChars
	if truncated {
		text = string(runes[:maxChars]) + "\n[Content truncated due to size limit]"
	}

	result := map[string]any{
		"url":       urlStr,
		"status":    resp.StatusCode,
		"extractor": extractor,
		"truncated": truncated,
		"length":    len(text),
		"text":      text,
	}

	resultJSON, marshalErr := json.MarshalIndent(result, "", "  ")
	if marshalErr != nil {
		return ErrorResult(fmt.Sprintf("failed to marshal result: %v", marshalErr))
	}

	return &ToolResult{
		ForLLM: string(resultJSON),
		ForUser: fmt.Sprintf(
			"Fetched %d bytes from %s (extractor: %s, truncated: %v)",
			len(text),
			urlStr,
			extractor,
			truncated,
		),
	}
}

func looksLikeHTML(body string) bool {
	if body == "" {
		return false
	}

	lower := strings.ToLower(body)

	return strings.HasPrefix(body, "<!doctype") ||
		strings.HasPrefix(lower, "<html")
}

func (t *WebFetchTool) extractText(htmlContent string) string {
	result := reScript.ReplaceAllLiteralString(htmlContent, "")
	result = reStyle.ReplaceAllLiteralString(result, "")
	result = reTags.ReplaceAllLiteralString(result, "")

	result = strings.TrimSpace(result)

	result = reWhitespace.ReplaceAllString(result, " ")
	result = reBlankLines.ReplaceAllString(result, "\n\n")

	lines := strings.Split(result, "\n")
	var cleanLines []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			cleanLines = append(cleanLines, line)
		}
	}

	return strings.Join(cleanLines, "\n")
}

func newSafeDialContext(
	dialer *net.Dialer,
	whitelist *utils.PrivateHostWhitelist,
) func(context.Context, string, string) (net.Conn, error) {
	return utils.NewSafeDialContext(dialer, whitelist, func() bool {
		return allowPrivateWebFetchHosts.Load()
	})
}

func newPrivateHostWhitelist(entries []string) (*utils.PrivateHostWhitelist, error) {
	return utils.NewPrivateHostWhitelist(entries)
}

func isPrivateOrRestrictedIP(ip net.IP) bool {
	return utils.IsPrivateOrRestrictedIP(ip)
}
