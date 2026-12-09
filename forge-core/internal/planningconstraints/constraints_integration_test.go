//go:build unix

package planningconstraints

import (
	"bytes"
	"slices"
	"testing"

	"forgeos/forge-core/internal/assessmentinput"
	"forgeos/forge-core/internal/changeplanning"
)

func TestPlanningConstraintsIntegrationReplaysExactControlOrder(t *testing.T) {
	request := newConstraintsFixture(t).request
	raw, report := buildConstraintsIntegration(t, request)
	if err := Replay(raw, request); err != nil || Replay(append(bytes.Clone(raw), '\n'), request) == nil {
		t.Fatalf("exact canonical replay failed: %v", err)
	}
	assertConstraintRefs(t, report, request)
	assertNativeSealBindings(t, raw, request)
	assertConstraintTopology(t, report)
	assertConstraintFloorL4(t, report)
	assertConstraintMutations(t, raw, request)
}

func TestPlanningConstraintsRejectsIndividuallyValidUnsharedPreimages(t *testing.T) {
	fixture := newConstraintsFixture(t)
	for _, candidate := range []struct {
		name string
		edit func(*Request)
	}{
		{"other captured context", func(req *Request) { req.Planning.ContextPath = constraintsOtherContext }},
		{"other captured design", func(req *Request) { req.Planning.DesignPath = constraintsOtherDesign }},
		{"other change", func(req *Request) { req.Planning.ChangeID = "another-valid-change" }},
	} {
		t.Run(candidate.name, func(t *testing.T) {
			req := fixture.request
			candidate.edit(&req)
			assertValidUpstreamInputs(t, req)
			assertConstraintRejected(t, req)
		})
	}
}

func TestPlanningConstraintsExactCaptureRequiredEvenWithSameHEAD(t *testing.T) {
	fixture := newConstraintsFixture(t)
	before, _ := buildConstraintsIntegration(t, fixture.request)
	fixture.repo.write(t, "docs/fixture/unselected.md", []byte("Synthetic unrelated worktree drift.\n"))
	afterCapture := fixture.repo.capture(t)
	original := constraintsDecodeCapture(t, fixture.request.Planning.ProjectProduction)
	changed := constraintsDecodeCapture(t, afterCapture)
	if original.Snapshot.SourceManifest.SourceRevision != changed.Snapshot.SourceManifest.SourceRevision ||
		original.Snapshot.SourceManifestSHA256 == changed.Snapshot.SourceManifestSHA256 {
		t.Fatal("fixture failed to create a different capture on the same HEAD")
	}
	mismatch := fixture.request
	mismatch.Assessment.ProjectProduction = afterCapture
	assertValidUpstreamInputs(t, mismatch)
	assertConstraintRejected(t, mismatch)
	mismatch.Planning.ProjectProduction = afterCapture
	rebound, report := buildConstraintsIntegration(t, mismatch)
	if bytes.Equal(before, rebound) || Replay(before, mismatch) == nil || Replay(rebound, mismatch) != nil {
		t.Fatal("same-HEAD recapture did not require exact rebinding")
	}
	assertConstraintRefs(t, report, mismatch)
}

func TestPlanningConstraintsPreservesSeparateRiskAndMaterialityFloors(t *testing.T) {
	req := newConstraintsFixture(t).request
	req.Planning.Floor.BackendTriggers = nil
	_, report := buildConstraintsIntegration(t, req)
	assertConstraintReview(t, report, "undetermined", "undetermined", nil)
	req.Planning.Risk.Hazards = constraintsHighHazard()
	_, report = buildConstraintsIntegration(t, req)
	if report.Obligations.HighestKnownRisk != "high" || report.Obligations.MinimumWorkflow != "W0_direct" ||
		report.Obligations.MinimumMateriality != "L0" || report.Obligations.EffectiveMateriality != "unknown" {
		t.Fatal("declared high hazard escalated a workflow/materiality floor")
	}
	assertConstraintReview(t, report, "required", "required", []string{"declared_high_or_critical_hazard"})
	req.Planning.Floor.DeclaredMinimum = ""
	req.Assessment.Participants.DeclaredMinimum = "L3"
	assertValidUpstreamInputs(t, req)
	assertConstraintRejected(t, req)
	req.Planning.Floor.BackendTriggers = []string{"production_data"}
	req.Assessment.Participants.AssessorRef = req.Assessment.Participants.PrincipalDesignerRef
	_, report = buildConstraintsIntegration(t, req)
	if report.Obligations.SeparationOfDuties.IdentityStatus != "declared_identity_conflict" ||
		report.Obligations.SeparationOfDuties.Requirement != "required" {
		t.Fatal("declared assessor/principal-designer conflict escaped separation obligation")
	}
	if !slices.Equal(report.Obligations.HumanApproval.Reasons, []string{
		"declared_high_or_critical_hazard", "workflow_policy_floor",
	}) {
		t.Fatal("when both independently apply, known reasons must not mask one another")
	}
}

func assertValidUpstreamInputs(t *testing.T, req Request) {
	t.Helper()
	if _, err := changeplanning.Build(req.Planning); err != nil {
		t.Fatalf("independent planning preview should still be valid: %v", err)
	}
	if _, err := assessmentinput.Build(req.Assessment); err != nil {
		t.Fatalf("independent assessment preview should still be valid: %v", err)
	}
}

func assertConstraintRejected(t *testing.T, req Request) {
	t.Helper()
	if raw, err := Build(req); err == nil || raw != nil {
		t.Fatalf("unbound/contradictory input emitted constraints: %v", err)
	}
}
