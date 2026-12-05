package config

import "testing"

func TestDefaultDeepSeekSearchConfig(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Tools.Web.DeepSeekSearch.Enabled {
		t.Fatal("DeepSeek Search must be disabled by default")
	}
	if got := cfg.Tools.Web.DeepSeekSearch.BaseURL; got != "https://api.deepseek.com/v1/tools/search" {
		t.Fatalf("BaseURL = %q", got)
	}
	if got := cfg.Tools.Web.DeepSeekSearch.MaxResults; got != 10 {
		t.Fatalf("MaxResults = %d", got)
	}
}

func TestDefaultZhihuSearchConfig(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Tools.Web.ZhihuSearch.Enabled {
		t.Fatal("Zhihu Search must be disabled by default")
	}
	if got := cfg.Tools.Web.ZhihuSearch.BaseURL; got != "https://developer.zhihu.com/api/v1/content/global_search" {
		t.Fatalf("BaseURL = %q", got)
	}
	if got := cfg.Tools.Web.ZhihuSearch.MaxResults; got != 10 {
		t.Fatalf("MaxResults = %d", got)
	}
	if got := cfg.Tools.Web.ZhihuSearch.AccessSecret.String(); got != "" {
		t.Fatalf("AccessSecret = %q", got)
	}
}
