// PicoClaw - Ultra-lightweight personal AI agent
// License: MIT
//
// Copyright (c) 2026 PicoClaw contributors

// Package instructions stores the operator-configured system prompt overlay.
//
// The data lives in its own file instead of config.json on purpose: the agent
// process reads it through ContextBuilder's mtime-driven prompt cache, so a
// WebUI edit takes effect on the next turn across every channel without a
// restart. Editing config.json would not be observed by a running agent.
package instructions

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/fileutil"
	"github.com/sipeed/picoclaw/pkg/resourcelock"
)

const (
	// FileName is the on-disk file name inside the picoclaw home directory.
	FileName = "instructions.json"

	// MaxPresets caps the preset list. Beyond roughly ten entries the operator
	// wants separate agents, not more presets.
	MaxPresets = 10

	// MaxPromptRunes caps a single preset's prompt length.
	MaxPromptRunes = 8000

	// MaxNameRunes caps a preset's display name.
	MaxNameRunes = 60
)

var presetIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// Preset is one selectable system prompt overlay.
type Preset struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Prompt string `json:"prompt"`
}

// File is the full contents of instructions.json.
type File struct {
	Enabled bool     `json:"enabled"`
	Active  string   `json:"active"`
	Presets []Preset `json:"presets"`
}

// Path returns the absolute path of the instructions file.
func Path() string {
	return filepath.Join(config.GetHome(), FileName)
}

// Load reads the instructions file.
//
// A missing file is not an error: it yields an empty (disabled) File so that
// "never configured", "explicitly deleted", and "explicitly disabled" all
// behave identically.
func Load() (File, error) {
	return LoadFrom(Path())
}

// LoadFrom reads an instructions file from an explicit path.
func LoadFrom(path string) (File, error) {
	file, _, err := LoadFromWithRevision(path)
	return file, err
}

// LoadWithRevision reads the default instructions file and its revision.
func LoadWithRevision() (File, string, error) {
	return LoadFromWithRevision(Path())
}

// LoadFromWithRevision reads the instructions file and returns the content
// revision observed at read time. A missing file yields an empty document with
// revision "missing" (distinct from an existing empty document).
func LoadFromWithRevision(path string) (File, string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return File{}, "missing", nil
	}
	if err != nil {
		return File{}, "", err
	}

	var file File
	if err := json.Unmarshal(data, &file); err != nil {
		return File{}, "", fmt.Errorf("decode %s: %w", path, err)
	}
	if file.Presets == nil {
		file.Presets = []Preset{}
	}
	return file, revisionForBytes(data), nil
}

// ErrRevisionConflict is returned when a conditional save's expected revision
// no longer matches the on-disk file.
var ErrRevisionConflict = errors.New("instructions revision conflict")

func revisionForBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func readRevision(path string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "missing", nil
	}
	if err != nil {
		return "", err
	}
	return revisionForBytes(data), nil
}

func withInstructionsLock(path string, fn func() error) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	lockDir := resourcelock.LockDir(resourcelock.DefaultHome())
	handle, err := resourcelock.Acquire(context.Background(), lockDir, 10*time.Second,
		resourcelock.PathSpec(abs, resourcelock.Exclusive))
	if err != nil {
		return err
	}
	defer handle.Release()
	return fn()
}

// Save validates and writes the instructions file atomically.
func Save(file File) error {
	return SaveTo(Path(), file)
}

// SaveTo validates and writes to an explicit path atomically.
func SaveTo(path string, file File) error {
	return withInstructionsLock(path, func() error {
		return saveToUnlocked(path, file)
	})
}

// SaveToWithRevision writes only when the current file revision matches
// expectedRevision. Missing/empty revisions and stale revisions are rejected
// before any write occurs.
func SaveToWithRevision(path string, file File, expectedRevision string) error {
	return withInstructionsLock(path, func() error {
		current, err := readRevision(path)
		if err != nil {
			return err
		}
		if expectedRevision == "" || expectedRevision != current {
			return fmt.Errorf("%w: expected %q, current %q", ErrRevisionConflict, expectedRevision, current)
		}
		return saveToUnlocked(path, file)
	})
}

// SaveWithRevision writes the default instructions file conditionally.
func SaveWithRevision(file File, expectedRevision string) error {
	return SaveToWithRevision(Path(), file, expectedRevision)
}

// RevisionAt returns the current content revision of an explicit path.
func RevisionAt(path string) (string, error) {
	return readRevision(path)
}

// Revision returns the current content revision of the default file.
func Revision() (string, error) {
	return readRevision(Path())
}

func saveToUnlocked(path string, file File) error {
	if err := file.Validate(); err != nil {
		return err
	}
	if file.Presets == nil {
		file.Presets = []Preset{}
	}

	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return fileutil.WriteFileAtomic(path, data, 0o600)
}

// ActivePrompt returns the prompt text that should be injected into the system
// prompt. It returns "" whenever instructions are disabled, unset, or the
// active preset cannot be resolved. Callers MUST treat "" as "inject nothing".
func (f File) ActivePrompt() string {
	if !f.Enabled {
		return ""
	}

	active := strings.TrimSpace(f.Active)
	if active == "" {
		return ""
	}
	for _, preset := range f.Presets {
		if preset.ID == active {
			return strings.TrimSpace(preset.Prompt)
		}
	}
	return ""
}

// Validate reports whether the file may be saved.
//
// An enabled file must point at an existing preset, and every preset must carry
// a non-empty prompt: an enabled-but-empty state is exactly the ambiguity this
// validation exists to prevent.
func (f File) Validate() error {
	if len(f.Presets) > MaxPresets {
		return fmt.Errorf("at most %d presets are allowed, got %d", MaxPresets, len(f.Presets))
	}

	seen := make(map[string]struct{}, len(f.Presets))
	for i, preset := range f.Presets {
		position := i + 1
		if !presetIDPattern.MatchString(preset.ID) {
			return fmt.Errorf(
				"preset #%d: id %q must match %s",
				position, preset.ID, presetIDPattern.String(),
			)
		}
		if _, duplicate := seen[preset.ID]; duplicate {
			return fmt.Errorf("preset #%d: duplicate id %q", position, preset.ID)
		}
		seen[preset.ID] = struct{}{}

		name := strings.TrimSpace(preset.Name)
		if name == "" {
			return fmt.Errorf("preset %q: name is required", preset.ID)
		}
		if utf8.RuneCountInString(name) > MaxNameRunes {
			return fmt.Errorf("preset %q: name exceeds %d characters", preset.ID, MaxNameRunes)
		}

		if strings.TrimSpace(preset.Prompt) == "" {
			return fmt.Errorf("preset %q: prompt is required", preset.ID)
		}
		if utf8.RuneCountInString(preset.Prompt) > MaxPromptRunes {
			return fmt.Errorf("preset %q: prompt exceeds %d characters", preset.ID, MaxPromptRunes)
		}
	}

	if !f.Enabled {
		return nil
	}
	if strings.TrimSpace(f.Active) == "" {
		return errors.New("an active preset is required when instructions are enabled")
	}
	if _, ok := seen[f.Active]; !ok {
		return fmt.Errorf("active preset %q does not exist", f.Active)
	}
	return nil
}
