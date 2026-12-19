package check

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// EncodeText writes rep in human-readable text format.
func EncodeText(w io.Writer, rep Report) error {
	for _, d := range rep.Diagnostics {
		if _, err := fmt.Fprintf(w, "%s:%d: [%s] %s: %s\n", d.File, d.Line, d.Severity, d.RuleID, d.Message); err != nil {
			return err
		}
	}
	if rep.CoverageSummary != nil {
		if err := writeCoverageSummaryText(w, rep.CoverageSummary); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(w, "summary: errors=%d strong_warnings=%d weak_warnings=%d\n",
		rep.Summary.Errors, rep.Summary.StrongWarnings, rep.Summary.WeakWarnings)
	return err
}

func writeCoverageSummaryText(w io.Writer, cov *CoverageSummary) error {
	if _, err := fmt.Fprintln(w, "Coverage summary:"); err != nil {
		return err
	}
	for _, f := range cov.Files {
		missing := ""
		if len(f.UncoveredLines) > 0 {
			nums := make([]string, len(f.UncoveredLines))
			for i, n := range f.UncoveredLines {
				nums[i] = strconv.Itoa(n)
			}
			missing = " | uncovered lines: " + strings.Join(nums, ", ")
		}
		if _, err := fmt.Fprintf(w, "  %s: lines %d/%d (%.1f%%), branches %d/%d (%.1f%%)%s\n",
			f.File, f.LinesCovered, f.LinesTotal, f.LinePercent,
			f.BranchesCovered, f.BranchesTotal, f.BranchPercent, missing); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(w, "  TOTAL: lines %d/%d (%.1f%%), branches %d/%d (%.1f%%)\n",
		cov.LinesCovered, cov.LinesTotal, cov.LinePercent,
		cov.BranchesCovered, cov.BranchesTotal, cov.BranchPercent)
	return err
}

// EncodeSARIF writes rep as a minimal SARIF 2.1.0 JSON log.
func EncodeSARIF(w io.Writer, rep Report) error {
	type sarifMsg struct {
		Text string `json:"text"`
	}
	type sarifArtifact struct {
		URI string `json:"uri"`
	}
	type sarifRegion struct {
		StartLine   int `json:"startLine"`
		StartColumn int `json:"startColumn"`
	}
	type sarifPhys struct {
		ArtifactLocation sarifArtifact `json:"artifactLocation"`
		Region           sarifRegion   `json:"region"`
	}
	type sarifLoc struct {
		PhysicalLocation sarifPhys `json:"physicalLocation"`
	}
	type sarifResult struct {
		RuleID    string     `json:"ruleId"`
		Level     string     `json:"level"`
		Message   sarifMsg   `json:"message"`
		Locations []sarifLoc `json:"locations"`
	}
	type sarifDriver struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	type sarifTool struct {
		Driver sarifDriver `json:"driver"`
	}
	type sarifRun struct {
		Tool    sarifTool     `json:"tool"`
		Results []sarifResult `json:"results"`
	}
	type sarifLog struct {
		Version string     `json:"version"`
		Runs    []sarifRun `json:"runs"`
	}

	results := make([]sarifResult, 0, len(rep.Diagnostics))
	for _, d := range rep.Diagnostics {
		results = append(results, sarifResult{
			RuleID:  d.RuleID,
			Level:   d.Severity,
			Message: sarifMsg{Text: d.Message},
			Locations: []sarifLoc{{
				PhysicalLocation: sarifPhys{
					ArtifactLocation: sarifArtifact{URI: d.File},
					Region:           sarifRegion{StartLine: d.Line, StartColumn: d.Col},
				},
			}},
		})
	}
	log := sarifLog{
		Version: "2.1.0",
		Runs: []sarifRun{{
			Tool:    sarifTool{Driver: sarifDriver{Name: rep.Tool, Version: rep.ToolVersion}},
			Results: results,
		}},
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(log)
}

// FilterReport applies --select, --ignore, and --strict (escalating warnings
// to errors) to rep, returning a new Report with recomputed Summary.
func FilterReport(rep Report, selectPats, ignorePats []string, strict bool) Report {
	out := Report{
		SchemaVersion:   rep.SchemaVersion,
		Tool:            rep.Tool,
		ToolVersion:     rep.ToolVersion,
		SpecRef:         rep.SpecRef,
		Diagnostics:     make([]Diagnostic, 0, len(rep.Diagnostics)),
		CoverageSummary: rep.CoverageSummary,
	}
	for _, d := range rep.Diagnostics {
		if len(selectPats) > 0 && !matchesAny(d.RuleID, selectPats) {
			continue
		}
		if len(ignorePats) > 0 && matchesAny(d.RuleID, ignorePats) {
			continue
		}
		if strict && d.Severity == "warning" {
			d.Severity = "error"
			d.Strength = "hard"
		}
		switch d.Severity {
		case "error":
			out.Summary.Errors++
		case "warning":
			out.Summary.StrongWarnings++
			if d.Suppressed {
				out.Summary.SuppressedUnreasoned++
			}
		default:
			out.Summary.WeakWarnings++
			if d.Suppressed {
				out.Summary.SuppressedReasoned++
			}
		}
		out.Diagnostics = append(out.Diagnostics, d)
	}
	return out
}

func matchesAny(ruleID string, patterns []string) bool {
	for _, pat := range patterns {
		if ok, _ := path.Match(pat, ruleID); ok {
			return true
		}
	}
	return false
}

// SaveBaseline writes rep's diagnostics as a .pare-baseline.json file at outPath.
func SaveBaseline(outPath string, rep Report) (int, error) {
	b := Baseline{Entries: make([]BaselineEntry, 0, len(rep.Diagnostics))}
	for _, d := range rep.Diagnostics {
		b.Entries = append(b.Entries, BaselineEntry{
			RuleID:      d.RuleID,
			File:        d.File,
			Fingerprint: d.Fingerprint,
		})
	}
	data, _ := json.MarshalIndent(b, "", "  ")
	if err := os.WriteFile(outPath, append(data, '\n'), 0o644); err != nil {
		return 0, fmt.Errorf("write baseline: %w", err)
	}
	return len(b.Entries), nil
}

// BuildMap returns a sorted package -> imports map for Go files under root.
func BuildMap(root string, cfg Config) (map[string][]string, error) {
	relFiles, err := CollectGoFiles(root, cfg.Project.Exclude)
	if err != nil {
		return nil, err
	}
	pkgSet := make(map[string]map[string]bool)
	for _, rel := range relFiles {
		src, err := readFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return nil, fmt.Errorf("read %q: %w", rel, err)
		}
		sf, err := ParseSourceFile(rel, src)
		if err != nil {
			return nil, err
		}
		if pkgSet[sf.Pkg] == nil {
			pkgSet[sf.Pkg] = make(map[string]bool)
		}
		for _, imp := range sf.File.Imports {
			impPath, _ := strconv.Unquote(imp.Path.Value)
			pkgSet[sf.Pkg][impPath] = true
		}
	}
	result := make(map[string][]string, len(pkgSet))
	for pkg, imps := range pkgSet {
		list := make([]string, 0, len(imps))
		for imp := range imps {
			list = append(list, imp)
		}
		sort.Strings(list)
		result[pkg] = list
	}
	return result, nil
}

// AffectedTests returns sorted *_test.go relative paths impacted by changed files.
func AffectedTests(root string, changed []string, cfg Config) ([]string, error) {
	relFiles, err := CollectGoFiles(root, cfg.Project.Exclude)
	if err != nil {
		return nil, err
	}
	changedSet := make(map[string]bool, len(changed))
	for _, c := range changed {
		changedSet[filepath.ToSlash(c)] = true
	}

	var sources []SourceFile
	changedPkgs := make(map[string]bool)
	for _, rel := range relFiles {
		src, err := readFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return nil, fmt.Errorf("read %q: %w", rel, err)
		}
		sf, err := ParseSourceFile(rel, src)
		if err != nil {
			return nil, err
		}
		sources = append(sources, sf)
		if changedSet[rel] {
			changedPkgs[sf.Pkg] = true
		}
	}

	affected := make(map[string]bool)
	for _, sf := range sources {
		if !strings.HasSuffix(sf.Path, "_test.go") {
			continue
		}
		if changedPkgs[sf.Pkg] || changedSet[sf.Path] {
			affected[sf.Path] = true
			continue
		}
		for _, imp := range sf.File.Imports {
			impPath, _ := strconv.Unquote(imp.Path.Value)
			if changedPkgs[impPath] {
				affected[sf.Path] = true
				break
			}
		}
	}
	out := make([]string, 0, len(affected))
	for p := range affected {
		out = append(out, p)
	}
	sort.Strings(out)
	return out, nil
}
