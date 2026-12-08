package integrationtools

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

const zhihuZhidaMaxRunes = 12000

var zhihuZhidaModels = map[string]bool{
	"zhida-fast-1p5":     true,
	"zhida-thinking-1p5": true,
	"zhida-agent":        true,
}

// ZhihuSiteSearchTool searches Zhihu's own questions, answers and articles.
type ZhihuSiteSearchTool struct {
	client *zhihuAPIClient
}

func NewZhihuSiteSearchTool(secret, baseURL, proxy string) (*ZhihuSiteSearchTool, error) {
	client, err := newZhihuAPIClient(baseURL, secret, proxy)
	if err != nil {
		return nil, err
	}
	return &ZhihuSiteSearchTool{client: client}, nil
}

func (t *ZhihuSiteSearchTool) Name() string { return "zhihu_site_search" }

func (t *ZhihuSiteSearchTool) Description() string {
	return "Search Zhihu's own questions, answers and articles. Available in private, group and public chats " +
		"because the results are public Zhihu content. Use this when the user wants Zhihu community experience or " +
		"discussion; the existing web_search tool remains the general web/global search. Reuses the Zhihu Access " +
		"Secret from web search."
}

func (t *ZhihuSiteSearchTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"query": map[string]any{
				"type":        "string",
				"description": "Keywords or question to search on Zhihu.",
			},
			"count": map[string]any{
				"type":        "integer",
				"description": "Number of results, 1-10; defaults to 10.",
			},
			"sort_by": map[string]any{
				"type":        "string",
				"description": "Optional Zhihu SortBy expression, e.g. VoteUpCount:desc or CommentCount:none:(10,). Field names are case-sensitive.",
			},
		},
		"required":             []string{"query"},
		"additionalProperties": false,
	}
}

type zhihuSiteSearchItem struct {
	Title        string  `json:"Title"`
	ContentType  string  `json:"ContentType"`
	ContentID    string  `json:"ContentID"`
	ContentText  string  `json:"ContentText"`
	URL          string  `json:"Url"`
	CommentCount int     `json:"CommentCount"`
	VoteUpCount  int     `json:"VoteUpCount"`
	AuthorName   string  `json:"AuthorName"`
	Authority    string  `json:"AuthorityLevel"`
	RankingScore float64 `json:"RankingScore"`
}

func (t *ZhihuSiteSearchTool) Execute(ctx context.Context, args map[string]any) *ToolResult {
	queryText := strings.TrimSpace(stringArg(args, "query"))
	if queryText == "" {
		return ErrorResult("query is required")
	}
	count := 10
	if v, ok := intArg(args, "count"); ok {
		count = v
	}
	if count < 1 || count > 10 {
		count = 10
	}
	params := url.Values{"Query": []string{queryText}, "Count": []string{strconv.Itoa(count)}}
	if sortBy := strings.TrimSpace(stringArg(args, "sort_by")); sortBy != "" {
		if len([]rune(sortBy)) > 200 {
			return ErrorResult("sort_by is too long")
		}
		params.Set("SortBy", sortBy)
	}
	var data struct {
		HasMore     bool                  `json:"HasMore"`
		SearchHash  string                `json:"SearchHashId"`
		Items       []zhihuSiteSearchItem `json:"Items"`
		EmptyReason string                `json:"EmptyReason"`
	}
	if err := t.client.doJSON(ctx, "Zhihu site search", "GET",
		"/api/v1/content/zhihu_search", params, nil, &data); err != nil {
		return ErrorResult(err.Error())
	}
	if len(data.Items) == 0 {
		reason := strings.TrimSpace(data.EmptyReason)
		if reason == "" {
			reason = "No Zhihu results found."
		}
		return SilentResult(reason)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Zhihu results for %q (%d):", queryText, len(data.Items))
	for i, item := range data.Items {
		fmt.Fprintf(&b, "\n%d. %s", i+1, strings.TrimSpace(item.Title))
		if author := strings.TrimSpace(item.AuthorName); author != "" {
			fmt.Fprintf(&b, " — %s", author)
		}
		fmt.Fprintf(&b, " (赞同 %d / 评论 %d)", item.VoteUpCount, item.CommentCount)
		if link := strings.TrimSpace(item.URL); link != "" {
			fmt.Fprintf(&b, "\n   %s", link)
		}
		if snippet := stripEMTags(item.ContentText); snippet != "" {
			fmt.Fprintf(&b, "\n   %s", truncateRunes(snippet, zhihuKnowledgeSnippetRunes))
		}
	}
	return SilentResult(b.String())
}

// ZhihuHotlistTool returns the current Zhihu hot list.
type ZhihuHotlistTool struct {
	client *zhihuAPIClient
}

func NewZhihuHotlistTool(secret, baseURL, proxy string) (*ZhihuHotlistTool, error) {
	client, err := newZhihuAPIClient(baseURL, secret, proxy)
	if err != nil {
		return nil, err
	}
	return &ZhihuHotlistTool{client: client}, nil
}

func (t *ZhihuHotlistTool) Name() string { return "zhihu_hotlist" }

func (t *ZhihuHotlistTool) Description() string {
	return "Fetch the current Zhihu hot list (questions and articles). Available in private, group and public " +
		"chats because the results are public Zhihu content. Use for trend checks and current topics; always " +
		"keep the original links. Reuses the Zhihu Access Secret from web search."
}

func (t *ZhihuHotlistTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"limit": map[string]any{
				"type":        "integer",
				"description": "Number of hot items, 1-30; defaults to 30.",
			},
		},
		"additionalProperties": false,
	}
}

func (t *ZhihuHotlistTool) Execute(ctx context.Context, args map[string]any) *ToolResult {
	limit := 30
	if v, ok := intArg(args, "limit"); ok {
		limit = v
	}
	if limit < 1 || limit > 30 {
		limit = 30
	}
	var data struct {
		Total int64 `json:"Total"`
		Items []struct {
			Title        string `json:"Title"`
			URL          string `json:"Url"`
			ThumbnailURL string `json:"ThumbnailUrl"`
			Summary      string `json:"Summary"`
		} `json:"Items"`
	}
	params := url.Values{"Limit": []string{strconv.Itoa(limit)}}
	if err := t.client.doJSON(ctx, "Zhihu hot list", "GET",
		"/api/v1/content/hot_list", params, nil, &data); err != nil {
		return ErrorResult(err.Error())
	}
	if len(data.Items) == 0 {
		return SilentResult("The Zhihu hot list is empty.")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Zhihu hot list (%d):", len(data.Items))
	for i, item := range data.Items {
		fmt.Fprintf(&b, "\n%d. %s", i+1, strings.TrimSpace(item.Title))
		if link := strings.TrimSpace(item.URL); link != "" {
			fmt.Fprintf(&b, "\n   %s", link)
		}
		if summary := strings.TrimSpace(item.Summary); summary != "" {
			fmt.Fprintf(&b, "\n   %s", truncateRunes(summary, 300))
		}
	}
	return SilentResult(b.String())
}

// ZhihuZhidaTool calls Zhihu's direct-answer chat completion endpoint.
type ZhihuZhidaTool struct {
	client *zhihuAPIClient
}

func NewZhihuZhidaTool(secret, baseURL, proxy string) (*ZhihuZhidaTool, error) {
	client, err := newZhihuAPIClient(baseURL, secret, proxy)
	if err != nil {
		return nil, err
	}
	return &ZhihuZhidaTool{client: client}, nil
}

func (t *ZhihuZhidaTool) Name() string { return "zhihu_zhida" }

func (t *ZhihuZhidaTool) Description() string {
	return "Ask Zhihu Zhida (直答) for a synthesized answer. Available in private, group and public chats; " +
		"the answer is public-style content but consumes the owner's Zhihu quota. Non-streaming; choose " +
		"zhida-fast-1p5, zhida-thinking-1p5 or zhida-agent. Use it for direct questions, explanations and " +
		"summaries that should draw on Zhihu. Reuses the Zhihu Access Secret from web search."
}

func (t *ZhihuZhidaTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"query": map[string]any{
				"type":        "string",
				"description": "Question to ask Zhihu Zhida.",
			},
			"model": map[string]any{
				"type":        "string",
				"enum":        []string{"zhida-fast-1p5", "zhida-thinking-1p5", "zhida-agent"},
				"description": "Model tier; defaults to zhida-fast-1p5.",
			},
			"system": map[string]any{
				"type":        "string",
				"description": "Optional system instruction for the answer.",
			},
		},
		"required":             []string{"query"},
		"additionalProperties": false,
	}
}

type zhihuZhidaResponse struct {
	ID      string `json:"id"`
	Model   string `json:"model"`
	Choices []struct {
		Message struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
		} `json:"message"`
	} `json:"choices"`
}

func (t *ZhihuZhidaTool) Execute(ctx context.Context, args map[string]any) *ToolResult {
	queryText := strings.TrimSpace(stringArg(args, "query"))
	if queryText == "" {
		return ErrorResult("query is required")
	}
	model := strings.TrimSpace(stringArg(args, "model"))
	if model == "" {
		model = "zhida-fast-1p5"
	}
	if !zhihuZhidaModels[model] {
		return ErrorResult("model must be zhida-fast-1p5, zhida-thinking-1p5 or zhida-agent")
	}
	messages := make([]map[string]string, 0, 2)
	if system := strings.TrimSpace(stringArg(args, "system")); system != "" {
		if len([]rune(system)) > 2000 {
			return ErrorResult("system instruction is too long")
		}
		messages = append(messages, map[string]string{"role": "system", "content": system})
	}
	messages = append(messages, map[string]string{"role": "user", "content": queryText})
	body := map[string]any{"model": model, "messages": messages, "stream": false}
	var resp zhihuZhidaResponse
	if err := t.client.doOpenAIJSON(ctx, "Zhihu Zhida", "/v1/chat/completions", body, &resp); err != nil {
		return ErrorResult(err.Error())
	}
	answer := ""
	if len(resp.Choices) > 0 {
		answer = strings.TrimSpace(resp.Choices[0].Message.Content)
	}
	if answer == "" {
		return ErrorResult("Zhihu Zhida returned an empty answer")
	}
	answer = truncateRunes(answer, zhihuZhidaMaxRunes)
	return SilentResult(fmt.Sprintf("Zhihu Zhida (%s):\n%s", firstNonEmpty(resp.Model, model), answer))
}

func stripEMTags(text string) string {
	text = strings.ReplaceAll(text, "<em>", "")
	text = strings.ReplaceAll(text, "</em>", "")
	return strings.TrimSpace(text)
}
