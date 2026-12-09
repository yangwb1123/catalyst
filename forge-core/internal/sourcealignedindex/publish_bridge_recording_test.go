//go:build unix

package sourcealignedindex

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

const (
	publishBridgeRecordingPath  = "../../../docs/contracts/fixtures/source-bound-http-event-impact-paths-v1.json"
	publishBridgeRecordingAPI   = "forgeos.governance.http-event-impact-paths-fixture/v1"
	publishBridgeRecordingScope = "synthetic_direct_go_declaration_and_event_path_not_runtime"
	publishBridgeRecordingSHA   = "86e992288d8bfe7084f47bffe43dbc7b6d9bd9f315a6deccf5848518c9721d6d"
	publishBridgeReportSHA      = "424f70eb7900c52ed8de5679d4a0d038e19e2b8fe9eb66557c33f260008e7588"
	publishBridgeManifestSHA    = "e4801ad871a4d47c6176bf3f3939a9e2163c796010ebb161ad9f6a2ffccfb495"
)

type publishBridgeRecording struct {
	APIVersion       string            `json:"api_version"`
	AssociationPath  string            `json:"association_path"`
	AssociationRaw   string            `json:"association_source_base64url"`
	Capture          string            `json:"capture_base64url"`
	EventFixtureSHA  string            `json:"event_fixture_sha256"`
	Expected         string            `json:"expected_report_base64url"`
	FixtureScope     string            `json:"fixture_scope"`
	HTTPFixtureSHA   string            `json:"http_fixture_sha256"`
	HTTPSelector     ContractOperation `json:"http_selector"`
	RouteBindingPath string            `json:"route_binding_path"`
	RouteBindingRaw  string            `json:"route_binding_source_base64url"`
}

func TestFrozenHTTPEventBridgeReplayWithoutGit(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	raw := readOverlayFixtureFile(t, publishBridgeRecordingPath)
	if len(raw) > 256<<10 || digestBytes(raw) != publishBridgeRecordingSHA {
		t.Fatal("frozen HTTP/event bridge recording drifted")
	}
	var recorded publishBridgeRecording
	if err := json.Unmarshal(raw, &recorded); err != nil {
		t.Fatal(err)
	}
	canonical, err := json.Marshal(recorded)
	if err != nil || !bytes.Equal(raw, canonical) || recorded.APIVersion != publishBridgeRecordingAPI ||
		recorded.FixtureScope != publishBridgeRecordingScope || recorded.HTTPFixtureSHA != impactGoldenSHA256 ||
		recorded.EventFixtureSHA != publishBridgeEventArchiveSHA256 {
		t.Fatal("frozen bridge wrapper changed scope or upstream archive identity")
	}
	extended, request := recorded.requests(t)
	capture := fixtureSpine(t, extended.ProjectProduction)
	expected := decodeAlignedBase64(t, recorded.Expected)
	if capture.Snapshot.SourceManifestSHA256 != publishBridgeManifestSHA ||
		digestBytes(expected) != publishBridgeReportSHA || ReplayHTTPEventBridge(expected, extended, request) != nil {
		t.Fatal("frozen bridge did not survive exact offline replay")
	}
	checkArchivedPublishBridge(t, expected)
}

func (record publishBridgeRecording) requests(t *testing.T) (ExtendedRequest, HTTPEventBridgeRequest) {
	t.Helper()
	_, extended, request := publishBridgeInputs(t)
	capture := decodeAlignedBase64(t, record.Capture)
	extended.ProjectProduction, request.ProjectProduction = capture, capture
	request.HTTPSelector = record.HTTPSelector
	request.RouteBindingPath, request.RouteBindingSource = record.RouteBindingPath, decodeAlignedBase64(t, record.RouteBindingRaw)
	request.AssociationPath, request.AssociationSource = record.AssociationPath, decodeAlignedBase64(t, record.AssociationRaw)
	return extended, request
}

func checkArchivedPublishBridge(t *testing.T, expected []byte) {
	t.Helper()
	var view httpEventBridgeWire
	if err := json.Unmarshal(expected, &view); err != nil {
		t.Fatal(err)
	}
	if view.HTTPPrefix == nil || len(view.HTTPPrefix.Steps) != 3 ||
		view.Bridge == nil || view.EventMatch == nil || view.Bridge.Relation != "declared_publish_association" ||
		view.TraceStatus != "declared_cross_surface_paths_observed" ||
		view.SystemImpactStatus != "unknown" || view.DeliveryStatus != "not_observed" || view.G3Eligible ||
		view.Authority != "none" || !view.RequiresInvestigation {
		t.Fatal("frozen bridge lost its lexical linkage or expanded its authority")
	}
	var hasLongSuffix bool
	for _, path := range view.EventMatch.Paths {
		hasLongSuffix = hasLongSuffix || path.Distance == 3
	}
	if !hasLongSuffix {
		t.Fatal("frozen event suffix lost its reproducible three-step path")
	}
}

// Opt-in recording only; never overwrites a previous fixture:
// FORGE_WRITE_HTTP_EVENT_BRIDGE_FIXTURE=/abs/new.json go test ./internal/sourcealignedindex -run '^TestGenerateHTTPEventBridgeFixture$' -count=1
func TestGenerateHTTPEventBridgeFixture(t *testing.T) {
	destination := os.Getenv("FORGE_WRITE_HTTP_EVENT_BRIDGE_FIXTURE")
	if destination == "" {
		t.Skip("frozen HTTP/event bridge recording is opt-in")
	}
	if !filepath.IsAbs(destination) || filepath.Clean(destination) != destination {
		t.Fatal("fixture destination must be an absolute clean path")
	}
	fixture := newPublishBridgeIntegrationFixture(t)
	request := fixture.Bridge
	report, err := TraceHTTPEventBridge(fixture.Index, request)
	if err != nil {
		t.Fatal(err)
	}
	if err := ReplayHTTPEventBridge(report, fixture.Extended, request); err != nil {
		t.Fatal(err)
	}
	checkArchivedPublishBridge(t, report)
	encode := base64.RawURLEncoding.EncodeToString
	raw, err := json.Marshal(publishBridgeRecording{
		APIVersion: publishBridgeRecordingAPI, AssociationPath: request.AssociationPath,
		AssociationRaw: encode(request.AssociationSource), Capture: encode(request.ProjectProduction),
		EventFixtureSHA: publishBridgeEventArchiveSHA256, Expected: encode(report), FixtureScope: publishBridgeRecordingScope,
		HTTPFixtureSHA: impactGoldenSHA256, HTTPSelector: request.HTTPSelector,
		RouteBindingPath: request.RouteBindingPath, RouteBindingRaw: encode(request.RouteBindingSource),
	})
	if err != nil {
		t.Fatal(err)
	}
	writePublishBridgeRecording(t, destination, raw)
}

func writePublishBridgeRecording(t *testing.T, destination string, raw []byte) {
	t.Helper()
	handle, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := handle.Write(raw)
	closeErr := handle.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatalf("write HTTP/event bridge recording: write=%v close=%v", writeErr, closeErr)
	}
}
