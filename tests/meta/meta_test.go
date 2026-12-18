package meta_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	return root
}

func TestZeroNonStdlibImports(t *testing.T) {
	root := repoRoot(t)
	fset := token.NewFileSet()
	for _, dir := range []string{"cmd", "internal", "skills"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".go") {
				return err
			}
			f, err := parser.ParseFile(fset, p, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, imp := range f.Imports {
				impPath, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					return err
				}
				if strings.HasPrefix(impPath, "github.com/pare-dev/pare-go/") {
					continue
				}
				firstSeg := strings.Split(impPath, "/")[0]
				if strings.Contains(firstSeg, ".") {
					t.Errorf("non-stdlib import %q in %s", impPath, p)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
	}
}

func TestZeroCoverageBypasses(t *testing.T) {
	root := repoRoot(t)
	for _, dir := range []string{"cmd", "internal", "skills"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
				return err
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if strings.Contains(string(data), "pragma: no cover") {
				t.Errorf("forbidden coverage bypass in %s", p)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
	}
}

func TestSkillMDFrontmatterAndMetadataParity(t *testing.T) {
	root := repoRoot(t)
	skillBytes, err := os.ReadFile(filepath.Join(root, "skills", "pare-go", "SKILL.md"))
	if err != nil {
		t.Fatalf("read SKILL.md: %v", err)
	}
	skill := string(skillBytes)
	if !strings.HasPrefix(skill, "---\n") || !strings.Contains(skill, "name: pare-go") || !strings.Contains(skill, "description:") {
		t.Fatalf("SKILL.md missing valid YAML frontmatter")
	}
	if !strings.Contains(skill, "pare-go check") {
		t.Fatalf("SKILL.md missing pare-go check documentation")
	}

	specSync, err := os.ReadFile(filepath.Join(root, ".spec-sync.toml"))
	if err != nil {
		t.Fatalf("read .spec-sync.toml: %v", err)
	}
	if !strings.Contains(string(specSync), `tool_name = "pare-go"`) {
		t.Fatalf(".spec-sync.toml missing tool_name = \"pare-go\"")
	}
	for _, capName := range []string{`"dag"`, `"dedup"`, `"hygiene"`, `"coverage"`} {
		if !strings.Contains(string(specSync), capName) {
			t.Fatalf(".spec-sync.toml missing capability %s", capName)
		}
	}

	readme, err := os.ReadFile(filepath.Join(root, "README.md"))
	if err != nil {
		t.Fatalf("read README.md: %v", err)
	}
	if !strings.Contains(string(readme), "pare-go check") {
		t.Fatalf("README.md missing pare-go check")
	}
}
