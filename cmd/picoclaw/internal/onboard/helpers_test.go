package onboard

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/agent"
)

func TestCopyEmbeddedToTargetUsesStructuredAgentFiles(t *testing.T) {
	targetDir := t.TempDir()

	if err := copyEmbeddedToTarget(targetDir); err != nil {
		t.Fatalf("copyEmbeddedToTarget() error = %v", err)
	}

	agentPath := filepath.Join(targetDir, "AGENT.md")
	if _, err := os.Stat(agentPath); err != nil {
		t.Fatalf("expected %s to exist: %v", agentPath, err)
	}

	soulPath := filepath.Join(targetDir, "SOUL.md")
	if _, err := os.Stat(soulPath); err != nil {
		t.Fatalf("expected %s to exist: %v", soulPath, err)
	}

	userPath := filepath.Join(targetDir, "USER.md")
	if _, err := os.Stat(userPath); err != nil {
		t.Fatalf("expected %s to exist: %v", userPath, err)
	}

	for _, legacyName := range []string{"AGENTS.md", "IDENTITY.md"} {
		legacyPath := filepath.Join(targetDir, legacyName)
		if _, err := os.Stat(legacyPath); !os.IsNotExist(err) {
			t.Fatalf("expected legacy file %s to be absent, got err=%v", legacyPath, err)
		}
	}
}

func writeWorkspaceFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func readWorkspaceFile(t *testing.T, root, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(data)
}

func TestCopyEmbeddedToTargetPreservesExistingCustomization(t *testing.T) {
	targetDir := t.TempDir()
	customFiles := map[string]string{
		"AGENT.md":                 "# Custom Agent\nMine.",
		"SOUL.md":                  "# Custom Soul\nMine.",
		"USER.md":                  "# Custom User\nMine.",
		"memory/MEMORY.md":         "# Custom Memory\nMine.",
		"skills/github/SKILL.md":   "# Custom GitHub Skill\nMine.",
		"skills/my-skill/SKILL.md": "# My Skill\nMine.",
		"notes/personal.txt":       "keep me",
	}
	for rel, content := range customFiles {
		writeWorkspaceFile(t, targetDir, rel, content)
	}

	for i := 0; i < 2; i++ {
		if err := copyEmbeddedToTarget(targetDir); err != nil {
			t.Fatalf("copyEmbeddedToTarget() run %d error = %v", i+1, err)
		}
	}

	for rel, want := range customFiles {
		if got := readWorkspaceFile(t, targetDir, rel); got != want {
			t.Fatalf("%s changed after repeated onboard: got %q want %q", rel, got, want)
		}
	}
	// Missing template files are still filled in.
	if _, err := os.Stat(filepath.Join(targetDir, "skills", "weather", "SKILL.md")); err != nil {
		t.Fatalf("expected missing template file to be created: %v", err)
	}
}

func TestCopyEmbeddedToTargetKeepsLegacyAgentsDefinition(t *testing.T) {
	targetDir := t.TempDir()
	legacy := "# Legacy Agent\nKeep this definition."
	writeWorkspaceFile(t, targetDir, "AGENTS.md", legacy)

	for i := 0; i < 2; i++ {
		if err := copyEmbeddedToTarget(targetDir); err != nil {
			t.Fatalf("copyEmbeddedToTarget() run %d error = %v", i+1, err)
		}
	}

	if _, err := os.Stat(filepath.Join(targetDir, "AGENT.md")); !os.IsNotExist(err) {
		t.Fatalf("AGENT.md must not be created while only legacy AGENTS.md exists, err=%v", err)
	}
	definition := agent.NewContextBuilder(targetDir).LoadAgentDefinition()
	if definition.Source != agent.AgentDefinitionSourceAgents {
		t.Fatalf("definition source = %q, want %q", definition.Source, agent.AgentDefinitionSourceAgents)
	}
	if definition.Agent == nil || !strings.Contains(definition.Agent.Body, "Keep this definition") {
		t.Fatalf("legacy definition not loaded: %+v", definition.Agent)
	}
}

func TestCopyEmbeddedToTargetFillsMissingFiles(t *testing.T) {
	targetDir := t.TempDir()
	files, err := collectEmbeddedTemplates()
	if err != nil {
		t.Fatalf("collectEmbeddedTemplates() error = %v", err)
	}
	if len(files) == 0 {
		t.Fatal("expected embedded workspace templates")
	}

	if err := copyEmbeddedToTarget(targetDir); err != nil {
		t.Fatalf("copyEmbeddedToTarget() error = %v", err)
	}
	for _, file := range files {
		path := filepath.Join(targetDir, filepath.FromSlash(file.relPath))
		got, readErr := os.ReadFile(path)
		if readErr != nil {
			t.Fatalf("expected %s to exist: %v", file.relPath, readErr)
		}
		if string(got) != string(file.data) {
			t.Fatalf("%s content mismatch after initial template copy", file.relPath)
		}
	}
}

func TestResetWorkspaceTemplatesBacksUpAndOverwrites(t *testing.T) {
	targetDir := t.TempDir()
	custom := map[string]string{
		"AGENT.md":                "# Custom Agent\nMine.",
		"SOUL.md":                 "# Custom Soul\nMine.",
		"skills/weather/SKILL.md": "# Custom Weather Skill\nMine.",
		"notes/personal.txt":      "keep me",
	}
	for rel, content := range custom {
		writeWorkspaceFile(t, targetDir, rel, content)
	}

	backupDir, err := resetWorkspaceTemplates(targetDir)
	if err != nil {
		t.Fatalf("resetWorkspaceTemplates() error = %v", err)
	}
	if backupDir == "" {
		t.Fatal("expected reset to create a backup directory")
	}
	if _, err := os.Stat(backupDir); err != nil {
		t.Fatalf("backup directory missing: %v", err)
	}

	for _, rel := range []string{"AGENT.md", "SOUL.md", "skills/weather/SKILL.md"} {
		if got := readWorkspaceFile(t, backupDir, rel); got != custom[rel] {
			t.Fatalf("backup %s = %q, want %q", rel, got, custom[rel])
		}
		defaultData, err := embeddedFiles.ReadFile("workspace/" + filepath.ToSlash(rel))
		if err != nil {
			t.Fatalf("read embedded %s: %v", rel, err)
		}
		if got := readWorkspaceFile(t, targetDir, rel); got != string(defaultData) {
			t.Fatalf("reset did not overwrite %s with default template", rel)
		}
	}
	if got := readWorkspaceFile(t, targetDir, "notes/personal.txt"); got != "keep me" {
		t.Fatalf("reset changed unrelated user file: %q", got)
	}
}

func TestResetWorkspaceTemplatesMigratesLegacyAgentsWithBackup(t *testing.T) {
	targetDir := t.TempDir()
	legacy := "# Legacy Agent\nKeep this definition."
	writeWorkspaceFile(t, targetDir, "AGENTS.md", legacy)

	backupDir, err := resetWorkspaceTemplates(targetDir)
	if err != nil {
		t.Fatalf("resetWorkspaceTemplates() error = %v", err)
	}
	if backupDir == "" {
		t.Fatal("expected reset to back up legacy AGENTS.md")
	}
	if got := readWorkspaceFile(t, backupDir, "AGENTS.md"); got != legacy {
		t.Fatalf("legacy AGENTS.md backup = %q, want %q", got, legacy)
	}
	defaultAgent, err := embeddedFiles.ReadFile("workspace/AGENT.md")
	if err != nil {
		t.Fatalf("read embedded AGENT.md: %v", err)
	}
	if got := readWorkspaceFile(t, targetDir, "AGENT.md"); got != string(defaultAgent) {
		t.Fatal("explicit reset should install the default AGENT.md")
	}
	definition := agent.NewContextBuilder(targetDir).LoadAgentDefinition()
	if definition.Source != agent.AgentDefinitionSourceAgent {
		t.Fatalf("definition source after reset = %q, want %q", definition.Source, agent.AgentDefinitionSourceAgent)
	}
}
