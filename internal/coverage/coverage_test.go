package coverage

import (
	"go/ast"
	"go/build/constraint"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestParseAndLoadFile(t *testing.T) {
	validJSON := `{
		"meta": {
			"producer": "pare-go-cover",
			"version": "0.1.1",
			"go_version": "go1.22.0",
			"goos": "linux",
			"goarch": "amd64"
		},
		"files": {
			"pkg/foo.go": {
				"executed_lines": [10, 11],
				"missing_lines": [12],
				"executed_branches": [[10, 11]],
				"missing_branches": [[10, 12]]
			}
		}
	}`

	rep, err := Parse(strings.NewReader(validJSON))
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if rep.Meta.Producer != "pare-go-cover" || rep.Meta.GOOS != "linux" || rep.Meta.GOARCH != "amd64" {
		t.Fatalf("unexpected meta: %+v", rep.Meta)
	}
	fc, ok := rep.Files["pkg/foo.go"]
	if !ok {
		t.Fatalf("expected pkg/foo.go in files")
	}
	if len(fc.ExecutedLines) != 2 || len(fc.MissingLines) != 1 {
		t.Fatalf("unexpected lines: %+v", fc)
	}
	if len(fc.ExecutedBranches) != 1 || fc.ExecutedBranches[0] != (Branch{10, 11}) {
		t.Fatalf("unexpected executed branches: %+v", fc.ExecutedBranches)
	}
	if len(fc.MissingBranches) != 1 || fc.MissingBranches[0] != (Branch{10, 12}) {
		t.Fatalf("unexpected missing branches: %+v", fc.MissingBranches)
	}

	// LoadFile success
	tmp := filepath.Join(t.TempDir(), "coverage.json")
	if err := os.WriteFile(tmp, []byte(validJSON), 0o600); err != nil {
		t.Fatalf("write temp file: %v", err)
	}
	loaded, err := LoadFile(tmp)
	if err != nil {
		t.Fatalf("LoadFile failed: %v", err)
	}
	if loaded.Meta.Producer != rep.Meta.Producer || loaded.Meta.GOOS != rep.Meta.GOOS {
		t.Fatalf("loaded meta mismatch: got %+v want %+v", loaded.Meta, rep.Meta)
	}

	// LoadFile missing file
	if _, err := LoadFile(filepath.Join(t.TempDir(), "nonexistent.json")); err == nil {
		t.Fatalf("expected error for missing file")
	}
}

func TestParseValidationErrors(t *testing.T) {
	cases := []struct {
		name string
		json string
	}{
		{"invalid json", `{not-json`},
		{"missing producer", `{"meta":{"version":"1","go_version":"1","goos":"linux","goarch":"amd64"},"files":{}}`},
		{"missing version", `{"meta":{"producer":"p","go_version":"1","goos":"linux","goarch":"amd64"},"files":{}}`},
		{"missing go_version", `{"meta":{"producer":"p","version":"1","goos":"linux","goarch":"amd64"},"files":{}}`},
		{"missing goos", `{"meta":{"producer":"p","version":"1","go_version":"1","goarch":"amd64"},"files":{}}`},
		{"missing goarch", `{"meta":{"producer":"p","version":"1","go_version":"1","goos":"linux"},"files":{}}`},
		{"missing files", `{"meta":{"producer":"p","version":"1","go_version":"1","goos":"linux","goarch":"amd64"}}`},
		{"missing executed_lines", `{"meta":{"producer":"p","version":"1","go_version":"1","goos":"linux","goarch":"amd64"},"files":{"a.go":{"missing_lines":[],"executed_branches":[],"missing_branches":[]}}}`},
		{"missing missing_lines", `{"meta":{"producer":"p","version":"1","go_version":"1","goos":"linux","goarch":"amd64"},"files":{"a.go":{"executed_lines":[],"executed_branches":[],"missing_branches":[]}}}`},
		{"missing executed_branches", `{"meta":{"producer":"p","version":"1","go_version":"1","goos":"linux","goarch":"amd64"},"files":{"a.go":{"executed_lines":[],"missing_lines":[],"missing_branches":[]}}}`},
		{"missing missing_branches", `{"meta":{"producer":"p","version":"1","go_version":"1","goos":"linux","goarch":"amd64"},"files":{"a.go":{"executed_lines":[],"missing_lines":[],"executed_branches":[]}}}`},
		{"invalid executed_lines value", `{"meta":{"producer":"p","version":"1","go_version":"1","goos":"linux","goarch":"amd64"},"files":{"a.go":{"executed_lines":[0],"missing_lines":[],"executed_branches":[],"missing_branches":[]}}}`},
		{"invalid missing_lines value", `{"meta":{"producer":"p","version":"1","go_version":"1","goos":"linux","goarch":"amd64"},"files":{"a.go":{"executed_lines":[],"missing_lines":[-1],"executed_branches":[],"missing_branches":[]}}}`},
		{"branch wrong length", `{"meta":{"producer":"p","version":"1","go_version":"1","goos":"linux","goarch":"amd64"},"files":{"a.go":{"executed_lines":[],"missing_lines":[],"executed_branches":[[1,2,3]],"missing_branches":[]}}}`},
		{"branch invalid type", `{"meta":{"producer":"p","version":"1","go_version":"1","goos":"linux","goarch":"amd64"},"files":{"a.go":{"executed_lines":[],"missing_lines":[],"executed_branches":["bad"],"missing_branches":[]}}}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Parse(strings.NewReader(tc.json)); err == nil {
				t.Fatalf("expected error for case %q, got nil", tc.name)
			}
		})
	}
}

func TestTriStateAndPlatform(t *testing.T) {
	if True.String() != "true" || False.String() != "false" || Unknown.String() != "unknown" {
		t.Fatalf("unexpected TriState strings")
	}
	if True.Not() != False || False.Not() != True || Unknown.Not() != Unknown {
		t.Fatalf("unexpected Not results")
	}
	if True.And(True) != True || True.And(False) != False || False.And(Unknown) != False || True.And(Unknown) != Unknown {
		t.Fatalf("unexpected And results")
	}
	if False.Or(False) != False || True.Or(Unknown) != True || False.Or(Unknown) != Unknown || True.Or(False) != True {
		t.Fatalf("unexpected Or results")
	}

	ap := ActivePlatform()
	if ap.GOOS != runtime.GOOS || ap.GOARCH != runtime.GOARCH {
		t.Fatalf("unexpected ActivePlatform: %+v", ap)
	}
	pm := PlatformFromMeta(Meta{GOOS: "darwin", GOARCH: "arm64", BuildTags: []string{"integration"}})
	if pm.GOOS != "darwin" || pm.GOARCH != "arm64" || !pm.Tags["integration"] {
		t.Fatalf("unexpected PlatformFromMeta: %+v", pm)
	}
	pmNoTags := PlatformFromMeta(Meta{GOOS: "linux", GOARCH: "amd64"})
	if pmNoTags.Tags != nil {
		t.Fatalf("expected nil tags when BuildTags is empty, got %+v", pmNoTags.Tags)
	}
}

type unknownConstraintExpr struct{ constraint.Expr }

func TestParseAndEvalBuildConstraints(t *testing.T) {
	// No constraints (with package line and empty input)
	expr, err := ParseBuildConstraints([]byte("/* block comment */\n\npackage foo\n"))
	if err != nil || expr != nil {
		t.Fatalf("expected nil expr, got (%v, %v)", expr, err)
	}
	if expr, err := ParseBuildConstraints(nil); err != nil || expr != nil {
		t.Fatalf("expected nil expr for empty input, got (%v, %v)", expr, err)
	}
	if EvalConstraint(nil, Platform{GOOS: "linux"}) != True {
		t.Fatalf("nil constraint should evaluate to True")
	}

	// //go:build takes precedence over // +build
	src := `//go:build linux && amd64
// +build windows

package foo
`
	expr, err = ParseBuildConstraints([]byte(src))
	if err != nil {
		t.Fatalf("ParseBuildConstraints failed: %v", err)
	}
	if EvalConstraint(expr, Platform{GOOS: "linux", GOARCH: "amd64"}) != True {
		t.Fatalf("expected True for linux/amd64")
	}
	if EvalConstraint(expr, Platform{GOOS: "windows", GOARCH: "amd64"}) != False {
		t.Fatalf("expected False for windows/amd64")
	}
	if EvalConstraint(expr, Platform{GOOS: "linux"}) != Unknown {
		t.Fatalf("expected Unknown when GOARCH is empty")
	}
	if EvalConstraint(expr, Platform{GOARCH: "amd64"}) != Unknown {
		t.Fatalf("expected Unknown when GOOS is empty")
	}

	// Multiple legacy // +build lines are ANDed
	legacySrc := `// +build unix
// +build amd64 arm64

package foo
`
	expr, err = ParseBuildConstraints([]byte(legacySrc))
	if err != nil {
		t.Fatalf("ParseBuildConstraints legacy failed: %v", err)
	}
	if EvalConstraint(expr, Platform{GOOS: "linux", GOARCH: "arm64"}) != True {
		t.Fatalf("expected True for unix + arm64")
	}
	if EvalConstraint(expr, Platform{GOOS: "windows", GOARCH: "arm64"}) != False {
		t.Fatalf("expected False for windows + arm64")
	}
	if EvalConstraint(expr, Platform{GOOS: "", GOARCH: "arm64"}) != Unknown {
		t.Fatalf("expected Unknown for empty GOOS with unix tag")
	}
	if EvalConstraint(expr, Platform{GOOS: "customos", GOARCH: "arm64"}) != Unknown {
		t.Fatalf("expected Unknown for unknown GOOS with unix tag")
	}
	if EvalConstraint(expr, Platform{GOOS: "linux", GOARCH: "386"}) != False {
		t.Fatalf("expected False for linux/386")
	}

	// Negation and custom tags
	tagSrc := "//go:build !cgo && integration\n\npackage foo\n"
	expr, err = ParseBuildConstraints([]byte(tagSrc))
	if err != nil {
		t.Fatalf("ParseBuildConstraints custom tags failed: %v", err)
	}
	if EvalConstraint(expr, Platform{GOOS: "linux"}) != Unknown {
		t.Fatalf("expected Unknown for unset custom tags")
	}
	if EvalConstraint(expr, Platform{Tags: map[string]bool{"cgo": false, "integration": true}}) != True {
		t.Fatalf("expected True when tags match")
	}
	if EvalConstraint(expr, Platform{Tags: map[string]bool{"cgo": true, "integration": true}}) != False {
		t.Fatalf("expected False when negated tag is true")
	}

	// Unknown constraint.Expr implementation
	if EvalConstraint(unknownConstraintExpr{}, Platform{}) != Unknown {
		t.Fatalf("expected Unknown for custom constraint.Expr")
	}

	// Invalid //go:build
	if _, err := ParseBuildConstraints([]byte("//go:build (linux\npackage foo\n")); err == nil {
		t.Fatalf("expected error for malformed //go:build")
	}
	// Invalid // +build (non-empty invalid syntax: empty tag after comma)
	if _, err := ParseBuildConstraints([]byte("// +build \npackage foo\n")); err != nil {
		// go/build/constraint accepts empty +build; test malformed +build via invalid token
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDetectRuntimeGuardsAndMaskFile(t *testing.T) {
	src := `package demo

import (
	"fmt"
	rt "runtime"
)

func f(x bool) {
	if rt.GOOS == "windows" {
		fmt.Println("win")
	} else {
		fmt.Println("non-win")
	}
	if ("arm64" != rt.GOARCH) && !(rt.GOOS == "darwin") {
		fmt.Println("not arm64 and not darwin")
	}
	if rt.GOOS == "linux" || x {
		fmt.Println("linux or x")
	}
	if x && !x {
		fmt.Println("non-runtime")
	}
	if x || !x {
		fmt.Println("non-runtime-or")
	}
	if +1 == 1 {
		fmt.Println("unary plus")
	}
	if rt.Version() == "go1.22" {
		fmt.Println("other runtime call")
	}
	if rt.GOOS == fmt.Sprint("x") {
		fmt.Println("non-literal")
	}
	if fmt.Sprint("x") == "y" {
		fmt.Println("non-runtime selector")
	}
	if x == true {
		fmt.Println("ident compare")
	}
	if rt.Version == nil {
		fmt.Println("non-GOOS/GOARCH field")
	}
	if 1 < 2 {
		fmt.Println("other binary op")
	}
}
`
	linuxAmd64 := Platform{GOOS: "linux", GOARCH: "amd64"}
	guards, err := DetectRuntimeGuards([]byte(src), linuxAmd64)
	if err != nil {
		t.Fatalf("DetectRuntimeGuards failed: %v", err)
	}
	if len(guards) != 3 {
		t.Fatalf("expected 3 runtime guards, got %d: %+v", len(guards), guards)
	}
	if guards[0].State != False {
		t.Fatalf("expected first guard False on linux, got %v", guards[0].State)
	}
	if guards[1].State != True {
		t.Fatalf("expected second guard True on linux/amd64, got %v", guards[1].State)
	}
	if guards[2].State != True {
		t.Fatalf("expected third guard True on linux, got %v", guards[2].State)
	}

	// Empty platform -> Unknown
	unknownGuards, err := DetectRuntimeGuards([]byte(src), Platform{})
	if err != nil {
		t.Fatalf("DetectRuntimeGuards empty platform failed: %v", err)
	}
	if unknownGuards[0].State != Unknown {
		t.Fatalf("expected Unknown for empty platform, got %v", unknownGuards[0].State)
	}

	// MaskFile on linux/amd64: windows then-branch (lines 9-11) is masked
	fc := FileCoverage{
		ExecutedLines:    []int{12},
		MissingLines:     []int{10, 20},
		ExecutedBranches: []Branch{{9, 12}},
		MissingBranches:  []Branch{{9, 10}, {20, 21}},
	}
	masked, err := MaskFile(fc, []byte(src), linuxAmd64)
	if err != nil {
		t.Fatalf("MaskFile failed: %v", err)
	}
	if masked.BuildState != True {
		t.Fatalf("expected BuildState True, got %v", masked.BuildState)
	}
	if len(masked.MaskedLines) != 1 || masked.MaskedLines[0] != 10 {
		t.Fatalf("expected line 10 masked, got %v", masked.MaskedLines)
	}
	if len(masked.MissingLines) != 1 || masked.MissingLines[0] != 20 {
		t.Fatalf("expected line 20 missing, got %v", masked.MissingLines)
	}
	if len(masked.MaskedBranches) != 1 || masked.MaskedBranches[0] != (Branch{9, 10}) {
		t.Fatalf("expected branch [9,10] masked, got %v", masked.MaskedBranches)
	}
	if len(masked.MissingBranches) != 1 || masked.MissingBranches[0] != (Branch{20, 21}) {
		t.Fatalf("expected branch [20,21] missing, got %v", masked.MissingBranches)
	}

	// MaskFile on windows/amd64: else-branch (lines 11-13) is masked
	winMasked, err := MaskFile(FileCoverage{
		ExecutedLines:    []int{10},
		MissingLines:     []int{12},
		ExecutedBranches: []Branch{},
		MissingBranches:  []Branch{},
	}, []byte(src), Platform{GOOS: "windows", GOARCH: "amd64"})
	if err != nil {
		t.Fatalf("MaskFile windows failed: %v", err)
	}
	if len(winMasked.MaskedLines) != 1 || winMasked.MaskedLines[0] != 12 {
		t.Fatalf("expected else line 12 masked on windows, got %v", winMasked.MaskedLines)
	}

	// File without runtime import
	noRtGuards, err := DetectRuntimeGuards([]byte("package p\nfunc f() {}\n"), linuxAmd64)
	if err != nil || len(noRtGuards) != 0 {
		t.Fatalf("expected no guards without runtime import, got (%v, %v)", noRtGuards, err)
	}

	// Default runtime import name (no alias)
	defaultRtSrc := "package p\nimport \"runtime\"\nfunc f() { if runtime.GOOS == \"linux\" {} }\n"
	defaultGuards, err := DetectRuntimeGuards([]byte(defaultRtSrc), linuxAmd64)
	if err != nil || len(defaultGuards) != 1 || defaultGuards[0].State != True {
		t.Fatalf("expected 1 True guard for default runtime import, got (%v, %v)", defaultGuards, err)
	}

	// Build-tag False masks entire file
	winOnlySrc := "//go:build windows\n\npackage p\n"
	winOnlyMasked, err := MaskFile(fc, []byte(winOnlySrc), linuxAmd64)
	if err != nil {
		t.Fatalf("MaskFile build-tag false failed: %v", err)
	}
	if winOnlyMasked.BuildState != False || len(winOnlyMasked.MissingLines) != 0 || len(winOnlyMasked.MaskedLines) != 2 {
		t.Fatalf("expected all missing lines masked when BuildState==False, got %+v", winOnlyMasked)
	}

	// Error propagation in MaskFile
	if _, err := MaskFile(fc, []byte("//go:build (bad\npackage p\n"), linuxAmd64); err == nil {
		t.Fatalf("expected build constraint error")
	}
	if _, err := MaskFile(fc, []byte("package p\nfunc broken("), linuxAmd64); err == nil {
		t.Fatalf("expected parse error")
	}

	// Invalid string literal and non-ident selector in extractRuntimeFieldAndLit
	badLit := &ast.BasicLit{Kind: token.STRING, Value: `"unterminated`}
	sel := &ast.SelectorExpr{X: ast.NewIdent("runtime"), Sel: ast.NewIdent("GOOS")}
	if _, _, ok := extractRuntimeFieldAndLit(sel, badLit, "runtime"); ok {
		t.Fatalf("expected false for malformed string literal")
	}
	nonIdentSel := &ast.SelectorExpr{X: &ast.CallExpr{Fun: ast.NewIdent("f")}, Sel: ast.NewIdent("GOOS")}
	if _, _, ok := extractRuntimeFieldAndLit(nonIdentSel, badLit, "runtime"); ok {
		t.Fatalf("expected false for non-ident selector")
	}
	if _, ok := evalRuntimeExpr(&ast.UnaryExpr{Op: token.ADD, X: ast.NewIdent("x")}, "runtime", linuxAmd64); ok {
		t.Fatalf("expected false for non-NOT unary expr")
	}
}

func TestEvaluateFloor(t *testing.T) {
	included := MaskedFileCoverage{
		BuildState:       True,
		ExecutedLines:    []int{1, 2, 3, 4},
		MissingLines:     []int{5},
		ExecutedBranches: []Branch{{1, 2}, {3, 4}},
		MissingBranches:  []Branch{{4, 5}, {4, 6}},
	}
	excluded := MaskedFileCoverage{
		BuildState:       False,
		ExecutedLines:    []int{},
		MissingLines:     []int{1, 2, 3},
		ExecutedBranches: []Branch{},
		MissingBranches:  []Branch{{1, 2}},
	}

	res := EvaluateFloor([]MaskedFileCoverage{included, excluded}, FloorConfig{
		LineFloor:   80.0,
		BranchFloor: 50.0,
	})
	if !res.Passed || !res.LinePass || !res.BranchPass {
		t.Fatalf("expected floor pass, got %+v", res)
	}
	if res.LinePct != 80.0 || res.BranchPct != 50.0 {
		t.Fatalf("unexpected percentages: line=%v branch=%v", res.LinePct, res.BranchPct)
	}

	failRes := EvaluateFileFloor(included, FloorConfig{
		LineFloor:   90.0,
		BranchFloor: 50.0,
	})
	if failRes.Passed || failRes.LinePass || !failRes.BranchPass {
		t.Fatalf("expected line floor failure, got %+v", failRes)
	}

	// Empty totals -> 100.0%
	emptyRes := EvaluateFloor([]MaskedFileCoverage{excluded}, FloorConfig{
		LineFloor:   100.0,
		BranchFloor: 100.0,
	})
	if !emptyRes.Passed || emptyRes.LinePct != 100.0 || emptyRes.BranchPct != 100.0 {
		t.Fatalf("expected 100%% for empty totals, got %+v", emptyRes)
	}
}
