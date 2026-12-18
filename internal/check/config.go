package check

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// Config represents the parsed pare.toml configuration.
type Config struct {
	Version    int
	Project    ProjectConfig
	Governance GovernanceConfig
	Budgets    BudgetConfig
	Thresholds ThresholdConfig
}

// ProjectConfig holds project-level settings.
type ProjectConfig struct {
	Preset   string
	Exclude  []string
	Baseline string
}

// GovernanceConfig holds immutable governance policy locks.
type GovernanceConfig struct {
	InlineConfig             string
	RequireSuppressionReason bool
}

// BudgetConfig holds import and fan-out budgets.
type BudgetConfig struct {
	MaxImports int
	MaxFanOut  int
}

// ThresholdConfig holds coverage floor thresholds (0..100).
type ThresholdConfig struct {
	LineFloor   float64
	BranchFloor float64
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
			RequireSuppressionReason: false,
		},
		Budgets: BudgetConfig{
			MaxImports: 15,
			MaxFanOut:  10,
		},
		Thresholds: ThresholdConfig{
			LineFloor:   80.0,
			BranchFloor: 80.0,
		},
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
	fullKey := key
	if section != "" {
		fullKey = section + "." + key
	}
	switch fullKey {
	case "version":
		v, err := strconv.Atoi(val)
		if err != nil {
			return fmt.Errorf("invalid version %q: %w", val, err)
		}
		cfg.Version = v
	case "project.preset":
		s, err := parseTOMLString(val)
		if err != nil {
			return err
		}
		cfg.Project.Preset = s
	case "project.baseline":
		s, err := parseTOMLString(val)
		if err != nil {
			return err
		}
		cfg.Project.Baseline = s
	case "project.exclude":
		arr, err := parseTOMLStringArray(val)
		if err != nil {
			return err
		}
		cfg.Project.Exclude = arr
	case "governance.inline_config":
		s, err := parseTOMLString(val)
		if err != nil {
			return err
		}
		cfg.Governance.InlineConfig = s
	case "governance.require_suppression_reason":
		b, err := strconv.ParseBool(val)
		if err != nil {
			return fmt.Errorf("invalid bool %q: %w", val, err)
		}
		cfg.Governance.RequireSuppressionReason = b
	case "budgets.max_imports":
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
	case "thresholds.line_floor":
		f, err := strconv.ParseFloat(val, 64)
		if err != nil {
			return fmt.Errorf("invalid line_floor %q: %w", val, err)
		}
		cfg.Thresholds.LineFloor = f
	case "thresholds.branch_floor":
		f, err := strconv.ParseFloat(val, 64)
		if err != nil {
			return fmt.Errorf("invalid branch_floor %q: %w", val, err)
		}
		cfg.Thresholds.BranchFloor = f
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
