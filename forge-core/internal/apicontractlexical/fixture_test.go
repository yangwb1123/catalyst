//go:build unix

package apicontractlexical

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

const (
	fixtureAPI       = "forgeos.governance.source-bound-api-event-declarations-fixture/v1"
	fixtureSemantics = "frozen_synthetic_capture_with_real_event_schema_and_synthetic_http_contract"
	eventSourcePin   = "f72e3a73bde93b815b2f6b4588184d0902c3da13f61bf4df7554bf7e60e0f2e4"
)

type contractFixture struct {
	APIVersion                 string                     `json:"api_version"`
	FixtureSemantics           string                     `json:"fixture_semantics"`
	ProjectProductionBase64URL string                     `json:"project_source_production_base64url"`
	Selections                 []contractFixtureSelection `json:"selections"`
}

type contractFixtureSelection struct {
	ExpectedBase64URL string `json:"expected_projection_base64url"`
	Path              string `json:"path"`
	Profile           string `json:"profile"`
	SourceBase64URL   string `json:"raw_source_base64url"`
}

func TestFrozenBoundContractReplays(t *testing.T) {
	filename := filepath.Join("..", "..", "..", "docs", "contracts", "fixtures", "source-bound-api-event-declarations-v1.json")
	raw, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	fixture := decodeContractFixture(t, raw)
	production := decodeFixtureBase64(t, fixture.ProjectProductionBase64URL)
	for _, selected := range fixture.Selections {
		request := Request{
			ProjectProduction: production, Path: selected.Path, Profile: selected.Profile,
			ContractSource: decodeFixtureBase64(t, selected.SourceBase64URL),
		}
		if request.Profile == ClosedEventEnvelope202012 && rawDigest(request.ContractSource) != eventSourcePin {
			t.Fatal("bound event sample is not the exact frozen repository schema")
		}
		wire := decodeFixtureBase64(t, selected.ExpectedBase64URL)
		if err := Replay(wire, request); err != nil {
			t.Fatalf("frozen contract replay: %v", err)
		}
		checkContractOutput(t, wire, request)
	}
}

func decodeContractFixture(t *testing.T, raw []byte) contractFixture {
	t.Helper()
	var fixture contractFixture
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	canonical, err := json.MarshalIndent(fixture, "", "  ")
	if err != nil || !bytes.Equal(raw, append(canonical, '\n')) {
		t.Fatal("noncanonical or expanded contract fixture wrapper")
	}
	if fixture.APIVersion != fixtureAPI || fixture.FixtureSemantics != fixtureSemantics ||
		len(fixture.Selections) != 2 ||
		fixture.Selections[0].Profile != ClosedEventEnvelope202012 || fixture.Selections[0].Path != eventPath ||
		fixture.Selections[1].Profile != OpenAPI31PayloadDeclarations || fixture.Selections[1].Path != openAPITestPath {
		t.Fatal("contract fixture has incorrect declared source provenance or profile")
	}
	return fixture
}

func decodeFixtureBase64(t *testing.T, encoded string) []byte {
	t.Helper()
	result, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil || base64.RawURLEncoding.EncodeToString(result) != encoded {
		t.Fatal("contract fixture member is not canonical unpadded Base64URL")
	}
	return result
}

func TestRecordFrozenBoundContract(t *testing.T) {
	output := os.Getenv("FORGE_RECORD_API_EVENT_DECLARATION_FIXTURE")
	if output == "" {
		t.Skip("explicit scratch fixture output not requested")
	}
	requests := captureContractRequests(t)
	encode := base64.RawURLEncoding.EncodeToString
	fixture := contractFixture{
		APIVersion: fixtureAPI, FixtureSemantics: fixtureSemantics,
		ProjectProductionBase64URL: encode(requests[0].ProjectProduction),
	}
	for _, request := range requests {
		wire, err := Project(request)
		if err != nil {
			t.Fatal(err)
		}
		checkContractOutput(t, wire, request)
		fixture.Selections = append(fixture.Selections, contractFixtureSelection{
			ExpectedBase64URL: encode(wire), Path: request.Path,
			Profile: request.Profile, SourceBase64URL: encode(request.ContractSource),
		})
	}
	raw, err := json.MarshalIndent(fixture, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(output, append(raw, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}
