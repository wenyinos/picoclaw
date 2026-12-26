package memstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// expandableRelations are the edge types allowed to pull context into a
// prompt. supersedes/contradicts are for inspection only: injecting them
// would surface outdated or conflicting text.
var expandableRelations = map[string]bool{
	RelRelatedTo:    true,
	RelCausedBy:     true,
	RelInfluencedBy: true,
	RelFulfilledBy:  true,
	RelNextScene:    true,
	RelPartOf:       true,
}

// AddRelation inserts a typed edge between two memories.
func (s *Store) AddRelation(ctx context.Context, r Relation) error {
	if strings.TrimSpace(r.SourceID) == "" || strings.TrimSpace(r.TargetID) == "" {
		return fmt.Errorf("memstore: relation needs source_id and target_id")
	}
	if !expandableRelations[r.RelationType] &&
		r.RelationType != RelSupersedes && r.RelationType != RelContradicts {
		return fmt.Errorf("memstore: unknown relation type %q", r.RelationType)
	}
	if r.CreatedAt == 0 {
		r.CreatedAt = nowMillis()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := insertRelation(ctx, tx, r); err != nil {
		return err
	}
	if err := s.bumpRevision(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// ListRelations returns edges that touch an entry.
func (s *Store) ListRelations(ctx context.Context, entryID string, limit int) ([]Relation, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id,source_id,target_id,relation_type,confidence,source_type,created_at
		 FROM memory_relations WHERE source_id=? OR target_id=?
		 ORDER BY created_at LIMIT ?`, entryID, entryID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Relation
	for rows.Next() {
		var r Relation
		if err := rows.Scan(&r.ID, &r.SourceID, &r.TargetID, &r.RelationType,
			&r.Confidence, &r.SourceType, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ExpandOneHop pulls at most perSeed related memories per seed, with a global
// cap of 12. Every target is re-checked for status, realm, scope and audience;
// there is no "retrieve first, filter later" path.
func (s *Store) ExpandOneHop(ctx context.Context, seeds []Entry, perSeed int, filter SearchOptions) ([]Entry, error) {
	if len(seeds) == 0 {
		return nil, nil
	}
	if perSeed <= 0 {
		perSeed = 3
	}
	const globalCap = 12
	seen := map[string]bool{}
	for _, seed := range seeds {
		seen[seed.ID] = true
	}
	domainID := strings.TrimSpace(filter.DomainID)
	if domainID == "" {
		domainID = DomainLegacyUnassigned
	}
	audience, audienceArgs := audienceSQLFor(filter.ChatKindHint, filter.Channel, filter.PrivateChannelExclusions)
	var out []Entry
	for _, seed := range seeds {
		// Visibility is part of the edge query: taking the top N edges and
		// filtering afterwards lets invisible neighbours starve the visible
		// ones (B07/B10).
		q := `SELECT r.target_id, r.relation_type, r.source_type
		      FROM memory_relations r
		      JOIN entries e ON e.id = r.target_id
		      WHERE r.source_id=?
		        AND r.relation_type IN ('related_to','caused_by','influenced_by','fulfilled_by','next_scene','part_of')
		        AND e.status='active' AND e.realm <> 'unknown'
		        AND e.domain_id=? AND ` + audience
		args := []any{seed.ID, domainID}
		args = append(args, audienceArgs...)
		if filter.Realm != "" {
			q += ` AND e.realm=?`
			args = append(args, filter.Realm)
		}
		if !filter.IncludeFic {
			q += ` AND e.realm IN ('real','work')`
		}
		if isSharedChatKind(filter.ChatKindHint) {
			q += ` AND e.realm='real'`
		}
		if filter.Scope != "" {
			q += ` AND e.scope=?`
			args = append(args, filter.Scope)
		}
		if filter.Layer != "" {
			q += ` AND e.layer=?`
			args = append(args, filter.Layer)
		} else if !filter.AllLayers {
			q += ` AND e.layer IN ('relationship','episodic','procedural')`
		}
		if filter.ExcludeExpired {
			q += ` AND (e.expires_at IS NULL OR e.expires_at > ?)`
			args = append(args, s.now())
		}
		q += ` ORDER BY r.confidence DESC, r.created_at DESC LIMIT ?`
		args = append(args, perSeed)
		rows, err := s.db.QueryContext(ctx, q, args...)
		if err != nil {
			return nil, err
		}
		type edge struct{ id, relType, sourceType string }
		var edges []edge
		for rows.Next() {
			var e edge
			if err := rows.Scan(&e.id, &e.relType, &e.sourceType); err != nil {
				_ = rows.Close()
				return nil, err
			}
			edges = append(edges, e)
		}
		_ = rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		if len(edges) == 0 {
			continue
		}
		edgeIDs := make([]string, 0, len(edges))
		for _, e := range edges {
			if !seen[e.id] {
				edgeIDs = append(edgeIDs, e.id)
			}
		}
		loaded, err := s.loadEntriesByIDs(ctx, edgeIDs, "1=1", nil)
		if err != nil {
			return nil, err
		}
		for _, e := range edges {
			if len(out) >= globalCap {
				return out, nil
			}
			if seen[e.id] {
				continue
			}
			target, ok := loaded[e.id]
			if !ok {
				continue
			}
			if target.Status != StatusActive {
				continue
			}
			if target.Realm == RealmFictional && !filter.IncludeFic {
				continue
			}
			if target.Realm == RealmUnknown {
				continue
			}
			if filter.Realm != "" && target.Realm != filter.Realm {
				continue
			}
			if isSharedChatKind(filter.ChatKindHint) && target.Realm != RealmReal {
				continue
			}
			if filter.Scope != "" && target.Scope != filter.Scope {
				continue
			}
			if filter.Layer != "" && target.Layer != filter.Layer {
				continue
			}
			if !filter.AllLayers && filter.Layer == "" &&
				target.Layer != LayerRelationship && target.Layer != LayerEpisodic && target.Layer != LayerProcedural {
				continue
			}
			if filter.ExcludeExpired && target.ExpiresAt != nil && *target.ExpiresAt <= s.now() {
				continue
			}
			if !audienceAllowed(target.Audience, filter.Channel, filter.PrivateChannelExclusions) {
				continue
			}
			if target.Attributes == nil {
				target.Attributes = map[string]any{}
			} else {
				attrs := make(map[string]any, len(target.Attributes)+2)
				for k, v := range target.Attributes {
					attrs[k] = v
				}
				target.Attributes = attrs
			}
			target.Attributes["relation_source"] = e.sourceType
			target.Attributes["relation_type"] = e.relType
			seen[target.ID] = true
			out = append(out, target)
		}
	}
	return out, nil
}

// LoadCapsule renders a scene capsule in ordinal order. A fictional capsule
// returns empty as a whole for public channels or when fictional injection is
// off; individual items never leak through.
func (s *Store) LoadCapsule(
	ctx context.Context,
	clusterID, channel string,
	privateChannels []string,
	injectFictional bool,
	budget int,
) (CapsuleResult, error) {
	return s.LoadCapsuleFor(ctx, clusterID, channel, "", privateChannels, injectFictional, budget)
}

// ResolveCapsulePresetID maps a built-in capsule preset name to a
// domain-scoped cluster id. Legacy domain keeps the historical IDs.
func ResolveCapsulePresetID(domainID, preset string) string {
	preset = strings.TrimSpace(preset)
	if preset == "" {
		return ""
	}
	domainID = normalizeCompanionDomain(domainID)
	switch preset {
	case "fictional_t0", "capsule:fictional_t0":
		if domainID == DomainLegacyUnassigned {
			return "capsule:fictional_t0"
		}
		return "capsule:" + domainID + ":fictional_t0"
	case "fictional_t0_compact", "capsule:fictional_t0_compact":
		if domainID == DomainLegacyUnassigned {
			return "capsule:fictional_t0_compact"
		}
		return "capsule:" + domainID + ":fictional_t0_compact"
	default:
		return preset
	}
}

func entryDomainMatches(storedDomain, reqDomain string) bool {
	storedDomain = strings.TrimSpace(storedDomain)
	reqDomain = normalizeCompanionDomain(reqDomain)
	if reqDomain == DomainLegacyUnassigned {
		return storedDomain == "" || storedDomain == DomainLegacyUnassigned
	}
	return storedDomain == reqDomain
}

// LoadCapsuleFor applies the trusted chat kind to every capsule item. A
// group/public chat never receives private or fictional capsule content.
func (s *Store) LoadCapsuleFor(
	ctx context.Context,
	clusterID, channel, chatKind string,
	privateChannels []string,
	injectFictional bool,
	budget int,
) (CapsuleResult, error) {
	return s.LoadCapsuleForDomain(
		ctx, clusterID, DomainLegacyUnassigned, channel, chatKind, privateChannels, injectFictional, budget,
	)
}

// LoadCapsuleForDomain renders a scene capsule strictly scoped to one memory
// domain. Missing or cross-domain capsules return the same "not found" error to
// prevent cross-domain enumeration.
func (s *Store) LoadCapsuleForDomain(
	ctx context.Context,
	clusterID, domainID, channel, chatKind string,
	privateChannels []string,
	injectFictional bool,
	budget int,
) (CapsuleResult, error) {
	clusterID = strings.TrimSpace(clusterID)
	if clusterID == "" {
		return CapsuleResult{}, fmt.Errorf("memstore: capsule id is required")
	}
	domainID = normalizeCompanionDomain(domainID)
	if budget <= 0 {
		budget = 1200
	}
	var c Cluster
	err := s.db.QueryRowContext(ctx,
		`SELECT id,realm,title,topic,status,created_at,updated_at,domain_id
		 FROM memory_clusters WHERE id=?`,
		clusterID).Scan(&c.ID, &c.Realm, &c.Title, &c.Topic, &c.Status, &c.CreatedAt, &c.UpdatedAt, &c.DomainID)
	if errors.Is(err, sql.ErrNoRows) {
		return CapsuleResult{}, fmt.Errorf("memstore: capsule %q not found", clusterID)
	}
	if err != nil {
		return CapsuleResult{}, err
	}
	if !entryDomainMatches(c.DomainID, domainID) {
		return CapsuleResult{}, fmt.Errorf("memstore: capsule %q not found", clusterID)
	}
	result := CapsuleResult{ID: c.ID, Title: c.Title}
	if isSharedChatKind(chatKind) && c.Realm != RealmReal {
		return result, nil
	}
	if c.Realm == RealmFictional {
		if !injectFictional || !chatKindAllowsPrivate(chatKind) ||
			!channelIsPrivate(channel, privateChannels) {
			return result, nil
		}
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT entry_id, ordinal FROM memory_cluster_members
		 WHERE cluster_id=? ORDER BY ordinal`, clusterID)
	if err != nil {
		return CapsuleResult{}, err
	}
	type member struct {
		id      string
		ordinal int
	}
	var members []member
	for rows.Next() {
		var m member
		if err := rows.Scan(&m.id, &m.ordinal); err != nil {
			_ = rows.Close()
			return CapsuleResult{}, err
		}
		members = append(members, m)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return CapsuleResult{}, err
	}

	memberIDs := make([]string, 0, len(members))
	for _, m := range members {
		memberIDs = append(memberIDs, m.id)
	}
	loaded, err := s.loadEntriesByIDs(ctx, memberIDs, "1=1", nil)
	if err != nil {
		return CapsuleResult{}, err
	}

	for _, m := range members {
		e, ok := loaded[m.id]
		if !ok {
			continue
		}
		if e.Status != StatusActive {
			continue
		}
		if e.Realm == RealmFictional && !injectFictional {
			continue
		}
		if isSharedChatKind(chatKind) && e.Realm != RealmReal {
			continue
		}
		if !entryDomainMatches(e.DomainID, domainID) {
			continue
		}
		if e.ExpiresAt != nil && *e.ExpiresAt <= s.now() {
			continue
		}
		if !audienceAllowedForChat(e.Audience, chatKind, channel, privateChannels) {
			continue
		}
		text := strings.TrimSpace(e.Text)
		tokens := EstimateTokens(text)
		if result.TotalTokens+tokens > budget {
			result.Truncated = true
			break
		}
		result.Items = append(result.Items, CapsuleItem{
			EntryID: e.ID, Ordinal: m.ordinal, Layer: e.Layer, Realm: e.Realm,
			Text: text, Tokens: tokens,
		})
		result.TotalTokens += tokens
	}
	return result, nil
}

// CapsuleText renders a capsule as a prompt-ready block.
func (c CapsuleResult) CapsuleText() string {
	if len(c.Items) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("## 场景胶囊 · " + c.Title)
	for _, item := range c.Items {
		b.WriteString("\n- " + strings.TrimSpace(item.Text))
	}
	return b.String()
}

func nowMillis() int64 { return time.Now().UnixMilli() }
