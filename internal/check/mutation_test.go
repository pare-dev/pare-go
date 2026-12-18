package check

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type mutationTarget struct {
	relFile  string
	funcName string
	pkg      string
	testRun  string
}

var flipToken = map[token.Token]token.Token{
	token.EQL:  token.NEQ,
	token.NEQ:  token.EQL,
	token.LSS:  token.GEQ,
	token.LEQ:  token.GTR,
	token.GTR:  token.LEQ,
	token.GEQ:  token.LSS,
	token.LAND: token.LOR,
	token.LOR:  token.LAND,
}

func copyDirForMutation(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == "tests" {
				return filepath.SkipDir
			}
			return os.MkdirAll(target, 0o755)
		}
		if strings.HasSuffix(d.Name(), "mutation_test.go") {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o600)
	})
	if err != nil {
		t.Fatalf("copyDirForMutation: %v", err)
	}
}

func generateMutants(t *testing.T, srcPath, funcName string) []struct {
	label string
	src   []byte
} {
	t.Helper()
	origBytes, err := os.ReadFile(srcPath)
	if err != nil {
		t.Fatalf("read %s: %v", srcPath, err)
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, srcPath, origBytes, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse %s: %v", srcPath, err)
	}

	var targetFn *ast.FuncDecl
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.Name == funcName {
			targetFn = fn
			break
		}
	}
	if targetFn == nil {
		t.Fatalf("function %s not found in %s", funcName, srcPath)
	}

	var binNodes []*ast.BinaryExpr
	ast.Inspect(targetFn.Body, func(n ast.Node) bool {
		if be, ok := n.(*ast.BinaryExpr); ok {
			if _, ok := flipToken[be.Op]; ok {
				binNodes = append(binNodes, be)
			}
		}
		return true
	})

	limit := 2
	if len(binNodes) < limit {
		limit = len(binNodes)
	}
	var out []struct {
		label string
		src   []byte
	}
	for i := 0; i < limit; i++ {
		be := binNodes[i]
		origOp := be.Op
		be.Op = flipToken[origOp]
		var buf bytes.Buffer
		if err := format.Node(&buf, fset, file); err != nil {
			t.Fatalf("format mutant: %v", err)
		}
		be.Op = origOp
		out = append(out, struct {
			label string
			src   []byte
		}{
			label: fmt.Sprintf("%s#%d(%s->%s)", funcName, i, origOp, flipToken[origOp]),
			src:   buf.Bytes(),
		})
	}
	return out
}

func TestASTMutationKillScore(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping AST mutation harness in short mode")
	}
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("abs repo root: %v", err)
	}

	targets := []mutationTarget{
		{"internal/check/suppressions.go", "SuppressionSeverity", "./internal/check", "^TestSuppressionsAndBaseline$"},
		{"internal/check/suppressions.go", "Matches", "./internal/check", "^TestSuppressionsAndBaseline$"},
		{"internal/check/generated.go", "IsGeneratedFile", "./internal/check", "^TestGeneratedCodeRule$"},
		{"internal/check/rules.go", "applySuppressionAndBaseline", "./internal/check", "^TestCheckImportDAG$"},
		{"internal/coverage/tristate.go", "And", "./internal/coverage", "^TestTriStateAndPlatform$"},
		{"internal/coverage/floor.go", "EvaluateFloor", "./internal/coverage", "^TestEvaluateFloor$"},
	}

	workDir := t.TempDir()
	copyDirForMutation(t, repoRoot, workDir)

	total := 0
	var survived []string
	for _, tgt := range targets {
		fullPath := filepath.Join(workDir, filepath.FromSlash(tgt.relFile))
		origBytes, err := os.ReadFile(fullPath)
		if err != nil {
			t.Fatalf("read %s: %v", fullPath, err)
		}
		mutants := generateMutants(t, fullPath, tgt.funcName)
		for _, m := range mutants {
			total++
			if err := os.WriteFile(fullPath, m.src, 0o600); err != nil {
				t.Fatalf("write mutant: %v", err)
			}
			cmd := exec.Command("go", "test", "-count=1", "-run", tgt.testRun, tgt.pkg)
			cmd.Dir = workDir
			if err := cmd.Run(); err == nil {
				survived = append(survived, fmt.Sprintf("%s:%s", tgt.relFile, m.label))
			}
			if err := os.WriteFile(fullPath, origBytes, 0o600); err != nil {
				t.Fatalf("restore %s: %v", fullPath, err)
			}
		}
	}

	if total < 10 {
		t.Fatalf("expected >= 10 mutants, got %d", total)
	}
	if len(survived) > 0 {
		t.Fatalf("surviving mutants (%d/%d): %v", len(survived), total, survived)
	}
}
