package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/pare-dev/pare-go/internal/check"
	"github.com/pare-dev/pare-go/skills"
)

const version = "0.1.0"

var (
	exitFunc    = os.Exit
	userHomeDir = os.UserHomeDir
)

func main() {
	exitFunc(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: pare-go <check|install-skill|--version>")
		return 2
	}
	switch args[0] {
	case "--version", "-V":
		fmt.Fprintf(stdout, "pare-go %s\n", version)
		return 0
	case "check":
		return runCheck(args[1:], stdout, stderr)
	case "install-skill":
		return runInstallSkill(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown command %q\n", args[0])
		return 2
	}
}

func runInstallSkill(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("install-skill", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", "", "destination skills directory (default: ~/.agents/skills)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	dest := *dir
	if dest == "" {
		home, err := userHomeDir()
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 2
		}
		dest = filepath.Join(home, ".agents", "skills")
	}
	installed, err := skills.Install(dest)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	fmt.Fprintf(stdout, "installed %s\n", installed)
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
	if err := fs.Parse(args); err != nil {
		return 2
	}

	cfg := check.DefaultConfig()
	if *configPath != "" {
		loaded, err := check.LoadConfig(*configPath)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 2
		}
		cfg = loaded
	} else {
		defaultCfg := filepath.Join(*root, "pare.toml")
		if _, err := os.Stat(defaultCfg); err == nil {
			loaded, err := check.LoadConfig(defaultCfg)
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			cfg = loaded
		}
	}
	if *lineFloor >= 0 {
		cfg.Thresholds.LineFloor = *lineFloor
	}
	if *branchFloor >= 0 {
		cfg.Thresholds.BranchFloor = *branchFloor
	}

	var rep check.Report
	var err error
	if *covOnly {
		findings, covErr := check.CheckCoverage(*root, *covPath, cfg, nil)
		err = covErr
		rep = check.BuildReport(version, findings)
	} else {
		rep, err = check.Run(*root, version, cfg, *covPath)
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	if err := check.EncodeReport(stdout, rep); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	if rep.Summary.Errors > 0 {
		return 1
	}
	return 0
}
