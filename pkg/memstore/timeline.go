package memstore

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
)

// TimelineItem represents one dated entry, milestone, or stage cluster on a
// domain's shared-experience timeline.
type TimelineItem struct {
	Kind          string `json:"kind"` // entry | milestone | cluster
	Timestamp     int64  `json:"timestamp"`
	EndTimestamp  *int64 `json:"end_timestamp,omitempty"`
	Title         string `json:"title,omitempty"`
	Text          string `json:"text,omitempty"`
	Realm         string `json:"realm"`
	Layer         string `json:"layer,omitempty"`
	Audience      string `json:"audience,omitempty"`
	DomainID      string `json:"domain_id"`
	EntryID       string `json:"entry_id,omitempty"`
	ClusterID     string `json:"cluster_id,omitempty"`
	EvidenceCount int    `json:"evidence_count"`
}

// TimelineOptions filters timeline queries at the SQL layer.
type TimelineOptions struct {
	DomainID string
	Realm    string
	Audience string
	StartAt  *int64
	EndAt    *int64
	Limit    int
}

// ListTimeline aggregates dated active entries (and milestones) with active
// stage clusters for one domain. All permission filters (domain_id, realm,
// audience, status='active') are enforced directly in SQL.
func (s *Store) ListTimeline(ctx context.Context, opts TimelineOptions) ([]TimelineItem, error) {
	if err := s.checkReady(); err != nil {
		return nil, err
	}
	domainID := normalizeCompanionDomain(opts.DomainID)
	realm := strings.TrimSpace(opts.Realm)
	audience := strings.TrimSpace(opts.Audience)
	limit := opts.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}

	items := make([]TimelineItem, 0)

	entryItems, err := s.listTimelineEntries(ctx, domainID, realm, audience, opts.StartAt, opts.EndAt, limit)
	if err != nil {
		return nil, err
	}
	items = append(items, entryItems...)

	// memory_clusters has no audience column; only include clusters when no
	// narrower private audience filter is requested.
	if audience == "" || strings.EqualFold(audience, "all") {
		clusterItems, err := s.listTimelineClusters(ctx, domainID, realm, opts.StartAt, opts.EndAt, limit)
		if err != nil {
			return nil, err
		}
		items = append(items, clusterItems...)
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].Timestamp != items[j].Timestamp {
			return items[i].Timestamp > items[j].Timestamp
		}
		if items[i].Kind != items[j].Kind {
			return items[i].Kind < items[j].Kind
		}
		if items[i].EntryID != items[j].EntryID {
			return items[i].EntryID < items[j].EntryID
		}
		return items[i].ClusterID < items[j].ClusterID
	})

	if len(items) > limit {
		items = items[:limit]
	}
	return items, nil
}

func (s *Store) listTimelineEntries(
	ctx context.Context,
	domainID, realm, audience string,
	startAt, endAt *int64,
	limit int,
) ([]TimelineItem, error) {
	conds := []string{
		"status='active'",
		"(event_at IS NOT NULL OR event_start IS NOT NULL OR facet=?)",
	}
	args := []any{FacetMilestone}

	if domainID == DomainLegacyUnassigned {
		conds = append(conds, "(domain_id=? OR domain_id='')")
		args = append(args, domainID)
	} else {
		conds = append(conds, "domain_id=?")
		args = append(args, domainID)
	}
	if realm != "" {
		conds = append(conds, "realm=?")
		args = append(args, realm)
	}
	if audience != "" {
		conds = append(conds, "audience=?")
		args = append(args, audience)
	}
	if startAt != nil {
		conds = append(conds, "COALESCE(event_at, event_start, created_at) >= ?")
		args = append(args, *startAt)
	}
	if endAt != nil {
		conds = append(conds, "COALESCE(event_at, event_start, created_at) <= ?")
		args = append(args, *endAt)
	}

	query := `SELECT id, realm, layer, audience, domain_id, facet, text,
	                 COALESCE(event_at, event_start, created_at) AS ts,
	                 event_end,
	                 COALESCE((SELECT COUNT(*) FROM sources WHERE entry_id=entries.id), 0) AS evidence_count
	          FROM entries
	          WHERE ` + strings.Join(conds, " AND ") + `
	          ORDER BY ts DESC, id ASC
	          LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("memstore: list timeline entries: %w", err)
	}
	defer rows.Close()

	var out []TimelineItem
	for rows.Next() {
		var (
			item      TimelineItem
			facet     string
			eventEnd  sql.NullInt64
			rowDomain string
		)
		if err := rows.Scan(
			&item.EntryID,
			&item.Realm,
			&item.Layer,
			&item.Audience,
			&rowDomain,
			&facet,
			&item.Text,
			&item.Timestamp,
			&eventEnd,
			&item.EvidenceCount,
		); err != nil {
			// Skip rows that disappear concurrently while scanning.
			if err == sql.ErrNoRows {
				continue
			}
			return nil, fmt.Errorf("memstore: scan timeline entry: %w", err)
		}
		if strings.TrimSpace(item.EntryID) == "" {
			continue
		}
		if eventEnd.Valid {
			v := eventEnd.Int64
			item.EndTimestamp = &v
		}
		item.DomainID = normalizeCompanionDomain(rowDomain)
		if facet == FacetMilestone {
			item.Kind = "milestone"
		} else {
			item.Kind = "entry"
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("memstore: iterate timeline entries: %w", err)
	}
	return out, nil
}

func (s *Store) listTimelineClusters(
	ctx context.Context,
	domainID, realm string,
	startAt, endAt *int64,
	limit int,
) ([]TimelineItem, error) {
	conds := []string{
		"status='active'",
		"(stage_start IS NOT NULL OR stage_end IS NOT NULL)",
	}
	args := []any{}

	if domainID == DomainLegacyUnassigned {
		conds = append(conds, "(domain_id=? OR domain_id='')")
		args = append(args, domainID)
	} else {
		conds = append(conds, "domain_id=?")
		args = append(args, domainID)
	}
	if realm != "" {
		conds = append(conds, "realm=?")
		args = append(args, realm)
	}
	if startAt != nil {
		conds = append(conds, "COALESCE(stage_start, stage_end) >= ?")
		args = append(args, *startAt)
	}
	if endAt != nil {
		conds = append(conds, "COALESCE(stage_start, stage_end) <= ?")
		args = append(args, *endAt)
	}

	query := `SELECT id, realm, domain_id, title, topic,
	                 COALESCE(stage_start, stage_end) AS ts,
	                 stage_end,
	                 COALESCE((SELECT COUNT(*) FROM memory_cluster_members m WHERE m.cluster_id=memory_clusters.id), 0) AS evidence_count
	          FROM memory_clusters
	          WHERE ` + strings.Join(conds, " AND ") + `
	          ORDER BY ts DESC, id ASC
	          LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("memstore: list timeline clusters: %w", err)
	}
	defer rows.Close()

	var out []TimelineItem
	for rows.Next() {
		var (
			item      TimelineItem
			stageEnd  sql.NullInt64
			rowDomain string
		)
		if err := rows.Scan(
			&item.ClusterID,
			&item.Realm,
			&rowDomain,
			&item.Title,
			&item.Text,
			&item.Timestamp,
			&stageEnd,
			&item.EvidenceCount,
		); err != nil {
			if err == sql.ErrNoRows {
				continue
			}
			return nil, fmt.Errorf("memstore: scan timeline cluster: %w", err)
		}
		if strings.TrimSpace(item.ClusterID) == "" {
			continue
		}
		if stageEnd.Valid {
			v := stageEnd.Int64
			item.EndTimestamp = &v
		}
		item.DomainID = normalizeCompanionDomain(rowDomain)
		item.Kind = "cluster"
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("memstore: iterate timeline clusters: %w", err)
	}
	return out, nil
}
