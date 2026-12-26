package memstore

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// BuildFixedContext renders the fixed blocks for a private-chat caller. It is
// kept for CLI/tests; request paths must pass the trusted chat kind through
// BuildFixedContextFor so a group chat cannot inherit private blocks.
func (s *Store) BuildFixedContext(
	ctx context.Context,
	budget int,
	injectFictional bool,
	channel string,
	privateChannels []string,
) (string, FixedUsage) {
	return s.BuildFixedContextFor(ctx, budget, injectFictional, channel, "", privateChannels)
}

// BuildFixedContextFor renders persona, relationship, profile and boundary
// blocks and returns the real token usage. Group/public chat kinds only receive
// audience ""/"all" content; relationship state is omitted entirely.
func (s *Store) BuildFixedContextFor(
	ctx context.Context,
	budget int,
	injectFictional bool,
	channel, chatKind string,
	privateChannels []string,
) (string, FixedUsage) {
	return s.BuildFixedContextForDomain(ctx, budget, injectFictional, channel, chatKind, privateChannels, "")
}

// BuildFixedContextForDomain is BuildFixedContextFor scoped to one memory
// domain. Persona stays chat-bound (personas carry no domain column); profile,
// relationship state and boundaries are read from domainID. An empty domain
// falls back to the isolated legacy partition, never to a whole-database view.
func (s *Store) BuildFixedContextForDomain(
	ctx context.Context,
	budget int,
	injectFictional bool,
	channel, chatKind string,
	privateChannels []string,
	domainID string,
) (string, FixedUsage) {
	text, usage, _ := s.BuildFixedContextForDomainWithManifest(
		ctx, budget, injectFictional, channel, chatKind, privateChannels, domainID,
	)
	return text, usage
}

// BuildFixedContextForDomainWithManifest is BuildFixedContextForDomain plus a
// MemoryUseManifest describing every persona, relationship key, and entry that
// actually entered the rendered prompt.
func (s *Store) BuildFixedContextForDomainWithManifest(
	ctx context.Context,
	budget int,
	injectFictional bool,
	channel, chatKind string,
	privateChannels []string,
	domainID string,
) (string, FixedUsage, MemoryUseManifest) {
	var usage FixedUsage
	var manifest MemoryUseManifest
	if s == nil {
		return "", usage, manifest
	}
	if strings.TrimSpace(domainID) == "" {
		domainID = DomainLegacyUnassigned
	}
	manifest.DomainID = domainID
	manifest.Purpose = "fixed_context"
	manifest.PolicyRevision = s.revision.Load()
	if budget <= 0 {
		budget = 600
	}
	var parts []string
	var activePersona *Persona
	if persona, err := s.GetActivePersonaForChatDomain(
		ctx,
		domainID,
		channel,
		chatKind,
		privateChannels,
		injectFictional,
	); err == nil &&
		persona != nil {
		content := strings.TrimSpace(persona.Content)
		if content != "" {
			parts = append(parts, "## 角色设定\n"+content)
			activePersona = persona
		}
	}
	var candidateRelKeys []string
	includeRelationship := chatKindAllowsPrivate(chatKind) &&
		(channel == "" || channelIsPrivate(channel, privateChannels))
	if includeRelationship {
		if rel, err := s.GetRelationshipForContext(ctx, MemoryContext{DomainID: domainID}); err == nil {
			var lines []string
			for _, r := range rel {
				// Internal companion state is rendered as prose below, never as
				// raw JSON key/value pairs.
				if isCompanionKey(r.Key) {
					continue
				}
				if !audienceAllowedForChat(r.Audience, chatKind, channel, privateChannels) {
					continue
				}
				lines = append(lines, "- "+r.Key+": "+r.Value)
				candidateRelKeys = append(candidateRelKeys, r.Key)
			}
			if s.companionMoodEnabled.Load() {
				if mood, err := s.GetCompanionMood(ctx, domainID); err == nil {
					lines = append(lines, "- 助手状态："+renderCompanionMoodLine(mood))
					candidateRelKeys = append(candidateRelKeys, "companion_mood")
				}
			}
			if s.relationshipStageEnabled.Load() {
				if st, err := s.GetRelationshipStage(ctx, domainID); err == nil {
					lines = append(lines, "- 关系阶段："+stageLabel(st.Stage))
					lines = append(lines, "- 互动尺度："+stageHint(st.Stage))
					candidateRelKeys = append(candidateRelKeys, "relationship_stage")
				}
			}
			if len(lines) > 0 {
				parts = append(parts, "## 关系状态\n"+strings.Join(lines, "\n"))
			}
		}
	}
	profile, _ := s.List(ctx, SearchOptions{
		Status: StatusActive, Layer: LayerProfile, Limit: 40,
		DomainID: domainID, Channel: channel, ChatKindHint: chatKind,
		PrivateChannelExclusions: privateChannels, ExcludeExpired: true,
	})
	now := s.now()
	var profileLines []string
	type renderedRef struct {
		line string
		ref  ManifestEntryRef
	}
	var candidateProfileRefs []renderedRef
	for _, e := range profile {
		// TTL is a usage limit, not just an archive trigger (B08): an expired
		// profile row must not be injected while it still exists.
		if e.ExpiresAt != nil && *e.ExpiresAt <= now {
			continue
		}
		if e.Realm == RealmFictional && !injectFictional {
			continue
		}
		if !audienceAllowedForChat(e.Audience, chatKind, channel, privateChannels) {
			continue
		}
		snippet := strings.TrimSpace(e.Text)
		line := "- " + snippet
		profileLines = append(profileLines, line)
		candidateProfileRefs = append(candidateProfileRefs, renderedRef{
			line: line,
			ref:  manifestEntryRefFromEntry(e, snippet),
		})
	}
	if len(profileLines) > 0 {
		parts = append(parts, "## 用户画像\n"+strings.Join(profileLines, "\n"))
	}

	// Base content may not consume the whole fixed block; boundaries need an
	// explicit share and everything is counted against one target.
	baseBudget := budget * 70 / 100
	if baseBudget < 100 {
		baseBudget = 100
	}
	// Milestones get a bounded reserve inside the base share. They cannot take
	// boundary budget, and tiny budgets skip them entirely.
	milestoneReserve := 0
	if s.narrativeEnabled.Load() {
		milestoneReserve = baseBudget / 6
		if milestoneReserve > 60 {
			milestoneReserve = 60
		}
		if milestoneReserve < 20 {
			milestoneReserve = 0
		}
	}
	trimBudget := baseBudget - milestoneReserve
	if trimBudget < 100 {
		trimBudget = baseBudget
		milestoneReserve = 0
	}
	base := trimToBudget(parts, trimBudget, "# Memory\n\n")
	if activePersona != nil && strings.Contains(base, "## 角色设定") {
		manifest.PersonaID = activePersona.ID
		manifest.PersonaVersion = activePersona.Version
	}
	if len(candidateRelKeys) > 0 && strings.Contains(base, "## 关系状态") {
		manifest.RelationshipKeys = append(manifest.RelationshipKeys, candidateRelKeys...)
	}
	if len(candidateProfileRefs) > 0 && strings.Contains(base, "## 用户画像") {
		for _, item := range candidateProfileRefs {
			if strings.Contains(base, item.line) {
				manifest.UsedEntries = append(manifest.UsedEntries, item.ref)
			}
		}
	}
	milestoneBlock := ""
	if milestoneReserve > 0 {
		var tokens, cut int
		var milestoneRefs []ManifestEntryRef
		milestoneBlock, tokens, cut, milestoneRefs = s.renderMilestonesWithRefs(
			ctx, domainID, channel, chatKind, privateChannels, injectFictional, milestoneReserve)
		usage.MilestoneTokens = tokens
		usage.MilestoneCut = cut
		if milestoneBlock != "" && len(milestoneRefs) > 0 {
			manifest.UsedEntries = append(manifest.UsedEntries, milestoneRefs...)
		}
	}
	if milestoneBlock != "" {
		if base == "" {
			base = "# Memory\n\n" + milestoneBlock
		} else {
			base = base + "\n\n" + milestoneBlock
		}
	}
	usage.BaseTokens = EstimateTokens(base)

	boundaryBudget := budget - usage.BaseTokens
	if boundaryBudget < 0 {
		boundaryBudget = 0
	}
	usage.BoundaryBudget = boundaryBudget
	boundaries, _ := s.List(ctx, SearchOptions{
		Status: StatusActive, Layer: LayerBoundary, Limit: 30,
		DomainID: domainID, Channel: channel, ChatKindHint: chatKind,
		PrivateChannelExclusions: privateChannels, ExcludeExpired: true,
	})
	sort.SliceStable(boundaries, func(i, j int) bool {
		if boundaries[i].PinnedCore != boundaries[j].PinnedCore {
			return boundaries[i].PinnedCore
		}
		return boundaries[i].Importance > boundaries[j].Importance
	})
	var b strings.Builder
	b.WriteString("## 边界")
	boundaryTokens := EstimateTokens("## 边界")
	added := 0
	var boundaryRefs []ManifestEntryRef
	for _, e := range boundaries {
		if e.Realm == RealmFictional && !injectFictional {
			continue
		}
		if !audienceAllowedForChat(e.Audience, chatKind, channel, privateChannels) {
			continue
		}
		snippet := strings.TrimSpace(e.Text)
		line := "\n- " + snippet
		cost := EstimateTokens(line)
		// Always keep at least one boundary line, even when it alone exceeds
		// the cap: safety rules outrank the budget.
		if added > 0 && boundaryTokens+cost > boundaryBudget {
			usage.BoundaryCut++
			continue
		}
		b.WriteString(line)
		boundaryTokens += cost
		added++
		boundaryRefs = append(boundaryRefs, manifestEntryRefFromEntry(e, snippet))
	}
	boundaryText := ""
	if added > 0 {
		boundaryText = b.String()
		usage.BoundaryTokens = boundaryTokens
		manifest.UsedEntries = append(manifest.UsedEntries, boundaryRefs...)
	}
	usage.TotalTokens = usage.BaseTokens + usage.BoundaryTokens
	if usage.BoundaryTokens > usage.BoundaryBudget {
		usage.OverflowTokens = usage.BoundaryTokens - usage.BoundaryBudget
		usage.CoreOverflow = true
	}

	if boundaryText == "" {
		return base, usage, manifest
	}
	if base == "" {
		return "# Memory\n\n" + boundaryText, usage, manifest
	}
	return base + "\n\n" + boundaryText, usage, manifest
}

// renderMilestonesWithRefs renders up to three active relationship milestones
// within the reserve and returns manifest references for entries that fit.
// Pending candidates are never injected.
func (s *Store) renderMilestonesWithRefs(
	ctx context.Context,
	domainID, channel, chatKind string,
	privateChannels []string,
	injectFictional bool,
	budget int,
) (string, int, int, []ManifestEntryRef) {
	if budget <= 0 {
		return "", 0, 0, nil
	}
	entries, err := s.List(ctx, SearchOptions{
		Status: StatusActive, Layer: LayerEpisodic, Facet: FacetMilestone, Realm: RealmReal,
		Limit: 3, DomainID: domainID, Channel: channel, ChatKindHint: chatKind,
		PrivateChannelExclusions: privateChannels, ExcludeExpired: true,
	})
	if err != nil {
		return "", 0, 0, nil
	}
	var b strings.Builder
	b.WriteString("## 共同经历")
	used := EstimateTokens("## 共同经历")
	cut := 0
	added := 0
	var refs []ManifestEntryRef
	for _, e := range entries {
		if e.Realm == RealmFictional && !injectFictional {
			continue
		}
		if !audienceAllowedForChat(e.Audience, chatKind, channel, privateChannels) {
			continue
		}
		ms := e.CreatedAt
		if e.EventAt != nil {
			ms = *e.EventAt
		}
		date := time.UnixMilli(ms).Format("2006-01-02")
		kind := ""
		if v, ok := e.Attributes["milestone_kind"].(string); ok {
			kind = v
		}
		snippet := strings.TrimSpace(e.Text)
		line := "\n- " + date + " " + milestoneKindLabel(kind) + "：" + snippet
		cost := EstimateTokens(line)
		if used+cost > budget {
			cut++
			continue
		}
		b.WriteString(line)
		used += cost
		added++
		refs = append(refs, manifestEntryRefFromEntry(e, snippet))
	}
	if added == 0 {
		return "", 0, cut, nil
	}
	block := b.String()
	return block, EstimateTokens(block), cut, refs
}

// BuildRetrievalContext renders the retrieval block for a private-chat caller.
// Request paths must use BuildRetrievalContextFor with the trusted chat kind.
func (s *Store) BuildRetrievalContext(
	ctx context.Context,
	query, channel string,
	budget int,
	injectFictional bool,
	privateChannels []string,
) string {
	return s.BuildRetrievalContextFor(ctx, query, channel, "", budget, injectFictional, privateChannels)
}

// BuildRetrievalContextFor renders query-relevant relationship, episodic and
// procedural memories, plus one-hop related memories. Relationship entries are
// capped so they cannot crowd out event/procedure memories.
func (s *Store) BuildRetrievalContextFor(
	ctx context.Context,
	query, channel, chatKind string,
	budget int,
	injectFictional bool,
	privateChannels []string,
) string {
	return s.BuildRetrievalContextForWithEmbedding(ctx, query, channel, chatKind, budget,
		injectFictional, privateChannels, nil, "", "", 0, 0)
}

// BuildRetrievalContextForWithEmbedding is BuildRetrievalContextFor plus an
// optional semantic channel. The query vector is computed by the agent layer;
// passing an empty vector or model keeps lexical/temporal behavior unchanged.
func (s *Store) BuildRetrievalContextForWithEmbedding(
	ctx context.Context,
	query, channel, chatKind string,
	budget int,
	injectFictional bool,
	privateChannels []string,
	queryVector []float32,
	embeddingModel string,
	domainID string,
	semanticMinSimilarity, retrievalMinScore float64,
) string {
	text, _ := s.BuildRetrievalContextForWithEmbeddingManifest(
		ctx, query, channel, chatKind, budget,
		injectFictional, privateChannels,
		queryVector, embeddingModel, domainID,
		semanticMinSimilarity, retrievalMinScore,
	)
	return text
}

// BuildRetrievalContextForWithEmbeddingManifest is
// BuildRetrievalContextForWithEmbedding plus a MemoryUseManifest capturing every
// entry that actually entered the rendered retrieval block.
func (s *Store) BuildRetrievalContextForWithEmbeddingManifest(
	ctx context.Context,
	query, channel, chatKind string,
	budget int,
	injectFictional bool,
	privateChannels []string,
	queryVector []float32,
	embeddingModel string,
	domainID string,
	semanticMinSimilarity, retrievalMinScore float64,
) (string, MemoryUseManifest) {
	var manifest MemoryUseManifest
	if s == nil || strings.TrimSpace(query) == "" || budget <= 0 {
		return "", manifest
	}
	if strings.TrimSpace(domainID) == "" {
		domainID = DomainLegacyUnassigned
	}
	manifest.DomainID = domainID
	manifest.Purpose = "retrieval_context"
	manifest.PolicyRevision = s.revision.Load()
	opts := SearchOptions{
		Query: query, Channel: channel, Limit: 200, IncludeFic: injectFictional,
		PrivateChannelExclusions: privateChannels,
		ChatKindHint:             chatKind,
		DomainID:                 domainID,
		ExcludeExpired:           true,
		QueryVector:              queryVector,
		EmbeddingModel:           embeddingModel,
		SemanticMinSimilarity:    semanticMinSimilarity,
		RetrievalMinScore:        retrievalMinScore,
	}
	entries, err := s.Search(ctx, opts)
	if err != nil {
		return "", manifest
	}
	type renderedRef struct {
		line string
		ref  ManifestEntryRef
	}
	var lines []string
	var candidateRefs []renderedRef
	used := map[string]bool{}
	relationshipCount := 0
	otherCount := 0
	usedTokens := 0
	for _, e := range entries {
		if e.Realm == RealmFictional && !injectFictional {
			continue
		}
		if e.Realm == RealmUnknown {
			continue
		}
		switch e.Layer {
		case LayerRelationship:
			if relationshipCount >= 2 {
				continue
			}
			relationshipCount++
		default:
			if otherCount >= 6 {
				continue
			}
			otherCount++
		}
		text := strings.TrimSpace(e.Text)
		if strings.TrimSpace(e.MatchedChunk) != "" {
			text = strings.TrimSpace(e.MatchedChunk)
		}
		if e.Layer == LayerRelationship && utf8.RuneCountInString(text) > 600 {
			text = truncateRunes(text, 600)
		}
		label := e.Layer + "/" + e.Realm
		if e.MatchedChunk != "" {
			label += "/chunk"
		}
		line := fmt.Sprintf("- [%s] %s", label, text)
		cost := EstimateTokens(line) + EstimateTokens("\n")
		if usedTokens+cost > budget {
			break
		}
		lines = append(lines, line)
		candidateRefs = append(candidateRefs, renderedRef{
			line: line,
			ref:  manifestEntryRefFromEntry(e, text),
		})
		used[e.ID] = true
		usedTokens += cost
	}

	// One-hop expansion adds shared-experience context that keyword search
	// misses. It shares the layer quotas and the ID set with the main pass:
	// expansion can neither duplicate an injected entry nor exceed the total
	// quota (B10).
	if len(entries) > 0 {
		seedCount := len(entries)
		if seedCount > 3 {
			seedCount = 3
		}
		related, _ := s.ExpandOneHop(ctx, entries[:seedCount], 3, opts)
		relatedCount := 0
		for _, e := range related {
			if relatedCount >= 3 {
				break
			}
			if used[e.ID] {
				continue
			}
			if e.Layer == LayerRelationship {
				if relationshipCount >= 2 {
					continue
				}
				relationshipCount++
			} else {
				if otherCount >= 6 {
					continue
				}
				otherCount++
			}
			text := strings.TrimSpace(e.Text)
			line := fmt.Sprintf("- [关联/%s] %s", e.Layer, text)
			cost := EstimateTokens(line) + EstimateTokens("\n")
			if usedTokens+cost > budget {
				break
			}
			lines = append(lines, line)
			candidateRefs = append(candidateRefs, renderedRef{
				line: line,
				ref:  manifestEntryRefFromEntry(e, text),
			})
			used[e.ID] = true
			usedTokens += cost
			relatedCount++
		}
	}

	if len(lines) == 0 {
		return "", manifest
	}
	out := trimToBudget([]string{"## 相关记忆\n" + strings.Join(lines, "\n")}, budget, "# Memory\n\n")
	if out == "" {
		return "", manifest
	}
	usedIDs := make([]string, 0, len(candidateRefs))
	for _, item := range candidateRefs {
		if strings.Contains(out, item.line) {
			manifest.UsedEntries = append(manifest.UsedEntries, item.ref)
			usedIDs = append(usedIDs, item.ref.EntryID)
		}
	}
	if len(usedIDs) > 0 {
		s.RecordUsage(usedIDs)
	}
	return out, manifest
}

func truncateRunes(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	if maxRunes <= 1 {
		return string(runes[:maxRunes])
	}
	return string(runes[:maxRunes-1]) + "…"
}

func trimToBudget(parts []string, budget int, header string) string {
	var b strings.Builder
	b.WriteString(header)
	used := EstimateTokens(header)
	for _, p := range parts {
		// Separators are real characters in the final prompt: count them, or
		// the rendered block drifts over the declared budget (B11).
		cost := EstimateTokens(p) + EstimateTokens("\n\n")
		if used+cost > budget {
			// Keep a truncated prefix of the first oversized block.
			if b.Len() == len(header) {
				b.WriteString(truncateByTokens(p, budget-used))
			}
			break
		}
		b.WriteString(p)
		b.WriteString("\n\n")
		used += cost
	}
	out := strings.TrimSpace(b.String())
	if out == "# Memory" {
		return ""
	}
	return out
}

func truncateByTokens(s string, budget int) string {
	if budget <= 0 {
		return ""
	}
	runes := []rune(s)
	maxRunes := budget * 2
	if len(runes) > maxRunes {
		runes = runes[:maxRunes]
	}
	return string(runes)
}

func audienceAllowed(audience, channel string, privateExclusions []string) bool {
	audience = strings.TrimSpace(audience)
	if audience == "" || audience == "all" {
		return true
	}
	if audience == "private" {
		return channelIsPrivate(channel, privateExclusions)
	}
	if strings.HasPrefix(audience, "channel:") {
		return channel == strings.TrimPrefix(audience, "channel:")
	}
	// Unknown audiences are not public by default; only an explicit shared
	// marker passes.
	return false
}

// isSharedChatKind reports whether a context belongs to a shared conversation.
// Missing/unknown kinds are deliberately not treated as shared here: request
// entry points normalize unknown values to public before reaching the Store.
func isSharedChatKind(chatKind string) bool {
	switch strings.ToLower(strings.TrimSpace(chatKind)) {
	case ChatKindGroup, ChatKindPublic:
		return true
	default:
		return false
	}
}

// chatKindAllowsPrivate reports whether a trusted chat kind may read private
// content. Empty keeps CLI/maintenance compatibility; group and public never do.
func chatKindAllowsPrivate(chatKind string) bool {
	switch strings.ToLower(strings.TrimSpace(chatKind)) {
	case ChatKindGroup, ChatKindPublic:
		return false
	default:
		return true
	}
}

// audienceAllowedForChat is audienceAllowed with the chat kind applied first:
// a group/public chat only sees audience ""/"all", even on a private channel.
func audienceAllowedForChat(audience, chatKind, channel string, privateExclusions []string) bool {
	if !chatKindAllowsPrivate(chatKind) {
		a := strings.TrimSpace(audience)
		return a == "" || a == "all"
	}
	return audienceAllowed(audience, channel, privateExclusions)
}

// audienceSQL is the SQL twin of audienceAllowed. It runs inside every
// retrieval query so LIMIT counts visible rows (B07). Unknown audience values
// fail closed: a typo must not expose a private memory.
func audienceSQL(channel string, privateExclusions []string) (string, []any) {
	channel = strings.TrimSpace(channel)
	if channel == "" {
		return `(e.audience IN ('','all'))`, nil
	}
	if channelIsPrivate(channel, privateExclusions) {
		return `(e.audience IN ('','all','private') OR e.audience = ?)`, []any{"channel:" + channel}
	}
	return `(e.audience IN ('','all') OR e.audience = ?)`, []any{"channel:" + channel}
}

// audienceSQLFor additionally respects the chat kind: a group or public chat
// never reads private memory, even when the channel is not excluded.
func audienceSQLFor(chatKind, channel string, privateExclusions []string) (string, []any) {
	if isSharedChatKind(chatKind) {
		return `(e.audience IN ('','all'))`, nil
	}
	return audienceSQL(channel, privateExclusions)
}

// channelIsPrivate reports whether one channel may read private memories.
// Since 0.7.3 every channel is private by default; the owner opts out per
// channel through an exclusion list instead of maintaining an allow-list.
// An empty channel is never private: without a channel identity the caller
// gets the conservative public view.
func channelIsPrivate(channel string, exclusions []string) bool {
	channel = strings.TrimSpace(channel)
	if channel == "" {
		return false
	}
	for _, excluded := range exclusions {
		if strings.EqualFold(strings.TrimSpace(excluded), channel) {
			return false
		}
	}
	return true
}
