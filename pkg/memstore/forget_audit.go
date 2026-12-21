package memstore

import (
	"context"
)

// ForgetAuditItem is metadata-only: it never includes memory text.
type ForgetAuditItem struct {
	OperationID  int64  `json:"operation_id"`
	TargetID     string `json:"target_entry_id"`
	ContentHash  string `json:"content_hash"`
	CreatedAt    int64  `json:"created_at"`
	TargetExists bool   `json:"target_exists"`
	DomainID     string `json:"domain_id,omitempty"`
	RowRevision  int64  `json:"row_revision,omitempty"`
}

// ForgetAuditReport describes historical forget operations. It is report-only:
// content_hash has no domain and cannot be converted into a ledger selector, so
// no automatic deletion is derived from this data.
type ForgetAuditReport struct {
	Total          int               `json:"total"`
	TargetsPresent int               `json:"targets_present"`
	TargetsGone    int               `json:"targets_gone"`
	MissingTarget  int               `json:"missing_target_id"`
	NonLegacy      int               `json:"targets_non_legacy"`
	Items          []ForgetAuditItem `json:"items"`
}

// AuditHistoricalForgets scans memory_operations without mutating data. A
// target still being present means a restore or later write recreated the ID;
// an operator must review it explicitly before any new deletion.
func (s *Store) AuditHistoricalForgets(ctx context.Context, limit int) (ForgetAuditReport, error) {
	if err := s.checkReady(); err != nil {
		return ForgetAuditReport{}, err
	}
	if limit <= 0 || limit > 5000 {
		limit = 1000
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id,target_entry_id,content_hash,created_at
		 FROM memory_operations WHERE operation='forget'
		 ORDER BY id LIMIT ?`, limit)
	if err != nil {
		return ForgetAuditReport{}, err
	}
	var items []ForgetAuditItem
	for rows.Next() {
		var item ForgetAuditItem
		if err := rows.Scan(&item.OperationID, &item.TargetID, &item.ContentHash, &item.CreatedAt); err != nil {
			_ = rows.Close()
			return ForgetAuditReport{}, err
		}
		items = append(items, item)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return ForgetAuditReport{}, err
	}
	report := ForgetAuditReport{Items: items}
	type entryMeta struct {
		domainID string
		revision int64
	}
	uniqueIDs := make([]string, 0, len(report.Items))
	seen := make(map[string]bool, len(report.Items))
	for _, item := range report.Items {
		if item.TargetID == "" || seen[item.TargetID] {
			continue
		}
		seen[item.TargetID] = true
		uniqueIDs = append(uniqueIDs, item.TargetID)
	}
	metaByID := make(map[string]entryMeta, len(uniqueIDs))
	const batchSize = 400
	for start := 0; start < len(uniqueIDs); start += batchSize {
		end := start + batchSize
		if end > len(uniqueIDs) {
			end = len(uniqueIDs)
		}
		chunk := uniqueIDs[start:end]
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}
		eRows, err := s.db.QueryContext(ctx,
			`SELECT id,domain_id,row_revision FROM entries WHERE id IN (`+placeholders(len(chunk))+`)`, args...)
		if err != nil {
			return ForgetAuditReport{}, err
		}
		for eRows.Next() {
			var id, domainID string
			var revision int64
			if err := eRows.Scan(&id, &domainID, &revision); err != nil {
				_ = eRows.Close()
				return ForgetAuditReport{}, err
			}
			metaByID[id] = entryMeta{domainID: domainID, revision: revision}
		}
		if err := eRows.Err(); err != nil {
			_ = eRows.Close()
			return ForgetAuditReport{}, err
		}
		_ = eRows.Close()
	}
	for i := range report.Items {
		item := &report.Items[i]
		report.Total++
		if item.TargetID == "" {
			report.MissingTarget++
			continue
		}
		meta, ok := metaByID[item.TargetID]
		if !ok {
			report.TargetsGone++
			continue
		}
		item.TargetExists = true
		item.DomainID = meta.domainID
		item.RowRevision = meta.revision
		report.TargetsPresent++
		if meta.domainID != DomainLegacyUnassigned {
			report.NonLegacy++
		}
	}
	return report, nil
}
