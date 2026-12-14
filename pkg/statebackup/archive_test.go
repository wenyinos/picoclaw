package statebackup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func buildTestArchive(t *testing.T, path string, manifest Manifest, entries map[string][]byte, trailing []byte) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	manifestData, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	write := func(name string, data []byte) {
		hdr := &tar.Header{Name: name, Mode: 0o600, Size: int64(len(data)), Typeflag: tar.TypeReg, ModTime: time.Now().UTC()}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	write(manifestName, manifestData)
	for name, data := range entries {
		write(name, data)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if len(trailing) > 0 {
		if _, err := gz.Write(trailing); err != nil {
			t.Fatal(err)
		}
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func validTestManifest(files map[string][]byte) Manifest {
	manifest := Manifest{FormatVersion: formatVersion, Scope: "full", CreatedAt: time.Now().UTC().Format(time.RFC3339)}
	for name, data := range files {
		sum := sha256.Sum256(data)
		manifest.Files = append(manifest.Files, ArchiveFile{
			Path: name, Size: int64(len(data)), Mode: 0o600, SHA256: hex.EncodeToString(sum[:]),
		})
	}
	return manifest
}

func withArchiveBudget(t *testing.T, entries int, total, config, trailing int64) {
	t.Helper()
	oldEntries, oldTotal, oldConfig, oldTrailing := maxArchiveEntries, maxArchiveTotalBytes, maxArchiveConfigBytes, maxArchiveTrailingBytes
	if entries > 0 {
		maxArchiveEntries = entries
	}
	if total > 0 {
		maxArchiveTotalBytes = total
	}
	if config > 0 {
		maxArchiveConfigBytes = config
	}
	if trailing > 0 {
		maxArchiveTrailingBytes = trailing
	}
	t.Cleanup(func() {
		maxArchiveEntries, maxArchiveTotalBytes, maxArchiveConfigBytes, maxArchiveTrailingBytes = oldEntries, oldTotal, oldConfig, oldTrailing
	})
}

func TestVerifyArchiveRejectsUnlistedAndMissingEntries(t *testing.T) {
	dir := t.TempDir()
	config := []byte(`{"agents":{"defaults":{}}}`)
	files := map[string][]byte{"home/config.json": config}

	extraPath := filepath.Join(dir, "extra.tar.gz")
	buildTestArchive(t, extraPath, validTestManifest(files), map[string][]byte{
		"home/config.json":    config,
		"workspace/extra.txt": []byte("extra"),
	}, nil)
	if _, err := VerifyArchive(extraPath); err == nil || !strings.Contains(err.Error(), "unlisted") {
		t.Fatalf("unlisted entry error = %v", err)
	}

	missingManifest := validTestManifest(map[string][]byte{
		"home/config.json":      config,
		"workspace/missing.txt": []byte("missing"),
	})
	missingPath := filepath.Join(dir, "missing.tar.gz")
	buildTestArchive(t, missingPath, missingManifest, files, nil)
	if _, err := VerifyArchive(missingPath); err == nil {
		t.Fatal("missing manifest entry should be rejected")
	}
}

func TestVerifyArchiveEnforcesBudgets(t *testing.T) {
	dir := t.TempDir()
	config := []byte(`{"agents":{"defaults":{}}}`)
	files := map[string][]byte{
		"home/config.json":    config,
		"workspace/large.txt": bytes.Repeat([]byte("a"), 4096),
	}
	path := filepath.Join(dir, "budget.tar.gz")
	buildTestArchive(t, path, validTestManifest(files), files, nil)

	withArchiveBudget(t, 1, 0, 0, 0)
	if _, err := VerifyArchive(path); err == nil || !strings.Contains(err.Error(), "too many entries") {
		t.Fatalf("entry budget error = %v", err)
	}

	maxArchiveEntries = 50000
	withArchiveBudget(t, 0, 512, 0, 0)
	if _, err := VerifyArchive(path); err == nil || !strings.Contains(err.Error(), "expanded size") {
		t.Fatalf("total size budget error = %v", err)
	}

	maxArchiveTotalBytes = int64(16 << 30)
	withArchiveBudget(t, 0, 0, 16, 0)
	if _, err := VerifyArchive(path); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("config size budget error = %v", err)
	}
}

func TestVerifyArchiveRejectsTrailingGzipData(t *testing.T) {
	dir := t.TempDir()
	config := []byte(`{"agents":{"defaults":{}}}`)
	files := map[string][]byte{"home/config.json": config}
	path := filepath.Join(dir, "trailing.tar.gz")
	buildTestArchive(t, path, validTestManifest(files), files, bytes.Repeat([]byte("z"), 2048))
	withArchiveBudget(t, 0, 0, 0, 64)
	if _, err := VerifyArchive(path); err == nil || !strings.Contains(err.Error(), "trailing") {
		t.Fatalf("trailing data error = %v", err)
	}
}

func TestRequestFullRestoreRejectsOversizedArchiveWithoutStaging(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PICOCLAW_HOME", home)
	workspace := filepath.Join(home, "workspace")
	if err := os.MkdirAll(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(home, "config.json")
	if err := os.WriteFile(configPath, []byte(`{"agents":{"defaults":{"workspace":"workspace"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	backupDir := filepath.Join(home, "backups")
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		t.Fatal(err)
	}
	config := []byte(`{"agents":{"defaults":{"workspace":"workspace"}}}`)
	files := map[string][]byte{
		"home/config.json":    config,
		"workspace/large.txt": bytes.Repeat([]byte("a"), 4096),
	}
	name := backupPrefix + "20260101-000000" + backupSuffix
	archivePath := filepath.Join(backupDir, name)
	buildTestArchive(t, archivePath, validTestManifest(files), files, nil)
	withArchiveBudget(t, 0, 512, 0, 0)
	if _, err := RequestFullRestore(t.Context(), BackupOptions{
		Home: home, ConfigPath: configPath, Workspace: workspace, MemoryDBPath: "memory/memory.db",
	}, name, false); err == nil {
		t.Fatal("oversized archive must be rejected before staging")
	}
	if _, err := os.Stat(filepath.Join(home, stagedName)); !os.IsNotExist(err) {
		t.Fatalf("staged archive should not exist: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, pendingName)); !os.IsNotExist(err) {
		t.Fatalf("pending restore should not exist: %v", err)
	}
}
