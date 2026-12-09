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
	httpDeltaRecordingPath  = "../../../docs/contracts/fixtures/source-bound-openapi-declared-compatibility-v1.json"
	httpDeltaRecordingAPI   = "forgeos.governance.openapi-declared-compatibility-fixture/v1"
	httpDeltaRecordingScope = "synthetic_same_head_selected_document_breaking_not_deployed_behavior"
	httpDeltaRecordingSHA   = "22dc6d1f25de8dacbe936209f11c0715533fa8d00f0b422e9b3467beedeb0bed"
	httpDeltaReportSHA      = "5627657ff40ebbfb11ac6bd4cf785228fa0c950afa80cc3d536836ba1cfebff3"
)

type httpDeltaRecording struct {
	APIVersion   string                `json:"api_version"`
	Baseline     httpDeltaRecordedSide `json:"baseline"`
	Candidate    httpDeltaRecordedSide `json:"candidate"`
	Expected     string                `json:"expected_report_base64url"`
	FixtureScope string                `json:"fixture_scope"`
	Profile      string                `json:"profile"`
	SelectedPath string                `json:"selected_path"`
}

type httpDeltaRecordedSide struct {
	Capture string `json:"capture_base64url"`
	Source  string `json:"source_base64url"`
}

func TestFrozenHTTPCompatibilityReplayWithoutGit(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	raw, err := os.ReadFile(httpDeltaRecordingPath)
	if err != nil || len(raw) > 256<<10 || rawDigest(raw) != httpDeltaRecordingSHA {
		t.Fatalf("frozen OpenAPI comparison wrapper missing or changed: %v", err)
	}
	var record httpDeltaRecording
	if err := json.Unmarshal(raw, &record); err != nil {
		t.Fatal(err)
	}
	canonical, err := json.Marshal(record)
	if err != nil || !bytes.Equal(raw, canonical) || record.APIVersion != httpDeltaRecordingAPI ||
		record.FixtureScope != httpDeltaRecordingScope || record.Profile != OpenAPI31PayloadDeclarations {
		t.Fatal("frozen compatibility wrapper changed format or scope")
	}
	request := HTTPCompatibilityRequest{
		Baseline:  record.Baseline.request(t, record.SelectedPath, record.Profile),
		Candidate: record.Candidate.request(t, record.SelectedPath, record.Profile),
	}
	expected := decodeFixtureBase64(t, record.Expected)
	if rawDigest(expected) != httpDeltaReportSHA || ReplayHTTPCompatibility(expected, request) != nil {
		t.Fatal("frozen OpenAPI compatibility did not survive exact offline replay")
	}
	_, report := mustHTTPCompatibility(t, request, "breaking")
	assertDeltaNativeSide(t, request.Baseline, report.Baseline)
	assertDeltaNativeSide(t, request.Candidate, report.Candidate)
	assertDeltaSameHEAD(t, request, report)
}

func (side httpDeltaRecordedSide) request(t *testing.T, path, profile string) Request {
	t.Helper()
	return Request{ProjectProduction: decodeFixtureBase64(t, side.Capture), ContractSource: decodeFixtureBase64(t, side.Source),
		Path: path, Profile: profile}
}

// Explicit recording only, in a previously absent absolute path:
// FORGE_WRITE_OPENAPI_COMPATIBILITY_FIXTURE=/abs/new.json go test ./internal/apicontractlexical -run '^TestGenerateHTTPCompatibilityFixture$' -count=1
func TestGenerateHTTPCompatibilityFixture(t *testing.T) {
	destination := os.Getenv("FORGE_WRITE_OPENAPI_COMPATIBILITY_FIXTURE")
	if destination == "" {
		t.Skip("frozen OpenAPI comparison recording is opt-in")
	}
	if !filepath.IsAbs(destination) || filepath.Clean(destination) != destination {
		t.Fatal("fixture destination must be a single clean absolute path")
	}
	request := newHTTPDeltaCorpus(t).breakingPair(t)
	report, _ := mustHTTPCompatibility(t, request, "breaking")
	if err := ReplayHTTPCompatibility(report, request); err != nil {
		t.Fatal(err)
	}
	encode := base64.RawURLEncoding.EncodeToString
	save := func(side Request) httpDeltaRecordedSide {
		return httpDeltaRecordedSide{Capture: encode(side.ProjectProduction), Source: encode(side.ContractSource)}
	}
	raw, err := json.Marshal(httpDeltaRecording{
		APIVersion: httpDeltaRecordingAPI, Baseline: save(request.Baseline), Candidate: save(request.Candidate),
		Expected: encode(report), FixtureScope: httpDeltaRecordingScope, Profile: request.Baseline.Profile,
		SelectedPath: request.Baseline.Path,
	})
	if err != nil {
		t.Fatal(err)
	}
	writeHTTPDeltaRecording(t, destination, raw)
}

func writeHTTPDeltaRecording(t *testing.T, destination string, raw []byte) {
	t.Helper()
	handle, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := handle.Write(raw)
	closeErr := handle.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatalf("record OpenAPI compatibility fixture: write=%v close=%v", writeErr, closeErr)
	}
}
