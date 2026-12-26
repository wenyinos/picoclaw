package evolution

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/sipeed/picoclaw/pkg/providers"
)

// ErrLLMReceiverNotAuthorized marks an evolution model request refused by the
// independent receiver allow-list. Components fall back to local heuristics on
// this error; the provider is never called.
var ErrLLMReceiverNotAuthorized = errors.New("evolution: llm receiver not authorized")

// AuthorizedProvider wraps a model provider with per-call receiver checks and
// per-record source authorization. It implements AuthorizeRecord for components
// that inspect record metadata.
type AuthorizedProvider struct {
	inner           providers.LLMProvider
	allowed         []string
	providerName    string
	configuredModel string
	onUsage         func(providerName, model string, usage *providers.UsageInfo)
}

// SetUsageRecorder attaches an optional callback invoked after each authorized LLM call.
func (p *AuthorizedProvider) SetUsageRecorder(fn func(providerName, model string, usage *providers.UsageInfo)) {
	if p == nil {
		return
	}
	p.onUsage = fn
}

func NewAuthorizedProvider(
	provider providers.LLMProvider,
	providerName, configuredModel string,
	allowed []string,
) *AuthorizedProvider {
	normalized := make([]string, 0, len(allowed))
	for _, entry := range allowed {
		if e := strings.ToLower(strings.TrimSpace(entry)); e != "" {
			normalized = append(normalized, e)
		}
	}
	return &AuthorizedProvider{
		inner:           provider,
		allowed:         normalized,
		providerName:    strings.ToLower(strings.TrimSpace(providerName)),
		configuredModel: strings.TrimSpace(configuredModel),
	}
}

func receiverAllowed(allowed []string, providerName, model string) bool {
	providerName = strings.ToLower(strings.TrimSpace(providerName))
	model = strings.TrimSpace(model)
	modelLower := strings.ToLower(model)
	baseModel := modelLower
	if i := strings.LastIndex(modelLower, "/"); i >= 0 {
		baseModel = modelLower[i+1:]
	}
	for _, raw := range allowed {
		entry := strings.ToLower(strings.TrimSpace(raw))
		if entry == "" {
			continue
		}
		if entry == "*" {
			return true
		}
		if strings.Contains(entry, "/") {
			ep, em, _ := strings.Cut(entry, "/")
			if providerName != "" && ep == providerName &&
				(em == modelLower || em == baseModel) {
				return true
			}
			continue
		}
		if providerName != "" && entry == providerName {
			return true
		}
		if modelLower != "" && entry == modelLower {
			return true
		}
	}
	return false
}

func (p *AuthorizedProvider) allowsTarget(model string) bool {
	if p == nil || p.inner == nil {
		return false
	}
	target := strings.TrimSpace(model)
	if target == "" {
		target = strings.TrimSpace(p.inner.GetDefaultModel())
	}
	if target == "" {
		target = p.configuredModel
	}
	return receiverAllowed(p.allowed, p.providerName, target)
}

// AuthorizeRecord requires both explicit source markers and an authorized
// source provider/model so a record from another agent is never sent through
// an unrelated evolution receiver.
func (p *AuthorizedProvider) AuthorizeRecord(record LearningRecord) bool {
	if p == nil || !record.ExternallyEvaluable() {
		return false
	}
	sourceProvider := strings.TrimSpace(record.SourceProvider)
	sourceModel := strings.TrimSpace(record.SourceModel)
	if sourceProvider == "" && sourceModel == "" {
		return false
	}
	if sourceProvider == "" {
		sourceProvider = p.providerName
	}
	return receiverAllowed(p.allowed, sourceProvider, sourceModel)
}

func (p *AuthorizedProvider) Chat(
	ctx context.Context,
	messages []providers.Message,
	tools []providers.ToolDefinition,
	model string,
	options map[string]any,
) (*providers.LLMResponse, error) {
	if p == nil || p.inner == nil {
		return nil, ErrLLMReceiverNotAuthorized
	}
	if !p.allowsTarget(model) {
		return nil, fmt.Errorf("%w: provider %q model %q", ErrLLMReceiverNotAuthorized, p.providerName, model)
	}
	resp, err := p.inner.Chat(ctx, messages, tools, model, options)
	if err == nil && resp != nil && resp.Usage != nil && p.onUsage != nil {
		p.onUsage(p.providerName, model, resp.Usage)
	}
	return resp, err
}

func (p *AuthorizedProvider) GetDefaultModel() string {
	if p == nil || p.inner == nil {
		return ""
	}
	if p.configuredModel != "" && p.allowsTarget(p.configuredModel) {
		return p.configuredModel
	}
	if p.allowsTarget(p.inner.GetDefaultModel()) {
		return p.inner.GetDefaultModel()
	}
	return p.inner.GetDefaultModel()
}

// recordExternallyEvaluable applies source filtering when the provider is an
// authorized wrapper and otherwise only the record-level metadata gate.
func recordExternallyEvaluable(provider providers.LLMProvider, record LearningRecord) bool {
	if auth, ok := provider.(interface{ AuthorizeRecord(LearningRecord) bool }); ok {
		return auth.AuthorizeRecord(record)
	}
	return record.ExternallyEvaluable()
}

func allRecordsExternallyEvaluable(provider providers.LLMProvider, records []LearningRecord) bool {
	for _, record := range records {
		if !recordExternallyEvaluable(provider, record) {
			return false
		}
	}
	return true
}

func filterExternallyEvaluable(provider providers.LLMProvider, records []LearningRecord) []LearningRecord {
	out := make([]LearningRecord, 0, len(records))
	for _, record := range records {
		if recordExternallyEvaluable(provider, record) {
			out = append(out, record)
		}
	}
	return out
}
