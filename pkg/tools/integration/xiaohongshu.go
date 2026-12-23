package integrationtools

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"rsc.io/qr"

	"github.com/sipeed/picoclaw/pkg/media"
)

const (
	xiaohongshuCLIName   = "xhs"
	xiaohongshuQRWait    = 25 * time.Second
	xiaohongshuPollWait  = 240 * time.Second
	xiaohongshuQRURLMark = "PICO_XHS_QR_URL:"
)

var xiaohongshuReadActions = map[string]bool{
	"status": true, "whoami": true, "search": true, "read": true,
	"comments": true, "sub-comments": true, "search-user": true,
	"user": true, "user-posts": true, "feed": true, "hot": true,
	"topics": true, "favorites": true, "notifications": true,
	"unread": true, "my-notes": true,
}

var xiaohongshuWriteActions = map[string]bool{
	"login": true, "logout": true, "like": true, "favorite": true,
	"unfavorite": true, "follow": true, "unfollow": true, "comment": true,
	"reply": true, "delete-comment": true, "post": true, "delete": true,
}

type XiaohongshuTool struct {
	workspace  string
	mediaStore media.MediaStore
	notify     func(ctx context.Context, channel, chatID, content string) error
	binary     string
	run        func(ctx context.Context, binary string, args []string, opts cliExecOptions) (cliCommandResult, error)
}

func NewXiaohongshuTool(workspace string) *XiaohongshuTool {
	return &XiaohongshuTool{
		workspace: workspace,
		binary:    xiaohongshuCLIName,
		run:       runCLI,
	}
}

func (t *XiaohongshuTool) Name() string { return "xiaohongshu" }

func (t *XiaohongshuTool) Description() string {
	return "Xiaohongshu CLI integration (xhs). Requires the 'xhs' command from `uv tool install xiaohongshu-cli` to be installed (PATH or uv user bin auto-detected); credentials are managed by the CLI. " +
		"Read actions work in private and group chats; login/logout and all write actions are private-chat only. " +
		"Actions: status, whoami, search, read, comments, sub-comments, search-user, user, user-posts, feed, hot, topics, favorites, notifications, unread, my-notes, " +
		"login (method=qrcode|cookies), logout, like, favorite, unfavorite, follow, unfollow, comment, reply, delete-comment, post, delete. " +
		"login method=qrcode returns a QR PNG in chat; method=cookies accepts the user's pasted cookies."
}

func (t *XiaohongshuTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"action": map[string]any{
				"type": "string",
				"enum": []string{
					"status",
					"whoami",
					"search",
					"read",
					"comments",
					"sub-comments",
					"search-user",
					"user",
					"user-posts",
					"feed",
					"hot",
					"topics",
					"favorites",
					"notifications",
					"unread",
					"my-notes",
					"login",
					"logout",
					"like",
					"favorite",
					"unfavorite",
					"follow",
					"unfollow",
					"comment",
					"reply",
					"delete-comment",
					"post",
					"delete",
				},
				"description": "Operation to run.",
			},
			"method": map[string]any{
				"type":        "string",
				"enum":        []string{"qrcode", "cookies"},
				"description": "For action=login: qrcode or cookies.",
			},
			"cookies": map[string]any{
				"type":        "string",
				"description": "For action=login method=cookies: raw cookies copied by the user ('k=v; k=v' or JSON).",
			},
			"id": map[string]any{
				"type":        "string",
				"description": "Note ID, URL, or short index for read/comments/like/favorite/unfavorite/comment/reply/delete.",
			},
			"note_id": map[string]any{
				"type":        "string",
				"description": "Note ID for sub-comments and delete-comment.",
			},
			"user_id": map[string]any{
				"type":        "string",
				"description": "User ID for user/user-posts/favorites/follow/unfollow.",
			},
			"comment_id": map[string]any{
				"type":        "string",
				"description": "Comment ID for sub-comments, reply, or delete-comment.",
			},
			"query": map[string]any{
				"type":        "string",
				"description": "Keyword for search, search-user, or topics.",
			},
			"sort": map[string]any{
				"type":        "string",
				"enum":        []string{"general", "popular", "latest"},
				"description": "For action=search: sort order.",
			},
			"type": map[string]any{
				"type":        "string",
				"enum":        []string{"all", "video", "image"},
				"description": "For action=search: note type filter.",
			},
			"page": map[string]any{
				"type":        "integer",
				"description": "Page number for search (1-indexed) or my-notes (0-indexed).",
			},
			"cursor": map[string]any{
				"type":        "string",
				"description": "Pagination cursor for comments/sub-comments/user-posts/favorites/notifications.",
			},
			"category": map[string]any{
				"type": "string",
				"enum": []string{
					"fashion",
					"food",
					"cosmetics",
					"movie",
					"career",
					"love",
					"home",
					"gaming",
					"travel",
					"fitness",
				},
				"description": "For action=hot: category.",
			},
			"notification_type": map[string]any{
				"type":        "string",
				"enum":        []string{"mentions", "likes", "connections"},
				"description": "For action=notifications: notification type.",
			},
			"num": map[string]any{
				"type":        "integer",
				"description": "For action=notifications: items per page.",
			},
			"xsec_token": map[string]any{
				"type":        "string",
				"description": "Optional xsec_token for read/comments.",
			},
			"all": map[string]any{
				"type":        "boolean",
				"description": "For action=comments: auto-paginate all comments.",
			},
			"undo": map[string]any{
				"type":        "boolean",
				"description": "For action=like: unlike instead of like.",
			},
			"content": map[string]any{
				"type":        "string",
				"description": "Comment/reply content for comment or reply.",
			},
			"title": map[string]any{
				"type":        "string",
				"description": "For action=post: note title.",
			},
			"body": map[string]any{
				"type":        "string",
				"description": "For action=post: note body.",
			},
			"images": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"description": "For action=post: workspace-relative image paths.",
			},
			"topic": map[string]any{
				"type":        "string",
				"description": "For action=post: topic keyword to attach.",
			},
			"private": map[string]any{
				"type":        "boolean",
				"description": "For action=post: publish as a private note.",
			},
			"confirm": map[string]any{
				"type":        "boolean",
				"description": "Required true for destructive actions (delete, delete-comment).",
			},
		},
		"required":             []string{"action"},
		"additionalProperties": false,
	}
}

func (t *XiaohongshuTool) SetMediaStore(store media.MediaStore) {
	t.mediaStore = store
}

func (t *XiaohongshuTool) SetNotifyCallback(fn func(ctx context.Context, channel, chatID, content string) error) {
	t.notify = fn
}

func (t *XiaohongshuTool) Execute(ctx context.Context, args map[string]any) *ToolResult {
	action := strings.ToLower(strings.TrimSpace(stringArg(args, "action")))
	if action == "" {
		return ErrorResult("action is required")
	}
	if xiaohongshuReadActions[action] {
		return t.executeRead(ctx, action, args)
	}
	if xiaohongshuWriteActions[action] {
		if err := requirePrivateChat(ctx); err != nil {
			return ErrorResult("this action is private-chat only: " + err.Error())
		}
		if action == "login" {
			return t.login(ctx, args)
		}
		return t.executeWrite(ctx, action, args)
	}
	return ErrorResult(fmt.Sprintf("unknown action %q", action))
}

func (t *XiaohongshuTool) resolveBinary() (string, error) {
	return ResolveCLIBinary(t.binary)
}

func (t *XiaohongshuTool) runJSON(ctx context.Context, op string, args ...string) *ToolResult {
	binary, err := t.resolveBinary()
	if err != nil {
		return ErrorResult(err.Error()).WithError(err)
	}
	argv := append(args, "--json")
	res, runErr := t.run(ctx, binary, argv, cliExecOptions{Dir: t.workspace})
	return cliResultToTool(op, res, runErr)
}

func (t *XiaohongshuTool) executeRead(ctx context.Context, action string, args map[string]any) *ToolResult {
	switch action {
	case "status":
		return t.runJSON(ctx, "xhs status", "status")
	case "whoami":
		return t.runJSON(ctx, "xhs whoami", "whoami")
	case "search":
		query := strings.TrimSpace(stringArg(args, "query"))
		if query == "" {
			return ErrorResult("query is required")
		}
		if err := rejectFlagLike(query); err != nil {
			return ErrorResult(err.Error())
		}
		argv := []string{"search", query}
		if sort := strings.TrimSpace(stringArg(args, "sort")); sort != "" {
			if sort != "general" && sort != "popular" && sort != "latest" {
				return ErrorResult("sort must be general, popular, or latest")
			}
			argv = append(argv, "--sort", sort)
		}
		if typ := strings.TrimSpace(stringArg(args, "type")); typ != "" {
			if typ != "all" && typ != "video" && typ != "image" {
				return ErrorResult("type must be all, video, or image")
			}
			argv = append(argv, "--type", typ)
		}
		if page, ok := intArg(args, "page"); ok {
			if page < 1 {
				return ErrorResult("page must be >= 1")
			}
			argv = append(argv, "--page", fmt.Sprintf("%d", page))
		}
		return t.runJSON(ctx, "xhs search", argv...)
	case "read":
		id := strings.TrimSpace(stringArg(args, "id"))
		if id == "" {
			return ErrorResult("id is required")
		}
		if err := rejectFlagLike(id); err != nil {
			return ErrorResult(err.Error())
		}
		argv := []string{"read", id}
		if token := strings.TrimSpace(stringArg(args, "xsec_token")); token != "" {
			argv = append(argv, "--xsec-token", token)
		}
		return t.runJSON(ctx, "xhs read", argv...)
	case "comments":
		id := strings.TrimSpace(stringArg(args, "id"))
		if id == "" {
			return ErrorResult("id is required")
		}
		if err := rejectFlagLike(id); err != nil {
			return ErrorResult(err.Error())
		}
		argv := []string{"comments", id}
		if cursor := strings.TrimSpace(stringArg(args, "cursor")); cursor != "" {
			argv = append(argv, "--cursor", cursor)
		}
		if token := strings.TrimSpace(stringArg(args, "xsec_token")); token != "" {
			argv = append(argv, "--xsec-token", token)
		}
		if boolArg(args, "all") {
			argv = append(argv, "--all")
		}
		return t.runJSON(ctx, "xhs comments", argv...)
	case "sub-comments":
		noteID := strings.TrimSpace(stringArg(args, "note_id"))
		commentID := strings.TrimSpace(stringArg(args, "comment_id"))
		if noteID == "" || commentID == "" {
			return ErrorResult("note_id and comment_id are required")
		}
		if err := rejectFlagLike(noteID, commentID); err != nil {
			return ErrorResult(err.Error())
		}
		argv := []string{"sub-comments", noteID, commentID}
		if cursor := strings.TrimSpace(stringArg(args, "cursor")); cursor != "" {
			argv = append(argv, "--cursor", cursor)
		}
		return t.runJSON(ctx, "xhs sub-comments", argv...)
	case "search-user":
		query := strings.TrimSpace(stringArg(args, "query"))
		if query == "" {
			return ErrorResult("query is required")
		}
		if err := rejectFlagLike(query); err != nil {
			return ErrorResult(err.Error())
		}
		return t.runJSON(ctx, "xhs search-user", "search-user", query)
	case "user":
		uid := strings.TrimSpace(stringArg(args, "user_id"))
		if uid == "" {
			return ErrorResult("user_id is required")
		}
		if err := rejectFlagLike(uid); err != nil {
			return ErrorResult(err.Error())
		}
		return t.runJSON(ctx, "xhs user", "user", uid)
	case "user-posts":
		uid := strings.TrimSpace(stringArg(args, "user_id"))
		if uid == "" {
			return ErrorResult("user_id is required")
		}
		if err := rejectFlagLike(uid); err != nil {
			return ErrorResult(err.Error())
		}
		argv := []string{"user-posts", uid}
		if cursor := strings.TrimSpace(stringArg(args, "cursor")); cursor != "" {
			argv = append(argv, "--cursor", cursor)
		}
		return t.runJSON(ctx, "xhs user-posts", argv...)
	case "feed":
		return t.runJSON(ctx, "xhs feed", "feed")
	case "hot":
		argv := []string{"hot"}
		if category := strings.TrimSpace(stringArg(args, "category")); category != "" {
			switch category {
			case "fashion", "food", "cosmetics", "movie", "career", "love", "home", "gaming", "travel", "fitness":
				argv = append(argv, "-c", category)
			default:
				return ErrorResult("invalid category")
			}
		}
		return t.runJSON(ctx, "xhs hot", argv...)
	case "topics":
		query := strings.TrimSpace(stringArg(args, "query"))
		if query == "" {
			return ErrorResult("query is required")
		}
		if err := rejectFlagLike(query); err != nil {
			return ErrorResult(err.Error())
		}
		return t.runJSON(ctx, "xhs topics", "topics", query)
	case "favorites":
		argv := []string{"favorites"}
		if uid := strings.TrimSpace(stringArg(args, "user_id")); uid != "" {
			if err := rejectFlagLike(uid); err != nil {
				return ErrorResult(err.Error())
			}
			argv = append(argv, uid)
		}
		if cursor := strings.TrimSpace(stringArg(args, "cursor")); cursor != "" {
			argv = append(argv, "--cursor", cursor)
		}
		return t.runJSON(ctx, "xhs favorites", argv...)
	case "notifications":
		argv := []string{"notifications"}
		if typ := strings.TrimSpace(stringArg(args, "notification_type")); typ != "" {
			if typ != "mentions" && typ != "likes" && typ != "connections" {
				return ErrorResult("notification_type must be mentions, likes, or connections")
			}
			argv = append(argv, "--type", typ)
		}
		if cursor := strings.TrimSpace(stringArg(args, "cursor")); cursor != "" {
			argv = append(argv, "--cursor", cursor)
		}
		if num, ok := intArg(args, "num"); ok {
			if num < 1 {
				return ErrorResult("num must be >= 1")
			}
			argv = append(argv, "--num", fmt.Sprintf("%d", num))
		}
		return t.runJSON(ctx, "xhs notifications", argv...)
	case "unread":
		return t.runJSON(ctx, "xhs unread", "unread")
	case "my-notes":
		argv := []string{"my-notes"}
		if page, ok := intArg(args, "page"); ok {
			if page < 0 {
				return ErrorResult("page must be >= 0")
			}
			argv = append(argv, "--page", fmt.Sprintf("%d", page))
		}
		return t.runJSON(ctx, "xhs my-notes", argv...)
	}
	return ErrorResult(fmt.Sprintf("unsupported read action %q", action))
}

func (t *XiaohongshuTool) executeWrite(ctx context.Context, action string, args map[string]any) *ToolResult {
	switch action {
	case "logout":
		binary, err := t.resolveBinary()
		if err != nil {
			return ErrorResult(err.Error()).WithError(err)
		}
		res, runErr := t.run(ctx, binary, []string{"logout", "--json"}, cliExecOptions{Dir: t.workspace})
		return cliResultToTool("xhs logout", res, runErr)
	case "like":
		id := strings.TrimSpace(stringArg(args, "id"))
		if id == "" {
			return ErrorResult("id is required")
		}
		if err := rejectFlagLike(id); err != nil {
			return ErrorResult(err.Error())
		}
		argv := []string{"like", id}
		if boolArg(args, "undo") {
			argv = append(argv, "--undo")
		}
		return t.runJSON(ctx, "xhs like", argv...)
	case "favorite", "unfavorite":
		id := strings.TrimSpace(stringArg(args, "id"))
		if id == "" {
			return ErrorResult("id is required")
		}
		if err := rejectFlagLike(id); err != nil {
			return ErrorResult(err.Error())
		}
		return t.runJSON(ctx, "xhs "+action, action, id)
	case "follow", "unfollow":
		uid := strings.TrimSpace(stringArg(args, "user_id"))
		if uid == "" {
			return ErrorResult("user_id is required")
		}
		if err := rejectFlagLike(uid); err != nil {
			return ErrorResult(err.Error())
		}
		return t.runJSON(ctx, "xhs "+action, action, uid)
	case "comment":
		id := strings.TrimSpace(stringArg(args, "id"))
		content := strings.TrimSpace(stringArg(args, "content"))
		if id == "" || content == "" {
			return ErrorResult("id and content are required")
		}
		if err := rejectFlagLike(id); err != nil {
			return ErrorResult(err.Error())
		}
		return t.runJSON(ctx, "xhs comment", "comment", id, "-c", content)
	case "reply":
		id := strings.TrimSpace(stringArg(args, "id"))
		commentID := strings.TrimSpace(stringArg(args, "comment_id"))
		content := strings.TrimSpace(stringArg(args, "content"))
		if id == "" || commentID == "" || content == "" {
			return ErrorResult("id, comment_id, and content are required")
		}
		if err := rejectFlagLike(id); err != nil {
			return ErrorResult(err.Error())
		}
		return t.runJSON(ctx, "xhs reply", "reply", id, "--comment-id", commentID, "-c", content)
	case "delete-comment":
		if !boolArg(args, "confirm") {
			return ErrorResult("delete-comment requires confirm=true")
		}
		noteID := strings.TrimSpace(stringArg(args, "note_id"))
		commentID := strings.TrimSpace(stringArg(args, "comment_id"))
		if noteID == "" || commentID == "" {
			return ErrorResult("note_id and comment_id are required")
		}
		if err := rejectFlagLike(noteID, commentID); err != nil {
			return ErrorResult(err.Error())
		}
		return t.runJSON(ctx, "xhs delete-comment", "delete-comment", noteID, commentID, "--yes")
	case "post":
		title := strings.TrimSpace(stringArg(args, "title"))
		body := strings.TrimSpace(stringArg(args, "body"))
		if title == "" || body == "" {
			return ErrorResult("title and body are required")
		}
		images := stringSliceArg(args, "images")
		if len(images) == 0 {
			return ErrorResult("images is required and must contain at least one workspace-relative path")
		}
		argv := []string{"post", "--title", title, "--body", body}
		for _, raw := range images {
			resolved, err := resolveCLIWorkspacePath(t.workspace, raw, 0)
			if err != nil {
				return ErrorResult("image path rejected: " + err.Error())
			}
			argv = append(argv, "--images", resolved)
		}
		if topic := strings.TrimSpace(stringArg(args, "topic")); topic != "" {
			if err := rejectFlagLike(topic); err != nil {
				return ErrorResult(err.Error())
			}
			argv = append(argv, "--topic", topic)
		}
		if boolArg(args, "private") {
			argv = append(argv, "--private")
		}
		return t.runJSON(ctx, "xhs post", argv...)
	case "delete":
		if !boolArg(args, "confirm") {
			return ErrorResult("delete requires confirm=true")
		}
		id := strings.TrimSpace(stringArg(args, "id"))
		if id == "" {
			return ErrorResult("id is required")
		}
		if err := rejectFlagLike(id); err != nil {
			return ErrorResult(err.Error())
		}
		return t.runJSON(ctx, "xhs delete", "delete", id, "--yes")
	}
	return ErrorResult(fmt.Sprintf("unsupported write action %q", action))
}

func (t *XiaohongshuTool) login(ctx context.Context, args map[string]any) *ToolResult {
	method := strings.ToLower(strings.TrimSpace(stringArg(args, "method")))
	if method == "" {
		method = "qrcode"
	}
	switch method {
	case "cookies":
		return t.loginWithCookies(ctx, stringArg(args, "cookies"))
	case "qrcode":
		return t.loginWithQR(ctx)
	default:
		return ErrorResult("method must be qrcode or cookies")
	}
}

func (t *XiaohongshuTool) loginWithCookies(ctx context.Context, raw string) *ToolResult {
	cookies, err := parseCookieInput(raw)
	if err != nil {
		return ErrorResult(err.Error())
	}
	if strings.TrimSpace(cookies["a1"]) == "" {
		return ErrorResult("cookies must include a1")
	}
	if !sharedCLILoginLock.tryAcquire() {
		return ErrorResult("another login is already in progress")
	}
	defer sharedCLILoginLock.release()
	home, err := cliUserHome()
	if err != nil {
		return ErrorResult(err.Error()).WithError(err)
	}
	cookiePath := filepath.Join(home, ".xiaohongshu-cli", "cookies.json")
	previous, existed, readErr := readFileIfExists(cookiePath)
	if readErr != nil {
		return ErrorResult("read existing xiaohongshu cookies: " + readErr.Error()).WithError(readErr)
	}
	payload := make(map[string]any, len(cookies)+1)
	for key, value := range cookies {
		payload[key] = value
	}
	payload["saved_at"] = float64(time.Now().UnixNano()) / 1e9
	if err := writePrivateJSON(cookiePath, payload); err != nil {
		return ErrorResult(err.Error()).WithError(err)
	}
	binary, binaryErr := t.resolveBinary()
	if binaryErr != nil {
		restoreCredentialFile(cookiePath, previous, existed)
		return ErrorResult(binaryErr.Error()).WithError(binaryErr)
	}
	res, err := t.run(ctx, binary, []string{"status", "--json"}, cliExecOptions{Dir: t.workspace})
	env := decodeCLIEnvelope(res.Stdout)
	if err != nil || (env != nil && !env.OK) {
		restoreCredentialFile(cookiePath, previous, existed)
		return ErrorResult("xiaohongshu cookie validation failed; cookie was not saved")
	}
	return SilentResult("Xiaohongshu login succeeded; cookies saved.")
}

func (t *XiaohongshuTool) loginWithQR(ctx context.Context) *ToolResult {
	if t.mediaStore == nil {
		return ErrorResult("media store is not configured")
	}
	if !sharedCLILoginLock.tryAcquire() {
		return ErrorResult("another login is already in progress")
	}
	channel := strings.TrimSpace(ToolChannel(ctx))
	chatID := strings.TrimSpace(ToolChatID(ctx))
	if channel == "" || chatID == "" {
		sharedCLILoginLock.release()
		return ErrorResult("login requires an active channel and chat")
	}
	binary, err := t.resolveBinary()
	if err != nil {
		sharedCLILoginLock.release()
		return ErrorResult(err.Error()).WithError(err)
	}
	python, err := xhsVenvPython(binary)
	if err != nil {
		sharedCLILoginLock.release()
		return ErrorResult(err.Error()).WithError(err)
	}

	runCtx, cancel := context.WithTimeout(context.Background(), xiaohongshuPollWait)
	script := `import sys
import xhs_cli.qr_login as qr

def _emit(url):
    print("PICO_XHS_QR_URL:" + url, flush=True)
    return True

qr._display_qr_in_terminal = _emit
qr.qrcode_login(prefer_browser_assisted=False)
`
	cmd := exec.CommandContext(runCtx, python, "-c", script)
	cmd.Dir = t.workspace
	cmd.Env = append(os.Environ(), "PATH="+cliSearchPath(), "PYTHONUNBUFFERED=1")
	prepareCLIProcess(cmd)
	cmd.Cancel = func() error { return terminateCLIProcessTree(cmd) }
	cmd.WaitDelay = 2 * time.Second
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		sharedCLILoginLock.release()
		return ErrorResult("prepare xiaohongshu login: " + err.Error()).WithError(err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		cancel()
		sharedCLILoginLock.release()
		return ErrorResult("prepare xiaohongshu login: " + err.Error()).WithError(err)
	}
	if err := cmd.Start(); err != nil {
		cancel()
		sharedCLILoginLock.release()
		return ErrorResult("start xiaohongshu login: " + err.Error()).WithError(err)
	}

	type qrResult struct {
		url string
		err error
	}
	qrCh := make(chan qrResult, 1)
	var stderrBuf limitedBuffer
	stderrBuf.max = cliMaxOutputBytes
	go func() {
		data, _ := readAllLimited(stderr, cliMaxOutputBytes)
		stderrBuf.Write(data)
	}()
	// Drain stdout continuously; capture the QR URL marker and keep reading
	// until the CLI finishes so the pipe never blocks.
	go func() {
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		sentURL := false
		for scanner.Scan() {
			line := scanner.Text()
			if !sentURL && strings.HasPrefix(line, xiaohongshuQRURLMark) {
				sentURL = true
				qrCh <- qrResult{url: strings.TrimSpace(strings.TrimPrefix(line, xiaohongshuQRURLMark))}
			}
		}
		if !sentURL {
			qrCh <- qrResult{err: errors.New("xiaohongshu QR URL was not produced")}
		}
	}()

	var qrURL string
	select {
	case res := <-qrCh:
		if res.err != nil {
			_ = terminateCLIProcessTree(cmd)
			_ = cmd.Wait()
			cancel()
			sharedCLILoginLock.release()
			return ErrorResult(res.err.Error()).WithError(res.err)
		}
		qrURL = res.url
	case <-time.After(xiaohongshuQRWait):
		_ = terminateCLIProcessTree(cmd)
		_ = cmd.Wait()
		cancel()
		sharedCLILoginLock.release()
		return ErrorResult("xiaohongshu QR code was not generated in time")
	case <-ctx.Done():
		_ = terminateCLIProcessTree(cmd)
		_ = cmd.Wait()
		cancel()
		sharedCLILoginLock.release()
		return ErrorResult("login canceled")
	}

	code, err := qr.Encode(qrURL, qr.L)
	if err != nil {
		_ = terminateCLIProcessTree(cmd)
		_ = cmd.Wait()
		cancel()
		sharedCLILoginLock.release()
		return ErrorResult("encode QR PNG: " + err.Error()).WithError(err)
	}
	mediaDir := media.WorkspaceMediaDir(t.workspace)
	if err := os.MkdirAll(mediaDir, 0o700); err != nil {
		_ = terminateCLIProcessTree(cmd)
		_ = cmd.Wait()
		cancel()
		sharedCLILoginLock.release()
		return ErrorResult("create media dir: " + err.Error()).WithError(err)
	}
	pngPath := filepath.Join(mediaDir, fmt.Sprintf("login-qr-xiaohongshu-%d.png", time.Now().UnixNano()))
	if err := os.WriteFile(pngPath, code.PNG(), 0o600); err != nil {
		_ = terminateCLIProcessTree(cmd)
		_ = cmd.Wait()
		cancel()
		sharedCLILoginLock.release()
		return ErrorResult("save QR image: " + err.Error()).WithError(err)
	}
	ref, err := t.mediaStore.Store(pngPath, media.MediaMeta{
		Filename:      "xiaohongshu-login-qr.png",
		ContentType:   "image/png",
		Source:        "tool:xiaohongshu",
		CleanupPolicy: media.CleanupPolicyDeleteOnCleanup,
	}, fmt.Sprintf("tool:xiaohongshu:%s:%s", channel, chatID))
	if err != nil {
		_ = os.Remove(pngPath)
		_ = terminateCLIProcessTree(cmd)
		_ = cmd.Wait()
		cancel()
		sharedCLILoginLock.release()
		return ErrorResult("register QR image: " + err.Error()).WithError(err)
	}

	go func() {
		defer cancel()
		defer sharedCLILoginLock.release()
		waitErr := cmd.Wait()
		content := xiaohongshuLoginNotification(waitErr)
		t.sendLoginNotification(channel, chatID, content)
	}()

	return &ToolResult{
		ForLLM:          "Xiaohongshu login QR code sent. The CLI is polling in the background; ask the user to scan it. The result will be reported in chat.",
		ForUser:         "请使用小红书 App 扫描二维码登录（二维码有效期约 4 分钟）。",
		Media:           []string{ref},
		ResponseHandled: true,
	}
}

func xiaohongshuLoginNotification(waitErr error) string {
	if waitErr == nil {
		return "✅ 小红书扫码登录成功，凭证已保存。"
	}
	return "❌ 小红书扫码登录超时或失败，请重新发起登录。"
}

func (t *XiaohongshuTool) sendLoginNotification(channel, chatID, content string) {
	if t.notify == nil || channel == "" || chatID == "" || content == "" {
		return
	}
	notifyCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = t.notify(notifyCtx, channel, chatID, content)
}

// xhsVenvPython resolves the uv tool virtualenv Python next to the installed
// xhs executable (the uv tool bin directory holds both).
func xhsVenvPython(binary string) (string, error) {
	resolved, err := ResolveCLIBinary(binary)
	if err != nil {
		return "", fmt.Errorf("xhs command not found; install it with `uv tool install xiaohongshu-cli`")
	}
	if resolvedPath, err := filepath.EvalSymlinks(resolved); err == nil {
		resolved = resolvedPath
	}
	binDir := filepath.Dir(resolved)
	for _, name := range []string{"python", "python3"} {
		candidate := filepath.Join(binDir, name)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", errors.New("xhs virtualenv python not found; install with `uv tool install xiaohongshu-cli`")
}

func readAllLimited(r io.Reader, maxBytes int) ([]byte, error) {
	var out []byte
	buf := make([]byte, 32*1024)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			if len(out)+n > maxBytes {
				out = append(out, buf[:maxBytes-len(out)]...)
			} else {
				out = append(out, buf[:n]...)
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return out, nil
			}
			return out, err
		}
	}
}
