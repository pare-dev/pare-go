package skills

import (
	"bytes"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
)

//go:embed pare-go/SKILL.md
var SkillMD []byte

var userHomeDir = os.UserHomeDir

// ResolveDest returns the target SKILL.md path for dest.
// When dest is empty, defaults to ~/.gemini/config/skills/pare-go/SKILL.md.
// When dest ends with SKILL.md, uses dest directly; otherwise appends pare-go/SKILL.md.
func ResolveDest(dest string) (string, error) {
	if dest == "" {
		home, err := userHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home directory: %w", err)
		}
		return filepath.Join(home, ".gemini", "config", "skills", "pare-go", "SKILL.md"), nil
	}
	if filepath.Base(dest) == "SKILL.md" {
		return dest, nil
	}
	return filepath.Join(dest, "pare-go", "SKILL.md"), nil
}

// Install writes the embedded pare-go SKILL.md atomically to the resolved
// destination (skipping the write when the existing file is identical).
// When dryRun is true, no filesystem changes are made.
func Install(dest string, dryRun bool) (string, error) {
	targetFile, err := ResolveDest(dest)
	if err != nil {
		return "", err
	}
	if dryRun {
		return targetFile, nil
	}
	if existing, err := os.ReadFile(targetFile); err == nil && bytes.Equal(existing, SkillMD) {
		return targetFile, nil
	}
	targetDir := filepath.Dir(targetFile)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return "", fmt.Errorf("create skill directory: %w", err)
	}
	tmpFile := targetFile + ".tmp"
	if err := os.WriteFile(tmpFile, SkillMD, 0o644); err != nil {
		return "", fmt.Errorf("write temp skill file: %w", err)
	}
	if err := os.Rename(tmpFile, targetFile); err != nil {
		_ = os.Remove(tmpFile)
		return "", fmt.Errorf("rename skill file: %w", err)
	}
	return targetFile, nil
}
