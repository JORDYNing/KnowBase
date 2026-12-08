// Command package-skill writes the same Gamelib skill archive served by the API.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/JORDYNing/KnowBase/internal/assets"
)

func main() {
	if err := writeArchive(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func writeArchive() error {
	data, err := assets.GamelibSkillZIP()
	if err != nil {
		return err
	}
	if err := os.MkdirAll("dist", 0755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join("dist", "gamelib-skill.zip"), data, 0644)
}
