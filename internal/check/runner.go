package check

import (
	"fmt"
	"os"
	"path/filepath"
)

var readFile = os.ReadFile

// Run executes the full pare-go check pipeline against root and returns a
// deterministic schema-compliant Report.
func Run(root, toolVersion string, cfg Config, covPath string) (Report, error) {
	var baseline *Baseline
	if cfg.Project.Baseline != "" {
		basePath := filepath.Join(root, filepath.FromSlash(cfg.Project.Baseline))
		if _, err := os.Stat(basePath); err == nil {
			b, err := LoadBaseline(basePath)
			if err != nil {
				return Report{}, err
			}
			baseline = b
		}
	}

	relFiles, err := CollectGoFiles(root, cfg.Project.Exclude)
	if err != nil {
		return Report{}, err
	}

	var sources []SourceFile
	var findings []Finding
	for _, rel := range relFiles {
		src, err := readFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return Report{}, fmt.Errorf("read %q: %w", rel, err)
		}
		if gf := CheckGeneratedCode(rel, src, baseline); gf != nil {
			findings = append(findings, *gf)
		}
		sf, err := ParseSourceFile(rel, src)
		if err != nil {
			return Report{}, err
		}
		sources = append(sources, sf)
	}

	findings = append(findings, CheckImportDAG(sources, nil, cfg, baseline)...)
	findings = append(findings, CheckDuplicateFuncs(sources, cfg, baseline)...)
	findings = append(findings, CheckUnusedHelpers(sources, cfg, baseline)...)
	for _, sf := range sources {
		findings = append(findings, CheckComplexityAndNesting(sf, 15, 5, cfg, baseline)...)
		findings = append(findings, CheckTestHygiene(sf, cfg, baseline)...)
	}

	if covPath == "" {
		defaultCov := filepath.Join(root, "coverage.json")
		if _, err := os.Stat(defaultCov); err == nil {
			covPath = defaultCov
		}
	}
	var covSummary *CoverageSummary
	if covPath != "" {
		covFindings, summary, err := CheckCoverageWithSummary(root, covPath, cfg, baseline)
		if err != nil {
			return Report{}, err
		}
		findings = append(findings, covFindings...)
		covSummary = summary
	}

	rep := BuildReport(toolVersion, findings)
	rep.CoverageSummary = covSummary
	return rep, nil
}
