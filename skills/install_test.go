package skills

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestInstall(t *testing.T) {
	dir := t.TempDir()

	// Dry-run does not create file
	dryPath, err := Install(dir, true)
	if err != nil {
		t.Fatalf("Install dry-run failed: %v", err)
	}
	wantPath := filepath.Join(dir, "pare-go", "SKILL.md")
	if dryPath != wantPath {
		t.Fatalf("unexpected dry-run path: got %q want %q", dryPath, wantPath)
	}
	if _, err := os.Stat(wantPath); err == nil {
		t.Fatalf("dry-run must not write file")
	}

	// Real atomic write
	out, err := Install(dir, false)
	if err != nil || out != wantPath {
		t.Fatalf("Install failed: (%q, %v)", out, err)
	}
	got, err := os.ReadFile(out)
	if err != nil || !bytes.Equal(got, SkillMD) || len(got) == 0 {
		t.Fatalf("installed content mismatch: err=%v", err)
	}

	// Second install skips unchanged file cleanly
	if out2, err := Install(dir, false); err != nil || out2 != wantPath {
		t.Fatalf("second Install (skip_if_unchanged) failed: (%q, %v)", out2, err)
	}

	// Overwrite existing modified SKILL.md cleanly (Windows-safe replacement)
	if err := os.WriteFile(wantPath, []byte("outdated skill content"), 0o644); err != nil {
		t.Fatalf("write outdated SKILL.md: %v", err)
	}
	if out3, err := Install(dir, false); err != nil || out3 != wantPath {
		t.Fatalf("overwrite Install failed: (%q, %v)", out3, err)
	}
	if got, err := os.ReadFile(wantPath); err != nil || !bytes.Equal(got, SkillMD) {
		t.Fatalf("overwritten content mismatch: err=%v", err)
	}

	// Direct SKILL.md path
	directPath := filepath.Join(t.TempDir(), "SKILL.md")
	if out3, err := Install(directPath, false); err != nil || out3 != directPath {
		t.Fatalf("direct SKILL.md Install failed: (%q, %v)", out3, err)
	}

	// Default destination via userHomeDir
	origHome := userHomeDir
	defer func() { userHomeDir = origHome }()
	homeDir := t.TempDir()
	userHomeDir = func() (string, error) { return homeDir, nil }
	defPath, err := Install("", true)
	wantDef := filepath.Join(homeDir, ".gemini", "config", "skills", "pare-go", "SKILL.md")
	if err != nil || defPath != wantDef {
		t.Fatalf("default Install path = (%q, %v), want %q", defPath, err, wantDef)
	}
	userHomeDir = func() (string, error) { return "", errors.New("no home") }
	if _, err := Install("", true); err == nil {
		t.Fatalf("expected error when userHomeDir fails")
	}

	// Error when destDir is a regular file (MkdirAll fails)
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	if _, err := Install(blocker, false); err == nil {
		t.Fatalf("expected error when destDir is a file")
	}

	// Error when tmp file path is a directory (WriteFile fails)
	dir2 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir2, "pare-go", "SKILL.md.tmp"), 0o755); err != nil {
		t.Fatalf("mkdir tmp blocker: %v", err)
	}
	if _, err := Install(dir2, false); err == nil {
		t.Fatalf("expected error when temp file path is a directory")
	}

	// Error when targetFile path is a directory (Rename fails)
	dir3 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir3, "pare-go", "SKILL.md"), 0o755); err != nil {
		t.Fatalf("mkdir target blocker: %v", err)
	}
	if _, err := Install(dir3, false); err == nil {
		t.Fatalf("expected error when target SKILL.md is a directory")
	}
}
