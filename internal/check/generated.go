package check

import (
	"bufio"
	"bytes"
	"strings"
)

// RuleGeneratedCode is the canonical rule ID for generated Go source files.
const RuleGeneratedCode = "hygiene/generated-code"

// Finding represents a single diagnostic emitted by pare-go.
type Finding struct {
	RuleID      string
	File        string
	Line        int
	Severity    Severity
	Suppressed  bool
	Message     string
	Reason      string
	Fingerprint string
}

// IsGeneratedFile reports whether src contains a standard Go generated-file
// header (`// Code generated ... DO NOT EDIT.`) before the package clause,
// returning its 1-based line number.
func IsGeneratedFile(src []byte) (int, bool) {
	scanner := bufio.NewScanner(bytes.NewReader(src))
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "package ") {
			break
		}
		if strings.HasPrefix(line, "// Code generated ") && strings.HasSuffix(line, "DO NOT EDIT.") {
			return lineNum, true
		}
	}
	return 0, false
}

// CheckGeneratedCode evaluates the generated-code rule on file.
// Generated files are never silently skipped:
//   - Silenced only when explicitly covered by baseline.
//   - Emits a Weak Warning (note) when an inline suppression provides a reason.
//   - Emits a Strong Warning (warn) by default.
func CheckGeneratedCode(file string, src []byte, baseline *Baseline) *Finding {
	line, ok := IsGeneratedFile(src)
	if !ok {
		return nil
	}
	fp := file + ":" + RuleGeneratedCode
	if baseline.Matches(RuleGeneratedCode, file, fp) {
		return nil
	}

	reason := findReasonForRule(ParseSuppressions(src), RuleGeneratedCode)
	sev := SeverityStrongWarning
	suppressed := false
	if reason != "" {
		sev = SeverityWeakWarning
		suppressed = true
	}
	return &Finding{
		RuleID:      RuleGeneratedCode,
		File:        file,
		Line:        line,
		Severity:    sev,
		Suppressed:  suppressed,
		Message:     "generated Go file detected",
		Reason:      reason,
		Fingerprint: fp,
	}
}

func findReasonForRule(suppressions []Suppression, ruleID string) string {
	for _, s := range suppressions {
		if s.Reason == "" {
			continue
		}
		for _, r := range s.Rules {
			if r == ruleID {
				return s.Reason
			}
		}
	}
	return ""
}
