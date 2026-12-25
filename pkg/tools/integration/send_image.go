package integrationtools

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/h2non/filetype"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/media"
	fstools "github.com/sipeed/picoclaw/pkg/tools/fs"
	"github.com/sipeed/picoclaw/pkg/utils"
)

const (
	tavilyImageSearchEndpoint   = "https://api.tavily.com/search"
	serpAPIImageSearchEndpoint  = "https://serpapi.com/search.json"
	deepSeekImageSearchEndpoint = "https://api.deepseek.com/v1/tools/search"
	imageSearchTimeout          = 20 * time.Second
	deepSeekImageSearchTimeout  = 45 * time.Second
	imageDownloadTimeout        = 10 * time.Second
	imageSendTimeout            = 60 * time.Second
	imageSearchMaxBytes         = 2 << 20
	imageSearchMaxResults       = 20
	imageDownloadAttempts       = 5
	deepSeekMaxImageBytes       = 32 << 20
	deepSeekMaxImageDimension   = 8192
	deepSeekMinImageDimension   = 10
)

var reUnsafeImageName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// SendImageTool searches for a picture, downloads it into the workspace media
// cache, and sends it to the active chat. It owns all downloaded files through
// the MediaStore cleanup policy so the periodic media cleaner can remove them.
type SendImageTool struct {
	workspace           string
	maxFileSize         int
	mediaStore          media.MediaStore
	channelGate         func(channel string) error
	client              *http.Client
	tavilyEndpoint      string
	tavilyKeys          []string
	tavilyKeyPool       *APIKeyPool
	tavilyEnabled       bool
	serpAPIEndpoint     string
	serpAPIKey          string
	serpAPIMaxResults   int
	serpAPIEnabled      bool
	deepSeekEndpoint    string
	deepSeekAPIKey      string
	deepSeekMaxResults  int
	deepSeekEnabled     bool
	restrictToWorkspace bool
	allowReadPaths      []*regexp.Regexp
	allowPrivate        bool
}

type imageSearchProvider struct {
	name   string
	search func(context.Context, string, int) ([]string, error)
}

// NewSendImageTool creates an image-search tool. The HTTP client is shared by
// search and download so proxy and SSRF settings stay consistent.
func NewSendImageTool(
	workspace string,
	maxFileSize int,
	store media.MediaStore,
	proxy string,
) (*SendImageTool, error) {
	if maxFileSize <= 0 {
		maxFileSize = config.DefaultMaxMediaSize
	}
	client, err := utils.CreateSafeHTTPClient(utils.SafeHTTPClientOptions{
		ProxyURL:     proxy,
		Timeout:      imageSearchTimeout,
		MaxRedirects: 5,
	})
	if err != nil {
		return nil, fmt.Errorf("send_image: create HTTP client: %w", err)
	}
	return &SendImageTool{
		workspace:           workspace,
		maxFileSize:         maxFileSize,
		mediaStore:          store,
		client:              client,
		tavilyEndpoint:      tavilyImageSearchEndpoint,
		serpAPIEndpoint:     serpAPIImageSearchEndpoint,
		deepSeekEndpoint:    deepSeekImageSearchEndpoint,
		restrictToWorkspace: true,
	}, nil
}

func (t *SendImageTool) Name() string { return "send_image" }

func (t *SendImageTool) Description() string {
	return "Search for an image and send it as the reply. " +
		"Use this tool when the user asks you to send a picture, photo, meme, or sticker (表情包), " +
		"or asks to search by an image (以图搜图/搜同款). " +
		"Provide a short, concrete search query for a text image search; set kind to \"sticker\" for 表情包/meme requests. " +
		"To search by an existing image, pass its public http(s) URL, media:// reference, or local image path in image; " +
		"query may be used as optional auxiliary text. " +
		"The tool searches the web, downloads the image into the workspace media cache, and sends it to the active chat. " +
		"The image is the entire reply; do not also send a separate text reply. " +
		"Text image search automatically uses Tavily, SerpAPI, and/or DeepSeek Search when configured; " +
		"reverse image search requires DeepSeek Search. " +
		"If the user gives a direct image URL to send as-is, pass it in url instead of query or image."
}

func (t *SendImageTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"query": map[string]any{
				"type":        "string",
				"description": "Short image search query describing the desired subject and style, for example '橘猫 窗边' or '开心 表情包'. Required for text search unless image or url is provided. In reverse image search, optional auxiliary text.",
			},
			"image": map[string]any{
				"type":        "string",
				"description": "Optional image URL (http/https), media:// reference, or workspace-local image file path used to search by image (reverse image search / 以图搜图). Requires DeepSeek Search. Do not combine with url.",
			},
			"kind": map[string]any{
				"type":        "string",
				"enum":        []string{"image", "sticker"},
				"description": "Use \"sticker\" for 表情包/meme/sticker text searches; defaults to \"image\". Not used with image.",
			},
			"url": map[string]any{
				"type":        "string",
				"description": "Optional direct http(s) image URL. When set, the image is downloaded and sent as-is; search is skipped. Do not combine with image.",
			},
			"filename": map[string]any{
				"type":        "string",
				"description": "Optional display filename for the downloaded image.",
			},
		},
		"additionalProperties": false,
	}
}

func (t *SendImageTool) SetMediaStore(store media.MediaStore) {
	t.mediaStore = store
}

// SetChannelGate installs the trusted per-channel media capability check.
func (t *SendImageTool) SetChannelGate(gate func(channel string) error) {
	t.channelGate = gate
}

// SetTavilySearch configures the Tavily image-search provider. It is enabled
// only when the host explicitly enables it and at least one API key is present.
func (t *SendImageTool) SetTavilySearch(keys []string, baseURL string, enabled bool) {
	t.tavilyKeys = append([]string(nil), keys...)
	t.tavilyKeyPool = NewAPIKeyPool(t.tavilyKeys)
	t.tavilyEndpoint = strings.TrimSpace(baseURL)
	if t.tavilyEndpoint == "" {
		t.tavilyEndpoint = tavilyImageSearchEndpoint
	}
	t.tavilyEnabled = enabled && len(t.tavilyKeys) > 0
}

// SetSerpAPISearch configures the SerpAPI Google Images provider.
func (t *SendImageTool) SetSerpAPISearch(key, endpoint string, maxResults int, enabled bool) {
	t.serpAPIKey = strings.TrimSpace(key)
	t.serpAPIEndpoint = strings.TrimSpace(endpoint)
	if t.serpAPIEndpoint == "" {
		t.serpAPIEndpoint = serpAPIImageSearchEndpoint
	}
	t.serpAPIMaxResults = maxResults
	t.serpAPIEnabled = enabled && t.serpAPIKey != ""
}

// SetDeepSeekSearch configures the DeepSeek Search provider for text image
// search (text_to_image) and reverse image search (image_to_image).
func (t *SendImageTool) SetDeepSeekSearch(apiKey, endpoint string, maxResults int, enabled bool) {
	t.deepSeekAPIKey = strings.TrimSpace(apiKey)
	t.deepSeekEndpoint = strings.TrimSpace(endpoint)
	if t.deepSeekEndpoint == "" {
		t.deepSeekEndpoint = deepSeekImageSearchEndpoint
	}
	t.deepSeekMaxResults = maxResults
	t.deepSeekEnabled = enabled && t.deepSeekAPIKey != ""
}

// SetReadPathPolicy configures local image access for reverse image search.
// It mirrors load_image: relative paths resolve from workspace and, when
// restrict is true, paths outside the workspace are rejected unless covered
// by allowPaths (the inbound media temp directory is always included by the
// agent).
func (t *SendImageTool) SetReadPathPolicy(restrict bool, allowPaths []*regexp.Regexp) {
	t.restrictToWorkspace = restrict
	t.allowReadPaths = allowPaths
}

func (t *SendImageTool) Execute(ctx context.Context, args map[string]any) *ToolResult {
	if t.mediaStore == nil {
		return ErrorResult("media store not configured")
	}
	if strings.TrimSpace(t.workspace) == "" {
		return ErrorResult("image workspace is not configured")
	}

	channel := ToolChannel(ctx)
	chatID := ToolChatID(ctx)
	if channel == "" || chatID == "" {
		return ErrorResult("images are unavailable without an active channel and chat")
	}
	if t.channelGate != nil {
		if err := t.channelGate(channel); err != nil {
			return ErrorResult(err.Error()).WithError(err)
		}
	}

	sendCtx, cancel := context.WithTimeout(ctx, imageSendTimeout)
	defer cancel()

	query := strings.TrimSpace(stringArg(args, "query"))
	directURL := strings.TrimSpace(stringArg(args, "url"))
	imageInput := strings.TrimSpace(stringArg(args, "image"))
	kind := strings.ToLower(strings.TrimSpace(stringArg(args, "kind")))
	if kind == "" {
		kind = "image"
	}
	if kind != "image" && kind != "sticker" {
		return ErrorResult("kind must be image or sticker")
	}
	if directURL != "" && imageInput != "" {
		return ErrorResult("url and image are mutually exclusive")
	}
	if imageInput != "" && kind == "sticker" {
		return ErrorResult("kind=sticker cannot be used with image (reverse image search)")
	}
	if query == "" && directURL == "" && imageInput == "" {
		return ErrorResult("query, image, or url is required")
	}

	dir := media.WorkspaceMediaDir(t.workspace)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ErrorResult(fmt.Sprintf("failed to create media cache: %v", err)).WithError(err)
	}
	filename := strings.TrimSpace(stringArg(args, "filename"))

	var lastErr error
	if directURL != "" {
		if _, err := t.parseImageURL(directURL); err != nil {
			return ErrorResult(err.Error()).WithError(err)
		}
		result, err := t.downloadAndSend(
			sendCtx, []string{directURL}, dir, filename, channel, chatID,
		)
		if result != nil {
			return result
		}
		lastErr = err
	} else if imageInput != "" {
		results, err := t.searchDeepSeekReverseImage(sendCtx, imageInput, query, imageSearchMaxResults)
		if err != nil {
			return ErrorResult("failed to search by image: " + err.Error()).WithError(err)
		}
		result, err := t.downloadAndSend(
			sendCtx, results, dir, filename, channel, chatID,
		)
		if result != nil {
			return result
		}
		lastErr = err
	} else {
		if kind == "sticker" {
			query = stickerSearchQuery(query)
		}
		providers := randomizeImageSearchProviders(t.imageSearchProviders())
		if len(providers) == 0 {
			return ErrorResult(
				"image search is disabled; enable Tavily, SerpAPI, or DeepSeek Search or pass a direct image url",
			)
		}
		for _, provider := range providers {
			results, err := provider.search(sendCtx, query, imageSearchMaxResults)
			if err != nil {
				lastErr = err
				logger.WarnCF("send-image", "image search provider failed", map[string]any{
					"provider": provider.name,
					"error":    err.Error(),
				})
				continue
			}
			if kind == "sticker" {
				results = prioritizeStickerURLs(results)
			}
			result, err := t.downloadAndSend(
				sendCtx, results, dir, filename, channel, chatID,
			)
			if result != nil {
				return result
			}
			lastErr = err
		}
	}

	if lastErr == nil {
		lastErr = errors.New("no downloadable image found")
	}
	return ErrorResult("failed to send image: " + lastErr.Error()).WithError(lastErr)
}

func (t *SendImageTool) imageSearchProviders() []imageSearchProvider {
	providers := make([]imageSearchProvider, 0, 4)
	if t.tavilyEnabled && len(t.tavilyKeys) > 0 {
		providers = append(providers, imageSearchProvider{
			name:   "tavily",
			search: t.searchTavilyImages,
		})
	}
	if t.serpAPIEnabled && t.serpAPIKey != "" {
		providers = append(providers, imageSearchProvider{
			name:   "serpapi",
			search: t.searchSerpAPIImages,
		})
	}
	if t.deepSeekEnabled && t.deepSeekAPIKey != "" {
		providers = append(providers, imageSearchProvider{
			name:   "deepseek_search",
			search: t.searchDeepSeekImages,
		})
	}
	return providers
}

// randomizeImageSearchProviders rotates the provider order so both configured
// channels get a chance to serve the request. The caller still falls back to
// the next provider when the first one yields no downloadable image.
func randomizeImageSearchProviders(providers []imageSearchProvider) []imageSearchProvider {
	if len(providers) < 2 {
		return providers
	}
	start := rand.Intn(len(providers))
	ordered := make([]imageSearchProvider, 0, len(providers))
	ordered = append(ordered, providers[start:]...)
	ordered = append(ordered, providers[:start]...)
	return ordered
}

func (t *SendImageTool) downloadAndSend(
	ctx context.Context,
	candidates []string,
	dir string,
	filename string,
	channel string,
	chatID string,
) (*ToolResult, error) {
	attempts := len(candidates)
	if attempts > imageDownloadAttempts {
		attempts = imageDownloadAttempts
	}
	if attempts == 0 {
		return nil, errors.New("no downloadable image found")
	}

	type downloadResult struct {
		index       int
		path        string
		contentType string
		err         error
	}

	downloadCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	results := make(chan downloadResult, attempts)
	for i := 0; i < attempts; i++ {
		go func(index int) {
			path, contentType, err := t.downloadImage(downloadCtx, candidates[index], dir)
			results <- downloadResult{
				index:       index,
				path:        path,
				contentType: contentType,
				err:         err,
			}
		}(i)
	}

	var lastErr error
	for received := 0; received < attempts; received++ {
		result := <-results
		if result.err != nil {
			lastErr = result.err
			logger.WarnCF("send-image", "failed to download image candidate", map[string]any{
				"index": result.index,
				"error": result.err.Error(),
			})
			continue
		}

		displayName := imageDisplayName(filename, result.contentType)
		ref, err := t.mediaStore.Store(result.path, media.MediaMeta{
			Filename:      displayName,
			ContentType:   result.contentType,
			Source:        "tool:send_image",
			CleanupPolicy: media.CleanupPolicyDeleteOnCleanup,
		}, fmt.Sprintf("tool:send_image:%s:%s", channel, chatID))
		if err != nil {
			_ = os.Remove(result.path)
			lastErr = err
			continue
		}

		cancel()
		if remaining := attempts - received - 1; remaining > 0 {
			go func() {
				for i := 0; i < remaining; i++ {
					late := <-results
					if late.path != "" {
						_ = os.Remove(late.path)
					}
				}
			}()
		}
		return &ToolResult{
			ForLLM:          "Image sent",
			Media:           []string{ref},
			ResponseHandled: true,
		}, nil
	}

	if lastErr == nil {
		lastErr = errors.New("no downloadable image found")
	}
	return nil, lastErr
}

func (t *SendImageTool) searchSerpAPIImages(ctx context.Context, query string, count int) ([]string, error) {
	if !t.serpAPIEnabled || strings.TrimSpace(t.serpAPIKey) == "" {
		return nil, errors.New("SerpAPI image search is not configured")
	}
	query, count = normalizeImageSearchQuery(query, count)
	if query == "" {
		return nil, errors.New("image search query is empty")
	}
	if t.serpAPIMaxResults > 0 && count > t.serpAPIMaxResults {
		count = t.serpAPIMaxResults
	}
	endpoint := strings.TrimSpace(t.serpAPIEndpoint)
	if endpoint == "" {
		endpoint = serpAPIImageSearchEndpoint
	}

	searchCtx, cancel := context.WithTimeout(ctx, imageSearchTimeout)
	defer cancel()
	params := url.Values{}
	params.Set("engine", "google_images")
	params.Set("q", query)
	params.Set("api_key", t.serpAPIKey)
	params.Set("num", strconv.Itoa(count))
	req, err := http.NewRequestWithContext(
		searchCtx,
		http.MethodGet,
		appendURLQuery(endpoint, params),
		nil,
	)
	if err != nil {
		return nil, fmt.Errorf("create SerpAPI image search request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	utils.AllowConfiguredProxyFirstHop(req, t.client.Transport)

	resp, err := t.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("SerpAPI image search request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, imageSearchMaxBytes))
	if err != nil {
		return nil, fmt.Errorf("read SerpAPI image search response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("SerpAPI image search error (status %d): %s", resp.StatusCode, string(body))
	}

	var searchResp struct {
		ImagesResults []struct {
			Original  string `json:"original"`
			Thumbnail string `json:"thumbnail"`
		} `json:"images_results"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &searchResp); err != nil {
		return nil, fmt.Errorf("parse SerpAPI image search response: %w", err)
	}
	if strings.TrimSpace(searchResp.Error) != "" {
		return nil, fmt.Errorf("SerpAPI image search error: %s", searchResp.Error)
	}
	urls := make([]string, 0, len(searchResp.ImagesResults))
	seen := make(map[string]struct{}, len(searchResp.ImagesResults))
	for _, item := range searchResp.ImagesResults {
		urls = appendImageURL(urls, seen, item.Original)
		urls = appendImageURL(urls, seen, item.Thumbnail)
	}
	if len(urls) == 0 {
		return nil, errors.New("SerpAPI image search returned no image results")
	}
	if len(urls) > count {
		urls = urls[:count]
	}
	return urls, nil
}

func (t *SendImageTool) searchTavilyImages(ctx context.Context, query string, count int) ([]string, error) {
	if !t.tavilyEnabled || len(t.tavilyKeys) == 0 {
		return nil, errors.New("Tavily image search is not configured")
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("image search query is empty")
	}
	if runes := []rune(query); len(runes) > 200 {
		query = string(runes[:200])
	}
	if count <= 0 {
		count = imageSearchMaxResults
	}
	if count > imageSearchMaxResults {
		count = imageSearchMaxResults
	}

	searchCtx, cancel := context.WithTimeout(ctx, imageSearchTimeout)
	defer cancel()

	endpoint := strings.TrimSpace(t.tavilyEndpoint)
	if endpoint == "" {
		endpoint = tavilyImageSearchEndpoint
	}
	keyPool := t.tavilyKeyPool
	if keyPool == nil {
		keyPool = NewAPIKeyPool(t.tavilyKeys)
	}
	iter := keyPool.NewIterator()
	var lastErr error

	for {
		apiKey, ok := iter.Next()
		if !ok {
			break
		}

		payload := map[string]any{
			"api_key":                    apiKey,
			"query":                      query,
			"search_depth":               "basic",
			"include_answer":             false,
			"include_images":             true,
			"include_image_descriptions": false,
			"include_raw_content":        false,
			"max_results":                count,
		}
		bodyBytes, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("marshal Tavily image search payload: %w", err)
		}
		req, err := http.NewRequestWithContext(
			searchCtx,
			http.MethodPost,
			endpoint,
			bytes.NewReader(bodyBytes),
		)
		if err != nil {
			return nil, fmt.Errorf("create Tavily image search request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", userAgent)
		utils.AllowConfiguredProxyFirstHop(req, t.client.Transport)

		resp, err := t.client.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("Tavily image search request failed: %w", err)
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, imageSearchMaxBytes))
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = fmt.Errorf("read Tavily image search response: %w", readErr)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf(
				"Tavily image search error (status %d): %s",
				resp.StatusCode,
				string(body),
			)
			if resp.StatusCode == http.StatusTooManyRequests ||
				resp.StatusCode == http.StatusUnauthorized ||
				resp.StatusCode == http.StatusForbidden ||
				resp.StatusCode >= 500 {
				continue
			}
			return nil, lastErr
		}

		var searchResp struct {
			Images  []json.RawMessage `json:"images"`
			Results []struct {
				Images []json.RawMessage `json:"images"`
			} `json:"results"`
		}
		if err := json.Unmarshal(body, &searchResp); err != nil {
			return nil, fmt.Errorf("parse Tavily image search response: %w", err)
		}
		images := append([]json.RawMessage(nil), searchResp.Images...)
		for _, result := range searchResp.Results {
			images = append(images, result.Images...)
		}
		urls := decodeTavilyImageURLs(images)
		if len(urls) == 0 {
			return nil, errors.New("Tavily image search returned no image results")
		}
		if len(urls) > count {
			urls = urls[:count]
		}
		return urls, nil
	}

	if lastErr == nil {
		lastErr = errors.New("no Tavily API key provided")
	}
	return nil, fmt.Errorf("all Tavily API keys failed, last error: %w", lastErr)
}

type deepSeekImageSearchResponse struct {
	Type    string `json:"type"`
	Results []struct {
		Image struct {
			OriginURL    string `json:"originurl"`
			ImageAlt     string `json:"image_alt"`
			URL          string `json:"url"`
			ThumbnailURL string `json:"thumbnail_url"`
		} `json:"image"`
		RerankScore float64 `json:"rerank_score"`
		Title       string  `json:"title"`
		URL         string  `json:"url"`
		Content     []struct {
			Type   string `json:"type"`
			Text   string `json:"text"`
			ImgURL string `json:"img_url"`
			ImgAlt string `json:"img_alt"`
		} `json:"content"`
	} `json:"results"`
}

func (t *SendImageTool) searchDeepSeekImages(ctx context.Context, query string, count int) ([]string, error) {
	if !t.deepSeekEnabled || strings.TrimSpace(t.deepSeekAPIKey) == "" {
		return nil, errors.New("DeepSeek image search is not configured")
	}
	query, count = normalizeImageSearchQuery(query, count)
	if query == "" {
		return nil, errors.New("image search query is empty")
	}
	count = t.deepSeekImageCount(count)
	return t.doDeepSeekImageSearch(ctx, map[string]any{
		"type":  "text_to_image",
		"query": query,
		"count": count,
	}, count)
}

func (t *SendImageTool) searchDeepSeekReverseImage(
	ctx context.Context,
	imageInput, query string,
	count int,
) ([]string, error) {
	if !t.deepSeekEnabled || strings.TrimSpace(t.deepSeekAPIKey) == "" {
		return nil, errors.New(
			"reverse image search requires DeepSeek Search; enable tools.web.deepseek_search and set its API key",
		)
	}
	imagePayload, err := t.deepSeekImagePayload(imageInput)
	if err != nil {
		return nil, err
	}
	count = t.deepSeekImageCount(count)
	payload := map[string]any{
		"type":  "image_to_image",
		"image": imagePayload,
		"count": count,
	}
	if q := strings.TrimSpace(query); q != "" {
		if runes := []rune(q); len(runes) > 10000 {
			q = string(runes[:10000])
		}
		payload["query"] = q
	}
	return t.doDeepSeekImageSearch(ctx, payload, count)
}

func (t *SendImageTool) doDeepSeekImageSearch(
	ctx context.Context,
	payload map[string]any,
	count int,
) ([]string, error) {
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal DeepSeek image search payload: %w", err)
	}
	endpoint := strings.TrimSpace(t.deepSeekEndpoint)
	if endpoint == "" {
		endpoint = deepSeekImageSearchEndpoint
	}

	searchCtx, cancel := context.WithTimeout(ctx, deepSeekImageSearchTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(searchCtx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("create DeepSeek image search request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+t.deepSeekAPIKey)
	req.Header.Set("User-Agent", userAgent)
	utils.AllowConfiguredProxyFirstHop(req, t.client.Transport)

	resp, err := t.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("DeepSeek image search request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, imageSearchMaxBytes))
	if err != nil {
		return nil, fmt.Errorf("read DeepSeek image search response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf(
			"DeepSeek image search error (status %d): %s",
			resp.StatusCode,
			string(body),
		)
	}

	var searchResp deepSeekImageSearchResponse
	if err := json.Unmarshal(body, &searchResp); err != nil {
		return nil, fmt.Errorf("parse DeepSeek image search response: %w", err)
	}
	urls := collectDeepSeekImageURLs(searchResp)
	if len(urls) == 0 {
		return nil, errors.New("DeepSeek image search returned no image results")
	}
	if len(urls) > count {
		urls = urls[:count]
	}
	return urls, nil
}

func (t *SendImageTool) deepSeekImageCount(count int) int {
	if count <= 0 {
		count = 10
	}
	if t.deepSeekMaxResults > 0 && count > t.deepSeekMaxResults {
		count = t.deepSeekMaxResults
	}
	if count > 50 {
		count = 50
	}
	if count > imageSearchMaxResults {
		count = imageSearchMaxResults
	}
	if count < 1 {
		count = 1
	}
	return count
}

func (t *SendImageTool) deepSeekImagePayload(imageInput string) (map[string]any, error) {
	imageInput = strings.TrimSpace(imageInput)
	if imageInput == "" {
		return nil, errors.New("image is required for reverse image search")
	}

	lower := strings.ToLower(imageInput)
	if strings.HasPrefix(lower, "media://") {
		if t.mediaStore == nil {
			return nil, errors.New("media store is not configured")
		}
		localPath, _, err := t.mediaStore.ResolveWithMeta(imageInput)
		if err != nil {
			return nil, fmt.Errorf("resolve media reference: %w", err)
		}
		encoded, err := t.readDeepSeekImageFile(localPath)
		if err != nil {
			return nil, err
		}
		return map[string]any{"base64": encoded}, nil
	}

	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		if len(imageInput) > 8192 {
			return nil, errors.New("image URL exceeds 8192 characters")
		}
		parsed, err := url.Parse(imageInput)
		if err != nil {
			return nil, fmt.Errorf("invalid image URL: %w", err)
		}
		if parsed.Scheme != "http" && parsed.Scheme != "https" {
			return nil, errors.New("image URL must use http or https")
		}
		if parsed.Host == "" {
			return nil, errors.New("image URL is missing a host")
		}
		if parsed.User != nil {
			return nil, errors.New("image URL must not contain credentials")
		}
		return map[string]any{"url": imageInput}, nil
	}
	if strings.Contains(imageInput, "://") {
		return nil, fmt.Errorf("unsupported image URL scheme in %q", imageInput)
	}

	encoded, err := t.readDeepSeekImageFile(imageInput)
	if err != nil {
		return nil, err
	}
	return map[string]any{"base64": encoded}, nil
}

func (t *SendImageTool) readDeepSeekImageFile(rawPath string) (string, error) {
	resolved, err := fstools.ValidatePathWithAllowPaths(
		rawPath,
		t.workspace,
		t.restrictToWorkspace,
		t.allowReadPaths,
	)
	if err != nil {
		return "", fmt.Errorf("invalid image path: %w", err)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", fmt.Errorf("image file not found: %w", err)
	}
	if info.IsDir() || !info.Mode().IsRegular() {
		return "", errors.New("image path is not a regular file")
	}

	limit := int64(t.maxFileSize)
	if limit <= 0 {
		limit = config.DefaultMaxMediaSize
	}
	if limit > deepSeekMaxImageBytes {
		limit = deepSeekMaxImageBytes
	}
	if info.Size() > limit {
		return "", fmt.Errorf("image file too large: %d bytes (max %d bytes)", info.Size(), limit)
	}

	data, err := os.ReadFile(resolved)
	if err != nil {
		return "", fmt.Errorf("read image file: %w", err)
	}
	mime := detectImageMIME(data)
	if !isDeepSeekInputImageMIME(mime) {
		return "", fmt.Errorf(
			"unsupported image format %q; DeepSeek accepts JPEG, PNG, GIF, and WebP",
			mime,
		)
	}
	dims, err := media.InspectImageBytes(data)
	if err != nil {
		return "", fmt.Errorf("invalid image: %w", err)
	}
	if dims.Width < deepSeekMinImageDimension || dims.Height < deepSeekMinImageDimension {
		return "", fmt.Errorf(
			"image dimensions %dx%d are below DeepSeek minimum %d",
			dims.Width,
			dims.Height,
			deepSeekMinImageDimension,
		)
	}
	if dims.Width > deepSeekMaxImageDimension || dims.Height > deepSeekMaxImageDimension {
		return "", fmt.Errorf(
			"image dimensions %dx%d exceed DeepSeek maximum %d",
			dims.Width,
			dims.Height,
			deepSeekMaxImageDimension,
		)
	}
	if err := media.ValidateImageDimensions(dims, media.MaxImagePixels); err != nil {
		return "", fmt.Errorf("rejected image: %w", err)
	}
	return base64.StdEncoding.EncodeToString(data), nil
}

func collectDeepSeekImageURLs(resp deepSeekImageSearchResponse) []string {
	urls := make([]string, 0, len(resp.Results)*2)
	seen := make(map[string]struct{}, len(resp.Results)*2)
	for _, item := range resp.Results {
		urls = appendImageURL(urls, seen, item.Image.URL)
		urls = appendImageURL(urls, seen, item.Image.ThumbnailURL)
		urls = appendImageURL(urls, seen, item.Image.OriginURL)
		for _, segment := range item.Content {
			if strings.EqualFold(segment.Type, "image") {
				urls = appendImageURL(urls, seen, segment.ImgURL)
			}
		}
	}
	return urls
}

func isDeepSeekInputImageMIME(mimeType string) bool {
	switch normalizeImageMIME(mimeType) {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return true
	default:
		return false
	}
}

func decodeTavilyImageURLs(items []json.RawMessage) []string {
	seen := make(map[string]struct{}, len(items))
	urls := make([]string, 0, len(items))
	for _, item := range items {
		var rawURL string
		if err := json.Unmarshal(item, &rawURL); err != nil {
			var obj struct {
				URL string `json:"url"`
			}
			if err := json.Unmarshal(item, &obj); err != nil {
				continue
			}
			rawURL = obj.URL
		}
		rawURL = strings.TrimSpace(rawURL)
		parsed, err := url.Parse(rawURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			continue
		}
		if _, ok := seen[rawURL]; ok {
			continue
		}
		seen[rawURL] = struct{}{}
		urls = append(urls, rawURL)
	}
	return urls
}

func (t *SendImageTool) parseImageURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("invalid image URL: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, errors.New("image URL must use http or https")
	}
	if parsed.Host == "" {
		return nil, errors.New("image URL is missing a host")
	}
	if !t.allowPrivate {
		if err := utils.ValidateSafeHTTPURL(raw, nil, nil); err != nil {
			return nil, err
		}
	}
	return parsed, nil
}

func (t *SendImageTool) downloadImage(
	ctx context.Context,
	rawURL string,
	dir string,
) (string, string, error) {
	if _, err := t.parseImageURL(rawURL); err != nil {
		return "", "", err
	}

	downloadCtx, cancel := context.WithTimeout(ctx, imageDownloadTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(downloadCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", "", fmt.Errorf("create image request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "image/*,*/*;q=0.8")
	utils.AllowConfiguredProxyFirstHop(req, t.client.Transport)

	resp, err := t.client.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("download image: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("image download returned status %d", resp.StatusCode)
	}

	limit := int64(t.maxFileSize)
	if limit <= 0 {
		limit = config.DefaultMaxMediaSize
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return "", "", fmt.Errorf("read image: %w", err)
	}
	if int64(len(body)) > limit {
		return "", "", fmt.Errorf("image exceeds %d bytes", limit)
	}

	contentType := detectImageMIME(body)
	if contentType == "" {
		return "", "", errors.New("downloaded content is not a supported image")
	}
	dims, err := media.InspectImageBytes(body)
	if err != nil {
		return "", "", fmt.Errorf("invalid image: %w", err)
	}
	if err := media.ValidateImageDimensions(dims, media.MaxImagePixels); err != nil {
		return "", "", fmt.Errorf("rejected image: %w", err)
	}

	path := filepath.Join(dir, media.ImageCachePrefix+uuid.NewString()+imageExtension(contentType))
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", "", fmt.Errorf("create image cache file: %w", err)
	}
	if _, err := file.Write(body); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return "", "", fmt.Errorf("write image cache file: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return "", "", fmt.Errorf("close image cache file: %w", err)
	}
	return path, contentType, nil
}

func normalizeImageSearchQuery(query string, count int) (string, int) {
	query = strings.TrimSpace(query)
	if runes := []rune(query); len(runes) > 200 {
		query = string(runes[:200])
	}
	if count <= 0 {
		count = imageSearchMaxResults
	}
	if count > imageSearchMaxResults {
		count = imageSearchMaxResults
	}
	return query, count
}

func appendURLQuery(endpoint string, params url.Values) string {
	separator := "?"
	if strings.Contains(endpoint, "?") {
		separator = "&"
	}
	return endpoint + separator + params.Encode()
}

func appendImageURL(urls []string, seen map[string]struct{}, raw string) []string {
	raw = strings.TrimSpace(raw)
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return urls
	}
	if _, exists := seen[raw]; exists {
		return urls
	}
	seen[raw] = struct{}{}
	return append(urls, raw)
}

func stickerSearchQuery(query string) string {
	query = strings.TrimSpace(query)
	lower := strings.ToLower(query)
	if strings.Contains(lower, "表情包") ||
		strings.Contains(lower, "sticker") ||
		strings.Contains(lower, "meme") ||
		strings.Contains(lower, "gif") {
		return query
	}
	if containsHan(query) {
		return query + " 表情包"
	}
	return query + " sticker"
}

func containsHan(text string) bool {
	for _, r := range text {
		if r >= '\u4e00' && r <= '\u9fff' {
			return true
		}
	}
	return false
}

func prioritizeStickerURLs(urls []string) []string {
	result := append([]string(nil), urls...)
	sort.SliceStable(result, func(i, j int) bool {
		return stickerURLScore(result[i]) > stickerURLScore(result[j])
	})
	return result
}

func stickerURLScore(raw string) int {
	lower := strings.ToLower(raw)
	switch {
	case strings.Contains(lower, ".gif"):
		return 3
	case strings.Contains(lower, ".webp"):
		return 2
	case strings.Contains(lower, "gif"):
		return 1
	default:
		return 0
	}
}

func detectImageMIME(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	if kind, err := filetype.Match(data); err == nil && kind != filetype.Unknown {
		mimeType := normalizeImageMIME(kind.MIME.Value)
		if isSupportedImageMIME(mimeType) {
			return mimeType
		}
	}
	mimeType := normalizeImageMIME(http.DetectContentType(data))
	if isSupportedImageMIME(mimeType) {
		return mimeType
	}
	return ""
}

func normalizeImageMIME(mimeType string) string {
	mimeType = strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	if mimeType == "image/jpg" {
		return "image/jpeg"
	}
	return mimeType
}

func isSupportedImageMIME(mimeType string) bool {
	switch mimeType {
	case "image/jpeg", "image/png", "image/gif", "image/webp", "image/bmp":
		return true
	default:
		return false
	}
}

func imageExtension(mimeType string) string {
	switch normalizeImageMIME(mimeType) {
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	case "image/bmp":
		return ".bmp"
	default:
		return ".img"
	}
}

func imageDisplayName(filename, mimeType string) string {
	ext := imageExtension(mimeType)
	name := filepath.Base(strings.TrimSpace(filename))
	if name == "" || name == "." || name == string(filepath.Separator) {
		return "image" + ext
	}
	name = reUnsafeImageName.ReplaceAllString(name, "_")
	name = strings.Trim(name, "._-")
	if name == "" {
		return "image" + ext
	}
	name = strings.TrimSuffix(name, filepath.Ext(name)) + ext
	if len(name) > 120 {
		name = strings.TrimSuffix(name[:100], ".") + ext
	}
	return name
}
