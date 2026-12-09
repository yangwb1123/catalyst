package datalifecycleplan

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"forgeos/forge-core/internal/sourceevidence"
)

func TestFrozenEmployeePreviewWithoutGit(t *testing.T) {
	const file = "../../../docs/contracts/fixtures/data-lifecycle-employee-synthetic/expected-preview.json"
	const fixtureSHA = "2505a9bbf47b97a43232b85997e722e122442cc568f711fd9a6579da087daceb"
	transport, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if len(transport) < 2 || transport[len(transport)-1] != '\n' || employeeFixtureDigest(transport) != fixtureSHA {
		t.Fatal("independently composed employee preview fixture bytes changed")
	}
	want := transport[:len(transport)-1]
	fixture := loadEmployeeFixture(t)
	request := fixture.inputs(t, fixture.Observed)
	requireEmployeeOracleScope(t, request.ProjectProduction, want)

	t.Setenv("PATH", t.TempDir())
	t.Chdir(t.TempDir())
	got, err := Build(request)
	if err != nil || !bytes.Equal(want, got) {
		t.Fatalf("employee preview differs from independent native/asset composition: %v", err)
	}
	if err := Replay(want, request); err != nil {
		t.Fatal(err)
	}
}

func requireEmployeeOracleScope(t *testing.T, production, raw []byte) {
	t.Helper()
	var scope struct {
		Capture        sourceevidence.Anchor `json:"capture"`
		ReportSHA256   string                `json:"report_sha256"`
		ReviewRequests []struct {
			Lane   string `json:"lane"`
			Status string `json:"status"`
		} `json:"review_requests"`
	}
	if err := json.Unmarshal(raw, &scope); err != nil {
		t.Fatal(err)
	}
	capture, err := sourceevidence.Decode(production)
	if err != nil || capture.Anchor() != scope.Capture || scope.ReportSHA256 != "f45f9563aa3f55ea50b0e34a66e41c0be0d28df9557abc5601d6058d8a78c46c" {
		t.Fatalf("frozen preview does not bind the exact synthetic capture and seal: %v", err)
	}
	lanes := make([]string, 0, len(scope.ReviewRequests))
	for _, request := range scope.ReviewRequests {
		if request.Status != "requires_investigation" {
			t.Fatalf("review lane %q overstates evidence", request.Lane)
		}
		lanes = append(lanes, request.Lane)
	}
	if !slices.Equal(lanes, []string{"data", "qa", "release", "security"}) {
		t.Fatalf("frozen preview did not request all four review lanes: %v", lanes)
	}
}
