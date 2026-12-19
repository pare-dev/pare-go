package check

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"sort"
)

// SchemaVersion is the pare-report.schema.json version implemented by pare-go.
const SchemaVersion = "0.1"

// SpecRef is the pare-spec reference version.
const SpecRef = "v0.1"

// Summary aggregates diagnostic counts for pare-report.schema.json.
type Summary struct {
	Errors               int `json:"errors"`
	StrongWarnings       int `json:"strong_warnings"`
	WeakWarnings         int `json:"weak_warnings"`
	SuppressedUnreasoned int `json:"suppressed_unreasoned"`
	SuppressedReasoned   int `json:"suppressed_reasoned"`
}

// Diagnostic represents a single schema-compliant diagnostic item.
type Diagnostic struct {
	RuleID            string  `json:"rule_id"`
	Severity          string  `json:"severity"`
	Strength          string  `json:"strength"`
	Suppressed        bool    `json:"suppressed"`
	SuppressionReason *string `json:"suppression_reason"`
	File              string  `json:"file"`
	Line              int     `json:"line"`
	Col               int     `json:"col"`
	Message           string  `json:"message"`
	Fingerprint       string  `json:"fingerprint"`
}

// FileCoverageSummary holds per-file line and branch coverage statistics.
type FileCoverageSummary struct {
	File            string  `json:"file"`
	LinesCovered    int     `json:"lines_covered"`
	LinesTotal      int     `json:"lines_total"`
	LinePercent     float64 `json:"line_percent"`
	BranchesCovered int     `json:"branches_covered"`
	BranchesTotal   int     `json:"branches_total"`
	BranchPercent   float64 `json:"branch_percent"`
	UncoveredLines  []int   `json:"uncovered_lines"`
}

// CoverageSummary holds per-file and project-wide coverage statistics.
type CoverageSummary struct {
	Files           []FileCoverageSummary `json:"files"`
	LinesCovered    int                   `json:"lines_covered"`
	LinesTotal      int                   `json:"lines_total"`
	LinePercent     float64               `json:"line_percent"`
	BranchesCovered int                   `json:"branches_covered"`
	BranchesTotal   int                   `json:"branches_total"`
	BranchPercent   float64               `json:"branch_percent"`
}

// Report is the top-level pare-report.schema.json envelope.
type Report struct {
	SchemaVersion   string           `json:"schema_version"`
	Tool            string           `json:"tool"`
	ToolVersion     string           `json:"tool_version"`
	SpecRef         string           `json:"spec_ref"`
	Summary         Summary          `json:"summary"`
	Diagnostics     []Diagnostic     `json:"diagnostics"`
	CoverageSummary *CoverageSummary `json:"coverage_summary,omitempty"`
}

// BuildReport converts findings into a deterministic pare-report.schema.json Report.
func BuildReport(toolVersion string, findings []Finding) Report {
	sorted := append([]Finding(nil), findings...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].File != sorted[j].File {
			return sorted[i].File < sorted[j].File
		}
		if sorted[i].Line != sorted[j].Line {
			return sorted[i].Line < sorted[j].Line
		}
		if sorted[i].RuleID != sorted[j].RuleID {
			return sorted[i].RuleID < sorted[j].RuleID
		}
		return sorted[i].Message < sorted[j].Message
	})

	rep := Report{
		SchemaVersion: SchemaVersion,
		Tool:          "pare-go",
		ToolVersion:   toolVersion,
		SpecRef:       SpecRef,
		Diagnostics:   make([]Diagnostic, 0, len(sorted)),
	}

	for _, f := range sorted {
		sev, strength := mapSeverity(f.Severity)
		var reasonPtr *string
		if f.Reason != "" {
			r := f.Reason
			reasonPtr = &r
		}

		switch f.Severity {
		case SeverityError:
			rep.Summary.Errors++
		case SeverityStrongWarning:
			rep.Summary.StrongWarnings++
			if f.Suppressed {
				rep.Summary.SuppressedUnreasoned++
			}
		default:
			rep.Summary.WeakWarnings++
			if f.Suppressed {
				rep.Summary.SuppressedReasoned++
			}
		}

		line := f.Line
		if line < 1 {
			line = 1
		}
		rep.Diagnostics = append(rep.Diagnostics, Diagnostic{
			RuleID:            f.RuleID,
			Severity:          sev,
			Strength:          strength,
			Suppressed:        f.Suppressed,
			SuppressionReason: reasonPtr,
			File:              f.File,
			Line:              line,
			Col:               1,
			Message:           f.Message,
			Fingerprint:       hashFingerprint(f.Fingerprint),
		})
	}
	return rep
}

func mapSeverity(s Severity) (string, string) {
	switch s {
	case SeverityError:
		return "error", "hard"
	case SeverityStrongWarning:
		return "warning", "strong"
	default:
		return "note", "weak"
	}
}

func hashFingerprint(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// EncodeReport writes rep as deterministic JSON to w.
func EncodeReport(w io.Writer, rep Report) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(rep)
}
