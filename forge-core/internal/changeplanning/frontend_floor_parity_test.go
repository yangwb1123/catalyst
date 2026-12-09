package changeplanning

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestFrontendFloorParityAgainstPinnedYAML(t *testing.T) {
	source := loadFrontendFloorSource(t)
	if source.proof.ContentSHA256 != frontendPolicySHA256 {
		t.Fatal("pinned frontend policy bytes changed")
	}
	expected := readPinnedFrontendFloors(t, string(source.raw))
	triggers := make([]string, 0, len(expected))
	for trigger := range expected {
		triggers = append(triggers, trigger)
	}
	slices.Sort(triggers)
	sources := map[string]capturedSource{frontendPolicyPath: source}
	for _, trigger := range triggers {
		t.Run(trigger, func(t *testing.T) {
			want := expected[trigger]
			got, strongest, err := projectFrontendFloor([]string{trigger}, sources)
			if err != nil || strongest != want.Materiality || !slices.Equal(got.TriggerFloors, []triggerFloor{want}) {
				t.Fatalf("projection differs from pinned row: got %+v, %q, %v; want %+v", got, strongest, err, want)
			}
		})
	}
	all, strongest, err := projectFrontendFloor(triggers, sources)
	if err != nil || strongest != "L4" || len(all.TriggerFloors) != 20 {
		t.Fatalf("full canonical set differs: got %+v, %q, %v", all, strongest, err)
	}
}

// Extracts only the isolated canonical subsection, never arbitrary YAML.
func readPinnedFrontendFloors(t *testing.T, raw string) map[string]triggerFloor {
	t.Helper()
	_, section, ok := strings.Cut(raw, "\n  trigger_floors:\n")
	if !ok {
		t.Fatal("pinned frontend applicability trigger table is missing")
	}
	rows, _, ok := strings.Cut(section, "\n  skip_requires:")
	if !ok {
		t.Fatal("pinned frontend applicability trigger table is not bounded")
	}
	pattern := regexp.MustCompile(`^    ([a-z][a-z0-9_]*): \{ materiality: (L[1-4]), workflow: (W[1-3]_[a-z]+) \}$`)
	expected := make(map[string]triggerFloor, 20)
	for _, line := range strings.Split(rows, "\n") {
		match := pattern.FindStringSubmatch(line)
		if len(match) != 4 || expected[match[1]].Trigger != "" {
			t.Fatalf("invalid or duplicate pinned frontend trigger row: %q", line)
		}
		expected[match[1]] = triggerFloor{Materiality: match[2], Trigger: match[1], Workflow: match[3]}
	}
	if len(expected) != 20 || len(frontendMaterialityFloors) != len(expected) {
		t.Fatalf("frontend trigger cardinality mismatch: YAML %d, projection %d, want 20", len(expected), len(frontendMaterialityFloors))
	}
	return expected
}
