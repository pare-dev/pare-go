package skills

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestInstall(t *testing.T) {
	dir := t.TempDir()
	out, err := Install(dir)
	if err != nil {
		t.Fatalf("Install failed: %v", err)
	}
	wantPath := filepath.Join(dir, "pare-go", "SKILL.md")
	if out != wantPath {
		t.Fatalf("unexpected path: got %q want %q", out, wantPath)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read installed SKILL.md: %v", err)
	}
	if !bytes.Equal(got, SkillMD) || len(got) == 0 {
		t.Fatalf("installed content mismatch")
	}

	// Error when destDir is a regular file (MkdirAll fails)
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	if _, err := Install(blocker); err == nil {
		t.Fatalf("expected error when destDir is a file")
	}

	// Error when targetFile path is a directory (WriteFile fails)
	dir2 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir2, "pare-go", "SKILL.md"), 0o755); err != nil {
		t.Fatalf("mkdir blocker: %v", err)
	}
	if _, err := Install(dir2); err == nil {
		t.Fatalf("expected error when target SKILL.md is a directory")
	}
}
