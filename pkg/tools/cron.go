package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/adhocore/gronx"
	"github.com/google/uuid"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/constants"
	"github.com/sipeed/picoclaw/pkg/cron"
	"github.com/sipeed/picoclaw/pkg/utils"
)

// JobExecutor is the interface for executing cron jobs through the agent
type JobExecutor interface {
	ProcessDirectWithChannel(ctx context.Context, content, sessionKey, channel, chatID string) (string, error)
	// PublishResponseIfNeeded sends response to the outbound bus only when the
	// agent did not already deliver content through the message tool in this round.
	PublishResponseIfNeeded(ctx context.Context, channel, chatID, sessionKey, response string)
}

// chatTypeJobExecutor is implemented by AgentLoop. Keeping it optional lets
// existing tests and embedders keep the legacy direct-only interface.
type chatTypeJobExecutor interface {
	ProcessDirectWithChannelType(
		ctx context.Context, content, sessionKey, channel, chatID, chatType string,
	) (string, error)
	PublishResponseIfNeededWithChatType(
		ctx context.Context, channel, chatID, chatType, sessionKey, response string,
	)
}

// CronTool provides scheduling capabilities for the agent
type CronTool struct {
	cronService           *cron.CronService
	executor              JobExecutor
	msgBus                *bus.MessageBus
	execTool              *ExecTool
	config                *config.Config
	allowCommand          bool
	execEnabled           bool
	execTimeout           time.Duration
	commandAllowedRemotes []string
}

// NewCronTool creates a new CronTool
// execTimeout: 0 means no timeout, >0 sets the timeout duration
func NewCronTool(
	cronService *cron.CronService, executor JobExecutor, msgBus *bus.MessageBus, workspace string, restrict bool,
	execTimeout time.Duration, config *config.Config,
) (*CronTool, error) {
	allowCommand := true
	execEnabled := true
	var commandAllowedRemotes []string
	if config != nil {
		allowCommand = config.Tools.Cron.AllowCommand
		execEnabled = config.Tools.Exec.Enabled
		commandAllowedRemotes = config.Tools.Cron.CommandAllowedRemotes
	}

	var execTool *ExecTool
	if execEnabled {
		var err error
		execTool, err = NewExecToolWithConfig(workspace, restrict, config)
		if err != nil {
			return nil, fmt.Errorf("unable to configure exec tool: %w", err)
		}
	}

	if execTool != nil {
		execTool.SetTimeout(execTimeout)
	}
	return &CronTool{
		cronService:           cronService,
		executor:              executor,
		msgBus:                msgBus,
		execTool:              execTool,
		config:                config,
		allowCommand:          allowCommand,
		execEnabled:           execEnabled,
		execTimeout:           execTimeout,
		commandAllowedRemotes: commandAllowedRemotes,
	}, nil
}

// Name returns the tool name
func (t *CronTool) Name() string {
	return "cron"
}

func normalizeCronChatType(chatType string) string {
	switch strings.ToLower(strings.TrimSpace(chatType)) {
	case "group":
		return "group"
	case "private", "direct":
		return "direct"
	case "public", "channel":
		return "channel"
	default:
		return ""
	}
}

// normalizeCronTarget strips session-scope prefixes such as "group:" before a
// target is persisted. QQ's Bot API expects the bare group_openid.
func normalizeCronTarget(channel, chatID string) string {
	chatID = strings.TrimSpace(chatID)
	if !strings.EqualFold(strings.TrimSpace(channel), "qq") {
		return chatID
	}
	lower := strings.ToLower(chatID)
	switch {
	case strings.HasPrefix(lower, "group:"):
		chatID = strings.TrimSpace(chatID[len("group:"):])
	case strings.HasPrefix(lower, "direct:"):
		chatID = strings.TrimSpace(chatID[len("direct:"):])
	}
	return chatID
}

func cronPolicyChatKind(channel, chatType string) string {
	switch normalizeCronChatType(chatType) {
	case "group":
		return "group"
	case "direct":
		return "private"
	case "channel":
		return "public"
	default:
		if constants.IsInternalChannel(channel) {
			return "private"
		}
		return "public"
	}
}

func (t *CronTool) validateCronTarget(channel, chatID, chatType string) *ToolResult {
	if t == nil || t.config == nil || !strings.EqualFold(channel, "qq") || chatType != "group" {
		return nil
	}
	bc := t.config.Channels.Get("qq")
	if bc == nil {
		bc = t.config.Channels.GetByType("qq")
	}
	if bc == nil {
		return nil
	}
	decoded, err := bc.GetDecoded()
	if err != nil {
		return ErrorResult(fmt.Sprintf("invalid QQ channel settings: %v", err))
	}
	settings, ok := decoded.(*config.QQSettings)
	if !ok || settings == nil {
		return nil
	}
	if !settings.IsGroupAllowed(chatID) {
		return ErrorResult("this QQ group is not in allowed_groups")
	}
	return nil
}

// Description returns the tool description
func (t *CronTool) Description() string {
	return `Schedule, inspect, and update reminders, tasks, or system commands. 
IMPORTANT: When user asks to be reminded or scheduled, you MUST call this tool. 
Use 'at_seconds' for one-time reminders (e.g., 'remind me in 10 minutes' → at_seconds=600). 
Use 'every_seconds' ONLY for recurring tasks (e.g., 'every 2 hours' → every_seconds=7200). 
Use 'cron_expr' for complex recurring schedules. 
Use 'command' to execute shell commands directly.
Set 'deliver=true' to publish the message directly instead of running an agent turn.`
}

// Parameters returns the tool parameters schema
func (t *CronTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"action": map[string]any{
				"type": "string",
				"enum": []string{
					"add", "list", "get", "update", "remove", "enable", "disable", "run_now", "history",
				},
				"description": "Action to perform. Use 'get' before editing and 'update' to change existing jobs without losing their payload. Use 'run_now' to trigger a job immediately and 'history' to inspect recent run records. Remote channels can only access jobs for the current channel/chat_id.",
			},
			"name": map[string]any{
				"type":        "string",
				"description": "Optional job display name for update or add.",
			},
			"message": map[string]any{
				"type":        "string",
				"description": "The reminder/task message to display when triggered. If 'command' is used, this describes what the command does.",
			},
			"command": map[string]any{
				"type":        "string",
				"description": "Optional: Shell command to execute directly (e.g., 'df -h'). If set, the agent will run this command and report output instead of just showing the message. For update, omit to preserve the command or pass an empty string to clear it.",
			},
			"command_confirm": map[string]any{
				"type":        "boolean",
				"description": "Optional explicit confirmation flag for scheduling a shell command. Command execution must also be enabled via tools.cron.allow_command.",
			},
			"deliver": map[string]any{
				"type":        "boolean",
				"description": "Optional: publish the message directly when due instead of running an agent turn.",
			},
			"at_seconds": map[string]any{
				"type":        "integer",
				"description": "One-time reminder: seconds from now when to trigger (e.g., 600 for 10 minutes later). Use this for one-time reminders like 'remind me in 10 minutes'.",
			},
			"at_time": map[string]any{
				"type":        "string",
				"description": "One-time reminder at an absolute RFC3339 timestamp in the future (e.g., '2026-06-01T09:00:00+08:00').",
			},
			"every_seconds": map[string]any{
				"type":        "integer",
				"description": "Recurring interval in seconds (e.g., 3600 for every hour). Use this ONLY for recurring tasks like 'every 2 hours' or 'daily reminder'.",
			},
			"cron_expr": map[string]any{
				"type":        "string",
				"description": "Cron expression for complex recurring schedules (e.g., '0 9 * * *' for daily at 9am). Use this for complex recurring schedules.",
			},
			"tz": map[string]any{
				"type":        "string",
				"description": "Optional IANA timezone for cron expressions (e.g., 'Asia/Shanghai', 'UTC').",
			},
			"include_disabled": map[string]any{
				"type":        "boolean",
				"description": "For action='list': include disabled jobs (default false).",
			},
			"job_id": map[string]any{
				"type":        "string",
				"description": "Job ID (for get/update/remove/enable/disable/run_now/history)",
			},
		},
		"required": []string{"action"},
	}
}

// Execute runs the tool with the given arguments
func (t *CronTool) Execute(ctx context.Context, args map[string]any) *ToolResult {
	action, ok := args["action"].(string)
	if !ok {
		return ErrorResult("action is required")
	}

	switch action {
	case "add":
		return t.addJob(ctx, args)
	case "list":
		return t.listJobs(ctx, args)
	case "get":
		return t.getJob(ctx, args)
	case "update":
		return t.updateJob(ctx, args)
	case "remove":
		return t.removeJob(ctx, args)
	case "enable":
		return t.enableJob(ctx, args, true)
	case "disable":
		return t.enableJob(ctx, args, false)
	case "run_now":
		return t.runJobNow(ctx, args)
	case "history":
		return t.jobHistory(ctx, args)
	default:
		return ErrorResult(fmt.Sprintf("unknown action: %s", action))
	}
}

func (t *CronTool) addJob(ctx context.Context, args map[string]any) *ToolResult {
	channel := ToolChannel(ctx)
	chatID := normalizeCronTarget(channel, ToolChatID(ctx))
	chatType := normalizeCronChatType(ToolChatKind(ctx))

	if channel == "" || chatID == "" {
		return ErrorResult("no session context (channel/chat_id not set). Use this tool in an active conversation.")
	}
	if errResult := t.validateCronTarget(channel, chatID, chatType); errResult != nil {
		return errResult
	}

	message, ok := args["message"].(string)
	if !ok || message == "" {
		return ErrorResult("message is required for add")
	}

	var schedule cron.CronSchedule

	// Check for at_time, at_seconds (one-time), every_seconds (recurring), or cron_expr
	atTimeStr, _, tzErr := optionalString(args, "at_time")
	if tzErr != nil {
		return tzErr
	}
	atTimeStr = strings.TrimSpace(atTimeStr)
	tzStr, _, tzErr := optionalString(args, "tz")
	if tzErr != nil {
		return tzErr
	}
	tzStr = strings.TrimSpace(tzStr)
	if tzStr != "" {
		if _, err := time.LoadLocation(tzStr); err != nil {
			return ErrorResult(fmt.Sprintf("invalid timezone %q: %v", tzStr, err))
		}
	}

	atSeconds, hasAt := args["at_seconds"].(float64)
	everySeconds, hasEvery := args["every_seconds"].(float64)
	cronExpr, hasCron := args["cron_expr"].(string)
	cronExpr = strings.TrimSpace(cronExpr)

	// Fix: type assertions return true for zero values, need additional validity checks
	// This prevents LLMs that fill unused optional parameters with defaults (0) from triggering wrong type
	hasAtTime := atTimeStr != ""
	hasAt = hasAt && atSeconds > 0
	hasEvery = hasEvery && everySeconds > 0
	hasCron = hasCron && cronExpr != ""

	// Priority: at_time > at_seconds > every_seconds > cron_expr
	if hasAtTime {
		atMS, errResult := parseFutureAtTime(atTimeStr)
		if errResult != nil {
			return errResult
		}
		schedule = cron.CronSchedule{
			Kind: "at",
			AtMS: &atMS,
			TZ:   tzStr,
		}
	} else if hasAt {
		atMS := time.Now().UnixMilli() + int64(atSeconds)*1000
		schedule = cron.CronSchedule{
			Kind: "at",
			AtMS: &atMS,
			TZ:   tzStr,
		}
	} else if hasEvery {
		everyMS := int64(everySeconds) * 1000
		schedule = cron.CronSchedule{
			Kind:    "every",
			EveryMS: &everyMS,
			TZ:      tzStr,
		}
	} else if hasCron {
		if !gronx.New().IsValid(cronExpr) {
			return ErrorResult(fmt.Sprintf("invalid cron_expr %q", cronExpr))
		}
		schedule = cron.CronSchedule{
			Kind: "cron",
			Expr: cronExpr,
			TZ:   tzStr,
		}
	} else {
		return ErrorResult("one of at_time, at_seconds, every_seconds, or cron_expr is required")
	}

	// GHSA-pv8c-p6jf-3fpp: command scheduling requires internal channel. When
	// allow_command is disabled, explicit confirmation is required as an override.
	// Non-command reminders remain open to all channels.
	command, _ := args["command"].(string)
	commandConfirm, _ := args["command_confirm"].(bool)
	if command != "" {
		if !t.execEnabled {
			return ErrorResult("command execution is disabled")
		}
		if !constants.IsInternalChannel(channel) && !isCommandAllowedRemote(channel, chatID, t.commandAllowedRemotes) {
			return ErrorResult(
				"scheduling command execution is restricted to internal channels or configured remote channels",
			)
		}
		if !t.allowCommand && !commandConfirm {
			return ErrorResult("command_confirm=true is required when allow_command is disabled")
		}
	}

	// Truncate message for job name (max 30 chars)
	messagePreview := utils.Truncate(message, 30)

	payload := cron.CronPayload{
		Kind:     "agent_turn",
		Message:  message,
		Channel:  channel,
		To:       chatID,
		ChatType: chatType,
	}
	// Command jobs always use command mode, regardless of the deliver flag.
	if command != "" {
		payload.Command = command
		payload.Deliver = false
	} else if deliver, _ := args["deliver"].(bool); deliver {
		payload.Deliver = true
	}

	job, err := t.cronService.AddJobWithPayload(messagePreview, schedule, payload)
	if err != nil {
		return ErrorResult(fmt.Sprintf("Error adding job: %v", err))
	}

	return SilentResult(fmt.Sprintf("Cron job added: %s (id: %s)", job.Name, job.ID))
}

func (t *CronTool) listJobs(ctx context.Context, args map[string]any) *ToolResult {
	includeDisabled, _, errResult := optionalBool(args, "include_disabled")
	if errResult != nil {
		return errResult
	}
	jobs := t.cronService.ListJobs(includeDisabled)

	var accessibleJobs []cron.CronJob
	for _, job := range jobs {
		if t.canAccessJob(ctx, &job) {
			accessibleJobs = append(accessibleJobs, job)
		}
	}
	jobs = accessibleJobs

	if len(jobs) == 0 {
		return SilentResult("No scheduled jobs")
	}

	var result strings.Builder
	result.WriteString("Scheduled jobs:\n")
	for _, j := range jobs {
		var scheduleInfo string
		if j.Schedule.Kind == "every" && j.Schedule.EveryMS != nil {
			scheduleInfo = fmt.Sprintf("every %ds", *j.Schedule.EveryMS/1000)
		} else if j.Schedule.Kind == "cron" {
			scheduleInfo = j.Schedule.Expr
			if j.Schedule.TZ != "" {
				scheduleInfo += " tz=" + j.Schedule.TZ
			}
		} else if j.Schedule.Kind == "at" {
			scheduleInfo = "one-time"
		} else {
			scheduleInfo = "unknown"
		}
		if !j.Enabled {
			scheduleInfo += ", disabled"
		}
		result.WriteString(fmt.Sprintf("- %s (id: %s, %s)\n", j.Name, j.ID, scheduleInfo))
	}

	return SilentResult(result.String())
}

func (t *CronTool) runJobNow(ctx context.Context, args map[string]any) *ToolResult {
	jobID, errResult := requiredCronJobID(args, "run_now")
	if errResult != nil {
		return errResult
	}

	job, ok := t.cronService.GetJob(jobID)
	if !ok {
		return ErrorResult(fmt.Sprintf("Job %s not found", jobID))
	}
	if !t.canAccessJob(ctx, job) {
		return ErrorResult(fmt.Sprintf("Job %s is not accessible from this channel", jobID))
	}

	updated, err := t.cronService.RunJobNow(ctx, jobID)
	if err != nil {
		return ErrorResult(fmt.Sprintf("Error running job %s: %v", jobID, err))
	}
	return SilentResult(fmt.Sprintf("Cron job executed:\n%s", formatCronJobJSON(updated)))
}

func (t *CronTool) jobHistory(ctx context.Context, args map[string]any) *ToolResult {
	jobID, errResult := requiredCronJobID(args, "history")
	if errResult != nil {
		return errResult
	}

	job, ok := t.cronService.GetJob(jobID)
	if !ok {
		return ErrorResult(fmt.Sprintf("Job %s not found", jobID))
	}
	if !t.canAccessJob(ctx, job) {
		return ErrorResult(fmt.Sprintf("Job %s is not accessible from this channel", jobID))
	}

	if len(job.State.History) == 0 {
		return SilentResult(fmt.Sprintf("No execution history for job %s", jobID))
	}
	data, err := json.Marshal(job.State.History)
	if err != nil {
		return ErrorResult(fmt.Sprintf("Error encoding job history: %v", err))
	}
	return SilentResult(string(data))
}

func (t *CronTool) getJob(ctx context.Context, args map[string]any) *ToolResult {
	jobID, errResult := requiredCronJobID(args, "get")
	if errResult != nil {
		return errResult
	}

	job, ok := t.cronService.GetJob(jobID)
	if !ok {
		return ErrorResult(fmt.Sprintf("Job %s not found", jobID))
	}
	if !t.canAccessJob(ctx, job) {
		return ErrorResult(fmt.Sprintf("Job %s is not accessible from this channel", jobID))
	}

	return SilentResult(formatCronJobJSON(job))
}

func (t *CronTool) updateJob(ctx context.Context, args map[string]any) *ToolResult {
	jobID, errResult := requiredCronJobID(args, "update")
	if errResult != nil {
		return errResult
	}

	job, ok := t.cronService.GetJob(jobID)
	if !ok {
		return ErrorResult(fmt.Sprintf("Job %s not found", jobID))
	}
	if !t.canAccessJob(ctx, job) {
		return ErrorResult(fmt.Sprintf("Job %s is not accessible from this channel", jobID))
	}

	patches := 0

	name, namePresent, nameErr := optionalNonEmptyString(args, "name")
	if nameErr != nil {
		return nameErr
	}
	if namePresent {
		job.Name = name
		patches++
	}

	message, messagePresent, messageErr := optionalNonEmptyString(args, "message")
	if messageErr != nil {
		return messageErr
	}
	if messagePresent {
		job.Payload.Message = message
		patches++
	}

	tz, tzPresent, errResult := optionalString(args, "tz")
	if errResult != nil {
		return errResult
	}
	tz = strings.TrimSpace(tz)
	if tzPresent && tz != "" {
		if _, err := time.LoadLocation(tz); err != nil {
			return ErrorResult(fmt.Sprintf("invalid timezone %q: %v", tz, err))
		}
	}

	schedule, hasSchedule, errResult := schedulePatch(args)
	if errResult != nil {
		return errResult
	}
	if hasSchedule {
		if tzPresent {
			schedule.TZ = tz
		}
		job.Schedule = schedule
		job.DeleteAfterRun = schedule.Kind == "at"
		patches++
	} else if tzPresent {
		job.Schedule.TZ = tz
		patches++
	}

	command, commandPresent, errResult := optionalString(args, "command")
	if errResult != nil {
		return errResult
	}
	if commandPresent {
		if errResult := t.validateCommandMutation(ctx, args); errResult != nil {
			return errResult
		}
		job.Payload.Command = command
		patches++
	}

	deliver, deliverPresent, deliverErr := optionalBool(args, "deliver")
	if deliverErr != nil {
		return deliverErr
	}
	if deliverPresent {
		job.Payload.Deliver = deliver
		patches++
	}
	if job.Payload.Command != "" {
		job.Payload.Deliver = false
	}

	if patches == 0 {
		return ErrorResult("at least one update field is required")
	}

	if err := t.cronService.UpdateJob(job); err != nil {
		return ErrorResult(fmt.Sprintf("Error updating job: %v", err))
	}

	updated, _ := t.cronService.GetJob(jobID)
	return SilentResult(fmt.Sprintf("Cron job updated:\n%s", formatCronJobJSON(updated)))
}

func (t *CronTool) removeJob(ctx context.Context, args map[string]any) *ToolResult {
	jobID, ok := args["job_id"].(string)
	if !ok || jobID == "" {
		return ErrorResult("job_id is required for remove")
	}

	job, ok := t.cronService.GetJob(jobID)
	if !ok {
		return ErrorResult(fmt.Sprintf("Job %s not found", jobID))
	}
	if !t.canAccessJob(ctx, job) {
		return ErrorResult(fmt.Sprintf("Job %s is not accessible from this channel", jobID))
	}

	if t.cronService.RemoveJob(jobID) {
		return SilentResult(fmt.Sprintf("Cron job removed: %s", jobID))
	}
	return ErrorResult(fmt.Sprintf("Job %s not found", jobID))
}

func requiredCronJobID(args map[string]any, action string) (string, *ToolResult) {
	jobID, ok := args["job_id"].(string)
	if !ok || jobID == "" {
		return "", ErrorResult(fmt.Sprintf("job_id is required for %s", action))
	}
	return jobID, nil
}

func optionalNonEmptyString(args map[string]any, key string) (string, bool, *ToolResult) {
	_, present := args[key]
	if !present {
		return "", false, nil
	}
	text, _, errResult := optionalString(args, key)
	if errResult != nil {
		return "", false, errResult
	}
	if strings.TrimSpace(text) == "" {
		return "", false, ErrorResult(fmt.Sprintf("%s cannot be empty", key))
	}
	return text, true, nil
}

func optionalString(args map[string]any, key string) (string, bool, *ToolResult) {
	value, present := args[key]
	if !present {
		return "", false, nil
	}
	text, ok := value.(string)
	if !ok {
		return "", false, ErrorResult(fmt.Sprintf("%s must be a string", key))
	}
	return text, true, nil
}

func optionalBool(args map[string]any, key string) (bool, bool, *ToolResult) {
	value, present := args[key]
	if !present {
		return false, false, nil
	}
	flag, ok := value.(bool)
	if !ok {
		return false, false, ErrorResult(fmt.Sprintf("%s must be a boolean", key))
	}
	return flag, true, nil
}

func parseFutureAtTime(raw string) (int64, *ToolResult) {
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return 0, ErrorResult(fmt.Sprintf("at_time must be a valid RFC3339 timestamp: %v", err))
	}
	atMS := parsed.UnixMilli()
	if atMS <= time.Now().UnixMilli() {
		return 0, ErrorResult("at_time must be in the future")
	}
	return atMS, nil
}

func schedulePatch(args map[string]any) (cron.CronSchedule, bool, *ToolResult) {
	var schedule cron.CronSchedule
	patches := 0

	if _, present := args["at_time"]; present {
		atTimeStr, ok := args["at_time"].(string)
		if !ok {
			return cron.CronSchedule{}, false, ErrorResult("at_time must be a string")
		}
		atTimeStr = strings.TrimSpace(atTimeStr)
		if atTimeStr == "" {
			return cron.CronSchedule{}, false, ErrorResult("at_time cannot be empty")
		}
		atMS, errResult := parseFutureAtTime(atTimeStr)
		if errResult != nil {
			return cron.CronSchedule{}, false, errResult
		}
		schedule = cron.CronSchedule{Kind: "at", AtMS: &atMS}
		patches++
	}

	if _, present := args["at_seconds"]; present {
		seconds, errResult := positiveSeconds(args, "at_seconds")
		if errResult != nil {
			return cron.CronSchedule{}, false, errResult
		}
		atMS := time.Now().UnixMilli() + seconds*1000
		schedule = cron.CronSchedule{Kind: "at", AtMS: &atMS}
		patches++
	}

	if _, present := args["every_seconds"]; present {
		seconds, errResult := positiveSeconds(args, "every_seconds")
		if errResult != nil {
			return cron.CronSchedule{}, false, errResult
		}
		everyMS := seconds * 1000
		schedule = cron.CronSchedule{Kind: "every", EveryMS: &everyMS}
		patches++
	}

	if _, present := args["cron_expr"]; present {
		cronExpr, ok := args["cron_expr"].(string)
		if !ok {
			return cron.CronSchedule{}, false, ErrorResult("cron_expr must be a string")
		}
		cronExpr = strings.TrimSpace(cronExpr)
		if cronExpr == "" {
			return cron.CronSchedule{}, false, ErrorResult("cron_expr cannot be empty")
		}
		if !gronx.New().IsValid(cronExpr) {
			return cron.CronSchedule{}, false, ErrorResult(fmt.Sprintf("invalid cron_expr %q", cronExpr))
		}
		schedule = cron.CronSchedule{Kind: "cron", Expr: cronExpr}
		patches++
	}

	if patches > 1 {
		return cron.CronSchedule{}, false, ErrorResult(
			"only one of at_time, at_seconds, every_seconds, or cron_expr can be set",
		)
	}
	return schedule, patches == 1, nil
}

func positiveSeconds(args map[string]any, key string) (int64, *ToolResult) {
	value := args[key]
	var seconds int64
	switch v := value.(type) {
	case float64:
		if v != float64(int64(v)) {
			return 0, ErrorResult(fmt.Sprintf("%s must be a positive integer", key))
		}
		seconds = int64(v)
	case int:
		seconds = int64(v)
	case int64:
		seconds = v
	default:
		return 0, ErrorResult(fmt.Sprintf("%s must be a positive integer", key))
	}
	if seconds <= 0 {
		return 0, ErrorResult(fmt.Sprintf("%s must be a positive integer", key))
	}
	return seconds, nil
}

func (t *CronTool) validateCommandMutation(ctx context.Context, args map[string]any) *ToolResult {
	channel := ToolChannel(ctx)
	chatID := ToolChatID(ctx)
	if !t.execEnabled {
		return ErrorResult("command execution is disabled")
	}
	if !constants.IsInternalChannel(channel) && !isCommandAllowedRemote(channel, chatID, t.commandAllowedRemotes) {
		return ErrorResult(
			"updating command execution is restricted to internal channels or configured remote channels",
		)
	}
	commandConfirm, _ := args["command_confirm"].(bool)
	if !t.allowCommand && !commandConfirm {
		return ErrorResult("command_confirm=true is required when allow_command is disabled")
	}
	return nil
}

func isCommandAllowedRemote(channel, chatID string, allowed []string) bool {
	if channel == "" {
		return false
	}

	target := channel
	if chatID != "" {
		target = channel + ":" + chatID
	}

	for _, entry := range allowed {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if entry == "*" || entry == channel || entry == target {
			return true
		}
	}

	return false
}

func (t *CronTool) canAccessJob(ctx context.Context, job *cron.CronJob) bool {
	channel := ToolChannel(ctx)
	if constants.IsInternalChannel(channel) {
		return true
	}

	chatID := normalizeCronTarget(channel, ToolChatID(ctx))
	if channel == "" || chatID == "" {
		return false
	}
	jobChatID := normalizeCronTarget(job.Payload.Channel, job.Payload.To)
	if job.Payload.Channel != channel || jobChatID != chatID {
		return false
	}
	if job.Payload.Command != "" {
		return isCommandAllowedRemote(channel, chatID, t.commandAllowedRemotes)
	}
	return true
}

func formatCronJobJSON(job *cron.CronJob) string {
	data, err := json.Marshal(job)
	if err != nil {
		return fmt.Sprintf("%+v", *job)
	}
	return string(data)
}

func (t *CronTool) enableJob(ctx context.Context, args map[string]any, enable bool) *ToolResult {
	jobID, ok := args["job_id"].(string)
	if !ok || jobID == "" {
		return ErrorResult("job_id is required for enable/disable")
	}

	job, ok := t.cronService.GetJob(jobID)
	if !ok {
		return ErrorResult(fmt.Sprintf("Job %s not found", jobID))
	}
	if !t.canAccessJob(ctx, job) {
		return ErrorResult(fmt.Sprintf("Job %s is not accessible from this channel", jobID))
	}

	updatedJob := t.cronService.EnableJob(jobID, enable)
	if updatedJob == nil {
		return ErrorResult(fmt.Sprintf("Job %s not found", jobID))
	}

	status := "enabled"
	if !enable {
		status = "disabled"
	}
	return SilentResult(fmt.Sprintf("Cron job '%s' %s", updatedJob.Name, status))
}

func cronOutboundContext(channel, chatID, chatType string) bus.InboundContext {
	ctx := bus.NewOutboundContext(channel, chatID, "")
	if normalized := normalizeCronChatType(chatType); normalized != "" {
		ctx.ChatType = normalized
	}
	return ctx
}

// ExecuteJob executes a cron job through the agent, a shell command, or a
// direct delivery. The returned error is persisted in the job state.
func (t *CronTool) ExecuteJob(ctx context.Context, job *cron.CronJob) (string, error) {
	channel := strings.TrimSpace(job.Payload.Channel)
	chatID := normalizeCronTarget(channel, job.Payload.To)
	chatType := normalizeCronChatType(job.Payload.ChatType)
	if channel == "" || chatID == "" {
		return "", fmt.Errorf("job has no delivery target (channel/to)")
	}

	// Execute command if present. Command mode takes precedence over deliver.
	if job.Payload.Command != "" {
		if !t.execEnabled || t.execTool == nil {
			output := "Error executing scheduled command: command execution is disabled"
			pubCtx, pubCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer pubCancel()
			_ = t.msgBus.PublishOutbound(pubCtx, bus.OutboundMessage{
				Context: cronOutboundContext(channel, chatID, chatType),
				Content: output,
			})
			return "", fmt.Errorf("command execution is disabled")
		}

		args := map[string]any{
			"action":  "run",
			"command": job.Payload.Command,
		}

		execCtx := WithToolContext(ctx, channel, chatID)
		execCtx = WithToolChatKind(execCtx, cronPolicyChatKind(job.Payload.Channel, job.Payload.ChatType))
		result := t.execTool.Execute(execCtx, args)
		var output string
		if result.IsError {
			output = fmt.Sprintf("Error executing scheduled command: %s", result.ForLLM)
		} else {
			output = fmt.Sprintf("Scheduled command '%s' executed:\n%s", job.Payload.Command, result.ForLLM)
		}

		pubCtx, pubCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer pubCancel()
		if err := t.msgBus.PublishOutbound(pubCtx, bus.OutboundMessage{
			Context: cronOutboundContext(channel, chatID, chatType),
			Content: output,
		}); err != nil {
			return "", fmt.Errorf("publish scheduled command result: %w", err)
		}
		if result.IsError {
			return "", fmt.Errorf("scheduled command failed: %s", result.ForLLM)
		}
		return "ok", nil
	}

	if job.Payload.Deliver {
		if strings.TrimSpace(job.Payload.Message) == "" {
			return "", fmt.Errorf("deliver job has an empty message")
		}
		pubCtx, pubCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer pubCancel()
		if err := t.msgBus.PublishOutbound(pubCtx, bus.OutboundMessage{
			Context: cronOutboundContext(channel, chatID, chatType),
			Content: job.Payload.Message,
		}); err != nil {
			return "", fmt.Errorf("deliver scheduled message: %w", err)
		}
		return "ok", nil
	}

	sessionKey := fmt.Sprintf("agent:cron-%s-%s", job.ID, uuid.New().String())

	ctx = context.WithoutCancel(ctx)
	if t.execTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, t.execTimeout)
		defer cancel()
	}

	// Call agent with the job message
	typedExecutor, hasChatType := t.executor.(chatTypeJobExecutor)
	var (
		response string
		err      error
	)
	if hasChatType {
		response, err = typedExecutor.ProcessDirectWithChannelType(
			ctx,
			job.Payload.Message,
			sessionKey,
			channel,
			chatID,
			chatType,
		)
	} else {
		response, err = t.executor.ProcessDirectWithChannel(
			ctx,
			job.Payload.Message,
			sessionKey,
			channel,
			chatID,
		)
	}
	if err != nil {
		return "", err
	}

	if response != "" {
		if hasChatType {
			typedExecutor.PublishResponseIfNeededWithChatType(
				ctx, channel, chatID, chatType, sessionKey, response,
			)
		} else {
			t.executor.PublishResponseIfNeeded(ctx, channel, chatID, sessionKey, response)
		}
	}
	return "ok", nil
}
