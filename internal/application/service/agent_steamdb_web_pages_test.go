package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/JORDYNing/KnowBase/internal/agent/tools"
	fileService "github.com/JORDYNing/KnowBase/internal/application/service/file"
	"github.com/JORDYNing/KnowBase/internal/types"
	"github.com/JORDYNing/KnowBase/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

type steamDBPageSearchService struct {
	interfaces.WebClient
	tenantID uint64
}

func (s *steamDBPageSearchService) Resolve(context.Context, string) (interfaces.WebClient, error) {
	return s, nil
}
func (s *steamDBPageSearchService) Capabilities() types.WebSearchCapabilities {
	return types.WebSearchCapabilities{}
}
func (s *steamDBPageSearchService) Search(ctx context.Context, _ types.WebSearchRequest) ([]*types.WebSearchResult, error) {
	s.tenantID, _ = types.TenantIDFromContext(ctx)
	return []*types.WebSearchResult{{URL: "https://steamdb.info/app/570/", Title: "Dota 2", Snippet: "Current players 123", Content: "Complete evidence " + strings.Repeat("data ", 2000) + " end metric 456"}}, nil
}

type steamDBPageStorageResolver struct {
	interfaces.StorageBackendResolver
	fileService interfaces.FileService
	tenantID    uint64
}

func (s *steamDBPageStorageResolver) ResolveFileService(_ context.Context, tenant *types.Tenant, _, _, _ string) (interfaces.FileService, string, error) {
	s.tenantID = tenant.ID
	return s.fileService, "", nil
}

func TestSteamDBSavedEvidenceUsesSessionOwnerStorageAndReader(t *testing.T) {
	for _, existingReader := range []bool{false, true} {
		t.Run(map[bool]string{false: "new reader", true: "existing reader"}[existingReader], func(t *testing.T) {
			catalog, db := newResourceCatalogForTest(t)
			require.NoError(t, db.Exec(`CREATE TABLE sessions (id TEXT PRIMARY KEY, tenant_id INTEGER, user_id TEXT, deleted_at DATETIME)`).Error)
			require.NoError(t, db.Exec(`CREATE TABLE messages (id TEXT PRIMARY KEY, session_id TEXT, role TEXT, deleted_at DATETIME)`).Error)
			require.NoError(t, db.Exec(`INSERT INTO sessions VALUES ('session',7,'alice',NULL),('other',7,'alice',NULL)`).Error)
			require.NoError(t, db.Exec(`INSERT INTO messages VALUES ('message','session','assistant',NULL),('later','session','assistant',NULL),('other-message','other','assistant',NULL)`).Error)
			memory := &webPageMemoryFiles{objects: map[string]string{}}
			resolver := &steamDBPageStorageResolver{fileService: fileService.NewResourceCatalogFileService(memory, catalog)}
			search := &steamDBPageSearchService{}
			ctx := context.WithValue(t.Context(), types.TenantIDContextKey, uint64(99))
			ctx = context.WithValue(ctx, types.UserIDContextKey, "alice")
			ctx = types.WithSandboxTenantID(ctx, 7)
			svc := &agentService{db: db, storageResolver: resolver, webSearchService: search}
			cfg := &types.AgentConfig{AllowedTools: []string{tools.ToolSteamDBSearch}, WebSearchEnabled: true, WebSearchProviderID: "provider"}
			registry := tools.NewToolRegistry()
			require.NoError(t, svc.registerTools(ctx, registry, cfg, nil, nil, "session", nil))
			reader := tools.NewReadFileTool(nil)
			if existingReader {
				registry.RegisterTool(reader)
			}
			svc.registerWebPageFiles(ctx, registry, cfg, "session", "message")
			tool, err := registry.GetTool(tools.ToolSteamDBSearch)
			require.NoError(t, err)
			result, err := tool.Execute(ctx, []byte(`{"query":"Dota 2"}`))
			require.NoError(t, err)
			require.True(t, result.Success, result.Error)
			require.Equal(t, uint64(99), search.tenantID)
			require.Equal(t, uint64(7), resolver.tenantID)
			rows := result.Data["results"].([]map[string]interface{})
			path, ok := rows[0]["full_output_path"].(string)
			require.True(t, ok)
			require.True(t, strings.HasPrefix(path, "web://"))
			require.NotContains(t, rows[0], "storage_error")
			readArgs, err := json.Marshal(map[string]any{"path": path, "limit": 100})
			require.NoError(t, err)
			// A later run gets a fresh reader and source while retaining the owner's binding.
			laterRegistry := tools.NewToolRegistry()
			laterRegistry.RegisterTool(tools.NewWebFetchTool(nil))
			svc.registerWebPageFiles(ctx, laterRegistry, cfg, "session", "later")
			laterReader, err := laterRegistry.GetTool(tools.ToolReadFile)
			require.NoError(t, err)
			read, err := laterReader.Execute(ctx, readArgs)
			require.NoError(t, err)
			require.True(t, read.Success, read.Error)
			require.Contains(t, read.Output, "end metric 456")
			if existingReader {
				actual, err := registry.GetTool(tools.ToolReadFile)
				require.NoError(t, err)
				require.Same(t, reader, actual)
			}
			reads := memory.reads
			otherRegistry := tools.NewToolRegistry()
			otherRegistry.RegisterTool(tools.NewWebFetchTool(nil))
			svc.registerWebPageFiles(ctx, otherRegistry, cfg, "other", "other-message")
			otherReader, err := otherRegistry.GetTool(tools.ToolReadFile)
			require.NoError(t, err)
			read, err = otherReader.Execute(ctx, readArgs)
			require.NoError(t, err)
			require.False(t, read.Success)
			require.Equal(t, reads, memory.reads, "reject other sessions before touching storage")
		})
	}
}

func TestSteamDBDoesNotSaveEvidenceWhenReadFileConflicts(t *testing.T) {
	_, db := newResourceCatalogForTest(t)
	ctx := context.WithValue(t.Context(), types.TenantIDContextKey, uint64(7))
	search := tools.NewSteamDBSearchTool(&steamDBPageSearchService{}, 5)
	registry := tools.NewToolRegistry()
	registry.RegisterTool(tools.NewWebFetchTool(nil))
	registry.RegisterTool(search)
	conflict := &steamDBReadFileConflict{BaseTool: tools.NewBaseTool(tools.ToolReadFile, "foreign reader", nil)}
	registry.RegisterTool(conflict)
	svc := &agentService{db: db}
	svc.registerWebPageFiles(ctx, registry, &types.AgentConfig{WebSearchEnabled: true}, "session", "message")
	result, err := search.Execute(ctx, []byte(`{"query":"Dota 2"}`))
	require.NoError(t, err)
	require.True(t, result.Success)
	row := result.Data["results"].([]map[string]interface{})[0]
	require.NotContains(t, row, "full_output_path")
	require.Contains(t, row, "storage_error")
	reader, err := registry.GetTool(tools.ToolReadFile)
	require.NoError(t, err)
	require.Same(t, conflict, reader)
}
