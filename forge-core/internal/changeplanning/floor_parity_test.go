package changeplanning

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func TestFloorBackendParityAgainstPinnedYAML(t *testing.T) {
	raw := loadFloorSources(t)[backendPolicyPath].raw
	if rawDigest(raw) != backendPolicySHA256 {
		t.Fatal("pinned backend bytes changed")
	}
	pattern := regexp.MustCompile(`(?m)^    ([a-z_]+): \{ materiality: (L[0-4]), workflow: (W[0-3]_[a-z]+) \}$`)
	entries := pattern.FindAllStringSubmatch(string(raw), -1)
	if len(entries) != len(backendMaterialityFloors) {
		t.Fatalf("backend trigger cardinality mismatch: YAML has %d", len(entries))
	}
	for _, entry := range entries {
		level := backendMaterialityFloors[entry[1]]
		if level != entry[2] || routingProfileID(level) != entry[3] {
			t.Errorf("backend trigger %s differs from pinned floor: %s/%s", entry[1], entry[2], entry[3])
		}
	}
}

func TestFloorWorkflowParityAgainstPinnedYAML(t *testing.T) {
	raw := loadFloorSources(t)[workflowPolicyPath].raw
	if rawDigest(raw) != workflowPolicySHA256 {
		t.Fatal("pinned workflow bytes changed")
	}
	text := string(raw)
	line := regexp.MustCompile(`(?m)^risk_floor: \{ (.*) \}$`).FindStringSubmatch(text)
	if len(line) != 2 {
		t.Fatal("pinned risk floor not found")
	}
	riskFloor := splitInlineYAML(line[1])
	profiles := readPinnedRoutingProfiles(text)
	if len(riskFloor) != len(routingProfileIDs) || len(profiles) != 4 {
		t.Fatal("pinned workflow profile cardinality mismatch")
	}
	for _, pair := range riskFloor {
		level, id, ok := strings.Cut(pair, ": ")
		expected, found := profiles[id]
		if !ok || !found || !reflect.DeepEqual(knownRoutingProfile(level), &expected) {
			t.Errorf("routing floor %q differs from pinned profile %+v", pair, expected)
		}
	}
}

// This checks canonical subsections of the exact pinned files, not arbitrary YAML.
func readPinnedRoutingProfiles(text string) map[string]routingProfile {
	pattern := regexp.MustCompile(`(?m)^  - id: (W[0-3]_[a-z]+)\n` +
		`    rank: [0-3]\n    required_workflows: \[(.*)\]\n    required_gates: \[(.*)\]\n` +
		`    required_reviewers: \[(.*)\]\n    proof_obligations: \[(.*)\]\n    human_gate_required: (true|false)$`)
	profiles := make(map[string]routingProfile)
	for _, entry := range pattern.FindAllStringSubmatch(text, -1) {
		profiles[entry[1]] = routingProfile{
			ID: entry[1], RequiredWorkflows: splitInlineYAML(entry[2]), RequiredGates: splitInlineYAML(entry[3]),
			RequiredReviewers: splitInlineYAML(entry[4]), ProofObligations: splitInlineYAML(entry[5]),
			HumanGateRequired: entry[6] == "true",
		}
	}
	return profiles
}

func splitInlineYAML(value string) []string {
	if value == "" {
		return []string{}
	}
	return strings.Split(value, ", ")
}
