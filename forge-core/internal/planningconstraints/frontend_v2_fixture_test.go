//go:build unix

package planningconstraints

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"forgeos/forge-core/internal/changeplanning"
)

const (
	frontendGoldenFile  = "docs/contracts/fixtures/planning-control-constraints-preview-v2.json"
	frontendGoldenAPI   = "forgeos.governance.planning-control-constraints-fixture/v2"
	frontendGoldenScope = "synthetic_frontend_floor_raises_known_policy_obligations_without_gates_or_approval"
	frontendGoldenSHA   = "a5fcb1b8c8d9a23bf05b55df029f39d2d92f1631a46cd5b9bdcc3c8ac3ebe840"
	frontendGoldenV1    = "f67f39881a4df145db1796077a7ae56ae33845df677f4fa7c9bce327746c076d"
	frontendGoldenV2    = "edb05402b15cc03cb6a8e279c66de2cf2af0b167968e1f3de7367fb4b4a76687"
)

type frontendGolden struct {
	APIVersion       string           `json:"api_version"`
	Baseline         constraintGolden `json:"baseline"`
	Expected         string           `json:"expected_report_v2_base64url"`
	FixtureScope     string           `json:"fixture_scope"`
	FrontendTriggers []string         `json:"frontend_triggers"`
}

func TestFrozenFrontendFloorReplaysBothVersionsWithoutGit(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	raw := constraintsReadRepo(t, frontendGoldenFile)
	if len(raw) > 256<<10 || constraintsTestDigest(raw) != frontendGoldenSHA {
		t.Fatal("frozen frontend composition changed bytes")
	}
	var saved frontendGolden
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	canonical, err := json.Marshal(saved)
	if err != nil || !bytes.Equal(canonical, raw) || saved.APIVersion != frontendGoldenAPI ||
		saved.FixtureScope != frontendGoldenScope || !slices.Equal(saved.FrontendTriggers, frontendGoldenSelection()) {
		t.Fatal("frozen frontend fixture changed shape or scope")
	}
	v1 := decodeGoldenConstraintBytes(t, saved.Baseline.Expected)
	v2 := decodeGoldenConstraintBytes(t, saved.Expected)
	if constraintsTestDigest(v1) != frontendGoldenV1 || constraintsTestDigest(v2) != frontendGoldenV2 {
		t.Fatal("frozen frontend legacy/new report drift")
	}
	request := saved.Baseline.request(t)
	setFrontendGoldenBackend(&request)
	frontend := frontendConstraintsRequest(request, saved.FrontendTriggers)
	if Replay(v1, request) != nil || ReplayV2(v2, frontend) != nil ||
		Replay(v2, request) == nil || ReplayV2(v1, frontend) == nil {
		t.Fatal("exact offline replay or version separation failed")
	}
	checkFrozenFrontendRaisesOnlyPolicyFloor(t, v1, v2)
}

func checkFrozenFrontendRaisesOnlyPolicyFloor(t *testing.T, before, after []byte) {
	t.Helper()
	var legacy, review constraintWire
	if json.Unmarshal(before, &legacy) != nil || json.Unmarshal(after, &review) != nil ||
		legacy.FrontendFloor != nil || review.FrontendFloor == nil || review.FrontendFloor.PolicyProof == nil ||
		legacy.Obligations.MinimumMateriality != "L1" || legacy.Obligations.HumanApproval.Requirement != "undetermined" ||
		review.Obligations.MinimumMateriality != "L4" || review.Obligations.HumanApproval.Requirement != "required" ||
		review.AuthorizationDecision != "none" || review.G3Eligible || review.ExecutionReady ||
		review.AssessmentJoinStatus != "not_performed" {
		t.Fatal("frozen frontend evidence either failed to raise the known floor or promoted a control decision")
	}
}

func frontendGoldenSelection() []string {
	return []string{"form_or_table", "regulated_commitment"}
}

func setFrontendGoldenBackend(request *Request) {
	request.Planning.Floor = changeplanning.FloorRequest{
		DeclaredMinimum: "L0", BackendTriggers: []string{"backend_behavior"},
	}
}

// Opt-in only; emits a new fixture without replacing any recordings:
// FORGE_WRITE_FRONTEND_FLOOR_FIXTURE=/abs/new.json go test ./internal/planningconstraints -run '^TestGenerateFrontendFloorFixture$' -count=1
func TestGenerateFrontendFloorFixture(t *testing.T) {
	destination := os.Getenv("FORGE_WRITE_FRONTEND_FLOOR_FIXTURE")
	if destination == "" {
		t.Skip("frozen frontend recording is opt-in")
	}
	if !filepath.IsAbs(destination) || filepath.Clean(destination) != destination {
		t.Fatal("fixture destination must be one clean absolute path")
	}
	fixture := newConstraintsFixture(t)
	rawPolicy := constraintsReadRepo(t, ".agent/engineering/frontend-design-gates.yml")
	captureFrontendPolicy(t, &fixture, rawPolicy)
	setFrontendGoldenBackend(&fixture.request)
	legacy := fixture.request
	v1, err := Build(legacy)
	if err != nil {
		t.Fatal(err)
	}
	selected := frontendGoldenSelection()
	current := frontendConstraintsRequest(legacy, selected)
	v2, err := BuildV2(current)
	if err != nil {
		t.Fatal(err)
	}
	checkFrozenFrontendRaisesOnlyPolicyFloor(t, v1, v2)
	record := frontendGolden{
		APIVersion: frontendGoldenAPI, Baseline: recordConstraintFixture(legacy, v1),
		Expected: base64.RawURLEncoding.EncodeToString(v2), FixtureScope: frontendGoldenScope, FrontendTriggers: selected,
	}
	raw, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	writeConstraintRecording(t, destination, raw)
}
