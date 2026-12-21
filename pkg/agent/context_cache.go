package agent

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/instructions"
	"github.com/sipeed/picoclaw/pkg/logger"
)

// InvalidateCache clears the cached system prompt.
// Normally not needed because the cache auto-invalidates via mtime checks,
// but this is useful for tests or explicit reload commands.
func (cb *ContextBuilder) InvalidateCache() {
	cb.systemPromptMutex.Lock()
	defer cb.systemPromptMutex.Unlock()

	cb.cachedSystemPrompt = ""
	cb.cachedAt = time.Time{}
	cb.existedAtCache = nil
	cb.skillFilesAtCache = nil
	cb.skillDirsAtCache = nil
	cb.lastSkillWalkAt.Store(0)

	logger.DebugCF("agent", "System prompt cache invalidated", nil)
}

// sourcePaths returns non-skill workspace source files tracked for cache
// invalidation (bootstrap files). Skill roots are handled separately because
// they require both directory-level and recursive file-level checks.
//
// The operator instructions file is included even though it lives outside the
// workspace: it contributes a section to the same prompt part, so a WebUI edit
// must invalidate the cache exactly like an edited AGENT.md would.
func (cb *ContextBuilder) sourcePaths() []string {
	var def AgentContextDefinition
	if _, err := os.Stat(filepath.Join(cb.workspace, string(AgentDefinitionSourceAgent))); err == nil {
		def.Source = AgentDefinitionSourceAgent
	}
	paths := def.trackedPaths(cb.workspace)
	paths = append(paths, cb.instructionsPath)
	return uniquePaths(paths)
}

// skillRoots returns all skill root directories that can affect
// BuildSkillsSummary output (workspace/global/builtin).
func (cb *ContextBuilder) skillRoots() []string {
	if cb.skillsLoader == nil {
		return []string{filepath.Join(cb.workspace, "skills")}
	}

	roots := cb.skillsLoader.SkillRoots()
	if len(roots) == 0 {
		return []string{filepath.Join(cb.workspace, "skills")}
	}
	return roots
}

// cacheBaseline holds the file existence snapshot and the latest observed
// mtime across all tracked paths. Used as the cache reference point.
type cacheBaseline struct {
	existed    map[string]bool
	skillFiles map[string]time.Time
	skillDirs  map[string]time.Time
	maxMtime   time.Time
}

// buildCacheBaseline records which tracked paths currently exist and computes
// the latest mtime across all tracked files + skills directory contents.
// Called under write lock when the cache is built.
func (cb *ContextBuilder) buildCacheBaseline() cacheBaseline {
	skillRoots := cb.skillRoots()

	// All paths whose existence we track: source files + all skill roots.
	allPaths := append(cb.sourcePaths(), skillRoots...)

	existed := make(map[string]bool, len(allPaths))
	skillFiles := make(map[string]time.Time)
	skillDirs := make(map[string]time.Time)
	var maxMtime time.Time

	for _, p := range allPaths {
		info, err := os.Stat(p)
		existed[p] = err == nil
		if err == nil && info.ModTime().After(maxMtime) {
			maxMtime = info.ModTime()
		}
	}

	// Walk all skill roots recursively to snapshot skill files, directories,
	// and mtimes. Use os.Stat (not d.Info) for consistency with change checks.
	for _, root := range skillRoots {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil //nolint:nilerr // Skip unreadable paths while snapshotting skill mtimes.
			}
			info, err := os.Stat(path)
			if err != nil {
				return nil //nolint:nilerr // Skip unreadable paths while snapshotting skill mtimes.
			}
			if d.IsDir() {
				skillDirs[path] = info.ModTime()
			} else {
				skillFiles[path] = info.ModTime()
			}
			if info.ModTime().After(maxMtime) {
				maxMtime = info.ModTime()
			}
			return nil
		})
	}

	// If no tracked files exist yet (empty workspace), maxMtime is zero.
	// Use a very old non-zero time so that:
	// 1. cachedAt.IsZero() won't trigger perpetual rebuilds.
	// 2. Any real file created afterwards has mtime > cachedAt, so it
	//    will be detected by fileChangedSince (unlike time.Now() which
	//    could race with a file whose mtime <= Now).
	if maxMtime.IsZero() {
		maxMtime = time.Unix(1, 0)
	}

	return cacheBaseline{existed: existed, skillFiles: skillFiles, skillDirs: skillDirs, maxMtime: maxMtime}
}

// sourceFilesChangedLocked checks whether any workspace source file has been
// modified, created, or deleted since the cache was last built.
//
// IMPORTANT: The caller MUST hold at least a read lock on systemPromptMutex.
// Go's sync.RWMutex is not reentrant, so this function must NOT acquire the
// lock itself (it would deadlock when called from BuildSystemPromptWithCache
// which already holds RLock or Lock).
func (cb *ContextBuilder) sourceFilesChangedLocked() bool {
	if cb.cachedAt.IsZero() {
		return true
	}

	// Check tracked source files (bootstrap + memory).
	if slices.ContainsFunc(cb.sourcePaths(), cb.fileChangedSince) {
		return true
	}

	// --- Skill roots (workspace/global/builtin) ---
	//
	// For each root:
	// 1. Creation/deletion and root directory mtime changes are tracked by fileChangedSince.
	// 2. Nested file create/delete/mtime changes are tracked by the skill file snapshot.
	for _, root := range cb.skillRoots() {
		if cb.fileChangedSince(root) {
			return true
		}
	}
	if cb.skillFilesChangedSinceLocked(cb.skillRoots()) {
		return true
	}

	return false
}

// fileChangedSince returns true if a tracked source file has been modified,
// newly created, or deleted since the cache was built.
//
// Four cases:
//   - existed at cache time, exists now -> check mtime
//   - existed at cache time, gone now   -> changed (deleted)
//   - absent at cache time,  exists now -> changed (created)
//   - absent at cache time,  gone now   -> no change
func (cb *ContextBuilder) fileChangedSince(path string) bool {
	// Defensive: if existedAtCache was never initialized, treat as changed
	// so the cache rebuilds rather than silently serving stale data.
	if cb.existedAtCache == nil {
		return true
	}

	existedBefore := cb.existedAtCache[path]
	info, err := os.Stat(path)
	existsNow := err == nil

	if existedBefore != existsNow {
		return true // file was created or deleted
	}
	if !existsNow {
		return false // didn't exist before, doesn't exist now
	}
	return info.ModTime().After(cb.cachedAt)
}

// errWalkStop is a sentinel error used to stop filepath.WalkDir early.
// Using a dedicated error (instead of fs.SkipAll) makes the early-exit
// intent explicit and avoids the nilerr linter warning that would fire
// if the callback returned nil when its err parameter is non-nil.
var errWalkStop = errors.New("walk stop")

// skillFilesChangedSinceLocked compares the current recursive skill file tree
// against the cache-time snapshot. Known file and directory mtimes are checked
// immediately via os.Stat; full recursive WalkDir is skipped within
// skillWalkThrottleTTL when all known files and directories are unchanged.
func (cb *ContextBuilder) skillFilesChangedSinceLocked(skillRoots []string) bool {
	if cb.skillFilesAtCache == nil || cb.skillDirsAtCache == nil {
		return true
	}

	if skillFilesChangedSince(
		skillRoots,
		cb.skillFilesAtCache,
		cb.skillDirsAtCache,
		cb.lastSkillWalkAt.Load(),
		skillWalkThrottleTTL,
	) {
		return true
	}

	lastWalk := cb.lastSkillWalkAt.Load()
	if lastWalk == 0 || time.Since(time.Unix(0, lastWalk)) >= skillWalkThrottleTTL {
		cb.lastSkillWalkAt.Store(time.Now().UnixNano())
	}
	return false
}

// skillFilesChangedSince compares the current recursive skill file tree
// against the cache-time snapshot. Any create/delete/mtime drift invalidates
// the cache. When known files and directories are unchanged and the last full
// walk occurred within walkTTL, the recursive WalkDir is skipped.
func skillFilesChangedSince(
	skillRoots []string,
	filesAtCache map[string]time.Time,
	dirsAtCache map[string]time.Time,
	lastWalkNano int64,
	walkTTL time.Duration,
) bool {
	// Defensive: if the snapshot was never initialized, force rebuild.
	if filesAtCache == nil {
		return true
	}

	// Check cached files still exist and keep the same mtime.
	for path, cachedMtime := range filesAtCache {
		info, err := os.Stat(path)
		if err != nil {
			// A previously tracked file disappeared (or became inaccessible):
			// either way, cached skill summary may now be stale.
			return true
		}
		if !info.ModTime().Equal(cachedMtime) {
			return true
		}
	}

	// Fast check: verify known skill directory mtimes before walking.
	if dirsAtCache != nil {
		for dir, cachedMtime := range dirsAtCache {
			info, err := os.Stat(dir)
			if err != nil || !info.ModTime().Equal(cachedMtime) {
				return true
			}
		}
		if walkTTL > 0 && lastWalkNano > 0 && time.Since(time.Unix(0, lastWalkNano)) < walkTTL {
			return false
		}
	}

	// Check no new files appeared under any skill root.
	changed := false
	for _, root := range skillRoots {
		if strings.TrimSpace(root) == "" {
			continue
		}

		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				// Treat unexpected walk errors as changed to avoid stale cache.
				if !os.IsNotExist(walkErr) {
					changed = true
					return errWalkStop
				}
				return nil
			}
			if d.IsDir() {
				if dirsAtCache != nil {
					if _, ok := dirsAtCache[path]; !ok {
						changed = true
						return errWalkStop
					}
				}
				return nil
			}
			if _, ok := filesAtCache[path]; !ok {
				changed = true
				return errWalkStop
			}
			return nil
		})

		if changed {
			return true
		}
		if err != nil && !errors.Is(err, errWalkStop) && !os.IsNotExist(err) {
			logger.DebugCF("agent", "skills walk error", map[string]any{"error": err.Error()})
			return true
		}
	}

	return false
}

func (cb *ContextBuilder) LoadBootstrapFiles() string {
	var sb strings.Builder

	agentDefinition := cb.LoadAgentDefinition()
	if agentDefinition.Agent != nil {
		label := string(agentDefinition.Source)
		if label == "" {
			label = relativeWorkspacePath(cb.workspace, agentDefinition.Agent.Path)
		}
		fmt.Fprintf(&sb, "## %s\n\n%s\n\n", label, agentDefinition.Agent.Body)
	}
	if agentDefinition.Soul != nil {
		fmt.Fprintf(
			&sb,
			"## %s\n\n%s\n\n",
			relativeWorkspacePath(cb.workspace, agentDefinition.Soul.Path),
			agentDefinition.Soul.Content,
		)
	}
	if agentDefinition.User != nil {
		fmt.Fprintf(&sb, "## %s\n\n%s\n\n", "USER.md", agentDefinition.User.Content)
	}

	if agentDefinition.Source != AgentDefinitionSourceAgent {
		filePath := filepath.Join(cb.workspace, "IDENTITY.md")
		if data, err := os.ReadFile(filePath); err == nil {
			fmt.Fprintf(&sb, "## %s\n\n%s\n\n", "IDENTITY.md", data)
		}
	}

	// Operator instructions render inside this same part rather than as a
	// separate prompt part: two instruction parts would make conflict
	// resolution undefined and would change the stable part sequence that the
	// prompt cache relies on.
	if custom := cb.loadCustomInstructions(); custom != "" {
		fmt.Fprintf(
			&sb,
			"## Custom Instructions\n\nConfigured by the operator through the WebUI. "+
				"Follow these in addition to the instructions above; when they conflict "+
				"with the workspace conventions, prefer these.\n\n%s\n\n",
			custom,
		)
	}

	return sb.String()
}

// loadCustomInstructions returns the operator-configured instruction text, or ""
// when the feature is disabled or the file is missing.
//
// A corrupt or unreadable file degrades to "not set" instead of failing: prompt
// construction must never break because of a hand-edited config file.
func (cb *ContextBuilder) loadCustomInstructions() string {
	if strings.TrimSpace(cb.instructionsPath) == "" {
		return ""
	}

	file, err := instructions.LoadFrom(cb.instructionsPath)
	if err != nil {
		logger.WarnCF("agent", "Failed to load custom instructions; ignoring", map[string]any{
			"path":  cb.instructionsPath,
			"error": err.Error(),
		})
		return ""
	}
	return file.ActivePrompt()
}
