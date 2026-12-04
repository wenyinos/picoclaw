package fstools

import (
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	defaultSearchResults = 100
	maxSearchResults     = 500
	maxSearchFileBytes   = 2 << 20
	maxSearchLineRunes   = 300
	maxSearchOutputBytes = 100 << 10
)

var searchSkipDirs = map[string]struct{}{
	".git":         {},
	".cache":       {},
	".venv":        {},
	"node_modules": {},
	"venv":         {},
	"dist":         {},
	"build":        {},
}

type SearchFilesTool struct {
	fs           fileSystem
	workspace    string
	workspaceAbs string
	restrict     bool
	patterns     []*regexp.Regexp
}

func NewSearchFilesTool(
	workspace string,
	restrict bool,
	allowPaths ...[]*regexp.Regexp,
) *SearchFilesTool {
	var patterns []*regexp.Regexp
	if len(allowPaths) > 0 {
		patterns = allowPaths[0]
	}
	workspaceAbs, _ := filepath.Abs(workspace)
	return &SearchFilesTool{
		fs:           buildFs(workspace, restrict, patterns),
		workspace:    workspace,
		workspaceAbs: workspaceAbs,
		restrict:     restrict,
		patterns:     patterns,
	}
}

func (t *SearchFilesTool) Name() string { return "search_files" }

func (t *SearchFilesTool) Description() string {
	return "Search files by name or content. Use mode=\"glob\" to match file paths (for example `**/*.go`) or mode=\"grep\" to search file contents with a Go/RE2 regular expression. Respects workspace read restrictions and skips binary files, symlinks, and common dependency/build directories."
}

func (t *SearchFilesTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"mode": map[string]any{
				"type":        "string",
				"enum":        []string{"glob", "grep"},
				"description": "Search mode: glob matches paths, grep searches file contents.",
			},
			"pattern": map[string]any{
				"type":        "string",
				"description": "Glob pattern (for example `**/*.go`) or regular expression (for example `func\\s+main`).",
			},
			"path": map[string]any{
				"type":        "string",
				"description": "Optional directory to search, relative to the workspace. Defaults to the workspace root.",
			},
			"include": map[string]any{
				"type":        "string",
				"description": "Optional file glob filter for grep mode, for example `*.go` or `src/**/*.ts`.",
			},
			"max_results": map[string]any{
				"type":        "integer",
				"description": "Maximum number of matching files or lines to return. Default 100, max 500.",
			},
		},
		"required": []string{"mode", "pattern"},
	}
}

func (t *SearchFilesTool) Execute(ctx context.Context, args map[string]any) *ToolResult {
	if strings.TrimSpace(t.workspace) == "" {
		return ErrorResult("workspace is not defined")
	}
	mode := strings.ToLower(strings.TrimSpace(stringArg(args, "mode")))
	if mode != "glob" && mode != "grep" {
		return ErrorResult("mode must be glob or grep")
	}
	pattern := strings.TrimSpace(stringArg(args, "pattern"))
	if pattern == "" {
		return ErrorResult("pattern is required")
	}

	maxResults, err := getInt64Arg(args, "max_results", defaultSearchResults)
	if err != nil {
		return ErrorResult(err.Error())
	}
	if maxResults <= 0 {
		maxResults = defaultSearchResults
	}
	if maxResults > maxSearchResults {
		maxResults = maxSearchResults
	}

	root := strings.TrimSpace(stringArg(args, "path"))
	if root == "" {
		root = "."
	}
	rootAbs, err := validatePathWithAllowPaths(root, t.workspace, t.restrict, t.patterns)
	if err != nil {
		return ErrorResult(fmt.Sprintf("invalid search path: %v", err))
	}
	info, err := os.Stat(rootAbs)
	if err != nil {
		return ErrorResult(fmt.Sprintf("search path not found: %v", err))
	}
	if !info.IsDir() {
		return ErrorResult("search path must be a directory")
	}

	switch mode {
	case "glob":
		return t.searchGlob(rootAbs, pattern, int(maxResults))
	case "grep":
		return t.searchGrep(rootAbs, pattern, strings.TrimSpace(stringArg(args, "include")), int(maxResults))
	default:
		return ErrorResult("mode must be glob or grep")
	}
}

func (t *SearchFilesTool) searchGlob(root, pattern string, maxResults int) *ToolResult {
	matcher, err := compileGlob(pattern)
	if err != nil {
		return ErrorResult(fmt.Sprintf("invalid glob pattern: %v", err))
	}

	var matches []string
	t.walk(root, func(fullPath string, _ os.DirEntry) bool {
		rel := t.relativePath(fullPath)
		if matcher.matches(rel) {
			matches = append(matches, rel)
			if len(matches) >= maxResults {
				return false
			}
		}
		return true
	})
	sort.Strings(matches)
	if len(matches) == 0 {
		return NewToolResult("No files found.")
	}
	truncated := len(matches) >= maxResults
	header := fmt.Sprintf("Found %d file(s)", len(matches))
	if truncated {
		header += " (truncated)"
	}
	return NewToolResult(header + ":\n" + strings.Join(matches, "\n"))
}

func (t *SearchFilesTool) searchGrep(root, pattern, include string, maxResults int) *ToolResult {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return ErrorResult(fmt.Sprintf("invalid regular expression: %v", err))
	}
	var includeMatcher *globMatcher
	if include != "" {
		includeMatcher, err = compileGlob(include)
		if err != nil {
			return ErrorResult(fmt.Sprintf("invalid include pattern: %v", err))
		}
	}

	var (
		lines     []string
		totalSize int
		truncated bool
		stopped   bool
	)
	t.walk(root, func(fullPath string, _ os.DirEntry) bool {
		rel := t.relativePath(fullPath)
		if includeMatcher != nil && !includeMatcher.matches(rel) {
			return true
		}
		if len(lines) >= maxResults {
			truncated = true
			return false
		}
		file, err := t.fs.Open(fullPath)
		if err != nil {
			return true
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil || info.IsDir() || info.Size() > maxSearchFileBytes {
			return true
		}
		data, err := io.ReadAll(io.LimitReader(file, maxSearchFileBytes+1))
		if err != nil || len(data) > maxSearchFileBytes || isBinaryReadFileData(data) {
			return true
		}

		for lineNumber, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSuffix(line, "\r")
			if !re.MatchString(line) {
				continue
			}
			entry := fmt.Sprintf("%s:%d:%s", rel, lineNumber+1, truncateSearchLine(line))
			if totalSize+len(entry)+1 > maxSearchOutputBytes {
				truncated = true
				stopped = true
				break
			}
			lines = append(lines, entry)
			totalSize += len(entry) + 1
			if len(lines) >= maxResults {
				truncated = true
				break
			}
		}
		if stopped || len(lines) >= maxResults {
			return false
		}
		return true
	})
	if len(lines) == 0 {
		return NewToolResult("No matches found.")
	}
	header := fmt.Sprintf("Found %d match(es)", len(lines))
	if truncated {
		header += " (truncated)"
	}
	return NewToolResult(header + ":\n" + strings.Join(lines, "\n"))
}

func (t *SearchFilesTool) walk(root string, visit func(string, os.DirEntry) bool) {
	var walk func(string) bool
	walk = func(dir string) bool {
		entries, err := t.fs.ReadDir(dir)
		if err != nil {
			return true
		}
		for _, entry := range entries {
			if entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			fullPath := filepath.Join(dir, entry.Name())
			if entry.IsDir() {
				if _, skip := searchSkipDirs[entry.Name()]; skip {
					continue
				}
				if !walk(fullPath) {
					return false
				}
				continue
			}
			if !entry.Type().IsRegular() {
				continue
			}
			if !visit(fullPath, entry) {
				return false
			}
		}
		return true
	}
	walk(root)
}

func (t *SearchFilesTool) relativePath(fullPath string) string {
	if t.workspaceAbs != "" {
		if rel, err := filepath.Rel(t.workspaceAbs, fullPath); err == nil {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(fullPath)
}

type globMatcher struct {
	re       *regexp.Regexp
	baseOnly bool
}

func compileGlob(pattern string) (*globMatcher, error) {
	pattern = filepath.ToSlash(strings.TrimSpace(pattern))
	if pattern == "" {
		return nil, fmt.Errorf("pattern is empty")
	}
	baseOnly := !strings.Contains(pattern, "/")
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(pattern); {
		switch pattern[i] {
		case '*':
			if i+1 < len(pattern) && pattern[i+1] == '*' {
				i += 2
				if i < len(pattern) && pattern[i] == '/' {
					b.WriteString("(?:.*/)?")
					i++
				} else {
					b.WriteString(".*")
				}
			} else {
				b.WriteString("[^/]*")
				i++
			}
		case '?':
			b.WriteString("[^/]")
			i++
		default:
			b.WriteString(regexp.QuoteMeta(string(pattern[i])))
			i++
		}
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return nil, err
	}
	return &globMatcher{re: re, baseOnly: baseOnly}, nil
}

func (m *globMatcher) matches(rel string) bool {
	target := rel
	if m.baseOnly {
		target = path.Base(rel)
	}
	return m.re.MatchString(target)
}

func truncateSearchLine(line string) string {
	runes := []rune(line)
	if len(runes) <= maxSearchLineRunes {
		return line
	}
	return string(runes[:maxSearchLineRunes]) + "..."
}

func stringArg(args map[string]any, key string) string {
	value, _ := args[key].(string)
	return value
}
