// PicoClaw - Ultra-lightweight personal AI agent
// Inspired by and based on nanobot: https://github.com/HKUDS/nanobot
// License: MIT
//
// Copyright (c) 2026 PicoClaw contributors

// Package fileutil provides file manipulation utilities.
package fileutil

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// writeAtomicTemp writes data to a synced temporary file in the target
// directory and returns its path. The caller is responsible for publishing or
// removing it.
func writeAtomicTemp(path string, data []byte, perm os.FileMode) (string, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("failed to create directory: %w", err)
	}

	// Create temp file in the same directory (ensures atomic rename works)
	// Using a hidden prefix (.tmp-) to avoid issues with some tools
	tmpFile, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return "", fmt.Errorf("failed to create temp file: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(data); err != nil {
		return "", fmt.Errorf("failed to write temp file: %w", err)
	}
	// CRITICAL: Force sync to storage medium before any other operations.
	// This ensures data is physically written to disk, not just cached.
	// Essential for SD cards, eMMC, and other flash storage on edge devices.
	if err := tmpFile.Sync(); err != nil {
		return "", fmt.Errorf("failed to sync temp file: %w", err)
	}
	if err := tmpFile.Chmod(perm); err != nil {
		return "", fmt.Errorf("failed to set permissions: %w", err)
	}
	// Close file before rename (required on Windows)
	if err := tmpFile.Close(); err != nil {
		return "", fmt.Errorf("failed to close temp file: %w", err)
	}
	cleanup = false
	return tmpPath, nil
}

func syncParentDir(path string) {
	if dirFile, err := os.Open(filepath.Dir(path)); err == nil {
		_ = dirFile.Sync()
		_ = dirFile.Close()
	}
}

// WriteFileAtomic atomically writes data to a file using a temp file + rename pattern.
//
// This guarantees that the target file is either:
// - Completely written with the new data
// - Unchanged (if any step fails before rename)
//
// The function:
// 1. Creates a temp file in the same directory (original untouched)
// 2. Writes data to temp file
// 3. Syncs data to disk (critical for SD cards/flash storage)
// 4. Sets file permissions
// 5. Atomically renames temp file to target path
// 6. Syncs directory metadata (ensures rename is durable)
//
// Safety guarantees:
// - Original file is NEVER modified until successful rename
// - Temp file is always cleaned up on error
// - Data is flushed to physical storage before rename
// - Directory entry is synced to prevent orphaned inodes
//
// Parameters:
//   - path: Target file path
//   - data: Data to write
//   - perm: File permission mode (e.g., 0o600 for secure, 0o644 for readable)
//
// Returns:
//   - Error if any step fails, nil on success
//
// Example:
//
//	// Secure config file (owner read/write only)
//	err := utils.WriteFileAtomic("config.json", data, 0o600)
//
//	// Public readable file
//	err := utils.WriteFileAtomic("public.txt", data, 0o644)
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmpPath, err := writeAtomicTemp(path, data, perm)
	if err != nil {
		return err
	}
	defer os.Remove(tmpPath)

	// Atomic rename: temp file becomes the target
	// On POSIX: rename() is atomic
	// On Windows: Rename() is atomic for files
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("failed to rename temp file: %w", err)
	}

	syncParentDir(path)
	return nil
}

// WriteFileAtomicNoReplace atomically creates path with data without replacing
// an existing file. The error wraps fs.ErrExist when the target exists. It uses
// a hard link from the completed temp file when supported, falling back to an
// exclusive placeholder file creation on filesystems without hard links.
func WriteFileAtomicNoReplace(path string, data []byte, perm os.FileMode) error {
	tmpPath, err := writeAtomicTemp(path, data, perm)
	if err != nil {
		return err
	}
	defer os.Remove(tmpPath)

	linkErr := os.Link(tmpPath, path)
	if linkErr == nil {
		_ = os.Remove(tmpPath)
		syncParentDir(path)
		return nil
	}
	if errors.Is(linkErr, fs.ErrExist) {
		return fmt.Errorf("target file already exists: %w", linkErr)
	}

	// Fallback for filesystems/platforms without hard-link support: reserve the
	// target exclusively, then fill it and remove it on failure.
	outFile, openErr := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if openErr != nil {
		if errors.Is(openErr, fs.ErrExist) {
			return fmt.Errorf("target file already exists: %w", openErr)
		}
		return fmt.Errorf("failed to create target file without replace: %w (link error: %v)", openErr, linkErr)
	}
	created := true
	cleanup := func() {
		if created {
			_ = outFile.Close()
			_ = os.Remove(path)
		}
	}
	if _, err := outFile.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("failed to write target file: %w", err)
	}
	if err := outFile.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("failed to sync target file: %w", err)
	}
	if err := outFile.Chmod(perm); err != nil {
		cleanup()
		return fmt.Errorf("failed to set target file permissions: %w", err)
	}
	if err := outFile.Close(); err != nil {
		_ = os.Remove(path)
		created = false
		return fmt.Errorf("failed to close target file: %w", err)
	}
	created = false
	syncParentDir(path)
	return nil
}

func CopyFile(src, dst string, perm os.FileMode) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return WriteFileAtomic(dst, data, perm)
}
