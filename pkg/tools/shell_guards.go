package tools

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/sipeed/picoclaw/pkg/config"
)

// expandPowerShellEnvVars expands environment variable syntax used by both
// PowerShell ($env:VAR) and CMD (%VAR%) to their actual values.
func expandPowerShellEnvVars(cmd string) string {
	// Handle PowerShell style: $env:VAR and ${env:VAR}
	rePs := regexp.MustCompile(`\$\{?env:(\w+)\}?`)
	cmd = rePs.ReplaceAllStringFunc(cmd, func(match string) string {
		varName := rePs.FindStringSubmatch(match)[1]
		if val := os.Getenv(varName); val != "" {
			return val
		}
		return match
	})

	// Handle CMD style: %VAR%
	reCmd := regexp.MustCompile(`%([^%]+)%`)
	return reCmd.ReplaceAllStringFunc(cmd, func(match string) string {
		varName := reCmd.FindStringSubmatch(match)[1]
		if val := os.Getenv(varName); val != "" {
			return val
		}
		return match
	})
}

func (t *ExecTool) commandMatchesAllowPattern(lower string) bool {
	for _, pattern := range t.allowPatterns {
		if pattern.MatchString(lower) {
			return true
		}
	}
	for _, pattern := range t.customAllowPatterns {
		if pattern.MatchString(lower) {
			return true
		}
	}
	return false
}

func (t *ExecTool) guardCommand(command, cwd string) string {
	cmd := strings.TrimSpace(command)
	if runtime.GOOS != "windows" {
		// The shell expands these before running; expand them here too so the
		// workspace boundary checks see the real target path.
		cmd = expandGuardPathVars(cmd, cwd)
	}
	lower := strings.ToLower(cmd)

	// Deny patterns always apply, even when a command matches a custom allow rule.
	// Custom allow rules can permit a command, but must not disable secret-safety
	// deny rules such as jq env access checks (#3079).
	for _, pattern := range t.denyPatterns {
		if pattern.MatchString(lower) {
			return "Command blocked by safety guard (dangerous pattern detected)"
		}
	}

	if len(t.allowPatterns) > 0 {
		if !t.commandMatchesAllowPattern(lower) {
			return "Command blocked by safety guard (not in allowlist)"
		}
	}

	// workspace/memory holds the long-term memory database and ledger. Scripts
	// may update data through sqlite3, but direct file deletion is refused.
	if guardError := t.guardProtectedDeletion(cmd, cwd); guardError != "" {
		return guardError
	}

	if t.restrictToWorkspace {
		// Bare "/" and ".." do not match the absolute-path scanner reliably;
		// block them before resolving individual path arguments.
		if bareParentPathPattern.MatchString(cmd) {
			return "Command blocked by safety guard (path traversal detected)"
		}
		if bareRootPathPattern.MatchString(cmd) {
			return "Command blocked by safety guard (path outside working dir)"
		}
		if guardError := t.guardDirectoryOptions(cmd); guardError != "" {
			return guardError
		}
		// Block path traversal patterns including .../.../ variants
		if regexp.MustCompile(`\.\.(?:[\\/]\.\.)*[\\/]`).MatchString(cmd) {
			return "Command blocked by safety guard (path traversal detected)"
		}

		cwdPath, err := filepath.Abs(cwd)
		if err != nil {
			return "Command blocked by safety guard (path resolution failed)"
		}

		// Web URL schemes whose path components (starting with //) should be exempt
		// from workspace sandbox checks. file: is intentionally excluded so that
		// file:// URIs are still validated against the workspace boundary.
		webSchemes := []string{"http:", "https:", "ftp:", "ftps:", "sftp:", "ssh:", "git:"}

		// On Windows, expand ~ and PowerShell environment variables ($env:VAR) before path checking
		if runtime.GOOS == "windows" {
			// Expand PowerShell environment variables ($env:VAR and ${env:VAR})
			cmd = expandPowerShellEnvVars(cmd)
			// Also expand ~ for completeness
			if home, err := os.UserHomeDir(); err == nil {
				cmd = strings.ReplaceAll(cmd, "~", filepath.FromSlash(home))
			}
		}

		matchIndices := absolutePathPattern.FindAllStringIndex(cmd, -1)

		for _, loc := range matchIndices {
			raw := cmd[loc[0]:loc[1]]

			// Skip URL path components that look like they're from web URLs.
			// When a URL like "https://github.com" is parsed, the regex captures
			// "//github.com" as a match (the path portion after "https:").
			// Use the exact match position (loc[0]) so that duplicate //path substrings
			// in the same command are each evaluated at their own position.
			if strings.HasPrefix(raw, "//") && loc[0] > 0 {
				before := cmd[:loc[0]]
				isWebURL := false

				for _, scheme := range webSchemes {
					if strings.HasSuffix(before, scheme) {
						isWebURL = true
						break
					}
				}

				if isWebURL {
					continue
				}
			}

			// Skip scheme-less URL paths like "wttr.in/Beijing".
			// When a /path is immediately preceded by a token that looks
			// like a domain name and that token does NOT exist as a local
			// filesystem entry, treat the path as part of a URL and skip
			// workspace sandbox validation.
			//
			// The local-path-exists guard prevents symlink bypass: if
			// "foo.bar" exists as a local symlink or directory, the path
			// still undergoes full workspace validation (see #2965).
			if loc[0] > 0 && raw[0] == '/' {
				// Find the token immediately before the "/".
				j := loc[0] - 1
				for j >= 0 && !isShellTokenBoundary(cmd[j]) {
					j--
				}
				token := cmd[j+1 : loc[0]]
				if strings.EqualFold(token, "file:") {
					// file:// is a local path; do not skip it as a URL.
				} else if looksLikeDomain(token) && !localPathExists(cwd, token) {
					continue
				}
			}

			p, err := commandPathAbs(commandPathTextFromMatch(cmd, loc[0], loc[1]), cwdPath)
			if err != nil {
				continue
			}

			// Windows-specific: normalize paths to block ADS and extended-length paths
			if runtime.GOOS == "windows" {
				// Strip \\?\ prefix (extended-length path)
				p = strings.TrimPrefix(p, `\\?\`)
				// Strip NTFS alternate data streams (only if colon is not at position 1 = drive letter)
				if idx := strings.Index(p, ":"); idx > 1 {
					p = p[:idx]
				}
			}

			// Check symlinks and junctions. If the target does not exist yet,
			// resolve its longest existing ancestor so a new file cannot be
			// created through a symlinked directory outside the workspace.
			resolved, err := filepath.EvalSymlinks(p)
			if err == nil {
				p = resolved
			} else if errors.Is(err, os.ErrNotExist) {
				resolvedAncestor, ancestorErr := resolvePathAgainstExistingAncestor(p)
				if ancestorErr != nil {
					return "Command blocked by safety guard (path resolution failed)"
				}
				p = resolvedAncestor
			} else {
				return "Command blocked by safety guard (path resolution failed)"
			}

			if safePaths[p] {
				continue
			}
			if isAllowedPath(p, t.allowedPathPatterns) || t.isAllowedMaintenancePath(p) {
				continue
			}

			rel, err := filepath.Rel(cwdPath, p)
			if err != nil {
				return "Command blocked by safety guard (path resolution failed)"
			}

			if strings.HasPrefix(rel, "..") {
				return "Command blocked by safety guard (path outside working dir)"
			}
		}
	}

	return ""
}

const protectedMemoryGuardMessage = "Command blocked by safety guard (workspace/memory is protected: use sqlite3 or scripts to modify data; direct deletion is not allowed)"

var (
	homePathVarPattern     = regexp.MustCompile(`(?i)\$\{HOME\}|\$HOME\b`)
	pwdPathVarPattern      = regexp.MustCompile(`(?i)\$\{PWD\}|\$PWD\b`)
	tildePathPattern       = regexp.MustCompile(`(^|[\s=:'"()])~([\s/'"]|$)`)
	bareRootPathPattern    = regexp.MustCompile(`(?:^|[\s'"=])/(?:$|[\s'"])`)
	bareParentPathPattern  = regexp.MustCompile(`(?:^|[\s/'"=])\.\.(?:$|[\s/'"])`)
	shellAssignmentPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
)

// expandGuardPathVars expands ~, $HOME and $PWD the way the shell would, so
// the workspace checks below cannot be bypassed by referencing the home or
// current directory indirectly.
func expandGuardPathVars(command, cwd string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		command = homePathVarPattern.ReplaceAllLiteralString(command, home)
		command = tildePathPattern.ReplaceAllStringFunc(command, func(match string) string {
			parts := tildePathPattern.FindStringSubmatch(match)
			if len(parts) != 3 {
				return match
			}
			return parts[1] + home + parts[2]
		})
	}
	if cwd != "" {
		command = pwdPathVarPattern.ReplaceAllLiteralString(command, cwd)
	}
	return command
}

// collectProtectedDirs returns the directories that may be modified through
// scripts but must not be removed by shell commands.
func collectProtectedDirs(workspace string, cfg *config.Config) []string {
	if strings.TrimSpace(workspace) == "" {
		return nil
	}
	workspaceAbs, err := filepath.Abs(workspace)
	if err != nil {
		return nil
	}
	candidates := []string{filepath.Join(workspaceAbs, "memory")}
	if cfg != nil {
		if dbPath := strings.TrimSpace(cfg.Memory.DBPath); dbPath != "" {
			if !filepath.IsAbs(dbPath) {
				dbPath = filepath.Join(workspaceAbs, dbPath)
			}
			candidates = append(candidates, filepath.Dir(filepath.Clean(dbPath)))
		}
	}

	seen := make(map[string]struct{}, len(candidates))
	dirs := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		candidate = filepath.Clean(candidate)
		if _, ok := seen[candidate]; ok {
			continue
		}
		seen[candidate] = struct{}{}
		dirs = append(dirs, candidate)
	}
	return dirs
}

// splitShellWords splits a command into words and shell operator tokens while
// honoring single/double quotes and backslash escapes. It is deliberately
// small: it only needs to be good enough to identify command names, arguments
// and redirection targets for the guards below.
func splitShellWords(command string) []string {
	words := make([]string, 0, 16)
	var current strings.Builder

	flush := func() {
		if current.Len() == 0 {
			return
		}
		words = append(words, current.String())
		current.Reset()
	}

	var quote byte
	for i := 0; i < len(command); i++ {
		c := command[i]
		if quote != 0 {
			if c == quote {
				quote = 0
				continue
			}
			if c == '\\' && quote == '"' && i+1 < len(command) {
				i++
				current.WriteByte(command[i])
				continue
			}
			current.WriteByte(c)
			continue
		}

		switch c {
		case '\'', '"':
			quote = c
		case '\\':
			if i+1 < len(command) {
				i++
				current.WriteByte(command[i])
			}
		case ' ', '\t', '\r':
			flush()
		case '\n', ';', '|', '&', '(', ')':
			flush()
			words = append(words, string(c))
			if i+1 < len(command) && command[i+1] == c {
				i++
			}
		case '>':
			flush()
			op := string(c)
			if i+1 < len(command) && (command[i+1] == '>' || command[i+1] == '|' || command[i+1] == '&') {
				i++
				op += string(command[i])
			}
			words = append(words, op)
		case '<':
			flush()
			words = append(words, string(c))
			if i+1 < len(command) && command[i+1] == c {
				i++
			}
		default:
			current.WriteByte(c)
		}
	}
	flush()
	return words
}

func isShellSeparator(word string) bool {
	switch word {
	case "\n", ";", "&", "|", "&&", "||", "(", ")":
		return true
	default:
		return false
	}
}

func splitShellSegments(command string) [][]string {
	words := splitShellWords(command)
	segments := make([][]string, 0, 4)
	start := 0
	for i, word := range words {
		if !isShellSeparator(word) {
			continue
		}
		if i > start {
			segments = append(segments, words[start:i])
		}
		start = i + 1
	}
	if start < len(words) {
		segments = append(segments, words[start:])
	}
	return segments
}

func isShellAssignment(word string) bool {
	return shellAssignmentPattern.MatchString(word)
}

func isShellFlag(word string) bool {
	return strings.HasPrefix(word, "-") && word != ""
}

func shellSegmentProgram(words []string) (string, []string) {
	i := 0
	for i < len(words) {
		word := words[i]
		if word == "" || isShellAssignment(word) {
			i++
			continue
		}
		prog := strings.ToLower(filepath.Base(word))
		switch prog {
		case "env":
			// Skip env options and assignments, including options that take a
			// separate value (-u NAME, -C DIR).
			i++
			for i < len(words) {
				switch words[i] {
				case "-u", "--unset", "-C", "--chdir", "-S", "--split-string":
					i += 2
					continue
				}
				if isShellFlag(words[i]) || isShellAssignment(words[i]) {
					i++
					continue
				}
				break
			}
		case "nice":
			i++
			if i < len(words) && (words[i] == "-n" || words[i] == "--adjustment") {
				i += 2
			} else {
				for i < len(words) && isShellFlag(words[i]) {
					i++
				}
			}
		case "command", "nohup", "time", "stdbuf", "exec":
			// Skip the wrapper and its flags; the wrapped command is the
			// program that matters for the guards.
			i++
			for i < len(words) && (isShellFlag(words[i]) || isShellAssignment(words[i])) {
				i++
			}
		default:
			return prog, words[i+1:]
		}
	}
	return "", nil
}

func nonFlagShellArgs(args []string) []string {
	out := make([]string, 0, len(args))
	for _, arg := range args {
		if isShellFlag(arg) {
			continue
		}
		out = append(out, arg)
	}
	return out
}

func shellArgsContain(args []string, target string) bool {
	for _, arg := range args {
		if arg == target {
			return true
		}
	}
	return false
}

func findStartPaths(args []string) []string {
	paths := make([]string, 0, 2)
	for _, arg := range args {
		switch arg {
		case "-L", "-H", "-P":
			continue
		}
		if isShellFlag(arg) || arg == "!" || arg == "(" || arg == ")" {
			break
		}
		paths = append(paths, arg)
	}
	return paths
}

func pathTouchesProtected(candidate, protected string) bool {
	candidate = filepath.Clean(candidate)
	protected = filepath.Clean(protected)
	if rel, err := filepath.Rel(candidate, protected); err == nil {
		if rel == "." || filepath.IsLocal(rel) {
			return true
		}
	}
	if rel, err := filepath.Rel(protected, candidate); err == nil {
		if rel == "." || filepath.IsLocal(rel) {
			return true
		}
	}
	return false
}

func (t *ExecTool) matchesProtectedPath(raw, cwd string) bool {
	raw = strings.TrimSpace(raw)
	raw = strings.Trim(raw, `"'`)
	if raw == "" {
		return false
	}
	raw = strings.TrimPrefix(raw, "file://")
	// A bare glob at a directory that contains a protected directory would
	// expand to include it. We cannot expand the glob here, so treat the
	// parent directory as the target.
	if raw == "*" || raw == "./*" || raw == "**" || raw == "./**" {
		for _, protected := range t.protectedDirs {
			if pathTouchesProtected(cwd, protected) {
				return true
			}
		}
	}
	if !filepath.IsAbs(raw) {
		raw = filepath.Join(cwd, raw)
	}
	raw = filepath.Clean(raw)
	candidates := []string{raw}
	if resolved, err := resolvePathAgainstExistingAncestor(raw); err == nil && resolved != raw {
		candidates = append(candidates, resolved)
	}
	for _, protected := range t.protectedDirs {
		for _, candidate := range candidates {
			if pathTouchesProtected(candidate, protected) {
				return true
			}
			// Catch globs such as "memory*" without expanding them.
			if trimmed := strings.TrimRight(
				candidate,
				"*?",
			); trimmed != candidate &&
				pathTouchesProtected(trimmed, protected) {
				return true
			}
		}
	}
	return false
}

func (t *ExecTool) textMentionsProtected(text string) bool {
	lower := strings.ToLower(text)
	for _, protected := range t.protectedDirs {
		if strings.Contains(lower, strings.ToLower(protected)) {
			return true
		}
		if strings.Contains(lower, strings.ToLower(filepath.Base(protected))) {
			return true
		}
	}
	return false
}

func targetDirectoryArgs(args []string) []string {
	var dirs []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-t" || arg == "--target-directory":
			if i+1 < len(args) {
				dirs = append(dirs, args[i+1])
				i++
			}
		case strings.HasPrefix(arg, "--target-directory="):
			dirs = append(dirs, strings.TrimPrefix(arg, "--target-directory="))
		case strings.HasPrefix(arg, "-t") && len(arg) > 2:
			dirs = append(dirs, strings.TrimPrefix(arg, "-t"))
		}
	}
	return dirs
}

func (t *ExecTool) checkProtectedSegment(words []string, cwd string) string {
	for i, word := range words {
		switch word {
		case ">", ">>", ">|", "&>":
			if i+1 < len(words) && t.matchesProtectedPath(words[i+1], cwd) {
				return protectedMemoryGuardMessage
			}
		}
	}

	prog, args := shellSegmentProgram(words)
	if prog == "" {
		return ""
	}

	switch prog {
	case "rm", "rmdir", "unlink", "shred", "truncate", "srm", "wipe":
		for _, arg := range args {
			if isShellFlag(arg) {
				continue
			}
			if t.matchesProtectedPath(arg, cwd) {
				return protectedMemoryGuardMessage
			}
		}
	case "mv":
		// Any path touched by mv is relevant: sources are removed and the
		// destination may be overwritten.
		for _, arg := range nonFlagShellArgs(args) {
			if t.matchesProtectedPath(arg, cwd) {
				return protectedMemoryGuardMessage
			}
		}
	case "cp", "install":
		// Copying over a database file replaces it. Only check the destination;
		// copying a protected file out as a backup stays allowed.
		for _, dir := range targetDirectoryArgs(args) {
			if t.matchesProtectedPath(dir, cwd) {
				return protectedMemoryGuardMessage
			}
		}
		paths := nonFlagShellArgs(args)
		if len(paths) > 0 && t.matchesProtectedPath(paths[len(paths)-1], cwd) {
			return protectedMemoryGuardMessage
		}
	case "ln":
		for _, dir := range targetDirectoryArgs(args) {
			if t.matchesProtectedPath(dir, cwd) {
				return protectedMemoryGuardMessage
			}
		}
		paths := nonFlagShellArgs(args)
		if len(paths) > 0 && t.matchesProtectedPath(paths[len(paths)-1], cwd) {
			return protectedMemoryGuardMessage
		}
	case "tee":
		for _, arg := range nonFlagShellArgs(args) {
			if t.matchesProtectedPath(arg, cwd) {
				return protectedMemoryGuardMessage
			}
		}
	case "sed", "perl", "ruby", "gawk", "awk":
		inPlace := false
		for _, arg := range args {
			if arg == "--in-place" || strings.HasPrefix(arg, "-i") || strings.HasPrefix(arg, "-pi") ||
				strings.HasPrefix(arg, "-ni") {
				inPlace = true
				break
			}
		}
		if inPlace {
			for _, arg := range nonFlagShellArgs(args) {
				if t.matchesProtectedPath(arg, cwd) {
					return protectedMemoryGuardMessage
				}
			}
		}
	case "find":
		deletes := shellArgsContain(args, "-delete")
		if !deletes {
			for i, arg := range args {
				if arg != "-exec" && arg != "-execdir" || i+1 >= len(args) {
					continue
				}
				switch strings.ToLower(filepath.Base(args[i+1])) {
				case "rm", "unlink", "shred", "rmdir":
					deletes = true
				}
			}
		}
		if deletes {
			startPaths := findStartPaths(args)
			if len(startPaths) == 0 {
				startPaths = []string{"."}
			}
			for _, startPath := range startPaths {
				if t.matchesProtectedPath(startPath, cwd) {
					return protectedMemoryGuardMessage
				}
			}
		}
	case "rsync":
		for _, dir := range targetDirectoryArgs(args) {
			if t.matchesProtectedPath(dir, cwd) {
				return protectedMemoryGuardMessage
			}
		}
		paths := nonFlagShellArgs(args)
		if len(paths) > 0 && t.matchesProtectedPath(paths[len(paths)-1], cwd) {
			return protectedMemoryGuardMessage
		}
	case "sh", "bash", "dash", "zsh", "ksh", "fish":
		for i, arg := range args {
			if i+1 >= len(args) {
				break
			}
			// Match -c and combined forms such as -lc or -ec.
			isCommandFlag := arg == "-c" ||
				(strings.HasPrefix(arg, "-") &&
					!strings.HasPrefix(arg, "--") &&
					strings.Contains(arg, "c"))
			if !isCommandFlag {
				continue
			}
			if guardError := t.guardProtectedDeletion(args[i+1], cwd); guardError != "" {
				return guardError
			}
		}
	case "python", "python3", "node":
		joined := strings.Join(args, " ")
		lower := strings.ToLower(joined)
		deletes := strings.Contains(lower, "rmtree") ||
			strings.Contains(lower, "os.remove") ||
			strings.Contains(lower, "os.unlink") ||
			strings.Contains(lower, "fs.rm") ||
			strings.Contains(lower, "fs.unlink") ||
			strings.Contains(lower, "unlink(")
		if deletes && t.textMentionsProtected(joined) {
			return protectedMemoryGuardMessage
		}
	}
	return ""
}

// guardProtectedDeletion blocks direct file deletion under the protected
// memory directories. SQL updates through sqlite3 remain allowed.
func (t *ExecTool) guardProtectedDeletion(command, cwd string) string {
	if len(t.protectedDirs) == 0 {
		return ""
	}

	currentCwd := cwd
	for _, segment := range splitShellSegments(command) {
		if len(segment) == 0 {
			continue
		}
		prog, args := shellSegmentProgram(segment)
		switch prog {
		case "cd", "pushd":
			if len(args) == 0 || args[0] == "-" {
				if t.restrictToWorkspace {
					return "Command blocked by safety guard (working directory outside workspace)"
				}
				break
			}
			if t.restrictToWorkspace && t.workingDir != "" {
				resolved, err := validatePathWithAllowPaths(args[0], t.workingDir, true, t.allowedPathPatterns)
				if err != nil {
					maintenancePath, absErr := commandPathAbs(args[0], t.workingDir)
					if absErr != nil || !t.isAllowedMaintenancePath(maintenancePath) {
						return "Command blocked by safety guard (" + err.Error() + ")"
					}
					resolved = maintenancePath
				}
				currentCwd = resolved
			} else {
				nextCwd := args[0]
				if !filepath.IsAbs(nextCwd) {
					nextCwd = filepath.Join(currentCwd, nextCwd)
				}
				currentCwd = filepath.Clean(nextCwd)
			}
		case "popd":
			if t.restrictToWorkspace {
				return "Command blocked by safety guard (working directory change outside workspace)"
			}
		}
		if guardError := t.checkProtectedSegment(segment, currentCwd); guardError != "" {
			return guardError
		}
	}
	return ""
}

// guardDirectoryOptions validates directory-changing options such as
// "git -C DIR", "env -C DIR", "env --chdir=DIR", or "make -C DIR" against the
// workspace boundary.
func (t *ExecTool) guardDirectoryOptions(command string) string {
	if !t.restrictToWorkspace || t.workingDir == "" {
		return ""
	}
	for _, segment := range splitShellSegments(command) {
		for i := 0; i < len(segment); i++ {
			arg := segment[i]
			var target string
			switch {
			case arg == "-C" || arg == "--directory" || arg == "--cwd" || arg == "--chdir":
				if i+1 < len(segment) {
					target = segment[i+1]
					i++
				}
			case strings.HasPrefix(arg, "--directory="):
				target = strings.TrimPrefix(arg, "--directory=")
			case strings.HasPrefix(arg, "--cwd="):
				target = strings.TrimPrefix(arg, "--cwd=")
			case strings.HasPrefix(arg, "--chdir="):
				target = strings.TrimPrefix(arg, "--chdir=")
			case strings.HasPrefix(arg, "-C") && len(arg) > 2:
				target = strings.TrimPrefix(arg, "-C")
			default:
				continue
			}
			if target == "" || target == "-" {
				continue
			}
			if _, err := validatePathWithAllowPaths(target, t.workingDir, true, t.allowedPathPatterns); err != nil {
				return "Command blocked by safety guard (working directory outside workspace)"
			}
		}
	}
	return ""
}

func commandPathAbs(pathText, cwdPath string) (string, error) {
	if filepath.IsAbs(pathText) {
		return filepath.Abs(pathText)
	}
	return filepath.Abs(filepath.Join(cwdPath, pathText))
}

func commandPathTextFromMatch(cmd string, start, end int) string {
	raw := cmd[start:end]
	// file:///abs/path is a local path, not a URL. Strip the scheme so the
	// workspace check evaluates the absolute filesystem path. The regex can
	// match the slash after "file:" rather than the scheme itself.
	before := strings.ToLower(cmd[:start])
	if strings.HasSuffix(before, "file:") && strings.HasPrefix(raw, "//") {
		return strings.TrimPrefix(raw, "/")
	}
	if strings.HasPrefix(strings.ToLower(raw), "file://") {
		trimmed := strings.TrimPrefix(raw, "file://")
		if strings.HasPrefix(trimmed, "/") {
			return trimmed
		}
	}
	if !strings.HasPrefix(raw, "/") || isUnixAbsolutePathMatchStart(cmd, start) {
		return raw
	}

	tokenStart, tokenEnd := shellTokenBounds(cmd, start)
	prefix := cmd[tokenStart:start]
	// For --flag=rel/path, validate the value. For ambiguous attached option
	// forms like -isystem/path, keep the slash-starting path conservative.
	if eq := strings.IndexByte(prefix, '='); eq >= 0 {
		return cmd[tokenStart+eq+1 : tokenEnd]
	}
	if strings.HasPrefix(prefix, "-") {
		return raw
	}
	return cmd[tokenStart:tokenEnd]
}

func shellTokenBounds(cmd string, idx int) (int, int) {
	start := idx
	for start > 0 && !isShellTokenBoundary(cmd[start-1]) {
		start--
	}
	end := idx
	for end < len(cmd) && !isShellTokenBoundary(cmd[end]) {
		end++
	}
	return start, end
}

// isUnixAbsolutePathMatchStart returns true when a regex match beginning with
// "/" is actually an absolute path token, not the separator inside a relative
// path such as "skills/foo.py".
func isUnixAbsolutePathMatchStart(cmd string, idx int) bool {
	if idx <= 0 {
		return true
	}

	prev := cmd[idx-1]
	if isShellTokenBoundary(prev) || prev == '=' || prev == ',' || prev == '(' || prev == '[' || prev == '{' {
		return true
	}

	j := idx - 1
	for j >= 0 && !isShellTokenBoundary(cmd[j]) {
		j--
	}
	prefix := cmd[j+1 : idx]

	return strings.HasPrefix(prefix, "-") && !strings.Contains(prefix, "=")
}

// isShellTokenBoundary returns true when b is a byte that separates
// tokens in a shell command (space, tab, colon, semicolon, pipe, etc.).
func isShellTokenBoundary(b byte) bool {
	switch b {
	case ' ', '\t', ':', ';', '|', '&', '<', '>', '\'', '"', '`', '\n', '\r':
		return true
	}
	return false
}

// looksLikeDomain returns true when s looks like a DNS domain name:
// it contains at least one dot, starts with an alphanumeric character,
// and does not end with a common file extension.
func looksLikeDomain(s string) bool {
	if len(s) < 3 || !strings.ContainsRune(s, '.') {
		return false
	}
	first := s[0]
	if !((first >= 'a' && first <= 'z') || (first >= 'A' && first <= 'Z') || (first >= '0' && first <= '9')) {
		return false
	}
	// Exclude tokens ending with common file/programming extensions,
	// e.g. "script.py", "main.go", "app.exe".
	if idx := strings.LastIndexByte(s, '.'); idx >= 0 {
		ext := strings.ToLower(s[idx+1:])
		if commonFileExtension(ext) {
			return false
		}
	}
	return true
}

// commonFileExtension returns true when ext is a file extension that
// strongly indicates a local file rather than a domain TLD.
func commonFileExtension(ext string) bool {
	switch ext {
	case "py", "js", "ts", "tsx", "jsx", "go", "rs", "rb", "php",
		"java", "c", "cpp", "h", "hpp", "cs", "swift", "kt", "scala",
		"sh", "bash", "zsh", "fish", "ps1", "bat", "cmd",
		"txt", "md", "rst", "log", "json", "yaml", "yml", "toml",
		"xml", "html", "css", "scss", "ini", "cfg", "conf", "env",
		"exe", "dll", "so", "dylib", "lib", "a", "o", "obj",
		"zip", "tar", "gz", "bz2", "xz", "7z", "rar",
		"png", "jpg", "jpeg", "gif", "svg", "ico", "bmp", "webp",
		"mp3", "mp4", "wav", "avi", "mov", "mkv", "flac",
		"pdf", "doc", "docx", "xls", "xlsx", "ppt", "pptx",
		"pub", "pem", "key", "crt", "cer", "p12", "pfx",
		"bak", "tmp", "swp", "lock",
		"ttf", "otf", "woff", "woff2", "eot",
		"deb", "rpm", "apk", "msi", "dmg",
		"sql", "sqlite", "db":
		return true
	}
	return false
}

// localPathExists returns true when the given token resolves to an
// existing filesystem entry relative to cwd.
func localPathExists(cwd, token string) bool {
	info, err := os.Lstat(filepath.Join(cwd, token))
	return err == nil && info != nil
}
