package check

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Config represents the parsed pare.toml configuration.
type Config struct {
	Version     int
	Project     ProjectConfig
	Governance  GovernanceConfig
	Budgets     BudgetConfig
	Thresholds  ThresholdConfig
	CoverageEnv map[string]string
}

// ProjectConfig holds project-level settings.
type ProjectConfig struct {
	Preset   string
	Include  []string
	Exclude  []string
	Baseline string
}

// GovernanceConfig holds immutable governance policy locks.
type GovernanceConfig struct {
	InlineConfig             string
	ForbidInlineSuppressions bool
	RequireSuppressionReason bool
}

// BudgetConfig holds import and fan-out budgets.
type BudgetConfig struct {
	MaxImports int
	MaxFanOut  int
}

// GroupFloor defines a coverage floor override for files matching Pattern.
type GroupFloor struct {
	Pattern     string
	LineFloor   float64
	BranchFloor float64
}

// ThresholdConfig holds coverage floor thresholds (0..100).
type ThresholdConfig struct {
	LineFloor   float64
	BranchFloor float64
	FileMin     float64
	Groups      []GroupFloor
	ShowMissing bool
}

// DefaultConfig returns the zero-config defaults for pare-go.
func DefaultConfig() Config {
	return Config{
		Version: 1,
		Project: ProjectConfig{
			Preset:   "default",
			Baseline: ".pare-baseline.json",
		},
		Governance: GovernanceConfig{
			InlineConfig:             "allow",
			ForbidInlineSuppressions: false,
			RequireSuppressionReason: false,
		},
		Budgets: BudgetConfig{
			MaxImports: 25,
			MaxFanOut:  10,
		},
		Thresholds: ThresholdConfig{
			LineFloor:   80.0,
			BranchFloor: 80.0,
		},
		CoverageEnv: make(map[string]string),
	}
}

// FindVCSRoot walks upward from start to the nearest directory containing .git.
// If no .git directory is found, it returns the cleaned absolute start directory.
func FindVCSRoot(start string) string {
	cur, _ := filepath.Abs(start)
	if info, err := os.Stat(cur); err == nil && !info.IsDir() {
		cur = filepath.Dir(cur)
	}
	dir := cur
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return cur
		}
		dir = parent
	}
}

// DiscoverConfig walks upward from start to the VCS root, returning the first
// pare.toml or .pare.toml found, or "" if none exists.
func DiscoverConfig(start string) string {
	cur, _ := filepath.Abs(start)
	if info, err := os.Stat(cur); err == nil && !info.IsDir() {
		cur = filepath.Dir(cur)
	}
	vcsRoot := FindVCSRoot(cur)
	dir := cur
	for {
		for _, name := range []string{"pare.toml", ".pare.toml"} {
			candidate := filepath.Join(dir, name)
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				return candidate
			}
		}
		if dir == vcsRoot {
			return ""
		}
		dir = filepath.Dir(dir)
	}
}

// LoadConfig reads and parses a pare.toml file from path.
func LoadConfig(path string) (Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return Config{}, fmt.Errorf("open config: %w", err)
	}
	defer f.Close()
	return ParseConfig(f)
}

// ParseConfig parses a minimal subset of TOML sufficient for pare.toml.
func ParseConfig(r io.Reader) (Config, error) {
	cfg := DefaultConfig()
	scanner := bufio.NewScanner(r)
	section := ""
	lineNum := 0

	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(stripTOMLComment(scanner.Text()))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.TrimSpace(line[1 : len(line)-1])
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			return Config{}, fmt.Errorf("line %d: expected key = value", lineNum)
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		if err := applyConfigKV(&cfg, section, key, val); err != nil {
			return Config{}, fmt.Errorf("line %d: %w", lineNum, err)
		}
	}
	if err := scanner.Err(); err != nil {
		return Config{}, fmt.Errorf("scan config: %w", err)
	}
	return cfg, nil
}

func stripTOMLComment(line string) string {
	inQuote := false
	for i := 0; i < len(line); i++ {
		if line[i] == '"' {
			inQuote = !inQuote
		} else if line[i] == '#' && !inQuote {
			return line[:i]
		}
	}
	return line
}

func applyConfigKV(cfg *Config, section, key, val string) error {
	if section == "rules.coverage.env" {
		k := strings.Trim(key, `"`)
		s, err := parseTOMLString(val)
		if err != nil {
			return err
		}
		cfg.CoverageEnv[k] = s
		return nil
	}
	if section == "rules.coverage.groups" {
		return addGroupFloor(cfg, strings.Trim(key, `"`), val)
	}

	fullKey := key
	if section != "" {
		fullKey = section + "." + key
	}
	if handled, err := applyProjectKV(cfg, fullKey, val); handled {
		return err
	}
	if handled, err := applyGovernanceKV(cfg, fullKey, val); handled {
		return err
	}
	return applyRuleConfigKV(cfg, fullKey, val)
}

func parseFloorPercent(val string) (float64, error) {
	f, err := strconv.ParseFloat(val, 64)
	if err != nil || f < 0 || f > 100 {
		return 0, fmt.Errorf("invalid coverage floor %q (must be 0..100)", val)
	}
	return f, nil
}

func addGroupFloor(cfg *Config, pattern, val string) error {
	f, err := parseFloorPercent(strings.TrimSpace(val))
	if err != nil {
		return err
	}
	cfg.Thresholds.Groups = append(cfg.Thresholds.Groups, GroupFloor{
		Pattern:     pattern,
		LineFloor:   f,
		BranchFloor: f,
	})
	return nil
}

func parseTOMLInlineGroups(cfg *Config, val string) error {
	if !strings.HasPrefix(val, "{") || !strings.HasSuffix(val, "}") {
		return fmt.Errorf("expected inline table for groups, got %q", val)
	}
	inner := strings.TrimSpace(val[1 : len(val)-1])
	if inner == "" {
		return nil
	}
	for _, entry := range strings.Split(inner, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(entry), "=")
		if !ok {
			return fmt.Errorf("invalid group entry %q", entry)
		}
		if err := addGroupFloor(cfg, strings.Trim(strings.TrimSpace(k), `"`), v); err != nil {
			return err
		}
	}
	return nil
}

func applyProjectKV(cfg *Config, fullKey, val string) (bool, error) {
	switch fullKey {
	case "version":
		v, err := strconv.Atoi(val)
		if err != nil {
			return true, fmt.Errorf("invalid version %q: %w", val, err)
		}
		cfg.Version = v
	case "project.preset":
		s, err := parseTOMLString(val)
		if err != nil {
			return true, err
		}
		cfg.Project.Preset = s
	case "project.baseline":
		s, err := parseTOMLString(val)
		if err != nil {
			return true, err
		}
		cfg.Project.Baseline = s
	case "project.include":
		arr, err := parseTOMLStringArray(val)
		if err != nil {
			return true, err
		}
		cfg.Project.Include = arr
	case "project.exclude":
		arr, err := parseTOMLStringArray(val)
		if err != nil {
			return true, err
		}
		cfg.Project.Exclude = arr
	default:
		return false, nil
	}
	return true, nil
}

func applyGovernanceKV(cfg *Config, fullKey, val string) (bool, error) {
	switch fullKey {
	case "governance.inline_config":
		s, err := parseTOMLString(val)
		if err != nil {
			return true, err
		}
		cfg.Governance.InlineConfig = s
	case "governance.forbid_inline_suppressions":
		b, err := strconv.ParseBool(val)
		if err != nil {
			return true, fmt.Errorf("invalid bool %q: %w", val, err)
		}
		cfg.Governance.ForbidInlineSuppressions = b
	case "governance.require_suppression_reason":
		b, err := strconv.ParseBool(val)
		if err != nil {
			return true, fmt.Errorf("invalid bool %q: %w", val, err)
		}
		cfg.Governance.RequireSuppressionReason = b
	default:
		return false, nil
	}
	return true, nil
}

func applyRuleConfigKV(cfg *Config, fullKey, val string) error {
	switch fullKey {
	case "budgets.max_imports", "rules.dag.max_transitive_imports":
		v, err := strconv.Atoi(val)
		if err != nil {
			return fmt.Errorf("invalid max_imports %q: %w", val, err)
		}
		cfg.Budgets.MaxImports = v
	case "budgets.max_fan_out":
		v, err := strconv.Atoi(val)
		if err != nil {
			return fmt.Errorf("invalid max_fan_out %q: %w", val, err)
		}
		cfg.Budgets.MaxFanOut = v
	case "thresholds.line_floor", "rules.coverage.project_min":
		f, err := parseFloorPercent(val)
		if err != nil {
			return err
		}
		cfg.Thresholds.LineFloor = f
	case "thresholds.branch_floor":
		f, err := parseFloorPercent(val)
		if err != nil {
			return err
		}
		cfg.Thresholds.BranchFloor = f
	case "rules.coverage.file_min":
		f, err := parseFloorPercent(val)
		if err != nil {
			return err
		}
		cfg.Thresholds.FileMin = f
	case "rules.coverage.groups":
		return parseTOMLInlineGroups(cfg, val)
	case "rules.dag.import-cycle", "rules.dag.import-budget",
		"rules.dedup.similar-signature",
		"rules.hygiene.assertionless-test", "rules.hygiene.generated-code",
		"rules.coverage.project-floor", "rules.coverage.file-floor":
		if _, err := parseTOMLString(val); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unknown config key %q", fullKey)
	}
	return nil
}

func parseTOMLString(val string) (string, error) {
	s, err := strconv.Unquote(val)
	if err != nil {
		return "", fmt.Errorf("invalid string %q: %w", val, err)
	}
	return s, nil
}

func parseTOMLStringArray(val string) ([]string, error) {
	if !strings.HasPrefix(val, "[") || !strings.HasSuffix(val, "]") {
		return nil, fmt.Errorf("expected array, got %q", val)
	}
	inner := strings.TrimSpace(val[1 : len(val)-1])
	if inner == "" {
		return []string{}, nil
	}
	parts := strings.Split(inner, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		s, err := parseTOMLString(strings.TrimSpace(p))
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}
