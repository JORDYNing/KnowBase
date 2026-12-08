package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/JORDYNing/KnowBase/internal/handler"
)

// desktopAboutVersion serves the local About dialog independently of any
// release provider or network update mechanism.
func desktopAboutVersion() string {
	if version := strings.TrimSpace(handler.Version); version != "" && version != "unknown" {
		return version
	}
	for _, file := range []string{"VERSION", filepath.Join("..", "..", "VERSION"), filepath.Join("..", "..", "..", "VERSION")} {
		if body, err := os.ReadFile(file); err == nil {
			if version := strings.TrimSpace(string(body)); version != "" {
				return version
			}
		}
	}
	return "unknown"
}
