package check

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckCoverageIntegration(t *testing.T) {
	root := t.TempDir()
	// File guarded by //go:build windows (masked out on linux)
	winSrc := "//go:build windows\n\npackage p\nfunc winOnly() {}\n"
	// File guarded by //go:build integration (included via meta.build_tags)
	intSrc := "//go:build integration\n\npackage p\nfunc run() {}\n"
	if err := os.WriteFile(filepath.Join(root, "win.go"), []byte(winSrc), 0o600); err != nil {
		t.Fatalf("write win.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "int.go"), []byte(intSrc), 0o600); err != nil {
		t.Fatalf("write int.go: %v", err)
	}

	covJSON := `{
		"meta": {
			"producer": "pare-go-cover",
			"version": "0.1.2",
			"go_version": "go1.27.0",
			"goos": "linux",
			"goarch": "amd64",
			"build_tags": ["integration"]
		},
		"files": {
			"win.go": {
				"executed_lines": [],
				"missing_lines": [4],
				"executed_branches": [],
				"missing_branches": [[4, -4]]
			},
			"int.go": {
				"executed_lines": [4],
				"missing_lines": [],
				"executed_branches": [[4, -4]],
				"missing_branches": []
			}
		}
	}`
	covPath := filepath.Join(root, "coverage.json")
	if err := os.WriteFile(covPath, []byte(covJSON), 0o600); err != nil {
		t.Fatalf("write coverage.json: %v", err)
	}

	cfg := DefaultConfig()
	cfg.Thresholds.LineFloor = 100.0
	cfg.Thresholds.BranchFloor = 100.0

	// Passes because win.go is masked out on linux and int.go is 100% covered
	findings, err := CheckCoverage(root, covPath, cfg, nil)
	if err != nil || len(findings) != 0 {
		t.Fatalf("expected 0 coverage findings, got (%+v, %v)", findings, err)
	}

	// Below floor -> emits line-floor and branch-floor findings
	lowCovJSON := strings.Replace(covJSON, `"missing_lines": []`, `"missing_lines": [5]`, 1)
	lowCovJSON = strings.Replace(lowCovJSON, `"missing_branches": []`, `"missing_branches": [[5, -5]]`, 1)
	lowCovPath := filepath.Join(root, "low.json")
	if err := os.WriteFile(lowCovPath, []byte(lowCovJSON), 0o600); err != nil {
		t.Fatalf("write low.json: %v", err)
	}
	cfg.Thresholds.ShowMissing = true
	findings, err = CheckCoverage(root, lowCovPath, cfg, nil)
	if err != nil || len(findings) != 2 || !strings.Contains(findings[0].Message, "int.go:[5]") || !strings.Contains(findings[1].Message, "int.go:[[5 -5]]") {
		t.Fatalf("expected 2 coverage floor findings with missing details, got (%+v, %v)", findings, err)
	}
	cfg.Thresholds.ShowMissing = false
	if findings2, err := CheckCoverage(root, lowCovPath, cfg, nil); err != nil || len(findings2) != 2 {
		t.Fatalf("expected 2 coverage floor findings without show-missing, got (%+v, %v)", findings2, err)
	}

	// Baseline silences both
	base := &Baseline{Entries: []BaselineEntry{
		{RuleID: RuleCoverageProjectFloor, File: filepath.ToSlash(lowCovPath), Fingerprint: filepath.ToSlash(lowCovPath) + ":" + RuleCoverageProjectFloor},
		{RuleID: RuleCoverageFileFloor, File: filepath.ToSlash(lowCovPath), Fingerprint: filepath.ToSlash(lowCovPath) + ":" + RuleCoverageFileFloor},
	}}
	if findings, err := CheckCoverage(root, lowCovPath, cfg, base); err != nil || len(findings) != 0 {
		t.Fatalf("expected 0 findings when baselined, got (%+v, %v)", findings, err)
	}

	// Error paths: missing coverage file, missing source file, invalid Go source for masking
	if _, err := CheckCoverage(root, filepath.Join(root, "missing.json"), cfg, nil); err == nil {
		t.Fatalf("expected error for missing coverage file")
	}
	if err := os.Remove(filepath.Join(root, "int.go")); err != nil {
		t.Fatalf("remove int.go: %v", err)
	}
	if _, err := CheckCoverage(root, covPath, cfg, nil); err == nil {
		t.Fatalf("expected error for missing source file")
	}
	if err := os.WriteFile(filepath.Join(root, "int.go"), []byte("//go:build (bad\npackage p\n"), 0o600); err != nil {
		t.Fatalf("write malformed int.go: %v", err)
	}
	if _, err := CheckCoverage(root, covPath, cfg, nil); err == nil {
		t.Fatalf("expected error for malformed build constraint")
	}
}

func TestPerFileAndGroupCoverageFloors(t *testing.T) {
	root := t.TempDir()
	for _, rel := range []string{"core/a.go", "cli/b.go", "misc/c.go", "win.go"} {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		src := "package p\nfunc f() {}\n"
		if rel == "win.go" {
			src = "//go:build windows\n\npackage p\nfunc f() {}\n"
		}
		if err := os.WriteFile(full, []byte(src), 0o600); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	// core/a.go = 50% line, cli/b.go = 100%, misc/c.go = 100%, win.go = masked out
	covJSON := `{
		"meta": {"producer":"pare-go-cover","version":"0.1.2","go_version":"go1.27.0","goos":"linux","goarch":"amd64"},
		"files": {
			"core/a.go": {"executed_lines":[2],"missing_lines":[3],"executed_branches":[[2,-2]],"missing_branches":[[3,-3]]},
			"cli/b.go":  {"executed_lines":[2],"missing_lines":[],"executed_branches":[[2,-2]],"missing_branches":[]},
			"misc/c.go": {"executed_lines":[2],"missing_lines":[],"executed_branches":[[2,-2]],"missing_branches":[]},
			"win.go":    {"executed_lines":[],"missing_lines":[4],"executed_branches":[],"missing_branches":[[4,-4]]}
		}
	}`
	covPath := filepath.Join(root, "coverage.json")
	if err := os.WriteFile(covPath, []byte(covJSON), 0o600); err != nil {
		t.Fatalf("write coverage.json: %v", err)
	}

	// 1. Groups precedence over global floor (core/* requires 90%, misc/c.go falls back to global 50%)
	cfg := DefaultConfig()
	cfg.Thresholds.LineFloor = 50.0
	cfg.Thresholds.BranchFloor = 50.0
	cfg.Thresholds.Groups = []GroupFloor{{Pattern: "core/*", LineFloor: 90.0, BranchFloor: 90.0}}
	cfg.Thresholds.ShowMissing = true

	findings, err := CheckCoverage(root, covPath, cfg, nil)
	if err != nil || len(findings) != 1 || findings[0].RuleID != RuleCoverageFileFloor || findings[0].File != "core/a.go" || !strings.Contains(findings[0].Message, "missing lines=[3]") {
		t.Fatalf("expected 1 group floor finding with missing details, got (%+v, %v)", findings, err)
	}

	// 1b. Same failure with ShowMissing = false and with baseline silencing
	cfg.Thresholds.ShowMissing = false
	if findingsNoShow, err := CheckCoverage(root, covPath, cfg, nil); err != nil || len(findingsNoShow) != 1 || strings.Contains(findingsNoShow[0].Message, "missing lines=") {
		t.Fatalf("expected 1 group floor finding without missing details, got (%+v, %v)", findingsNoShow, err)
	}
	base := &Baseline{Entries: []BaselineEntry{
		{RuleID: RuleCoverageFileFloor, File: "core/a.go", Fingerprint: "core/a.go:" + RuleCoverageFileFloor},
	}}
	if baselined, err := CheckCoverage(root, covPath, cfg, base); err != nil || len(baselined) != 0 {
		t.Fatalf("expected baselined file-floor finding to be silenced, got (%+v, %v)", baselined, err)
	}

	// 2. file_min overrides groups (file_min = 40% passes all files even though group is 90%)
	cfg.Thresholds.FileMin = 40.0
	if findings, err := CheckCoverage(root, covPath, cfg, nil); err != nil || len(findings) != 0 {
		t.Fatalf("expected file_min=40%% to override group=90%% and pass, got (%+v, %v)", findings, err)
	}
}

func TestBuildAndEncodeReport(t *testing.T) {
	findings := []Finding{
		{RuleID: "hygiene/unused-helper", File: "b.go", Line: 10, Severity: SeverityError, Message: "m2", Fingerprint: "fp1"},
		{RuleID: "dag/import-budget", File: "a.go", Line: 0, Severity: SeverityStrongWarning, Suppressed: true, Message: "m1", Fingerprint: "fp2"},
		{RuleID: "dag/import-budget", File: "a.go", Line: 1, Severity: SeverityWeakWarning, Suppressed: true, Message: "m0", Reason: "legacy", Fingerprint: "fp3"},
		{RuleID: "dag/import-budget", File: "a.go", Line: 1, Severity: SeverityWeakWarning, Suppressed: true, Message: "m1", Reason: "legacy2", Fingerprint: "fp3b"},
		{RuleID: "hygiene/generated-code", File: "a.go", Line: 1, Severity: SeverityStrongWarning, Suppressed: false, Message: "gen", Fingerprint: "fp4"},
		{RuleID: "hygiene/generated-code", File: "a.go", Line: 2, Severity: SeverityWeakWarning, Suppressed: false, Message: "gen2", Reason: "proto", Fingerprint: "fp5"},
	}

	rep := BuildReport("0.1.0", findings)
	if rep.SchemaVersion != "0.1" || rep.Tool != "pare-go" || rep.ToolVersion != "0.1.0" || rep.SpecRef != "v0.1" {
		t.Fatalf("unexpected report header: %+v", rep)
	}
	if rep.Summary.Errors != 1 || rep.Summary.StrongWarnings != 2 || rep.Summary.WeakWarnings != 3 ||
		rep.Summary.SuppressedUnreasoned != 1 || rep.Summary.SuppressedReasoned != 2 {
		t.Fatalf("unexpected summary: %+v", rep.Summary)
	}
	if len(rep.Diagnostics) != 6 {
		t.Fatalf("expected 6 diagnostics, got %d", len(rep.Diagnostics))
	}
	if !strings.HasPrefix(rep.Diagnostics[0].Fingerprint, "sha256:") || len(rep.Diagnostics[0].Fingerprint) != 7+64 {
		t.Fatalf("invalid sha256 fingerprint: %q", rep.Diagnostics[0].Fingerprint)
	}
	if rep.Diagnostics[0].Line < 1 || rep.Diagnostics[0].Col != 1 {
		t.Fatalf("expected 1-based line and col, got %+v", rep.Diagnostics[0])
	}

	var buf bytes.Buffer
	if err := EncodeReport(&buf, rep); err != nil {
		t.Fatalf("EncodeReport failed: %v", err)
	}
	var decoded Report
	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
		t.Fatalf("unmarshal encoded report: %v", err)
	}
	if len(decoded.Diagnostics) != 6 {
		t.Fatalf("round-trip diagnostics mismatch: %d", len(decoded.Diagnostics))
	}
}

func TestRunPipeline(t *testing.T) {
	root := t.TempDir()
	// Generated file + valid baseline + auto-detected coverage.json
	if err := os.WriteFile(filepath.Join(root, "gen.go"), []byte("// Code generated by x; DO NOT EDIT.\npackage p\nfunc Exported() {}\n"), 0o600); err != nil {
		t.Fatalf("write gen.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, ".pare-baseline.json"), []byte(`{"entries":[]}`), 0o600); err != nil {
		t.Fatalf("write baseline: %v", err)
	}
	covJSON := `{"meta":{"producer":"pare-go-cover","version":"0.1.2","go_version":"go1.27.0","goos":"linux","goarch":"amd64"},"files":{"gen.go":{"executed_lines":[3],"missing_lines":[],"executed_branches":[],"missing_branches":[]}}}`
	if err := os.WriteFile(filepath.Join(root, "coverage.json"), []byte(covJSON), 0o600); err != nil {
		t.Fatalf("write coverage.json: %v", err)
	}

	rep, err := Run(root, "0.1.0", DefaultConfig(), "")
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if rep.Summary.StrongWarnings != 1 || rep.Summary.Errors != 0 {
		t.Fatalf("expected 1 strong warning (generated file) and 0 errors, got %+v", rep.Summary)
	}

	// Error paths: invalid baseline, missing root, unparseable Go file, bad coverage file
	if err := os.WriteFile(filepath.Join(root, ".pare-baseline.json"), []byte("{bad"), 0o600); err != nil {
		t.Fatalf("write bad baseline: %v", err)
	}
	if _, err := Run(root, "0.1.0", DefaultConfig(), ""); err == nil {
		t.Fatalf("expected baseline error")
	}
	if err := os.Remove(filepath.Join(root, ".pare-baseline.json")); err != nil {
		t.Fatalf("remove baseline: %v", err)
	}

	if _, err := Run(filepath.Join(root, "missing"), "0.1.0", DefaultConfig(), ""); err == nil {
		t.Fatalf("expected collect error for missing root")
	}

	if err := os.WriteFile(filepath.Join(root, "bad.go"), []byte("package p\nfunc broken("), 0o600); err != nil {
		t.Fatalf("write bad.go: %v", err)
	}
	if _, err := Run(root, "0.1.0", DefaultConfig(), ""); err == nil {
		t.Fatalf("expected parse error for bad.go")
	}
	if err := os.Remove(filepath.Join(root, "bad.go")); err != nil {
		t.Fatalf("remove bad.go: %v", err)
	}

	if _, err := Run(root, "0.1.0", DefaultConfig(), filepath.Join(root, "no-cov.json")); err == nil {
		t.Fatalf("expected coverage error")
	}

	origRead := readFile
	readFile = func(string) ([]byte, error) { return nil, os.ErrPermission }
	defer func() { readFile = origRead }()
	if _, err := Run(root, "0.1.0", DefaultConfig(), ""); err == nil {
		t.Fatalf("expected readFile error")
	}
}
