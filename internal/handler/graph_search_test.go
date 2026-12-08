package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/JORDYNing/KnowBase/internal/application/access"
	"github.com/JORDYNing/KnowBase/internal/application/repository"
	apperrors "github.com/JORDYNing/KnowBase/internal/errors"
	"github.com/JORDYNing/KnowBase/internal/middleware"
	"github.com/JORDYNing/KnowBase/internal/types"
	"github.com/JORDYNing/KnowBase/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type graphSearchHandlerServiceStub struct {
	calls int
	req   types.GraphSearchRequest
	kb    *types.KnowledgeBase
	grant bool
	err   error
}

func (s *graphSearchHandlerServiceStub) Search(
	ctx context.Context, kb *types.KnowledgeBase, req types.GraphSearchRequest,
) (*types.GraphSearchResult, error) {
	s.calls++
	s.req, s.kb = req, kb
	s.grant = access.HasKBGrant(ctx, kb.ID, kb.TenantID, types.KBPermissionRead)
	return &types.GraphSearchResult{
		KnowledgeBaseID: kb.ID, Query: req.Query,
		Entities: []types.GraphSearchEntity{}, Relationships: []types.GraphSearchRelation{},
		SourceChunks: []types.GraphSearchSourceChunk{},
	}, s.err
}

func graphSearchHandlerRouter(
	kbService interfaces.KnowledgeBaseService,
	svc interfaces.GraphSearchService, caller uint64, scope *types.TenantAPIKeyScope,
) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler(), func(c *gin.Context) {
		c.Set(types.TenantIDContextKey.String(), caller)
		c.Set(types.UserIDContextKey.String(), "reader")
		if scope != nil {
			c.Request = c.Request.WithContext(types.WithTenantAPIKeyScope(c.Request.Context(), *scope))
		}
		c.Next()
	})
	kbHandler := &KnowledgeBaseHandler{service: kbService}
	h := NewGraphSearchHandler(kbHandler, svc)
	r.POST("/knowledge-bases/:id/graph-search", h.Search)
	return r
}

func graphSearchHandlerKB(owner uint64) *stubKBOnlyService {
	return &stubKBOnlyService{getByID: func(_ context.Context, id string) (*types.KnowledgeBase, error) {
		return &types.KnowledgeBase{ID: id, TenantID: owner}, nil
	}}
}

func TestGraphSearchHandlerValidation(t *testing.T) {
	for name, body := range map[string]string{
		"empty":            "",
		"missing query":    `{}`,
		"null root":        `null`,
		"query whitespace": `{"query":"   "}`,
		"wrong query type": `{"query":1}`,
		"unknown field":    `{"query":"Acme","tenant_id":7}`,
		"trailing object":  `{"query":"Acme"} {}`,
		"fractional limit": `{"query":"Acme","max_nodes":1.5}`,
		"negative limit":   `{"query":"Acme","max_source_chunks":-1}`,
		"excessive limit":  `{"query":"Acme","max_relations":201}`,
		"long query":       `{"query":"` + strings.Repeat("中", 513) + `"}`,
		"large body":       `{"query":"Acme"}` + strings.Repeat(" ", 8192),
	} {
		t.Run(name, func(t *testing.T) {
			svc := &graphSearchHandlerServiceStub{}
			w := httptest.NewRecorder()
			graphSearchHandlerRouter(graphSearchHandlerKB(1), svc, 1, nil).
				ServeHTTP(w, httptest.NewRequest(http.MethodPost,
					"/knowledge-bases/kb/graph-search", strings.NewReader(body)))
			require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
			require.Zero(t, svc.calls)
			require.Contains(t, w.Body.String(), `"code":1000`)
		})
	}
}

func TestGraphSearchHandlerAccessAndErrors(t *testing.T) {
	svc := &graphSearchHandlerServiceStub{}
	r := graphSearchHandlerRouter(graphSearchHandlerKB(7), svc, 7, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/knowledge-bases/kb/graph-search",
		strings.NewReader(`{"query":" Acme "}`)))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.True(t, svc.grant, "the service receives the exact KB read grant")
	require.Equal(t, uint64(7), svc.kb.TenantID)
	require.Equal(t, "Acme", svc.req.Query)
	require.Equal(t, 50, svc.req.MaxNodes)

	svc.err = apperrors.NewServiceUnavailableError("graph unavailable")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/knowledge-bases/kb/graph-search",
		strings.NewReader(`{"query":"Acme"}`)))
	require.Equal(t, http.StatusServiceUnavailable, w.Code)
	require.NotContains(t, w.Body.String(), `"entities"`, "errors never expose partial results")
}

func TestGraphSearchHandlerDeniesBeforeQuery(t *testing.T) {
	for _, tt := range []struct {
		name      string
		caller    uint64
		scope     *types.TenantAPIKeyScope
		kbService interfaces.KnowledgeBaseService
		status    int
	}{
		{name: "unauthenticated", caller: 0, kbService: graphSearchHandlerKB(1), status: 401},
		{name: "unshared KB", caller: 1, kbService: graphSearchHandlerKB(7), status: 403},
		{
			name: "key outside allow list", caller: 1, kbService: graphSearchHandlerKB(1), status: 403,
			scope: &types.TenantAPIKeyScope{KnowledgeBaseIDs: types.StringArray{"other"}},
		},
		{
			name: "missing KB", caller: 1, status: 404,
			kbService: &stubKBOnlyService{getByID: func(context.Context, string) (*types.KnowledgeBase, error) {
				return nil, repository.ErrKnowledgeBaseNotFound
			}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			svc := &graphSearchHandlerServiceStub{}
			r := graphSearchHandlerRouter(tt.kbService, svc, tt.caller, tt.scope)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/knowledge-bases/kb/graph-search",
				strings.NewReader(`{"query":"Acme"}`)))
			require.Equal(t, tt.status, w.Code, w.Body.String())
			require.Zero(t, svc.calls)
		})
	}
}
