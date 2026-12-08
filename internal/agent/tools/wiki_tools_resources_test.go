package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/JORDYNing/KnowBase/internal/application/access"
	"github.com/JORDYNing/KnowBase/internal/types"
)

const (
	wikiKBA      = "11111111-1111-4111-8111-111111111111"
	wikiKBB      = "22222222-2222-4222-8222-222222222222"
	wikiImageA   = "resource://WkImAgEa00000000000001"
	wikiImageB   = "resource://WkImAgEb00000000000002"
	wikiImageMid = "resource://WkImAgEmId000000000003"
)

// Exercise wiki_read_page Execute -> SanitizeAgentStepsForStorage -> JSON
// persistence -> access.AuthorizeMessageFile, including multi-KB isolation
// and output-budget truncation/omission boundaries.
func TestWikiReadPageWorkspaceImageEvidenceSurvivesPersistence(t *testing.T) {
	ctx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 1, UserID: "viewer", Role: types.TenantRoleContributor,
	})
	svc := &fakeWikiPageService{
		pages: map[string]*types.WikiPage{
			wikiPageKey(wikiKBA, "arch/overview"): {
				KnowledgeBaseID: wikiKBA,
				Slug:            "arch/overview",
				Title:           "系统架构概览",
				PageType:        types.WikiPageTypeConcept,
				Summary:         "核心拓扑说明",
				Content:         "中文架构说明 ![核心拓扑](" + wikiImageA + ")\n以及重复引用 ![图2](" + wikiImageA + ")",
			},
			wikiPageKey(wikiKBB, "arch/other"): {
				KnowledgeBaseID: wikiKBB,
				Slug:            "arch/other",
				Title:           "另一个空间的页面",
				PageType:        types.WikiPageTypeConcept,
				Summary:         "另一张图",
				Content:         "外部页面 ![外图](" + wikiImageB + ")",
			},
		},
	}

	tool := NewWikiReadPageTool(svc, nil, []WikiScope{
		{KnowledgeBaseID: wikiKBA},
		{KnowledgeBaseID: wikiKBB},
	}, nil)
	res, err := tool.Execute(ctx, json.RawMessage(`{"slugs":["arch/overview","arch/other"]}`))
	if err != nil || !res.Success {
		t.Fatalf("wiki_read_page failed: err=%v res=%+v", err, res)
	}

	steps := SanitizeAgentStepsForStorage([]types.AgentStep{{
		ToolCalls: []types.ToolCall{{Name: ToolWikiReadPage, Result: res}},
	}})
	msg := &types.Message{
		ID:            "msg-wiki-1",
		Role:          "assistant",
		AgentID:       "builtin-smart-reasoning",
		AgentTenantID: 1,

		AgentSteps: steps,
	}

	catalog := workspaceFileCatalog{wikiImageA: 1, wikiImageB: 2}

	// Both before and after JSON reload, the workspace's image must authorize
	// while another workspace's image in the same batch must stay denied.
	for _, candidate := range []*types.Message{msg, roundTripImageEvidenceMessage(t, msg)} {
		if _, err := access.AuthorizeMessageFile(ctx, candidate, wikiImageA, catalog); err != nil {
			t.Fatalf("workspace wiki image must authorize: %v", err)
		}
		if _, err := access.AuthorizeMessageFile(
			ctx, candidate, wikiImageB, catalog,
		); !errors.Is(err, access.ErrForbidden) {
			t.Fatalf("other workspace’s image must deny: %v", err)
		}
	}

}

func TestWikiReadPageBudgetExcludesOmittedAndTrimmedResources(t *testing.T) {
	ctx := WithOutputBudget(types.WithCaller(context.Background(), types.Caller{
		TenantID: 1, UserID: "viewer", Role: types.TenantRoleContributor,
	}), 900)
	longPad := strings.Repeat("段落正文填充内容。", 60)
	svc := &fakeWikiPageService{
		pages: map[string]*types.WikiPage{
			wikiPageKey(wikiKBA, "first"): {
				KnowledgeBaseID: wikiKBA,
				Slug:            "first",
				Title:           "First",
				PageType:        types.WikiPageTypeConcept,
				Content: "头部图 ![](" + wikiImageA + ")\n" +
					longPad + "\n中间被截断的图 ![](" + wikiImageMid + ")\n" + longPad,
			},
			wikiPageKey(wikiKBA, "second"): {
				KnowledgeBaseID: wikiKBA,
				Slug:            "second",
				Title:           "Second",
				PageType:        types.WikiPageTypeConcept,
				Content:         "被整页省略的图 ![](" + wikiImageB + ")\n" + longPad,
			},
		},
	}

	tool := NewWikiReadPageTool(svc, nil, []WikiScope{{KnowledgeBaseID: wikiKBA}}, nil)
	res, err := tool.Execute(ctx, json.RawMessage(`{"slugs":["first","second"]}`))
	if err != nil || !res.Success {
		t.Fatalf("wiki_read_page failed: err=%v res=%+v", err, res)
	}
	if strings.Contains(res.Output, wikiImageMid) {
		t.Fatalf("expected middle image to be truncated out of output")
	}
	if strings.Contains(res.Output, wikiImageB) {
		t.Fatalf("expected second page image to be omitted from output")
	}

	steps := SanitizeAgentStepsForStorage([]types.AgentStep{{
		ToolCalls: []types.ToolCall{{Name: ToolWikiReadPage, Result: res}},
	}})
	msg := roundTripImageEvidenceMessage(t, &types.Message{
		ID:            "msg-wiki-budget",
		Role:          "assistant",
		AgentID:       "builtin-smart-reasoning",
		AgentTenantID: 1,

		AgentSteps: steps,
	})
	catalog := workspaceFileCatalog{wikiImageA: 1, wikiImageMid: 1, wikiImageB: 1}

	if _, err := access.AuthorizeMessageFile(ctx, msg, wikiImageA, catalog); err != nil {
		t.Fatalf("visible head image must authorize: %v", err)
	}
	if _, err := access.AuthorizeMessageFile(
		ctx, msg, wikiImageMid, catalog,
	); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("truncated-away middle image must deny: %v", err)
	}
	if _, err := access.AuthorizeMessageFile(
		ctx, msg, wikiImageB, catalog,
	); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("omitted page image must deny: %v", err)
	}
}

func TestWikiSearchWorkspaceImageEvidenceSurvivesPersistence(t *testing.T) {
	ctx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 1, UserID: "viewer", Role: types.TenantRoleContributor,
	})
	farPadding := strings.Repeat("无关背景文本。", 200)
	svc := &fakeWikiPageService{
		searchResults: map[string][]*types.WikiPage{
			wikiKBA: {{
				KnowledgeBaseID: wikiKBA,
				Slug:            "net/topology",
				Title:           "网络拓扑",
				PageType:        types.WikiPageTypeConcept,
				Summary:         "概要见图 ![](" + wikiImageA + ")",
				Content:         "关键词命中附近" + farPadding + "正文深处未展示图 ![](" + wikiImageMid + ")",
			}},
		},
	}

	tool := NewWikiSearchTool(svc, nil, []WikiScope{{KnowledgeBaseID: wikiKBA}}, nil)
	res, err := tool.Execute(ctx, json.RawMessage(`{"query":"关键词"}`))
	if err != nil || !res.Success {
		t.Fatalf("wiki_search failed: err=%v res=%+v", err, res)
	}
	if strings.Contains(res.Output, wikiImageMid) {
		t.Fatalf("expected unshown body image to remain outside search snippet")
	}

	steps := SanitizeAgentStepsForStorage([]types.AgentStep{{
		ToolCalls: []types.ToolCall{{Name: ToolWikiSearch, Result: res}},
	}})
	msg := roundTripImageEvidenceMessage(t, &types.Message{
		ID:            "msg-wiki-search",
		Role:          "assistant",
		AgentID:       "builtin-smart-reasoning",
		AgentTenantID: 1,

		AgentSteps: steps,
	})
	catalog := workspaceFileCatalog{wikiImageA: 1, wikiImageMid: 1, wikiImageB: 1}

	if _, err := access.AuthorizeMessageFile(ctx, msg, wikiImageA, catalog); err != nil {
		t.Fatalf("summary image returned by wiki_search must authorize: %v", err)
	}
	if _, err := access.AuthorizeMessageFile(
		ctx, msg, wikiImageMid, catalog,
	); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("unshown body image outside snippet must deny: %v", err)
	}
}

func TestWikiSearchRegistryTruncationExcludesDiscardedMiddleHitEvidence(t *testing.T) {
	ctx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 1, UserID: "viewer", Role: types.TenantRoleContributor,
	})
	const middleKB = "33333333-3333-4333-8333-333333333333"
	filler := strings.Repeat("共享知识库架构说明内容。", 60)
	svc := &fakeWikiPageService{
		searchResults: map[string][]*types.WikiPage{
			wikiKBA: {{
				KnowledgeBaseID: wikiKBA,
				Slug:            "hit/head",
				Title:           "头部命中",
				PageType:        types.WikiPageTypeConcept,
				Summary:         "首图 ![](" + wikiImageA + ") " + filler,
				Content:         "关键词头部命中",
			}},
			middleKB: {{
				KnowledgeBaseID: middleKB,
				Slug:            "hit/middle",
				Title:           "中间被截断命中",
				PageType:        types.WikiPageTypeConcept,
				Summary:         filler + " 中间图 ![](" + wikiImageMid + ") " + filler,
				Content:         "关键词中间命中",
			}},
			wikiKBB: {{
				KnowledgeBaseID: wikiKBB,
				Slug:            "hit/tail",
				Title:           "尾部命中",
				PageType:        types.WikiPageTypeConcept,
				Summary:         filler + " 尾图 ![](" + wikiImageB + ")",
				Content:         "关键词尾部命中",
			}},
		},
	}

	reg := NewToolRegistry()
	reg.SetMaxToolOutputSize(700)
	reg.RegisterTool(NewWikiSearchTool(svc, nil, []WikiScope{
		{KnowledgeBaseID: wikiKBA},
		{KnowledgeBaseID: middleKB},
		{KnowledgeBaseID: wikiKBB},
	}, nil))

	res, err := reg.ExecuteTool(ctx, ToolWikiSearch, json.RawMessage(`{"query":"关键词"}`))
	if err != nil || !res.Success {
		t.Fatalf("registry ExecuteTool(wiki_search) failed: err=%v res=%+v", err, res)
	}
	if !strings.Contains(res.Output, wikiImageA) {
		t.Fatalf("expected head hit image to remain in truncated output, got:\n%s", res.Output)
	}
	if strings.Contains(res.Output, wikiImageMid) {
		t.Fatalf("expected middle hit image to be removed by truncation, got:\n%s", res.Output)
	}

	steps := SanitizeAgentStepsForStorage([]types.AgentStep{{
		ToolCalls: []types.ToolCall{{Name: ToolWikiSearch, Result: res}},
	}})
	msg := roundTripImageEvidenceMessage(t, &types.Message{
		ID:            "msg-wiki-search-trunc",
		Role:          "assistant",
		AgentID:       "builtin-smart-reasoning",
		AgentTenantID: 1,

		AgentSteps: steps,
	})
	catalog := workspaceFileCatalog{wikiImageA: 1, wikiImageMid: 1, wikiImageB: 1}

	if _, err := access.AuthorizeMessageFile(ctx, msg, wikiImageA, catalog); err != nil {
		t.Fatalf("surviving head hit image must authorize: %v", err)
	}
	if _, err := access.AuthorizeMessageFile(
		ctx, msg, wikiImageMid, catalog,
	); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("discarded middle hit image must deny: %v", err)
	}
}
