package assets

import (
	"archive/zip"
	"bytes"
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"sync"
	"time"
)

// gamelibSkill is the sole source used by both the downloadable and CLI archives.
//
//go:embed skills/gamelib
var gamelibSkill embed.FS

var gamelibSkillArchive = sync.OnceValues(func() ([]byte, error) {
	return packageSkill(gamelibSkill, "skills/gamelib")
})

// GamelibSkillZIP returns the deterministic skill archive. Callers must not modify
// the returned bytes: the same cached archive is shared by every HTTP request.
func GamelibSkillZIP() ([]byte, error) {
	return gamelibSkillArchive()
}

func packageSkill(source fs.FS, root string) ([]byte, error) {
	var paths []string
	if err := fs.WalkDir(source, root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			paths = append(paths, path)
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("read Gamelib skill source: %w", err)
	}
	sort.Strings(paths)
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	for _, path := range paths {
		content, err := fs.ReadFile(source, path)
		if err != nil {
			return nil, fmt.Errorf("read skill file %s: %w", path, err)
		}
		header := &zip.FileHeader{
			Name:     "gamelib/" + path[len(root)+1:],
			Method:   zip.Deflate,
			Modified: time.Date(1980, time.January, 1, 0, 0, 0, 0, time.UTC),
		}
		mode := fs.FileMode(0o644)
		if strings.HasPrefix(header.Name, "gamelib/scripts/") {
			mode = 0o755
		}
		header.SetMode(mode)
		file, err := writer.CreateHeader(header)
		if err != nil {
			return nil, fmt.Errorf("create skill archive entry: %w", err)
		}
		if _, err := file.Write(content); err != nil {
			return nil, fmt.Errorf("write skill archive entry: %w", err)
		}
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("finish skill archive: %w", err)
	}
	return archive.Bytes(), nil
}
