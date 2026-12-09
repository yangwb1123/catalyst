//go:build linux

package releaseworkflowlexical

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

const (
	fixtureAPI       = "forgeos.governance.source-bound-release-workflow-declarations-fixture/v1"
	fixtureSemantics = "frozen_synthetic_git_capture_of_exact_checked_in_release_planning_source"
	fixtureSourceSHA = "42342a74ce979fbf2eb46e2220d56bc770e6e40133e77037041cff2eaa8b43d3"
)

type workflowFixture struct {
	APIVersion                  string `json:"api_version"`
	ExpectedProjectionBase64URL string `json:"expected_projection_base64url"`
	FixtureSemantics            string `json:"fixture_semantics"`
	ProjectProductionBase64URL  string `json:"project_source_production_base64url"`
	SourceBase64URL             string `json:"raw_source_base64url"`
}

func TestFrozenReleaseWorkflowReplaysWithoutCapture(t *testing.T) {
	filename := filepath.Join("..", "..", "..", "docs", "contracts", "fixtures", "source-bound-release-workflow-declarations-v1.json")
	body, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	fixture := readWorkflowFixture(t, body)
	raw := decodeWorkflowFixtureMember(t, fixture.SourceBase64URL)
	production := decodeWorkflowFixtureMember(t, fixture.ProjectProductionBase64URL)
	expected := decodeWorkflowFixtureMember(t, fixture.ExpectedProjectionBase64URL)
	if rawDigest(raw) != fixtureSourceSHA {
		t.Fatal("sample does not contain the exact frozen repository workflow source")
	}
	if err := Replay(expected, production, raw); err != nil {
		t.Fatal(err)
	}
	var wire projectionWire
	if err := json.Unmarshal(expected, &wire); err != nil {
		t.Fatal(err)
	}
	checkEvidence(t, wire, production, raw)
	if len(wire.Workflow.Phases) != 2 || len(wire.Workflow.Phases[0].Emits)+len(wire.Workflow.Phases[1].Emits) != 5 {
		t.Fatal("frozen declared stage and output path counts changed")
	}
}

func readWorkflowFixture(t *testing.T, body []byte) workflowFixture {
	t.Helper()
	var fixture workflowFixture
	if err := json.Unmarshal(body, &fixture); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.MarshalIndent(fixture, "", "  ")
	if err != nil || !bytes.Equal(body, append(encoded, '\n')) ||
		fixture.APIVersion != fixtureAPI || fixture.FixtureSemantics != fixtureSemantics {
		t.Fatal("frozen fixture framing and declared source provenance must be exact")
	}
	return fixture
}

func decodeWorkflowFixtureMember(t *testing.T, encoded string) []byte {
	t.Helper()
	raw, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil || base64.RawURLEncoding.EncodeToString(raw) != encoded {
		t.Fatal("frozen fixture member is not canonical unpadded Base64URL")
	}
	return raw
}

func TestRecordFrozenReleaseWorkflow(t *testing.T) {
	path := os.Getenv("FORGE_RECORD_RELEASE_WORKFLOW_FIXTURE")
	if path == "" {
		t.Skip("explicit scratch fixture output not requested")
	}
	raw := checkedInWorkflow(t)
	production := captureFixture(t, WorkflowPath, raw, false)
	projected, err := Project(production, raw)
	if err != nil {
		t.Fatal(err)
	}
	encode := base64.RawURLEncoding.EncodeToString
	fixture := workflowFixture{
		APIVersion: fixtureAPI, FixtureSemantics: fixtureSemantics, SourceBase64URL: encode(raw),
		ProjectProductionBase64URL: encode(production), ExpectedProjectionBase64URL: encode(projected),
	}
	body, err := json.MarshalIndent(fixture, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(body, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}
