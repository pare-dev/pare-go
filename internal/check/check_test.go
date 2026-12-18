package check

import (
	"errors"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type errReader struct{}

func (errReader) Read([]byte) (int, error) {
	return 0, errors.New("read failed")
}

func TestConfigParseAndLoad(t *testing.T) {
	tomlData := `
# pare.toml configuration
version = 1

[project]
preset = "strict" # inline comment
include = ["cmd", "internal"]
baseline = "custom-baseline.json"
exclude = ["vendor/", "testdata/*.go", "gen#1"]

[governance]
inline_config = "forbid"
forbid_inline_suppressions = true
require_suppression_reason = true

[rules.dag]
import-cycle = "error"
import-budget = "warn"
max_transitive_imports = 20

[budgets]
max_fan_out = 12

[rules.dedup]
similar-signature = "warn"

[rules.hygiene]
assertionless-test = "error"
generated-code = "warn"

[rules.coverage]
project-floor = "error"
file-floor = "warn"
project_min = 90.5
file_min = 85.0
groups = { "internal/*" = 90.0 }

[rules.coverage.groups]
"cmd/*" = 70.0

[thresholds]
branch_floor = 85.0

[rules.coverage.env]
"runtime.GOOS" = "linux"
`
	cfg, err := ParseConfig(strings.NewReader(tomlData))
	if err != nil {
		t.Fatalf("ParseConfig failed: %v", err)
	}
	if cfg.Version != 1 || cfg.Project.Preset != "strict" || cfg.Project.Baseline != "custom-baseline.json" {
		t.Fatalf("unexpected project config: %+v", cfg.Project)
	}
	if len(cfg.Project.Exclude) != 3 || cfg.Project.Exclude[2] != "gen#1" {
		t.Fatalf("unexpected excludes: %+v", cfg.Project.Exclude)
	}
	if cfg.Governance.InlineConfig != "forbid" || !cfg.Governance.RequireSuppressionReason || !cfg.Governance.ForbidInlineSuppressions {
		t.Fatalf("unexpected governance: %+v", cfg.Governance)
	}
	if cfg.CoverageEnv["runtime.GOOS"] != "linux" {
		t.Fatalf("unexpected coverage env: %+v", cfg.CoverageEnv)
	}
	if cfg.Budgets.MaxImports != 20 || cfg.Budgets.MaxFanOut != 12 {
		t.Fatalf("unexpected budgets: %+v", cfg.Budgets)
	}
	if cfg.Thresholds.LineFloor != 90.5 || cfg.Thresholds.BranchFloor != 85.0 || cfg.Thresholds.FileMin != 85.0 || len(cfg.Thresholds.Groups) != 2 {
		t.Fatalf("unexpected thresholds: %+v", cfg.Thresholds)
	}
	if _, err := ParseConfig(strings.NewReader("[rules.coverage]\ngroups = {}\n")); err != nil {
		t.Fatalf("expected empty groups inline table to parse: %v", err)
	}

	// Empty array
	emptyArrCfg, err := ParseConfig(strings.NewReader("[project]\nexclude = []\n"))
	if err != nil || len(emptyArrCfg.Project.Exclude) != 0 {
		t.Fatalf("expected empty exclude slice, got (%v, %v)", emptyArrCfg.Project.Exclude, err)
	}

	// LoadConfig from disk
	tmp := filepath.Join(t.TempDir(), "pare.toml")
	if err := os.WriteFile(tmp, []byte(tomlData), 0o600); err != nil {
		t.Fatalf("write temp config: %v", err)
	}
	loaded, err := LoadConfig(tmp)
	if err != nil || loaded.Project.Preset != "strict" {
		t.Fatalf("LoadConfig failed: (%+v, %v)", loaded, err)
	}
	if _, err := LoadConfig(filepath.Join(t.TempDir(), "missing.toml")); err == nil {
		t.Fatalf("expected error for missing config file")
	}
}

func TestConfigParseErrors(t *testing.T) {
	cases := []struct {
		name string
		toml string
	}{
		{"missing equals", "not_a_kv_line\n"},
		{"invalid version", "version = abc\n"},
		{"invalid preset string", "[project]\npreset = unquoted\n"},
		{"invalid include array", "[project]\ninclude = \"bad\"\n"},
		{"invalid baseline string", "[project]\nbaseline = unquoted\n"},
		{"invalid exclude not array", "[project]\nexclude = \"vendor\"\n"},
		{"invalid exclude element", "[project]\nexclude = [unquoted]\n"},
		{"invalid inline_config", "[governance]\ninline_config = 123\n"},
		{"invalid forbid_inline_suppressions", "[governance]\nforbid_inline_suppressions = maybe\n"},
		{"invalid require_suppression_reason", "[governance]\nrequire_suppression_reason = maybe\n"},
		{"invalid max_imports", "[budgets]\nmax_imports = nope\n"},
		{"invalid max_fan_out", "[budgets]\nmax_fan_out = nope\n"},
		{"invalid line_floor", "[thresholds]\nline_floor = nope\n"},
		{"out of range line_floor", "[thresholds]\nline_floor = 101\n"},
		{"invalid branch_floor", "[thresholds]\nbranch_floor = -1\n"},
		{"invalid file_min", "[rules.coverage]\nfile_min = 120\n"},
		{"invalid groups not table", "[rules.coverage]\ngroups = []\n"},
		{"invalid groups missing eq", "[rules.coverage]\ngroups = { bad }\n"},
		{"invalid groups floor", "[rules.coverage]\ngroups = { core = 150 }\n"},
		{"invalid groups section floor", "[rules.coverage.groups]\ncore = -5\n"},
		{"invalid rule level", "[rules.dag]\nimport-cycle = 123\n"},
		{"invalid coverage env val", "[rules.coverage.env]\n\"GOOS\" = 123\n"},
		{"unknown key", "[project]\nunknown_key = \"x\"\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseConfig(strings.NewReader(tc.toml)); err == nil {
				t.Fatalf("expected error for %q, got nil", tc.name)
			}
		})
	}
	if _, err := ParseConfig(errReader{}); err == nil {
		t.Fatalf("expected scanner error from errReader")
	}

	// VCS root and upward config discovery
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	sub := filepath.Join(repo, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("mkdir sub: %v", err)
	}
	subFile := filepath.Join(sub, "f.go")
	if err := os.WriteFile(subFile, []byte("package b\n"), 0o600); err != nil {
		t.Fatalf("write subFile: %v", err)
	}
	if got := FindVCSRoot(subFile); got != repo {
		t.Fatalf("FindVCSRoot = %q, want %q", got, repo)
	}
	if got := DiscoverConfig(subFile); got != "" {
		t.Fatalf("expected empty DiscoverConfig without pare.toml, got %q", got)
	}
	cfgFile := filepath.Join(repo, "pare.toml")
	if err := os.WriteFile(cfgFile, []byte("version = 1\n"), 0o600); err != nil {
		t.Fatalf("write pare.toml: %v", err)
	}
	if got := DiscoverConfig(subFile); got != cfgFile {
		t.Fatalf("DiscoverConfig = %q, want %q", got, cfgFile)
	}
	// No .git ancestor falls back to start dir
	noGit := t.TempDir()
	if got := FindVCSRoot(noGit); got != noGit {
		t.Fatalf("FindVCSRoot(noGit) = %q, want %q", got, noGit)
	}
}

func TestFilterAndCollectGoFiles(t *testing.T) {
	root := t.TempDir()
	filesToCreate := []string{
		"main.go",
		"pkg/util.go",
		"pkg/skip_me.go",
		"vendor/dep.go",
		".git/ignored.go",
		"templates/index.tmpl",
		"README.md",
		"config.yaml",
		"go.mod",
		"pare.toml",
		".pare-baseline.json",
		"coverage.json",
	}
	for _, rel := range filesToCreate {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(full, []byte("content"), 0o600); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	got, err := CollectGoFiles(root, []string{"vendor/", "pkg/skip_*.go", "*.gen.go"})
	if err != nil {
		t.Fatalf("CollectGoFiles failed: %v", err)
	}
	if len(got) != 2 || got[0] != "main.go" || got[1] != "pkg/util.go" {
		t.Fatalf("unexpected collected files: %v", got)
	}

	// Base-name glob match
	if !IsExcluded("sub/foo.gen.go", []string{"*.gen.go"}) {
		t.Fatalf("expected base-name glob match")
	}

	// Missing root returns error
	if _, err := CollectGoFiles(filepath.Join(root, "does-not-exist"), nil); err == nil {
		t.Fatalf("expected error for nonexistent root")
	}

	// ParseGoFile rejects non-.go files and parses .go files with //go:embed
	fset := token.NewFileSet()
	if _, err := ParseGoFile(fset, "templates/index.tmpl", []byte("{{.Name}}")); err == nil {
		t.Fatalf("expected error for non-.go file")
	}
	embedSrc := []byte("package p\nimport _ \"embed\"\n//go:embed data.txt\nvar data string\n")
	astFile, err := ParseGoFile(fset, "embed.go", embedSrc)
	if err != nil {
		t.Fatalf("ParseGoFile failed: %v", err)
	}
	if !HasEmbedDirective(astFile) {
		t.Fatalf("expected HasEmbedDirective to be true")
	}

	plainFile, err := ParseGoFile(fset, "plain.go", []byte("package p\n// regular comment\nvar x = 1\n"))
	if err != nil {
		t.Fatalf("ParseGoFile plain failed: %v", err)
	}
	if HasEmbedDirective(plainFile) {
		t.Fatalf("expected HasEmbedDirective to be false")
	}
}

func TestSuppressionsAndBaseline(t *testing.T) {
	src := `package p
// pare: ignore dedup/similar-signature -- distinct domain operation
// pare: ignore hygiene/generated-code, dag/cycle
// pare: file-ignore hygiene/* -- file-wide wildcard suppression
// pare: ignore INVALID_RULE_ID
func f() {}
`
	sups := ParseSuppressions([]byte(src))
	if len(sups) != 3 {
		t.Fatalf("expected 3 suppressions, got %d: %+v", len(sups), sups)
	}
	if !sups[2].FileScope || len(sups[2].Rules) != 1 || sups[2].Rules[0] != "hygiene/*" || sups[2].Reason != "file-wide wildcard suppression" {
		t.Fatalf("unexpected file-ignore wildcard suppression: %+v", sups[2])
	}
	if sups[0].Line != 2 || len(sups[0].Rules) != 1 || sups[0].Rules[0] != "dedup/similar-signature" || sups[0].Reason != "distinct domain operation" {
		t.Fatalf("unexpected first suppression: %+v", sups[0])
	}
	if sups[1].Line != 3 || len(sups[1].Rules) != 2 || sups[1].Reason != "" {
		t.Fatalf("unexpected second suppression: %+v", sups[1])
	}

	if SuppressionSeverity("valid reason", true) != SeverityWeakWarning {
		t.Fatalf("reasoned suppression should be WeakWarning")
	}
	if SuppressionSeverity("", false) != SeverityStrongWarning {
		t.Fatalf("unreasoned suppression should be StrongWarning")
	}
	if SuppressionSeverity("", true) != SeverityError {
		t.Fatalf("unreasoned suppression with requireReason should be Error")
	}

	// Baseline parsing, loading, and matching
	var nilBase *Baseline
	if nilBase.Matches("hygiene/generated-code", "gen.go", "fp") {
		t.Fatalf("nil baseline should not match")
	}

	baseJSON := `{"entries":[{"rule_id":"hygiene/generated-code","file":"gen.go","fingerprint":"gen.go:hygiene/generated-code"}]}`
	tmp := filepath.Join(t.TempDir(), ".pare-baseline.json")
	if err := os.WriteFile(tmp, []byte(baseJSON), 0o600); err != nil {
		t.Fatalf("write baseline: %v", err)
	}
	b, err := LoadBaseline(tmp)
	if err != nil {
		t.Fatalf("LoadBaseline failed: %v", err)
	}
	if !b.Matches("hygiene/generated-code", "gen.go", "gen.go:hygiene/generated-code") {
		t.Fatalf("expected baseline match")
	}
	if b.Matches("hygiene/generated-code", "other.go", "other.go:hygiene/generated-code") {
		t.Fatalf("expected non-match for other.go")
	}
	if b.Matches("hygiene/generated-code", "other.go", "gen.go:hygiene/generated-code") {
		t.Fatalf("expected non-match when file differs but fingerprint matches")
	}
	if b.Matches("dag/import-cycle", "gen.go", "gen.go:hygiene/generated-code") {
		t.Fatalf("expected non-match when ruleID differs")
	}

	if _, err := LoadBaseline(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Fatalf("expected error for missing baseline")
	}
	if _, err := ParseBaseline(strings.NewReader("{bad json")); err == nil {
		t.Fatalf("expected error for invalid baseline JSON")
	}
}

func TestGeneratedCodeRule(t *testing.T) {
	// Non-generated file
	if f := CheckGeneratedCode("normal.go", []byte("package p\nfunc f() {}\n"), nil); f != nil {
		t.Fatalf("expected nil for non-generated file, got %+v", f)
	}
	// Empty file (natural EOF without package) and partial generated prefix
	if _, ok := IsGeneratedFile(nil); ok {
		t.Fatalf("expected false for empty input")
	}
	if _, ok := IsGeneratedFile([]byte("// Code generated by tool\npackage p\n")); ok {
		t.Fatalf("expected false without DO NOT EDIT. suffix")
	}

	// Default: Strong Warning
	genSrc := []byte("// Code generated by stringer; DO NOT EDIT.\n\npackage p\n")
	f := CheckGeneratedCode("types_string.go", genSrc, nil)
	if f == nil || f.Severity != SeverityStrongWarning || f.RuleID != RuleGeneratedCode || f.Line != 1 {
		t.Fatalf("expected StrongWarning for generated file, got %+v", f)
	}

	// Unreasoned suppression or unrelated rule -> still Strong Warning
	unreasonedSrc := []byte("// Code generated by mockgen; DO NOT EDIT.\n// pare: ignore hygiene/generated-code\n// pare: ignore dag/cycle -- unrelated\npackage p\n")
	f = CheckGeneratedCode("mock.go", unreasonedSrc, nil)
	if f == nil || f.Severity != SeverityStrongWarning {
		t.Fatalf("expected StrongWarning for unreasoned/unrelated suppression, got %+v", f)
	}

	// Reasoned suppression -> Weak Warning
	reasonedSrc := []byte("// Code generated by protoc; DO NOT EDIT.\n// pare: ignore hygiene/generated-code -- protobuf schema output\npackage p\n")
	f = CheckGeneratedCode("api.pb.go", reasonedSrc, nil)
	if f == nil || f.Severity != SeverityWeakWarning || f.Reason != "protobuf schema output" {
		t.Fatalf("expected WeakWarning with reason, got %+v", f)
	}

	// Explicitly covered by baseline -> silenced (nil)
	base := &Baseline{
		Entries: []BaselineEntry{
			{
				RuleID:      RuleGeneratedCode,
				File:        "types_string.go",
				Fingerprint: "types_string.go:" + RuleGeneratedCode,
			},
		},
	}
	if f := CheckGeneratedCode("types_string.go", genSrc, base); f != nil {
		t.Fatalf("expected nil when baselined, got %+v", f)
	}
}
