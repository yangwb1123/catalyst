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
	impactGoldenPath         = "../../../docs/contracts/fixtures/source-bound-http-contract-impact-prescan-v1.json"
	impactGoldenAPI          = "forgeos.governance.source-bound-http-contract-impact-prescan-fixture/v1"
	impactGoldenSemantics    = "frozen_synthetic_explicit_source_binding_no_system_impact_or_currentness_claim"
	impactGoldenReportDomain = "forgeos.governance.source-bound-http-contract-impact-prescan.v1\x00"
	impactGoldenSHA256       = "7137bf31d41c46bdb3aa29873d412747ae997faf481a635ef37efe5b3c2f859a"
	impactGoldenIndexSHA256  = "cea8138b57b5dd5bb0ead4f39d86a2f5053866d5132472883cd47b9cb1606d6f"
	impactGoldenReportSHA256 = "6c621ef769a0ff01c3f9bbb77541de3aa230a697cbac7b2a3ac727f7b3c5d8a0"
)

type impactGolden struct {
	APIVersion               string              `json:"api_version"`
	BindingPath              string              `json:"binding_path"`
	BindingSourceBase64URL   string              `json:"binding_source_base64url"`
	Common                   refreshGoldenCommon `json:"common"`
	ExpectedPrescanBase64URL string              `json:"expected_prescan_base64url"`
	FixtureSemantics         string              `json:"fixture_semantics"`
	Index                    refreshGoldenState  `json:"index"`
	Selector                 ContractOperation   `json:"selector"`
}

func TestContractImpactFrozenReplayWithoutSourceCapture(t *testing.T) {
	raw, err := os.ReadFile(impactGoldenPath)
	if err != nil {
		t.Fatal(err)
	}
	if digestBytes(raw) != impactGoldenSHA256 {
		t.Fatal("frozen impact recording drifted")
	}
	recording := decodeImpactGolden(t, raw)
	extended, request := recording.requests(t)
	indexWire := decodeAlignedBase64(t, recording.Index.ExpectedIndexBase64URL)
	prescan := decodeAlignedBase64(t, recording.ExpectedPrescanBase64URL)
	if digestBytes(indexWire) != impactGoldenIndexSHA256 || digestBytes(prescan) != impactGoldenReportSHA256 {
		t.Fatal("frozen index or prescan bytes drifted")
	}
	index := buildExtendedFixture(t, extended)
	checkImpactGoldenReplay(t, index, extended, request, indexWire, prescan)
}

func decodeImpactGolden(t *testing.T, raw []byte) impactGolden {
	t.Helper()
	var value impactGolden
	if len(raw) == 0 || len(raw) > 32<<20 {
		t.Fatal("impact fixture wrapper outside its size bound")
	}
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	canonical, err := json.Marshal(value)
	selector := ContractOperation{Method: "GET", OperationID: "listTasks", Path: "/tasks"}
	if err != nil || !bytes.Equal(raw, canonical) || value.APIVersion != impactGoldenAPI ||
		value.FixtureSemantics != impactGoldenSemantics || value.BindingPath != bindingFixturePath ||
		value.Selector != selector || value.Common.SQLitePath != alignedSQLite ||
		value.Common.SQLiteConstIdentifier != alignedConstant ||
		value.Common.HTTPPath != "docs/contracts/fixtures/openapi-taskd-contract-source.json" ||
		value.Common.EventPath != "docs/contracts/forge-prompt-accepted-audit-v1.schema.json" ||
		len(value.Common.GoSelectedFiles) < 2 {
		t.Fatal("impact fixture is not the exact canonical synthetic recording")
	}
	return value
}

func (value impactGolden) requests(t *testing.T) (ExtendedRequest, ContractImpactRequest) {
	t.Helper()
	index := value.Common.request(t)
	index.ProjectProduction = decodeAlignedBase64(t, value.Index.ProjectSourceProductionBase64URL)
	index.HTTP.Source = decodeAlignedBase64(t, value.Index.HTTPSourceBase64URL)
	return index, ContractImpactRequest{
		ProjectProduction: index.ProjectProduction, Selector: value.Selector, BindingPath: value.BindingPath,
		BindingSource: decodeAlignedBase64(t, value.BindingSourceBase64URL),
	}
}

func checkImpactGoldenReplay(t *testing.T, index *ExtendedProjection, extended ExtendedRequest,
	request ContractImpactRequest, expectedIndex, expectedPrescan []byte) {
	t.Helper()
	checkRefreshSeal(t, expectedIndex)
	checkImpactGoldenSeal(t, expectedPrescan)
	if !bytes.Equal(index.JSON(), expectedIndex) || ReplayExtended(expectedIndex, extended) != nil {
		t.Fatal("captured exact native inputs did not independently reassemble the pinned v2 index")
	}
	report := readImpactTestWire(t, expectedPrescan)
	requirePinnedBinding(t, index, report, request)
	checkImpactTargets(t, report)
	if err := ReplayContractImpact(expectedPrescan, index, request); err != nil {
		t.Fatal(err)
	}
	unbound := request
	unbound.BindingPath, unbound.BindingSource = "", nil
	if ReplayContractImpact(expectedPrescan, index, unbound) == nil ||
		ReplayContractImpact(append(bytes.Clone(expectedPrescan), '\n'), index, request) == nil {
		t.Fatal("replay accepted the original proof without its association or exact output bytes")
	}
}

func requirePinnedBinding(t *testing.T, index *ExtendedProjection, report impactWire, request ContractImpactRequest) {
	t.Helper()
	capture := fixtureSpine(t, request.ProjectProduction)
	binding := report.Binding
	if binding == nil || report.Contract == nil || report.TraceStatus != "lexical_paths_observed" ||
		report.Selector != request.Selector || report.IndexSHA256 != index.view.IndexSHA256 ||
		report.SourceEnvelopeSHA256 != capture.EnvelopeSHA256 ||
		report.IndexSourceEnvelopeSHA256 != capture.EnvelopeSHA256 ||
		len(report.Paths) != 5 || len(report.TestReferences) != 1 ||
		binding.Path != request.BindingPath || binding.StartByte != 0 ||
		binding.EndByte != len(request.BindingSource) ||
		binding.ContentSHA256 != digestBytes(request.BindingSource) {
		t.Fatal("fixture lost its declared captured association, exact v2 identity, or lexical witness shape")
	}
	for _, entry := range capture.Snapshot.SourceManifest.Entries {
		if entry.Path == request.BindingPath && entry.Kind == "regular" && entry.EntrySHA256 == binding.EntrySHA256 &&
			entry.PathSHA256 == binding.PathSHA256 && entry.Bytes == int64(len(request.BindingSource)) &&
			entry.ContentSHA256 != nil && *entry.ContentSHA256 == binding.ContentSHA256 {
			return
		}
	}
	t.Fatal("pinned association is not an exact regular source entry in the supplied capture")
}

func checkImpactGoldenSeal(t *testing.T, wire []byte) {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(wire, &fields); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(wire, jsonFields(t, fields)) {
		t.Fatal("impact fixture report is not compact ordered JSON")
	}
	want := fields["report_sha256"]
	fields["report_sha256"] = json.RawMessage(`""`)
	actual := digestBytes(append([]byte(impactGoldenReportDomain), jsonFields(t, fields)...))
	if string(want) != `"`+actual+`"` {
		t.Fatal("impact fixture report failed independent domain seal verification")
	}
}

// Opt-in recording only, to a previously nonexistent absolute path:
// FORGE_WRITE_SOURCE_BOUND_HTTP_IMPACT_FIXTURE=/abs/new.json go test ./internal/sourcealignedindex -run '^TestGenerateHTTPContractImpactFixture$' -count=1
func TestGenerateHTTPContractImpactFixture(t *testing.T) {
	destination := os.Getenv("FORGE_WRITE_SOURCE_BOUND_HTTP_IMPACT_FIXTURE")
	if destination == "" {
		t.Skip("frozen impact witness generation is explicitly opt-in")
	}
	if !filepath.IsAbs(destination) || filepath.Clean(destination) != destination {
		t.Fatal("fixture destination must be a clean absolute path to a new file")
	}
	_, extended, index, request := contractImpactFixture(t, "New")
	expectedIndex := index.JSON()
	prescan, err := TraceContractImpact(index, request)
	if err != nil {
		t.Fatal(err)
	}
	checkImpactGoldenReplay(t, index, extended, request, expectedIndex, prescan)
	encode := base64.RawURLEncoding.EncodeToString
	recordImpactGolden(t, destination, impactGolden{
		APIVersion: impactGoldenAPI, BindingPath: request.BindingPath, BindingSourceBase64URL: encode(request.BindingSource),
		Common: recordRefreshCommon(extended), Index: recordRefreshState(extended, expectedIndex),
		ExpectedPrescanBase64URL: encode(prescan), FixtureSemantics: impactGoldenSemantics, Selector: request.Selector,
	})
}

func recordImpactGolden(t *testing.T, destination string, value impactGolden) {
	t.Helper()
	canonical, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	target, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := target.Write(canonical)
	closeErr := target.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatalf("record synthetic impact fixture: write=%v close=%v", writeErr, closeErr)
	}
}
