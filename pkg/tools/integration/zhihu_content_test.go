package integrationtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestZhihuSiteSearchParametersAndResult(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/content/zhihu_search" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.URL.Query().Get("Query") != "RAG" || r.URL.Query().Get("Count") != "5" ||
			r.URL.Query().Get("SortBy") != "VoteUpCount:desc" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
		fmt.Fprint(w, `{"Code":0,"Message":"success","Data":{"HasMore":false,"SearchHashId":"h1","Items":[{"Title":"RAG 评测","ContentType":"Article","ContentID":"1","ContentText":"<em>RAG</em> 摘要","Url":"https://zhuanlan.zhihu.com/p/1","CommentCount":3,"VoteUpCount":20,"AuthorName":"张三"}]}}`)
	}))
	defer server.Close()

	tool := &ZhihuSiteSearchTool{client: zhihuTestClient(server)}
	res := tool.Execute(context.Background(), map[string]any{
		"query": "RAG", "count": float64(5), "sort_by": "VoteUpCount:desc",
	})
	if res.IsError {
		t.Fatalf("search error: %s", res.ForLLM)
	}
	if !strings.Contains(res.ForLLM, "RAG 评测") || !strings.Contains(res.ForLLM, "https://zhuanlan.zhihu.com/p/1") ||
		strings.Contains(res.ForLLM, "<em>") {
		t.Fatalf("search result = %q", res.ForLLM)
	}
}

func TestZhihuHotlistLimitAndResult(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/content/hot_list" || r.URL.Query().Get("Limit") != "5" {
			t.Errorf("request = %s?%s", r.URL.Path, r.URL.RawQuery)
		}
		fmt.Fprint(w, `{"Code":0,"Message":"success","Data":{"Total":1,"Items":[{"Title":"热点问题","Url":"https://www.zhihu.com/question/1","ThumbnailUrl":"","Summary":"摘要"}]}}`)
	}))
	defer server.Close()

	tool := &ZhihuHotlistTool{client: zhihuTestClient(server)}
	res := tool.Execute(context.Background(), map[string]any{"limit": float64(5)})
	if res.IsError {
		t.Fatalf("hotlist error: %s", res.ForLLM)
	}
	if !strings.Contains(res.ForLLM, "热点问题") || !strings.Contains(res.ForLLM, "https://www.zhihu.com/question/1") {
		t.Fatalf("hotlist result = %q", res.ForLLM)
	}
}

func TestZhihuZhidaRequestAndAnswer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %q", r.URL.Path)
		}
		var body struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
			Stream bool `json:"stream"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if body.Model != "zhida-thinking-1p5" || body.Stream {
			t.Errorf("body = %+v", body)
		}
		if len(body.Messages) != 2 || body.Messages[0].Role != "system" || body.Messages[1].Content != "什么是 RAG？" {
			t.Errorf("messages = %+v", body.Messages)
		}
		fmt.Fprint(w, `{"id":"chatcmpl-1","object":"chat.completion","model":"zhida-thinking-1p5","choices":[{"index":0,"message":{"role":"assistant","reasoning_content":"think","content":"RAG 是检索增强生成。"},"finish_reason":"stop"}]}`)
	}))
	defer server.Close()

	tool := &ZhihuZhidaTool{client: zhihuTestClient(server)}
	res := tool.Execute(context.Background(), map[string]any{
		"query": "什么是 RAG？", "model": "zhida-thinking-1p5", "system": "简洁回答",
	})
	if res.IsError {
		t.Fatalf("zhida error: %s", res.ForLLM)
	}
	if !strings.Contains(res.ForLLM, "RAG 是检索增强生成") || !strings.Contains(res.ForLLM, "zhida-thinking-1p5") {
		t.Fatalf("zhida result = %q", res.ForLLM)
	}
}

func TestZhihuZhidaError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"error":{"message":"model not allowed","type":"invalid_request_error","param":"model","code":"model_not_found"}}`)
	}))
	defer server.Close()
	tool := &ZhihuZhidaTool{client: zhihuTestClient(server)}
	res := tool.Execute(context.Background(), map[string]any{"query": "q", "model": "zhida-fast-1p5"})
	if !res.IsError || !strings.Contains(res.ForLLM, "model not allowed") {
		t.Fatalf("error result = %+v", res)
	}
}

func TestZhihuContentToolsAllowGroupChats(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/content/zhihu_search":
			fmt.Fprint(w, `{"Code":0,"Message":"success","Data":{"Items":[]}}`)
		case "/api/v1/content/hot_list":
			fmt.Fprint(w, `{"Code":0,"Message":"success","Data":{"Items":[]}}`)
		case "/v1/chat/completions":
			fmt.Fprint(w, `{"model":"zhida-fast-1p5","choices":[{"message":{"role":"assistant","content":"公开回答"}}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	ctx := WithToolChatKind(context.Background(), "group")
	client := zhihuTestClient(server)
	for name, tool := range map[string]Tool{
		"search":  &ZhihuSiteSearchTool{client: client},
		"hotlist": &ZhihuHotlistTool{client: client},
		"zhida":   &ZhihuZhidaTool{client: client},
	} {
		args := map[string]any{"query": "q"}
		if name == "hotlist" {
			args = map[string]any{"limit": float64(5)}
		}
		if res := tool.Execute(ctx, args); res.IsError {
			t.Fatalf("%s rejected a group chat: %s", name, res.ForLLM)
		}
	}
}

func TestStripEMTags(t *testing.T) {
	if got := stripEMTags("a <em>高亮</em> b"); got != "a 高亮 b" {
		t.Fatalf("stripEMTags = %q", got)
	}
}
