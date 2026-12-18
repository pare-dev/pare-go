package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pare-dev/pare-go/internal/check"
)

type errWriter struct{}

func (errWriter) Write([]byte) (int, error) {
	return 0, errors.New("write failed")
}

func TestMainCLI(t *testing.T) {
	origArgs := os.Args
	origExit := exitFunc
	defer func() {
		os.Args = origArgs
		exitFunc = origExit
	}()

	var gotCode int
	exitFunc = func(code int) { gotCode = code }
	os.Args = []string{"pare-go", "--version"}
	main()
	if gotCode != 0 {
		t.Fatalf("expected exit 0, got %d", gotCode)
	}
}

func TestRunVersionAndUsage(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"-V"}, &out, &errBuf); code != 0 || !strings.Contains(out.String(), version) {
		t.Fatalf("expected version exit 0, got code=%d out=%q", code, out.String())
	}
	if code := run(nil, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit 2 for no args, got %d", code)
	}
	if code := run([]string{"bogus"}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit 2 for unknown command, got %d", code)
	}
	if code := run([]string{"check", "--bad-flag"}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit 2 for bad flag, got %d", code)
	}
}

func TestRunCheckExitCodes(t *testing.T) {
	// Clean repo -> exit 0
	cleanDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(cleanDir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o600); err != nil {
		t.Fatalf("write main.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cleanDir, "pare.toml"), []byte("version = 1\n"), 0o600); err != nil {
		t.Fatalf("write pare.toml: %v", err)
	}

	var out, errBuf bytes.Buffer
	code := run([]string{"check", "--root", cleanDir}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("expected exit 0 for clean repo, got %d (stderr=%q)", code, errBuf.String())
	}
	var rep check.Report
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("invalid report JSON: %v", err)
	}
	if rep.SchemaVersion != "0.1" || rep.Tool != "pare-go" || rep.Summary.Errors != 0 {
		t.Fatalf("unexpected report: %+v", rep)
	}

	// Explicit --config flag and --coverage-only with floor overrides
	out.Reset()
	code = run([]string{"check", "--root", cleanDir, "--config", filepath.Join(cleanDir, "pare.toml")}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("expected exit 0 with explicit --config, got %d", code)
	}
	covJSON := `{"meta":{"producer":"pare-go-cover","version":"0.1.2","go_version":"go1.27.0","goos":"linux","goarch":"amd64"},"files":{"main.go":{"executed_lines":[2],"missing_lines":[],"executed_branches":[],"missing_branches":[]}}}`
	covFile := filepath.Join(cleanDir, "cov.json")
	if err := os.WriteFile(covFile, []byte(covJSON), 0o600); err != nil {
		t.Fatalf("write cov.json: %v", err)
	}
	out.Reset()
	code = run([]string{"check", "--root", cleanDir, "--coverage-only", "--coverage", covFile, "--line-floor", "100", "--branch-floor", "100"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("expected exit 0 for coverage-only 100%%, got %d (stderr=%q)", code, errBuf.String())
	}

	// Repo with policy error (unused helper) -> exit 1
	badDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(badDir, "a.go"), []byte("package a\nfunc unused() {}\n"), 0o600); err != nil {
		t.Fatalf("write a.go: %v", err)
	}
	out.Reset()
	code = run([]string{"check", "--root", badDir}, &out, &errBuf)
	if code != 1 {
		t.Fatalf("expected exit 1 for findings, got %d", code)
	}

	// Config / runtime / encode errors -> exit 2
	if code := run([]string{"check", "--config", filepath.Join(cleanDir, "missing.toml")}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit 2 for missing --config, got %d", code)
	}
	if err := os.WriteFile(filepath.Join(badDir, "pare.toml"), []byte("bad_line_no_eq\n"), 0o600); err != nil {
		t.Fatalf("write bad pare.toml: %v", err)
	}
	if code := run([]string{"check", "--root", badDir}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit 2 for malformed default pare.toml, got %d", code)
	}
	if code := run([]string{"check", "--root", filepath.Join(cleanDir, "no-such-dir")}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit 2 for missing root, got %d", code)
	}
	if code := run([]string{"check", "--root", cleanDir}, errWriter{}, &errBuf); code != 2 {
		t.Fatalf("expected exit 2 for stdout encode error, got %d", code)
	}
}

func TestRunInstallSkill(t *testing.T) {
	var out, errBuf bytes.Buffer
	dir := t.TempDir()
	if code := run([]string{"install-skill", "--dir", dir}, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "SKILL.md") {
		t.Fatalf("expected exit 0, got code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
	if code := run([]string{"install-skill", "--bad-flag"}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit 2 for bad flag, got %d", code)
	}

	// Default dir via userHomeDir
	origHome := userHomeDir
	defer func() { userHomeDir = origHome }()
	homeDir := t.TempDir()
	userHomeDir = func() (string, error) { return homeDir, nil }
	out.Reset()
	if code := run([]string{"install-skill"}, &out, &errBuf); code != 0 {
		t.Fatalf("expected exit 0 for default home dir, got %d", code)
	}

	// userHomeDir error
	userHomeDir = func() (string, error) { return "", errors.New("no home") }
	if code := run([]string{"install-skill"}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit 2 when userHomeDir fails, got %d", code)
	}

	// Install error (file blocking dir)
	blocker := filepath.Join(dir, "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	if code := run([]string{"install-skill", "--dir", blocker}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit 2 when Install fails, got %d", code)
	}
}
