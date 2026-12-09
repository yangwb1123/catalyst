package adrdecisioncontext

import (
	"slices"
	"strings"
	"testing"

	"forgeos/forge-core/internal/adrv2"
)

func TestDriverComparisonDoesNotUseMissingOrPartialReferencesAsChange(t *testing.T) {
	const accepted = "postgresql"
	const proposed = "mongodb"
	baseline := []string{"driver:stable"}
	for _, tc := range []struct {
		name        string
		baseline    []string
		inventory   *DriverInventory
		basis, want string
	}{
		{"missing", baseline, nil, basisUnknown, investigateDrivers},
		{"partial changed", baseline, &DriverInventory{[]string{"driver:other"}, false}, basisUnknown, investigateDrivers},
		{"no signed baseline", nil, &DriverInventory{[]string{"driver:other"}, true}, basisUnknown, investigateDrivers},
		{"no declared current", baseline, &DriverInventory{nil, true}, basisUnknown, investigateDrivers},
		{"equal ordered declarations", baseline, &DriverInventory{baseline, true}, basisSame, respectAccepted},
		{"declared change", baseline, &DriverInventory{[]string{"driver:other"}, true}, basisDifferent, requireSuperseding},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveDrivers(accepted, proposed, tc.baseline, tc.inventory)
			if got.Basis != tc.basis || got.Recommendation != tc.want || got.CurrentIDs == nil {
				t.Fatalf("unexpected driver reference comparison: %+v", got)
			}
		})
	}
	if result := resolveDrivers(accepted, accepted, nil, nil); result.Basis != basisNoConflict || result.Recommendation != respectAccepted {
		t.Fatalf("same option is not a replacement conflict: %+v", result)
	}
}

func TestDriverInventoryAndSignedOptionProfileRejectAmbiguity(t *testing.T) {
	for _, bad := range [][]string{{"driver:z", "driver:a"}, {"driver:a", "driver:a"}, {"Driver:bad"}, {strings.Repeat("x", 161)}} {
		if err := validateCurrentDrivers(&DriverInventory{ClaimIDs: bad}); err == nil {
			t.Fatalf("invalid driver refs accepted: %q", bad)
		}
	}
	alts := []adrv2.Alternative{{AlternativeID: "mongodb", Disposition: "rejected"}, {AlternativeID: "postgresql", Disposition: "candidate"}}
	for _, bad := range [][]string{{}, {"database-option:mongodb"}, {"database-option:mongodb", "database-option:postgresql"}} {
		if option, err := selectedDatabaseOption(bad, alts); err == nil || option != "" {
			t.Fatalf("invalid typed option accepted: %q / %v", option, err)
		}
	}
	if got, err := selectedDatabaseOption([]string{"database-option:postgresql"}, alts); err != nil || got != "postgresql" {
		t.Fatalf("expected exact signed typed option, got %q / %v", got, err)
	}
}

func TestSuppliedHeadProfileIsBoundedNotAnAuthenticator(t *testing.T) {
	base := testHeadData()
	if err := validateHeadData(base); err != nil {
		t.Fatalf("well-shaped detached synthetic head should pass shape only: %v", err)
	}
	for _, mutate := range []func(*HeadObservation){
		func(h *HeadObservation) { h.StateSHA256 = strings.Repeat("F", 64) },
		func(h *HeadObservation) { h.ObservedAtUnixMS = h.AcceptedAtUnixMS - 1 },
		func(h *HeadObservation) { h.ExpiresAtUnixMS = &h.ObservedAtUnixMS },
		func(h *HeadObservation) { h.Context = strings.Repeat("x", maxDecisionContent+1) },
		func(h *HeadObservation) { h.Context = "\xff" },
		func(h *HeadObservation) { slices.Reverse(h.ScopeRefs) },
		func(h *HeadObservation) { slices.Reverse(h.Alternatives) },
	} {
		value := testHeadData()
		mutate(&value)
		if err := validateHeadData(value); err == nil {
			t.Fatal("invalid shaped observation entered the data projector")
		}
	}
}

func testHeadData() HeadObservation {
	digest := strings.Repeat("a", 64)
	return HeadObservation{ADRID: "ADR-0001", AcceptanceID: "detached-claim-only",
		DocumentName: "ADR-0001-synthetic.md", StateSHA256: digest, HeadSetSHA256: digest, SourcePhysicalSHA256: digest,
		SourceBodySHA256: digest, SourceSelfSHA256: digest, ProposalBindingSHA256: digest, AcceptanceSHA256: digest,
		AcceptedAtUnixMS: 10, ObservedAtUnixMS: 20, Context: "Context", Decision: "Decision", DecisionNarrative: "Details",
		Consequences: "Consequences", ScopeRefs: []string{"database-engine:checkout", "database-option:postgresql"},
		Alternatives: []adrv2.Alternative{
			{AlternativeID: "mongodb", Description: "Description", Disposition: "rejected", Rationale: "Rationale"},
			{AlternativeID: "postgresql", Description: "Description", Disposition: "candidate", Rationale: "Rationale"},
		},
	}
}
