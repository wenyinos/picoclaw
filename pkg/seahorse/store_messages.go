package seahorse

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// --- Message Operations ---

// AddMessage appends a message to a conversation.
func (s *Store) AddMessage(ctx context.Context, convID int64, role, content string, tokenCount int) (*Message, error) {
	return s.AddMessageWithReasoning(ctx, convID, role, content, "", "", tokenCount, time.Time{})
}

// AddMessageWithReasoning appends a message with reasoning content to a conversation.
func (s *Store) AddMessageWithReasoning(
	ctx context.Context,
	convID int64,
	role, content, modelName, reasoningContent string,
	tokenCount int,
	createdAt time.Time,
) (*Message, error) {
	storedCreatedAt := normalizeMessageCreatedAt(createdAt)
	if storedCreatedAt.IsZero() {
		storedCreatedAt = normalizeMessageCreatedAt(time.Now())
	}
	result, err := s.db.ExecContext(
		ctx,
		"INSERT INTO messages (conversation_id, role, content, model_name, reasoning_content, token_count, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
		convID,
		role,
		content,
		modelName,
		reasoningContent,
		tokenCount,
		formatSQLiteTime(storedCreatedAt),
	)
	if err != nil {
		return nil, fmt.Errorf("add message: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("get last insert id: %w", err)
	}
	return &Message{
		ID:               id,
		ConversationID:   convID,
		Role:             role,
		Content:          content,
		ModelName:        modelName,
		ReasoningContent: reasoningContent,
		TokenCount:       tokenCount,
		CreatedAt:        storedCreatedAt,
	}, nil
}

// partsToReadableContent derives a readable text summary from message parts.
// This ensures FTS5 indexing and summary formatting can access tool call information.
func partsToReadableContent(parts []MessagePart) string {
	var b strings.Builder
	for i, p := range parts {
		if i > 0 {
			b.WriteString("\n")
		}
		switch p.Type {
		case "text":
			b.WriteString(p.Text)
		case "tool_use":
			fmt.Fprintf(&b, "[tool_use: %s, args: %s]", p.Name, p.Arguments)
		case "tool_result":
			fmt.Fprintf(&b, "[tool_result for %s: %s]", p.ToolCallID, p.Text)
		case "media":
			fmt.Fprintf(&b, "[media: %s (%s)]", p.MediaURI, p.MimeType)
		default:
			if p.Text != "" {
				b.WriteString(p.Text)
			}
		}
	}
	return b.String()
}

// AddMessageWithParts adds a message with structured parts.
func (s *Store) AddMessageWithParts(
	ctx context.Context,
	convID int64,
	role string,
	parts []MessagePart,
	tokenCount int,
) (*Message, error) {
	return s.AddMessageWithPartsAndReasoning(ctx, convID, role, parts, "", "", tokenCount, time.Time{})
}

// AddMessageWithPartsAndReasoning adds a message with structured parts and reasoning content.
func (s *Store) AddMessageWithPartsAndReasoning(
	ctx context.Context,
	convID int64,
	role string,
	parts []MessagePart,
	modelName string,
	reasoningContent string,
	tokenCount int,
	createdAt time.Time,
) (*Message, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	storedCreatedAt := normalizeMessageCreatedAt(createdAt)
	if storedCreatedAt.IsZero() {
		storedCreatedAt = normalizeMessageCreatedAt(time.Now())
	}

	// Derive readable content from Parts for FTS5 indexing and summary formatting
	readableContent := partsToReadableContent(parts)

	result, err := tx.ExecContext(
		ctx,
		"INSERT INTO messages (conversation_id, role, content, model_name, reasoning_content, token_count, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
		convID,
		role,
		readableContent,
		modelName,
		reasoningContent,
		tokenCount,
		formatSQLiteTime(storedCreatedAt),
	)
	if err != nil {
		return nil, fmt.Errorf("add message: %w", err)
	}
	msgID, err := result.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("get last insert id: %w", err)
	}

	for i, p := range parts {
		_, err = tx.ExecContext(
			ctx,
			`INSERT INTO message_parts (message_id, type, text, name, arguments, tool_call_id, media_uri, mime_type, ordinal)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			msgID,
			p.Type,
			p.Text,
			p.Name,
			p.Arguments,
			p.ToolCallID,
			p.MediaURI,
			p.MimeType,
			i,
		)
		if err != nil {
			return nil, fmt.Errorf("add message part %d: %w", i, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit: %w", err)
	}

	// Return message with parts
	msg := &Message{
		ID:               msgID,
		ConversationID:   convID,
		Role:             role,
		ModelName:        modelName,
		ReasoningContent: reasoningContent,
		TokenCount:       tokenCount,
		CreatedAt:        storedCreatedAt,
		Parts:            make([]MessagePart, len(parts)),
	}
	for i, p := range parts {
		p.MessageID = msgID
		msg.Parts[i] = p
	}
	return msg, nil
}

// GetMessages retrieves messages for a conversation.
func (s *Store) GetMessages(ctx context.Context, convID int64, limit int, beforeID int64) ([]Message, error) {
	query := "SELECT message_id, conversation_id, role, content, model_name, reasoning_content, token_count, created_at FROM messages WHERE conversation_id = ?"
	args := []any{convID}
	if beforeID > 0 {
		query += " AND message_id < ?"
		args = append(args, beforeID)
	}
	query += " ORDER BY message_id ASC"
	if limit > 0 {
		query += " LIMIT ?"
		args = append(args, limit)
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("get messages: %w", err)
	}

	var msgs []Message
	var msgIDs []int64
	for rows.Next() {
		var msg Message
		var createdAt string
		if err := rows.Scan(
			&msg.ID,
			&msg.ConversationID,
			&msg.Role,
			&msg.Content,
			&msg.ModelName,
			&msg.ReasoningContent,
			&msg.TokenCount,
			&createdAt,
		); err != nil {
			_ = rows.Close()
			return nil, err
		}
		msg.CreatedAt = parseSQLiteTime(createdAt)
		msgs = append(msgs, msg)
		msgIDs = append(msgIDs, msg.ID)
	}
	rowsErr := rows.Err()
	_ = rows.Close()
	if rowsErr != nil {
		return nil, rowsErr
	}

	// Load parts for all messages in batch to avoid N+1 queries and nested rows.
	partsByMsg, err := s.loadMessagePartsBatch(ctx, msgIDs)
	if err != nil {
		return nil, err
	}
	for i := range msgs {
		msgs[i].Parts = partsByMsg[msgs[i].ID]
	}

	return msgs, nil
}

// GetMessageCount returns total message count for a conversation.
func (s *Store) GetMessageCount(ctx context.Context, convID int64) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx,
		"SELECT count(*) FROM messages WHERE conversation_id = ?", convID,
	).Scan(&count)
	return count, err
}

// GetMessageByID retrieves a single message by ID.
func (s *Store) GetMessageByID(ctx context.Context, messageID int64) (*Message, error) {
	return s.getMessageByID(ctx, 0, messageID)
}

// GetMessageByIDInConversation is the authorized lookup used by model-facing
// tools: the conversation predicate is part of the SQL query.
func (s *Store) GetMessageByIDInConversation(
	ctx context.Context,
	conversationID int64,
	messageID int64,
) (*Message, error) {
	if conversationID <= 0 {
		return nil, fmt.Errorf("conversation id is required")
	}
	return s.getMessageByID(ctx, conversationID, messageID)
}

func (s *Store) getMessageByID(ctx context.Context, conversationID, messageID int64) (*Message, error) {
	var msg Message
	var createdAt string
	query := "SELECT message_id, conversation_id, role, content, model_name, reasoning_content, token_count, created_at FROM messages WHERE message_id = ?"
	args := []any{messageID}
	if conversationID > 0 {
		query += " AND conversation_id = ?"
		args = append(args, conversationID)
	}
	err := s.db.QueryRowContext(
		ctx,
		query,
		args...,
	).Scan(&msg.ID, &msg.ConversationID, &msg.Role, &msg.Content, &msg.ModelName, &msg.ReasoningContent, &msg.TokenCount, &createdAt)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("message %d not found", messageID)
	}
	if err != nil {
		return nil, err
	}
	msg.CreatedAt = parseSQLiteTime(createdAt)
	msg.Parts, _ = s.loadMessageParts(ctx, msg.ID)
	return &msg, nil
}

// UpdateMessageReasoningContent updates reasoning_content for an existing message.
func (s *Store) UpdateMessageReasoningContent(ctx context.Context, messageID int64, reasoningContent string) error {
	result, err := s.db.ExecContext(
		ctx,
		"UPDATE messages SET reasoning_content = ? WHERE message_id = ?",
		reasoningContent,
		messageID,
	)
	if err != nil {
		return fmt.Errorf("update message reasoning_content: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("update message reasoning_content rows affected: %w", err)
	}
	if rowsAffected == 0 {
		return fmt.Errorf("message %d not found", messageID)
	}
	return nil
}

func (s *Store) UpdateMessageModelName(ctx context.Context, messageID int64, modelName string) error {
	result, err := s.db.ExecContext(
		ctx,
		"UPDATE messages SET model_name = ? WHERE message_id = ?",
		modelName,
		messageID,
	)
	if err != nil {
		return fmt.Errorf("update message model_name: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("update message model_name rows affected: %w", err)
	}
	if rowsAffected == 0 {
		return fmt.Errorf("message %d not found", messageID)
	}
	return nil
}

func (s *Store) UpdateMessageCreatedAt(ctx context.Context, messageID int64, createdAt time.Time) error {
	storedCreatedAt := normalizeMessageCreatedAt(createdAt)
	if storedCreatedAt.IsZero() {
		return fmt.Errorf("message %d created_at cannot be zero", messageID)
	}

	result, err := s.db.ExecContext(
		ctx,
		"UPDATE messages SET created_at = ? WHERE message_id = ?",
		formatSQLiteTime(storedCreatedAt),
		messageID,
	)
	if err != nil {
		return fmt.Errorf("update message created_at: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("update message created_at rows affected: %w", err)
	}
	if rowsAffected == 0 {
		return fmt.Errorf("message %d not found", messageID)
	}
	return nil
}

func (s *Store) loadMessageParts(ctx context.Context, msgID int64) ([]MessagePart, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT part_id, message_id, type, text, name, arguments, tool_call_id, media_uri, mime_type
		 FROM message_parts WHERE message_id = ? ORDER BY ordinal`,
		msgID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var parts []MessagePart
	for rows.Next() {
		var p MessagePart
		if err := rows.Scan(&p.ID, &p.MessageID, &p.Type, &p.Text, &p.Name, &p.Arguments,
			&p.ToolCallID, &p.MediaURI, &p.MimeType); err != nil {
			return nil, err
		}
		parts = append(parts, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return parts, nil
}

func (s *Store) loadMessagePartsBatch(ctx context.Context, msgIDs []int64) (map[int64][]MessagePart, error) {
	result := make(map[int64][]MessagePart, len(msgIDs))
	if len(msgIDs) == 0 {
		return result, nil
	}

	for start := 0; start < len(msgIDs); start += sqlBatchSize {
		end := start + sqlBatchSize
		if end > len(msgIDs) {
			end = len(msgIDs)
		}
		chunk := msgIDs[start:end]
		ph := strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")
		rows, err := s.db.QueryContext(ctx,
			`SELECT part_id, message_id, type, text, name, arguments, tool_call_id, media_uri, mime_type
			 FROM message_parts WHERE message_id IN (`+ph+`) ORDER BY message_id, ordinal`,
			int64Args(chunk)...,
		)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var p MessagePart
			if err := rows.Scan(&p.ID, &p.MessageID, &p.Type, &p.Text, &p.Name, &p.Arguments,
				&p.ToolCallID, &p.MediaURI, &p.MimeType); err != nil {
				_ = rows.Close()
				return nil, err
			}
			result[p.MessageID] = append(result[p.MessageID], p)
		}
		rowsErr := rows.Err()
		_ = rows.Close()
		if rowsErr != nil {
			return nil, rowsErr
		}
	}
	return result, nil
}

// GetMessagesByIDs retrieves multiple messages (with parts) keyed by message ID.
func (s *Store) GetMessagesByIDs(ctx context.Context, messageIDs []int64) (map[int64]*Message, error) {
	result := make(map[int64]*Message, len(messageIDs))
	if len(messageIDs) == 0 {
		return result, nil
	}

	unique := make([]int64, 0, len(messageIDs))
	seen := make(map[int64]bool, len(messageIDs))
	for _, id := range messageIDs {
		if id > 0 && !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	if len(unique) == 0 {
		return result, nil
	}

	for start := 0; start < len(unique); start += sqlBatchSize {
		end := start + sqlBatchSize
		if end > len(unique) {
			end = len(unique)
		}
		chunk := unique[start:end]
		ph := strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")
		rows, err := s.db.QueryContext(ctx,
			`SELECT message_id, conversation_id, role, content, model_name, reasoning_content, token_count, created_at
			 FROM messages WHERE message_id IN (`+ph+`)`,
			int64Args(chunk)...,
		)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var msg Message
			var createdAt string
			if err := rows.Scan(
				&msg.ID,
				&msg.ConversationID,
				&msg.Role,
				&msg.Content,
				&msg.ModelName,
				&msg.ReasoningContent,
				&msg.TokenCount,
				&createdAt,
			); err != nil {
				_ = rows.Close()
				return nil, err
			}
			msg.CreatedAt = parseSQLiteTime(createdAt)
			copied := msg
			result[msg.ID] = &copied
		}
		rowsErr := rows.Err()
		_ = rows.Close()
		if rowsErr != nil {
			return nil, rowsErr
		}
	}

	partsByMsg, err := s.loadMessagePartsBatch(ctx, unique)
	if err != nil {
		return nil, err
	}
	for id, msg := range result {
		msg.Parts = partsByMsg[id]
	}
	return result, nil
}

// DeleteMessagesByIDs removes specific messages from one conversation together
// with their parts, context items and every summary that depended on them.
// Parent summaries are deleted transitively because their generated text may
// contain the removed child content.
func (s *Store) DeleteMessagesByIDs(ctx context.Context, convID int64, messageIDs []int64) (int, error) {
	if convID <= 0 || len(messageIDs) == 0 {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	seen := map[int64]bool{}
	ids := make([]int64, 0, len(messageIDs))
	for _, id := range messageIDs {
		if id > 0 && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return 0, nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, 0, len(ids)+1)
	args = append(args, convID)
	for _, id := range ids {
		args = append(args, id)
	}

	summarySet := map[string]bool{}
	rows, err := tx.QueryContext(ctx,
		`SELECT DISTINCT summary_id FROM summary_messages WHERE message_id IN (`+ph+`)`, int64Args(ids)...)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var summaryID string
		if err := rows.Scan(&summaryID); err != nil {
			_ = rows.Close()
			return 0, err
		}
		summarySet[summaryID] = true
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	// Parents include child content; remove ancestors transitively.
	for changed := true; changed; {
		changed = false
		// Delete any parent that has an affected descendant.
		affected := make([]any, 0, len(summarySet))
		for id := range summarySet {
			affected = append(affected, id)
		}
		if len(affected) == 0 {
			break
		}
		aph := strings.TrimSuffix(strings.Repeat("?,", len(affected)), ",")
		arows, err := tx.QueryContext(ctx,
			`SELECT DISTINCT summary_id FROM summary_parents WHERE parent_summary_id IN (`+aph+`)`, affected...)
		if err != nil {
			return 0, err
		}
		for arows.Next() {
			var parent string
			if err := arows.Scan(&parent); err != nil {
				_ = arows.Close()
				return 0, err
			}
			if !summarySet[parent] {
				summarySet[parent] = true
				changed = true
			}
		}
		_ = arows.Close()
		if err := arows.Err(); err != nil {
			return 0, err
		}
	}

	for _, id := range ids {
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM context_items WHERE conversation_id=? AND message_id=?`, convID, id); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM message_parts WHERE message_id=?`, id); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM summary_messages WHERE message_id=?`, id); err != nil {
			return 0, err
		}
	}
	for summaryID := range summarySet {
		if _, err := tx.ExecContext(ctx, `DELETE FROM context_items WHERE summary_id=?`, summaryID); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM summary_parents WHERE summary_id=? OR parent_summary_id=?`,
			summaryID, summaryID); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM summaries WHERE summary_id=?`, summaryID); err != nil {
			return 0, err
		}
	}
	res, err := tx.ExecContext(ctx,
		`DELETE FROM messages WHERE conversation_id=? AND message_id IN (`+ph+`)`, args...)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func int64Args(ids []int64) []any {
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = id
	}
	return out
}

// DeleteMessagesAfterID deletes all messages with ID > afterID for a conversation.
// Also clears related context_items, message_parts, summary_messages, and FTS entries.
// Uses transaction to ensure atomicity of the delete cascade.
func (s *Store) DeleteMessagesAfterID(ctx context.Context, convID int64, afterID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Get message IDs to delete for cleaning up related tables
	rows, err := tx.QueryContext(ctx,
		"SELECT message_id FROM messages WHERE conversation_id = ? AND message_id > ?", convID, afterID)
	if err != nil {
		return err
	}

	var msgIDs []int64
	for rows.Next() {
		var id int64
		if scanErr := rows.Scan(&id); scanErr != nil {
			_ = rows.Close()
			return scanErr
		}
		msgIDs = append(msgIDs, id)
	}
	rowsErr := rows.Err()
	_ = rows.Close()
	if rowsErr != nil {
		return rowsErr
	}

	// Delete context_items referencing these messages
	for _, msgID := range msgIDs {
		if _, err := tx.ExecContext(ctx, "DELETE FROM context_items WHERE message_id = ?", msgID); err != nil {
			return err
		}
	}

	// Delete from message_parts and summary_messages
	// Note: messages_fts is handled automatically by trigger, no manual delete needed
	for _, msgID := range msgIDs {
		if _, err := tx.ExecContext(ctx, "DELETE FROM message_parts WHERE message_id = ?", msgID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM summary_messages WHERE message_id = ?", msgID); err != nil {
			return err
		}
	}

	// Delete messages
	if _, err := tx.ExecContext(ctx,
		"DELETE FROM messages WHERE conversation_id = ? AND message_id > ?", convID, afterID); err != nil {
		return err
	}

	return tx.Commit()
}

// ClearConversation removes all data for a conversation from all tables.
// Deletes context_items, summary_messages, summary_parents (via subquery), summaries,
// message_parts, and messages. FTS entries are handled automatically by triggers.
// Uses a transaction for atomicity.
func (s *Store) ClearConversation(ctx context.Context, convID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Delete in child→parent order. FTS tables (messages_fts, summaries_fts) are
	// kept in sync by DELETE triggers, so we just delete from the parent tables.

	if _, err := tx.ExecContext(ctx,
		"DELETE FROM context_items WHERE conversation_id = ?", convID); err != nil {
		return fmt.Errorf("context_items: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM summary_messages WHERE summary_id IN (
			SELECT summary_id FROM summaries WHERE conversation_id = ?
		)`, convID); err != nil {
		return fmt.Errorf("summary_messages: %w", err)
	}
	// Note: summary_parents has no convID column; delete via subquery on summaries
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM summary_parents WHERE summary_id IN (
			SELECT summary_id FROM summaries WHERE conversation_id = ?
		) OR parent_summary_id IN (
			SELECT summary_id FROM summaries WHERE conversation_id = ?
		)`, convID, convID); err != nil {
		return fmt.Errorf("summary_parents: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		"DELETE FROM summaries WHERE conversation_id = ?", convID); err != nil {
		return fmt.Errorf("summaries: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM message_parts WHERE message_id IN (
			SELECT message_id FROM messages WHERE conversation_id = ?
		)`, convID); err != nil {
		return fmt.Errorf("message_parts: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		"DELETE FROM messages WHERE conversation_id = ?", convID); err != nil {
		return fmt.Errorf("messages: %w", err)
	}

	return tx.Commit()
}
