package agent

import (
	"testing"

	"github.com/JORDYNing/KnowBase/internal/agent/tools"
	"github.com/JORDYNing/KnowBase/internal/types"
	"github.com/stretchr/testify/require"
)

func TestSteamDBSearchGuidanceSurvivesCustomPrompt(t *testing.T) {
	engine := newTestEngine(t, &mockChat{})
	engine.systemPromptTemplate = "My saved custom prompt."
	engine.toolRegistry = tools.NewToolRegistry()
	engine.toolRegistry.RegisterTool(newCountingTool(tools.ToolSteamDBSearch))
	prompt := engine.buildSystemPrompt(t.Context())
	require.Contains(t, prompt, "My saved custom prompt.")
	require.Contains(t, prompt, "use steamdb_search with the game's name")
	require.Contains(t, prompt, "Refine the query with the requested topic")
	require.Contains(t, prompt, "confirm the intended game")
	require.Contains(t, prompt, "all returned search snippets and Content evidence")
	require.Contains(t, prompt, "not verified real-time values")
	require.Contains(t, prompt, "Use read_file on full_output_path")
	require.Contains(t, prompt, "Do not fetch or crawl SteamDB pages")
	require.NotContains(t, formatGroundingGuidance([]string{tools.ToolWebSearch}), "SteamDB queries:")
	require.NotContains(t, prompt, "Available knowledge tools:")
}

func TestSteamDBSearchIsReadOnlyAndDoesNotConsumeFiles(t *testing.T) {
	require.True(t, tools.CanRunConcurrently(tools.ToolSteamDBSearch))
	req, ok := tools.ToolCapabilityRequirements[tools.ToolSteamDBSearch]
	require.True(t, ok)
	require.Empty(t, req.AnyOf)
	require.Empty(t, req.AllOf)
	require.False(t, req.ConsumesFiles)
	require.True(t, tools.KBSatisfiesToolRequirements(types.KBCapabilities{}, []string{tools.ToolSteamDBSearch}))
}
