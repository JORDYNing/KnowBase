package handler

import (
	"context"
	"net/http"
	"testing"

	"github.com/JORDYNing/KnowBase/internal/types"
	"github.com/stretchr/testify/require"
)

type renameHandlerKnowledge struct {
	mutationAdmissionKnowledge
	update *types.Knowledge
}

func (s *renameHandlerKnowledge) UpdateKnowledge(_ context.Context, k *types.Knowledge) error {
	s.update = k
	return nil
}

func TestUpdateKnowledgeBindsOptionalFileName(t *testing.T) {
	for _, tc := range []struct {
		body, name string
		specified  bool
	}{
		{`{"file_name":"新文件.pdf"}`, "新文件.pdf", true},
		{`{"file_name":""}`, "", true},
		{`{"description":"summary"}`, "", false},
	} {
		t.Run(tc.body, func(t *testing.T) {
			kg := &renameHandlerKnowledge{mutationAdmissionKnowledge: mutationAdmissionKnowledge{rows: []*types.Knowledge{admissionKnowledge(false)}}}
			h := &KnowledgeHandler{kgService: kg}
			r := documentHandlerRouter()
			r.PUT("/:id", h.UpdateKnowledge)
			result := mutationRequest(r, http.MethodPut, "/doc", tc.body)
			require.Equal(t, 200, result.Code, result.Body.String())
			require.NotNil(t, kg.update)
			require.Equal(t, tc.specified, kg.update.FileNameSpecified)
			require.Equal(t, tc.name, kg.update.FileName)
			require.Equal(t, "doc", kg.update.ID)
		})
	}
}
