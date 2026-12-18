package check

import (
	"fmt"
	"go/ast"
	"go/token"
	"strconv"
	"strings"
)

const (
	// RuleTestNoAssertion reports test functions without any assertion or failure call.
	RuleTestNoAssertion = "hygiene/assertionless-test"
	// RuleTestEmpty reports test functions with an empty body.
	RuleTestEmpty = "test/empty"
	// RuleTestUnconditionalSkip reports test functions that unconditionally call Skip.
	RuleTestUnconditionalSkip = "test/unconditional-skip"
	// RuleTestDuplicateSubtest reports duplicate t.Run subtest names in a test function.
	RuleTestDuplicateSubtest = "test/duplicate-subtest"
	// RuleTestIgnoredError reports blank-identifier assignments (`_ = call()`) in tests.
	RuleTestIgnoredError = "test/ignored-error"
)

var assertionMethods = map[string]bool{
	"Error":   true,
	"Errorf":  true,
	"Fail":    true,
	"FailNow": true,
	"Fatal":   true,
	"Fatalf":  true,
	"Helper":  true,
	"Run":     true,
}

var skipMethods = map[string]bool{
	"Skip":    true,
	"SkipNow": true,
	"Skipf":   true,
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
			continue
		}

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
		} else if !hasAssertion(fn.Body) {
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

		findings = append(findings, checkDuplicateSubtests(sf, fn, cfg, baseline)...)
		findings = append(findings, checkIgnoredErrors(sf, fn, cfg, baseline)...)
	}
	return findings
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

func hasAssertion(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && assertionMethods[sel.Sel.Name] {
			found = true
			return false
		}
		return true
	})
	return found
}

func checkDuplicateSubtests(sf SourceFile, fn *ast.FuncDecl, cfg Config, baseline *Baseline) []Finding {
	var findings []Finding
	seen := make(map[string]bool)
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) < 1 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Run" {
			return true
		}
		lit, ok := call.Args[0].(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		name, _ := strconv.Unquote(lit.Value)
		if seen[name] {
			line := sf.Fset.Position(call.Pos()).Line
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
		return true
	})
	return findings
}

func checkIgnoredErrors(sf SourceFile, fn *ast.FuncDecl, cfg Config, baseline *Baseline) []Finding {
	var findings []Finding
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		assign, ok := n.(*ast.AssignStmt)
		if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
			return true
		}
		id, ok := assign.Lhs[0].(*ast.Ident)
		if !ok || id.Name != "_" {
			return true
		}
		if _, isCall := assign.Rhs[0].(*ast.CallExpr); !isCall {
			return true
		}
		line := sf.Fset.Position(assign.Pos()).Line
		f := Finding{
			RuleID:      RuleTestIgnoredError,
			File:        sf.Path,
			Line:        line,
			Severity:    SeverityError,
			Message:     fmt.Sprintf("ignored call result in %q", fn.Name.Name),
			Fingerprint: fmt.Sprintf("%s:%s:%s:%d", sf.Path, RuleTestIgnoredError, fn.Name.Name, line),
		}
		if res := applySuppressionAndBaseline(f, sf.Suppressions, cfg, baseline); res != nil {
			findings = append(findings, *res)
		}
		return true
	})
	return findings
}
