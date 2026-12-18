package skills

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
)

//go:embed pare-go/SKILL.md
var SkillMD []byte

// Install writes the embedded pare-go SKILL.md into <destDir>/pare-go/SKILL.md
// and returns the installed file path.
func Install(destDir string) (string, error) {
	targetDir := filepath.Join(destDir, "pare-go")
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return "", fmt.Errorf("create skill directory: %w", err)
	}
	targetFile := filepath.Join(targetDir, "SKILL.md")
	if err := os.WriteFile(targetFile, SkillMD, 0o644); err != nil {
		return "", fmt.Errorf("write skill file: %w", err)
	}
	return targetFile, nil
}
