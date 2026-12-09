//go:build unix

package eventtopology

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

const (
	eventPathRecordingFile  = "../../../docs/contracts/fixtures/source-bound-declared-event-impact-paths-v1.json"
	eventPathRecordingAPI   = "forgeos.governance.declared-event-impact-paths-fixture/v1"
	eventPathRecordingScope = "synthetic_source_bound_event_paths_not_delivery_or_system_impact"
	eventPathRecordingSHA   = "cf64e217b1d68a017d5bb1d2a039fbb119c4573ec4ac21ab851a21127a0e2f5d"
	eventPathReportSHA      = "6f378edb3750079c5d16eb814f9fa0aee35d8998e88163ad7242fa2106e27a82"
	eventPathManifestSHA    = "5ef6188347d2c7cca3b0ce441aee114cc0275aa2cf7069dacc65fe1bf4de6f5c"
)

type eventPathRecording struct {
	APIVersion    string                 `json:"api_version"`
	Capture       string                 `json:"capture_base64url"`
	Documents     []eventPathDocumentRaw `json:"documents"`
	Expected      string                 `json:"expected_paths_base64url"`
	FixtureScope  string                 `json:"fixture_scope"`
	HandoffPath   string                 `json:"handoff_path"`
	HandoffSource string                 `json:"handoff_source_base64url"`
	Routes        []eventPathRouteRaw    `json:"routes"`
	Seeds         []Endpoint             `json:"seeds"`
}

type eventPathDocumentRaw struct {
	Path   string `json:"path"`
	Source string `json:"source_base64url"`
}

type eventPathRouteRaw struct {
	ExpectedConsumerRoles []string `json:"expected_consumer_roles"`
	RegistryPath          string   `json:"registry_path"`
	RegistrySource        string   `json:"registry_source_base64url"`
	Sender                Endpoint `json:"sender"`
}

func TestFrozenDeclaredEventPathReplayWithoutGit(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	raw, err := os.ReadFile(eventPathRecordingFile)
	if err != nil || len(raw) > 256<<10 || rawDigest(raw) != eventPathRecordingSHA {
		t.Fatalf("frozen event path wrapper missing or changed: %v", err)
	}
	var saved eventPathRecording
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	canonical, err := json.Marshal(saved)
	if err != nil || !bytes.Equal(raw, canonical) || saved.APIVersion != eventPathRecordingAPI ||
		saved.FixtureScope != eventPathRecordingScope {
		t.Fatal("frozen event path fixture changed shape or scope")
	}
	req := saved.request(t)
	expected := decodeEventPathRecording(t, saved.Expected)
	if rawDigest(expected) != eventPathReportSHA || ReplayDeclaredEventPaths(expected, req) != nil {
		t.Fatal("offline recorder path did not survive exact replay")
	}
	var report declaredPathReport
	if err := json.Unmarshal(expected, &report); err != nil {
		t.Fatal(err)
	}
	assertRecordedDeclaredPath(t, report)
}

func assertRecordedDeclaredPath(t *testing.T, report declaredPathReport) {
	t.Helper()
	if report.SourceManifestSHA256 != eventPathManifestSHA || report.G3Eligible ||
		report.Authority != "none" || report.SystemImpactStatus != "unknown" || report.ActualConsumerStatus != "not_observed" {
		t.Fatal("frozen path changed manifest, impact, actual consumer or authority state")
	}
	var longPath bool
	for _, entry := range report.Seeds {
		for _, path := range entry.Paths {
			longPath = longPath || path.Distance == 3
		}
	}
	if len(report.Edges) != 3 || !longPath {
		t.Fatal("expected bounded two-application-edge chain plus one handoff")
	}
}

func (saved eventPathRecording) request(t *testing.T) DeclaredPathRequest {
	t.Helper()
	request := DeclaredPathRequest{
		ProjectProduction: decodeEventPathRecording(t, saved.Capture),
		HandoffPath:       saved.HandoffPath, HandoffSource: decodeEventPathRecording(t, saved.HandoffSource),
		Seeds: saved.Seeds,
	}
	for _, item := range saved.Documents {
		request.Documents = append(request.Documents, DocumentSource{Path: item.Path, Source: decodeEventPathRecording(t, item.Source)})
	}
	for _, route := range saved.Routes {
		request.Routes = append(request.Routes, DeclaredRouteInput{
			ExpectedConsumerRoles: route.ExpectedConsumerRoles, RegistryPath: route.RegistryPath,
			RegistrySource: decodeEventPathRecording(t, route.RegistrySource), Sender: route.Sender,
		})
	}
	return request
}

func decodeEventPathRecording(t *testing.T, value string) []byte {
	t.Helper()
	strict := base64.RawURLEncoding.Strict()
	output, err := strict.DecodeString(value)
	if err != nil || len(output) == 0 || strict.EncodeToString(output) != value {
		t.Fatal("frozen event path member must be exact unpadded Base64URL")
	}
	return output
}

// Opt in only; create a new path without replacing existing fixtures:
// FORGE_WRITE_DECLARED_EVENT_PATH_FIXTURE=/abs/new.json go test ./internal/eventtopology -run '^TestGenerateDeclaredEventPathFixture$' -count=1
func TestGenerateDeclaredEventPathFixture(t *testing.T) {
	destination := os.Getenv("FORGE_WRITE_DECLARED_EVENT_PATH_FIXTURE")
	if destination == "" {
		t.Skip("frozen event path recording is opt-in")
	}
	if !filepath.IsAbs(destination) || filepath.Clean(destination) != destination {
		t.Fatal("recording destination must be a clean absolute path")
	}
	request := capturedDeclaredPathFixture(t)
	report, err := TraceDeclaredEventPaths(request)
	if err != nil || ReplayDeclaredEventPaths(report, request) != nil {
		t.Fatalf("cannot reproduce exact event path recording: %v", err)
	}
	raw, err := json.Marshal(recordEventPaths(request, report))
	if err != nil {
		t.Fatal(err)
	}
	writeEventPathRecording(t, destination, raw)
}

func recordEventPaths(request DeclaredPathRequest, report []byte) eventPathRecording {
	encode := base64.RawURLEncoding.EncodeToString
	saved := eventPathRecording{
		APIVersion: eventPathRecordingAPI, Capture: encode(request.ProjectProduction), Expected: encode(report),
		FixtureScope: eventPathRecordingScope, HandoffPath: request.HandoffPath,
		HandoffSource: encode(request.HandoffSource), Seeds: request.Seeds,
	}
	for _, item := range request.Documents {
		saved.Documents = append(saved.Documents, eventPathDocumentRaw{Path: item.Path, Source: encode(item.Source)})
	}
	for _, route := range request.Routes {
		saved.Routes = append(saved.Routes, eventPathRouteRaw{
			ExpectedConsumerRoles: route.ExpectedConsumerRoles, RegistryPath: route.RegistryPath,
			RegistrySource: encode(route.RegistrySource), Sender: route.Sender,
		})
	}
	return saved
}

func writeEventPathRecording(t *testing.T, destination string, raw []byte) {
	t.Helper()
	handle, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := handle.Write(raw)
	closeErr := handle.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatalf("record event paths: write=%v close=%v", writeErr, closeErr)
	}
}
