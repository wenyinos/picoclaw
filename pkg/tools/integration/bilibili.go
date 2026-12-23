package integrationtools

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/media"
)

const (
	bilibiliCLIName  = "bili"
	bilibiliQRWait   = 20 * time.Second
	bilibiliPollWait = 240 * time.Second
)

// bilibiliReadActions are allowed in private and group chats.
var bilibiliReadActions = map[string]bool{
	"status": true, "whoami": true, "search": true, "video": true,
	"user": true, "user-videos": true, "hot": true, "rank": true,
	"feed": true, "favorites": true, "following": true, "history": true,
	"watch-later": true, "my-dynamics": true,
}

// bilibiliWriteActions require a private chat.
var bilibiliWriteActions = map[string]bool{
	"login": true, "logout": true, "like": true, "coin": true, "triple": true,
	"unfollow": true, "dynamic-post": true, "dynamic-delete": true, "audio": true,
}

type BilibiliTool struct {
	workspace  string
	mediaStore media.MediaStore
	notify     func(ctx context.Context, channel, chatID, content string) error
	binary     string
	run        func(ctx context.Context, binary string, args []string, opts cliExecOptions) (cliCommandResult, error)
}

func NewBilibiliTool(workspace string) *BilibiliTool {
	return &BilibiliTool{
		workspace: workspace,
		binary:    bilibiliCLIName,
		run:       runCLI,
	}
}

func (t *BilibiliTool) Name() string { return "bilibili" }

func (t *BilibiliTool) Description() string {
	return "Bilibili CLI integration (bili). Requires the 'bili' command from `uv tool install bilibili-cli` to be installed (PATH or uv user bin auto-detected); credentials are managed by the CLI. " +
		"Read actions work in private and group chats; login/logout and all write actions are private-chat only. " +
		"Actions: status, whoami, search, video, user, user-videos, hot, rank, feed, favorites, following, history, watch-later, my-dynamics, " +
		"login (method=qrcode|cookies), logout, like, coin, triple, unfollow, dynamic-post, dynamic-delete, audio. " +
		"login method=qrcode returns a QR PNG in chat; method=cookies accepts the user's pasted cookies."
}

func (t *BilibiliTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"action": map[string]any{
				"type": "string",
				"enum": []string{
					"status",
					"whoami",
					"search",
					"video",
					"user",
					"user-videos",
					"hot",
					"rank",
					"feed",
					"favorites",
					"following",
					"history",
					"watch-later",
					"my-dynamics",
					"login",
					"logout",
					"like",
					"coin",
					"triple",
					"unfollow",
					"dynamic-post",
					"dynamic-delete",
					"audio",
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
				"description": "Video BV id or URL for video/like/coin/triple/audio, or dynamic id for dynamic-delete.",
			},
			"uid": map[string]any{
				"type":        "string",
				"description": "User ID or keyword for user/user-videos, or UID for unfollow.",
			},
			"query": map[string]any{
				"type":        "string",
				"description": "Search keyword for action=search.",
			},
			"search_type": map[string]any{
				"type":        "string",
				"enum":        []string{"user", "video"},
				"description": "For action=search: search type, defaults to user.",
			},
			"page": map[string]any{"type": "integer", "description": "Page number, 1-indexed."},
			"max":  map[string]any{"type": "integer", "description": "Maximum result count."},
			"offset": map[string]any{
				"type":        "string",
				"description": "Feed pagination offset or my-dynamics offset.",
			},
			"fav_id": map[string]any{
				"type":        "integer",
				"description": "Favorite folder ID for action=favorites.",
			},
			"day": map[string]any{
				"type":        "integer",
				"description": "For action=rank: 3 or 7 day ranking period.",
			},
			"num": map[string]any{
				"type":        "integer",
				"description": "For action=coin: number of coins (1 or 2).",
			},
			"undo": map[string]any{
				"type":        "boolean",
				"description": "For action=like: undo instead of like.",
			},
			"subtitle": map[string]any{
				"type":        "boolean",
				"description": "For action=video: include subtitles.",
			},
			"subtitle_timeline": map[string]any{
				"type":        "boolean",
				"description": "For action=video: include subtitle timeline.",
			},
			"subtitle_format": map[string]any{
				"type":        "string",
				"enum":        []string{"timeline", "srt"},
				"description": "For action=video: subtitle format.",
			},
			"comments": map[string]any{"type": "boolean", "description": "For action=video: include top comments."},
			"related":  map[string]any{"type": "boolean", "description": "For action=video: include related videos."},
			"ai":       map[string]any{"type": "boolean", "description": "For action=video: include AI summary."},
			"text": map[string]any{
				"type":        "string",
				"description": "For action=dynamic-post: post text.",
			},
			"segment": map[string]any{
				"type":        "integer",
				"description": "For action=audio: segment length in seconds (5-300).",
			},
			"no_split": map[string]any{
				"type":        "boolean",
				"description": "For action=audio: save one full file instead of splitting.",
			},
			"confirm": map[string]any{
				"type":        "boolean",
				"description": "Required true for destructive actions (unfollow/dynamic-delete).",
			},
		},
		"required":             []string{"action"},
		"additionalProperties": false,
	}
}

func (t *BilibiliTool) SetMediaStore(store media.MediaStore) {
	t.mediaStore = store
}

// SetNotifyCallback installs the host callback used to report QR login results
// without waking the model.
func (t *BilibiliTool) SetNotifyCallback(fn func(ctx context.Context, channel, chatID, content string) error) {
	t.notify = fn
}

func (t *BilibiliTool) Execute(ctx context.Context, args map[string]any) *ToolResult {
	action := strings.ToLower(strings.TrimSpace(stringArg(args, "action")))
	if action == "" {
		return ErrorResult("action is required")
	}
	if bilibiliReadActions[action] {
		return t.executeRead(ctx, action, args)
	}
	if bilibiliWriteActions[action] {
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

func (t *BilibiliTool) resolveBinary() (string, error) {
	return ResolveCLIBinary(t.binary)
}

func (t *BilibiliTool) runJSON(ctx context.Context, op string, args ...string) *ToolResult {
	binary, err := t.resolveBinary()
	if err != nil {
		return ErrorResult(err.Error()).WithError(err)
	}
	argv := append(args, "--json")
	res, runErr := t.run(ctx, binary, argv, cliExecOptions{Dir: t.workspace})
	return cliResultToTool(op, res, runErr)
}

func (t *BilibiliTool) pageMax(args map[string]any) (int, int, error) {
	page, limit := 1, 0
	if v, ok := intArg(args, "page"); ok {
		page = v
	}
	if v, ok := intArg(args, "max"); ok {
		limit = v
	}
	if page < 1 {
		return 0, 0, errors.New("page must be >= 1")
	}
	if limit < 0 {
		return 0, 0, errors.New("max must be > 0")
	}
	return page, limit, nil
}

func (t *BilibiliTool) executeRead(ctx context.Context, action string, args map[string]any) *ToolResult {
	switch action {
	case "status":
		return t.runJSON(ctx, "bili status", "status")
	case "whoami":
		return t.runJSON(ctx, "bili whoami", "whoami")
	case "search":
		query := strings.TrimSpace(stringArg(args, "query"))
		if query == "" {
			return ErrorResult("query is required")
		}
		if err := rejectFlagLike(query); err != nil {
			return ErrorResult(err.Error())
		}
		searchType := strings.TrimSpace(stringArg(args, "search_type"))
		if searchType == "" {
			searchType = "user"
		}
		if searchType != "user" && searchType != "video" {
			return ErrorResult("search_type must be user or video")
		}
		page, limit, err := t.pageMax(args)
		if err != nil {
			return ErrorResult(err.Error())
		}
		argv := []string{"search", query, "--type", searchType, "--page", fmt.Sprintf("%d", page)}
		if limit > 0 {
			argv = append(argv, "--max", fmt.Sprintf("%d", limit))
		}
		return t.runJSON(ctx, "bili search", argv...)
	case "video":
		id := strings.TrimSpace(stringArg(args, "id"))
		if id == "" {
			return ErrorResult("id is required")
		}
		if err := rejectFlagLike(id); err != nil {
			return ErrorResult(err.Error())
		}
		argv := []string{"video", id}
		if boolArg(args, "subtitle") {
			argv = append(argv, "--subtitle")
		}
		if boolArg(args, "subtitle_timeline") {
			argv = append(argv, "--subtitle-timeline")
		}
		if format := strings.TrimSpace(stringArg(args, "subtitle_format")); format != "" {
			if format != "timeline" && format != "srt" {
				return ErrorResult("subtitle_format must be timeline or srt")
			}
			argv = append(argv, "--subtitle-format", format)
		}
		if boolArg(args, "comments") {
			argv = append(argv, "--comments")
		}
		if boolArg(args, "related") {
			argv = append(argv, "--related")
		}
		if boolArg(args, "ai") {
			argv = append(argv, "--ai")
		}
		return t.runJSON(ctx, "bili video", argv...)
	case "user":
		uid := strings.TrimSpace(stringArg(args, "uid"))
		if uid == "" {
			return ErrorResult("uid is required")
		}
		if err := rejectFlagLike(uid); err != nil {
			return ErrorResult(err.Error())
		}
		return t.runJSON(ctx, "bili user", "user", uid)
	case "user-videos":
		uid := strings.TrimSpace(stringArg(args, "uid"))
		if uid == "" {
			return ErrorResult("uid is required")
		}
		if err := rejectFlagLike(uid); err != nil {
			return ErrorResult(err.Error())
		}
		argv := []string{"user-videos", uid}
		if limit, ok := intArg(args, "max"); ok {
			if limit < 1 {
				return ErrorResult("max must be >= 1")
			}
			argv = append(argv, "--max", fmt.Sprintf("%d", limit))
		}
		return t.runJSON(ctx, "bili user-videos", argv...)
	case "hot":
		page, limit, err := t.pageMax(args)
		if err != nil {
			return ErrorResult(err.Error())
		}
		argv := []string{"hot", "--page", fmt.Sprintf("%d", page)}
		if limit > 0 {
			argv = append(argv, "--max", fmt.Sprintf("%d", limit))
		}
		return t.runJSON(ctx, "bili hot", argv...)
	case "rank":
		day := 3
		if v, ok := intArg(args, "day"); ok {
			day = v
		}
		if day != 3 && day != 7 {
			return ErrorResult("day must be 3 or 7")
		}
		argv := []string{"rank", "--day", fmt.Sprintf("%d", day)}
		if limit, ok := intArg(args, "max"); ok {
			if limit < 1 {
				return ErrorResult("max must be >= 1")
			}
			argv = append(argv, "--max", fmt.Sprintf("%d", limit))
		}
		return t.runJSON(ctx, "bili rank", argv...)
	case "feed":
		argv := []string{"feed"}
		if offset := strings.TrimSpace(stringArg(args, "offset")); offset != "" {
			if err := rejectFlagLike(offset); err != nil {
				return ErrorResult(err.Error())
			}
			argv = append(argv, "--offset", offset)
		}
		return t.runJSON(ctx, "bili feed", argv...)
	case "favorites":
		argv := []string{"favorites"}
		if favID, ok := intArg(args, "fav_id"); ok {
			if favID < 1 {
				return ErrorResult("fav_id must be >= 1")
			}
			argv = append(argv, fmt.Sprintf("%d", favID))
		}
		page, _, err := t.pageMax(args)
		if err != nil {
			return ErrorResult(err.Error())
		}
		argv = append(argv, "--page", fmt.Sprintf("%d", page))
		return t.runJSON(ctx, "bili favorites", argv...)
	case "following":
		page, _, err := t.pageMax(args)
		if err != nil {
			return ErrorResult(err.Error())
		}
		return t.runJSON(ctx, "bili following", "following", "--page", fmt.Sprintf("%d", page))
	case "history":
		page, limit, err := t.pageMax(args)
		if err != nil {
			return ErrorResult(err.Error())
		}
		argv := []string{"history", "--page", fmt.Sprintf("%d", page)}
		if limit > 0 {
			argv = append(argv, "--max", fmt.Sprintf("%d", limit))
		}
		return t.runJSON(ctx, "bili history", argv...)
	case "watch-later":
		return t.runJSON(ctx, "bili watch-later", "watch-later")
	case "my-dynamics":
		argv := []string{"my-dynamics"}
		if raw := strings.TrimSpace(stringArg(args, "offset")); raw != "" {
			valid := true
			for _, ch := range raw {
				if ch < '0' || ch > '9' {
					valid = false
					break
				}
			}
			if !valid {
				return ErrorResult("offset must be a non-negative integer for my-dynamics")
			}
			argv = append(argv, "--offset", raw)
		}
		if limit, ok := intArg(args, "max"); ok {
			if limit < 1 || limit > 50 {
				return ErrorResult("max must be between 1 and 50")
			}
			argv = append(argv, "--max", fmt.Sprintf("%d", limit))
		}
		return t.runJSON(ctx, "bili my-dynamics", argv...)
	}
	return ErrorResult(fmt.Sprintf("unsupported read action %q", action))
}

func (t *BilibiliTool) executeWrite(ctx context.Context, action string, args map[string]any) *ToolResult {
	switch action {
	case "logout":
		binary, err := t.resolveBinary()
		if err != nil {
			return ErrorResult(err.Error()).WithError(err)
		}
		res, runErr := t.run(ctx, binary, []string{"logout"}, cliExecOptions{Dir: t.workspace})
		return cliResultToTool("bili logout", res, runErr)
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
		return t.runJSON(ctx, "bili like", argv...)
	case "coin":
		id := strings.TrimSpace(stringArg(args, "id"))
		if id == "" {
			return ErrorResult("id is required")
		}
		if err := rejectFlagLike(id); err != nil {
			return ErrorResult(err.Error())
		}
		argv := []string{"coin", id}
		if num, ok := intArg(args, "num"); ok {
			if num != 1 && num != 2 {
				return ErrorResult("num must be 1 or 2")
			}
			argv = append(argv, "--num", fmt.Sprintf("%d", num))
		}
		return t.runJSON(ctx, "bili coin", argv...)
	case "triple":
		id := strings.TrimSpace(stringArg(args, "id"))
		if id == "" {
			return ErrorResult("id is required")
		}
		if err := rejectFlagLike(id); err != nil {
			return ErrorResult(err.Error())
		}
		return t.runJSON(ctx, "bili triple", "triple", id)
	case "unfollow":
		if !boolArg(args, "confirm") {
			return ErrorResult("unfollow requires confirm=true")
		}
		uid := strings.TrimSpace(stringArg(args, "uid"))
		if uid == "" {
			return ErrorResult("uid is required")
		}
		if err := rejectFlagLike(uid); err != nil {
			return ErrorResult(err.Error())
		}
		return t.runJSON(ctx, "bili unfollow", "unfollow", uid, "--yes")
	case "dynamic-post":
		text := strings.TrimSpace(stringArg(args, "text"))
		if text == "" {
			return ErrorResult("text is required")
		}
		if err := rejectFlagLike(text); err != nil {
			return ErrorResult(err.Error())
		}
		return t.runJSON(ctx, "bili dynamic-post", "dynamic-post", text)
	case "dynamic-delete":
		if !boolArg(args, "confirm") {
			return ErrorResult("dynamic-delete requires confirm=true")
		}
		id := strings.TrimSpace(stringArg(args, "id"))
		if id == "" {
			return ErrorResult("id is required")
		}
		if err := rejectFlagLike(id); err != nil {
			return ErrorResult(err.Error())
		}
		return t.runJSON(ctx, "bili dynamic-delete", "dynamic-delete", id, "--yes")
	case "audio":
		id := strings.TrimSpace(stringArg(args, "id"))
		if id == "" {
			return ErrorResult("id is required")
		}
		if err := rejectFlagLike(id); err != nil {
			return ErrorResult(err.Error())
		}
		dirName := fmt.Sprintf("bilibili-audio-%d", time.Now().UnixNano())
		outDir, err := resolveCLIWorkspaceDir(t.workspace, filepath.Join("media", dirName))
		if err != nil {
			return ErrorResult(err.Error())
		}
		argv := []string{"audio", id, "-o", outDir}
		if segment, ok := intArg(args, "segment"); ok {
			if segment < 5 || segment > 300 {
				return ErrorResult("segment must be between 5 and 300")
			}
			argv = append(argv, "--segment", fmt.Sprintf("%d", segment))
		}
		if boolArg(args, "no_split") {
			argv = append(argv, "--no-split")
		}
		binary, err := t.resolveBinary()
		if err != nil {
			return ErrorResult(err.Error()).WithError(err)
		}
		res, runErr := t.run(ctx, binary, argv, cliExecOptions{Dir: t.workspace, Timeout: 3 * time.Minute})
		result := cliResultToTool("bili audio", res, runErr)
		if !result.IsError {
			result.ForLLM += fmt.Sprintf("\nOutput directory: %s", outDir)
		}
		return result
	}
	return ErrorResult(fmt.Sprintf("unsupported write action %q", action))
}

func (t *BilibiliTool) login(ctx context.Context, args map[string]any) *ToolResult {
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

func (t *BilibiliTool) loginWithCookies(ctx context.Context, raw string) *ToolResult {
	cookies, err := parseCookieInput(raw)
	if err != nil {
		return ErrorResult(err.Error())
	}
	sessdata := strings.TrimSpace(cookies["SESSDATA"])
	if sessdata == "" {
		return ErrorResult("cookies must include SESSDATA")
	}
	if !sharedCLILoginLock.tryAcquire() {
		return ErrorResult("another login is already in progress")
	}
	home, err := cliUserHome()
	if err != nil {
		sharedCLILoginLock.release()
		return ErrorResult(err.Error()).WithError(err)
	}
	credPath := filepath.Join(home, ".bilibili-cli", "credential.json")
	previous, existed, readErr := readFileIfExists(credPath)
	if readErr != nil {
		sharedCLILoginLock.release()
		return ErrorResult("read existing bilbili credential: " + readErr.Error()).WithError(readErr)
	}
	payload := map[string]any{
		"sessdata":      sessdata,
		"bili_jct":      strings.TrimSpace(cookies["bili_jct"]),
		"ac_time_value": strings.TrimSpace(cookies["ac_time_value"]),
		"buvid3":        strings.TrimSpace(cookies["buvid3"]),
		"buvid4":        strings.TrimSpace(cookies["buvid4"]),
		"dedeuserid":    strings.TrimSpace(firstNonEmpty(cookies["DedeUserID"], cookies["dedeuserid"])),
		"saved_at":      time.Now().Unix(),
	}
	defer sharedCLILoginLock.release()
	if err := writePrivateJSON(credPath, payload); err != nil {
		return ErrorResult(err.Error()).WithError(err)
	}
	binary, binaryErr := t.resolveBinary()
	if binaryErr != nil {
		restoreCredentialFile(credPath, previous, existed)
		return ErrorResult(binaryErr.Error()).WithError(binaryErr)
	}
	res, err := t.run(ctx, binary, []string{"status", "--json"}, cliExecOptions{Dir: t.workspace})
	env := decodeCLIEnvelope(res.Stdout)
	if err != nil || (env != nil && !env.OK) {
		restoreCredentialFile(credPath, previous, existed)
		return ErrorResult("bilibili credential validation failed; cookie was not saved")
	}
	return SilentResult("Bilibili login succeeded; credential saved.")
}

func (t *BilibiliTool) loginWithQR(ctx context.Context) *ToolResult {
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
	tempDir, err := os.MkdirTemp("", "picoclaw-bili-login-*")
	if err != nil {
		sharedCLILoginLock.release()
		return ErrorResult("create login temp dir: " + err.Error()).WithError(err)
	}
	_ = os.Chmod(tempDir, 0o700)
	qrPath := filepath.Join(tempDir, "qrcode.png")
	runCtx, cancel := context.WithTimeout(context.Background(), bilibiliPollWait)

	binary, err := t.resolveBinary()
	if err != nil {
		cancel()
		sharedCLILoginLock.release()
		_ = os.RemoveAll(tempDir)
		return ErrorResult(err.Error()).WithError(err)
	}
	argv := []string{"login"}
	cmd := exec.CommandContext(runCtx, binary, argv...)
	cmd.Dir = t.workspace
	cmd.Env = append(os.Environ(), "PATH="+cliSearchPath(), "TMPDIR="+tempDir, "PYTHONUNBUFFERED=1", "COLUMNS=120")
	prepareCLIProcess(cmd)
	cmd.Cancel = func() error { return terminateCLIProcessTree(cmd) }
	cmd.WaitDelay = 2 * time.Second
	var stdout, stderr limitedBuffer
	stdout.max = cliMaxOutputBytes
	stderr.max = cliMaxOutputBytes
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		cancel()
		sharedCLILoginLock.release()
		_ = os.RemoveAll(tempDir)
		return ErrorResult("start bili login: " + err.Error()).WithError(err)
	}

	// Wait for the QR PNG to appear.
	var qrData []byte
	deadline := time.Now().Add(bilibiliQRWait)
	for {
		if data, err := os.ReadFile(qrPath); err == nil && len(data) > 0 {
			qrData = data
			break
		}
		if time.Now().After(deadline) {
			_ = terminateCLIProcessTree(cmd)
			_ = cmd.Wait()
			cancel()
			sharedCLILoginLock.release()
			_ = os.RemoveAll(tempDir)
			return ErrorResult("bilibili QR code was not generated in time")
		}
		select {
		case <-ctx.Done():
			_ = terminateCLIProcessTree(cmd)
			_ = cmd.Wait()
			cancel()
			sharedCLILoginLock.release()
			_ = os.RemoveAll(tempDir)
			return ErrorResult("login canceled")
		case <-time.After(150 * time.Millisecond):
		}
	}

	mediaDir := media.WorkspaceMediaDir(t.workspace)
	if err := os.MkdirAll(mediaDir, 0o700); err != nil {
		_ = terminateCLIProcessTree(cmd)
		_ = cmd.Wait()
		cancel()
		sharedCLILoginLock.release()
		_ = os.RemoveAll(tempDir)
		return ErrorResult("create media dir: " + err.Error()).WithError(err)
	}
	pngPath := filepath.Join(mediaDir, fmt.Sprintf("login-qr-bilibili-%d.png", time.Now().UnixNano()))
	if err := os.WriteFile(pngPath, qrData, 0o600); err != nil {
		_ = terminateCLIProcessTree(cmd)
		_ = cmd.Wait()
		cancel()
		sharedCLILoginLock.release()
		_ = os.RemoveAll(tempDir)
		return ErrorResult("save QR image: " + err.Error()).WithError(err)
	}
	ref, err := t.mediaStore.Store(pngPath, media.MediaMeta{
		Filename:      "bilibili-login-qr.png",
		ContentType:   "image/png",
		Source:        "tool:bilibili",
		CleanupPolicy: media.CleanupPolicyDeleteOnCleanup,
	}, fmt.Sprintf("tool:bilibili:%s:%s", channel, chatID))
	if err != nil {
		_ = os.Remove(pngPath)
		_ = terminateCLIProcessTree(cmd)
		_ = cmd.Wait()
		cancel()
		sharedCLILoginLock.release()
		_ = os.RemoveAll(tempDir)
		return ErrorResult("register QR image: " + err.Error()).WithError(err)
	}

	// Background polling: keeps the same CLI process alive until scan or timeout.
	go func() {
		defer cancel()
		defer sharedCLILoginLock.release()
		defer os.RemoveAll(tempDir)
		waitErr := cmd.Wait()
		content := bilibiliLoginNotification(waitErr, stdout.String(), stderr.String())
		t.sendLoginNotification(channel, chatID, content)
	}()

	return &ToolResult{
		ForLLM:          "Bilibili login QR code sent. The CLI is polling in the background; ask the user to scan it. The result will be reported in chat.",
		ForUser:         "请使用 Bilibili App 扫描二维码登录（二维码有效期以 B 站为准）。",
		Media:           []string{ref},
		ResponseHandled: true,
	}
}

func bilibiliLoginNotification(waitErr error, stdout, stderr string) string {
	if waitErr == nil {
		if env := decodeCLIEnvelope(stdout); env != nil && !env.OK {
			return "❌ Bilibili 扫码登录失败，请重新发起登录。"
		}
		return "✅ Bilibili 扫码登录成功，凭证已保存。"
	}
	return "❌ Bilibili 扫码登录超时或失败，请重新发起登录。"
}

func (t *BilibiliTool) sendLoginNotification(channel, chatID, content string) {
	if t.notify == nil || channel == "" || chatID == "" || content == "" {
		return
	}
	notifyCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = t.notify(notifyCtx, channel, chatID, content)
}

func boolArg(args map[string]any, key string) bool {
	v, _ := args[key].(bool)
	return v
}
