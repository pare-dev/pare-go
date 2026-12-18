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
		if f := buildFloorFinding(RuleCoverageFileFloor, "branch", res.BranchPct, cfg.Thresholds.BranchFloor, covPath, missingBranchDetails, cfg, baseline); f != nil {
			findings = append(findings, *f)
		}
	}
	return findings, nil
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
