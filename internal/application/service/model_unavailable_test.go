package service

import (
	"context"
	"testing"

	"github.com/JORDYNing/KnowBase/internal/types"
	"github.com/stretchr/testify/require"
)

func TestUnavailableModelKeepsItsRecordAndBindings(t *testing.T) {
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))
	row := &types.Model{ID: "retired-model", TenantID: 1, Name: "saved-model", Source: types.ModelSourceRemote,
		Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive,
		Parameters: types.ModelParameters{Provider: "retired-cloud-provider", BaseURL: "https://example.com/v1", AppSecret: "preserved-secret"},
	}
	kbBindings := []types.ModelUsageResource{{ID: "kb-1", Name: "Existing knowledge", Bindings: []types.ModelUsageBinding{types.ModelUsageBindingSummaryModel}}}
	agentBindings := []types.ModelUsageResource{{ID: "agent-1", Name: "Existing agent", Bindings: []types.ModelUsageBinding{types.ModelUsageBindingChatModel}}}
	writes := 0
	svc := &modelService{
		repo:      &stubModelRepoForDelete{model: row, delete: func(string) error { writes++; return nil }, update: func(*types.Model) error { writes++; return nil }},
		kbRepo:    &stubKBRepoForModelDelete{usages: kbBindings},
		agentRepo: &stubAgentRepoForModelDelete{usages: agentBindings},
	}
	stored, err := svc.GetModelByID(ctx, row.ID)
	require.NoError(t, err)
	require.Same(t, row, stored)
	before, err := svc.getModelUsageDetails(ctx, 1, row.ID)
	require.NoError(t, err)
	_, err = svc.GetChatModel(ctx, row.ID)
	require.Error(t, err)
	require.Contains(t, err.Error(), "不可用，请重新配置")
	after, err := svc.getModelUsageDetails(ctx, 1, row.ID)
	require.NoError(t, err)
	require.Equal(t, before, after)
	require.Equal(t, kbBindings, after.KnowledgeBases)
	require.Equal(t, agentBindings, after.Agents)
	require.Equal(t, "preserved-secret", row.Parameters.AppSecret)
	require.Zero(t, writes, "runtime refusal must not update or delete any records")
}
