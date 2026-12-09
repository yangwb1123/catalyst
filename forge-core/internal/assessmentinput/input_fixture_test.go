//go:build unix

package assessmentinput

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

const (
	inputGoldenFile        = "assessment-input-alignment-preview-v1.json"
	inputGoldenAPI         = "forgeos.governance.assessment-input-alignment-fixture/v1"
	inputGoldenScope       = "synthetic_input_provenance_no_current_graph_final_assessment_or_g3"
	inputGoldenSHA         = "0eb284392767a317ca35d1fd1f2c71cbe352f3f8db9f911b7b1462028f8a56b5"
	inputGoldenManifestSHA = "3e55d12ccfab46dd8c7c32be8479810a602c915dab93e260a4b96a0947e83ae4"
	inputGoldenReportSHA   = "ade6bbc44cdbd917a3fb6665a41ae796e87448cf8cba24645fd6805eef888442"
)

type inputGolden struct {
	APIVersion        string                 `json:"api_version"`
	Capture           string                 `json:"capture_base64url"`
	ChangeID          string                 `json:"change_id"`
	ContextPackage    string                 `json:"context_package_base64url"`
	ContextRequest    string                 `json:"context_request_base64url"`
	DesignManifest    string                 `json:"design_manifest_base64url"`
	DesignNodes       []inputGoldenNode      `json:"design_nodes"`
	DesignSources     []inputGoldenSource    `json:"design_sources"`
	Expected          string                 `json:"expected_preview_base64url"`
	FixtureScope      string                 `json:"fixture_scope"`
	IndexPrerequisite string                 `json:"index_fixture_sha256"`
	Participants      inputGoldenParticipant `json:"participants"`
}

type inputGoldenNode struct {
	NodeID string   `json:"node_id"`
	Paths  []string `json:"paths"`
	Reason string   `json:"reason"`
	Status string   `json:"status"`
}

type inputGoldenSource struct {
	Content string `json:"content_base64url"`
	Path    string `json:"path"`
}

type inputGoldenParticipant struct {
	AssessorRef          string `json:"assessor_ref"`
	DeclaredMinimum      string `json:"declared_minimum"`
	PrincipalDesignerRef string `json:"principal_designer_ref"`
}

func TestFrozenInputAlignmentReplayWithoutGit(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	raw := readInputFixture(t, inputGoldenFile)
	if len(raw) > 128<<10 || inputDigest(raw) != inputGoldenSHA {
		t.Fatal("frozen assessment-input fixture drifted")
	}
	var saved inputGolden
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	reencoded, err := json.Marshal(saved)
	if err != nil || !bytes.Equal(reencoded, raw) || saved.APIVersion != inputGoldenAPI ||
		saved.FixtureScope != inputGoldenScope || saved.IndexPrerequisite != inputIndexDigest {
		t.Fatal("frozen assessment-input wrapper changed shape or scope")
	}
	expected := inputDecodeB64(t, saved.Expected)
	request := saved.request(t)
	spine := inputSnapshot(t, request.ProjectProduction)
	if spine.Snapshot.SourceManifestSHA256 != inputGoldenManifestSHA || inputDigest(expected) != inputGoldenReportSHA {
		t.Fatal("fixture capture or report lost its pinned identity")
	}
	if err := Replay(expected, request); err != nil {
		t.Fatalf("cold offline replay: %v", err)
	}
	fields := inputJSON(t, expected)
	if fields["authority"] != "none" || fields["assessment_receipt"] != nil || fields["g3_eligible"] != false {
		t.Fatal("recorded preview issued a receipt or authority")
	}
}

func (saved inputGolden) request(t *testing.T) Request {
	t.Helper()
	native := inputNativeRequest(t)
	native.ProjectProduction = inputDecodeB64(t, saved.Capture)
	req := Request{
		ProjectProduction: native.ProjectProduction, ChangeID: saved.ChangeID,
		ContextPackage: inputDecodeB64(t, saved.ContextPackage), ContextRequest: inputDecodeB64(t, saved.ContextRequest),
		DesignManifest: inputDecodeB64(t, saved.DesignManifest), Graph: buildInputIndex(t, native),
		Participants: ParticipantInput{
			DeclaredMinimum: saved.Participants.DeclaredMinimum, AssessorRef: saved.Participants.AssessorRef,
			PrincipalDesignerRef: saved.Participants.PrincipalDesignerRef,
		},
	}
	for _, node := range saved.DesignNodes {
		req.DesignNodes = append(req.DesignNodes, DesignNodeInput{
			NodeID: node.NodeID, Paths: node.Paths, Reason: node.Reason, Status: node.Status,
		})
	}
	for _, source := range saved.DesignSources {
		req.DesignSources = append(req.DesignSources, DesignSource{Path: source.Path, Content: inputDecodeB64(t, source.Content)})
	}
	return req
}

// Explicit fixture recording only, to a previously nonexistent absolute path:
// FORGE_WRITE_ASSESSMENT_INPUT_FIXTURE=/abs/new.json go test ./internal/assessmentinput -run '^TestGenerateAssessmentInputFixture$' -count=1
func TestGenerateAssessmentInputFixture(t *testing.T) {
	destination := os.Getenv("FORGE_WRITE_ASSESSMENT_INPUT_FIXTURE")
	if destination == "" {
		t.Skip("frozen assessment-input recording is opt-in")
	}
	if !filepath.IsAbs(destination) || filepath.Clean(destination) != destination {
		t.Fatal("fixture destination must be a clean absolute path")
	}
	request := newInputIntegrationFixture(t).request
	report, err := Build(request)
	if err != nil {
		t.Fatal(err)
	}
	if err := Replay(report, request); err != nil {
		t.Fatal(err)
	}
	saved := recordInputFixture(request, report)
	raw, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	writeInputFixture(t, destination, raw)
}

func recordInputFixture(request Request, report []byte) inputGolden {
	encode := base64.RawURLEncoding.EncodeToString
	saved := inputGolden{
		APIVersion: inputGoldenAPI, Capture: encode(request.ProjectProduction), ChangeID: request.ChangeID,
		ContextPackage: encode(request.ContextPackage), ContextRequest: encode(request.ContextRequest),
		DesignManifest: encode(request.DesignManifest), Expected: encode(report), FixtureScope: inputGoldenScope,
		IndexPrerequisite: inputIndexDigest, Participants: inputGoldenParticipant{
			AssessorRef: request.Participants.AssessorRef, DeclaredMinimum: request.Participants.DeclaredMinimum,
			PrincipalDesignerRef: request.Participants.PrincipalDesignerRef,
		},
	}
	for _, row := range request.DesignNodes {
		saved.DesignNodes = append(saved.DesignNodes, inputGoldenNode{
			NodeID: row.NodeID, Paths: row.Paths, Reason: row.Reason, Status: row.Status,
		})
	}
	for _, src := range request.DesignSources {
		saved.DesignSources = append(saved.DesignSources, inputGoldenSource{Content: encode(src.Content), Path: src.Path})
	}
	return saved
}

func writeInputFixture(t *testing.T, destination string, raw []byte) {
	t.Helper()
	out, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := out.Write(raw)
	closeErr := out.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatalf("write frozen assessment-input recording: write=%v close=%v", writeErr, closeErr)
	}
}
