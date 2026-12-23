package api

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
)

func biliXhsToolItem(t *testing.T, cfg *config.Config, name string) toolSupportItem {
	t.Helper()
	for _, item := range buildToolSupport(cfg) {
		if item.Name == name {
			return item
		}
	}
	t.Fatalf("tool %q missing from catalog", name)
	return toolSupportItem{}
}

func TestBilibiliXiaohongshuCatalogDefaults(t *testing.T) {
	cfg := config.DefaultConfig()
	for _, name := range []string{"bilibili", "xiaohongshu"} {
		item := biliXhsToolItem(t, cfg, name)
		if item.Status != "disabled" {
			t.Fatalf("%s default status = %q, want disabled", name, item.Status)
		}
		if item.PrivateEnabled || item.GroupEnabled || item.GroupLocked {
			t.Fatalf("%s default scope = %+v, want disabled scope and unlocked group", name, item)
		}
		if item.Description == "" {
			t.Fatalf("%s description must mention CLI installation", name)
		}
	}
}

func TestBilibiliXiaohongshuBlockedWithoutCLI(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_BIN_HOME", "")
	t.Setenv("PATH", t.TempDir())
	cfg := config.DefaultConfig()
	cfg.Tools.Bilibili.Enabled = true
	cfg.Tools.Xiaohongshu.Enabled = true
	if got := biliXhsToolItem(t, cfg, "bilibili"); got.Status != "blocked" || got.ReasonCode != "requires_bili_cli" {
		t.Fatalf("bilibili without CLI = %#v", got)
	}
	if got := biliXhsToolItem(t, cfg, "xiaohongshu"); got.Status != "blocked" || got.ReasonCode != "requires_xhs_cli" {
		t.Fatalf("xiaohongshu without CLI = %#v", got)
	}
}

func TestBilibiliXiaohongshuEnabledWithCLI(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	binDir := t.TempDir()
	for _, name := range []string{"bili", "xhs"} {
		path := filepath.Join(binDir, name)
		if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", binDir)
	cfg := config.DefaultConfig()
	cfg.Tools.Bilibili.Enabled = true
	cfg.Tools.Xiaohongshu.Enabled = true
	for _, name := range []string{"bilibili", "xiaohongshu"} {
		if got := biliXhsToolItem(t, cfg, name); got.Status != "enabled" {
			t.Fatalf("%s = %#v, want enabled", name, got)
		}
	}
}

func TestApplyBilibiliXiaohongshuStateAndSignature(t *testing.T) {
	cfg := config.DefaultConfig()
	before := computeConfigSignature(cfg)
	for _, name := range []string{"bilibili", "xiaohongshu"} {
		if err := applyToolState(cfg, name, true); err != nil {
			t.Fatalf("applyToolState(%s): %v", name, err)
		}
	}
	if !cfg.Tools.Bilibili.Enabled || !cfg.Tools.Xiaohongshu.Enabled {
		t.Fatal("applyToolState did not enable tools")
	}
	if computeConfigSignature(cfg) == before {
		t.Fatal("config signature must change when tools are enabled")
	}
}
