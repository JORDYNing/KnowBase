package modelcontext

import (
	"strings"
	"testing"

	"github.com/JORDYNing/KnowBase/internal/types"
	"github.com/stretchr/testify/require"
)

func TestSteamDBModelPreviewKeepsEachObservationDateWithItsMetrics(t *testing.T) {
	row := map[string]interface{}{
		"title": "Game", "url": "https://steamdb.info/app/570/", "source_type": "steamdb",
		"source": "source-a", "published_at": "2026-11-11T00:00:00Z", "age": "yesterday",
		"snippet": "Price ¥99\n24-hour peak 12345", "content": "Developer Valve\nPlayers online 9876",
		"full_output_path": "web://saved-search", "page_verified": false,
		"provider_results": []map[string]interface{}{
			{"title": "Price", "snippet": "Price ¥99", "content": "Developer Valve", "source": "source-a", "age": "yesterday", "published_at": "2026-11-11T00:00:00Z"},
			{"title": "Players", "snippet": "24-hour peak 12345", "content": "Players online 9876", "source": "source-b", "age": "today", "published_at": "2026-11-12T00:00:00Z"},
		},
	}
	result := &types.ToolResult{Success: true, Data: map[string]interface{}{"display_type": "web_search_results", "results": []map[string]interface{}{row}}}
	model := NewRegistry(true).ModelToolResultForTool("steamdb_search", result)
	require.Equal(t, 2, strings.Count(model, "<provider_hit "))
	hits := strings.Split(model, "</provider_hit>")
	require.Contains(t, hits[0], "source-a")
	require.Contains(t, hits[0], "2026-11-11T00:00:00Z")
	require.Contains(t, hits[0], "Price ¥99")
	require.NotContains(t, hits[0], "Players online")
	require.Contains(t, hits[1], "source-b")
	require.Contains(t, hits[1], "2026-11-12T00:00:00Z")
	require.Contains(t, hits[1], "Players online 9876")
	require.NotContains(t, hits[1], "2026-11-11T00:00:00Z")
	require.NotContains(t, hits[2], "<published>")
	require.Contains(t, hits[2], "web://saved-search")
	require.Contains(t, model, `verified="false"`)
}
