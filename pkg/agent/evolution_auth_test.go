package agent

import (
	"context"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/providers"
)

type evolutionAuthCountingProvider struct {
	calls  int
	models []string
	resp   string
}

func (p *evolutionAuthCountingProvider) Chat(
	_ context.Context,
	_ []providers.Message,
	_ []providers.ToolDefinition,
	model string,
	_ map[string]any,
) (*providers.LLMResponse, error) {
	p.calls++
	p.models = append(p.models, model)
	return &providers.LLMResponse{Content: p.resp}, nil
}

func (p *evolutionAuthCountingProvider) GetDefaultModel() string { return "mock-model" }

func TestEvolutionColdPathRequiresExplicitReceiverAuthorization(t *testing.T) {
	draftResp := `{"target_skill_name":"weather","draft_type":"shortcut","change_kind":"append","human_summary":"authorized draft","body_or_patch":"## Start Here\nUse native query first."}`
	for _, tc := range []struct {
		name         string
		llmEnabled   bool
		allowed      []string
		wantMinCalls int
		wantMaxCalls int
	}{
		{"disabled", false, []string{"*"}, 0, 0},
		{"not-allowlisted", true, []string{"allowed-provider/allowed-model"}, 0, 0},
		{"allowlisted", true, []string{"*"}, 1, 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			seedReadyRule(t, root)
			cfg := &config.Config{
				Agents: config.AgentsConfig{Defaults: config.AgentDefaults{
					Workspace: root, ModelName: "test-model", MaxTokens: 4096, MaxToolIterations: 3,
				}},
				Evolution: config.EvolutionConfig{
					Enabled:             true,
					Mode:                "draft",
					LLMEnabled:          tc.llmEnabled,
					LLMAllowedReceivers: config.FlexibleStringSlice(tc.allowed),
				},
			}
			provider := &evolutionAuthCountingProvider{resp: draftResp}
			bridge, err := newEvolutionBridge(nil, cfg, provider)
			if err != nil {
				t.Fatal(err)
			}
			defer bridge.Close()
			if err := bridge.runtime.RunColdPathOnce(context.Background(), root); err != nil {
				t.Fatalf("RunColdPathOnce: %v", err)
			}
			if provider.calls < tc.wantMinCalls || provider.calls > tc.wantMaxCalls {
				t.Fatalf("provider calls = %d models=%v, want [%d,%d]", provider.calls, provider.models, tc.wantMinCalls, tc.wantMaxCalls)
			}
		})
	}
}
