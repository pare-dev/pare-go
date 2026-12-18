package conformance_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pare-dev/pare-go/internal/check"
)

func specConformanceDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "..", "pare-spec", "conformance", "cases"))
	if err != nil {
		t.Fatalf("abs conformance dir: %v", err)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Skip("sibling ../pare-spec/conformance/cases not present")
	}
	return dir
}

func TestSuppressionVisibilityConformance(t *testing.T) {
	dir := specConformanceDir(t)
	data, err := os.ReadFile(filepath.Join(dir, "suppression-visibility.json"))
	if err != nil {
		t.Fatalf("read suppression-visibility.json: %v", err)
	}
	var suite struct {
		Cases []struct {
			ID                       string `json:"id"`
			RequireSuppressionReason bool   `json:"require_suppression_reason"`
			Directive                string `json:"directive"`
			Expected                 struct {
				Severity          string  `json:"severity"`
				Suppressed        bool    `json:"suppressed"`
				SuppressionReason *string `json:"suppression_reason"`
			} `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &suite); err != nil {
		t.Fatalf("unmarshal suppression-visibility.json: %v", err)
	}
	for _, tc := range suite.Cases {
		// Convert bare `pare:` or Python `# pare:` comment prefix to Go `// pare:` prefix
		goDirective := tc.Directive
		if strings.HasPrefix(goDirective, "pare:") {
			goDirective = "// " + goDirective
		} else {
			goDirective = strings.Replace(goDirective, "# pare:", "// pare:", 1)
		}
		sups := check.ParseSuppressions([]byte(goDirective + "\n"))
		if len(sups) != 1 {
			t.Fatalf("case %s: expected 1 suppression, got %d", tc.ID, len(sups))
		}
		sev := check.SuppressionSeverity(sups[0].Reason, tc.RequireSuppressionReason)
		wantSev := check.Severity(tc.Expected.Severity)
		if tc.Expected.Severity == "warning" {
			wantSev = check.SeverityStrongWarning
		}
		if sev != wantSev {
			t.Fatalf("case %s: severity=%q want %q", tc.ID, sev, wantSev)
		}
	}
}
