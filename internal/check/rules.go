package check

import (
	"fmt"
	"go/ast"
	"go/token"
	"path"
	"sort"
	"strconv"
	"strings"
)

const (
	// RuleImportCycle reports circular package imports.
	RuleImportCycle = "dag/import-cycle"
	// RuleForbiddenImport reports imports matching a forbidden set.
	RuleForbiddenImport = "dag/forbidden-import"
	// RuleImportBudget reports packages exceeding their import budget.
	RuleImportBudget = "dag/import-budget"
	// RuleDuplicateFunc reports structurally duplicate function bodies.
	RuleDuplicateFunc = "dedup/similar-signature"
	// RuleUnusedHelper reports unexported top-level helpers never referenced in their package.
	RuleUnusedHelper = "hygiene/unused-helper"
	// RuleComplexity reports functions exceeding the cyclomatic complexity threshold.
	RuleComplexity = "hygiene/max-complexity"
	// RuleNesting reports functions exceeding the control-flow nesting threshold.
	RuleNesting = "hygiene/max-nesting"
)

// SourceFile bundles a parsed Go AST with its source text and inline suppressions.
type SourceFile struct {
	Path         string
	Pkg          string
	Src          []byte
	File         *ast.File
	Fset         *token.FileSet
	Suppressions []Suppression
}

// ParseSourceFile parses a Go source file into a SourceFile for rule evaluation.
func ParseSourceFile(path string, src []byte) (SourceFile, error) {
	fset := token.NewFileSet()
	file, err := ParseGoFile(fset, path, src)
	if err != nil {
		return SourceFile{}, err
	}
	return SourceFile{
		Path:         path,
		Pkg:          file.Name.Name,
		Src:          src,
		File:         file,
		Fset:         fset,
		Suppressions: ParseSuppressions(src),
	}, nil
}

// applySuppressionAndBaseline filters a finding through the baseline and inline
// suppression rules. Baselined findings return nil; suppressed findings are
// downgraded to Weak Warning (reasoned) or Strong Warning / Error (unreasoned).
func applySuppressionAndBaseline(f Finding, sups []Suppression, cfg Config, baseline *Baseline) *Finding {
	if baseline.Matches(f.RuleID, f.File, f.Fingerprint) {
		return nil
	}
	if cfg.Governance.ForbidInlineSuppressions {
		return &f
	}
	for _, s := range sups {
		if !s.FileScope && s.Line != f.Line && s.Line != f.Line-1 && s.Line != 1 {
			continue
		}
		for _, r := range s.Rules {
			if matched, _ := path.Match(r, f.RuleID); matched {
				f.Severity = SuppressionSeverity(s.Reason, cfg.Governance.RequireSuppressionReason)
				f.Reason = s.Reason
				f.Suppressed = f.Severity != SeverityError
				return &f
			}
		}
	}
	return &f
}

// CheckImportDAG checks forbidden imports, per-package import budgets, and
// package-level import cycles across files.
func CheckImportDAG(files []SourceFile, forbidden map[string]bool, cfg Config, baseline *Baseline) []Finding {
	var findings []Finding
	pkgImports := make(map[string]map[string]bool)
	pkgFirstFile := make(map[string]SourceFile)

	for _, sf := range files {
		if strings.HasSuffix(sf.Path, "_test.go") {
			continue
		}
		if _, exists := pkgImports[sf.Pkg]; !exists {
			pkgImports[sf.Pkg] = make(map[string]bool)
			pkgFirstFile[sf.Pkg] = sf
		}
		for _, imp := range sf.File.Imports {
			impPath, _ := strconv.Unquote(imp.Path.Value)
			pkgImports[sf.Pkg][impPath] = true
			if forbidden[impPath] {
				line := sf.Fset.Position(imp.Pos()).Line
				f := Finding{
					RuleID:      RuleForbiddenImport,
					File:        sf.Path,
					Line:        line,
					Severity:    SeverityError,
					Message:     fmt.Sprintf("forbidden import %q", impPath),
					Fingerprint: fmt.Sprintf("%s:%s:%s", sf.Path, RuleForbiddenImport, impPath),
				}
				if res := applySuppressionAndBaseline(f, sf.Suppressions, cfg, baseline); res != nil {
					findings = append(findings, *res)
				}
			}
		}
	}

	pkgs := make([]string, 0, len(pkgImports))
	for pkg := range pkgImports {
		pkgs = append(pkgs, pkg)
	}
	sort.Strings(pkgs)

	// Per-package import budget
	if cfg.Budgets.MaxImports > 0 {
		for _, pkg := range pkgs {
			count := len(pkgImports[pkg])
			if count > cfg.Budgets.MaxImports {
				sf := pkgFirstFile[pkg]
				f := Finding{
					RuleID:      RuleImportBudget,
					File:        sf.Path,
					Line:        1,
					Severity:    SeverityStrongWarning,
					Message:     fmt.Sprintf("package %q has %d imports (budget %d)", pkg, count, cfg.Budgets.MaxImports),
					Fingerprint: fmt.Sprintf("%s:%s:%s", sf.Path, RuleImportBudget, pkg),
				}
				if res := applySuppressionAndBaseline(f, sf.Suppressions, cfg, baseline); res != nil {
					findings = append(findings, *res)
				}
			}
		}
	}

	findings = append(findings, detectImportCycles(pkgs, pkgImports, pkgFirstFile, cfg, baseline)...)
	return findings
}

func detectImportCycles(
	pkgs []string,
	pkgImports map[string]map[string]bool,
	pkgFirstFile map[string]SourceFile,
	cfg Config,
	baseline *Baseline,
) []Finding {
	var findings []Finding
	color := make(map[string]int, len(pkgs))
	var dfs func(u string)
	dfs = func(u string) {
		color[u] = 1
		deps := make([]string, 0, len(pkgImports[u]))
		for dep := range pkgImports[u] {
			deps = append(deps, dep)
		}
		sort.Strings(deps)
		for _, v := range deps {
			if _, internal := pkgImports[v]; !internal {
				continue
			}
			switch color[v] {
			case 1:
				key := u + "->" + v
				sf := pkgFirstFile[u]
				f := Finding{
					RuleID:      RuleImportCycle,
					File:        sf.Path,
					Line:        1,
					Severity:    SeverityError,
					Message:     fmt.Sprintf("import cycle detected: %s -> %s", u, v),
					Fingerprint: fmt.Sprintf("%s:%s:%s", sf.Path, RuleImportCycle, key),
				}
				if res := applySuppressionAndBaseline(f, sf.Suppressions, cfg, baseline); res != nil {
					findings = append(findings, *res)
				}
			case 0:
				dfs(v)
			}
		}
		color[u] = 2
	}
	for _, pkg := range pkgs {
		if color[pkg] == 0 {
			dfs(pkg)
		}
	}
	return findings
}

// CheckDuplicateFuncs detects functions with identical normalized AST bodies
// (treating string literals as opaque constants).
func CheckDuplicateFuncs(files []SourceFile, cfg Config, baseline *Baseline) []Finding {
	var findings []Finding
	seen := make(map[string]string)

	for _, sf := range files {
		for _, decl := range sf.File.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil || len(fn.Body.List) < 5 {
				continue
			}
			fp := normalizeFuncBody(fn.Body)
			if first, dup := seen[fp]; dup {
				line := sf.Fset.Position(fn.Pos()).Line
				f := Finding{
					RuleID:      RuleDuplicateFunc,
					File:        sf.Path,
					Line:        line,
					Severity:    SeverityStrongWarning,
					Message:     fmt.Sprintf("function %q duplicates %s", fn.Name.Name, first),
					Fingerprint: fmt.Sprintf("%s:%s:%s", sf.Path, RuleDuplicateFunc, fn.Name.Name),
				}
				if res := applySuppressionAndBaseline(f, sf.Suppressions, cfg, baseline); res != nil {
					findings = append(findings, *res)
				}
			} else {
				seen[fp] = fmt.Sprintf("%s:%s", sf.Path, fn.Name.Name)
			}
		}
	}
	return findings
}

func normalizeFuncBody(body *ast.BlockStmt) string {
	var b strings.Builder
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		switch v := n.(type) {
		case *ast.BasicLit:
			if v.Kind == token.STRING {
				b.WriteString("STR;")
			} else {
				b.WriteString(v.Value)
				b.WriteByte(';')
			}
		case *ast.Ident:
			b.WriteString("ID;")
		case *ast.BinaryExpr:
			b.WriteString("BIN:")
			b.WriteString(v.Op.String())
			b.WriteByte(';')
		case *ast.ReturnStmt:
			b.WriteString("RET;")
		case *ast.IfStmt:
			b.WriteString("IF;")
		case *ast.CallExpr:
			b.WriteString("CALL;")
		}
		return true
	})
	return b.String()
}

// CheckUnusedHelpers reports unexported top-level functions (excluding main/init
// and *_test.go files) that are never referenced within their package.
func CheckUnusedHelpers(files []SourceFile, cfg Config, baseline *Baseline) []Finding {
	type helperDecl struct {
		name string
		sf   SourceFile
		line int
		pos  token.Pos
	}
	pkgHelpers := make(map[string][]helperDecl)
	pkgRefs := make(map[string]map[string]int)

	for _, sf := range files {
		if pkgRefs[sf.Pkg] == nil {
			pkgRefs[sf.Pkg] = make(map[string]int)
		}
		isTest := strings.HasSuffix(sf.Path, "_test.go")
		for _, decl := range sf.File.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && !isTest && isUnexportedHelper(fn) {
				pkgHelpers[sf.Pkg] = append(pkgHelpers[sf.Pkg], helperDecl{
					name: fn.Name.Name,
					sf:   sf,
					line: sf.Fset.Position(fn.Pos()).Line,
					pos:  fn.Name.Pos(),
				})
			}
		}
		ast.Inspect(sf.File, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				pkgRefs[sf.Pkg][id.Name]++
			}
			return true
		})
	}

	var findings []Finding
	pkgs := make([]string, 0, len(pkgHelpers))
	for pkg := range pkgHelpers {
		pkgs = append(pkgs, pkg)
	}
	sort.Strings(pkgs)

	for _, pkg := range pkgs {
		for _, h := range pkgHelpers[pkg] {
			// Count of 1 means only the declaration's own Ident exists.
			if pkgRefs[pkg][h.name] <= 1 {
				f := Finding{
					RuleID:      RuleUnusedHelper,
					File:        h.sf.Path,
					Line:        h.line,
					Severity:    SeverityError,
					Message:     fmt.Sprintf("unused unexported helper %q", h.name),
					Fingerprint: fmt.Sprintf("%s:%s:%s", h.sf.Path, RuleUnusedHelper, h.name),
				}
				if res := applySuppressionAndBaseline(f, h.sf.Suppressions, cfg, baseline); res != nil {
					findings = append(findings, *res)
				}
			}
		}
	}
	return findings
}

func isUnexportedHelper(fn *ast.FuncDecl) bool {
	return fn.Recv == nil && !ast.IsExported(fn.Name.Name) && fn.Name.Name != "init" && fn.Name.Name != "main"
}

// CheckComplexityAndNesting evaluates cyclomatic complexity and maximum
// control-flow nesting depth for each function in sf.
func CheckComplexityAndNesting(sf SourceFile, maxComplexity, maxNesting int, cfg Config, baseline *Baseline) []Finding {
	if strings.HasSuffix(sf.Path, "_test.go") {
		return nil
	}
	var findings []Finding
	for _, decl := range sf.File.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		line := sf.Fset.Position(fn.Pos()).Line
		comp := cyclomaticComplexity(fn.Body)
		if maxComplexity > 0 && comp > maxComplexity {
			f := Finding{
				RuleID:      RuleComplexity,
				File:        sf.Path,
				Line:        line,
				Severity:    SeverityError,
				Message:     fmt.Sprintf("function %q complexity %d exceeds max %d", fn.Name.Name, comp, maxComplexity),
				Fingerprint: fmt.Sprintf("%s:%s:%s", sf.Path, RuleComplexity, fn.Name.Name),
			}
			if res := applySuppressionAndBaseline(f, sf.Suppressions, cfg, baseline); res != nil {
				findings = append(findings, *res)
			}
		}
		nest := maxNestingDepth(fn.Body, 0)
		if maxNesting > 0 && nest > maxNesting {
			f := Finding{
				RuleID:      RuleNesting,
				File:        sf.Path,
				Line:        line,
				Severity:    SeverityError,
				Message:     fmt.Sprintf("function %q nesting depth %d exceeds max %d", fn.Name.Name, nest, maxNesting),
				Fingerprint: fmt.Sprintf("%s:%s:%s", sf.Path, RuleNesting, fn.Name.Name),
			}
			if res := applySuppressionAndBaseline(f, sf.Suppressions, cfg, baseline); res != nil {
				findings = append(findings, *res)
			}
		}
	}
	return findings
}

func cyclomaticComplexity(body *ast.BlockStmt) int {
	comp := 1
	ast.Inspect(body, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt:
			comp++
		case *ast.CaseClause:
			if v.List != nil {
				comp++
			}
		case *ast.BinaryExpr:
			if v.Op == token.LAND || v.Op == token.LOR {
				comp++
			}
		}
		return true
	})
	return comp
}

func maxNestingDepth(node ast.Node, depth int) int {
	maxD := depth
	ast.Inspect(node, func(n ast.Node) bool {
		if n == nil || n == node {
			return true
		}
		switch n.(type) {
		case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt:
			d := maxNestingDepth(n, depth+1)
			if d > maxD {
				maxD = d
			}
			return false
		}
		return true
	})
	return maxD
}
