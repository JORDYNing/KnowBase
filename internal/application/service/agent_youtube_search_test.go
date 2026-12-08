package service

import (
	"context"
	"fmt"
	"testing"

	"github.com/JORDYNing/KnowBase/internal/agent/tools"
	infraweb "github.com/JORDYNing/KnowBase/internal/infrastructure/web_search"
	"github.com/JORDYNing/KnowBase/internal/types"
	"github.com/JORDYNing/KnowBase/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

type youtubeSearchAgentStub struct{ interfaces.WebClient }

func (s *youtubeSearchAgentStub) Resolve(ctx context.Context, id string) (interfaces.WebClient, error) {
	tenant, _ := types.TenantInfoFromContext(ctx)
	if id == "" && (tenant == nil || tenant.WebSearchConfig == nil || tenant.WebSearchConfig.Provider == "") {
		return nil, fmt.Errorf("provider unavailable")
	}
	return s, nil
}
func (s *youtubeSearchAgentStub) Capabilities() types.WebSearchCapabilities {
	return types.WebSearchCapabilities{}
}

func TestAgentYouTubeSearchRequiresSelectionWebAndProvider(t *testing.T) {
	for _, tc := range []struct {
		name                                               string
		selected, enabled, provider, service, legacy, want bool
	}{
		{name: "enabled without KB or subtitle config", selected: true, enabled: true, provider: true, service: true, want: true},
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
				cfg.AllowedTools = append(cfg.AllowedTools, tools.ToolYouTubeSearch)
			}
			if tc.provider {
				cfg.WebSearchProviderID = "resolved-provider"
			}
			ctx := context.WithValue(t.Context(), types.TenantIDContextKey, uint64(7))
			if tc.legacy {
				ctx = context.WithValue(ctx, types.TenantInfoContextKey, &types.Tenant{WebSearchConfig: &types.WebSearchConfig{Provider: "bing"}})
			}
			registry := tools.NewToolRegistry()
			require.NoError(t, svc.registerTools(ctx, registry, cfg, nil, nil, "session", nil))
			_, err := registry.GetTool(tools.ToolYouTubeSearch)
			require.Equal(t, tc.want, err == nil)
			require.NotContains(t, registry.ListTools(), tools.ToolSearchKnowledge)
			require.Equal(t, tc.selected, containsYouTubeSearch(cfg.AllowedTools), "runtime filtering must not mutate saved selections")
		})
	}
}

func containsYouTubeSearch(names []string) bool {
	for _, name := range names {
		if name == tools.ToolYouTubeSearch {
			return true
		}
	}
	return false
}

func TestAgentYouTubeSearchRejectsMissingProviderEntity(t *testing.T) {
	repo := &agentWebSearchRepo{}
	svc := &agentService{webSearchService: &WebSearchService{registry: infraweb.NewRegistry(), providerRepo: repo}}
	ctx := context.WithValue(t.Context(), types.TenantIDContextKey, uint64(7))
	cfg := &types.AgentConfig{WebSearchEnabled: true, WebSearchProviderID: "deleted-provider"}
	_, err := svc.webSearchService.Resolve(ctx, cfg.WebSearchProviderID)
	require.Error(t, err)
	require.Equal(t, "deleted-provider", repo.byID)
	require.Equal(t, uint64(7), repo.byIDTenant)
}
