package config

import (
	"encoding/json"
	"testing"
)

func TestMemoryRetrievalThresholdDefaultsAndClamp(t *testing.T) {
	defaults := DefaultConfig().Memory
	if got := defaults.EffectiveSemanticMinSimilarity(); got != DefaultSemanticMinSimilarity {
		t.Fatalf("semantic default = %v, want %v", got, DefaultSemanticMinSimilarity)
	}
	if got := defaults.EffectiveRetrievalMinScore(); got != DefaultRetrievalMinScore {
		t.Fatalf("retrieval default = %v, want %v", got, DefaultRetrievalMinScore)
	}
	custom := MemoryConfig{SemanticMinSimilarity: 0.55, RetrievalMinScore: 0.18}
	if got := custom.EffectiveSemanticMinSimilarity(); got != 0.55 {
		t.Fatalf("semantic custom = %v", got)
	}
	if got := custom.EffectiveRetrievalMinScore(); got != 0.18 {
		t.Fatalf("retrieval custom = %v", got)
	}
	high := MemoryConfig{SemanticMinSimilarity: 2, RetrievalMinScore: 2}
	if got := high.EffectiveSemanticMinSimilarity(); got != 1 {
		t.Fatalf("semantic clamp = %v", got)
	}
	if got := high.EffectiveRetrievalMinScore(); got != 1 {
		t.Fatalf("retrieval clamp = %v", got)
	}
}

func TestMemoryRetrievalThresholdFieldsRoundTrip(t *testing.T) {
	raw := []byte(`{"enabled":true,"semantic_min_similarity":0.45,"retrieval_min_score":0.16}`)
	var cfg MemoryConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if cfg.SemanticMinSimilarity != 0.45 || cfg.RetrievalMinScore != 0.16 {
		t.Fatalf("decoded thresholds = %+v", cfg)
	}
	out, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(out) == "" {
		t.Fatal("empty encoded config")
	}
}
