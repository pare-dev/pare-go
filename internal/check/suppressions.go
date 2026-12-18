package check

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

// Severity classifies a pare diagnostic.
type Severity string

const (
	// SeverityError indicates a blocking policy violation.
	SeverityError Severity = "error"
	// SeverityStrongWarning indicates an unreasoned suppression or default warning.
	SeverityStrongWarning Severity = "warn"
	// SeverityWeakWarning indicates a reasoned suppression (never silent).
	SeverityWeakWarning Severity = "note"
)

var ruleIDPattern = regexp.MustCompile(`^[a-z][a-z0-9]*/(\*|[a-z][a-z0-9-]*)$`)

// Suppression represents a parsed inline `// pare: ignore <rules> [-- <reason>]`
// or `// pare: file-ignore <rules> [-- <reason>]` directive.
type Suppression struct {
	Line      int
	FileScope bool
	Rules     []string
	Reason    string
}

// ParseSuppressions extracts inline pare ignore and file-ignore directives from Go source.
func ParseSuppressions(src []byte) []Suppression {
	var out []Suppression
	scanner := bufio.NewScanner(bytes.NewReader(src))
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := scanner.Text()
		fileScope := false
		var body string
		if idx := strings.Index(line, "// pare: file-ignore "); idx >= 0 {
			fileScope = true
			body = strings.TrimSpace(line[idx+len("// pare: file-ignore "):])
		} else if idx := strings.Index(line, "// pare: ignore "); idx >= 0 {
			body = strings.TrimSpace(line[idx+len("// pare: ignore "):])
		} else {
			continue
		}
		rulesPart, reason, hasReason := strings.Cut(body, "--")
		if hasReason {
			reason = strings.TrimSpace(reason)
		}
		var rules []string
		for _, tok := range strings.Split(rulesPart, ",") {
			r := strings.TrimSpace(tok)
			if ruleIDPattern.MatchString(r) {
				rules = append(rules, r)
			}
		}
		if len(rules) == 0 {
			continue
		}
		out = append(out, Suppression{
			Line:      lineNum,
			FileScope: fileScope,
			Rules:     rules,
			Reason:    reason,
		})
	}
	return out
}

// SuppressionSeverity returns the diagnostic severity for an inline suppression:
// reasoned -> Weak Warning (note); unreasoned -> Strong Warning (warn) or Error
// when requireReason is true.
func SuppressionSeverity(reason string, requireReason bool) Severity {
	if strings.TrimSpace(reason) != "" {
		return SeverityWeakWarning
	}
	if requireReason {
		return SeverityError
	}
	return SeverityStrongWarning
}

// BaselineEntry identifies a baselined finding by (rule_id, file, fingerprint).
type BaselineEntry struct {
	RuleID      string `json:"rule_id"`
	File        string `json:"file"`
	Fingerprint string `json:"fingerprint"`
}

// Baseline holds known baselined findings loaded from .pare-baseline.json.
type Baseline struct {
	Entries []BaselineEntry `json:"entries"`
}

// ParseBaseline decodes a JSON baseline from r.
func ParseBaseline(r io.Reader) (*Baseline, error) {
	var b Baseline
	if err := json.NewDecoder(r).Decode(&b); err != nil {
		return nil, fmt.Errorf("decode baseline: %w", err)
	}
	return &b, nil
}

// LoadBaseline reads and decodes a JSON baseline file from path.
func LoadBaseline(path string) (*Baseline, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open baseline: %w", err)
	}
	defer f.Close()
	return ParseBaseline(f)
}

// Matches reports whether (ruleID, file, fingerprint) is present in the baseline.
func (b *Baseline) Matches(ruleID, file, fingerprint string) bool {
	if b == nil {
		return false
	}
	for _, e := range b.Entries {
		if e.RuleID == ruleID && e.File == file && e.Fingerprint == fingerprint {
			return true
		}
	}
	return false
}
