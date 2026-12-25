package telegram

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/mymmrac/telego"
	ta "github.com/mymmrac/telego/telegoapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
)

func newApprovalTestChannel(
	t *testing.T,
	caller *stubCaller,
	msgBus *bus.MessageBus,
	bc *config.Channel,
	tgCfg *config.TelegramSettings,
) *TelegramChannel {
	t.Helper()

	bot, err := telego.NewBot(testToken,
		telego.WithAPICaller(caller),
		telego.WithRequestConstructor(&stubConstructor{}),
		telego.WithDiscardLogger(),
	)
	require.NoError(t, err)

	base := channels.NewBaseChannel("telegram", tgCfg, msgBus, telegramBaseAllowFrom(bc, tgCfg),
		channels.WithMaxMessageLength(4000),
	)
	base.SetRunning(true)

	ch := &TelegramChannel{
		BaseChannel: base,
		bot:         bot,
		bc:          bc,
		tgCfg:       tgCfg,
		progress:    channels.NewToolFeedbackAnimator(nil),
	}
	ch.SetOwner(ch)
	return ch
}

func TestParseApprovalCallbackData(t *testing.T) {
	tests := []struct {
		name       string
		data       string
		wantID     string
		wantAction string
		wantOK     bool
	}{
		{name: "approve", data: "approval:abc-123:approve", wantID: "abc-123", wantAction: "approve", wantOK: true},
		{name: "reject", data: "approval:abc-123:reject", wantID: "abc-123", wantAction: "reject", wantOK: true},
		{name: "id with colon", data: "approval:ns:id:approve", wantID: "ns:id", wantAction: "approve", wantOK: true},
		{name: "wrong prefix", data: "menu:abc:approve", wantOK: false},
		{name: "missing action", data: "approval:abc", wantOK: false},
		{name: "empty id", data: "approval::approve", wantOK: false},
		{name: "invalid action", data: "approval:abc:maybe", wantOK: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			id, action, ok := parseApprovalCallbackData(tc.data)
			assert.Equal(t, tc.wantOK, ok)
			assert.Equal(t, tc.wantID, id)
			assert.Equal(t, tc.wantAction, action)
		})
	}
}

func TestSendApproval_SendsPlainTextAndButtonsForForumTopic(t *testing.T) {
	var sentPayload struct {
		ChatID          telego.ChatID               `json:"chat_id"`
		MessageThreadID int                         `json:"message_thread_id"`
		Text            string                      `json:"text"`
		ParseMode       string                      `json:"parse_mode"`
		ReplyMarkup     telego.InlineKeyboardMarkup `json:"reply_markup"`
	}
	caller := &stubCaller{
		callFn: func(_ context.Context, url string, data *ta.RequestData) (*ta.Response, error) {
			require.Contains(t, url, "sendMessage")
			require.NoError(t, json.Unmarshal(data.BodyRaw, &sentPayload))
			return successResponseWithMessageID(t, 321), nil
		},
	}

	ch := newTestChannel(t, caller)
	msgID, err := ch.SendApproval(
		context.Background(),
		"-100999/45",
		"42",
		"ap-1",
		"shell_exec",
		"run <script> & verify",
	)
	require.NoError(t, err)
	assert.Equal(t, "321", msgID)
	assert.Equal(t, int64(-100999), sentPayload.ChatID.ID)
	assert.Equal(t, 45, sentPayload.MessageThreadID)
	assert.Empty(t, sentPayload.ParseMode)
	assert.Contains(t, sentPayload.Text, "shell_exec")
	assert.Contains(t, sentPayload.Text, "run <script> & verify")

	require.Len(t, sentPayload.ReplyMarkup.InlineKeyboard, 1)
	require.Len(t, sentPayload.ReplyMarkup.InlineKeyboard[0], 2)
	assert.Equal(t, "approval:ap-1:approve", sentPayload.ReplyMarkup.InlineKeyboard[0][0].CallbackData)
	assert.Equal(t, "approval:ap-1:reject", sentPayload.ReplyMarkup.InlineKeyboard[0][1].CallbackData)
	assert.True(t, ch.approvals.Match("ap-1", "42"))

	ch.ClearApproval("ap-1")
	assert.False(t, ch.approvals.Match("ap-1", "42"))
}

func TestSendApproval_RejectsCallbackDataOver64Bytes(t *testing.T) {
	caller := &stubCaller{
		callFn: func(context.Context, string, *ta.RequestData) (*ta.Response, error) {
			t.Fatal("should not call Telegram API")
			return nil, nil
		},
	}
	ch := newTestChannel(t, caller)
	tooLongID := strings.Repeat("x", 50)
	_, err := ch.SendApproval(context.Background(), "123", "42", tooLongID, "tool", "sum")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "64")
}

func TestHandleApprovalCallback_ReadOnlyDMCheckDoesNotSendPairingCode(t *testing.T) {
	var answers []telego.AnswerCallbackQueryParams
	caller := &stubCaller{
		callFn: func(_ context.Context, url string, data *ta.RequestData) (*ta.Response, error) {
			if strings.Contains(url, "sendMessage") {
				t.Fatalf("read-only DM check must not call sendMessage (pairing reply): %s", string(data.BodyRaw))
			}
			if strings.Contains(url, "editMessageText") {
				t.Fatalf("rejected DM callback must not edit message")
			}
			if strings.Contains(url, "answerCallbackQuery") {
				var req telego.AnswerCallbackQueryParams
				require.NoError(t, json.Unmarshal(data.BodyRaw, &req))
				answers = append(answers, req)
				return &ta.Response{Ok: true, Result: []byte(`true`)}, nil
			}
			return &ta.Response{Ok: true, Result: []byte(`true`)}, nil
		},
	}

	msgBus := bus.NewMessageBus()
	defer msgBus.Close()
	bc := &config.Channel{Type: config.ChannelTelegram, Enabled: true}
	tgCfg := &config.TelegramSettings{DMAllowFrom: config.FlexibleStringSlice{"100"}}
	ch := newApprovalTestChannel(t, caller, msgBus, bc, tgCfg)
	ch.SetPairingConfig("telegram", config.DMPolicyPairing, channels.NewPairingStore(t.TempDir()))
	ch.approvals.Store("ap-dm", "999", 0)

	err := ch.handleApprovalCallback(context.Background(), &telego.CallbackQuery{
		ID:   "q-dm",
		From: telego.User{ID: 999, FirstName: "Stranger"},
		Data: "approval:ap-dm:approve",
		Message: &telego.Message{
			MessageID: 10,
			Chat:      telego.Chat{ID: 999, Type: "private"},
		},
	})
	require.NoError(t, err)
	require.Len(t, answers, 1)
	assert.True(t, answers[0].ShowAlert)
	assert.True(t, ch.approvals.Match("ap-dm", "999"))

	select {
	case msg := <-msgBus.InboundChan():
		t.Fatalf("unexpected inbound message: %+v", msg)
	default:
	}
}

func TestHandleApprovalCallback_NonRequesterDoesNotConsumeAndDoubleClickBlocked(t *testing.T) {
	var answers []telego.AnswerCallbackQueryParams
	var edits []telego.EditMessageTextParams

	caller := &stubCaller{
		callFn: func(_ context.Context, url string, data *ta.RequestData) (*ta.Response, error) {
			switch {
			case strings.Contains(url, "answerCallbackQuery"):
				var req telego.AnswerCallbackQueryParams
				require.NoError(t, json.Unmarshal(data.BodyRaw, &req))
				answers = append(answers, req)
				return &ta.Response{Ok: true, Result: []byte(`true`)}, nil
			case strings.Contains(url, "editMessageText"):
				var req telego.EditMessageTextParams
				require.NoError(t, json.Unmarshal(data.BodyRaw, &req))
				edits = append(edits, req)
				return successResponseWithMessageID(t, 88), nil
			default:
				t.Fatalf("unexpected API call: %s", url)
				return nil, nil
			}
		},
	}

	msgBus := bus.NewMessageBus()
	defer msgBus.Close()
	bc := &config.Channel{Type: config.ChannelTelegram, Enabled: true}
	tgCfg := &config.TelegramSettings{
		// Ensure CommandAllowFrom does not block approval buttons.
		CommandAllowFrom: config.FlexibleStringSlice{"99999"},
	}
	ch := newApprovalTestChannel(t, caller, msgBus, bc, tgCfg)
	ch.approvals.Store("ap-forum", "42", 0)

	forumMsg := &telego.Message{
		MessageID:       88,
		MessageThreadID: 77,
		Text:            "Approval required\nTool: bash",
		Chat:            telego.Chat{ID: -100555, Type: "supergroup", IsForum: true},
	}

	// Non-requester click must alert and leave entry intact.
	require.NoError(t, ch.handleApprovalCallback(context.Background(), &telego.CallbackQuery{
		ID:      "q-other",
		From:    telego.User{ID: 7, FirstName: "Other"},
		Data:    "approval:ap-forum:approve",
		Message: forumMsg,
	}))
	require.Len(t, answers, 1)
	assert.True(t, answers[0].ShowAlert)
	assert.Empty(t, edits)
	assert.True(t, ch.approvals.Match("ap-forum", "42"))

	// Requester click succeeds, edits message with empty keyboard, publishes direct inbound.
	require.NoError(t, ch.handleApprovalCallback(context.Background(), &telego.CallbackQuery{
		ID:      "q-owner-1",
		From:    telego.User{ID: 42, FirstName: "Owner", Username: "owner"},
		Data:    "approval:ap-forum:reject",
		Message: forumMsg,
	}))
	require.Len(t, answers, 2)
	assert.False(t, answers[1].ShowAlert)
	require.Len(t, edits, 1)
	assert.Equal(t, int64(-100555), edits[0].ChatID.ID)
	assert.Equal(t, 88, edits[0].MessageID)
	require.NotNil(t, edits[0].ReplyMarkup)
	assert.Empty(t, edits[0].ReplyMarkup.InlineKeyboard)
	assert.Contains(t, edits[0].Text, "Rejected")

	select {
	case inbound := <-msgBus.InboundChan():
		assert.Equal(t, "/approval ap-forum reject", inbound.Content)
		assert.Equal(t, "telegram", inbound.Channel)
		assert.Equal(t, "-100555/77", inbound.ChatID)
		assert.Equal(t, "77", inbound.Context.TopicID)
		assert.Equal(t, "group", inbound.Context.ChatType)
		assert.Equal(t, "42", inbound.SenderID)
		assert.Equal(t, "88", inbound.MessageID)
		assert.True(t, inbound.Context.Mentioned)
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for approval inbound message")
	}

	// Double-click by requester must be blocked without a second edit or inbound.
	require.NoError(t, ch.handleApprovalCallback(context.Background(), &telego.CallbackQuery{
		ID:      "q-owner-2",
		From:    telego.User{ID: 42, FirstName: "Owner"},
		Data:    "approval:ap-forum:reject",
		Message: forumMsg,
	}))
	require.Len(t, answers, 3)
	assert.True(t, answers[2].ShowAlert)
	require.Len(t, edits, 1)

	select {
	case msg := <-msgBus.InboundChan():
		t.Fatalf("unexpected duplicate inbound message: %+v", msg)
	default:
	}
}

func TestHandleApprovalCallback_IgnoresNonApprovalPrefix(t *testing.T) {
	caller := &stubCaller{
		callFn: func(context.Context, string, *ta.RequestData) (*ta.Response, error) {
			t.Fatal("non-approval callback must be ignored")
			return nil, nil
		},
	}
	ch := newTestChannel(t, caller)
	require.NoError(t, ch.handleApprovalCallback(context.Background(), &telego.CallbackQuery{
		ID:   "q-other-prefix",
		From: telego.User{ID: 42},
		Data: "other:payload",
	}))
}
