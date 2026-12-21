package seahorse

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

const (
	sqliteTimeLayout = "2006-01-02 15:04:05"
	sqlBatchSize     = 500
)

// Store provides SQLite storage for seahorse.
type Store struct {
	db *sql.DB
}

// CreateSummaryInput holds parameters for creating a summary.
type CreateSummaryInput struct {
	ConversationID       int64
	Kind                 SummaryKind
	Depth                int
	Content              string
	TokenCount           int
	EarliestAt           *time.Time
	LatestAt             *time.Time
	DescendantCount      int
	DescendantTokenCount int
	SourceMessageTokens  int
	Model                string
	ParentIDs            []string // For condensed: child summary IDs being condensed
}

// --- Conversation Operations ---

// GetOrCreateConversation returns the conversation for a sessionKey, creating if needed.
func (s *Store) GetOrCreateConversation(ctx context.Context, sessionKey string) (*Conversation, error) {
	// Try to get first
	conv, err := s.GetConversationBySessionKey(ctx, sessionKey)
	if err != nil {
		return nil, err
	}
	if conv != nil {
		return conv, nil
	}

	// Create
	result, err := s.db.ExecContext(ctx,
		"INSERT INTO conversations (session_key) VALUES (?)",
		sessionKey,
	)
	if err != nil {
		// Race: another goroutine may have inserted
		if isUniqueViolation(err) {
			return s.GetConversationBySessionKey(ctx, sessionKey)
		}
		return nil, fmt.Errorf("create conversation: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("get last insert id: %w", err)
	}
	return &Conversation{
		ConversationID: id,
		SessionKey:     sessionKey,
	}, nil
}

// GetConversationBySessionKey retrieves a conversation by session key.
func (s *Store) GetConversationBySessionKey(ctx context.Context, sessionKey string) (*Conversation, error) {
	var conv Conversation
	var createdAt, updatedAt string
	err := s.db.QueryRowContext(ctx,
		"SELECT conversation_id, session_key, created_at, updated_at FROM conversations WHERE session_key = ?",
		sessionKey,
	).Scan(&conv.ConversationID, &conv.SessionKey, &createdAt, &updatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get conversation by session key: %w", err)
	}
	conv.CreatedAt = parseSQLiteTime(createdAt)
	conv.UpdatedAt = parseSQLiteTime(updatedAt)
	return &conv, nil
}

// GetSessionStatus returns status for a specific session.
func (s *Store) GetSessionStatus(ctx context.Context, sessionKey string) (*SessionStatus, error) {
	conv, err := s.GetConversationBySessionKey(ctx, sessionKey)
	if err != nil {
		return nil, err
	}
	if conv == nil {
		return nil, nil
	}

	msgCount, _ := s.GetMessageCount(ctx, conv.ConversationID)
	sumCount, _ := s.getSummaryCount(ctx, conv.ConversationID)
	tokenCount, _ := s.GetContextTokenCount(ctx, conv.ConversationID)

	oldest, newest, _ := s.getMessageTimeRange(ctx, conv.ConversationID)

	return &SessionStatus{
		SessionKey:     conv.SessionKey,
		ConversationID: conv.ConversationID,
		Messages:       msgCount,
		TotalTokens:    tokenCount,
		Summaries:      sumCount,
		OldestAt:       oldest,
		NewestAt:       newest,
	}, nil
}

// GetAllSessionStatuses returns status for all sessions.
func (s *Store) GetAllSessionStatuses(ctx context.Context) ([]SessionStatus, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT session_key FROM conversations")
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}

	var sessionKeys []string
	for rows.Next() {
		var sessionKey string
		if err := rows.Scan(&sessionKey); err != nil {
			continue
		}
		sessionKeys = append(sessionKeys, sessionKey)
	}
	rowsErr := rows.Err()
	_ = rows.Close()
	if rowsErr != nil {
		return nil, fmt.Errorf("iterate sessions: %w", rowsErr)
	}

	var statuses []SessionStatus
	for _, sessionKey := range sessionKeys {
		status, err := s.GetSessionStatus(ctx, sessionKey)
		if err != nil {
			continue
		}
		if status != nil {
			statuses = append(statuses, *status)
		}
	}
	return statuses, nil
}

func (s *Store) getSummaryCount(ctx context.Context, convID int64) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM summaries WHERE conversation_id = ?",
		convID,
	).Scan(&count)
	return count, err
}

func (s *Store) getMessageTimeRange(ctx context.Context, convID int64) (time.Time, time.Time, error) {
	var minTime, maxTime string
	err := s.db.QueryRowContext(ctx,
		"SELECT MIN(created_at), MAX(created_at) FROM messages WHERE conversation_id = ?",
		convID,
	).Scan(&minTime, &maxTime)
	if err != nil || minTime == "" {
		return time.Time{}, time.Time{}, err
	}
	oldest := parseSQLiteTime(minTime)
	newest := parseSQLiteTime(maxTime)
	return oldest, newest, nil
}

// --- Context Item Operations ---

// GetContextItems retrieves context items for a conversation, ordered by ordinal.
func (s *Store) GetContextItems(ctx context.Context, convID int64) ([]ContextItem, error) {
	rows, err := s.db.QueryContext(
		ctx,
		"SELECT ordinal, item_type, summary_id, message_id, token_count, created_at FROM context_items WHERE conversation_id = ? ORDER BY ordinal",
		convID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []ContextItem
	for rows.Next() {
		var item ContextItem
		var summaryID sql.NullString
		var messageID sql.NullInt64
		var createdAt sql.NullString
		if err := rows.Scan(
			&item.Ordinal,
			&item.ItemType,
			&summaryID,
			&messageID,
			&item.TokenCount,
			&createdAt,
		); err != nil {
			return nil, err
		}
		item.ConversationID = convID
		if summaryID.Valid {
			item.SummaryID = summaryID.String
		}
		if messageID.Valid {
			item.MessageID = messageID.Int64
		}
		if createdAt.Valid {
			item.CreatedAt = parseSQLiteTime(createdAt.String)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// UpsertContextItems replaces all context items for a conversation.
func (s *Store) UpsertContextItems(ctx context.Context, convID int64, items []ContextItem) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx, "DELETE FROM context_items WHERE conversation_id = ?", convID)
	if err != nil {
		return err
	}

	for _, item := range items {
		_, err = tx.ExecContext(ctx,
			`INSERT INTO context_items (conversation_id, ordinal, item_type, summary_id, message_id, token_count)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			convID, item.Ordinal, item.ItemType,
			nullString(item.SummaryID), nullInt64(item.MessageID),
			item.TokenCount,
		)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ClearContextItems removes all context items for a conversation.
func (s *Store) ClearContextItems(ctx context.Context, convID int64) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM context_items WHERE conversation_id = ?", convID)
	return err
}

// GetSessionKeyByConversation returns the stable session key for a local
// conversation id, used to reacquire its write lock in async workers.
func (s *Store) GetSessionKeyByConversation(ctx context.Context, convID int64) (string, error) {
	var sessionKey string
	err := s.db.QueryRowContext(ctx,
		`SELECT session_key FROM conversations WHERE conversation_id=?`, convID).Scan(&sessionKey)
	return sessionKey, err
}

// AppendContextMessage appends a single message to context_items at next ordinal.
func (s *Store) AppendContextMessage(ctx context.Context, convID int64, messageID int64) error {
	return s.appendContextItems(ctx, convID, []ContextItem{
		{ItemType: "message", MessageID: messageID},
	})
}

// AppendContextMessages bulk-appends messages to context_items.
func (s *Store) AppendContextMessages(ctx context.Context, convID int64, messageIDs []int64) error {
	items := make([]ContextItem, len(messageIDs))
	for i, id := range messageIDs {
		items[i] = ContextItem{ItemType: "message", MessageID: id}
	}
	return s.appendContextItems(ctx, convID, items)
}

// AppendContextSummary appends a summary to context_items at next ordinal.
func (s *Store) AppendContextSummary(ctx context.Context, convID int64, summaryID string) error {
	return s.appendContextItems(ctx, convID, []ContextItem{
		{ItemType: "summary", SummaryID: summaryID},
	})
}

func (s *Store) appendContextItems(ctx context.Context, convID int64, items []ContextItem) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	maxOrd, err := s.GetMaxOrdinalTx(ctx, tx, convID)
	if err != nil {
		return err
	}

	ordinal := maxOrd + OrdinalStep
	for _, item := range items {
		item.ConversationID = convID
		item.Ordinal = ordinal

		// Resolve token count if not set
		tokenCount := item.TokenCount
		if tokenCount == 0 {
			tokenCount = s.resolveItemTokenCountTx(ctx, tx, item)
		}

		_, err = tx.ExecContext(ctx,
			`INSERT INTO context_items (conversation_id, ordinal, item_type, summary_id, message_id, token_count)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			convID, ordinal, item.ItemType,
			nullString(item.SummaryID), nullInt64(item.MessageID),
			tokenCount,
		)
		if err != nil {
			return err
		}
		ordinal += OrdinalStep
	}
	return tx.Commit()
}

// resolveItemTokenCountTx looks up token count within a transaction.
func (s *Store) resolveItemTokenCountTx(ctx context.Context, tx *sql.Tx, item ContextItem) int {
	if item.ItemType == "message" && item.MessageID > 0 {
		var tc int
		err := tx.QueryRowContext(ctx,
			"SELECT token_count FROM messages WHERE message_id = ?", item.MessageID,
		).Scan(&tc)
		if err == nil {
			return tc
		}
	}
	if item.ItemType == "summary" && item.SummaryID != "" {
		var tc int
		err := tx.QueryRowContext(ctx,
			"SELECT token_count FROM summaries WHERE summary_id = ?", item.SummaryID,
		).Scan(&tc)
		if err == nil {
			return tc
		}
	}
	return 0
}

// ReplaceContextRangeWithSummary atomically replaces a range of context items with a summary.
// If ordinal gap is exhausted, triggers resequencing (spec lines 1204-1209).
func (s *Store) ReplaceContextRangeWithSummary(
	ctx context.Context,
	convID int64,
	startOrdinal, endOrdinal int,
	summaryID string,
) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Delete the range
	_, err = tx.ExecContext(ctx,
		"DELETE FROM context_items WHERE conversation_id = ? AND ordinal >= ? AND ordinal <= ?",
		convID, startOrdinal, endOrdinal,
	)
	if err != nil {
		return err
	}

	// Insert summary at midpoint of replaced range
	midpoint := (startOrdinal + endOrdinal) / 2

	// Check if midpoint conflicts with existing ordinal
	var conflict bool
	var existingOrd int
	err = tx.QueryRowContext(ctx,
		"SELECT ordinal FROM context_items WHERE conversation_id = ? AND ordinal = ?",
		convID, midpoint,
	).Scan(&existingOrd)
	if err == nil {
		conflict = true
	}

	if conflict {
		// Gap exhausted, need resequence (spec lines 1204-1209)
		err = s.resequenceContextItemsTx(ctx, tx, convID, summaryID)
		if err != nil {
			return fmt.Errorf("resequence: %w", err)
		}
	} else {
		// Normal insert at midpoint with token_count from summary
		_, err = tx.ExecContext(ctx,
			`INSERT INTO context_items (conversation_id, ordinal, item_type, summary_id, token_count)
			 SELECT ?, ?, 'summary', ?, token_count FROM summaries WHERE summary_id = ?`,
			convID, midpoint, summaryID, summaryID,
		)
		if err != nil {
			return err
		}
	}

	return tx.Commit()
}

// ReplaceContextItemsWithSummary replaces specific context items (by summary_id) with a new summary.
// Use this when candidates are not contiguous in ordinal space to avoid deleting non-candidate items.
func (s *Store) ReplaceContextItemsWithSummary(
	ctx context.Context,
	convID int64,
	summaryIDs []string,
	newSummaryID string,
) error {
	if len(summaryIDs) == 0 {
		return nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Find the ordinals of items to delete and calculate midpoint
	placeholders := make([]string, len(summaryIDs))
	args := make([]any, len(summaryIDs)+1)
	args[0] = convID
	for i, sid := range summaryIDs {
		placeholders[i] = "?"
		args[i+1] = sid
	}

	query := fmt.Sprintf(
		"SELECT ordinal FROM context_items WHERE conversation_id = ? AND summary_id IN (%s) ORDER BY ordinal",
		strings.Join(placeholders, ","),
	)
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}

	var ordinals []int
	for rows.Next() {
		var ord int
		if scanErr := rows.Scan(&ord); scanErr != nil {
			_ = rows.Close()
			return scanErr
		}
		ordinals = append(ordinals, ord)
	}
	rowsErr := rows.Err()
	_ = rows.Close()
	if rowsErr != nil {
		return rowsErr
	}

	if len(ordinals) == 0 {
		return nil
	}

	midpoint := (ordinals[0] + ordinals[len(ordinals)-1]) / 2

	// Delete the specific items by summary_id
	deleteQuery := fmt.Sprintf(
		"DELETE FROM context_items WHERE conversation_id = ? AND summary_id IN (%s)",
		strings.Join(placeholders, ","),
	)
	_, err = tx.ExecContext(ctx, deleteQuery, args...)
	if err != nil {
		return err
	}

	// Check if midpoint conflicts with existing ordinal
	var conflict bool
	var existingOrd int
	err = tx.QueryRowContext(ctx,
		"SELECT ordinal FROM context_items WHERE conversation_id = ? AND ordinal = ?",
		convID, midpoint,
	).Scan(&existingOrd)
	if err == nil {
		conflict = true
	}

	if conflict {
		// Gap exhausted, need resequence
		err = s.resequenceContextItemsTx(ctx, tx, convID, newSummaryID)
		if err != nil {
			return fmt.Errorf("resequence: %w", err)
		}
	} else {
		// Normal insert at midpoint
		_, err = tx.ExecContext(ctx,
			`INSERT INTO context_items (conversation_id, ordinal, item_type, summary_id, token_count)
			 SELECT ?, ?, 'summary', ?, token_count FROM summaries WHERE summary_id = ?`,
			convID, midpoint, newSummaryID, newSummaryID,
		)
		if err != nil {
			return err
		}
	}

	return tx.Commit()
}

// resequenceContextItemsTx renumbers context_items with fresh OrdinalStep gaps.
// Uses temp negative ordinals to avoid PRIMARY KEY constraint violations (spec lines 1240-1247).
func (s *Store) resequenceContextItemsTx(ctx context.Context, tx *sql.Tx, convID int64, newSummaryID string) error {
	// Get all remaining items sorted by current ordinal
	rows, err := tx.QueryContext(
		ctx,
		"SELECT ordinal, item_type, summary_id, message_id, token_count FROM context_items WHERE conversation_id = ? ORDER BY ordinal",
		convID,
	)
	if err != nil {
		return err
	}

	type item struct {
		ordinal    int
		itemType   string
		summaryID  string
		messageID  int64
		tokenCount int
	}
	var items []item
	for rows.Next() {
		var i item
		var sid sql.NullString
		var mid sql.NullInt64
		var scanErr error
		if scanErr = rows.Scan(&i.ordinal, &i.itemType, &sid, &mid, &i.tokenCount); scanErr != nil {
			_ = rows.Close()
			return scanErr
		}
		if sid.Valid {
			i.summaryID = sid.String
		}
		if mid.Valid {
			i.messageID = mid.Int64
		}
		items = append(items, i)
	}
	rowsErr := rows.Err()
	_ = rows.Close()
	if rowsErr != nil {
		return rowsErr
	}

	// Step 1: Move all items to temp negative ordinals
	tempOrd := -1
	for _, i := range items {
		_, execErr := tx.ExecContext(ctx,
			"UPDATE context_items SET ordinal = ? WHERE conversation_id = ? AND ordinal = ?",
			tempOrd, convID, i.ordinal,
		)
		if execErr != nil {
			return execErr
		}
		tempOrd--
	}

	// Step 2: Insert new summary at the end with positive ordinal
	// Include token_count from summaries table
	newOrd := (len(items) + 1) * OrdinalStep
	_, err = tx.ExecContext(ctx,
		`INSERT INTO context_items (conversation_id, ordinal, item_type, summary_id, token_count)
		 SELECT ?, ?, 'summary', ?, token_count FROM summaries WHERE summary_id = ?`,
		convID, newOrd, newSummaryID, newSummaryID,
	)
	if err != nil {
		return err
	}

	// Step 3: Update each temp item to its final positive ordinal
	// Use specific temp ordinal matching (not ordinal < 0) to avoid updating all items
	finalOrd := OrdinalStep
	tempOrd = -1 // Reset to first temp ordinal (already declared in Step 1)
	for range items {
		_, execErr := tx.ExecContext(ctx,
			"UPDATE context_items SET ordinal = ? WHERE conversation_id = ? AND ordinal = ?",
			finalOrd, convID, tempOrd,
		)
		if execErr != nil {
			return execErr
		}
		finalOrd += OrdinalStep
		tempOrd--
	}

	return nil
}

// GetContextTokenCount returns total token count for all items in context.
func (s *Store) GetContextTokenCount(ctx context.Context, convID int64) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx,
		"SELECT COALESCE(SUM(token_count), 0) FROM context_items WHERE conversation_id = ?",
		convID,
	).Scan(&count)
	return count, err
}

// GetMaxOrdinal returns the highest ordinal in context_items for a conversation.
func (s *Store) GetMaxOrdinal(ctx context.Context, convID int64) (int, error) {
	var maxOrd sql.NullInt64
	err := s.db.QueryRowContext(ctx,
		"SELECT MAX(ordinal) FROM context_items WHERE conversation_id = ?",
		convID,
	).Scan(&maxOrd)
	if err != nil {
		return 0, err
	}
	if !maxOrd.Valid {
		return 0, nil
	}
	return int(maxOrd.Int64), nil
}

// GetMaxOrdinalTx returns the highest ordinal within a transaction.
func (s *Store) GetMaxOrdinalTx(ctx context.Context, tx *sql.Tx, convID int64) (int, error) {
	var maxOrd sql.NullInt64
	err := tx.QueryRowContext(ctx,
		"SELECT MAX(ordinal) FROM context_items WHERE conversation_id = ?",
		convID,
	).Scan(&maxOrd)
	if err != nil {
		return 0, err
	}
	if !maxOrd.Valid {
		return 0, nil
	}
	return int(maxOrd.Int64), nil
}

// GetDistinctDepthsInContext returns distinct depth levels of summaries currently in context.
// maxOrdinalExclusive filters out summaries with ordinal >= this value (0 = no filter).
func (s *Store) GetDistinctDepthsInContext(ctx context.Context, convID int64, maxOrdinalExclusive int) ([]int, error) {
	query := `SELECT DISTINCT s.depth
		FROM context_items ci
		JOIN summaries s ON s.summary_id = ci.summary_id
		WHERE ci.conversation_id = ? AND ci.item_type = 'summary'`
	args := []any{convID}

	if maxOrdinalExclusive > 0 {
		query += " AND ci.ordinal < ?"
		args = append(args, maxOrdinalExclusive)
	}

	query += " ORDER BY s.depth"

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("get distinct depths: %w", err)
	}
	defer rows.Close()

	var depths []int
	for rows.Next() {
		var d int
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		depths = append(depths, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return depths, nil
}

func generateSummaryID(content string, t time.Time) string {
	var nonce [4]byte
	_, _ = rand.Read(nonce[:])
	sum := sha256.Sum256([]byte(content))
	return fmt.Sprintf("sum_%x_%s_%s", t.UTC().UnixNano(), hex.EncodeToString(sum[:4]), hex.EncodeToString(nonce[:]))
}

func isUniqueViolation(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "UNIQUE constraint failed") ||
		strings.Contains(err.Error(), "constraint failed"))
}

func normalizeMessageCreatedAt(createdAt time.Time) time.Time {
	if createdAt.IsZero() {
		return time.Time{}
	}
	return createdAt.UTC().Truncate(time.Second)
}

func formatSQLiteTime(t time.Time) string {
	return normalizeMessageCreatedAt(t).Format(sqliteTimeLayout)
}

func parseSQLiteTime(raw string) time.Time {
	parsed, _ := time.Parse(sqliteTimeLayout, raw)
	return parsed
}

func nullString(s string) sql.NullString {
	return sql.NullString{String: s, Valid: s != ""}
}

func nullInt64(n int64) sql.NullInt64 {
	return sql.NullInt64{Int64: n, Valid: n != 0}
}
