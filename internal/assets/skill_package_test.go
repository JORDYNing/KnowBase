package assets

import (
	"archive/zip"
	"bytes"
	"io"
	"io/fs"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestGamelibSkillArchiveMatchesSource(t *testing.T) {
	archive, err := GamelibSkillZIP()
	require.NoError(t, err)
	reader, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	require.NoError(t, err)
	expected := map[string]bool{
		"gamelib/SKILL.md":           true,
		"gamelib/references/api.md":  true,
		"gamelib/scripts/gamelib.py": true,
	}
	require.Len(t, reader.File, len(expected), "archive must contain only the maintained skill source")
	previous := ""
	for _, file := range reader.File {
		require.True(t, expected[file.Name], "unexpected archive entry: %s", file.Name)
		require.Greater(t, file.Name, previous, "ZIP entries must be sorted")
		previous = file.Name
		require.True(t, file.Modified.Equal(time.Date(1980, time.January, 1, 0, 0, 0, 0, time.UTC)), "ZIP timestamps must be fixed")
		expectedMode := fs.FileMode(0o644)
		if strings.HasPrefix(file.Name, "gamelib/scripts/") {
			expectedMode = 0o755
		}
		require.Equal(t, expectedMode, file.Mode())
		content, err := file.Open()
		require.NoError(t, err)
		data, err := io.ReadAll(content)
		require.NoError(t, err)
		require.NoError(t, content.Close())
		source, err := gamelibSkill.ReadFile("skills/" + file.Name)
		require.NoError(t, err)
		require.Equal(t, source, data)
		require.False(t, strings.Contains(file.Name, ".env"))
	}
	independent, err := packageSkill(gamelibSkill, "skills/gamelib")
	require.NoError(t, err)
	require.Equal(t, archive, independent, "fresh packaging must be byte-identical to cached HTTP packaging")
}

func TestPackageSkillRejectsMissingSource(t *testing.T) {
	_, err := packageSkill(gamelibSkill, "missing")
	require.ErrorContains(t, err, "read Gamelib skill source")
}
