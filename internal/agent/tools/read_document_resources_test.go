package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/JORDYNing/KnowBase/internal/application/access"
	"github.com/JORDYNing/KnowBase/internal/types"
)

const imageEvidenceRef = "resource://AbCdEfGhIjKlMnOpQrStUv"

type workspaceFileCatalog map[string]uint64

func (c workspaceFileCatalog) ResolvePath(_ context.Context, reference string) (string, *types.StoredResource, error) {
	owner, ok := c[reference]
	if !ok {
		return "", nil, access.ErrNotFound
	}
	handle, _ := types.ParseResourcePath(reference)
	path := fmt.Sprintf("local://%d/%s.png", owner, handle)
	return path, &types.StoredResource{Handle: handle, TenantID: owner, PhysicalPath: path}, nil
}

type deniedImageEvidenceMessage struct{}

func (deniedImageEvidenceMessage) GetMessage(context.Context, string, string) (*types.Message, error) {
	return nil, access.ErrForbidden
}

func roundTripImageEvidenceMessage(t *testing.T, message *types.Message) *types.Message {
	t.Helper()
	encoded, err := json.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	var reloaded types.Message
	if err := json.Unmarshal(encoded, &reloaded); err != nil {
		t.Fatal(err)
	}
	return &reloaded
}

// Exercise Execute, storage sanitization, JSON persistence, and authorization.
// Only repository and catalog lookups are faked; no model is needed.
func TestReadDocumentWorkspaceImageEvidenceSurvivesPersistence(t *testing.T) {
	for _, source := range []string{"content", "image_info", "both"} {
		t.Run(source, func(t *testing.T) {
			ctx := types.WithCaller(context.Background(), types.Caller{
				TenantID: 1, UserID: "viewer", Role: types.TenantRoleContributor,
			})
			doc := &types.Knowledge{
				ID: "doc-1", TenantID: 1, KnowledgeBaseID: "workspace-kb", Title: "Image document",
			}
			chunk := &types.Chunk{
				ID: "chunk-1", TenantID: 1, KnowledgeID: doc.ID, KnowledgeBaseID: doc.KnowledgeBaseID,
				ChunkType: types.ChunkTypeText, IsEnabled: true, Content: "Chart description",
			}
			if source != "image_info" {
				chunk.Content += " ![chart](" + imageEvidenceRef + ")"
			}
			if source != "content" {
				images, err := json.Marshal([]types.ImageInfo{{URL: imageEvidenceRef, Caption: "Chart"}})
				if err != nil {
					t.Fatal(err)
				}
				chunk.ImageInfo = string(images)
			}
			tool := NewReadDocumentTool(
				&readDocKnowledgeService{docs: map[string]*types.Knowledge{doc.ID: doc}},
				&readDocChunkService{repo: &readDocChunkRepo{ordered: []*types.Chunk{chunk}}},
				types.SearchTargets{{
					Type: types.SearchTargetTypeKnowledgeBase, KnowledgeBaseID: doc.KnowledgeBaseID, TenantID: 1,
				}},
			)
			result, err := tool.Execute(ctx, json.RawMessage(`{"id":"doc-1"}`))
			if err != nil || !result.Success {
				t.Fatalf("read_document failed: %v, %+v", err, result)
			}
			original, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			steps := []types.AgentStep{{ToolCalls: []types.ToolCall{{Name: ToolReadDocument, Result: result}}}}
			catalog := workspaceFileCatalog{imageEvidenceRef: 1}
			message := &types.Message{ID: "message", Role: "assistant", AgentID: "builtin-smart-reasoning", AgentTenantID: 1, AgentSteps: steps}
			authorize := func(msg *types.Message, ref string) error {
				_, err := access.AuthorizeMessageFile(ctx, msg, ref, catalog)
				return err
			}
			// A full result survives the normal JSON representation even before this fix.
			if err := authorize(roundTripImageEvidenceMessage(t, message), imageEvidenceRef); err != nil {
				t.Fatalf("uncompacted retrieved evidence must authorize: %v", err)
			}
			message.AgentSteps = SanitizeAgentStepsForStorage(steps)
			if err := authorize(message, imageEvidenceRef); err != nil {
				t.Errorf("retrieved image must remain accessible before reload: %v", err)
			}
			reloaded := roundTripImageEvidenceMessage(t, message)
			if err := authorize(reloaded, imageEvidenceRef); err != nil {
				t.Errorf("retrieved image must remain accessible after reload: %v", err)
			}
			after, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			if string(original) != string(after) {
				t.Error("sanitizer mutated the original model result")
			}
			if _, exists := reloaded.AgentSteps[0].ToolCalls[0].Result.Data["chunks"]; exists {
				t.Error("full chunk payload must remain omitted")
			}
			_, err = access.AuthorizeMessageFile(ctx, reloaded, imageEvidenceRef, workspaceFileCatalog{imageEvidenceRef: 2})
			if !errors.Is(err, access.ErrForbidden) {
				t.Fatalf("another workspace's file must be denied: %v", err)
			}
			other := "resource://ZbCdEfGhIjKlMnOpQrStUv"
			catalog[other] = 1
			if err := authorize(reloaded, other); !errors.Is(err, access.ErrForbidden) {
				t.Fatalf("unreferenced image must be denied: %v", err)
			}
			// The file proxy must stop when the session/message lookup denies access.
			_, err = access.ResolveMessageFile(ctx, "other-session", "other-message", imageEvidenceRef,
				deniedImageEvidenceMessage{}, catalog)
			if err == nil {
				t.Fatal("denied message lookup must not yield file access")
			}
		})
	}
}

func TestReadDocumentResourceReferencesAreCompactAndCanonical(t *testing.T) {
	other := "resource://ZbCdEfGhIjKlMnOpQrStUv"
	hidden := "resource://YbCdEfGhIjKlMnOpQrStUv"
	images, err := json.Marshal([]types.ImageInfo{
		{URL: imageEvidenceRef, Caption: hidden, OriginalURL: hidden, OCRText: hidden},
		{URL: other},
		{URL: "https://example.com/a.png"},
		{URL: imageEvidenceRef + "longer"},
	})
	if err != nil {
		t.Fatal(err)
	}
	rows := []readChunkRow{
		{chunk: &types.Chunk{
			Content:   imageEvidenceRef + " " + imageEvidenceRef + " " + imageEvidenceRef + "longer",
			ImageInfo: string(images),
		}},
		{chunk: &types.Chunk{Content: imageEvidenceRef, ImageInfo: "invalid JSON"}},
	}
	tool := &ReadDocumentTool{}
	doc := &types.Knowledge{ID: "doc", KnowledgeBaseID: "kb"}
	refs, _ := tool.buildData(doc, 2, rows)["resource_references"].([]map[string]interface{})
	if len(refs) != 2 || refs[0]["url"] != imageEvidenceRef || refs[1]["url"] != other {
		t.Fatalf("expected two unique canonical returned resources, got %#v", refs)
	}
	for _, ref := range refs {
		if len(ref) != 1 {
			t.Fatalf("resource evidence must not retain text: %#v", ref)
		}
	}
	empty := []readChunkRow{{chunk: &types.Chunk{Content: "no image", ImageInfo: "bad JSON"}}}
	got, _ := tool.buildData(doc, 1, empty)["resource_references"].([]map[string]interface{})
	if len(got) != 0 {
		t.Fatalf("unexpected evidence: %#v", got)
	}
}

func TestReadDocumentFAQAnswerPreservesWorkspaceImageEvidence(t *testing.T) {
	ctx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 1, UserID: "viewer", Role: types.TenantRoleContributor,
	})
	faqMeta, err := json.Marshal(types.FAQChunkMetadata{
		StandardQuestion: "如何配置共享空间权限？",
		Answers:          []string{"配置步骤示意图：![权限配置](" + imageEvidenceRef + ")"},
	})
	if err != nil {
		t.Fatal(err)
	}
	doc := &types.Knowledge{
		ID: "faq-doc-1", TenantID: 1, KnowledgeBaseID: "workspace-kb", Title: "FAQ",
	}
	// Question-only indexing leaves the image URL only in FAQ metadata Answers.
	chunk := &types.Chunk{
		ID: "faq-1", TenantID: 1, KnowledgeID: doc.ID, KnowledgeBaseID: doc.KnowledgeBaseID,
		ChunkType: types.ChunkTypeFAQ, IsEnabled: true,
		Content:  "如何配置共享空间权限？",
		Metadata: faqMeta,
	}
	tool := NewReadDocumentTool(
		&readDocKnowledgeService{docs: map[string]*types.Knowledge{doc.ID: doc}},
		&readDocChunkService{repo: &readDocChunkRepo{ordered: []*types.Chunk{chunk}}},
		types.SearchTargets{{
			Type: types.SearchTargetTypeKnowledgeBase, KnowledgeBaseID: doc.KnowledgeBaseID, TenantID: 1,
		}},
	)
	result, err := tool.Execute(ctx, json.RawMessage(`{"id":"faq-doc-1"}`))
	if err != nil || !result.Success {
		t.Fatalf("read_document FAQ failed: %v, %+v", err, result)
	}
	steps := SanitizeAgentStepsForStorage([]types.AgentStep{{
		ToolCalls: []types.ToolCall{{Name: ToolReadDocument, Result: result}},
	}})
	msg := roundTripImageEvidenceMessage(t, &types.Message{
		ID: "msg-faq", Role: "assistant", AgentID: "builtin-smart-reasoning", AgentTenantID: 1,
		AgentSteps: steps,
	})
	if _, err := access.AuthorizeMessageFile(ctx, msg, imageEvidenceRef, workspaceFileCatalog{imageEvidenceRef: 1}); err != nil {
		t.Fatalf("FAQ answer image from workspace KB must authorize after reload: %v", err)
	}
}
