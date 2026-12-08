package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/JORDYNing/KnowBase/internal/modelcontext"
	"github.com/JORDYNing/KnowBase/internal/types"
	"github.com/JORDYNing/KnowBase/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

func youtubeSearchContext(t *testing.T) context.Context {
	t.Helper()
	return context.WithValue(t.Context(), types.TenantIDContextKey, uint64(7))
}

func TestYouTubeSearchFiltersCanonicalizesAndPreservesEvidence(t *testing.T) {
	published := time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC)
	service := &fakeWebSearchProvider{results: []*types.WebSearchResult{
		nil,
		{URL: "https://example.com/watch?v=dQw4w9WgXcQ"},
		{URL: "https://youtube.com.evil.example/watch?v=dQw4w9WgXcQ"},
		{URL: "https://www.youtube.com/@channel"},
		{URL: "https://www.youtube.com/playlist?list=PL123"},
		{URL: "https://youtu.be/dQw4w9WgXcQ?t=30", Title: "Video", Snippet: "Relevant search snippet", Content: "unverified full page", PublishedAt: &published},
		{URL: "https://www.youtube.com/watch?v=dQw4w9WgXcQ&list=PL123"},
		{URL: "https://www.youtube.com/shorts/abcdefghijk", Title: "Short"},
		{URL: "https://www.youtube.com/live/0123456789A", Title: "Live"},
	}}
	config := &types.WebSearchConfig{MaxResults: 9, CompressionMethod: "rag", IncludeDate: true}
	ctx := context.WithValue(youtubeSearchContext(t), types.TenantInfoContextKey, &types.Tenant{WebSearchConfig: config})
	tool := NewYouTubeSearchTool(service, 3)
	result, err := tool.Execute(ctx, []byte(`{"query":"  game design  "}`))
	require.NoError(t, err)
	require.True(t, result.Success)
	require.Contains(t, service.request.Query, "(game design)")
	require.Contains(t, service.request.Query, "site:youtube.com/watch")
	require.Contains(t, service.request.Query, "site:youtu.be")
	require.Equal(t, 3, service.request.MaxResults)
	require.True(t, service.request.IncludeDate)
	require.Equal(t, "rag", config.CompressionMethod)
	require.Equal(t, "game design", result.Data["query"])
	require.Equal(t, "youtube", result.Data["source_type"])
	require.Equal(t, "web_search_results", result.Data["display_type"])
	rows := result.Data["results"].([]map[string]interface{})
	require.Len(t, rows, 3)
	require.Equal(t, "https://www.youtube.com/watch?v=dQw4w9WgXcQ", rows[0]["url"])
	require.Equal(t, "https://www.youtube.com/watch?v=abcdefghijk", rows[1]["url"])
	require.Equal(t, "YouTube", rows[0]["source"])
	require.Equal(t, "youtube", rows[0]["source_type"])
	require.Equal(t, "Relevant search snippet", rows[0]["snippet"])
	require.Equal(t, "", rows[0]["content"])
	require.Equal(t, published.Format(time.RFC3339), rows[0]["published_at"])
	require.NotContains(t, rows[1], "published_at")
	require.False(t, rows[0]["page_verified"].(bool))
	require.Equal(t, "https://youtu.be/dQw4w9WgXcQ?t=30", service.results[5].URL, "provider rows must remain unchanged")
	require.True(t, CanRunConcurrently(ToolYouTubeSearch))
	require.NotContains(t, DefaultAllowedTools(), ToolYouTubeSearch)
}

func TestYouTubeSearchArgumentsAndResultLimits(t *testing.T) {
	for _, args := range []string{`{`, `null`, `{"query":" "}`, `{"query":"q","count":0}`, `{"query":"q","count":-2}`, `{"query":"q","content":true}`, `{"query":"q"} {}`} {
		t.Run(args, func(t *testing.T) {
			service := &fakeWebSearchProvider{}
			result, _ := NewYouTubeSearchTool(service, 2).Execute(youtubeSearchContext(t), []byte(args))
			require.NotNil(t, result)
			require.False(t, result.Success)
			require.Zero(t, service.calls)
		})
	}
	for _, tc := range []struct {
		args    string
		count   int
		clamped bool
	}{
		{`{"query":"q"}`, 2, false},
		{`{"query":"q","count":1}`, 1, false},
		{`{"query":"q","count":99}`, 2, true},
	} {
		service := &fakeWebSearchProvider{results: []*types.WebSearchResult{
			{URL: "https://youtu.be/dQw4w9WgXcQ"}, {URL: "https://youtu.be/abcdefghijk"}, {URL: "https://youtu.be/0123456789A"},
		}}
		result, err := NewYouTubeSearchTool(service, 2).Execute(youtubeSearchContext(t), []byte(tc.args))
		require.NoError(t, err)
		require.Equal(t, tc.count, result.Data["count"])
		require.Equal(t, tc.count, service.request.MaxResults)
		if tc.clamped {
			require.Equal(t, true, result.Data["count_clamped"])
		}
	}
	tool := NewYouTubeSearchTool(&fakeWebSearchProvider{}, 100)
	require.Equal(t, 20, tool.search.maxResults)
	require.Equal(t, types.DefaultWebSearchMaxResults, NewYouTubeSearchTool(nil, 0).search.maxResults)
	var schema map[string]interface{}
	require.NoError(t, json.Unmarshal(tool.Parameters(), &schema))
	require.Contains(t, schema["properties"], "count")
}

type failingYouTubeSearchService struct{ fakeWebSearchProvider }

func (*failingYouTubeSearchService) Search(context.Context, types.WebSearchRequest) ([]*types.WebSearchResult, error) {
	return nil, errors.New("provider unavailable")
}

func TestYouTubeSearchEmptyAndFailure(t *testing.T) {
	result, err := NewYouTubeSearchTool(&fakeWebSearchProvider{results: []*types.WebSearchResult{{URL: "https://example.com"}}}, 5).Execute(youtubeSearchContext(t), []byte(`{"query":"q"}`))
	require.NoError(t, err)
	require.True(t, result.Success)
	require.Equal(t, 0, result.Data["count"])
	require.Equal(t, "web_search_results", result.Data["display_type"])
	for _, service := range []interfaces.WebClient{nil, &failingYouTubeSearchService{}} {
		result, err := NewYouTubeSearchTool(service, 5).Execute(youtubeSearchContext(t), []byte(`{"query":"q"}`))
		require.Error(t, err)
		require.False(t, result.Success)
	}
	result, err = NewYouTubeSearchTool(&fakeWebSearchProvider{}, 5).Execute(t.Context(), []byte(`{"query":"q"}`))
	require.Error(t, err)
	require.False(t, result.Success)
}

func TestYouTubeSearchPreservesContentOnlyProviderSummary(t *testing.T) {
	service := &fakeWebSearchProvider{results: []*types.WebSearchResult{{
		URL: "https://youtu.be/dQw4w9WgXcQ", Content: "Baidu summary " + strings.Repeat("证据", 2000),
	}}}
	result, err := NewYouTubeSearchTool(service, 5).Execute(youtubeSearchContext(t), []byte(`{"query":"q"}`))
	require.NoError(t, err)
	row := result.Data["results"].([]map[string]interface{})[0]
	require.Contains(t, row["snippet"], "Baidu summary")
	require.Less(t, len([]rune(row["snippet"].(string))), 2000)
	require.Empty(t, row["content"])
	require.Equal(t, false, row["page_verified"])
}

func TestYouTubeSearchSharesWebCitationRegistry(t *testing.T) {
	registry := modelcontext.NewRegistry(true)
	webResult := &types.ToolResult{Success: true, Data: map[string]interface{}{
		"display_type": "web_search_results", "results": []map[string]interface{}{{"title": "Article", "url": "https://example.com/a", "snippet": "Article evidence"}},
	}}
	registry.ModelToolResultForTool(ToolWebSearch, webResult)
	service := &fakeWebSearchProvider{results: []*types.WebSearchResult{{URL: "https://youtu.be/dQw4w9WgXcQ", Title: "Video", Snippet: "Video evidence"}}}
	result, err := NewYouTubeSearchTool(service, 5).Execute(youtubeSearchContext(t), []byte(`{"query":"q"}`))
	require.NoError(t, err)
	output := registry.ModelToolResultForTool(ToolYouTubeSearch, result)
	require.Contains(t, output, `id="url://2"`)
	require.Contains(t, output, "Video evidence")
	require.Contains(t, output, `verified="false"`)
	require.Contains(t, registry.DecodeOutputText(`<ref id="url://2"/>`), "https://www.youtube.com/watch?v=dQw4w9WgXcQ")
}
