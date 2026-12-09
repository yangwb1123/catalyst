//go:build unix

package eventtopology

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const (
	topologyGoldenPath      = "../../../docs/contracts/fixtures/source-bound-event-topology-prescan-v1.json"
	topologyGoldenAPI       = "forgeos.governance.source-bound-event-topology-prescan-fixture/v1"
	topologyGoldenSemantics = "frozen_synthetic_declared_order_routes_not_runtime_or_delivery_evidence"
	topologyGoldenDomain    = "forgeos.governance.source-bound-event-topology-prescan.v1\x00"
	topologyGoldenSHA256    = "95eeff8892a3aea23bab2074657ab59ca94326d99f0028d439e0a1a084fbc138"
	topologyGoldenReportSHA = "77d251851b44d7179fc2d87485fc99d740d680867a4d89ceb704f4270d77a9c6"
	topologyGoldenSealSHA   = "8e909f26026b09558e62b4f2dfb7163d70c70a516836f9c1b0ae700b862d86cd"
)

type topologyGolden struct {
	APIVersion                       string                   `json:"api_version"`
	Documents                        []topologyGoldenDocument `json:"documents"`
	ExpectedConsumerRoles            []string                 `json:"expected_consumer_roles"`
	ExpectedTopologyBase64URL        string                   `json:"expected_topology_base64url"`
	FixtureSemantics                 string                   `json:"fixture_semantics"`
	ProjectSourceProductionBase64URL string                   `json:"project_source_production_base64url"`
	RegistryPath                     string                   `json:"registry_path"`
	RegistrySourceBase64URL          string                   `json:"registry_source_base64url"`
	Sender                           Endpoint                 `json:"sender"`
}

type topologyGoldenDocument struct {
	Path            string `json:"path"`
	SourceBase64URL string `json:"source_base64url"`
}

func TestSyntheticOrderTopologyFrozenReplay(t *testing.T) {
	wrapper, err := os.ReadFile(topologyGoldenPath)
	if err != nil {
		t.Fatal(err)
	}
	if fixtureRawSHA256(wrapper) != topologyGoldenSHA256 {
		t.Fatal("frozen topology recording drifted")
	}
	golden := decodeTopologyGolden(t, wrapper)
	expected := decodeTopologyBase64(t, golden.ExpectedTopologyBase64URL)
	if fixtureRawSHA256(expected) != topologyGoldenReportSHA ||
		verifyTopologyGolden(t, expected, golden.request(t)) != topologyGoldenSealSHA {
		t.Fatal("frozen topology report bytes or domain seal drifted")
	}
}

func decodeTopologyGolden(t *testing.T, wrapper []byte) topologyGolden {
	t.Helper()
	var value topologyGolden
	if len(wrapper) == 0 || len(wrapper) > 32<<20 || json.Unmarshal(wrapper, &value) != nil {
		t.Fatal("frozen topology wrapper is not a bounded JSON recording")
	}
	reencoded, err := json.Marshal(value)
	if err != nil || !bytes.Equal(wrapper, reencoded) || value.APIVersion != topologyGoldenAPI ||
		value.FixtureSemantics != topologyGoldenSemantics || value.RegistryPath != topologyRegistryPath ||
		value.Sender != fixtureOrderEndpoint("orders") || len(value.Documents) != 4 ||
		!slices.Equal(value.ExpectedConsumerRoles, []string{"audit", "inventory", "payment"}) {
		t.Fatal("topology fixture is not the expected canonical synthetic recording")
	}
	for i, app := range []string{"audit", "inventory", "orders", "payment"} {
		if value.Documents[i].Path != fixtureOrderEndpoint(app).Path {
			t.Fatal("fixture lost one of the separately selected application declarations")
		}
	}
	return value
}

func (value topologyGolden) request(t *testing.T) Request {
	t.Helper()
	documents := make([]DocumentSource, len(value.Documents))
	for i, file := range value.Documents {
		documents[i] = DocumentSource{Path: file.Path, Source: decodeTopologyBase64(t, file.SourceBase64URL)}
	}
	return Request{
		ProjectProduction: decodeTopologyBase64(t, value.ProjectSourceProductionBase64URL),
		Documents:         documents, RegistryPath: value.RegistryPath,
		RegistrySource: decodeTopologyBase64(t, value.RegistrySourceBase64URL),
		Sender:         value.Sender, ExpectedConsumerRoles: slices.Clone(value.ExpectedConsumerRoles),
	}
}

func decodeTopologyBase64(t *testing.T, value string) []byte {
	t.Helper()
	raw, err := base64.RawURLEncoding.Strict().DecodeString(value)
	if value == "" || err != nil || base64.RawURLEncoding.EncodeToString(raw) != value {
		t.Fatal("fixture field is not exact nonempty unpadded base64url")
	}
	return raw
}

func verifyTopologyGolden(t *testing.T, expected []byte, request Request) string {
	t.Helper()
	seal := checkTopologyGoldenSeal(t, expected)
	actual, report := mustBuildTopologyFixture(t, request)
	if !bytes.Equal(actual, expected) || Replay(expected, request) != nil {
		t.Fatal("frozen capture and selected source bytes did not independently reassemble the pinned topology")
	}
	assertDeclaredConsumer(t, report, "inventory")
	assertDeclaredConsumer(t, report, "payment")
	assertUnknownConsumer(t, report, "audit", "receiver_binding_not_declared")
	checkFixturePayloadBindings(t, report, request)
	unbound := request
	unbound.RegistryPath, unbound.RegistrySource = "", nil
	if Replay(expected, unbound) == nil || Replay(append(bytes.Clone(expected), '\n'), request) == nil {
		t.Fatal("replay accepted absent selected registry or different expected bytes")
	}
	return seal
}

func checkTopologyGoldenSeal(t *testing.T, wire []byte) string {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(wire, &fields); err != nil {
		t.Fatal(err)
	}
	canonical, err := json.Marshal(fields)
	if err != nil || !bytes.Equal(wire, canonical) {
		t.Fatal("fixture report is not compact ordered JSON")
	}
	want := fields["report_sha256"]
	fields["report_sha256"] = json.RawMessage(`""`)
	preimage, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	actual := fixtureRawSHA256(append([]byte(topologyGoldenDomain), preimage...))
	if string(want) != `"`+actual+`"` {
		t.Fatal("topology report failed independent domain seal verification")
	}
	return actual
}

// Explicit scratch recording only, to a previously nonexistent absolute path:
// FORGE_WRITE_EVENT_TOPOLOGY_FIXTURE=/abs/new.json go test ./internal/eventtopology -run '^TestGenerateOrderTopologyFixture$' -count=1
func TestGenerateOrderTopologyFixture(t *testing.T) {
	destination := os.Getenv("FORGE_WRITE_EVENT_TOPOLOGY_FIXTURE")
	if destination == "" {
		t.Skip("frozen event witness generation is explicitly opt-in")
	}
	if !filepath.IsAbs(destination) || filepath.Clean(destination) != destination {
		t.Fatal("fixture destination must be a clean absolute path to a new file")
	}
	request := capturedOrderFixture(t, proposedOrderFixture(t, true))
	wire, _ := mustBuildTopologyFixture(t, request)
	verifyTopologyGolden(t, wire, request)
	recordTopologyGolden(t, destination, makeTopologyGolden(request, wire))
}

func makeTopologyGolden(request Request, wire []byte) topologyGolden {
	encode := base64.RawURLEncoding.EncodeToString
	documents := make([]topologyGoldenDocument, len(request.Documents))
	for i, file := range request.Documents {
		documents[i] = topologyGoldenDocument{Path: file.Path, SourceBase64URL: encode(file.Source)}
	}
	return topologyGolden{
		APIVersion: topologyGoldenAPI, Documents: documents, ExpectedConsumerRoles: request.ExpectedConsumerRoles,
		ExpectedTopologyBase64URL: encode(wire), FixtureSemantics: topologyGoldenSemantics,
		ProjectSourceProductionBase64URL: encode(request.ProjectProduction), RegistryPath: request.RegistryPath,
		RegistrySourceBase64URL: encode(request.RegistrySource), Sender: request.Sender,
	}
}

func recordTopologyGolden(t *testing.T, destination string, value topologyGolden) {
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
		t.Fatalf("record synthetic event topology fixture: write=%v close=%v", writeErr, closeErr)
	}
}
