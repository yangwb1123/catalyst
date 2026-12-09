//go:build unix

package sourcealignedindex

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"forgeos/forge-core/internal/eventtopology"
	"forgeos/forge-core/internal/releaseworkflowlexical"
)

const (
	overlayGoldenPath       = "../../../docs/contracts/fixtures/source-aligned-observation-overlay-v1.json"
	overlayGoldenAPI        = "forgeos.governance.source-aligned-observation-overlay-fixture/v1"
	overlayGoldenSemantics  = "frozen_synthetic_release_and_event_declarations_not_current_or_g3_eligible"
	overlayEventPrereqSHA   = "95eeff8892a3aea23bab2074657ab59ca94326d99f0028d439e0a1a084fbc138"
	overlayGoldenSHA        = "34890039303bfbf388815970e2840328f620d5278c1def2a56eec98aa5fc2319"
	overlayGoldenReportSHA  = "07fa13c3f068a62b6201b7389b4b836b414854e4b7baa3b79d062ac949cf24ec"
	overlayGoldenCaptureSHA = "5882f75773d5292b372bc04c773a2fdbfda6e5140bd9327d1185ca752b28de1a"
	overlayGoldenManifest   = "ed43eb8f3f7918e3af462641171d247b9bb3654f6011fe89441d78e1a78f1f60"
)

type observationOverlayGolden struct {
	APIVersion                       string `json:"api_version"`
	BaseHTTPFixtureSHA256            string `json:"base_http_fixture_sha256"`
	EventTopologyFixtureSHA256       string `json:"event_topology_fixture_sha256"`
	ExpectedOverlayBase64URL         string `json:"expected_overlay_base64url"`
	FixtureSemantics                 string `json:"fixture_semantics"`
	ProjectSourceProductionBase64URL string `json:"project_source_production_base64url"`
	ReleaseWorkflowBase64URL         string `json:"release_workflow_base64url"`
}

func TestObservationOverlayFrozenReplayWithoutGit(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	wrapper := readOverlayFixtureFile(t, overlayGoldenPath)
	if len(wrapper) == 0 || len(wrapper) > 2<<20 || digestBytes(wrapper) != overlayGoldenSHA {
		t.Fatal("overlay fixture outside its byte bound or not the exact frozen recording")
	}
	var fixture observationOverlayGolden
	if err := json.Unmarshal(wrapper, &fixture); err != nil {
		t.Fatal(err)
	}
	canonical, err := json.Marshal(fixture)
	if err != nil || !bytes.Equal(canonical, wrapper) || fixture.APIVersion != overlayGoldenAPI ||
		fixture.BaseHTTPFixtureSHA256 != impactGoldenSHA256 || fixture.EventTopologyFixtureSHA256 != overlayEventPrereqSHA ||
		fixture.FixtureSemantics != overlayGoldenSemantics {
		t.Fatal("overlay fixture metadata is not canonical or changed the exact prerequisites")
	}
	inputs, expected := decodeOverlayGolden(t, fixture)
	capture := fixtureSpine(t, inputs.request.ProjectProduction)
	if digestBytes(expected) != overlayGoldenReportSHA || digestBytes(inputs.request.ProjectProduction) != overlayGoldenCaptureSHA ||
		capture.Snapshot.SourceManifestSHA256 != overlayGoldenManifest {
		t.Fatal("frozen expected overlay, capture, or manifest digest drifted")
	}
	assertOverlayGoldenReplay(t, inputs, expected)
	if ReplayObservationOverlay(append(bytes.Clone(expected), '\n'), inputs.request, inputs.inputs) == nil {
		t.Fatal("replay accepted a noncanonical expected wire")
	}
}

func decodeOverlayGolden(t *testing.T, fixture observationOverlayGolden) (overlayIntegrationFixture, []byte) {
	t.Helper()
	baseRaw := readOverlayFixtureFile(t, impactGoldenPath)
	eventRaw := readOverlayFixtureFile(t, filepath.Join("..", "..", "..", overlayTestEvent))
	if digestBytes(baseRaw) != fixture.BaseHTTPFixtureSHA256 || digestBytes(eventRaw) != fixture.EventTopologyFixtureSHA256 {
		t.Fatal("overlay replay requires the exact frozen v2 and event inputs")
	}
	request, _ := decodeImpactGolden(t, baseRaw).requests(t)
	request.ProjectProduction = decodeAlignedBase64(t, fixture.ProjectSourceProductionBase64URL)
	release := decodeAlignedBase64(t, fixture.ReleaseWorkflowBase64URL)
	sources := map[string][]byte{releaseworkflowlexical.WorkflowPath: release}
	inputs := OverlayInputs{ReleaseWorkflow: release, Event: decodeOverlayGoldenEvent(t, eventRaw, sources)}
	result := overlayIntegrationFixture{request: request, inputs: inputs, sources: sources}
	return result, decodeAlignedBase64(t, fixture.ExpectedOverlayBase64URL)
}

func decodeOverlayGoldenEvent(t *testing.T, raw []byte, sources map[string][]byte) *EventOverlayInput {
	t.Helper()
	var recording struct {
		Documents []struct {
			Path   string `json:"path"`
			Source string `json:"source_base64url"`
		} `json:"documents"`
		ExpectedConsumerRoles []string               `json:"expected_consumer_roles"`
		RegistryPath          string                 `json:"registry_path"`
		RegistrySource        string                 `json:"registry_source_base64url"`
		Sender                eventtopology.Endpoint `json:"sender"`
	}
	if err := json.Unmarshal(raw, &recording); err != nil {
		t.Fatal(err)
	}
	sources[recording.RegistryPath] = decodeAlignedBase64(t, recording.RegistrySource)
	result := &EventOverlayInput{
		RegistryPath: recording.RegistryPath, RegistrySource: sources[recording.RegistryPath],
		Sender: recording.Sender, ExpectedConsumerRoles: recording.ExpectedConsumerRoles,
	}
	for _, document := range recording.Documents {
		sources[document.Path] = decodeAlignedBase64(t, document.Source)
		result.Documents = append(result.Documents, eventtopology.DocumentSource{Path: document.Path, Source: sources[document.Path]})
	}
	return result
}

func assertOverlayGoldenReplay(t *testing.T, fixture overlayIntegrationFixture, expected []byte) {
	t.Helper()
	index := buildExtendedFixture(t, fixture.request)
	actual, err := BuildObservationOverlay(index, fixture.request.ProjectProduction, fixture.inputs)
	if err != nil || !bytes.Equal(actual, expected) || ReplayObservationOverlay(expected, fixture.request, fixture.inputs) != nil {
		t.Fatalf("isolated sources did not cold-rebuild the frozen overlay: %v", err)
	}
	var report overlayObservedReport
	if err := json.Unmarshal(expected, &report); err != nil {
		t.Fatal(err)
	}
	envelope := fixtureSpine(t, fixture.request.ProjectProduction)
	assertOverlayReportScope(t, report, envelope, index.JSON())
	assertOverlayNativeAttachments(t, fixture, report.Attachments, envelope)
	if ReplayObservationOverlay(reSealOverlayG3(t, expected), fixture.request, fixture.inputs) == nil {
		t.Fatal("replay accepted a newly sealed G3 promotion")
	}
}

// Regenerate only by explicit request; this never overwrites a frozen fixture:
// FORGE_WRITE_SOURCE_ALIGNED_OVERLAY_FIXTURE=/abs/new.json go test ./internal/sourcealignedindex -run '^TestGenerateObservationOverlayFixture$' -count=1
func TestGenerateObservationOverlayFixture(t *testing.T) {
	destination := os.Getenv("FORGE_WRITE_SOURCE_ALIGNED_OVERLAY_FIXTURE")
	if destination == "" {
		t.Skip("frozen overlay recording is explicitly opt-in")
	}
	if !filepath.IsAbs(destination) || filepath.Clean(destination) != destination {
		t.Fatal("fixture destination must be a clean absolute path to a new file")
	}
	fixture := newOverlayIntegrationFixture(t)
	index := buildExtendedFixture(t, fixture.request)
	raw, err := BuildObservationOverlay(index, fixture.request.ProjectProduction, fixture.inputs)
	if err != nil {
		t.Fatal(err)
	}
	encode := base64.RawURLEncoding.EncodeToString
	golden := observationOverlayGolden{
		APIVersion: overlayGoldenAPI, BaseHTTPFixtureSHA256: impactGoldenSHA256, EventTopologyFixtureSHA256: overlayEventPrereqSHA,
		ExpectedOverlayBase64URL: encode(raw), FixtureSemantics: overlayGoldenSemantics,
		ProjectSourceProductionBase64URL: encode(fixture.request.ProjectProduction),
		ReleaseWorkflowBase64URL:         encode(fixture.inputs.ReleaseWorkflow),
	}
	replayed, expected := decodeOverlayGolden(t, golden)
	assertOverlayGoldenReplay(t, replayed, expected)
	writeOverlayGolden(t, destination, golden)
}

func writeOverlayGolden(t *testing.T, destination string, value observationOverlayGolden) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	target, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := target.Write(raw)
	closeErr := target.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatalf("write frozen overlay recording: write=%v close=%v", writeErr, closeErr)
	}
}
