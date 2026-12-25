package bus

import (
	"reflect"
	"testing"
)

func TestNormalizeInboundMessagePreservesReplyReference(t *testing.T) {
	t.Parallel()

	input := InboundMessage{
		Context: InboundContext{
			Channel:  "qq",
			ChatID:   "chat-1",
			SenderID: "user-1",
			ReplyReference: &ReplyReference{
				MessageID:  "quote-1",
				AuthorName: " 李四 ",
				Content:    " quoted text ",
				Images:     []string{"media://quoted-image"},
				Attachments: []ReplyAttachment{
					{Kind: "FILE", Name: "../明细.xlsx"},
				},
			},
		},
	}

	got := NormalizeInboundMessage(input)
	ref := got.Context.ReplyReference
	if ref == nil {
		t.Fatal("ReplyReference was dropped")
	}
	if ref.MessageID != "quote-1" || ref.AuthorName != "李四" {
		t.Fatalf("reference = %#v", ref)
	}
	if !reflect.DeepEqual(ref.Images, []string{"media://quoted-image"}) {
		t.Fatalf("images = %#v", ref.Images)
	}
	if len(ref.Attachments) != 1 || ref.Attachments[0].Kind != "file" ||
		ref.Attachments[0].Name != "../明细.xlsx" {
		t.Fatalf("attachments = %#v", ref.Attachments)
	}
	if got.Context.Channel != "qq" || got.Context.ChatID != "chat-1" {
		t.Fatalf("context = %#v", got.Context)
	}
}
