package coverage

// FloorConfig defines minimum required line and branch coverage percentages (0..100).
type FloorConfig struct {
	LineFloor   float64
	BranchFloor float64
}

// FloorResult summarizes coverage percentages and pass/fail status against a FloorConfig.
type FloorResult struct {
	ExecutedLines    int
	TotalLines       int
	LinePct          float64
	LinePass         bool
	ExecutedBranches int
	TotalBranches    int
	BranchPct        float64
	BranchPass       bool
	Passed           bool
}

// EvaluateFileFloor evaluates a single MaskedFileCoverage against cfg.
func EvaluateFileFloor(fc MaskedFileCoverage, cfg FloorConfig) FloorResult {
	return EvaluateFloor([]MaskedFileCoverage{fc}, cfg)
}

// EvaluateFloor aggregates coverage across files (skipping files whose
// BuildState is False) and evaluates the totals against cfg.
func EvaluateFloor(files []MaskedFileCoverage, cfg FloorConfig) FloorResult {
	var res FloorResult
	for _, fc := range files {
		if fc.BuildState == False {
			continue
		}
		res.ExecutedLines += len(fc.ExecutedLines)
		res.TotalLines += len(fc.ExecutedLines) + len(fc.MissingLines)
		res.ExecutedBranches += len(fc.ExecutedBranches)
		res.TotalBranches += len(fc.ExecutedBranches) + len(fc.MissingBranches)
	}

	res.LinePct = percentage(res.ExecutedLines, res.TotalLines)
	res.BranchPct = percentage(res.ExecutedBranches, res.TotalBranches)
	res.LinePass = res.LinePct >= cfg.LineFloor
	res.BranchPass = res.BranchPct >= cfg.BranchFloor
	res.Passed = res.LinePass && res.BranchPass
	return res
}

func percentage(executed, total int) float64 {
	if total == 0 {
		return 100.0
	}
	return (float64(executed) / float64(total)) * 100.0
}
