package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/JORDYNing/KnowBase/internal/agent/tools"
	infraweb "github.com/JORDYNing/KnowBase/internal/infrastructure/web_search"
	"github.com/JORDYNing/KnowBase/internal/types"
	"github.com/stretchr/testify/require"
)

func TestAgentSteamDBSearchRequiresSelectionWebAndProvider(t *testing.T) {
	for _, tc := range []struct {
		name                                               string
		selected, enabled, provider, service, legacy, want bool
	}{
		{name: "enabled without KB", selected: true, enabled: true, provider: true, service: true, want: true},
		{name: "not selected", enabled: true, provider: true, service: true},
		{name: "web off with saved selection", selected: true, provider: true, service: true},
		{name: "no provider", selected: true, enabled: true, service: true},
		{name: "no service", selected: true, enabled: true, provider: true},
		{name: "legacy provider", selected: true, enabled: true, service: true, legacy: true, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := &agentService{}
			if tc.service {
				svc.webSearchService = &youtubeSearchAgentStub{}
			}
			cfg := &types.AgentConfig{AllowedTools: []string{tools.ToolThinking}, WebSearchEnabled: tc.enabled}
			if tc.selected {
				cfg.AllowedTools = append(cfg.AllowedTools, tools.ToolSteamDBSearch)
			}
			if tc.provider {
				cfg.WebSearchProviderID = "resolved-provider"
			}
			saved := append([]string(nil), cfg.AllowedTools...)
			ctx := context.WithValue(t.Context(), types.TenantIDContextKey, uint64(7))
			if tc.legacy {
				ctx = context.WithValue(ctx, types.TenantInfoContextKey, &types.Tenant{WebSearchConfig: &types.WebSearchConfig{Provider: "bing"}})
			}
			registry := tools.NewToolRegistry()
			require.NoError(t, svc.registerTools(ctx, registry, cfg, nil, nil, "session", nil))
			_, err := registry.GetTool(tools.ToolSteamDBSearch)
			require.Equal(t, tc.want, err == nil)
			require.NotContains(t, registry.ListTools(), tools.ToolSearchKnowledge)
			require.Equal(t, saved, cfg.AllowedTools)
		})
	}
	require.NotContains(t, tools.DefaultAllowedTools(), tools.ToolSteamDBSearch)
}

func TestAgentSteamDBSearchRejectsDeletedProvider(t *testing.T) {
	repo := &agentWebSearchRepo{}
	svc := &agentService{webSearchService: &WebSearchService{registry: infraweb.NewRegistry(), providerRepo: repo}}
	ctx := context.WithValue(t.Context(), types.TenantIDContextKey, uint64(7))
	cfg := &types.AgentConfig{AllowedTools: []string{tools.ToolSteamDBSearch}, WebSearchEnabled: true, WebSearchProviderID: "deleted-provider"}
	registry := tools.NewToolRegistry()
	require.NoError(t, svc.registerTools(ctx, registry, cfg, nil, nil, "session", nil))
	_, err := registry.GetTool(tools.ToolSteamDBSearch)
	require.Error(t, err)
	require.Equal(t, "deleted-provider", repo.byID)
	require.Equal(t, uint64(7), repo.byIDTenant)
}

type steamDBReadFileConflict struct{ tools.BaseTool }

func (t *steamDBReadFileConflict) Execute(context.Context, json.RawMessage) (*types.ToolResult, error) {
	return &types.ToolResult{Success: true}, nil
}
