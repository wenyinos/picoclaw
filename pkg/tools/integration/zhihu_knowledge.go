package integrationtools

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ZhihuKnowledgeTool exposes the owner's Zhihu knowledge bases. It is
// private-chat only because listed content belongs to the credential owner.
type ZhihuKnowledgeTool struct {
	client         *zhihuAPIClient
	workspace      string
	maxUploadBytes int64
}

func NewZhihuKnowledgeTool(
	workspace, secret, baseURL, proxy string,
	maxUploadBytes int64,
) (*ZhihuKnowledgeTool, error) {
	client, err := newZhihuAPIClient(baseURL, secret, proxy)
	if err != nil {
		return nil, err
	}
	if maxUploadBytes <= 0 || maxUploadBytes > zhihuMaxUploadBytes {
		maxUploadBytes = zhihuMaxUploadBytes
	}
	return &ZhihuKnowledgeTool{
		client: client, workspace: workspace, maxUploadBytes: maxUploadBytes,
	}, nil
}

func (t *ZhihuKnowledgeTool) Name() string { return "zhihu_knowledge" }

func (t *ZhihuKnowledgeTool) Description() string {
	return "Read and search the owner's Zhihu knowledge bases, or upload one explicitly specified local file. " +
		"Private chats only. Actions: list (knowledge bases), items (paged documents), search (RAG snippets), " +
		"upload (workspace-relative file, max 100 MB). Uses the same Zhihu Access Secret as web search. " +
		"Never upload a file unless the user explicitly named it. Do not enumerate every knowledge base automatically."
}

func (t *ZhihuKnowledgeTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"action": map[string]any{
				"type":        "string",
				"enum":        []string{"list", "items", "search", "upload"},
				"description": "Knowledge-base operation.",
			},
			"scope": map[string]any{
				"type":        "string",
				"enum":        []string{"all", "created", "subscribed"},
				"description": "For action=list: which knowledge bases to return; defaults to all.",
			},
			"knowledge_base_id": map[string]any{
				"type":        "string",
				"description": "For action=items/upload: target knowledge base ID.",
			},
			"cursor": map[string]any{
				"type":        "string",
				"description": "For action=items: opaque cursor returned by the previous page.",
			},
			"limit": map[string]any{
				"type":        "integer",
				"description": "Page size for items (1-20) or result count for search (1-10).",
			},
			"query": map[string]any{
				"type":        "string",
				"description": "For action=search: the question to retrieve from the knowledge base.",
			},
			"knowledge_base_ids": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"description": "For action=search: explicit knowledge base IDs. At least one ID or recall_scope is required.",
			},
			"recall_scopes": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string", "enum": []string{"personal", "subscription", "public"}},
				"description": "For action=search: recall scopes. At least one ID or scope is required.",
			},
			"file_path": map[string]any{
				"type":        "string",
				"description": "For action=upload: a workspace-relative file path. Absolute paths and paths outside the workspace are rejected.",
			},
		},
		"required":             []string{"action"},
		"additionalProperties": false,
	}
}

type zhihuKnowledgeBase struct {
	KnowledgeBaseID string `json:"KnowledgeBaseID"`
	Name            string `json:"Name"`
	Description     string `json:"Description"`
	Relation        string `json:"Relation"`
	IsDefault       bool   `json:"IsDefault"`
	Visibility      string `json:"Visibility"`
	ContentCount    int64  `json:"ContentCount"`
	UpdatedAt       int64  `json:"UpdatedAt"`
}

type zhihuKnowledgeItem struct {
	RecallContentID string `json:"RecallContentID"`
	ContentType     string `json:"ContentType"`
	Title           string `json:"Title"`
	Abstract        string `json:"Abstract"`
	OriginURL       string `json:"OriginUrl"`
}

type zhihuKnowledgeSearchItem struct {
	Content         []string `json:"Content"`
	KnowledgeBaseID string   `json:"KnowledgeBaseID"`
	DocName         string   `json:"DocName"`
	RecallContentID string   `json:"RecallContentID"`
	OriginURL       string   `json:"OriginUrl"`
}

func (t *ZhihuKnowledgeTool) Execute(ctx context.Context, args map[string]any) *ToolResult {
	if err := zhihuRequirePrivate(ctx); err != nil {
		return ErrorResult(err.Error())
	}
	action := strings.ToLower(strings.TrimSpace(stringArg(args, "action")))
	switch action {
	case "list":
		return t.list(ctx, strings.ToLower(strings.TrimSpace(stringArg(args, "scope"))))
	case "items":
		return t.items(ctx, args)
	case "search":
		return t.search(ctx, args)
	case "upload":
		return t.upload(ctx, args)
	default:
		return ErrorResult("action must be list, items, search or upload")
	}
}

func (t *ZhihuKnowledgeTool) list(ctx context.Context, scope string) *ToolResult {
	if scope == "" {
		scope = "all"
	}
	switch scope {
	case "all", "created", "subscribed":
	default:
		return ErrorResult("scope must be all, created or subscribed")
	}
	var data struct {
		Items []zhihuKnowledgeBase `json:"Items"`
	}
	query := url.Values{"Scope": []string{scope}}
	if err := t.client.doJSON(ctx, "knowledge bases", "GET", "/api/v1/knowledge/bases", query, nil, &data); err != nil {
		return ErrorResult(err.Error())
	}
	if len(data.Items) == 0 {
		return SilentResult("No Zhihu knowledge bases found.")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Zhihu knowledge bases (%d):", len(data.Items))
	for _, kb := range data.Items {
		flags := []string{kb.Relation, kb.Visibility}
		if kb.IsDefault {
			flags = append(flags, "default")
		}
		fmt.Fprintf(&b, "\n- %s (id=%s, %s, %d items)",
			strings.TrimSpace(kb.Name), kb.KnowledgeBaseID,
			strings.Join(flags, "/"), kb.ContentCount)
		if desc := strings.TrimSpace(kb.Description); desc != "" {
			fmt.Fprintf(&b, "\n  %s", truncateRunes(desc, 200))
		}
	}
	return SilentResult(b.String())
}

func (t *ZhihuKnowledgeTool) items(ctx context.Context, args map[string]any) *ToolResult {
	baseID := strings.TrimSpace(stringArg(args, "knowledge_base_id"))
	if baseID == "" {
		return ErrorResult("knowledge_base_id is required for action=items")
	}
	limit := 20
	if v, ok := intArg(args, "limit"); ok {
		limit = v
	}
	if limit < 1 || limit > 20 {
		return ErrorResult("limit must be between 1 and 20")
	}
	query := url.Values{"Limit": []string{strconv.Itoa(limit)}}
	if cursor := strings.TrimSpace(stringArg(args, "cursor")); cursor != "" {
		query.Set("Cursor", cursor)
	}
	var data struct {
		Items      []zhihuKnowledgeItem `json:"Items"`
		Total      int64                `json:"Total"`
		HasMore    bool                 `json:"HasMore"`
		NextCursor string               `json:"NextCursor"`
	}
	path := "/api/v1/knowledge/bases/" + url.PathEscape(baseID) + "/items"
	if err := t.client.doJSON(ctx, "knowledge items", "GET", path, query, nil, &data); err != nil {
		return ErrorResult(err.Error())
	}
	if len(data.Items) == 0 {
		return SilentResult(fmt.Sprintf("Knowledge base %s has no items.", baseID))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Knowledge base %s items (%d/%d):", baseID, len(data.Items), data.Total)
	for _, item := range data.Items {
		fmt.Fprintf(&b, "\n- %s [%s]", strings.TrimSpace(item.Title), item.ContentType)
		if item.RecallContentID != "" {
			fmt.Fprintf(&b, " id=%s", item.RecallContentID)
		}
		if origin := strings.TrimSpace(item.OriginURL); origin != "" {
			fmt.Fprintf(&b, "\n  %s", origin)
		}
		if abstract := strings.TrimSpace(item.Abstract); abstract != "" {
			fmt.Fprintf(&b, "\n  %s", truncateRunes(abstract, 300))
		}
	}
	if data.HasMore {
		fmt.Fprintf(&b, "\nNext cursor: %s", data.NextCursor)
	}
	return SilentResult(b.String())
}

func (t *ZhihuKnowledgeTool) search(ctx context.Context, args map[string]any) *ToolResult {
	queryText := strings.TrimSpace(stringArg(args, "query"))
	if queryText == "" {
		return ErrorResult("query is required for action=search")
	}
	ids := stringSliceArg(args, "knowledge_base_ids")
	scopes := stringSliceArg(args, "recall_scopes")
	if ids == nil {
		ids = []string{}
	}
	if scopes == nil {
		scopes = []string{}
	}
	if len(ids) == 0 && len(scopes) == 0 {
		return ErrorResult("knowledge_base_ids or recall_scopes is required for action=search")
	}
	if len(ids) > 20 {
		ids = ids[:20]
	}
	for _, scope := range scopes {
		switch scope {
		case "personal", "subscription", "public":
		default:
			return ErrorResult("recall_scopes values must be personal, subscription or public")
		}
	}
	limit := 10
	if v, ok := intArg(args, "limit"); ok {
		limit = v
	}
	if limit < 1 || limit > 10 {
		return ErrorResult("limit must be between 1 and 10")
	}
	body := map[string]any{
		"Query":            queryText,
		"KnowledgeBaseIDs": ids,
		"RecallScopes":     scopes,
		"Limit":            limit,
	}
	var data struct {
		Items []zhihuKnowledgeSearchItem `json:"Items"`
	}
	if err := t.client.doJSON(ctx, "knowledge search", "POST", "/api/v1/knowledge/search", nil, body, &data); err != nil {
		return ErrorResult(err.Error())
	}
	if len(data.Items) == 0 {
		return SilentResult("No matching knowledge-base content found.")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Knowledge-base results for %q (%d):", queryText, len(data.Items))
	for i, item := range data.Items {
		fmt.Fprintf(&b, "\n%d. %s (kb=%s)", i+1, strings.TrimSpace(item.DocName), item.KnowledgeBaseID)
		if origin := strings.TrimSpace(item.OriginURL); origin != "" {
			fmt.Fprintf(&b, "\n   %s", origin)
		}
		for _, snippet := range item.Content {
			if snippet = strings.TrimSpace(snippet); snippet == "" {
				continue
			}
			fmt.Fprintf(&b, "\n   %s", truncateRunes(snippet, zhihuKnowledgeSnippetRunes))
		}
	}
	return SilentResult(b.String())
}

func (t *ZhihuKnowledgeTool) upload(ctx context.Context, args map[string]any) *ToolResult {
	path, err := resolveZhihuWorkspaceFile(t.workspace, stringArg(args, "file_path"), t.maxUploadBytes)
	if err != nil {
		return ErrorResult(err.Error()).WithError(err)
	}
	ext := strings.ToLower(filepath.Ext(path))
	if !zhihuKnowledgeExtensions[ext] {
		return ErrorResult("unsupported file extension; see the Zhihu knowledge-base upload documentation")
	}
	baseID := strings.TrimSpace(stringArg(args, "knowledge_base_id"))
	fields := map[string]string{}
	if baseID != "" {
		fields["KnowledgeBaseID"] = baseID
	}
	var data struct {
		KnowledgeBaseID string `json:"KnowledgeBaseID"`
		RecallContentID string `json:"RecallContentID"`
		FileName        string `json:"FileName"`
		FileSize        int64  `json:"FileSize"`
		Title           string `json:"Title"`
	}
	uploadCtx, cancel := context.WithTimeout(ctx, 150*time.Second)
	defer cancel()
	if err := t.client.doMultipart(uploadCtx, "knowledge upload", "/api/v1/knowledge/files",
		fields, "File", path, &data); err != nil {
		return ErrorResult(err.Error())
	}
	info, _ := os.Stat(path)
	size := data.FileSize
	if size <= 0 && info != nil {
		size = info.Size()
	}
	msg := fmt.Sprintf("Uploaded %s to knowledge base %s (content id=%s, %d bytes).",
		firstNonEmpty(data.FileName, filepath.Base(path)), data.KnowledgeBaseID,
		data.RecallContentID, size)
	if title := strings.TrimSpace(data.Title); title != "" {
		msg += " Title: " + title
	}
	return SilentResult(msg)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func intArg(args map[string]any, key string) (int, bool) {
	switch v := args[key].(type) {
	case float64:
		return int(v), true
	case int:
		return v, true
	case int64:
		return int(v), true
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err == nil {
			return n, true
		}
	}
	return 0, false
}

func stringSliceArg(args map[string]any, key string) []string {
	raw, ok := args[key].([]any)
	if !ok {
		if values, ok := args[key].([]string); ok {
			return append([]string(nil), values...)
		}
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if s, ok := item.(string); ok {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}
