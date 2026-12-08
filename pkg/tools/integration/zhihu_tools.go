package integrationtools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/media"
)

const (
	zhihuPDFTaskPath = "/api/v1/pdf-parse/tasks"
	zhihuPPTTaskPath = "/api/v1/ppt-generation/tasks"
	zhihuPPTXType    = "application/vnd.openxmlformats-officedocument.presentationml.presentation"
)

var (
	zhihuAnswerURLPattern = regexp.MustCompile(`^/answer/[0-9]+$`)
	zhihuNestedAnswerURL  = regexp.MustCompile(`^/question/[0-9]+/answer/[0-9]+$`)
	zhihuArticleURL       = regexp.MustCompile(`^/p/[0-9]+$`)
)

// ZhihuToolsTool exposes the Zhihu PDF parsing and PPT generation tasks. Both
// are async on the platform side and share a small daily quota.
type ZhihuToolsTool struct {
	client           *zhihuAPIClient
	workspace        string
	mediaStore       media.MediaStore
	maxDownloadBytes int64
	maxPDFTextRunes  int
	pollInterval     time.Duration
	pdfPollWait      time.Duration
	pptPollWait      time.Duration
	channelGate      func(channel string) error
}

func NewZhihuToolsTool(
	workspace, secret, baseURL, proxy string,
	maxDownloadBytes int64,
) (*ZhihuToolsTool, error) {
	client, err := newZhihuAPIClient(baseURL, secret, proxy)
	if err != nil {
		return nil, err
	}
	if maxDownloadBytes <= 0 {
		maxDownloadBytes = zhihuMaxUploadBytes
	}
	return &ZhihuToolsTool{
		client:           client,
		workspace:        workspace,
		maxDownloadBytes: maxDownloadBytes,
		maxPDFTextRunes:  zhihuMaxPDFTextRunes,
		pollInterval:     zhihuTaskPollInterval,
		pdfPollWait:      zhihuPDFPollWait,
		pptPollWait:      zhihuPPTPollWait,
	}, nil
}

func (t *ZhihuToolsTool) Name() string { return "zhihu_tools" }

func (t *ZhihuToolsTool) Description() string {
	return "Run Zhihu small tools asynchronously: pdf_parse parses a workspace PDF into text, " +
		"ppt_generate creates a PPTX from a Zhihu answer/article URL. Use task_status with the returned " +
		"task id to resume a pending task. Private chats only. Uploads and tasks consume the shared Zhihu " +
		"small-tools daily quota; never retry a task creation automatically. Uses the same Zhihu Access " +
		"Secret as web search."
}

func (t *ZhihuToolsTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"action": map[string]any{
				"type":        "string",
				"enum":        []string{"pdf_parse", "ppt_generate", "task_status"},
				"description": "Small-tool operation.",
			},
			"file_path": map[string]any{
				"type":        "string",
				"description": "For action=pdf_parse: workspace-relative PDF path. Absolute paths and paths outside the workspace are rejected.",
			},
			"resource_url": map[string]any{
				"type":        "string",
				"description": "For action=ppt_generate: a Zhihu answer or article URL.",
			},
			"num_pages": map[string]any{
				"type":        "integer",
				"description": "For action=ppt_generate: expected pages, 6-21.",
			},
			"task_kind": map[string]any{
				"type":        "string",
				"enum":        []string{"pdf", "ppt"},
				"description": "For action=task_status: which task kind the id belongs to.",
			},
			"task_id": map[string]any{
				"type":        "string",
				"description": "For action=task_status: task id returned by pdf_parse or ppt_generate.",
			},
		},
		"required":             []string{"action"},
		"additionalProperties": false,
	}
}

func (t *ZhihuToolsTool) SetMediaStore(store media.MediaStore) {
	t.mediaStore = store
}

// SetChannelGate installs the trusted runtime file-delivery check. It is
// evaluated for every PPT download so a text-only channel cannot receive a
// media ref it cannot deliver.
func (t *ZhihuToolsTool) SetChannelGate(gate func(channel string) error) {
	t.channelGate = gate
}

type zhihuTask struct {
	TaskID     string  `json:"task_id"`
	TaskStatus string  `json:"task_status"`
	Progress   float64 `json:"progress"`
	Result     *struct {
		URL         string `json:"url"`
		Summary     string `json:"summary"`
		ExpiresAtMS int64  `json:"expires_at_ms"`
	} `json:"result"`
	Error *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (t *ZhihuToolsTool) Execute(ctx context.Context, args map[string]any) *ToolResult {
	if err := zhihuRequirePrivate(ctx); err != nil {
		return ErrorResult(err.Error())
	}
	action := strings.ToLower(strings.TrimSpace(stringArg(args, "action")))
	switch action {
	case "pdf_parse":
		return t.pdfParse(ctx, args)
	case "ppt_generate":
		return t.pptGenerate(ctx, args)
	case "task_status":
		return t.taskStatus(ctx, args)
	default:
		return ErrorResult("action must be pdf_parse, ppt_generate or task_status")
	}
}

func (t *ZhihuToolsTool) pdfParse(ctx context.Context, args map[string]any) *ToolResult {
	path, err := resolveZhihuWorkspaceFile(t.workspace, stringArg(args, "file_path"), zhihuMaxUploadBytes)
	if err != nil {
		return ErrorResult(err.Error()).WithError(err)
	}
	if !strings.EqualFold(filepath.Ext(path), ".pdf") {
		return ErrorResult("pdf_parse only accepts a .pdf file")
	}
	if err := validatePDFMagic(path); err != nil {
		return ErrorResult(err.Error()).WithError(err)
	}
	var uploaded struct {
		FileID string `json:"file_id"`
	}
	uploadCtx, cancel := context.WithTimeout(ctx, 150*time.Second)
	defer cancel()
	if err := t.client.doMultipart(uploadCtx, "PDF file upload", "/resources/v1/files",
		nil, "file", path, &uploaded); err != nil {
		return ErrorResult(err.Error())
	}
	if strings.TrimSpace(uploaded.FileID) == "" {
		return ErrorResult("Zhihu PDF upload returned no file_id")
	}
	body := map[string]string{"file_id": uploaded.FileID}
	var created zhihuTask
	headers := map[string]string{
		zhihuIdempotencyKey: zhihuIdempotency("pdf", body),
	}
	if err := t.client.doJSONWithHeaders(ctx, "PDF task create", http.MethodPost,
		zhihuPDFTaskPath, nil, body, headers, &created); err != nil {
		return ErrorResult(err.Error())
	}
	task, err := t.pollTask(ctx, "pdf", created.TaskID, t.pdfPollWait)
	if err != nil {
		return ErrorResult(err.Error())
	}
	return t.finishPDFTask(ctx, task)
}

func (t *ZhihuToolsTool) pptGenerate(ctx context.Context, args map[string]any) *ToolResult {
	resourceURL := strings.TrimSpace(stringArg(args, "resource_url"))
	if !validZhihuResourceURL(resourceURL) {
		return ErrorResult("resource_url must be a Zhihu answer or article URL")
	}
	pages, ok := intArg(args, "num_pages")
	if !ok || pages < 6 || pages > 21 {
		return ErrorResult("num_pages must be between 6 and 21")
	}
	if channel := strings.TrimSpace(ToolChannel(ctx)); channel != "" && t.channelGate != nil {
		if err := t.channelGate(channel); err != nil {
			return ErrorResult(err.Error()).WithError(err)
		}
	}
	body := map[string]any{"resource_url": resourceURL, "num_pages": pages}
	var created zhihuTask
	headers := map[string]string{
		zhihuIdempotencyKey: zhihuIdempotency("ppt", body),
	}
	if err := t.client.doJSONWithHeaders(ctx, "PPT task create", http.MethodPost,
		zhihuPPTTaskPath, nil, body, headers, &created); err != nil {
		return ErrorResult(err.Error())
	}
	task, err := t.pollTask(ctx, "ppt", created.TaskID, t.pptPollWait)
	if err != nil {
		return ErrorResult(err.Error())
	}
	return t.finishPPTTask(ctx, task)
}

func (t *ZhihuToolsTool) taskStatus(ctx context.Context, args map[string]any) *ToolResult {
	kind := strings.ToLower(strings.TrimSpace(stringArg(args, "task_kind")))
	taskID := strings.TrimSpace(stringArg(args, "task_id"))
	if taskID == "" {
		return ErrorResult("task_id is required for action=task_status")
	}
	if kind != "pdf" && kind != "ppt" {
		return ErrorResult("task_kind must be pdf or ppt")
	}
	task, err := t.getTask(ctx, kind, taskID)
	if err != nil {
		return ErrorResult(err.Error())
	}
	if kind == "pdf" {
		return t.finishPDFTask(ctx, task)
	}
	return t.finishPPTTask(ctx, task)
}

func (t *ZhihuToolsTool) getTask(ctx context.Context, kind, taskID string) (*zhihuTask, error) {
	path := zhihuPDFTaskPath
	if kind == "ppt" {
		path = zhihuPPTTaskPath
	}
	var task zhihuTask
	if err := t.client.doJSON(ctx, "task query", http.MethodGet,
		path+"/"+url.PathEscape(taskID), nil, nil, &task); err != nil {
		return nil, err
	}
	return &task, nil
}

func (t *ZhihuToolsTool) pollTask(
	ctx context.Context,
	kind, taskID string,
	maxWait time.Duration,
) (*zhihuTask, error) {
	if strings.TrimSpace(taskID) == "" {
		return nil, fmt.Errorf("Zhihu %s task returned no task_id", kind)
	}
	deadline := time.Now().Add(maxWait)
	for {
		task, err := t.getTask(ctx, kind, taskID)
		if err != nil {
			return nil, err
		}
		switch strings.ToLower(task.TaskStatus) {
		case "succeeded", "failed":
			return task, nil
		}
		if time.Now().After(deadline) {
			return task, nil
		}
		interval := t.pollInterval
		if interval <= 0 {
			interval = zhihuTaskPollInterval
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(interval):
		}
	}
}

func (t *ZhihuToolsTool) finishPDFTask(ctx context.Context, task *zhihuTask) *ToolResult {
	if task == nil {
		return ErrorResult("Zhihu PDF task not found")
	}
	if strings.EqualFold(task.TaskStatus, "failed") {
		return ErrorResult(zhihuTaskFailure("PDF", task))
	}
	if !strings.EqualFold(task.TaskStatus, "succeeded") || task.Result == nil || task.Result.URL == "" {
		return SilentResult(fmt.Sprintf(
			"PDF task %s is still %s (progress %.0f%%). Call zhihu_tools action=task_status with task_kind=pdf and task_id=%s to resume.",
			task.TaskID, task.TaskStatus, task.Progress*100, task.TaskID))
	}
	dir := media.WorkspaceMediaDir(t.workspace)
	rawPath, err := t.client.download(ctx, task.Result.URL, dir, "zhihu-pdf-raw", zhihuMaxPDFBytes)
	if err != nil {
		return ErrorResult(err.Error())
	}
	defer os.Remove(rawPath)
	text, err := extractPDFText(rawPath, zhihuFullPDFTextRunes)
	if err != nil {
		return ErrorResult(err.Error())
	}
	if strings.TrimSpace(text) == "" {
		if summary := strings.TrimSpace(task.Result.Summary); summary != "" {
			text = summary
		} else {
			return ErrorResult("Zhihu PDF parse succeeded but returned no text")
		}
	}
	fullPath := filepath.Join(dir, fmt.Sprintf("zhihu-pdf-%s-%d.txt", sanitizeFileStem(task.TaskID), time.Now().UnixNano()))
	if err := os.WriteFile(fullPath, []byte(text), 0o600); err != nil {
		return ErrorResult(fmt.Sprintf("PDF parsed but saving text failed: %v", err))
	}
	llmText := truncateRunes(text, t.maxPDFTextRunes)
	msg := fmt.Sprintf("PDF parsed (task %s).", task.TaskID)
	if summary := strings.TrimSpace(task.Result.Summary); summary != "" {
		msg += " Summary: " + truncateRunes(summary, 800)
	}
	msg += "\n\n" + llmText
	return &ToolResult{
		ForLLM:       msg,
		ArtifactTags: []string{"[file:" + fullPath + "]"},
	}
}

func (t *ZhihuToolsTool) finishPPTTask(ctx context.Context, task *zhihuTask) *ToolResult {
	if task == nil {
		return ErrorResult("Zhihu PPT task not found")
	}
	if strings.EqualFold(task.TaskStatus, "failed") {
		return ErrorResult(zhihuTaskFailure("PPT", task))
	}
	if !strings.EqualFold(task.TaskStatus, "succeeded") || task.Result == nil || task.Result.URL == "" {
		return SilentResult(fmt.Sprintf(
			"PPT task %s is still %s (progress %.0f%%). Call zhihu_tools action=task_status with task_kind=ppt and task_id=%s to resume.",
			task.TaskID, task.TaskStatus, task.Progress*100, task.TaskID))
	}
	if channel := strings.TrimSpace(ToolChannel(ctx)); channel != "" && t.channelGate != nil {
		if err := t.channelGate(channel); err != nil {
			return ErrorResult(err.Error()).WithError(err)
		}
	}
	dir := media.WorkspaceMediaDir(t.workspace)
	path, err := t.client.download(ctx, task.Result.URL, dir, "zhihu-ppt", t.maxDownloadBytes)
	if err != nil {
		return ErrorResult(err.Error())
	}
	if err := validatePPTXMagic(path); err != nil {
		_ = os.Remove(path)
		return ErrorResult(err.Error())
	}
	filename := sanitizeFileStem(task.TaskID) + ".pptx"
	result := &ToolResult{
		ForLLM:       fmt.Sprintf("PPT generated and saved as %s (task %s).", path, task.TaskID),
		ArtifactTags: []string{"[file:" + path + "]"},
	}
	if t.mediaStore != nil {
		scope := "tool:zhihu_tools"
		if channel := strings.TrimSpace(ToolChannel(ctx)); channel != "" {
			scope = fmt.Sprintf("tool:zhihu_tools:%s:%s", channel, strings.TrimSpace(ToolChatID(ctx)))
		}
		if ref, err := t.mediaStore.Store(path, media.MediaMeta{
			Filename:      filename,
			ContentType:   zhihuPPTXType,
			Source:        "tool:zhihu_tools",
			CleanupPolicy: media.CleanupPolicyDeleteOnCleanup,
		}, scope); err == nil {
			result.Media = []string{ref}
			result.ForLLM = fmt.Sprintf("PPTX generated and attached (task %s). Local path: %s", task.TaskID, path)
		}
	}
	return result
}

func zhihuTaskFailure(kind string, task *zhihuTask) string {
	if task == nil {
		return kind + " task failed"
	}
	if task.Error != nil {
		return fmt.Sprintf("%s task %s failed: %s (%s)", kind, task.TaskID,
			strings.TrimSpace(task.Error.Message), strings.TrimSpace(task.Error.Code))
	}
	return fmt.Sprintf("%s task %s failed", kind, task.TaskID)
}

func validatePDFMagic(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open PDF: %w", err)
	}
	defer file.Close()
	head := make([]byte, 5)
	if _, err := io.ReadFull(file, head); err != nil {
		return fmt.Errorf("read PDF header: %w", err)
	}
	if string(head) != "%PDF-" {
		return fmt.Errorf("file is not a valid PDF")
	}
	return nil
}

func validatePPTXMagic(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open PPTX: %w", err)
	}
	defer file.Close()
	head := make([]byte, 4)
	if _, err := io.ReadFull(file, head); err != nil {
		return fmt.Errorf("read PPTX header: %w", err)
	}
	if string(head[:2]) != "PK" {
		return fmt.Errorf("downloaded file is not a valid PPTX")
	}
	return nil
}

func extractPDFText(rawPath string, maxRunes int) (string, error) {
	file, err := os.Open(rawPath)
	if err != nil {
		return "", fmt.Errorf("open PDF result: %w", err)
	}
	defer file.Close()
	decoder := json.NewDecoder(io.LimitReader(file, zhihuMaxPDFBytes))
	var doc struct {
		SchemaVersion string `json:"schema_version"`
		Pages         []struct {
			Page   int `json:"page"`
			Blocks []struct {
				Type    string `json:"type"`
				Content string `json:"content"`
			} `json:"blocks"`
		} `json:"pages"`
	}
	if err := decoder.Decode(&doc); err != nil {
		return "", fmt.Errorf("decode PDF result: %w", err)
	}
	var b strings.Builder
	for _, page := range doc.Pages {
		pageText := make([]string, 0, len(page.Blocks))
		for _, block := range page.Blocks {
			if content := strings.TrimSpace(block.Content); content != "" {
				pageText = append(pageText, content)
			}
		}
		if len(pageText) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n\n[page %d]\n%s", page.Page+1, strings.Join(pageText, "\n"))
		if maxRunes > 0 && len([]rune(b.String())) >= maxRunes {
			break
		}
	}
	return strings.TrimSpace(b.String()), nil
}

func validZhihuResourceURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "www.zhihu.com":
		return zhihuAnswerURLPattern.MatchString(u.Path) || zhihuNestedAnswerURL.MatchString(u.Path)
	case "zhuanlan.zhihu.com":
		return zhihuArticleURL.MatchString(u.Path)
	}
	return false
}

func sanitizeFileStem(value string) string {
	value = strings.TrimSpace(value)
	var b strings.Builder
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "task"
	}
	return b.String()
}
