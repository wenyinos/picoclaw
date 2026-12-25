package telegram

import (
	"context"
	"testing"
	"time"

	"github.com/mymmrac/telego"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sipeed/picoclaw/pkg/grouphistory"
)

func TestHandleMessage_GroupEarlyReturnCapturesHistoryAndForumTopic(t *testing.T) {
	store, err := grouphistory.Open(grouphistory.Options{Root: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	grouphistory.SetDefault(store)
	t.Cleanup(func() { grouphistory.SetDefault(nil) })

	ch, msgBus := newGroupMentionOnlyChannel(t, "testbot")
	defer msgBus.Close()
	ch.SetOwner(ch)

	// Non-forum group message without mention: must be archived but not published.
	plainMsg := &telego.Message{
		MessageID: 42,
		Text:      "background chat",
		Chat:      telego.Chat{ID: -100111, Type: "group"},
		From:      &telego.User{ID: 7, FirstName: "Alice"},
		ReplyToMessage: &telego.Message{
			MessageID: 41,
		},
	}
	require.NoError(t, ch.handleMessage(context.Background(), plainMsg))

	// Forum topic message without mention: must preserve compositeChatID, TopicID, and ReplyToMessageID.
	forumMsg := &telego.Message{
		MessageID:       90,
		MessageThreadID: 77,
		Text:            "topic chatter",
		Chat:            telego.Chat{ID: -100222, Type: "supergroup", IsForum: true},
		From:            &telego.User{ID: 9, FirstName: "Bob"},
		ReplyToMessage: &telego.Message{
			MessageID: 88,
		},
	}
	require.NoError(t, ch.handleMessage(context.Background(), forumMsg))

	select {
	case unexpected := <-msgBus.InboundChan():
		t.Fatalf("early-return group messages must not publish to bus: %+v", unexpected)
	case <-time.After(50 * time.Millisecond):
	}

	plainRes, err := store.Query("telegram", "", "-100111", grouphistory.Query{Kind: "messages", Limit: 10})
	require.NoError(t, err)
	require.Len(t, plainRes.Messages, 1)
	assert.Equal(t, "42", plainRes.Messages[0].MessageID)
	assert.Equal(t, "7", plainRes.Messages[0].SenderID)
	assert.Equal(t, "background chat", plainRes.Messages[0].Text)
	assert.Equal(t, "41", plainRes.Messages[0].ReplyTo)
	assert.Empty(t, plainRes.Messages[0].ThreadID)

	forumRes, err := store.Query("telegram", "", "-100222/77", grouphistory.Query{Kind: "messages", Limit: 10})
	require.NoError(t, err)
	require.Len(t, forumRes.Messages, 1)
	assert.Equal(t, "90", forumRes.Messages[0].MessageID)
	assert.Equal(t, "9", forumRes.Messages[0].SenderID)
	assert.Equal(t, "topic chatter", forumRes.Messages[0].Text)
	assert.Equal(t, "77", forumRes.Messages[0].ThreadID)
	assert.Equal(t, "88", forumRes.Messages[0].ReplyTo)
}
