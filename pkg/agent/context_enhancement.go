package agent

import (
	"strings"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/commands"
)

// applyContextEnhancement prepends a source block and scene guidance to a
// normal user message. It is opt-in per channel and never runs for commands.
func (al *AgentLoop) applyContextEnhancement(msg bus.InboundMessage) bus.InboundMessage {
	if al == nil || al.cfg == nil {
		return msg
	}
	if commands.HasCommandPrefix(msg.Content) {
		return msg
	}
	bc := al.cfg.Channels.Get(msg.Channel)
	if bc == nil || bc.ContextEnhancement == nil {
		return msg
	}
	scene := bc.ContextEnhancement.Scene(msg.Context.ChatType)
	if !scene.Enabled {
		return msg
	}
	fields := scene.Fields
	if len(fields) == 0 {
		fields = []string{"senderId"}
	}
	values := map[string]string{
		"channel":          msg.Channel,
		"conversationType": msg.Context.ChatType,
		"senderId":         msg.SenderID,
		"senderName":       firstNonEmpty(msg.Sender.DisplayName, msg.Sender.Username),
		"chatId":           msg.ChatID,
		"threadId":         msg.Context.TopicID,
	}
	var block strings.Builder
	wrote := false
	for _, field := range fields {
		value := strings.TrimSpace(values[field])
		if value == "" {
			continue
		}
		if !wrote {
			block.WriteString("<im_source>\n")
			wrote = true
		}
		block.WriteString(field)
		block.WriteString(": ")
		block.WriteString(sanitizeSourceValue(value))
		block.WriteByte('\n')
	}
	if !wrote {
		return msg
	}
	block.WriteString("</im_source>")
	prompt := strings.TrimSpace(scene.Prompt)
	if prompt != "" {
		block.WriteString("\n<im_source_guidance>\n")
		block.WriteString(prompt)
		block.WriteString("\n</im_source_guidance>")
	}
	if strings.TrimSpace(msg.Content) == "" {
		msg.Content = block.String()
	} else {
		msg.Content = block.String() + "\n\n" + msg.Content
	}
	return msg
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func sanitizeSourceValue(value string) string {
	value = strings.ReplaceAll(value, "<", "‹")
	value = strings.ReplaceAll(value, ">", "›")
	return value
}
