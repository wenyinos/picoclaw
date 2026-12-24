package email

import (
	"context"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/identity"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/media"
)

const (
	defaultPollInterval       = 30 * time.Second
	defaultIMAPPlainPort      = 143
	defaultIMAPTLSLLPort      = 993
	defaultSMTPPlainPort      = 25
	defaultSMTPSslPort        = 465
	defaultMaxAttachmentBytes = 10 << 20
	defaultFolder             = "INBOX"
)

// EmailChannel bridges IMAP inbound mail and SMTP outbound mail to the PicoClaw
// bus. One poll cycle = one short-lived IMAP connection, so the channel does
// not hold a server-side connection while idle.
type EmailChannel struct {
	*channels.BaseChannel
	settings *config.EmailSettings

	mu          sync.Mutex
	cancel      context.CancelFunc
	done        chan struct{}
	lastUID     uint32
	initialized bool
}

// Start launches the background polling loop. The first poll records the
// mailbox UIDNEXT and deliberately skips pre-existing mail (no history
// backfill); later polls handle UID > last seen.
func (c *EmailChannel) Start(ctx context.Context) error {
	c.mu.Lock()
	if c.cancel != nil {
		c.mu.Unlock()
		return nil
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	c.cancel = cancel
	c.done = done
	c.mu.Unlock()

	c.SetRunning(true)
	logger.InfoCF("email", "Starting email channel", map[string]any{
		"imap_host":     c.settings.IMAPHost,
		"folder":        c.folder(),
		"poll_interval": c.pollInterval().String(),
	})

	go c.pollLoop(runCtx, done)
	return nil
}

// Stop cancels polling and waits for the loop to exit. The wait is bounded by
// the caller's context and by the per-command IMAP deadline.
func (c *EmailChannel) Stop(ctx context.Context) error {
	c.mu.Lock()
	cancel := c.cancel
	done := c.done
	c.cancel = nil
	c.done = nil
	c.mu.Unlock()

	if cancel == nil {
		c.SetRunning(false)
		return nil
	}
	cancel()
	if done != nil {
		select {
		case <-done:
		case <-ctx.Done():
			logger.WarnCF("email", "Timed out waiting for email poll loop to stop", nil)
		}
	}
	c.SetRunning(false)
	logger.InfoC("email", "Email channel stopped")
	return nil
}

func (c *EmailChannel) pollLoop(ctx context.Context, done chan struct{}) {
	defer close(done)
	defer c.SetRunning(false)

	for {
		if err := c.pollOnce(ctx); err != nil && ctx.Err() == nil {
			logger.WarnCF("email", "IMAP poll failed", map[string]any{
				"error": err.Error(),
			})
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(c.pollInterval()):
		}
	}
}

// pollOnce performs one complete IMAP session: connect, authenticate, select
// the folder, handle new unseen mail and log out.
func (c *EmailChannel) pollOnce(ctx context.Context) error {
	client, err := dialIMAP(c.settings.IMAPHost, c.imapPort(), c.settings.IMAPTLS, c.settings.IMAPStartTLS)
	if err != nil {
		return err
	}
	defer client.close()

	if err := client.capability(); err != nil {
		return err
	}
	if err := client.login(strings.TrimSpace(c.settings.Username), c.settings.Password.String()); err != nil {
		return err
	}
	uidNext, err := client.selectFolder(c.folder())
	if err != nil {
		return err
	}

	c.mu.Lock()
	first := !c.initialized
	if first && uidNext > 0 {
		c.lastUID = uidNext - 1
	}
	fromUID := c.lastUID + 1
	c.mu.Unlock()

	if first {
		// UIDNEXT may be absent on servers that do not advertise it. Fall back
		// to the highest existing UID so history is still not backfilled.
		if uidNext == 0 {
			uids, searchErr := client.searchAllUIDs()
			if searchErr != nil {
				return searchErr
			}
			var maxUID uint32
			for _, uid := range uids {
				if uid > maxUID {
					maxUID = uid
				}
			}
			c.mu.Lock()
			c.lastUID = maxUID
			c.mu.Unlock()
		}
		c.mu.Lock()
		c.initialized = true
		c.mu.Unlock()
		logger.InfoCF("email", "Recorded initial IMAP UIDNEXT; existing mail is not backfilled", map[string]any{
			"uid_next": uidNext,
		})
		return nil
	}

	uids, err := client.searchUnseen(fromUID)
	if err != nil {
		return err
	}
	for _, uid := range uids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		raw, fetchErr := client.fetchMessage(uid)
		if fetchErr != nil {
			logger.WarnCF("email", "Failed to fetch email", map[string]any{
				"uid":   uid,
				"error": fetchErr.Error(),
			})
			continue
		}
		if len(raw) == 0 {
			continue
		}
		if handleErr := c.handleInbound(ctx, raw); handleErr != nil {
			logger.WarnCF("email", "Failed to handle inbound email", map[string]any{
				"uid":   uid,
				"error": handleErr.Error(),
			})
			continue
		}
		if seenErr := client.markSeen(uid); seenErr != nil {
			logger.WarnCF("email", "Failed to mark email as seen", map[string]any{
				"uid":   uid,
				"error": seenErr.Error(),
			})
		}
		c.mu.Lock()
		if uid > c.lastUID {
			c.lastUID = uid
		}
		c.mu.Unlock()
	}
	return nil
}

func (c *EmailChannel) handleInbound(ctx context.Context, raw []byte) error {
	parsed, err := parseEmail(raw, c.maxAttachmentBytes())
	if err != nil {
		return err
	}
	from := strings.TrimSpace(parsed.From)
	if from == "" {
		return fmt.Errorf("email: inbound message has no valid sender")
	}
	if err := verifyEmailAuthentication(
		parsed.AuthResults,
		from,
		c.settings.AuthservID,
		c.settings.AllowedAuthResults,
	); err != nil {
		logger.WarnCF("email", "Ignoring inbound email that failed sender authentication", map[string]any{
			"message_id": parsed.MessageID,
			"error":      err.Error(),
		})
		return nil
	}

	sender := bus.SenderInfo{
		Platform:    "email",
		PlatformID:  from,
		CanonicalID: identity.BuildCanonicalID("email", from),
		Username:    from,
		DisplayName: strings.TrimSpace(parsed.FromName),
	}
	if !c.AuthorizeDM(ctx, sender, func(replyCtx context.Context, text string) error {
		return c.sendMail(replyCtx, from, text, nil, parsed.MessageID)
	}) {
		logger.WarnCF("email", "Ignoring inbound email from unauthorized sender", map[string]any{
			"message_id": parsed.MessageID,
		})
		return nil
	}

	content := strings.TrimSpace(parsed.Text)
	if content == "" {
		content = stripHTML(parsed.HTML)
	}
	if content == "" {
		content = strings.TrimSpace(parsed.Subject)
	}

	mediaRefs := c.storeAttachments(parsed.Attachments, from, parsed.MessageID)
	if content == "" && len(mediaRefs) == 0 {
		return nil
	}

	inbound := bus.InboundContext{
		Channel:          c.Name(),
		ChatID:           from,
		ChatType:         "direct",
		SenderID:         from,
		MessageID:        parsed.MessageID,
		ReplyToMessageID: parsed.InReplyTo,
	}
	return c.HandleMessageWithContext(ctx, from, content, mediaRefs, inbound, sender)
}

func (c *EmailChannel) storeAttachments(attachments []emailAttachment, from, messageID string) []string {
	if len(attachments) == 0 {
		return nil
	}
	store := c.GetMediaStore()
	if store == nil {
		logger.WarnCF("email", "Media store not configured; inbound attachments dropped", map[string]any{
			"count": len(attachments),
		})
		return nil
	}

	scope := channels.BuildMediaScope(c.Name(), from, messageID)
	refs := make([]string, 0, len(attachments))
	for _, attachment := range attachments {
		if attachment.TooLarge {
			logger.WarnCF("email", "Inbound attachment exceeds limit; skipped", map[string]any{
				"filename": attachment.Filename,
			})
			continue
		}
		path, err := saveAttachment(attachment)
		if err != nil {
			logger.WarnCF("email", "Failed to save inbound attachment", map[string]any{
				"filename": attachment.Filename,
				"error":    err.Error(),
			})
			continue
		}
		ref, err := store.Store(path, media.MediaMeta{
			Filename:      attachment.Filename,
			ContentType:   attachment.ContentType,
			Source:        "email",
			CleanupPolicy: media.CleanupPolicyDeleteOnCleanup,
		}, scope)
		if err != nil {
			_ = os.Remove(path)
			logger.WarnCF("email", "Failed to register inbound attachment", map[string]any{
				"filename": attachment.Filename,
				"error":    err.Error(),
			})
			continue
		}
		refs = append(refs, ref)
	}
	return refs
}

// Send delivers a plain-text email reply.
func (c *EmailChannel) Send(ctx context.Context, msg bus.OutboundMessage) ([]string, error) {
	if !c.IsRunning() {
		return nil, channels.ErrNotRunning
	}
	content := strings.TrimSpace(msg.Content)
	if content == "" {
		return nil, nil
	}
	if err := c.sendMail(ctx, msg.ChatID, content, nil, msg.ReplyToMessageID); err != nil {
		return nil, err
	}
	return nil, nil
}

// SendMedia delivers attachments (and any captions) as one MIME email.
func (c *EmailChannel) SendMedia(ctx context.Context, msg bus.OutboundMediaMessage) ([]string, error) {
	if !c.IsRunning() {
		return nil, channels.ErrNotRunning
	}
	store := c.GetMediaStore()
	if store == nil {
		return nil, fmt.Errorf("email: media store not configured: %w", channels.ErrSendFailed)
	}

	limit := c.maxAttachmentBytes()
	attachments := make([]outboundAttachment, 0, len(msg.Parts))
	var captions []string
	for _, part := range msg.Parts {
		if caption := strings.TrimSpace(part.Caption); caption != "" {
			captions = append(captions, caption)
		}
		localPath, meta, err := store.ResolveWithMeta(part.Ref)
		if err != nil {
			return nil, fmt.Errorf("email: resolve media %q: %w", part.Ref, channels.ErrSendFailed)
		}
		data, err := os.ReadFile(localPath)
		if err != nil {
			return nil, fmt.Errorf("email: read media %q: %w", part.Ref, channels.ErrSendFailed)
		}
		filename := mediaFilename(part, meta, localPath)
		if int64(len(data)) > limit {
			return nil, fmt.Errorf("email: attachment %q exceeds %d bytes: %w",
				filename, limit, channels.ErrSendFailed)
		}
		attachments = append(attachments, outboundAttachment{
			Filename:    filename,
			ContentType: mediaContentType(part, meta, localPath),
			Data:        data,
		})
	}

	if len(attachments) == 0 && len(captions) == 0 {
		return nil, nil
	}
	body := strings.Join(captions, "\n\n")
	if err := c.sendMail(ctx, msg.ChatID, body, attachments, msg.Context.ReplyToMessageID); err != nil {
		return nil, err
	}
	return nil, nil
}

// Capabilities declares the media kinds the email transport can carry.
func (c *EmailChannel) Capabilities() channels.CapabilitySet {
	return channels.CapabilitySet{
		channels.CapabilityMedia: true,
		channels.CapabilityFile:  true,
		channels.CapabilityImage: true,
		channels.CapabilityVoice: true,
	}
}

func (c *EmailChannel) folder() string {
	if folder := strings.TrimSpace(c.settings.Folder); folder != "" {
		return folder
	}
	return defaultFolder
}

func (c *EmailChannel) pollInterval() time.Duration {
	if c.settings.PollIntervalSecs > 0 {
		return time.Duration(c.settings.PollIntervalSecs) * time.Second
	}
	return defaultPollInterval
}

func (c *EmailChannel) maxAttachmentBytes() int64 {
	if c.settings.MaxAttachmentBytes > 0 {
		return c.settings.MaxAttachmentBytes
	}
	return defaultMaxAttachmentBytes
}

func (c *EmailChannel) imapPort() int {
	if c.settings.IMAPPort > 0 {
		return c.settings.IMAPPort
	}
	if c.settings.IMAPTLS {
		return defaultIMAPTLSLLPort
	}
	return defaultIMAPPlainPort
}

func (c *EmailChannel) smtpPort() int {
	if c.settings.SMTPPort > 0 {
		return c.settings.SMTPPort
	}
	if c.settings.SMTPSsl {
		return defaultSMTPSslPort
	}
	return defaultSMTPPlainPort
}

func mediaFilename(part bus.MediaPart, meta media.MediaMeta, localPath string) string {
	if name := strings.TrimSpace(part.Filename); name != "" {
		return name
	}
	if name := strings.TrimSpace(meta.Filename); name != "" {
		return name
	}
	return filepath.Base(localPath)
}

func mediaContentType(part bus.MediaPart, meta media.MediaMeta, localPath string) string {
	if contentType := strings.TrimSpace(part.ContentType); contentType != "" {
		return contentType
	}
	if contentType := strings.TrimSpace(meta.ContentType); contentType != "" {
		return contentType
	}
	if contentType := mime.TypeByExtension(filepath.Ext(localPath)); contentType != "" {
		return contentType
	}
	return "application/octet-stream"
}
