package integrationtools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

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
