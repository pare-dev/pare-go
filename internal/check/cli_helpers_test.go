package check

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) {
	return 0, errors.New("write error")
}

type failAfterWriter struct {
	remaining int
}

func (f *failAfterWriter) Write(p []byte) (int, error) {
	if f.remaining <= 0 {
		return 0, errors.New("write error")
	}
	f.remaining--
	return len(p), nil
}

func TestEncodeTextSARIFAndFilterReport(t *testing.T) {
	rep := BuildReport("0.1.0", []Finding{
		{RuleID: RuleUnusedHelper, File: "a.go", Line: 2, Severity: SeverityError, Message: "unused", Fingerprint: "fp1"},
		{RuleID: RuleGeneratedCode, File: "b.go", Line: 1, Severity: SeverityStrongWarning, Suppressed: true, Message: "gen", Fingerprint: "fp2"},
		{RuleID: RuleDuplicateFunc, File: "c.go", Line: 5, Severity: SeverityWeakWarning, Suppressed: true, Reason: "ok", Message: "dup", Fingerprint: "fp3"},
		{RuleID: RuleImportBudget, File: "d.go", Line: 1, Severity: SeverityWeakWarning, Suppressed: false, Message: "budget", Fingerprint: "fp4"},
	})
	rep.CoverageSummary = &CoverageSummary{
		Files: []FileCoverageSummary{
			{File: "a.go", LinesCovered: 10, LinesTotal: 10, LinePercent: 100, BranchesCovered: 2, BranchesTotal: 2, BranchPercent: 100, UncoveredLines: []int{}},
			{File: "b.go", LinesCovered: 8, LinesTotal: 10, LinePercent: 80, BranchesCovered: 1, BranchesTotal: 2, BranchPercent: 50, UncoveredLines: []int{9, 10}},
		},
		LinesCovered: 18, LinesTotal: 20, LinePercent: 90,
		BranchesCovered: 3, BranchesTotal: 4, BranchPercent: 75,
	}

	var txt bytes.Buffer
	if err := EncodeText(&txt, rep); err != nil {
		t.Fatalf("EncodeText failed: %v", err)
	}
	if !strings.Contains(txt.String(), "Coverage summary:") ||
		!strings.Contains(txt.String(), "b.go: lines 8/10 (80.0%), branches 1/2 (50.0%) | uncovered lines: 9, 10") ||
		!strings.Contains(txt.String(), "TOTAL: lines 18/20 (90.0%), branches 3/4 (75.0%)") {
		t.Fatalf("unexpected text output: %q", txt.String())
	}
	if err := EncodeText(failWriter{}, rep); err == nil {
		t.Fatalf("expected EncodeText error on failWriter")
	}
	// Cover write errors inside writeCoverageSummaryText (header and file line)
	if err := EncodeText(&failAfterWriter{remaining: 4}, rep); err == nil {
		t.Fatalf("expected EncodeText error on coverage header write")
	}
	if err := EncodeText(&failAfterWriter{remaining: 5}, rep); err == nil {
		t.Fatalf("expected EncodeText error on coverage file line write")
	}

	var sarif bytes.Buffer
	if err := EncodeSARIF(&sarif, rep); err != nil {
		t.Fatalf("EncodeSARIF failed: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(sarif.Bytes(), &parsed); err != nil || parsed["version"] != "2.1.0" {
		t.Fatalf("invalid SARIF output: %v (%s)", err, sarif.String())
	}

	// FilterReport: select, ignore, strict
	filtered := FilterReport(rep, []string{"hygiene/*", "dedup/*"}, []string{"hygiene/unused-helper"}, false)
	if len(filtered.Diagnostics) != 2 || filtered.Summary.StrongWarnings != 1 || filtered.Summary.WeakWarnings != 1 {
		t.Fatalf("unexpected filtered report: %+v", filtered)
	}
	unfiltered := FilterReport(rep, nil, nil, false)
	if unfiltered.Summary.WeakWarnings != 2 || unfiltered.Summary.SuppressedReasoned != 1 {
		t.Fatalf("unexpected unfiltered summary: %+v", unfiltered.Summary)
	}
	strictRep := FilterReport(filtered, nil, nil, true)
	if strictRep.Summary.Errors != 1 || strictRep.Summary.StrongWarnings != 0 {
		t.Fatalf("expected strict mode to escalate warning to error: %+v", strictRep.Summary)
	}
}

func TestSaveBaselineBuildMapAndAffectedTests(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "a"), 0o755); err != nil {
		t.Fatalf("mkdir a: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "b"), 0o755); err != nil {
		t.Fatalf("mkdir b: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "a", "a.go"), []byte("package a\nimport \"fmt\"\nvar _ = fmt.Sprint\n"), 0o600); err != nil {
		t.Fatalf("write a.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "a", "a_test.go"), []byte("package a\nimport \"testing\"\nfunc TestA(t *testing.T) { t.Log() }\n"), 0o600); err != nil {
		t.Fatalf("write a_test.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "b", "b_test.go"), []byte("package b\nimport (\n\"a\"\n\"testing\"\n)\nvar _ = a.X\nfunc TestB(t *testing.T) { t.Log() }\n"), 0o600); err != nil {
		t.Fatalf("write b_test.go: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "c"), 0o755); err != nil {
		t.Fatalf("mkdir c: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "c", "c_test.go"), []byte("package c\nimport \"testing\"\nfunc TestC(t *testing.T) { t.Log() }\n"), 0o600); err != nil {
		t.Fatalf("write c_test.go: %v", err)
	}

	// BuildMap
	m, err := BuildMap(root, DefaultConfig())
	if err != nil || len(m["a"]) != 2 {
		t.Fatalf("unexpected BuildMap: (%+v, %v)", m, err)
	}
	if _, err := BuildMap(filepath.Join(root, "missing"), DefaultConfig()); err == nil {
		t.Fatalf("expected BuildMap error for missing root")
	}

	// AffectedTests
	aff, err := AffectedTests(root, []string{"a/a.go"}, DefaultConfig())
	if err != nil || len(aff) != 2 || aff[0] != "a/a_test.go" || aff[1] != "b/b_test.go" {
		t.Fatalf("unexpected AffectedTests: (%v, %v)", aff, err)
	}
	if _, err := AffectedTests(filepath.Join(root, "missing"), []string{"a/a.go"}, DefaultConfig()); err == nil {
		t.Fatalf("expected AffectedTests error for missing root")
	}

	// Parse error paths in BuildMap and AffectedTests
	badFile := filepath.Join(root, "a", "bad.go")
	if err := os.WriteFile(badFile, []byte("package a\nfunc broken("), 0o600); err != nil {
		t.Fatalf("write bad.go: %v", err)
	}
	if _, err := BuildMap(root, DefaultConfig()); err == nil {
		t.Fatalf("expected BuildMap parse error")
	}
	if _, err := AffectedTests(root, []string{"a/a.go"}, DefaultConfig()); err == nil {
		t.Fatalf("expected AffectedTests parse error")
	}
	if err := os.Remove(badFile); err != nil {
		t.Fatalf("remove bad.go: %v", err)
	}

	// readFile error paths
	origRead := readFile
	readFile = func(string) ([]byte, error) { return nil, os.ErrPermission }
	if _, err := BuildMap(root, DefaultConfig()); err == nil {
		t.Fatalf("expected BuildMap read error")
	}
	if _, err := AffectedTests(root, []string{"a/a.go"}, DefaultConfig()); err == nil {
		t.Fatalf("expected AffectedTests read error")
	}
	readFile = origRead

	// SaveBaseline
	rep := BuildReport("0.1.0", []Finding{{RuleID: RuleUnusedHelper, File: "a/a.go", Line: 1, Severity: SeverityError, Message: "m", Fingerprint: "fp"}})
	baseOut := filepath.Join(root, ".pare-baseline.json")
	if n, err := SaveBaseline(baseOut, rep); err != nil || n != 1 {
		t.Fatalf("SaveBaseline failed: (%d, %v)", n, err)
	}
	if _, err := SaveBaseline(root, rep); err == nil {
		t.Fatalf("expected SaveBaseline error writing to directory")
	}
}
