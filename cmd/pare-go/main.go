package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pare-dev/pare-go/internal/check"
	"github.com/pare-dev/pare-go/skills"
)

const version = "0.1.0"

var exitFunc = os.Exit

type multiFlag []string

func (m *multiFlag) String() string { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error {
	*m = append(*m, v)
	return nil
}

func main() {
	exitFunc(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: pare-go <check|map|affected|baseline|skill|--version>")
		return 2
	}
	switch args[0] {
	case "--version", "-V":
		fmt.Fprintf(stdout, "pare-go %s\n", version)
		return 0
	case "check":
		return runCheck(args[1:], stdout, stderr)
	case "skill":
		return runSkill(args[1:], stdout, stderr)
	case "map":
		return runMap(args[1:], stdout, stderr)
	case "affected":
		return runAffected(args[1:], stdout, stderr)
	case "baseline":
		return runBaseline(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown command %q\n", args[0])
		return 2
	}
}

func loadCLIConfig(root, configPath string) (check.Config, error) {
	if configPath != "" {
		return check.LoadConfig(configPath)
	}
	if discovered := check.DiscoverConfig(root); discovered != "" {
		return check.LoadConfig(discovered)
	}
	return check.DefaultConfig(), nil
}

func runSkill(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "install" {
		fmt.Fprintln(stderr, "usage: pare-go skill install [--dest <path>] [--dry-run]")
		return 2
	}
	fs := flag.NewFlagSet("skill install", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dest := fs.String("dest", "", "destination directory or SKILL.md path")
	dryRun := fs.Bool("dry-run", false, "print destination without writing")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	installed, err := skills.Install(*dest, *dryRun)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	action := "installed"
	if *dryRun {
		action = "would install"
	}
	fmt.Fprintf(stdout, "pare-go: %s %s\n", action, installed)
	return 0
}

func runCheck(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "repository root directory")
	configPath := fs.String("config", "", "path to pare.toml")
	covPath := fs.String("coverage", "", "path to coverage.json")
	covOnly := fs.Bool("coverage-only", false, "only evaluate coverage floor")
	lineFloor := fs.Float64("line-floor", -1, "override line coverage floor (0..100)")
	branchFloor := fs.Float64("branch-floor", -1, "override branch coverage floor (0..100)")
	showMissing := fs.Bool("show-missing", false, "include per-file missing lines and branches in coverage failures")
	format := fs.String("format", "json", "output format: text|json|sarif")
	failOnWarn := fs.Bool("fail-on-warn", false, "exit 1 on strong warnings")
	preset := fs.String("preset", "", "preset override: default|strict")
	strict := fs.Bool("strict", false, "shorthand for --preset strict")
	forbidInline := fs.Bool("forbid-inline", false, "forbid inline suppressions")
	noBaseline := fs.Bool("no-baseline", false, "ignore .pare-baseline.json")
	var selectPats, ignorePats multiFlag
	fs.Var(&selectPats, "select", "rule glob pattern(s) to select")
	fs.Var(&ignorePats, "ignore", "rule glob pattern(s) to ignore")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	targetRoot := *root
	if fs.NArg() > 0 && targetRoot == "." {
		targetRoot = fs.Arg(0)
	}

	cfg, err := loadCLIConfig(targetRoot, *configPath)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	applyCheckOverrides(&cfg, *forbidInline, *noBaseline, *showMissing, *lineFloor, *branchFloor)

	var rep check.Report
	if *covOnly {
		findings, summary, covErr := check.CheckCoverageWithSummary(targetRoot, *covPath, cfg, nil)
		err = covErr
		rep = check.BuildReport(version, findings)
		rep.CoverageSummary = summary
	} else {
		rep, err = check.Run(targetRoot, version, cfg, *covPath)
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}

	isStrict := *strict || *preset == "strict" || cfg.Project.Preset == "strict"
	rep = check.FilterReport(rep, selectPats, ignorePats, isStrict)
	if code := writeCheckReport(*format, rep, stdout, stderr); code != 0 {
		return code
	}
	if rep.Summary.Errors > 0 || (*failOnWarn && rep.Summary.StrongWarnings > 0) {
		return 1
	}
	return 0
}

func applyCheckOverrides(cfg *check.Config, forbidInline, noBaseline, showMissing bool, lineFloor, branchFloor float64) {
	if forbidInline {
		cfg.Governance.ForbidInlineSuppressions = true
	}
	if noBaseline {
		cfg.Project.Baseline = ""
	}
	if showMissing {
		cfg.Thresholds.ShowMissing = true
	}
	if lineFloor >= 0 {
		cfg.Thresholds.LineFloor = lineFloor
	}
	if branchFloor >= 0 {
		cfg.Thresholds.BranchFloor = branchFloor
	}
}

func writeCheckReport(format string, rep check.Report, stdout, stderr io.Writer) int {
	var encErr error
	switch format {
	case "json":
		encErr = check.EncodeReport(stdout, rep)
	case "text":
		encErr = check.EncodeText(stdout, rep)
	case "sarif":
		encErr = check.EncodeSARIF(stdout, rep)
	default:
		fmt.Fprintf(stderr, "unknown format %q\n", format)
		return 2
	}
	if encErr != nil {
		fmt.Fprintf(stderr, "error: %v\n", encErr)
		return 2
	}
	return 0
}

func runMap(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("map", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "repository root directory")
	configPath := fs.String("config", "", "path to pare.toml")
	format := fs.String("format", "json", "output format: json|text")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg, err := loadCLIConfig(*root, *configPath)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	modMap, err := check.BuildMap(*root, cfg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	if *format == "text" {
		pkgs := make([]string, 0, len(modMap))
		for k := range modMap {
			pkgs = append(pkgs, k)
		}
		sort.Strings(pkgs)
		for _, p := range pkgs {
			fmt.Fprintf(stdout, "%s: %s\n", p, strings.Join(modMap[p], ", "))
		}
		return 0
	}
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(modMap)
	return 0
}

func runAffected(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("affected", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "repository root directory")
	configPath := fs.String("config", "", "path to pare.toml")
	if err := fs.Parse(args); err != nil || fs.NArg() == 0 {
		fmt.Fprintln(stderr, "usage: pare-go affected [--root <dir>] <files...>")
		return 2
	}
	cfg, err := loadCLIConfig(*root, *configPath)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	tests, err := check.AffectedTests(*root, fs.Args(), cfg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	for _, t := range tests {
		fmt.Fprintln(stdout, t)
	}
	return 0
}

func runBaseline(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("baseline", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "repository root directory")
	configPath := fs.String("config", "", "path to pare.toml")
	outPath := fs.String("output", "", "output baseline path")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg, err := loadCLIConfig(*root, *configPath)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	rep, err := check.Run(*root, version, cfg, "")
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	dest := *outPath
	if dest == "" {
		dest = filepath.Join(*root, cfg.Project.Baseline)
	}
	count, err := check.SaveBaseline(dest, rep)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	fmt.Fprintf(stdout, "pare-go: wrote %d baseline entry(ies) to %s\n", count, dest)
	return 0
}
