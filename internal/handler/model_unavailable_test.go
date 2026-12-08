package handler

import (
	"testing"

	"github.com/JORDYNing/KnowBase/internal/types"
	"github.com/stretchr/testify/require"
)

func TestUnavailableSavedModelCanBeManagedButNotIntroduced(t *testing.T) {
	params := &types.ModelParameters{Provider: "retired-cloud-provider", BaseURL: "https://example.com/v1"}
	require.NoError(t, validateCatalogParametersForUpdate("model", types.ModelTypeKnowledgeQA, params, params.Provider))
	require.Error(t, validateCatalogParametersForUpdate("model", types.ModelTypeKnowledgeQA, params, "openai"))
	require.Error(t, validateCatalogParameters("model", types.ModelTypeKnowledgeQA, params))
	params.Provider = "generic"
	require.NoError(t, validateCatalogParametersForUpdate("model", types.ModelTypeKnowledgeQA, params, "retired-cloud-provider"))
}
