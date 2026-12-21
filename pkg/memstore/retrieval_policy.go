package memstore

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// QueryMode selects the retrieval weighting profile for one query.
type QueryMode string

const (
	QueryModeKeyword  QueryMode = "keyword"
	QueryModeHybrid   QueryMode = "hybrid"
	QueryModeSemantic QueryMode = "semantic"
	QueryModeTemporal QueryMode = "temporal"
)

var (
	durationPattern = regexp.MustCompile(`(\d+)\s*(天|周|月|年|小时|分钟)`)
)

// QueryProfile is a cheap, rule-based query classification. It deliberately
// stays deterministic: no model call is made on the hot retrieval path.
type QueryProfile struct {
	Mode             QueryMode
	RuneCount        int
	HasQuestion      bool
	TemporalQuantity bool
	NumericTokens    []string
}

// AnalyzeQuery classifies short keyword lookups separately from natural
// language questions. Short keyword queries keep the lexical/BM25 channels in
// front; long or interrogative queries give the semantic channel more weight.
// Queries asking for a quantity/duration get a lexical-temporal profile so an
// explicit "7 days" fact can outrank generic narrative similarity.
func AnalyzeQuery(query string) QueryProfile {
	query = strings.TrimSpace(query)
	runeCount := utf8.RuneCountInString(query)
	lower := strings.ToLower(query)
	hasQuestion := strings.ContainsAny(query, "?？") || containsAny(lower,
		"为什么", "怎么", "如何", "谁", "哪", "何时", "什么时候", "是不是", "是否", "吗")
	numericTokens := durationPattern.FindAllString(query, -1)
	temporalQuantity := len(numericTokens) > 0 || containsAny(lower,
		"几天", "多少天", "多久", "多长时间", "几个月", "几年", "提前几天")
	profile := QueryProfile{
		Mode:             QueryModeHybrid,
		RuneCount:        runeCount,
		HasQuestion:      hasQuestion,
		TemporalQuantity: temporalQuantity,
		NumericTokens:    numericTokens,
	}
	if temporalQuantity {
		profile.Mode = QueryModeTemporal
		return profile
	}
	if hasQuestion || runeCount >= 12 {
		profile.Mode = QueryModeSemantic
		return profile
	}
	if runeCount <= 6 && !strings.ContainsAny(query, " \t\n") {
		profile.Mode = QueryModeKeyword
		return profile
	}
	return profile
}

func containsAny(s string, terms ...string) bool {
	for _, term := range terms {
		if strings.Contains(s, term) {
			return true
		}
	}
	return false
}

type retrievalWeights struct {
	Lexical    float64
	Anchor     float64
	Semantic   float64
	Importance float64
	Recency    float64
	Emotional  float64
	Time       float64
}

func weightsForMode(mode QueryMode) retrievalWeights {
	switch mode {
	case QueryModeKeyword:
		return retrievalWeights{
			Lexical: 0.55, Anchor: 0.15, Semantic: 0.05,
			Importance: 0.10, Recency: 0.05, Emotional: 0.05, Time: 0.05,
		}
	case QueryModeSemantic:
		return retrievalWeights{
			Lexical: 0.15, Anchor: 0.05, Semantic: 0.55,
			Importance: 0.10, Recency: 0.05, Emotional: 0.05, Time: 0.05,
		}
	case QueryModeTemporal:
		return retrievalWeights{
			Lexical: 0.45, Anchor: 0.05, Semantic: 0.30,
			Importance: 0.05, Recency: 0.05, Emotional: 0.05, Time: 0.05,
		}
	default:
		return retrievalWeights{
			Lexical: 0.35, Anchor: 0.10, Semantic: 0.30,
			Importance: 0.10, Recency: 0.05, Emotional: 0.05, Time: 0.05,
		}
	}
}

// keywordScore scores lexical evidence without giving a full hit to a single
// mention buried in a long document. Exact facet/predicate/title matches keep
// high scores; body mentions are capped and gain a small term-frequency bonus.
func keywordScore(e Entry, queryNorm string) float64 {
	if queryNorm == "" {
		return 0
	}
	facet := Normalize(e.Facet)
	predicate := Normalize(e.Predicate)
	subject := Normalize(e.Subject)
	switch {
	case facet != "" && facet == queryNorm:
		return 1.0
	case predicate != "" && predicate == queryNorm:
		return 0.85
	case subject != "" && subject == queryNorm:
		return 0.70
	case facet != "" && strings.Contains(facet, queryNorm):
		return 0.60
	case predicate != "" && strings.Contains(predicate, queryNorm):
		return 0.60
	case subject != "" && strings.Contains(subject, queryNorm):
		return 0.55
	}
	if titleContains(e.Text, queryNorm) {
		return 0.75
	}
	textNorm := e.Normalized
	if textNorm == "" {
		textNorm = Normalize(e.Text)
	}
	tf := strings.Count(textNorm, queryNorm)
	if tf == 0 {
		// Long natural-language queries rarely contain a verbatim phrase. Use
		// character-level overlap as a weak lexical signal; one shared common
		// character is not enough to pass the final score floor.
		overlap := Jaccard(queryNorm, textNorm)
		if uni := unigramJaccard(queryNorm, textNorm); uni > overlap {
			overlap = uni
		}
		return overlap * 0.9
	}
	score := 0.20 + float64(minInt(tf, 3))*0.08
	runeLen := utf8.RuneCountInString(textNorm)
	if runeLen <= 200 {
		score += 0.10
	}
	if idx := strings.Index(textNorm, queryNorm); idx >= 0 {
		runeIdx := utf8.RuneCountInString(textNorm[:idx])
		position := float64(runeIdx) / float64(maxInt(runeLen, 1))
		if position < 0.20 {
			score += 0.08
		} else if position > 0.90 {
			score -= 0.04
		}
	}
	if score > 0.75 {
		score = 0.75
	}
	return score
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// temporalEvidence scores explicit numeric durations or exact numeric tokens.
// It is only consulted for temporal-quantity queries, so normal keyword
// retrieval is unaffected.
func temporalEvidence(e Entry, profile QueryProfile) float64 {
	if !profile.TemporalQuantity {
		return 0
	}
	score := 0.0
	if len(profile.NumericTokens) > 0 {
		text := Normalize(e.Text)
		for _, token := range profile.NumericTokens {
			if token = Normalize(token); token != "" && strings.Contains(text, token) {
				score = 0.65
				break
			}
		}
	}
	count := len(durationPattern.FindAllStringIndex(e.Text, -1))
	if count > 0 {
		durationScore := 0.05 * float64(count)
		if durationScore > 0.35 {
			durationScore = 0.35
		}
		if durationScore > score {
			score = durationScore
		}
	}
	return score
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func unigramJaccard(a, b string) float64 {
	sa := meaningfulRunes(a)
	sb := meaningfulRunes(b)
	if len(sa) == 0 || len(sb) == 0 {
		return 0
	}
	inter := 0
	for r := range sa {
		if _, ok := sb[r]; ok {
			inter++
		}
	}
	union := len(sa) + len(sb) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

var overlapStopRunes = map[rune]struct{}{
	'的': {}, '了': {}, '是': {}, '在': {}, '有': {}, '和': {}, '与': {}, '吗': {},
	'呢': {}, '啊': {}, '吧': {}, '就': {}, '都': {}, '也': {}, '还': {}, '不': {},
	'我': {}, '你': {}, '他': {}, '她': {}, '它': {}, '这': {}, '那': {}, '个': {},
	'们': {}, '去': {}, '来': {}, '说': {}, '着': {}, '过': {}, '把': {}, '被': {},
	'给': {}, '对': {}, '为': {}, '以': {}, '于': {}, '而': {}, '及': {}, '或': {},
	'但': {}, '很': {}, '太': {}, '更': {}, '最': {}, '又': {}, '再': {}, '才': {},
	'只': {}, '要': {}, '会': {}, '能': {}, '可': {}, '请': {},
}

func meaningfulRunes(s string) map[rune]struct{} {
	out := map[rune]struct{}{}
	for _, r := range s {
		if _, stop := overlapStopRunes[r]; stop {
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			out[r] = struct{}{}
		}
	}
	return out
}

// applyMMR performs Maximal Marginal Relevance re-ranking to stop multiple
// near-duplicate variants from filling the result window. Pinned entries stay
// at the front; the rest are selected greedily by relevance minus similarity
// to already selected results.
func applyMMR(in []scoredEntry, lambda float64) []scoredEntry {
	return applyMMRTopK(in, lambda, len(in))
}

// applyMMRTopK selects up to topK entries using incremental max-similarity
// tracking to avoid recomputing pairwise similarities against all previously
// selected items on every iteration.
func applyMMRTopK(in []scoredEntry, lambda float64, topK int) []scoredEntry {
	if len(in) < 3 || lambda <= 0 || lambda > 1 {
		return in
	}
	if topK <= 0 || topK > len(in) {
		topK = len(in)
	}
	var pinned, rest []scoredEntry
	for _, item := range in {
		if item.pinned {
			pinned = append(pinned, item)
		} else {
			rest = append(rest, item)
		}
	}
	if len(rest) < 2 {
		if len(in) > topK {
			return in[:topK]
		}
		return in
	}
	selected := make([]scoredEntry, 0, topK)
	if len(pinned) >= topK {
		return append(selected, pinned[:topK]...)
	}
	selected = append(selected, pinned...)

	n := len(rest)
	used := make([]bool, n)
	maxSim := make([]float64, n)
	for _, p := range pinned {
		for i := 0; i < n; i++ {
			if sim := entrySimilarity(rest[i], p); sim > maxSim[i] {
				maxSim[i] = sim
			}
		}
	}

	for len(selected) < topK {
		bestIdx := -1
		bestVal := -1.0e9
		for i := 0; i < n; i++ {
			if used[i] {
				continue
			}
			value := lambda*rest[i].score - (1-lambda)*maxSim[i]
			if bestIdx < 0 || value > bestVal {
				bestVal = value
				bestIdx = i
			}
		}
		if bestIdx < 0 {
			break
		}
		used[bestIdx] = true
		picked := rest[bestIdx]
		selected = append(selected, picked)
		if len(selected) >= topK {
			break
		}
		for i := 0; i < n; i++ {
			if used[i] {
				continue
			}
			if sim := entrySimilarity(rest[i], picked); sim > maxSim[i] {
				maxSim[i] = sim
			}
		}
	}
	return selected
}

func entrySimilarity(a, b scoredEntry) float64 {
	if len(a.vector) > 0 && len(b.vector) == len(a.vector) {
		return cosineSimilarity(a.vector, b.vector)
	}
	return Jaccard(a.entry.Normalized, b.entry.Normalized)
}

// interleaveRealms alternates real/work and fictional results when fictional
// injection is enabled. The first slot follows the actual top-scored realm, so
// a highly relevant fictional memory is not pushed behind every real entry
// merely because of its realm.
func interleaveRealms(in []scoredEntry) []scoredEntry {
	if len(in) < 2 {
		return in
	}
	real := make([]scoredEntry, 0, len(in))
	fiction := make([]scoredEntry, 0, len(in))
	for _, item := range in {
		if item.entry.Realm == RealmFictional {
			fiction = append(fiction, item)
		} else {
			real = append(real, item)
		}
	}
	if len(fiction) == 0 || len(real) == 0 {
		return in
	}
	firstFiction := in[0].entry.Realm == RealmFictional
	out := make([]scoredEntry, 0, len(in))
	for i := 0; i < len(real) || i < len(fiction); i++ {
		if firstFiction {
			if i < len(fiction) {
				out = append(out, fiction[i])
			}
			if i < len(real) {
				out = append(out, real[i])
			}
			continue
		}
		if i < len(real) {
			out = append(out, real[i])
		}
		if i < len(fiction) {
			out = append(out, fiction[i])
		}
	}
	return out
}

// limitProfileResults prevents short generic profile facts from filling a
// tool search. Prompt retrieval never includes profile rows at all; this only
// applies to AllLayers paths such as the memory tool.
func limitProfileResults(in []scoredEntry, max int) []scoredEntry {
	if max <= 0 {
		return in
	}
	out := make([]scoredEntry, 0, len(in))
	profiles := 0
	for _, item := range in {
		if item.entry.Layer == LayerProfile {
			if profiles >= max {
				continue
			}
			profiles++
		}
		out = append(out, item)
	}
	return out
}
