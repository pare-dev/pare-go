package check

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/pare-dev/pare-go/internal/coverage"
)

const (
	// RuleCoverageProjectFloor reports total line coverage below the configured floor.
	RuleCoverageProjectFloor = "coverage/project-floor"
	// RuleCoverageFileFloor reports total branch coverage below the configured floor.
	RuleCoverageFileFloor = "coverage/file-floor"
)

// CheckCoverage loads a pare coverage JSON artifact at covPath, applies
// three-valued build-tag and GOOS/GOARCH/build_tags masking from meta, and
// evaluates the configured line and branch coverage floors.
func CheckCoverage(root, covPath string, cfg Config, baseline *Baseline) ([]Finding, error) {
	rep, err := coverage.LoadFile(covPath)
	if err != nil {
		return nil, err
	}

	platform := coverage.PlatformFromMeta(rep.Meta)
	fileNames := make([]string, 0, len(rep.Files))
	for name := range rep.Files {
		fileNames = append(fileNames, name)
	}
	sort.Strings(fileNames)

	masked := make([]coverage.MaskedFileCoverage, 0, len(fileNames))
	for _, name := range fileNames {
		fc := rep.Files[name]
		srcPath := filepath.Join(root, filepath.FromSlash(name))
		src, err := os.ReadFile(srcPath)
		if err != nil {
			return nil, fmt.Errorf("read coverage source %q: %w", name, err)
		}
		mfc, err := coverage.MaskFile(fc, src, platform)
		if err != nil {
			return nil, fmt.Errorf("mask coverage for %q: %w", name, err)
		}
		masked = append(masked, mfc)
	}

	res := coverage.EvaluateFloor(masked, coverage.FloorConfig{
		LineFloor:   cfg.Thresholds.LineFloor,
		BranchFloor: cfg.Thresholds.BranchFloor,
	})

	var findings []Finding
	if !res.LinePass {
		f := Finding{
			RuleID:      RuleCoverageProjectFloor,
			File:        filepath.ToSlash(covPath),
			Line:        1,
			Severity:    SeverityError,
			Message:     fmt.Sprintf("line coverage %.1f%% is below floor %.1f%%", res.LinePct, cfg.Thresholds.LineFloor),
			Fingerprint: fmt.Sprintf("%s:%s", filepath.ToSlash(covPath), RuleCoverageProjectFloor),
		}
		if out := applySuppressionAndBaseline(f, nil, cfg, baseline); out != nil {
			findings = append(findings, *out)
		}
	}
	if !res.BranchPass {
		f := Finding{
			RuleID:      RuleCoverageFileFloor,
			File:        filepath.ToSlash(covPath),
			Line:        1,
			Severity:    SeverityError,
			Message:     fmt.Sprintf("branch coverage %.1f%% is below floor %.1f%%", res.BranchPct, cfg.Thresholds.BranchFloor),
			Fingerprint: fmt.Sprintf("%s:%s", filepath.ToSlash(covPath), RuleCoverageFileFloor),
		}
		if out := applySuppressionAndBaseline(f, nil, cfg, baseline); out != nil {
			findings = append(findings, *out)
		}
	}
	return findings, nil
}
