package adrdeclarationlexical

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"forgeos/forge-core/internal/adrv2"
)

func TestAuthoredReferenceFamiliesStaySeparate(t *testing.T) {
	affected := "graph-node-" + strings.Repeat("a", 64)
	frontmatter := adrv2.Frontmatter{
		AffectedNodeIDs: []string{affected}, ApproverRefs: []string{"approver"},
		AssumptionClaimIDs: []string{"assumption"}, ContextClaimIDs: []string{"context"},
		DecisionDriverClaimIDs: []string{"driver"}, EvidenceRecordIDs: []string{"evidence"},
		ImplementationRefs: []string{"docs/example.md#L3"}, OwnerRefs: []string{"owner"},
		ScopeRefs: []string{"scope"}, Supersedes: []string{"ADR-9000"},
	}
	raw, err := json.Marshal(authored(frontmatter).References)
	if err != nil {
		t.Fatal(err)
	}
	var actual map[string][]string
	if err := json.Unmarshal(raw, &actual); err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"affected_node_ids": {affected}, "approver_refs": {"approver"},
		"assumption_claim_ids": {"assumption"}, "context_claim_ids": {"context"},
		"decision_driver_claim_ids": {"driver"}, "evidence_record_ids": {"evidence"},
		"implementation_refs": {"docs/example.md#L3"}, "owner_refs": {"owner"},
		"scope_refs": {"scope"}, "supersedes": {"ADR-9000"},
	}
	if !reflect.DeepEqual(want, actual) {
		t.Fatalf("reference categories changed: got %v, want %v", actual, want)
	}
}
