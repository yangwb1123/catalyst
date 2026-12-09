//go:build unix

package planningconstraints

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"
	"testing"

	"forgeos/forge-core/internal/changeplanning"
	"forgeos/forge-core/internal/projectsnapshot"
)

func captureFrontendPolicy(t *testing.T, fixture *constraintsFixture, raw []byte) {
	t.Helper()
	before := constraintsDecodeCapture(t, fixture.request.Planning.ProjectProduction).Snapshot
	fixture.repo.write(t, frontendPolicyPathForTest, raw)
	capture := fixture.repo.capture(t)
	after := constraintsDecodeCapture(t, capture).Snapshot
	if before.SourceManifest.SourceRevision != after.SourceManifest.SourceRevision ||
		before.SourceManifestSHA256 == after.SourceManifestSHA256 {
		t.Fatal("fixture failed to change the captured policy without moving HEAD")
	}
	evidence := slices.DeleteFunc(slices.Clone(fixture.request.Planning.Evidence),
		func(input changeplanning.SourceInput) bool { return input.Path == frontendPolicyPathForTest })
	evidence = append(evidence, changeplanning.SourceInput{Path: frontendPolicyPathForTest, Content: raw})
	slices.SortFunc(evidence, func(a, b changeplanning.SourceInput) int { return cmp.Compare(a.Path, b.Path) })
	fixture.request.Planning.Evidence = evidence
	fixture.request.Planning.ProjectProduction, fixture.request.Assessment.ProjectProduction = capture, capture
}

func frontendConstraintsRequest(request Request, triggers []string) RequestV2 {
	return RequestV2{Planning: changeplanning.RequestV2{Request: request.Planning, FrontendTriggers: triggers},
		Assessment: request.Assessment}
}

func buildFrontendConstraints(t *testing.T, req RequestV2) ([]byte, observedFrontendConstraints) {
	t.Helper()
	raw, err := BuildV2(req)
	if err != nil {
		t.Fatal(err)
	}
	decoded := decodeConstraintJSON(t, raw)
	if !bytes.Equal(raw, resealFrontendForTest(t, decoded, frontendControlDomain)) ||
		ReplayV2(raw, req) != nil || ReplayV2(append(bytes.Clone(raw), '\n'), req) == nil {
		t.Fatal("v2 canonical report/domain or exact replay drifted")
	}
	var observed observedFrontendConstraints
	if err := json.Unmarshal(raw, &observed); err != nil {
		t.Fatal(err)
	}
	if observed.APIVersion != frontendControlAPIForTest || observed.FrontendFloor == nil ||
		observed.Obligations.EffectiveMateriality != "unknown" || observed.ExecutionReady || observed.G3Eligible ||
		observed.AuthorizationDecision != "none" || observed.AssessmentJoinStatus != "not_performed" ||
		!observed.RequiresInvestigation || observed.FreshnessStatus != "unknown" {
		t.Fatal("frontend extension promoted its advisory policy floor to authority or a final assessment")
	}
	return raw, observed
}

func assertFrontendWitness(t *testing.T, fixture constraintsFixture, got *observedFrontendFloor, triggers []string, raw []byte) {
	t.Helper()
	if got == nil || got.Status != "declared_bound" || got.PolicyProof == nil ||
		got.PolicyProof.Path != frontendPolicyPathForTest || got.PolicyProof.Bytes != int64(len(raw)) ||
		got.PolicyProof.ContentSHA256 != frontendPolicyHashForTest || constraintsTestDigest(raw) != frontendPolicyHashForTest {
		t.Fatal("frontend declarations did not carry the fixed policy byte witness")
	}
	source := constraintsDecodeCapture(t, fixture.request.Planning.ProjectProduction).Snapshot.SourceManifest.Entries
	entry := slices.IndexFunc(source, func(e projectsnapshot.Entry) bool { return e.Path == frontendPolicyPathForTest })
	if entry < 0 || source[entry].Kind != "regular" || source[entry].EntrySHA256 != got.PolicyProof.EntrySHA256 ||
		source[entry].PathSHA256 != got.PolicyProof.PathSHA256 || source[entry].Bytes != got.PolicyProof.Bytes ||
		source[entry].ContentSHA256 == nil || *source[entry].ContentSHA256 != got.PolicyProof.ContentSHA256 {
		t.Fatal("frontend policy witness did not bind the exact regular capture entry")
	}
	assertFrontendTriggerRows(t, got.TriggerFloors, triggers)
}

func assertFrontendTriggerRows(t *testing.T, rows []observedFrontendTrigger, triggers []string) {
	t.Helper()
	if len(rows) != len(triggers) {
		t.Fatalf("frontend trigger evidence count = %d, want %d", len(rows), len(triggers))
	}
	expected := map[string][2]string{
		"component_change":      {"L1", "W1_standard"},
		"page_or_route":         {"L2", "W2_assured"},
		"accessibility":         {"L2", "W2_assured"},
		"multi_role_permission": {"L3", "W3_systemic"},
		"destructive_user_data": {"L4", "W3_systemic"},
	}
	for i, name := range triggers {
		floor := expected[name]
		if rows[i] != (observedFrontendTrigger{Trigger: name, Materiality: floor[0], Workflow: floor[1]}) {
			t.Fatalf("frontend trigger evidence[%d] = %+v, want %q %v", i, rows[i], name, floor)
		}
	}
}

func assertFrontendObligations(t *testing.T, report observedFrontendConstraints, human, independent bool) {
	t.Helper()
	required := func(value bool) string {
		if value {
			return "required"
		}
		return "undetermined"
	}
	floor := report.Obligations
	if floor.HumanApproval.Requirement != required(human) ||
		floor.HumanApproval.EvidenceStatus != "not_evaluated" ||
		floor.IndependentRiskReview.Requirement != required(independent) ||
		floor.SeparationOfDuties.IdentityStatus != "unverified" {
		t.Fatal("frontend floor lost its review obligation or manufactured approval/identity evidence")
	}
}

func frontendPlanningReport(t *testing.T, req RequestV2) map[string]any {
	t.Helper()
	raw, err := changeplanning.BuildV2(req.Planning)
	if err != nil {
		t.Fatal(err)
	}
	return decodeConstraintJSON(t, raw)
}

func assertFrontendRejected(t *testing.T, req RequestV2) {
	t.Helper()
	if output, err := changeplanning.BuildV2(req.Planning); err == nil || output != nil {
		t.Fatal("planner accepted declarations without exact frontend policy evidence")
	}
	if output, err := BuildV2(req); err == nil || output != nil {
		t.Fatal("constraints accepted declarations without exact frontend policy evidence")
	}
}

func resealFrontendForTest(t *testing.T, decoded map[string]any, domain string) []byte {
	t.Helper()
	decoded["report_sha256"] = ""
	decoded["report_sha256"] = constraintsTestDigest(append([]byte(domain), canonicalConstraintJSON(t, decoded)...))
	return canonicalConstraintJSON(t, decoded)
}
