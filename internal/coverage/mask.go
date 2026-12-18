package coverage

import (
	"bufio"
	"bytes"
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
)

var knownGOOS = map[string]bool{
	"aix":       true,
	"android":   true,
	"darwin":    true,
	"dragonfly": true,
	"freebsd":   true,
	"hurd":      true,
	"illumos":   true,
	"ios":       true,
	"js":        true,
	"linux":     true,
	"netbsd":    true,
	"openbsd":   true,
	"plan9":     true,
	"solaris":   true,
	"wasip1":    true,
	"windows":   true,
}

var unixGOOS = map[string]bool{
	"aix":       true,
	"android":   true,
	"darwin":    true,
	"dragonfly": true,
	"freebsd":   true,
	"hurd":      true,
	"illumos":   true,
	"ios":       true,
	"linux":     true,
	"netbsd":    true,
	"openbsd":   true,
	"solaris":   true,
}

var knownGOARCH = map[string]bool{
	"386":      true,
	"amd64":    true,
	"arm":      true,
	"arm64":    true,
	"loong64":  true,
	"mips":     true,
	"mips64":   true,
	"mips64le": true,
	"mipsle":   true,
	"ppc64":    true,
	"ppc64le":  true,
	"riscv64":  true,
	"s390x":    true,
	"wasm":     true,
}

// ParseBuildConstraints extracts the effective build constraint expression from
// Go source header comments, supporting both //go:build and legacy // +build.
// Returns (nil, nil) if no build constraints are present.
func ParseBuildConstraints(src []byte) (constraint.Expr, error) {
	scanner := bufio.NewScanner(bytes.NewReader(src))
	var goBuild constraint.Expr
	var plusBuilds []constraint.Expr

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "package ") {
			break
		}
		if !strings.HasPrefix(line, "//") {
			continue
		}
		isGoBuild := constraint.IsGoBuild(line)
		if isGoBuild || constraint.IsPlusBuild(line) {
			expr, err := constraint.Parse(line)
			if err != nil {
				return nil, fmt.Errorf("parse build constraint: %w", err)
			}
			if isGoBuild {
				goBuild = expr
			} else {
				plusBuilds = append(plusBuilds, expr)
			}
		}
	}

	if goBuild != nil {
		return goBuild, nil
	}
	if len(plusBuilds) == 0 {
		return nil, nil
	}
	combined := plusBuilds[0]
	for _, next := range plusBuilds[1:] {
		combined = &constraint.AndExpr{X: combined, Y: next}
	}
	return combined, nil
}

// EvalConstraint evaluates a Go build constraint expression against p using
// three-valued Kleene logic. A nil expression evaluates to True.
func EvalConstraint(expr constraint.Expr, p Platform) TriState {
	if expr == nil {
		return True
	}
	switch e := expr.(type) {
	case *constraint.TagExpr:
		return evalTag(e.Tag, p)
	case *constraint.NotExpr:
		return EvalConstraint(e.X, p).Not()
	case *constraint.AndExpr:
		return EvalConstraint(e.X, p).And(EvalConstraint(e.Y, p))
	case *constraint.OrExpr:
		return EvalConstraint(e.X, p).Or(EvalConstraint(e.Y, p))
	default:
		return Unknown
	}
}

func evalTag(tag string, p Platform) TriState {
	if val, ok := p.Tags[tag]; ok {
		if val {
			return True
		}
		return False
	}
	if tag == "unix" {
		if p.GOOS == "" {
			return Unknown
		}
		if unixGOOS[p.GOOS] {
			return True
		}
		if knownGOOS[p.GOOS] {
			return False
		}
		return Unknown
	}
	if knownGOOS[tag] {
		if p.GOOS == "" {
			return Unknown
		}
		if p.GOOS == tag {
			return True
		}
		return False
	}
	if knownGOARCH[tag] {
		if p.GOARCH == "" {
			return Unknown
		}
		if p.GOARCH == tag {
			return True
		}
		return False
	}
	return Unknown
}

// LineRange represents an inclusive [Start, End] 1-based line range.
type LineRange struct {
	Start int
	End   int
}

// RuntimeGuard represents an if-statement guarded by runtime.GOOS or runtime.GOARCH.
type RuntimeGuard struct {
	State     TriState
	ThenRange LineRange
	ElseRange *LineRange
}

// DetectRuntimeGuards parses Go source and locates if-statements whose condition
// evaluates runtime.GOOS or runtime.GOARCH against string literals.
func DetectRuntimeGuards(src []byte, p Platform) ([]RuntimeGuard, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", src, 0)
	if err != nil {
		return nil, fmt.Errorf("parse go source: %w", err)
	}

	runtimeAlias := findRuntimeAlias(file)
	if runtimeAlias == "" {
		return nil, nil
	}

	var guards []RuntimeGuard
	ast.Inspect(file, func(n ast.Node) bool {
		ifStmt, ok := n.(*ast.IfStmt)
		if !ok {
			return true
		}
		state, matched := evalRuntimeExpr(ifStmt.Cond, runtimeAlias, p)
		if !matched {
			return true
		}
		guard := RuntimeGuard{
			State: state,
			ThenRange: LineRange{
				Start: fset.Position(ifStmt.Body.Pos()).Line,
				End:   fset.Position(ifStmt.Body.End()).Line,
			},
		}
		if ifStmt.Else != nil {
			er := LineRange{
				Start: fset.Position(ifStmt.Else.Pos()).Line,
				End:   fset.Position(ifStmt.Else.End()).Line,
			}
			guard.ElseRange = &er
		}
		guards = append(guards, guard)
		return true
	})

	return guards, nil
}

func findRuntimeAlias(file *ast.File) string {
	for _, imp := range file.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil || path != "runtime" {
			continue
		}
		if imp.Name != nil {
			return imp.Name.Name
		}
		return "runtime"
	}
	return ""
}

func evalRuntimeExpr(expr ast.Expr, runtimeAlias string, p Platform) (TriState, bool) {
	switch e := expr.(type) {
	case *ast.ParenExpr:
		return evalRuntimeExpr(e.X, runtimeAlias, p)
	case *ast.UnaryExpr:
		if e.Op == token.NOT {
			st, ok := evalRuntimeExpr(e.X, runtimeAlias, p)
			return st.Not(), ok
		}
		return Unknown, false
	case *ast.BinaryExpr:
		switch e.Op {
		case token.LAND:
			ls, lok := evalRuntimeExpr(e.X, runtimeAlias, p)
			rs, rok := evalRuntimeExpr(e.Y, runtimeAlias, p)
			if !lok && !rok {
				return Unknown, false
			}
			return ls.And(rs), true
		case token.LOR:
			ls, lok := evalRuntimeExpr(e.X, runtimeAlias, p)
			rs, rok := evalRuntimeExpr(e.Y, runtimeAlias, p)
			if !lok && !rok {
				return Unknown, false
			}
			return ls.Or(rs), true
		case token.EQL, token.NEQ:
			return evalRuntimeComparison(e.X, e.Y, e.Op, runtimeAlias, p)
		}
	}
	return Unknown, false
}

func evalRuntimeComparison(lhs, rhs ast.Expr, op token.Token, runtimeAlias string, p Platform) (TriState, bool) {
	field, lit, ok := extractRuntimeFieldAndLit(lhs, rhs, runtimeAlias)
	if !ok {
		field, lit, ok = extractRuntimeFieldAndLit(rhs, lhs, runtimeAlias)
		if !ok {
			return Unknown, false
		}
	}

	actual := p.GOOS
	if field == "GOARCH" {
		actual = p.GOARCH
	}
	if actual == "" {
		return Unknown, true
	}

	eq := actual == lit
	if op == token.NEQ {
		eq = !eq
	}
	if eq {
		return True, true
	}
	return False, true
}

func extractRuntimeFieldAndLit(selExpr, litExpr ast.Expr, runtimeAlias string) (string, string, bool) {
	sel, ok := selExpr.(*ast.SelectorExpr)
	if !ok {
		return "", "", false
	}
	ident, ok := sel.X.(*ast.Ident)
	if !ok || ident.Name != runtimeAlias {
		return "", "", false
	}
	if sel.Sel.Name != "GOOS" && sel.Sel.Name != "GOARCH" {
		return "", "", false
	}
	lit, ok := litExpr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", "", false
	}
	val, err := strconv.Unquote(lit.Value)
	if err != nil {
		return "", "", false
	}
	return sel.Sel.Name, val, true
}

// MaskedFileCoverage holds a file's coverage after applying build-tag and
// runtime GOOS/GOARCH guard masking for a target platform.
type MaskedFileCoverage struct {
	BuildState       TriState
	ExecutedLines    []int
	MissingLines     []int
	MaskedLines      []int
	ExecutedBranches []Branch
	MissingBranches  []Branch
	MaskedBranches   []Branch
}

// MaskFile applies file-level build-tag constraints and runtime GOOS/GOARCH
// guards from src to fc for the target platform p.
func MaskFile(fc FileCoverage, src []byte, p Platform) (MaskedFileCoverage, error) {
	expr, err := ParseBuildConstraints(src)
	if err != nil {
		return MaskedFileCoverage{}, err
	}
	buildState := EvalConstraint(expr, p)

	res := MaskedFileCoverage{
		BuildState:       buildState,
		ExecutedLines:    append([]int(nil), fc.ExecutedLines...),
		ExecutedBranches: append([]Branch(nil), fc.ExecutedBranches...),
	}

	if buildState == False {
		res.MaskedLines = append([]int(nil), fc.MissingLines...)
		res.MaskedBranches = append([]Branch(nil), fc.MissingBranches...)
		return res, nil
	}

	guards, err := DetectRuntimeGuards(src, p)
	if err != nil {
		return MaskedFileCoverage{}, err
	}

	var deadRanges []LineRange
	for _, g := range guards {
		if g.State == False {
			deadRanges = append(deadRanges, g.ThenRange)
		} else if g.State == True && g.ElseRange != nil {
			deadRanges = append(deadRanges, *g.ElseRange)
		}
	}

	for _, line := range fc.MissingLines {
		if inRanges(line, deadRanges) {
			res.MaskedLines = append(res.MaskedLines, line)
		} else {
			res.MissingLines = append(res.MissingLines, line)
		}
	}

	for _, br := range fc.MissingBranches {
		if inRanges(br[0], deadRanges) || inRanges(br[1], deadRanges) {
			res.MaskedBranches = append(res.MaskedBranches, br)
		} else {
			res.MissingBranches = append(res.MissingBranches, br)
		}
	}

	return res, nil
}

func inRanges(line int, ranges []LineRange) bool {
	for _, r := range ranges {
		if line >= r.Start && line <= r.End {
			return true
		}
	}
	return false
}
