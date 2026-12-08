package service

import (
	"context"
	"io"
	"strings"
	"testing"

	apperrors "github.com/JORDYNing/KnowBase/internal/errors"
	"github.com/JORDYNing/KnowBase/internal/types"
	"github.com/JORDYNing/KnowBase/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

type renameDownloadFileService struct {
	interfaces.FileService
	path string
}

func (s *renameDownloadFileService) GetFile(_ context.Context, path string) (io.ReadCloser, error) {
	s.path = path
	return io.NopCloser(strings.NewReader("original content")), nil
}

func newRenameFixture(t *testing.T) *documentWriteFixture {
	t.Helper()
	f := newDocumentWriteFixture(t)
	require.NoError(t, f.db.Model(&types.Knowledge{}).Where("id = ?", "doc").Updates(map[string]interface{}{
		"type": "file", "title": "original.pdf", "file_name": "original.pdf", "file_type": "pdf",
		"file_path": "local://original.pdf", "folder_path": "reports", "file_hash": "original-hash",
		"parse_status": types.ParseStatusCompleted, "description": "existing summary",
	}).Error)
	return f
}

func TestUpdateKnowledgeRenamePersistsAndDownloadsNewName(t *testing.T) {
	f := newRenameFixture(t)
	require.NoError(t, f.svc.UpdateKnowledge(f.ctx, &types.Knowledge{
		ID: "doc", FileName: "  新的报告.pdf  ", FileNameSpecified: true,
	}))
	row, err := f.repo.GetKnowledgeByID(f.ctx, 7, "doc")
	require.NoError(t, err)
	require.Equal(t, "新的报告.pdf", row.FileName)
	require.Equal(t, row.FileName, row.Title)
	require.Equal(t, "local://original.pdf", row.FilePath)
	require.Equal(t, "pdf", row.FileType)
	require.Equal(t, "original-hash", row.FileHash)
	require.Equal(t, "reports", row.FolderPath)
	require.Equal(t, "existing summary", row.Description)
	require.Equal(t, types.ParseStatusCompleted, row.ParseStatus)
	var chunk types.Chunk
	require.NoError(t, f.db.First(&chunk, "id = ?", "chunk").Error)
	require.Equal(t, "original", chunk.Content)
	require.Equal(t, "ready", chunk.IndexStatus)
	fileService := &renameDownloadFileService{}
	f.svc.fileSvc = fileService
	stream, name, err := f.svc.GetKnowledgeFile(f.ctx, "doc")
	require.NoError(t, err)
	defer stream.Close()
	require.Equal(t, "新的报告.pdf", name)
	require.Equal(t, "local://original.pdf", fileService.path)
	content, err := io.ReadAll(stream)
	require.NoError(t, err)
	require.Equal(t, "original content", string(content))
}

func TestUpdateKnowledgeRenameRejectsInvalidNames(t *testing.T) {
	f := newRenameFixture(t)
	for _, name := range []string{"", "  ", ".", "..", "a/b.pdf", `a\b.pdf`, "a\x00.pdf", "a\nb.pdf", "\tname.pdf", "renamed.txt", "renamed", strings.Repeat("文", 256)} {
		t.Run(name, func(t *testing.T) {
			err := f.svc.UpdateKnowledge(f.ctx, &types.Knowledge{ID: "doc", FileName: name, FileNameSpecified: true})
			var app *apperrors.AppError
			require.ErrorAs(t, err, &app)
			require.Equal(t, 400, app.HTTPCode)
			row, err := f.repo.GetKnowledgeByID(f.ctx, 7, "doc")
			require.NoError(t, err)
			require.Equal(t, "original.pdf", row.FileName)
		})
	}
	require.NoError(t, f.svc.UpdateKnowledge(f.ctx, &types.Knowledge{ID: "doc", FileName: strings.Repeat("文", 251) + ".pdf", FileNameSpecified: true}))
}

func TestUpdateKnowledgeRenameDoesNotAffectOtherPartialUpdates(t *testing.T) {
	f := newRenameFixture(t)
	require.NoError(t, f.svc.UpdateKnowledge(f.ctx, &types.Knowledge{ID: "doc", DescriptionSpecified: true, Description: "edited"}))
	row, err := f.repo.GetKnowledgeByID(f.ctx, 7, "doc")
	require.NoError(t, err)
	require.Equal(t, "original.pdf", row.FileName)
	require.NoError(t, f.svc.UpdateKnowledge(f.ctx, &types.Knowledge{
		ID: "doc", FileNameSpecified: true, FileName: "renamed.pdf", DescriptionSpecified: true,
		CustomMetadata: types.JSON(`{"category":"report"}`),
	}))
	row, err = f.repo.GetKnowledgeByID(f.ctx, 7, "doc")
	require.NoError(t, err)
	require.Equal(t, "renamed.pdf", row.FileName)
	require.Empty(t, row.Description)
	require.Equal(t, types.SummaryStatusNone, row.SummaryStatus)
	require.JSONEq(t, `{"category":"report"}`, string(row.CustomMetadata))
}

func TestUpdateKnowledgeRenameRejectsNonFileAndWrongKnowledgeBase(t *testing.T) {
	f := newDocumentWriteFixture(t)
	err := f.svc.UpdateKnowledge(f.ctx, &types.Knowledge{ID: "doc", FileNameSpecified: true, FileName: "new.pdf"})
	var app *apperrors.AppError
	require.ErrorAs(t, err, &app)
	require.Equal(t, 400, app.HTTPCode)
	requireForbiddenWrite(t, f.svc.UpdateKnowledge(f.ctx, &types.Knowledge{ID: "other-doc", FileNameSpecified: true, FileName: "new.pdf"}))
}

func TestUpdateKnowledgeRenameSurvivesStaleProcessingSave(t *testing.T) {
	f := newRenameFixture(t)
	stale, err := f.repo.GetKnowledgeByID(f.ctx, 7, "doc")
	require.NoError(t, err)
	require.NoError(t, f.svc.UpdateKnowledge(f.ctx, &types.Knowledge{ID: "doc", FileNameSpecified: true, FileName: "renamed.pdf"}))
	stale.ParseStatus = types.ParseStatusFinalizing
	require.NoError(t, f.repo.UpdateKnowledge(f.ctx, stale))
	row, err := f.repo.GetKnowledgeByID(f.ctx, 7, "doc")
	require.NoError(t, err)
	require.Equal(t, "renamed.pdf", row.FileName)
	require.Equal(t, "renamed.pdf", row.Title)
	require.Equal(t, types.ParseStatusFinalizing, row.ParseStatus)
	stale.ParseStatus = types.ParseStatusCompleted
	require.NoError(t, f.repo.UpdateKnowledgeBatch(f.ctx, []*types.Knowledge{stale}))
	row, err = f.repo.GetKnowledgeByID(f.ctx, 7, "doc")
	require.NoError(t, err)
	require.Equal(t, "renamed.pdf", row.FileName)
	require.Equal(t, "renamed.pdf", row.Title)
	require.Equal(t, types.ParseStatusCompleted, row.ParseStatus)
	require.NoError(t, f.svc.UpdateKnowledge(f.ctx, &types.Knowledge{ID: "doc", Title: "edited title"}))
	row, err = f.repo.GetKnowledgeByID(f.ctx, 7, "doc")
	require.NoError(t, err)
	require.Equal(t, "edited title", row.Title)
	require.Equal(t, "renamed.pdf", row.FileName)
}

func TestUpdateKnowledgeRenameKeepsExtensionlessFilesExtensionless(t *testing.T) {
	f := newRenameFixture(t)
	require.NoError(t, f.repo.UpdateKnowledgeColumns(f.ctx, "doc", map[string]interface{}{"file_name": "README"}))
	require.Error(t, f.svc.UpdateKnowledge(f.ctx, &types.Knowledge{ID: "doc", FileNameSpecified: true, FileName: "README.unknown"}))
	require.NoError(t, f.svc.UpdateKnowledge(f.ctx, &types.Knowledge{ID: "doc", FileNameSpecified: true, FileName: "说明"}))
}

func TestUpdateKnowledgeFileNameProtectionPreservesOtherKnowledgeTypes(t *testing.T) {
	for _, kind := range []string{"manual", "url", "file_url"} {
		t.Run(kind, func(t *testing.T) {
			f := newRenameFixture(t)
			require.NoError(t, f.repo.UpdateKnowledgeColumns(f.ctx, "doc", map[string]interface{}{"type": kind}))
			row, err := f.repo.GetKnowledgeByID(f.ctx, 7, "doc")
			require.NoError(t, err)
			row.Title, row.FileName = "discovered title", "discovered.pdf"
			require.NoError(t, f.repo.UpdateKnowledge(f.ctx, row))
			row, err = f.repo.GetKnowledgeByID(f.ctx, 7, "doc")
			require.NoError(t, err)
			require.Equal(t, "discovered title", row.Title)
			require.Equal(t, "discovered.pdf", row.FileName)
		})
	}
}
