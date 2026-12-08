package integrationtools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/media"
)

func zhihuTestClient(server *httptest.Server) *zhihuAPIClient {
	return &zhihuAPIClient{
		baseURL: server.URL,
		secret:  "test-secret",
		client:  server.Client(),
	}
}

func TestZhihuKnowledgeListAuthAndResult(t *testing.T) {
	var sawAuth, sawTimestamp bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-secret" {
			t.Errorf("Authorization = %q", got)
		} else {
			sawAuth = true
		}
		if r.Header.Get(zhihuTimestampHeader) != "" {
			sawTimestamp = true
		}
		if r.URL.Path != "/api/v1/knowledge/bases" || r.URL.Query().Get("Scope") != "created" {
			t.Errorf("unexpected request %s?%s", r.URL.Path, r.URL.RawQuery)
		}
		fmt.Fprint(w, `{"Code":0,"Message":"success","Data":{"Items":[{"KnowledgeBaseID":"kb1","Name":"产品资料","Relation":"created","Visibility":"private","ContentCount":12,"IsDefault":true}]}}`)
	}))
	defer server.Close()

	tool := &ZhihuKnowledgeTool{client: zhihuTestClient(server), workspace: t.TempDir()}
	res := tool.Execute(context.Background(), map[string]any{"action": "list", "scope": "created"})
	if res.IsError {
		t.Fatalf("list error: %s", res.ForLLM)
	}
	if !sawAuth || !sawTimestamp {
		t.Fatalf("auth headers missing: auth=%v timestamp=%v", sawAuth, sawTimestamp)
	}
	if !strings.Contains(res.ForLLM, "产品资料") || !strings.Contains(res.ForLLM, "kb1") {
		t.Fatalf("list result = %q", res.ForLLM)
	}
}

func TestZhihuKnowledgeSearchBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if body["Query"] != "退款规则" || body["Limit"] != float64(5) {
			t.Errorf("body = %#v", body)
		}
		ids, _ := body["KnowledgeBaseIDs"].([]any)
		if len(ids) != 1 || ids[0] != "kb1" {
			t.Errorf("ids = %#v", body["KnowledgeBaseIDs"])
		}
		fmt.Fprint(w, `{"Code":0,"Message":"success","Data":{"Items":[{"Content":["退款需在七天内提交"],"KnowledgeBaseID":"kb1","DocName":"退款规则","OriginUrl":"https://example.com/refund"}]}}`)
	}))
	defer server.Close()

	tool := &ZhihuKnowledgeTool{client: zhihuTestClient(server), workspace: t.TempDir()}
	res := tool.Execute(context.Background(), map[string]any{
		"action": "search", "query": "退款规则", "knowledge_base_ids": []any{"kb1"}, "limit": float64(5),
	})
	if res.IsError {
		t.Fatalf("search error: %s", res.ForLLM)
	}
	if !strings.Contains(res.ForLLM, "退款需在七天内提交") || !strings.Contains(res.ForLLM, "https://example.com/refund") {
		t.Fatalf("search result = %q", res.ForLLM)
	}
}

func TestZhihuKnowledgeUploadMultipart(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "doc.md")
	if err := os.WriteFile(filePath, []byte("# 标题\n正文"), 0o600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(10 << 20); err != nil {
			t.Fatalf("ParseMultipartForm: %v", err)
		}
		if got := r.FormValue("KnowledgeBaseID"); got != "kb1" {
			t.Errorf("KnowledgeBaseID = %q", got)
		}
		file, header, err := r.FormFile("File")
		if err != nil {
			t.Fatalf("FormFile: %v", err)
		}
		defer file.Close()
		if header.Filename != "doc.md" {
			t.Errorf("filename = %q", header.Filename)
		}
		data, _ := io.ReadAll(file)
		if !strings.Contains(string(data), "标题") {
			t.Errorf("file content = %q", string(data))
		}
		fmt.Fprint(w, `{"Code":0,"Message":"success","Data":{"KnowledgeBaseID":"kb1","RecallContentID":"c1","FileName":"doc.md","FileSize":10}}`)
	}))
	defer server.Close()

	tool := &ZhihuKnowledgeTool{client: zhihuTestClient(server), workspace: dir, maxUploadBytes: zhihuMaxUploadBytes}
	res := tool.Execute(context.Background(), map[string]any{
		"action": "upload", "file_path": "doc.md", "knowledge_base_id": "kb1",
	})
	if res.IsError {
		t.Fatalf("upload error: %s", res.ForLLM)
	}
	if !strings.Contains(res.ForLLM, "kb1") || !strings.Contains(res.ForLLM, "c1") {
		t.Fatalf("upload result = %q", res.ForLLM)
	}
}

func TestZhihuToolsPrivateGateAndPathEscape(t *testing.T) {
	tool := &ZhihuToolsTool{}
	ctx := toolsharedWithChatKind(context.Background(), "group")
	if res := tool.Execute(ctx, map[string]any{"action": "pdf_parse", "file_path": "a.pdf"}); !res.IsError {
		t.Fatal("group chat must be rejected")
	}

	workspace := t.TempDir()
	if _, err := resolveZhihuWorkspaceFile(workspace, "../outside.pdf", 1024); err == nil {
		t.Fatal("path escape must be rejected")
	}
	if _, err := resolveZhihuWorkspaceFile(workspace, "/etc/passwd", 1024); err == nil {
		t.Fatal("absolute path must be rejected")
	}
	inside := filepath.Join(workspace, "ok.pdf")
	if err := os.WriteFile(inside, []byte("%PDF-1.4"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := resolveZhihuWorkspaceFile(workspace, "ok.pdf", 1024); err != nil || got != inside {
		t.Fatalf("inside path = %q, %v", got, err)
	}
}

func TestZhihuPDFParseFlow(t *testing.T) {
	var server *httptest.Server
	polls := 0
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/resources/v1/files":
			if err := r.ParseMultipartForm(10 << 20); err != nil {
				t.Fatalf("upload parse: %v", err)
			}
			if _, _, err := r.FormFile("file"); err != nil {
				t.Errorf("missing file field: %v", err)
			}
			fmt.Fprint(w, `{"Code":0,"Message":"success","Data":{"file_id":"file_1"}}`)
		case r.URL.Path == zhihuPDFTaskPath && r.Method == http.MethodPost:
			if r.Header.Get(zhihuIdempotencyKey) == "" {
				t.Error("missing Idempotency-Key")
			}
			fmt.Fprint(w, `{"Code":0,"Message":"success","Data":{"task_id":"pdf_1","task_status":"pending"}}`)
		case r.URL.Path == zhihuPDFTaskPath+"/pdf_1":
			polls++
			if polls == 1 {
				fmt.Fprint(w, `{"Code":0,"Message":"success","Data":{"task_id":"pdf_1","task_status":"running","progress":0.5}}`)
				return
			}
			url := "http://" + r.Host + "/result/pdf"
			fmt.Fprintf(w, `{"Code":0,"Message":"success","Data":{"task_id":"pdf_1","task_status":"succeeded","progress":1,"result":{"url":%q,"summary":"退款规则"}}}`, url)
		case r.URL.Path == "/result/pdf":
			fmt.Fprint(w, `{"schema_version":"v1","pages":[{"page":0,"blocks":[{"type":"title","content":"退款规则"},{"type":"text","content":"退款申请需要在购买后七天内提交。"},{"type":"figure","content":""}]}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, "doc.pdf"), []byte("%PDF-1.4\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tool := &ZhihuToolsTool{
		client: zhihuTestClient(server), workspace: workspace,
		maxDownloadBytes: 1 << 20, maxPDFTextRunes: 1000,
		pollInterval: 5 * time.Millisecond, pdfPollWait: 2 * time.Second,
	}
	res := tool.Execute(context.Background(), map[string]any{"action": "pdf_parse", "file_path": "doc.pdf"})
	if res.IsError {
		t.Fatalf("pdf error: %s", res.ForLLM)
	}
	if !strings.Contains(res.ForLLM, "退款申请需要在购买后七天内提交") || !strings.Contains(res.ForLLM, "退款规则") {
		t.Fatalf("pdf result = %q", res.ForLLM)
	}
	if len(res.ArtifactTags) != 1 || !strings.HasPrefix(res.ArtifactTags[0], "[file:") {
		t.Fatalf("artifact tags = %#v", res.ArtifactTags)
	}
}

func TestZhihuPDFTaskPendingReturnsID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/resources/v1/files":
			fmt.Fprint(w, `{"Code":0,"Message":"success","Data":{"file_id":"file_1"}}`)
		case zhihuPDFTaskPath:
			fmt.Fprint(w, `{"Code":0,"Message":"success","Data":{"task_id":"pdf_wait","task_status":"pending"}}`)
		case zhihuPDFTaskPath + "/pdf_wait":
			fmt.Fprint(w, `{"Code":0,"Message":"success","Data":{"task_id":"pdf_wait","task_status":"running","progress":0.2}}`)
		}
	}))
	defer server.Close()
	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, "doc.pdf"), []byte("%PDF-1.4\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tool := &ZhihuToolsTool{
		client: zhihuTestClient(server), workspace: workspace,
		maxDownloadBytes: 1 << 20, maxPDFTextRunes: 1000,
		pollInterval: 5 * time.Millisecond, pdfPollWait: 30 * time.Millisecond,
	}
	res := tool.Execute(context.Background(), map[string]any{"action": "pdf_parse", "file_path": "doc.pdf"})
	if res.IsError {
		t.Fatalf("pending returned error: %s", res.ForLLM)
	}
	if !strings.Contains(res.ForLLM, "pdf_wait") || !strings.Contains(res.ForLLM, "running") {
		t.Fatalf("pending result = %q", res.ForLLM)
	}
}

func TestZhihuPPTGenerateDownloadsAndAttaches(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == zhihuPPTTaskPath && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["num_pages"] != float64(12) {
				t.Errorf("num_pages = %#v", body["num_pages"])
			}
			fmt.Fprint(w, `{"Code":0,"Message":"success","Data":{"task_id":"ppt_1","task_status":"pending"}}`)
		case r.URL.Path == zhihuPPTTaskPath+"/ppt_1":
			url := "http://" + r.Host + "/result/ppt"
			fmt.Fprintf(w, `{"Code":0,"Message":"success","Data":{"task_id":"ppt_1","task_status":"succeeded","progress":1,"result":{"url":%q}}}`, url)
		case r.URL.Path == "/result/ppt":
			_, _ = w.Write([]byte("PK\x03\x04test-pptx"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	workspace := t.TempDir()
	store := media.NewFileMediaStore()
	tool := &ZhihuToolsTool{
		client: zhihuTestClient(server), workspace: workspace, mediaStore: store,
		maxDownloadBytes: 1 << 20,
		pollInterval:     5 * time.Millisecond, pptPollWait: 2 * time.Second,
	}
	res := tool.Execute(context.Background(), map[string]any{
		"action":       "ppt_generate",
		"resource_url": "https://www.zhihu.com/question/1/answer/2",
		"num_pages":    float64(12),
	})
	if res.IsError {
		t.Fatalf("ppt error: %s", res.ForLLM)
	}
	if len(res.Media) != 1 {
		t.Fatalf("media refs = %#v", res.Media)
	}
	path, err := store.Resolve(res.Media[0])
	if err != nil {
		t.Fatalf("resolve media: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.HasPrefix(string(data), "PK") {
		t.Fatalf("ppt file = %q, %v", string(data), err)
	}
}

func TestZhihuAPIErrorCode(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"Code":30002,"Message":"quota exhausted","Data":null}`)
	}))
	defer server.Close()
	tool := &ZhihuKnowledgeTool{client: zhihuTestClient(server), workspace: t.TempDir()}
	res := tool.Execute(context.Background(), map[string]any{"action": "list"})
	if !res.IsError || !strings.Contains(res.ForLLM, "30002") || !strings.Contains(res.ForLLM, "quota exhausted") {
		t.Fatalf("error result = %+v", res)
	}
}

func TestZhihuResourceURLValidation(t *testing.T) {
	valid := []string{
		"https://www.zhihu.com/answer/123",
		"https://www.zhihu.com/question/123/answer/456",
		"https://zhuanlan.zhihu.com/p/789",
		"https://www.zhihu.com/answer/123?utm_source=share",
	}
	for _, raw := range valid {
		if !validZhihuResourceURL(raw) {
			t.Fatalf("valid URL rejected: %s", raw)
		}
	}
	invalid := []string{
		"http://www.zhihu.com/answer/123",
		"https://evil.example/answer/123",
		"https://www.zhihu.com/question/123",
	}
	for _, raw := range invalid {
		if validZhihuResourceURL(raw) {
			t.Fatalf("invalid URL accepted: %s", raw)
		}
	}
}

func toolsharedWithChatKind(ctx context.Context, kind string) context.Context {
	return WithToolChatKind(ctx, kind)
}
