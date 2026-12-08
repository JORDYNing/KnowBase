package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/JORDYNing/KnowBase/internal/infrastructure/youtube"
	"github.com/JORDYNing/KnowBase/internal/types"
	"github.com/JORDYNing/KnowBase/internal/types/interfaces"
	"github.com/JORDYNing/KnowBase/internal/utils"
)

// YouTubeSearchInput searches public video metadata, without downloading or importing videos.
type YouTubeSearchInput struct {
	Query string `json:"query" jsonschema:"Keywords for related YouTube videos"`
	Count *int   `json:"count,omitempty" jsonschema:"Number of videos, 1 to the configured web search maximum; omit for the maximum"`
}

type YouTubeSearchTool struct {
	BaseTool
	search *WebSearchTool
}

func NewYouTubeSearchTool(provider interfaces.WebClient, maxResults int) *YouTubeSearchTool {
	search := NewWebSearchTool(provider, maxResults)
	if provider != nil {
		search.provider = &youtubeVideoSearchClient{WebClient: provider}
	}
	return &YouTubeSearchTool{
		BaseTool: NewBaseTool(ToolYouTubeSearch, `Search YouTube videos related to the user's keywords using the configured web search provider.
When the user mentions YouTube and supplies search keywords, also call available knowledge search and web_search in the same round, unless the user restricts sources.
Returns video titles, canonical playback URLs, search snippets and provider dates when available. These are search summaries, not watched videos or verified transcripts.
Only searches; does not download subtitles or import content. A supplied video URL with an explicit subtitle import request belongs to youtube_transcript_import.
Do not send private knowledge-base content or credentials to public search.`, patchWebSearchCountSchema(utils.GenerateSchema[YouTubeSearchInput](), search.maxResults)),
		search: search,
	}
}

func (t *YouTubeSearchTool) Execute(ctx context.Context, args json.RawMessage) (*types.ToolResult, error) {
	if tenantID, _ := ctx.Value(types.TenantIDContextKey).(uint64); tenantID == 0 {
		err := fmt.Errorf("tenant ID missing from search context")
		return &types.ToolResult{Success: false, Error: err.Error()}, err
	}
	var input YouTubeSearchInput
	decoder := json.NewDecoder(bytes.NewReader(args))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return &types.ToolResult{Success: false, Error: "invalid YouTube search arguments: " + err.Error()}, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		err := fmt.Errorf("YouTube search arguments must be a single JSON object")
		return &types.ToolResult{Success: false, Error: err.Error()}, err
	}
	// The shared web tool owns count validation, tenant settings, timeout and provider handling.
	searchArgs, err := json.Marshal(WebSearchInput{Query: input.Query, Count: input.Count})
	if err != nil {
		return &types.ToolResult{Success: false, Error: err.Error()}, err
	}
	result, err := t.search.Execute(ctx, searchArgs)
	if result != nil && result.Data != nil {
		result.Data["display_type"] = "web_search_results"
		result.Data["source_type"] = "youtube"
		if rows, ok := result.Data["results"].([]map[string]interface{}); ok {
			for _, row := range rows {
				row["source_type"] = "youtube"
			}
		}
		result.Output = strings.Replace(result.Output, "=== Web Search Results ===", "=== YouTube Search Results ===", 1)
		result.Output = strings.Replace(result.Output, "No web search results found", "No YouTube video search results found", 1)
	}
	return result, err
}

// Restrict both the external query and the returned URLs. Search providers may ignore site operators.
type youtubeVideoSearchClient struct {
	interfaces.WebClient
}

func (s *youtubeVideoSearchClient) Search(ctx context.Context, req types.WebSearchRequest) ([]*types.WebSearchResult, error) {
	if s.WebClient == nil {
		return nil, fmt.Errorf("YouTube search requires a configured web search service")
	}
	req.Query = "(" + req.Query + ") (site:youtube.com/watch OR site:youtube.com/shorts OR site:youtube.com/live OR site:youtu.be)"
	results, err := s.WebClient.Search(ctx, req)
	if err != nil {
		return nil, err
	}
	filtered := make([]*types.WebSearchResult, 0, len(results))
	seen := make(map[string]bool)
	for _, result := range results {
		if result == nil {
			continue
		}
		id, canonical, err := youtube.NormalizeURL(result.URL)
		if err != nil || seen[id] {
			continue
		}
		seen[id] = true
		copied := *result
		copied.URL, copied.Source = canonical, "YouTube"
		// Some providers (including Baidu) put search summaries only in Content.
		// Keep a bounded excerpt as unverified search evidence, never fetched video content.
		if strings.TrimSpace(copied.Snippet) == "" {
			copied.Snippet = TruncateToolOutput(copied.Content, 1500)
		}
		copied.Content = ""
		filtered = append(filtered, &copied)
	}
	return filtered, nil
}
