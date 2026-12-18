package check

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestScaleLargeSyntheticModule(t *testing.T) {
	root := t.TempDir()
	const numPkgs = 30
	const funcsPerPkg = 12

	var covFiles []string
	for p := 0; p < numPkgs; p++ {
		pkgName := fmt.Sprintf("pkg%02d", p)
		pkgDir := filepath.Join(root, pkgName)
		if err := os.MkdirAll(pkgDir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", pkgName, err)
		}

		var sb strings.Builder
		fmt.Fprintf(&sb, "package %s\n\n", pkgName)
		for f := 0; f < funcsPerPkg; f++ {
			// Distinct return constants so each function has a unique normalized AST
			fmt.Fprintf(&sb, "func Fn%02d(x int) int { return x + %d }\n", f, p*100+f)
		}
		rel := fmt.Sprintf("%s/%s.go", pkgName, pkgName)
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(rel)), []byte(sb.String()), 0o600); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
		covFiles = append(covFiles, fmt.Sprintf(`%q:{"executed_lines":[3],"missing_lines":[],"executed_branches":[],"missing_branches":[]}`, rel))
	}

	covJSON := fmt.Sprintf(
		`{"meta":{"producer":"pare-go-cover","version":"0.1.3","go_version":"go1.27.0","goos":"linux","goarch":"amd64"},"files":{%s}}`,
		strings.Join(covFiles, ","),
	)
	covPath := filepath.Join(root, "coverage.json")
	if err := os.WriteFile(covPath, []byte(covJSON), 0o600); err != nil {
		t.Fatalf("write coverage.json: %v", err)
	}

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()

	rep, err := Run(root, "0.1.0", DefaultConfig(), covPath)
	elapsed := time.Since(start)
	runtime.ReadMemStats(&after)

	if err != nil {
		t.Fatalf("Run failed on synthetic module: %v", err)
	}
	if rep.Summary.Errors != 0 {
		t.Fatalf("expected 0 errors on clean synthetic module, got %d", rep.Summary.Errors)
	}
	if elapsed > 10*time.Second {
		t.Fatalf("scale run took too long: %v", elapsed)
	}
	const maxAllocDelta = 256 * 1024 * 1024 // 256 MiB total alloc ceiling
	if after.TotalAlloc-before.TotalAlloc > maxAllocDelta {
		t.Fatalf("excessive allocation: %d bytes", after.TotalAlloc-before.TotalAlloc)
	}
}
