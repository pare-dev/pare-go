package check

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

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
	var missingLineDetails, missingBranchDetails []string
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
		if mfc.BuildState != coverage.False {
			if len(mfc.MissingLines) > 0 {
				missingLineDetails = append(missingLineDetails, fmt.Sprintf("%s:%v", name, mfc.MissingLines))
			}
			if len(mfc.MissingBranches) > 0 {
				missingBranchDetails = append(missingBranchDetails, fmt.Sprintf("%s:%v", name, mfc.MissingBranches))
			}
		}
		masked = append(masked, mfc)
	}

	res := coverage.EvaluateFloor(masked, coverage.FloorConfig{
		LineFloor:   cfg.Thresholds.LineFloor,
		BranchFloor: cfg.Thresholds.BranchFloor,
	})

	var findings []Finding
	if !res.LinePass {
		if f := buildFloorFinding(RuleCoverageProjectFloor, "line", res.LinePct, cfg.Thresholds.LineFloor, covPath, missingLineDetails, cfg, baseline); f != nil {
			findings = append(findings, *f)
		}
	}
	if !res.BranchPass {
		if f := buildFloorFinding(RuleCoverageProjectFloor, "branch", res.BranchPct, cfg.Thresholds.BranchFloor, covPath, missingBranchDetails, cfg, baseline); f != nil {
			findings = append(findings, *f)
		}
	}
	if cfg.Thresholds.FileMin > 0 || len(cfg.Thresholds.Groups) > 0 {
		findings = append(findings, evaluatePerFileFloors(fileNames, masked, cfg, baseline)...)
	}
	return findings, nil
}

func effectiveFileFloor(name string, cfg Config) (float64, float64) {
	if cfg.Thresholds.FileMin > 0 {
		return cfg.Thresholds.FileMin, cfg.Thresholds.FileMin
	}
	for _, g := range cfg.Thresholds.Groups {
		if IsExcluded(name, []string{g.Pattern}) {
			return g.LineFloor, g.BranchFloor
		}
	}
	return cfg.Thresholds.LineFloor, cfg.Thresholds.BranchFloor
}

func evaluatePerFileFloors(fileNames []string, masked []coverage.MaskedFileCoverage, cfg Config, baseline *Baseline) []Finding {
	var findings []Finding
	for i, name := range fileNames {
		mfc := masked[i]
		if mfc.BuildState == coverage.False {
			continue
		}
		lineFloor, branchFloor := effectiveFileFloor(name, cfg)
		res := coverage.EvaluateFileFloor(mfc, coverage.FloorConfig{
			LineFloor:   lineFloor,
			BranchFloor: branchFloor,
		})
		if res.Passed {
			continue
		}
		msg := fmt.Sprintf("file %q coverage line=%.1f%% (floor %.1f%%) branch=%.1f%% (floor %.1f%%)",
			name, res.LinePct, lineFloor, res.BranchPct, branchFloor)
		if cfg.Thresholds.ShowMissing {
			msg = fmt.Sprintf("%s (missing lines=%v branches=%v)", msg, mfc.MissingLines, mfc.MissingBranches)
		}
		f := Finding{
			RuleID:      RuleCoverageFileFloor,
			File:        filepath.ToSlash(name),
			Line:        1,
			Severity:    SeverityError,
			Message:     msg,
			Fingerprint: fmt.Sprintf("%s:%s", filepath.ToSlash(name), RuleCoverageFileFloor),
		}
		if out := applySuppressionAndBaseline(f, nil, cfg, baseline); out != nil {
			findings = append(findings, *out)
		}
	}
	return findings
}

func buildFloorFinding(ruleID, kind string, pct, floor float64, covPath string, details []string, cfg Config, baseline *Baseline) *Finding {
	msg := fmt.Sprintf("%s coverage %.1f%% is below floor %.1f%%", kind, pct, floor)
	if cfg.Thresholds.ShowMissing && len(details) > 0 {
		msg = fmt.Sprintf("%s (missing %s: %s)", msg, kind, strings.Join(details, ", "))
	}
	f := Finding{
		RuleID:      ruleID,
		File:        filepath.ToSlash(covPath),
		Line:        1,
		Severity:    SeverityError,
		Message:     msg,
		Fingerprint: fmt.Sprintf("%s:%s", filepath.ToSlash(covPath), ruleID),
	}
	return applySuppressionAndBaseline(f, nil, cfg, baseline)
}
