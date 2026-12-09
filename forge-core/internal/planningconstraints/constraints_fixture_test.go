//go:build unix

package planningconstraints

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"forgeos/forge-core/internal/assessmentinput"
	"forgeos/forge-core/internal/changeplanning"
)

const (
	constraintsGoldenFile     = "docs/contracts/fixtures/planning-control-constraints-preview-v1.json"
	constraintsGoldenAPI      = "forgeos.governance.planning-control-constraints-fixture/v1"
	constraintsGoldenScope    = "synthetic_declared_backend_floor_no_live_gates_or_approval"
	constraintsGoldenSHA      = "0441a8ee11bc3baea05a22f3184e8dfbfa5b071d4e2b83e0eaabc8f4330cda10"
	constraintsGoldenReport   = "90f406d8fb6517cc1316721da3277baea1a6ce4b12839d63d8902cce1af5e90c"
	constraintsGoldenManifest = "934b2f993bc4ad5f0ade0102613399679674bdb450ace28332681c7b095d7569"
)

type constraintGolden struct {
	APIVersion     string                   `json:"api_version"`
	Capture        string                   `json:"capture_base64url"`
	ContextPackage string                   `json:"context_package_base64url"`
	ContextRequest string                   `json:"context_request_base64url"`
	DesignManifest string                   `json:"design_manifest_base64url"`
	DesignNodes    []constraintGoldenSlot   `json:"design_nodes"`
	DesignSources  []constraintGoldenSource `json:"design_sources"`
	Expected       string                   `json:"expected_report_base64url"`
	FixtureScope   string                   `json:"fixture_scope"`
	PlanningFiles  []constraintGoldenSource `json:"planning_files"`
}

type constraintGoldenSlot struct {
	NodeID string   `json:"node_id"`
	Paths  []string `json:"paths"`
	Reason string   `json:"reason"`
	Status string   `json:"status"`
}

type constraintGoldenSource struct {
	Content string `json:"content_base64url"`
	Path    string `json:"path"`
}

func TestFrozenPlanningConstraintsReplayWithoutGit(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	raw := constraintsReadRepo(t, constraintsGoldenFile)
	if len(raw) > 128<<10 || constraintsTestDigest(raw) != constraintsGoldenSHA {
		t.Fatal("frozen planning-constraints fixture drifted")
	}
	var saved constraintGolden
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(saved)
	if err != nil || !bytes.Equal(encoded, raw) || saved.APIVersion != constraintsGoldenAPI || saved.FixtureScope != constraintsGoldenScope {
		t.Fatal("frozen fixture no longer represents the exact inert scope")
	}
	request := saved.request(t)
	captured := constraintsDecodeCapture(t, request.Assessment.ProjectProduction)
	expected := decodeGoldenConstraintBytes(t, saved.Expected)
	if captured.Snapshot.SourceManifestSHA256 != constraintsGoldenManifest ||
		constraintsTestDigest(expected) != constraintsGoldenReport {
		t.Fatal("frozen report or capture manifest checksum drifted")
	}
	if err := Replay(expected, request); err != nil {
		t.Fatalf("exact offline replay: %v", err)
	}
	assertNativeSealBindings(t, expected, request)
	// The independent shape oracle checks the already successful full replay.
	actual := decodeConstraintJSON(t, expected)
	if actual["authorization_decision"] != "none" || actual["execution_ready"] != false || actual["g3_eligible"] != false {
		t.Fatal("preview became executable or approved")
	}
}

func (saved constraintGolden) request(t *testing.T) Request {
	t.Helper()
	capture := decodeGoldenConstraintBytes(t, saved.Capture)
	evidence := make([]changeplanning.SourceInput, 0, len(saved.PlanningFiles))
	for _, source := range saved.PlanningFiles {
		evidence = append(evidence, changeplanning.SourceInput{Path: source.Path, Content: decodeGoldenConstraintBytes(t, source.Content)})
	}
	assessment := assessmentinput.Request{
		ProjectProduction: capture, ChangeID: constraintsFixtureChange,
		ContextRequest: decodeGoldenConstraintBytes(t, saved.ContextRequest),
		ContextPackage: decodeGoldenConstraintBytes(t, saved.ContextPackage),
		DesignManifest: decodeGoldenConstraintBytes(t, saved.DesignManifest),
		Participants: assessmentinput.ParticipantInput{
			AssessorRef: "person:reviewer", PrincipalDesignerRef: "person:designer",
		},
	}
	for _, slot := range saved.DesignNodes {
		assessment.DesignNodes = append(assessment.DesignNodes, assessmentinput.DesignNodeInput{
			NodeID: slot.NodeID, Paths: slot.Paths, Reason: slot.Reason, Status: slot.Status,
		})
	}
	for _, source := range saved.DesignSources {
		assessment.DesignSources = append(assessment.DesignSources, assessmentinput.DesignSource{
			Path: source.Path, Content: decodeGoldenConstraintBytes(t, source.Content),
		})
	}
	return Request{Planning: makeConstraintsPlanning(capture, evidence), Assessment: assessment}
}

func decodeGoldenConstraintBytes(t *testing.T, value string) []byte {
	t.Helper()
	decoder := base64.RawURLEncoding.Strict()
	content, err := decoder.DecodeString(value)
	if err != nil || len(content) == 0 || decoder.EncodeToString(content) != value {
		t.Fatal("expected exact unpadded fixture bytes")
	}
	return content
}

// Opt-in only; records a new file without replacing any existing fixture.
// FORGE_WRITE_PLANNING_CONSTRAINTS_FIXTURE=/abs/new.json go test ./internal/planningconstraints -run '^TestGeneratePlanningConstraintsFixture$' -count=1
func TestGeneratePlanningConstraintsFixture(t *testing.T) {
	destination := os.Getenv("FORGE_WRITE_PLANNING_CONSTRAINTS_FIXTURE")
	if destination == "" {
		t.Skip("frozen planning-constraints fixture recording is opt-in")
	}
	if !filepath.IsAbs(destination) || filepath.Clean(destination) != destination {
		t.Fatal("fixture destination must be one clean absolute path")
	}
	request := newConstraintsFixture(t).request
	report, err := Build(request)
	if err != nil {
		t.Fatal(err)
	}
	if err := Replay(report, request); err != nil {
		t.Fatal(err)
	}
	record := recordConstraintFixture(request, report)
	raw, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	writeConstraintRecording(t, destination, raw)
}

func recordConstraintFixture(request Request, report []byte) constraintGolden {
	encode := base64.RawURLEncoding.EncodeToString
	a := request.Assessment
	saved := constraintGolden{
		APIVersion: constraintsGoldenAPI, FixtureScope: constraintsGoldenScope,
		Capture: encode(a.ProjectProduction), ContextPackage: encode(a.ContextPackage),
		ContextRequest: encode(a.ContextRequest), DesignManifest: encode(a.DesignManifest), Expected: encode(report),
	}
	for _, slot := range a.DesignNodes {
		saved.DesignNodes = append(saved.DesignNodes, constraintGoldenSlot{
			NodeID: slot.NodeID, Paths: slot.Paths, Reason: slot.Reason, Status: slot.Status,
		})
	}
	for _, source := range a.DesignSources {
		saved.DesignSources = append(saved.DesignSources, constraintGoldenSource{Content: encode(source.Content), Path: source.Path})
	}
	for _, source := range request.Planning.Evidence {
		saved.PlanningFiles = append(saved.PlanningFiles, constraintGoldenSource{Content: encode(source.Content), Path: source.Path})
	}
	return saved
}

func writeConstraintRecording(t *testing.T, destination string, raw []byte) {
	t.Helper()
	handle, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := handle.Write(raw)
	closeErr := handle.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatalf("record constraint fixture: write=%v close=%v", writeErr, closeErr)
	}
}
