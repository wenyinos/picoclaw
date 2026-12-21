// PicoClaw - Ultra-lightweight personal AI agent

package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/memstore"
	"github.com/sipeed/picoclaw/pkg/providers"
)

const (
	// extractionPromptVersion identifies the extraction prompt contract stored
	// on every source row, so precision changes remain auditable.
	extractionPromptVersion = "extraction_prompt_v1"
	// extractionMaxCandidates caps model output so one verbose turn cannot
	// flood the review queue.
	extractionMaxCandidates = 5
	// extractionLLMTimeout bounds one extraction call inside the worker budget.
	extractionLLMTimeout = 15 * time.Second
)

// llmExtractionResult is the parsed model output. MoodConcern is consumed by
// the proactive mood trigger; it is parsed here because it rides on the same
// call and must not cost a second provider round.
type llmExtractionResult struct {
	Candidates  []memstore.LLMCandidate
	MoodConcern string // none|low|high
	// UserValence/UserArousal describe the user's expressed emotion in this
	// message. They are clamped host-side and never stored as raw text.
	UserValence float64 // [-1,1]
	UserArousal float64 // [0,1]
}

// extractWithLLM asks the configured extraction model for structured
// candidates. The model never decides provenance, audience or status: those
// are host-owned and applied by memstore on write.
func (al *AgentLoop) extractWithLLM(
	ctx context.Context,
	agent *AgentInstance,
	sourceText string,
) (*llmExtractionResult, string, error) {
	provider, providerName, modelID, ok := al.extractionLLMProvider(agent)
	if !ok {
		return nil, "", fmt.Errorf("no extraction provider available")
	}
	if err := checkMemoryEgressFor(al.GetConfig(), providerName, modelID, true); err != nil {
		return nil, modelID, err
	}
	callCtx, cancel := context.WithTimeout(ctx, extractionLLMTimeout)
	defer cancel()
	response, err := provider.Chat(callCtx, buildExtractionMessages(sourceText), nil, modelID, nil)
	if err != nil {
		return nil, modelID, fmt.Errorf("extraction chat: %w", err)
	}
	if response == nil {
		return nil, modelID, fmt.Errorf("extraction chat returned nil response")
	}
	result, err := parseLLMExtractionResponse(response.Content)
	if err != nil {
		return nil, modelID, err
	}
	return result, modelID, nil
}

// extractionLLMProvider resolves the extraction provider for one worker pass.
// It follows hot reload and is deliberately not cached:
//  1. memory.extract_model (a model_list name, like routing.light_model);
//  2. the agent's LightProvider when a light model is configured;
//  3. the agent's main provider.
func (al *AgentLoop) extractionLLMProvider(agent *AgentInstance) (providers.LLMProvider, string, string, bool) {
	cfg := al.GetConfig()
	if cfg != nil && agent != nil {
		if name := strings.TrimSpace(cfg.Memory.ExtractModel); name != "" {
			resolved := resolveModelCandidates(cfg, cfg.Agents.Defaults.Provider, name, nil)
			if len(resolved) > 0 {
				modelCfg, err := resolvedCandidateModelConfig(cfg, resolved[0], agent.Workspace)
				if err == nil {
					if p, modelID, err := providers.CreateProviderFromConfig(modelCfg); err == nil && p != nil {
						return p, resolved[0].Provider, modelID, true
					}
				}
			}
			logger.WarnCF("memory", "extract_model unavailable; falling back to agent model", map[string]any{
				"extract_model": name,
			})
		}
		if agent.LightProvider != nil {
			lightModel := ""
			if rc := cfg.Agents.Defaults.Routing; rc != nil {
				lightModel = rc.LightModel
			}
			lightProvider := strings.TrimSpace(cfg.Agents.Defaults.Provider)
			if len(agent.LightCandidates) > 0 {
				if p := strings.TrimSpace(agent.LightCandidates[0].Provider); p != "" {
					lightProvider = p
				}
				if m := strings.TrimSpace(agent.LightCandidates[0].Model); m != "" {
					lightModel = m
				}
			}
			return agent.LightProvider, lightProvider, lightModel, true
		}
		if agent.Provider != nil {
			providerName, model := agentPrimaryRecipient(agent)
			if model == "" {
				model = agent.Model
			}
			return agent.Provider, providerName, model, true
		}
	}
	if agent != nil && agent.Provider != nil {
		providerName, model := agentPrimaryRecipient(agent)
		if model == "" {
			model = agent.Model
		}
		return agent.Provider, providerName, model, true
	}
	return nil, "", "", false
}

// buildExtractionMessages renders the extraction prompt. The rules mirror the
// rule-based guard rails: only explicit user statements about durable facts,
// no role-play, no secrets, and a strict JSON contract.
func buildExtractionMessages(text string) []providers.Message {
	system := `You extract durable memories from one user message for a personal AI companion's long-term memory.

Return ONLY a JSON object with this exact shape:
{"candidates":[{"text":"...","subject":"user|ai","predicate":"...","facet":"...","layer":"profile|episodic","importance":0.0,"confidence":0.0,"milestone_kind":"first_meet|first_deep_talk|first_help|first_conflict_repair|anniversary","milestone_at":0}],"mood_concern":"none|low|high","user_valence":0.0,"user_arousal":0.0}

Rules:
- Only extract facts the user explicitly states about themselves, preferences, relationships, plans, or important dated events.
- Never extract from questions, hypotheticals, role-play text, or the assistant's words.
- Never extract secrets: passwords, verification codes, API keys, private keys, or financial credentials.
- Do not extract small talk, temporary moods, or one-off reactions as candidates.
- layer must be "profile" (stable facts/preferences) or "episodic" (dated events/experiences).
- importance and confidence are numbers in [0,1].
- At most 5 candidates. If nothing is worth remembering, return {"candidates":[],"mood_concern":"none","user_valence":0,"user_arousal":0}.
- mood_concern: "low" or "high" only when the message clearly signals the user is upset, distressed or unusually low; otherwise "none". Do not explain the mood.
- milestone_kind is optional. Use it only when the user explicitly describes a first or shared experience (first meeting, first late-night talk, first time asking for help, first reconciliation, anniversary). Set layer to "episodic" for that candidate. Never invent a milestone.
- milestone_at is optional Unix milliseconds for that experience; use 0 when unknown.
- user_valence is the user's expressed emotion in [-1,1] (negative to positive); user_arousal is intensity in [0,1]. Use 0 when unsure. Do not infer personality or judge the user.`
	return []providers.Message{
		{Role: "system", Content: system},
		{Role: "user", Content: "Extract memories from this message:\n\n" + text},
	}
}

// parseLLMExtractionResponse decodes the model reply. Markdown fences and
// leading prose are tolerated by extracting the outermost JSON object; any
// other shape is an error so the worker can fall back to rule extraction.
func parseLLMExtractionResponse(content string) (*llmExtractionResult, error) {
	raw := strings.TrimSpace(content)
	if start := strings.Index(raw, "{"); start >= 0 {
		if end := strings.LastIndex(raw, "}"); end > start {
			raw = raw[start : end+1]
		}
	}
	var envelope struct {
		Candidates []struct {
			Text          string        `json:"text"`
			Subject       string        `json:"subject"`
			Predicate     string        `json:"predicate"`
			Facet         string        `json:"facet"`
			Layer         string        `json:"layer"`
			Importance    float64       `json:"importance"`
			Confidence    float64       `json:"confidence"`
			MilestoneKind string        `json:"milestone_kind"`
			MilestoneAt   flexibleFloat `json:"milestone_at"`
		} `json:"candidates"`
		MoodConcern string        `json:"mood_concern"`
		UserValence flexibleFloat `json:"user_valence"`
		UserArousal flexibleFloat `json:"user_arousal"`
	}
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
		return nil, fmt.Errorf("parse extraction json: %w", err)
	}
	result := &llmExtractionResult{
		MoodConcern: normalizeMoodConcern(envelope.MoodConcern),
		UserValence: clampAgentSigned(float64(envelope.UserValence)),
		UserArousal: clampAgentUnit(float64(envelope.UserArousal)),
	}
	for _, c := range envelope.Candidates {
		var milestoneAt *int64
		if c.MilestoneAt > 0 {
			v := int64(c.MilestoneAt)
			milestoneAt = &v
		}
		result.Candidates = append(result.Candidates, memstore.LLMCandidate{
			Text:          strings.TrimSpace(c.Text),
			Subject:       strings.TrimSpace(c.Subject),
			Predicate:     strings.TrimSpace(c.Predicate),
			Facet:         strings.TrimSpace(c.Facet),
			Layer:         strings.TrimSpace(c.Layer),
			Importance:    c.Importance,
			Confidence:    c.Confidence,
			MilestoneKind: strings.TrimSpace(c.MilestoneKind),
			MilestoneAt:   milestoneAt,
		})
	}
	result.Candidates = trimCandidates(result.Candidates)
	return result, nil
}

// flexibleFloat keeps one optional numeric field from invalidating the whole
// extraction response: strings, nulls and malformed values fall back to zero.
type flexibleFloat float64

func (f *flexibleFloat) UnmarshalJSON(data []byte) error {
	raw := strings.TrimSpace(string(data))
	if raw == "" || raw == "null" {
		*f = 0
		return nil
	}
	raw = strings.Trim(raw, `"`)
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		*f = 0
		return nil
	}
	*f = flexibleFloat(v)
	return nil
}

func clampAgentSigned(v float64) float64 {
	if v < -1 {
		return -1
	}
	if v > 1 {
		return 1
	}
	return v
}

func clampAgentUnit(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func trimCandidates(in []memstore.LLMCandidate) []memstore.LLMCandidate {
	if len(in) <= extractionMaxCandidates {
		return in
	}
	return in[:extractionMaxCandidates]
}

func normalizeMoodConcern(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "low":
		return "low"
	case "high":
		return "high"
	}
	return "none"
}
