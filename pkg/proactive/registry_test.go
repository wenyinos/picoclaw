package proactive

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
)

func newTestRegistry(t *testing.T, maxTargets int) (*Registry, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), DefaultTargetsFilename)
	reg, err := NewRegistry(path, maxTargets)
	if err != nil {
		t.Fatalf("NewRegistry() error = %v", err)
	}
	return reg, path
}

func testTarget(botID string) Target {
	return Target{
		BotID:       botID,
		Channel:     "telegram_main",
		ChatID:      "chat-1",
		ChatType:    "direct",
		ThreadID:    "thread-1",
		Label:       "Primary",
		SyncSession: true,
	}
}

func mustCreate(t *testing.T, reg *Registry, target Target) Target {
	t.Helper()
	created, err := reg.Create(target)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	return created
}

func TestRegistryCRUD(t *testing.T) {
	reg, path := newTestRegistry(t, 0)

	created := mustCreate(t, reg, testTarget("bot-a"))
	if !strings.HasPrefix(created.TargetID, TargetIDPrefix) || !IsValidTargetID(created.TargetID) {
		t.Fatalf("TargetID = %q, want %s + 16 hex", created.TargetID, TargetIDPrefix)
	}
	if created.CreatedAt.IsZero() {
		t.Fatal("CreatedAt should be set by Create")
	}
	if created.BotID != "bot-a" {
		t.Fatalf("BotID = %q", created.BotID)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat targets file: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("targets file mode = %o, want 600", got)
	}

	got, ok := reg.Get("bot-a", created.TargetID)
	if !ok || got.Label != "Primary" {
		t.Fatalf("Get() = %+v, %v", got, ok)
	}
	if _, ok := reg.Get("bot-a", "tgt_0000000000000000"); ok {
		t.Fatal("Get() found a nonexistent target")
	}

	second := mustCreate(t, reg, testTarget("bot-b"))
	if len(reg.List()) != 2 {
		t.Fatalf("List() len = %d, want 2", len(reg.List()))
	}

	updated := created
	updated.Label = "Renamed"
	updated.ChatID = "chat-2"
	updated.SyncSession = true
	gotUpdated, err := reg.Update(updated)
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if gotUpdated.TargetID != created.TargetID || !gotUpdated.CreatedAt.Equal(created.CreatedAt) {
		t.Fatalf("Update changed identity/timestamp: %+v", gotUpdated)
	}
	if gotUpdated.Label != "Renamed" || gotUpdated.ChatID != "chat-2" {
		t.Fatalf("Update() = %+v", gotUpdated)
	}

	if deleteErr := reg.Delete("bot-a", created.TargetID); deleteErr != nil {
		t.Fatalf("Delete() error = %v", deleteErr)
	}
	if _, ok := reg.Get("bot-a", created.TargetID); ok {
		t.Fatal("deleted target is still present")
	}
	if deleteErr := reg.Delete("bot-a", created.TargetID); !errors.Is(deleteErr, ErrTargetNotFound) {
		t.Fatalf("second Delete() error = %v, want ErrTargetNotFound", deleteErr)
	}

	_, err = reg.Update(Target{BotID: "bot-b", TargetID: "tgt_0000000000000000"})
	if !errors.Is(err, ErrTargetNotFound) {
		t.Fatalf("Update(nonexistent) error = %v, want ErrTargetNotFound", err)
	}

	// Persisted state must match the in-memory state.
	reloaded, err := NewRegistry(path, 0)
	if err != nil {
		t.Fatalf("reload registry: %v", err)
	}
	list := reloaded.List()
	if len(list) != 1 || list[0].TargetID != second.TargetID {
		t.Fatalf("reloaded targets = %+v", list)
	}
}

func TestRegistryCreateDuplicateIdentity(t *testing.T) {
	reg, _ := newTestRegistry(t, 0)
	created := mustCreate(t, reg, testTarget("bot-a"))

	dup := created
	dup.ChatID = "other"
	if _, err := reg.Create(dup); !errors.Is(err, ErrTargetExists) {
		t.Fatalf("Create(duplicate) error = %v, want ErrTargetExists", err)
	}
	if len(reg.List()) != 1 {
		t.Fatalf("duplicate create changed list: %+v", reg.List())
	}
}

func TestRegistryMaxTargets(t *testing.T) {
	reg, _ := newTestRegistry(t, 1)
	first := mustCreate(t, reg, testTarget("bot-a"))

	if _, err := reg.Create(testTarget("bot-b")); !errors.Is(err, ErrTargetLimit) {
		t.Fatalf("Create over limit error = %v, want ErrTargetLimit", err)
	}

	first.Label = "Still allowed"
	if _, err := reg.Update(first); err != nil {
		t.Fatalf("Update at limit error = %v", err)
	}

	if err := reg.Delete("bot-a", first.TargetID); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, err := reg.Create(testTarget("bot-b")); err != nil {
		t.Fatalf("Create after delete error = %v", err)
	}
}

func TestRegistryCorruptFileIsPreserved(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, DefaultTargetsFilename)
	corrupt := []byte("{not valid json")
	if err := os.WriteFile(path, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := NewRegistry(path, 0); err == nil {
		t.Fatal("NewRegistry() with corrupt file should fail")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(corrupt) {
		t.Fatalf("corrupt file was modified: %q", after)
	}

	emptyPath := filepath.Join(dir, "empty.json")
	if err := os.WriteFile(emptyPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewRegistry(emptyPath, 0); err == nil {
		t.Fatal("NewRegistry() with empty file should fail")
	}
	if data, _ := os.ReadFile(emptyPath); len(data) != 0 {
		t.Fatalf("empty file was modified: %q", data)
	}
}

func TestRegistryReloadKeepsStateOnCorruption(t *testing.T) {
	reg, path := newTestRegistry(t, 0)
	created := mustCreate(t, reg, testTarget("bot-a"))

	if err := os.WriteFile(path, []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := reg.Reload(); err == nil {
		t.Fatal("Reload() should fail on a corrupt file")
	}
	if got, ok := reg.Get("bot-a", created.TargetID); !ok || got.TargetID != created.TargetID {
		t.Fatalf("Reload() cleared in-memory state: %+v, %v", got, ok)
	}
}

func TestRegistryUnsupportedVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), DefaultTargetsFilename)
	if err := os.WriteFile(path, []byte(`{"version":99,"targets":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := NewRegistry(path, 0)
	if !errors.Is(err, ErrUnsupportedRegistryVersion) {
		t.Fatalf("NewRegistry() error = %v, want ErrUnsupportedRegistryVersion", err)
	}
}

func TestRegistryAtomicWriteLeavesNoTempFiles(t *testing.T) {
	reg, path := newTestRegistry(t, 0)
	created := mustCreate(t, reg, testTarget("bot-a"))

	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ".tmp") {
			t.Fatalf("temporary file left behind: %s", entry.Name())
		}
	}

	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	created.Label = "updated"
	if _, updateErr := reg.Update(created); updateErr != nil {
		t.Fatalf("Update() error = %v", updateErr)
	}
	second, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) == string(second) {
		t.Fatal("file content did not change after update")
	}
}

func TestValidateTarget(t *testing.T) {
	valid := testTarget("bot-a")
	if err := ValidateTarget(valid); err != nil {
		t.Fatalf("ValidateTarget(valid) error = %v", err)
	}
	custom := NormalizeTarget(Target{BotID: "b", Channel: "c", ChatID: "x", ChatType: "guild"})
	if err := ValidateTarget(custom); err != nil {
		t.Fatalf("custom chat type should be accepted: %v", err)
	}
	for name, target := range map[string]Target{
		"missing bot":      {Channel: "c", ChatID: "x"},
		"missing channel":  {BotID: "b", ChatID: "x"},
		"missing chat":     {BotID: "b", Channel: "c"},
		"bad target id":    {BotID: "b", Channel: "c", ChatID: "x", TargetID: "bad"},
		"control chattype": {BotID: "b", Channel: "c", ChatID: "x", ChatType: "dir\nect"},
	} {
		if err := ValidateTarget(target); !errors.Is(err, ErrInvalidTarget) {
			t.Errorf("%s: error = %v, want ErrInvalidTarget", name, err)
		}
	}

	reg, _ := newTestRegistry(t, 0)
	if err := reg.Test(Target{BotID: "b"}); !errors.Is(err, ErrInvalidTarget) {
		t.Fatalf("Registry.Test() error = %v", err)
	}
}

func TestResolveTargetsPath(t *testing.T) {
	workspace := "/workspace"
	defaultPath := ResolveTargetsPath(config.ProactiveDeliveryConfig{}, workspace)
	if defaultPath != filepath.Join(workspace, DefaultTargetsFilename) {
		t.Fatalf("default path = %q", defaultPath)
	}
	relativePath := ResolveTargetsPath(
		config.ProactiveDeliveryConfig{TargetsPath: "sub/targets.json"},
		workspace,
	)
	if relativePath != filepath.Join(workspace, "sub/targets.json") {
		t.Fatalf("relative path = %q", relativePath)
	}
	abs := filepath.Join(string(filepath.Separator), "etc", "targets.json")
	if got := ResolveTargetsPath(config.ProactiveDeliveryConfig{TargetsPath: abs}, workspace); got != abs {
		t.Fatalf("absolute path = %q", got)
	}
}

func TestRegistryConcurrentInstancesPreserveUpdates(t *testing.T) {
	path := filepath.Join(t.TempDir(), DefaultTargetsFilename)
	regA, err := NewRegistry(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	regB, err := NewRegistry(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	const workers = 8
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		idx := i
		go func() {
			reg := regA
			if idx%2 == 1 {
				reg = regB
			}
			target := testTarget("bot-a")
			target.ChatID = "chat-" + string(rune('a'+idx))
			_, createErr := reg.Create(target)
			errs <- createErr
		}()
	}
	for i := 0; i < workers; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("concurrent create: %v", err)
		}
	}
	final, err := NewRegistry(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(final.List()); got != workers {
		t.Fatalf("targets = %d, want %d", got, workers)
	}
	if final.Generation() < workers {
		t.Fatalf("generation = %d, want >= %d", final.Generation(), workers)
	}
}

func TestRegistryStaleInstanceDoesNotResurrectDeletedTarget(t *testing.T) {
	path := filepath.Join(t.TempDir(), DefaultTargetsFilename)
	stale, err := NewRegistry(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	writer, err := NewRegistry(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	created := mustCreate(t, stale, testTarget("bot-a"))
	if err := writer.Delete("bot-a", created.TargetID); err != nil {
		t.Fatal(err)
	}
	created.Label = "resurrected"
	if _, err := stale.Update(created); !errors.Is(err, ErrTargetNotFound) {
		t.Fatalf("stale Update error = %v, want ErrTargetNotFound", err)
	}
	final, err := NewRegistry(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := final.List(); len(got) != 0 {
		t.Fatalf("deleted target was resurrected: %+v", got)
	}
}
