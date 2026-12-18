package check

import "testing"

func mustParseSF(t *testing.T, path, src string) SourceFile {
	t.Helper()
	sf, err := ParseSourceFile(path, []byte(src))
	if err != nil {
		t.Fatalf("ParseSourceFile(%s): %v", path, err)
	}
	return sf
}

func TestParseSourceFileError(t *testing.T) {
	if _, err := ParseSourceFile("readme.md", []byte("# hi")); err == nil {
		t.Fatalf("expected error for non-.go file")
	}
}

func TestCheckImportDAG(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Budgets.MaxImports = 2

	// Clean case
	sfClean := mustParseSF(t, "clean/a.go", `package clean
import "fmt"
var _ = fmt.Sprint
`)
	if got := CheckImportDAG([]SourceFile{sfClean}, map[string]bool{"unsafe": true}, cfg, nil); len(got) != 0 {
		t.Fatalf("expected 0 findings for clean DAG, got %+v", got)
	}

	// Forbidden import, import budget, and import cycle (a -> b -> a, plus a -> c -> b)
	sfA := mustParseSF(t, "a/a.go", `// pare: ignore dag/import-budget -- legacy package
package a
import (
	"b"
	"c"
	"fmt"
	// pare: ignore dag/forbidden-import -- ffi boundary
	"unsafe"
)
var _ = fmt.Sprint
`)
	sfA2 := mustParseSF(t, "a/a2.go", `package a
import "fmt"
var _ = fmt.Println
`)
	sfB := mustParseSF(t, "b/b.go", `package b
import "a"
`)
	sfC := mustParseSF(t, "c/c.go", `package c
import "b"
`)

	findings := CheckImportDAG([]SourceFile{sfA, sfA2, sfB, sfC}, map[string]bool{"unsafe": true}, cfg, nil)
	counts := map[string]int{}
	for _, f := range findings {
		counts[f.RuleID]++
		if f.RuleID == RuleForbiddenImport && f.Severity != SeverityWeakWarning {
			t.Fatalf("expected WeakWarning for suppressed forbidden import, got %+v", f)
		}
		if f.RuleID == RuleImportBudget && f.Severity != SeverityWeakWarning {
			t.Fatalf("expected WeakWarning for suppressed import budget, got %+v", f)
		}
	}
	if counts[RuleForbiddenImport] != 1 || counts[RuleImportBudget] != 1 || counts[RuleImportCycle] != 1 {
		t.Fatalf("unexpected DAG finding counts: %+v (findings: %+v)", counts, findings)
	}

	// Baseline silences all 3
	base := &Baseline{Entries: []BaselineEntry{
		{RuleID: RuleForbiddenImport, File: "a/a.go", Fingerprint: "a/a.go:dag/forbidden-import:unsafe"},
		{RuleID: RuleImportBudget, File: "a/a.go", Fingerprint: "a/a.go:dag/import-budget:a"},
		{RuleID: RuleImportCycle, File: "b/b.go", Fingerprint: "b/b.go:dag/import-cycle:b->a"},
	}}
	if got := CheckImportDAG([]SourceFile{sfA, sfB, sfC}, map[string]bool{"unsafe": true}, cfg, base); len(got) != 0 {
		t.Fatalf("expected 0 findings when baselined, got %+v", got)
	}

	// Suppression on unrelated rule or distant line does not downgrade
	sfUnrelated := mustParseSF(t, "u/u.go", `package u
// pare: ignore hygiene/unused-helper -- other rule
import "unsafe"

// pare: ignore dag/forbidden-import -- too far below
var _ = 1
`)
	cfgNoBudget := cfg
	cfgNoBudget.Budgets.MaxImports = 0
	got := CheckImportDAG([]SourceFile{sfUnrelated}, map[string]bool{"unsafe": true}, cfgNoBudget, nil)
	if len(got) != 1 || got[0].Severity != SeverityError {
		t.Fatalf("expected Error when suppression does not match rule, got %+v", got)
	}
}

func TestCheckDuplicateFuncs(t *testing.T) {
	cfg := DefaultConfig()
	sf := mustParseSF(t, "dup/dup.go", `package dup

var x = 1

func empty() {}

func first(a int) int {
	if a > 0 {
		return helper(a + 1)
	}
	_ = "hello"
	v1 := a + 1
	v2 := v1 + 2
	return v2
}

// pare: ignore dedup/similar-signature -- distinct domain helper
func second(b int) int {
	if b > 0 {
		return helper(b + 1)
	}
	_ = "world"
	v1 := b + 1
	v2 := v1 + 2
	return v2
}
`)
	findings := CheckDuplicateFuncs([]SourceFile{sf}, cfg, nil)
	if len(findings) != 1 || findings[0].RuleID != RuleDuplicateFunc || findings[0].Severity != SeverityWeakWarning {
		t.Fatalf("expected 1 WeakWarning duplicate finding, got %+v", findings)
	}

	// Baseline silences duplicate
	base := &Baseline{Entries: []BaselineEntry{
		{RuleID: RuleDuplicateFunc, File: "dup/dup.go", Fingerprint: "dup/dup.go:dedup/similar-signature:second"},
	}}
	if got := CheckDuplicateFuncs([]SourceFile{sf}, cfg, base); len(got) != 0 {
		t.Fatalf("expected 0 findings when baselined, got %+v", got)
	}
}

func TestCheckUnusedHelpers(t *testing.T) {
	cfg := DefaultConfig()
	sf := mustParseSF(t, "h/h.go", `package h

func init() {}
func main() { usedHelper() }
func Exported() {}
func usedHelper() {}

// pare: ignore hygiene/unused-helper -- kept for build tag
func unusedHelper() {}
`)
	sfTest := mustParseSF(t, "h/h_test.go", `package h
func testHelper() {}
`)

	findings := CheckUnusedHelpers([]SourceFile{sf, sfTest}, cfg, nil)
	if len(findings) != 1 || findings[0].RuleID != RuleUnusedHelper || findings[0].Severity != SeverityWeakWarning {
		t.Fatalf("expected 1 WeakWarning unused helper finding, got %+v", findings)
	}

	base := &Baseline{Entries: []BaselineEntry{
		{RuleID: RuleUnusedHelper, File: "h/h.go", Fingerprint: "h/h.go:hygiene/unused-helper:unusedHelper"},
	}}
	if got := CheckUnusedHelpers([]SourceFile{sf, sfTest}, cfg, base); len(got) != 0 {
		t.Fatalf("expected 0 findings when baselined, got %+v", got)
	}

	// File-level wildcard suppression (`// pare: file-ignore hygiene/* -- ...`)
	sfWild := mustParseSF(t, "w/w.go", `package w
// pare: file-ignore hygiene/* -- legacy helpers

func a() {}
func b() {}
`)
	wildFindings := CheckUnusedHelpers([]SourceFile{sfWild}, cfg, nil)
	if len(wildFindings) != 2 || wildFindings[0].Severity != SeverityWeakWarning || wildFindings[1].Severity != SeverityWeakWarning {
		t.Fatalf("expected file-ignore wildcard to downgrade both helpers, got %+v", wildFindings)
	}
}

func TestCheckComplexityAndNesting(t *testing.T) {
	cfg := DefaultConfig()
	sf := mustParseSF(t, "c/c.go", `package c

var v = 1

func simple() int { return 1 }

func complexAndDeep(xs []int, a, b bool) int {
	for i := 0; i < len(xs); i++ {
		for _, x := range xs {
			if a && (b || x > 0) {
				switch x {
				case 1:
					return 1
				default:
					return 0
				}
			}
			if b {
				return 2
			}
		}
	}
	return 0
}
`)
	findings := CheckComplexityAndNesting(sf, 4, 2, cfg, nil)
	if len(findings) != 2 {
		t.Fatalf("expected 2 findings (complexity + nesting), got %+v", findings)
	}
	if findings[0].RuleID != RuleComplexity || findings[1].RuleID != RuleNesting {
		t.Fatalf("unexpected rule IDs: %+v", findings)
	}

	// Baseline silences both
	base := &Baseline{Entries: []BaselineEntry{
		{RuleID: RuleComplexity, File: "c/c.go", Fingerprint: "c/c.go:hygiene/max-complexity:complexAndDeep"},
		{RuleID: RuleNesting, File: "c/c.go", Fingerprint: "c/c.go:hygiene/max-nesting:complexAndDeep"},
	}}
	if got := CheckComplexityAndNesting(sf, 4, 2, cfg, base); len(got) != 0 {
		t.Fatalf("expected 0 findings when baselined, got %+v", got)
	}
}

func TestCheckTestHygiene(t *testing.T) {
	cfg := DefaultConfig()

	// Non-test file is skipped
	nonTest := mustParseSF(t, "pkg/foo.go", "package pkg\nfunc TestFake() {}\n")
	if got := CheckTestHygiene(nonTest, cfg, nil); len(got) != 0 {
		t.Fatalf("expected 0 findings for non-test file, got %+v", got)
	}

	testSrc := `package pkg

import "testing"

func helper() {}

func TestClean(t *testing.T) {
	x := 1
	_ = x
	a, b := 1, 2
	_, _ = a, b
	t.Run("ok", func(t *testing.T) {
		if x != 1 {
			t.Fatal("bad")
		}
	})
	t.Run(dynamicName(), func(t *testing.T) {
		if f() != g() {
			t.Error("diff")
		}
	})
	plainCall()
	plainCall(1, 2)
	cmd.Run("x", func() {})
	t.Run("fnvar", subFn)
	v, _ := m[x]
	_ = v
	if ok {
		t.Log()
	}
}

func TestEmpty(t *testing.T) {}

func TestSkip(t *testing.T) {
	var ch chan int
	<-ch
	x := 1
	_ = x
	plainCall()
	t.Skip("wip")
}

func TestNoAssertHelperAndNonT(t *testing.T) {
	t.Helper()
	_ = cmd.Run()
}

func TestNoAssertUnamedParam(*testing.T) {
	x := 1
	_ = x
}

func TestNoAssertNoParam(x int) {
	_ = x
}

func TestTautologiesAndDeadAssert(t *testing.T) {
	x := 1
	if false {
		t.Fatal("unreachable")
	}
	if true {
		_ = x
	}
	if 1 == 1 {
		_ = x
	}
	if true == false {
		_ = x
	}
	if x != x {
		_ = x
	}
}

func TestSubtestEmptyAndNoAssert(t *testing.T) {
	t.Run("empty", func(t *testing.T) {})
	t.Run("noassert", func(t *testing.T) {
		x := 1
		_ = x
	})
}

func TestDupAndIgnored(t *testing.T) {
	t.Run("same", func(t *testing.T) { t.Error("e") })
	t.Run("same", func(t *testing.T) { t.Error("e") })
	_ = plainCall()
	res, _ := plainCall()
	_ = res
	err := plainCall()
	if err != nil {
		_ = err
	}
}
`
	sf := mustParseSF(t, "pkg/foo_test.go", testSrc)
	findings := CheckTestHygiene(sf, cfg, nil)
	gotRules := map[string]int{}
	for _, f := range findings {
		gotRules[f.RuleID]++
	}
	wantMin := map[string]int{
		RuleTestEmpty:             2, // TestEmpty + empty subtest
		RuleTestUnconditionalSkip: 1,
		RuleTestNoAssertion:       5, // HelperAndNonT, UnamedParam, NoParam, DeadAssert, SubtestEmptyAndNoAssert + subtest
		RuleTestTautological:      4, // false, true, 1==1, x!=x
		RuleTestDuplicateSubtest:  1,
		RuleTestIgnoredError:      4, // _ = cmd.Run(), _ = plainCall(), res, _ := plainCall(), _ = err
	}
	for r, minCount := range wantMin {
		if gotRules[r] < minCount {
			t.Fatalf("expected >= %d findings for %s, got %d (all: %+v)", minCount, r, gotRules[r], findings)
		}
	}

	// Baseline silences all 5 findings
	var entries []BaselineEntry
	for _, f := range findings {
		entries = append(entries, BaselineEntry{
			RuleID:      f.RuleID,
			File:        f.File,
			Fingerprint: f.Fingerprint,
		})
	}
	if got := CheckTestHygiene(sf, cfg, &Baseline{Entries: entries}); len(got) != 0 {
		t.Fatalf("expected 0 findings when all baselined, got %+v", got)
	}
}
