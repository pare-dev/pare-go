package coverage

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

// Meta describes the producer and target environment of a coverage artifact.
type Meta struct {
	Producer  string   `json:"producer"`
	Version   string   `json:"version"`
	GoVersion string   `json:"go_version"`
	GOOS      string   `json:"goos"`
	GOARCH    string   `json:"goarch"`
	BuildTags []string `json:"build_tags,omitempty"`
}

// Branch represents a directed coverage branch as a [from, to] pair.
type Branch [2]int

// UnmarshalJSON enforces that a branch is a JSON array of exactly 2 integers.
func (b *Branch) UnmarshalJSON(data []byte) error {
	var raw []int
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if len(raw) != 2 {
		return fmt.Errorf("branch must have exactly 2 elements, got %d", len(raw))
	}
	b[0] = raw[0]
	b[1] = raw[1]
	return nil
}

// FileCoverage holds line and branch coverage data for a single source file.
type FileCoverage struct {
	ExecutedLines    []int    `json:"executed_lines"`
	MissingLines     []int    `json:"missing_lines"`
	ExecutedBranches []Branch `json:"executed_branches"`
	MissingBranches  []Branch `json:"missing_branches"`
}

// Report represents a parsed pare-coverage.schema.json artifact.
type Report struct {
	Meta  Meta                    `json:"meta"`
	Files map[string]FileCoverage `json:"files"`
}

// Parse decodes and validates a pare coverage JSON artifact from r.
func Parse(r io.Reader) (*Report, error) {
	var rep Report
	if err := json.NewDecoder(r).Decode(&rep); err != nil {
		return nil, fmt.Errorf("decode coverage json: %w", err)
	}
	if err := rep.Validate(); err != nil {
		return nil, err
	}
	return &rep, nil
}

// LoadFile reads, decodes, and validates a pare coverage JSON artifact from path.
func LoadFile(path string) (*Report, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open coverage file: %w", err)
	}
	defer f.Close()
	return Parse(f)
}

// Validate checks that the report satisfies schemas/pare-coverage.schema.json.
func (r *Report) Validate() error {
	if r.Meta.Producer == "" {
		return errors.New("meta.producer is required")
	}
	if r.Meta.Version == "" {
		return errors.New("meta.version is required")
	}
	if r.Meta.GoVersion == "" {
		return errors.New("meta.go_version is required")
	}
	if r.Meta.GOOS == "" {
		return errors.New("meta.goos is required")
	}
	if r.Meta.GOARCH == "" {
		return errors.New("meta.goarch is required")
	}
	if r.Files == nil {
		return errors.New("files map is required")
	}
	for name, fc := range r.Files {
		if err := fc.validate(name); err != nil {
			return err
		}
	}
	return nil
}

func (fc FileCoverage) validate(name string) error {
	if fc.ExecutedLines == nil {
		return fmt.Errorf("file %q: executed_lines is required", name)
	}
	if fc.MissingLines == nil {
		return fmt.Errorf("file %q: missing_lines is required", name)
	}
	if fc.ExecutedBranches == nil {
		return fmt.Errorf("file %q: executed_branches is required", name)
	}
	if fc.MissingBranches == nil {
		return fmt.Errorf("file %q: missing_branches is required", name)
	}
	for _, line := range fc.ExecutedLines {
		if line < 1 {
			return fmt.Errorf("file %q: executed_lines contains invalid line %d", name, line)
		}
	}
	for _, line := range fc.MissingLines {
		if line < 1 {
			return fmt.Errorf("file %q: missing_lines contains invalid line %d", name, line)
		}
	}
	return nil
}
