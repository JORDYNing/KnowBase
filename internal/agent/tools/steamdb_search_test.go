package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/JORDYNing/KnowBase/internal/modelcontext"
	"github.com/JORDYNing/KnowBase/internal/types"
	"github.com/JORDYNing/KnowBase/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func steamDBSearchContext(t *testing.T) context.Context {
	t.Helper()
	return context.WithValue(t.Context(), types.TenantIDContextKey, uint64(7))
}

func TestSteamDBSearchRetainsAllEvidenceAndFiltersDomains(t *testing.T) {
	published := time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC)
	content := "24-hour peak 123456; all-time peak 345678; price ¥99; discount 25%; reviews 95%; release date 2025-01-01; developer Example; publisher Studio; other metric 42"
	service := &fakeWebSearchProvider{results: []*types.WebSearchResult{
		nil,
		{URL: "https://example.com/app/570/"},
		{URL: "https://steamdb.info.evil.example/app/570/"},
		{URL: "https://steamdb.info@evil.example/app/570/"},
		{URL: "https://evil.example@steamdb.info/app/570/"},
		{URL: "https://steamdb.info:444/app/570/"},
		{URL: "javascript:alert(1)"},
		{URL: "http://WWW.STEAMDB.INFO:80/app/570/#charts", Title: "Dota 2", Snippet: "Players online 76543", Content: content, Source: "provider-source", Age: "2 hours ago", PublishedAt: &published},
		{URL: "https://steamdb.info/app/570/#info", Title: "duplicate"},
		{URL: "https://steamdb.info/app/730/charts/", Content: "Other game players 22"},
	}}
	store := &memoryWebPages{pages: map[string]string{}}
	tool := NewSteamDBSearchTool(service, 3).WithPageSource(store)
	fetcher := newStubWebContentFetcher(nil, nil)
	tool.search.WithPageReader(NewWebFetchTool(fetcher))
	cfg := &types.WebSearchConfig{MaxResults: 9, CompressionMethod: "rag", IncludeDate: true}
	ctx := context.WithValue(steamDBSearchContext(t), types.TenantInfoContextKey, &types.Tenant{WebSearchConfig: cfg})
	result, err := tool.Execute(ctx, []byte(`{"query":"  Dota 2 players  "}`))
	require.NoError(t, err)
	require.True(t, result.Success)
	require.Equal(t, "(Dota 2 players) site:steamdb.info", service.request.Query)
	require.Equal(t, 3, service.request.MaxResults)
	require.True(t, service.request.IncludeDate)
	require.Equal(t, "rag", cfg.CompressionMethod)
	require.Empty(t, fetcher.callCount, "SteamDB must never be fetched")
	require.Equal(t, "steamdb", result.Data["source_type"])
	require.Equal(t, "web_search_results", result.Data["display_type"])
	rows := result.Data["results"].([]map[string]interface{})
	require.Len(t, rows, 2)
	row := rows[0]
	require.Equal(t, "https://steamdb.info/app/570/", row["url"])
	require.Equal(t, "Players online 76543", row["snippet"])
	require.Equal(t, content, row["content"])
	require.Equal(t, "provider-source", row["source"])
	require.Equal(t, "2 hours ago", row["age"])
	require.Equal(t, published.Format(time.RFC3339), row["published_at"])
	require.Equal(t, false, row["page_verified"])
	require.Contains(t, result.Output, content)
	require.NotContains(t, result.Output, "use web_fetch")
	require.Equal(t, "http://WWW.STEAMDB.INFO:80/app/570/#charts", service.results[7].URL)
	var saved struct {
		Query string                 `json:"query"`
		Row   map[string]interface{} `json:"result"`
	}
	require.NoError(t, json.Unmarshal([]byte(store.pages[row["full_output_path"].(string)]), &saved))
	require.Equal(t, "Dota 2 players", saved.Query)
	require.Equal(t, content, saved.Row["content"])
	require.Equal(t, row["snippet"], saved.Row["snippet"])
	require.True(t, CanRunConcurrently(ToolSteamDBSearch))
	require.NotContains(t, DefaultAllowedTools(), ToolSteamDBSearch)
}

func TestSteamDBSearchLongContentCanBeReadWithoutLoss(t *testing.T) {
	for _, field := range []string{"content", "snippet"} {
		t.Run(field, func(t *testing.T) {
			long := strings.Repeat("游戏信息", 4000) + " Players online 987654; all-time peak 1234567"
			hit := &types.WebSearchResult{URL: "https://steamdb.info/app/570/", Title: "Dota 2"}
			if field == "content" {
				hit.Snippet, hit.Content = "Price ¥99", long
			} else {
				hit.Snippet, hit.Content = long, "Developer Valve"
			}
			store := &memoryWebPages{pages: map[string]string{}}
			registry := NewToolRegistry()
			registry.SetMaxToolOutputSize(4096)
			registry.RegisterTool(NewSteamDBSearchTool(&fakeWebSearchProvider{results: []*types.WebSearchResult{hit}}, 5).WithPageSource(store))
			registry.RegisterTool(NewReadFileTool(nil).WithWebPages(store))
			result, err := registry.ExecuteTool(steamDBSearchContext(t), ToolSteamDBSearch, []byte(`{"query":"Dota 2"}`))
			require.NoError(t, err)
			require.True(t, result.Success)
			row := result.Data["results"].([]map[string]interface{})[0]
			require.Equal(t, long, row[field])
			path := row["full_output_path"].(string)
			model := modelcontext.NewRegistry(true).ModelToolResultForTool(ToolSteamDBSearch, result)
			require.Contains(t, model, `truncated="true"`)
			require.Contains(t, model, path)
			require.Contains(t, model, `tool="read_file"`)
			require.Contains(t, model, `verified="false"`)
			require.NotContains(t, model, "Read with web_fetch")
			// Traverse the bounded reader's line and within-line cursors to the
			// metrics at the end. No second search or network read is needed.
			offset, within, reads := 1, 0, 0
			var restored strings.Builder
			for ; reads < 100; reads++ {
				args, _ := json.Marshal(ReadFileInput{Path: path, Offset: offset, LineOffset: within})
				part, err := registry.ExecuteTool(steamDBSearchContext(t), ToolReadFile, args)
				require.NoError(t, err)
				require.True(t, part.Success, part.Error)
				restored.WriteString(part.Output)
				next, ok := part.Data["next_offset"].(int)
				if !ok {
					break
				}
				nextWithin, _ := part.Data["next_line_offset"].(int)
				require.True(t, next > offset || next == offset && nextWithin > within, "reader must make progress")
				offset, within = next, nextWithin
			}
			require.Less(t, reads, 100)
			require.Contains(t, restored.String(), "Players online 987654; all-time peak 1234567")
			require.Contains(t, restored.String(), "游戏信息")
		})
	}
}

func TestSteamDBSearchDeduplicatesPagesWithoutDroppingDifferentHits(t *testing.T) {
	firstDate := time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC)
	secondDate := firstDate.Add(24 * time.Hour)
	service := &fakeWebSearchProvider{results: []*types.WebSearchResult{
		{URL: "https://steamdb.info/app/570/", Title: "Game price", Snippet: "Price ¥99", Content: "Developer Valve", Source: "source-a", Age: "yesterday", PublishedAt: &firstDate},
		{URL: "http://www.steamdb.info/app/570/#charts", Title: "Game players", Snippet: "24-hour peak 12345", Content: "Players online 9876", Source: "source-b", Age: "today", PublishedAt: &secondDate},
	}}
	store := &memoryWebPages{pages: map[string]string{}}
	result, err := NewSteamDBSearchTool(service, 5).WithPageSource(store).Execute(steamDBSearchContext(t), []byte(`{"query":"game"}`))
	require.NoError(t, err)
	require.Equal(t, 1, result.Data["count"])
	row := result.Data["results"].([]map[string]interface{})[0]
	require.Equal(t, "Price ¥99\n\n24-hour peak 12345", row["snippet"])
	require.Equal(t, "Developer Valve\n\nPlayers online 9876", row["content"])
	hits := row["provider_results"].([]types.WebSearchResult)
	require.Len(t, hits, 2)
	require.Equal(t, "source-b", hits[1].Source)
	require.Equal(t, secondDate, *hits[1].PublishedAt)
	require.Equal(t, "http://www.steamdb.info/app/570/#charts", hits[1].URL)
	require.Equal(t, "Developer Valve", service.results[0].Content)
	model := modelcontext.NewRegistry(true).ModelToolResultForTool(ToolSteamDBSearch, result)
	require.Contains(t, model, "Players online 9876")
	snapshot := store.pages[row["full_output_path"].(string)]
	for _, evidence := range []string{"source-a", "source-b", "Game players", "Players online 9876", secondDate.Format(time.RFC3339), firstDate.Format(time.RFC3339)} {
		require.Contains(t, snapshot, evidence)
	}
}

func TestSteamDBSearchArgumentsLimitsAndEmpty(t *testing.T) {
	for _, args := range []string{`{`, `null`, `{"query":" "}`, `{"query":"q","count":0}`, `{"query":"q","count":-2}`, `{"query":"q","content":true}`, `{"query":"q"} {}`} {
		t.Run(args, func(t *testing.T) {
			service := &fakeWebSearchProvider{}
			result, _ := NewSteamDBSearchTool(service, 2).Execute(steamDBSearchContext(t), []byte(args))
			require.False(t, result.Success)
			require.Zero(t, service.calls)
		})
	}
	for _, tc := range []struct {
		count *int
		want  int
	}{
		{nil, 2}, {new(1), 1}, {new(99), 2},
	} {
		service := &fakeWebSearchProvider{results: []*types.WebSearchResult{
			{URL: "https://steamdb.info/app/1/"}, {URL: "https://steamdb.info/app/2/"}, {URL: "https://steamdb.info/app/3/"},
		}}
		args, _ := json.Marshal(SteamDBSearchInput{Query: "game", Count: tc.count})
		result, err := NewSteamDBSearchTool(service, 2).Execute(steamDBSearchContext(t), args)
		require.NoError(t, err)
		require.Equal(t, tc.want, result.Data["count"])
		require.Equal(t, tc.want, service.request.MaxResults)
		if tc.count != nil && *tc.count == 99 {
			require.Equal(t, true, result.Data["count_clamped"])
		}
	}
	tool := NewSteamDBSearchTool(&fakeWebSearchProvider{results: []*types.WebSearchResult{{URL: "https://example.com"}}}, 100)
	require.Equal(t, 20, tool.search.maxResults)
	require.Equal(t, types.DefaultWebSearchMaxResults, NewSteamDBSearchTool(nil, 0).search.maxResults)
	result, err := tool.Execute(steamDBSearchContext(t), []byte(`{"query":"missing"}`))
	require.NoError(t, err)
	require.True(t, result.Success)
	require.Equal(t, 0, result.Data["count"])
	require.Contains(t, result.Output, `"results": []`)
	require.Equal(t, "web_search_results", result.Data["display_type"])
}

type steamDBFailingSearch struct {
	fakeWebSearchProvider
	wait bool
}

type steamDBConcurrentSearch struct{ fakeWebSearchProvider }

func (*steamDBConcurrentSearch) Search(_ context.Context, req types.WebSearchRequest) ([]*types.WebSearchResult, error) {
	return []*types.WebSearchResult{{URL: "https://steamdb.info/app/570/", Content: req.Query}}, nil
}

func TestSteamDBConcurrentQueriesKeepIndependentSnapshots(t *testing.T) {
	store := &memoryWebPages{pages: map[string]string{}}
	tool := NewSteamDBSearchTool(&steamDBConcurrentSearch{}, 5).WithPageSource(store)
	var wg sync.WaitGroup
	for _, query := range []string{"Dota 2 overview", "Dota 2 current players"} {
		wg.Go(func() {
			args, _ := json.Marshal(SteamDBSearchInput{Query: query})
			result, err := tool.Execute(steamDBSearchContext(t), args)
			if !assert.NoError(t, err) || !assert.True(t, result.Success) {
				return
			}
			row := result.Data["results"].([]map[string]interface{})[0]
			hits := row["provider_results"].([]types.WebSearchResult)
			assert.Len(t, hits, 1)
			assert.Equal(t, "("+query+") site:steamdb.info", hits[0].Content)
			content, err := store.Read(t.Context(), row["full_output_path"].(string))
			assert.NoError(t, err)
			var saved struct {
				Query string `json:"query"`
			}
			assert.NoError(t, json.Unmarshal(content, &saved))
			assert.Equal(t, query, saved.Query)
		})
	}
	wg.Wait()
}

func (s *steamDBFailingSearch) Search(ctx context.Context, _ types.WebSearchRequest) ([]*types.WebSearchResult, error) {
	if s.wait {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return nil, errors.New("provider unavailable")
}

func TestSteamDBSearchFailureCancellationAndStorageFailure(t *testing.T) {
	for _, svc := range []interfaces.WebClient{nil, &steamDBFailingSearch{}} {
		result, err := NewSteamDBSearchTool(svc, 5).Execute(steamDBSearchContext(t), []byte(`{"query":"game"}`))
		require.Error(t, err)
		require.False(t, result.Success)
	}
	ctx, cancel := context.WithCancel(steamDBSearchContext(t))
	cancel()
	service := &fakeWebSearchProvider{}
	result, err := NewSteamDBSearchTool(service, 5).Execute(ctx, []byte(`{"query":"game"}`))
	require.ErrorIs(t, err, context.Canceled)
	require.False(t, result.Success)
	require.Zero(t, service.calls)
	ctx, cancel = context.WithTimeout(steamDBSearchContext(t), time.Millisecond)
	defer cancel()
	result, err = NewSteamDBSearchTool(&steamDBFailingSearch{wait: true}, 5).Execute(ctx, []byte(`{"query":"game"}`))
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.False(t, result.Success)
	result, err = NewSteamDBSearchTool(service, 5).Execute(t.Context(), []byte(`{"query":"game"}`))
	require.Error(t, err)
	require.False(t, result.Success)
	service.results = []*types.WebSearchResult{{URL: "https://steamdb.info/app/570/", Content: "Players online 123"}}
	for _, source := range []WebPageSource{nil, &memoryWebPages{fail: true}} {
		result, err = NewSteamDBSearchTool(service, 5).WithPageSource(source).Execute(steamDBSearchContext(t), []byte(`{"query":"game"}`))
		require.NoError(t, err)
		require.True(t, result.Success)
		row := result.Data["results"].([]map[string]interface{})[0]
		require.Equal(t, "Players online 123", row["content"])
		require.NotContains(t, row, "full_output_path")
		require.NotEmpty(t, row["storage_error"])
		model := modelcontext.NewRegistry(true).ModelToolResultForTool(ToolSteamDBSearch, result)
		require.Contains(t, model, "Players online 123")
		require.Contains(t, model, "<storage_error>")
	}
}

func TestSteamDBSearchSharesWebCitationsAndRetainsMetadata(t *testing.T) {
	registry := modelcontext.NewRegistry(true)
	registry.ModelToolResultForTool(ToolWebSearch, &types.ToolResult{Success: true, Data: map[string]interface{}{
		"display_type": "web_search_results", "results": []map[string]interface{}{{"url": "https://example.com/a", "snippet": "Article"}},
	}})
	service := &fakeWebSearchProvider{results: []*types.WebSearchResult{{URL: "https://steamdb.info/app/570/", Title: "Dota 2", Snippet: "Players 123", Content: "Peak 456", Source: "Provider", Age: "today"}}}
	result, err := NewSteamDBSearchTool(service, 5).WithPageSource(&memoryWebPages{pages: map[string]string{}}).Execute(steamDBSearchContext(t), []byte(`{"query":"Dota 2"}`))
	require.NoError(t, err)
	output := registry.ModelToolResultForTool(ToolSteamDBSearch, result)
	for _, text := range []string{`id="url://2"`, "Players 123", "Peak 456", "<source>Provider</source>", "<age>today</age>", "<searched_at>", "<full_search_result", `verified="false"`} {
		require.Contains(t, output, text)
	}
	require.Contains(t, registry.DecodeOutputText(`<ref id="url://2"/>`), "https://steamdb.info/app/570/")
	// The result card and history sanitizer must preserve the full content
	// and its durable read address even when textual Output is compacted.
	client := SanitizeToolResultForClient(ToolSteamDBSearch, result)
	rows := client["results"].([]map[string]interface{})
	require.Equal(t, "Peak 456", rows[0]["content"])
	require.True(t, strings.HasPrefix(fmt.Sprint(rows[0]["full_output_path"]), "web://"))
	history := SanitizeAgentStepsForStorage([]types.AgentStep{{ToolCalls: []types.ToolCall{{Name: ToolSteamDBSearch, Result: result}}}})
	require.Equal(t, result.Data["results"], history[0].ToolCalls[0].Result.Data["results"])
}
