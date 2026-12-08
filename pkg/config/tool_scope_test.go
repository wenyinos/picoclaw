package config

import "testing"

func TestDefaultToolChatScopes(t *testing.T) {
	cfg := DefaultConfig()
	cases := []struct {
		name    string
		private bool
		group   bool
		locked  bool
	}{
		{"read_file", true, true, false},
		{"write_file", true, true, false},
		{"send_image", true, true, false},
		{"send_tts", true, true, false},
		{"exec", true, false, true},
		{"run_program", true, false, true},
		{"find_skills", true, false, true},
		{"install_skill", true, false, true},
		{"mcp", true, false, true},
		{"tool_search_tool_regex", true, false, true},
		{"tool_search_tool_bm25", true, false, true},
		{"zhihu_knowledge", true, false, true},
		{"zhihu_tools", true, false, true},
		{"zhihu_site_search", true, true, false},
		{"zhihu_hotlist", true, true, false},
		{"zhihu_zhida", true, true, false},
		{"i2c", false, false, false},
		{"spi", false, false, false},
		{"serial", false, false, false},
	}
	for _, c := range cases {
		private, group, locked := cfg.Tools.ChatScopeForTool(c.name)
		if private != c.private || group != c.group || locked != c.locked {
			t.Fatalf("%s scope = private:%t group:%t locked:%t, want private:%t group:%t locked:%t",
				c.name, private, group, locked, c.private, c.group, c.locked)
		}
	}
}

func TestToolAllowsChat(t *testing.T) {
	cfg := DefaultConfig()
	cases := []struct {
		name  string
		kind  string
		allow bool
	}{
		{"write_file", "private", true},
		{"write_file", "group", true},
		{"write_file", "public", true},
		{"exec", "private", true},
		{"exec", "group", false},
		{"find_skills", "group", false},
		{"tool_search_tool_bm25", "public", false},
		{"zhihu_site_search", "group", true},
		{"zhihu_zhida", "public", true},
		{"zhihu_knowledge", "group", false},
		{"i2c", "private", false},
	}
	for _, c := range cases {
		if got := cfg.Tools.ToolAllowsChat(c.name, c.kind); got != c.allow {
			t.Fatalf("ToolAllowsChat(%q,%q) = %t, want %t", c.name, c.kind, got, c.allow)
		}
	}
}

func TestSetToolChatScopeDerivesEnabled(t *testing.T) {
	cfg := DefaultConfig()
	if err := cfg.Tools.SetToolChatScope("write_file", false, false); err != nil {
		t.Fatal(err)
	}
	if cfg.Tools.WriteFile.Enabled {
		t.Fatal("both scopes off must disable the tool")
	}
	if err := cfg.Tools.SetToolChatScope("write_file", false, true); err != nil {
		t.Fatal(err)
	}
	if !cfg.Tools.WriteFile.Enabled {
		t.Fatal("group-only scope must enable the tool")
	}
}
