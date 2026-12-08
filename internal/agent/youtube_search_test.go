package agent

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/JORDYNing/KnowBase/internal/agent/tools"
	"github.com/JORDYNing/KnowBase/internal/types"
	"github.com/stretchr/testify/require"
)

func TestYouTubeSearchGuidanceSurvivesCustomPrompt(t *testing.T) {
	engine := newTestEngine(t, &mockChat{})
	engine.systemPromptTemplate = "My saved custom prompt."
	engine.toolRegistry = tools.NewToolRegistry()
	for _, name := range []string{tools.ToolSearchKnowledge, tools.ToolWebSearch, tools.ToolYouTubeSearch} {
		engine.toolRegistry.RegisterTool(newCountingTool(name))
	}
	prompt := engine.buildSystemPrompt(t.Context())
	require.Contains(t, prompt, "My saved custom prompt.")
	require.Contains(t, prompt, "call youtube_search and web_search together in the same round")
	require.Contains(t, prompt, "search_knowledge or wiki_search")
	require.Contains(t, prompt, "Honor explicit source restrictions")
	require.Contains(t, prompt, "skip unavailable sources")
	require.Contains(t, prompt, "Preserve successful results when another search fails")
	require.Contains(t, prompt, "A video URL supplied only for subtitle import is not a keyword-search request")
	require.Contains(t, prompt, "never import videos just because they appeared in search")
	require.NotContains(t, formatGroundingGuidance([]string{tools.ToolWebSearch}), "YouTube keyword searches")
}

func TestYouTubeThreeWaySearchRunsConcurrentlyAndKeepsPartialResults(t *testing.T) {
	engine := newTestEngine(t, &mockChat{})
	engine.config.ParallelToolCalls = true
	engine.toolRegistry = tools.NewToolRegistry()
	started := make(chan string, 3)
	release := make(chan struct{})
	names := []string{tools.ToolSearchKnowledge, tools.ToolWebSearch, tools.ToolYouTubeSearch}
	for _, name := range names {
		engine.toolRegistry.RegisterTool(&orderedTestTool{
			BaseTool: tools.NewBaseTool(name, "", json.RawMessage(`{"type":"object"}`)),
			run: func(ctx context.Context) *types.ToolResult {
				started <- name
				select {
				case <-release:
				case <-ctx.Done():
				}
				if name == tools.ToolWebSearch {
					return &types.ToolResult{Success: false, Error: "provider failed"}
				}
				return &types.ToolResult{Success: true, Output: name + " evidence"}
			},
		})
	}
	response := &types.ChatResponse{}
	for _, name := range names {
		response.ToolCalls = append(response.ToolCalls, types.LLMToolCall{ID: name, Function: types.FunctionCall{Name: name, Arguments: `{"query":"game design"}`}})
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	step := &types.AgentStep{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		engine.executeToolCalls(ctx, response, step, 0, "session", "message")
	}()
	for range 3 {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("three searches did not start concurrently")
		}
	}
	close(release)
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("searches did not finish")
	}
	require.Len(t, step.ToolCalls, 3)
	require.True(t, step.ToolCalls[0].Result.Success)
	require.False(t, step.ToolCalls[1].Result.Success)
	require.True(t, step.ToolCalls[2].Result.Success)
	require.Contains(t, step.ToolCalls[2].Result.Output, "youtube_search evidence")
}
