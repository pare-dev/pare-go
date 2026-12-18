package check

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/printer"
	"go/token"
	"strconv"
	"strings"
)

const (
	// RuleTestNoAssertion reports test functions without any assertion or failure call.
	RuleTestNoAssertion = "hygiene/assertionless-test"
	// RuleTestTautological reports trivial or tautological assertions in tests.
	RuleTestTautological = "hygiene/tautological-check"
	// RuleTestEmpty reports test functions or subtests with an empty body.
	RuleTestEmpty = "test/empty"
	// RuleTestUnconditionalSkip reports test functions that unconditionally call Skip.
	RuleTestUnconditionalSkip = "test/unconditional-skip"
	// RuleTestDuplicateSubtest reports duplicate t.Run subtest names in a test function.
	RuleTestDuplicateSubtest = "test/duplicate-subtest"
	// RuleTestIgnoredError reports blank-identifier error discards in tests.
	RuleTestIgnoredError = "test/ignored-error"
)

var assertionMethods = map[string]bool{
	"Error":   true,
	"Errorf":  true,
	"Fail":    true,
	"FailNow": true,
	"Fatal":   true,
	"Fatalf":  true,
}

var skipMethods = map[string]bool{
	"Skip":    true,
	"SkipNow": true,
	"Skipf":   true,
}

var comparisonOps = map[token.Token]bool{
	token.EQL: true,
	token.NEQ: true,
	token.LSS: true,
	token.LEQ: true,
	token.GTR: true,
	token.GEQ: true,
}

// CheckTestHygiene runs test-hygiene meta-checks on *_test.go files.
func CheckTestHygiene(sf SourceFile, cfg Config, baseline *Baseline) []Finding {
	if !strings.HasSuffix(sf.Path, "_test.go") {
		return nil
	}
	var findings []Finding
	for _, decl := range sf.File.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil || !strings.HasPrefix(fn.Name.Name, "Test") {
			continue
		}
		findings = append(findings, checkTestFunc(sf, fn, cfg, baseline)...)
	}
	return findings
}

func checkTestFunc(sf SourceFile, fn *ast.FuncDecl, cfg Config, baseline *Baseline) []Finding {
	var findings []Finding
	line := sf.Fset.Position(fn.Pos()).Line
	if len(fn.Body.List) == 0 {
		f := Finding{
			RuleID:      RuleTestEmpty,
			File:        sf.Path,
			Line:        line,
			Severity:    SeverityError,
			Message:     fmt.Sprintf("empty test function %q", fn.Name.Name),
			Fingerprint: fmt.Sprintf("%s:%s:%s", sf.Path, RuleTestEmpty, fn.Name.Name),
		}
		if res := applySuppressionAndBaseline(f, sf.Suppressions, cfg, baseline); res != nil {
			findings = append(findings, *res)
		}
		return findings
	}

	testParam := testingParamName(fn.Type)
	if skipLine, ok := findUnconditionalSkip(fn.Body, sf.Fset); ok {
		f := Finding{
			RuleID:      RuleTestUnconditionalSkip,
			File:        sf.Path,
			Line:        skipLine,
			Severity:    SeverityError,
			Message:     fmt.Sprintf("test %q unconditionally skips", fn.Name.Name),
			Fingerprint: fmt.Sprintf("%s:%s:%s", sf.Path, RuleTestUnconditionalSkip, fn.Name.Name),
		}
		if res := applySuppressionAndBaseline(f, sf.Suppressions, cfg, baseline); res != nil {
			findings = append(findings, *res)
		}
	} else if !hasAssertion(fn.Body, testParam) {
		f := Finding{
			RuleID:      RuleTestNoAssertion,
			File:        sf.Path,
			Line:        line,
			Severity:    SeverityError,
			Message:     fmt.Sprintf("test %q has no assertion or failure check", fn.Name.Name),
			Fingerprint: fmt.Sprintf("%s:%s:%s", sf.Path, RuleTestNoAssertion, fn.Name.Name),
		}
		if res := applySuppressionAndBaseline(f, sf.Suppressions, cfg, baseline); res != nil {
			findings = append(findings, *res)
		}
	}

	findings = append(findings, checkSubtests(sf, fn, testParam, cfg, baseline)...)
	findings = append(findings, checkTautologies(sf, fn, cfg, baseline)...)
	findings = append(findings, checkIgnoredErrors(sf, fn, cfg, baseline)...)
	return findings
}

func testingParamName(ft *ast.FuncType) string {
	for _, field := range ft.Params.List {
		if len(field.Names) == 0 {
			continue
		}
		star, ok := field.Type.(*ast.StarExpr)
		if !ok {
			continue
		}
		sel, ok := star.X.(*ast.SelectorExpr)
		if ok && (sel.Sel.Name == "T" || sel.Sel.Name == "B" || sel.Sel.Name == "F") {
			return field.Names[0].Name
		}
	}
	return "t"
}

func findUnconditionalSkip(body *ast.BlockStmt, fset *token.FileSet) (int, bool) {
	for _, stmt := range body.List {
		exprStmt, ok := stmt.(*ast.ExprStmt)
		if !ok {
			continue
		}
		call, ok := exprStmt.X.(*ast.CallExpr)
		if !ok {
			continue
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if ok && skipMethods[sel.Sel.Name] {
			return fset.Position(call.Pos()).Line, true
		}
	}
	return 0, false
}

func hasAssertion(body *ast.BlockStmt, testParam string) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found {
			return false
		}
		if ifStmt, ok := n.(*ast.IfStmt); ok && isConstBool(ifStmt.Cond, "false") {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		recv, ok := sel.X.(*ast.Ident)
		if !ok || recv.Name != testParam {
			return true
		}
		if assertionMethods[sel.Sel.Name] {
			found = true
			return false
		}
		if sel.Sel.Name == "Run" && len(call.Args) >= 2 {
			if fl, ok := call.Args[1].(*ast.FuncLit); ok && hasAssertion(fl.Body, testingParamName(fl.Type)) {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

func checkSubtests(sf SourceFile, fn *ast.FuncDecl, testParam string, cfg Config, baseline *Baseline) []Finding {
	var findings []Finding
	seen := make(map[string]bool)
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) < 2 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Run" {
			return true
		}
		recv, ok := sel.X.(*ast.Ident)
		if !ok || recv.Name != testParam {
			return true
		}
		line := sf.Fset.Position(call.Pos()).Line
		if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
			name, _ := strconv.Unquote(lit.Value)
			if seen[name] {
				f := Finding{
					RuleID:      RuleTestDuplicateSubtest,
					File:        sf.Path,
					Line:        line,
					Severity:    SeverityError,
					Message:     fmt.Sprintf("duplicate subtest %q in %q", name, fn.Name.Name),
					Fingerprint: fmt.Sprintf("%s:%s:%s:%s", sf.Path, RuleTestDuplicateSubtest, fn.Name.Name, name),
				}
				if res := applySuppressionAndBaseline(f, sf.Suppressions, cfg, baseline); res != nil {
					findings = append(findings, *res)
				}
			} else {
				seen[name] = true
			}
		}
		if fl, ok := call.Args[1].(*ast.FuncLit); ok {
			findings = append(findings, checkSubtestBody(sf, fn.Name.Name, line, fl, cfg, baseline)...)
		}
		return true
	})
	return findings
}

func checkSubtestBody(sf SourceFile, fnName string, line int, fl *ast.FuncLit, cfg Config, baseline *Baseline) []Finding {
	var findings []Finding
	if len(fl.Body.List) == 0 {
		f := Finding{
			RuleID:      RuleTestEmpty,
			File:        sf.Path,
			Line:        line,
			Severity:    SeverityError,
			Message:     fmt.Sprintf("empty subtest in %q", fnName),
			Fingerprint: fmt.Sprintf("%s:%s:%s:%d", sf.Path, RuleTestEmpty, fnName, line),
		}
		if res := applySuppressionAndBaseline(f, sf.Suppressions, cfg, baseline); res != nil {
			findings = append(findings, *res)
		}
		return findings
	}
	subParam := testingParamName(fl.Type)
	if !hasAssertion(fl.Body, subParam) {
		f := Finding{
			RuleID:      RuleTestNoAssertion,
			File:        sf.Path,
			Line:        line,
			Severity:    SeverityError,
			Message:     fmt.Sprintf("subtest in %q has no assertion or failure check", fnName),
			Fingerprint: fmt.Sprintf("%s:%s:%s:%d", sf.Path, RuleTestNoAssertion, fnName, line),
		}
		if res := applySuppressionAndBaseline(f, sf.Suppressions, cfg, baseline); res != nil {
			findings = append(findings, *res)
		}
	}
	return findings
}

func checkTautologies(sf SourceFile, fn *ast.FuncDecl, cfg Config, baseline *Baseline) []Finding {
	var findings []Finding
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		ifStmt, ok := n.(*ast.IfStmt)
		if !ok {
			return true
		}
		if !isTautologicalCond(ifStmt.Cond, sf.Fset) {
			return true
		}
		line := sf.Fset.Position(ifStmt.Pos()).Line
		f := Finding{
			RuleID:      RuleTestTautological,
			File:        sf.Path,
			Line:        line,
			Severity:    SeverityError,
			Message:     fmt.Sprintf("tautological condition in %q", fn.Name.Name),
			Fingerprint: fmt.Sprintf("%s:%s:%s:%d", sf.Path, RuleTestTautological, fn.Name.Name, line),
		}
		if res := applySuppressionAndBaseline(f, sf.Suppressions, cfg, baseline); res != nil {
			findings = append(findings, *res)
		}
		return true
	})
	return findings
}

func isTautologicalCond(expr ast.Expr, fset *token.FileSet) bool {
	if isConstBool(expr, "true") || isConstBool(expr, "false") {
		return true
	}
	be, ok := expr.(*ast.BinaryExpr)
	if !ok || !comparisonOps[be.Op] {
		return false
	}
	if isConstExpr(be.X) && isConstExpr(be.Y) {
		return true
	}
	return !containsCall(be.X) && !containsCall(be.Y) && exprText(fset, be.X) == exprText(fset, be.Y)
}

func isConstBool(expr ast.Expr, val string) bool {
	id, ok := expr.(*ast.Ident)
	return ok && id.Name == val
}

func isConstExpr(expr ast.Expr) bool {
	if _, ok := expr.(*ast.BasicLit); ok {
		return true
	}
	return isConstBool(expr, "true") || isConstBool(expr, "false")
}

func containsCall(expr ast.Expr) bool {
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		if _, ok := n.(*ast.CallExpr); ok {
			found = true
			return false
		}
		return true
	})
	return found
}

func exprText(fset *token.FileSet, expr ast.Expr) string {
	var buf bytes.Buffer
	_ = printer.Fprint(&buf, fset, expr)
	return buf.String()
}

func checkIgnoredErrors(sf SourceFile, fn *ast.FuncDecl, cfg Config, baseline *Baseline) []Finding {
	var findings []Finding
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		assign, ok := n.(*ast.AssignStmt)
		if !ok || len(assign.Rhs) != 1 || len(assign.Lhs) == 0 {
			return true
		}
		lastID, ok := assign.Lhs[len(assign.Lhs)-1].(*ast.Ident)
		if !ok || lastID.Name != "_" {
			return true
		}
		if !isIgnoredErrorRHS(assign.Rhs[0], len(assign.Lhs)) {
			return true
		}
		line := sf.Fset.Position(assign.Pos()).Line
		f := Finding{
			RuleID:      RuleTestIgnoredError,
			File:        sf.Path,
			Line:        line,
			Severity:    SeverityError,
			Message:     fmt.Sprintf("ignored error/result in %q", fn.Name.Name),
			Fingerprint: fmt.Sprintf("%s:%s:%s:%d", sf.Path, RuleTestIgnoredError, fn.Name.Name, line),
		}
		if res := applySuppressionAndBaseline(f, sf.Suppressions, cfg, baseline); res != nil {
			findings = append(findings, *res)
		}
		return true
	})
	return findings
}

func isIgnoredErrorRHS(rhs ast.Expr, lhsCount int) bool {
	if _, isCall := rhs.(*ast.CallExpr); isCall {
		return true
	}
	if lhsCount == 1 {
		if id, ok := rhs.(*ast.Ident); ok && id.Name == "err" {
			return true
		}
	}
	return false
}
