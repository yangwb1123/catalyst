package planningownergraphsnapshot

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

const goldenPath = "../../../docs/contracts/fixtures/graph-snapshot-planning-capability-owner-v1.json"

type goldenFixture struct {
	Expected struct {
		CanonicalEnvelopeJSON   string `json:"canonical_envelope_json"`
		CoverageSHA256          string `json:"coverage_sha256"`
		CrosswalkSetSHA256      string `json:"crosswalk_set_sha256"`
		EdgeCount               int    `json:"edge_count"`
		EdgeSetSHA256           string `json:"edge_set_sha256"`
		EnvelopeSHA256          string `json:"envelope_sha256"`
		ExtractorSetSHA256      string `json:"extractor_set_sha256"`
		NodeCount               int    `json:"node_count"`
		NodeSetSHA256           string `json:"node_set_sha256"`
		RequestSHA256           string `json:"request_sha256"`
		SnapshotID              string `json:"snapshot_id"`
		SnapshotIdentitySHA256  string `json:"snapshot_identity_sha256"`
		SnapshotSHA256          string `json:"snapshot_sha256"`
		SourceSetSHA256         string `json:"source_set_sha256"`
		UnresolvedEdgeSetSHA256 string `json:"unresolved_edge_set_sha256"`
		UnresolvedNodeSetSHA256 string `json:"unresolved_node_set_sha256"`
	} `json:"expected"`
}

func TestPythonGoGoldenEnvelopeAndEverySealMatch(t *testing.T) {
	fixture, expected, ownership, project := loadGolden(t)
	production, err := Build(ownership, project)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(production.JSON(), expected) {
		t.Fatal("Go canonical envelope differs from Python golden")
	}
	assertGoldenSeals(t, fixture, production.Envelope())
	decoded, err := Decode(expected)
	if err != nil || Validate(decoded) != nil {
		t.Fatalf("golden decode/validate failed: %v", err)
	}
}

func TestGoldenTopologyAndAuthorityNeutralSemantics(t *testing.T) {
	_, expected, _, _ := loadGolden(t)
	production, err := Decode(expected)
	if err != nil {
		t.Fatal(err)
	}
	value := production.Envelope().Snapshot
	if len(value.Nodes) != 178 || len(value.Edges) != 140 || len(value.Sources) != 2 ||
		len(value.Extractors) != 1 || value.SystemKnowledgeStatus != "unknown" ||
		value.Freshness.ObservedAtUnixMS != nil || value.Freshness.ExpiresAtUnixMS != nil {
		t.Fatal("golden topology or UNKNOWN semantics drifted")
	}
	for _, source := range value.Sources {
		if source.SourceType == projectSourceType && source.Atomic != nil && *source.Atomic {
			t.Fatal("project source was promoted to atomic")
		}
	}
	assertLocatorBindings(t, value)
}

func TestBuildIsDeterministicAndDefensivelyOwnsBytes(t *testing.T) {
	_, _, ownership, project := loadGolden(t)
	first, err := Build(ownership, project)
	if err != nil {
		t.Fatal(err)
	}
	expected := first.JSON()
	ownership[0], project[0] = 'X', 'X'
	copyOut := first.JSON()
	copyOut[0] = 'X'
	structured := first.Envelope()
	structured.Snapshot.Nodes[0].SourceIDs[0] = "mutated"
	if !bytes.Equal(first.JSON(), expected) {
		t.Fatal("production retained caller or accessor mutable storage")
	}
	second, err := Decode(expected)
	if err != nil || !bytes.Equal(second.JSON(), expected) {
		t.Fatal("same exact inputs were not deterministic")
	}
}

func TestDecoderRejectsMutationAndLegacyProfile(t *testing.T) {
	_, expected, _, _ := loadGolden(t)
	mutated := append([]byte(nil), expected...)
	mutated[len(mutated)-1] ^= 1
	if _, err := Decode(mutated); err == nil {
		t.Fatal("mutated envelope was accepted")
	}
	for _, name := range []string{"graph-snapshot-v1.json", "graph-snapshot-go-test-source-v1.json"} {
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile("../../../docs/contracts/fixtures/" + name)
			if err != nil {
				t.Fatal(err)
			}
			var fixture goldenFixture
			if err := json.Unmarshal(raw, &fixture); err != nil {
				t.Fatal(err)
			}
			legacy := fixture.Expected.CanonicalEnvelopeJSON
			if legacy == "" {
				t.Fatal("legacy fixture has no canonical envelope")
			}
			if _, err := Decode([]byte(legacy)); err == nil {
				t.Fatal("legacy graph snapshot envelope was accepted")
			}
		})
	}
}

func TestRequestMutationMatrixFailsClosed(t *testing.T) {
	_, _, ownership, project := loadGolden(t)
	request, err := BuildRequest(ownership, project)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(*Request){
		"api":              func(value *Request) { value.APIVersion += "-drift" },
		"canonical":        func(value *Request) { value.Canonicalization += "-drift" },
		"ownership base64": func(value *Request) { value.OwnershipProjectionBase64URL += "=" },
		"ownership seal":   func(value *Request) { value.OwnershipProjectionSHA256 = strings.Repeat("0", 64) },
		"project":          func(value *Request) { value.ProjectID += "-drift" },
		"project envelope": func(value *Request) { value.ProjectSourceSnapshotEnvelopeSHA256 = strings.Repeat("0", 64) },
		"project base64":   func(value *Request) { value.ProjectSourceSnapshotProductionBase64 += "=" },
		"profile":          func(value *Request) { value.ProjectorProfileID += "-drift" },
		"request seal":     func(value *Request) { value.RequestSHA256 = strings.Repeat("0", 64) },
		"run":              func(value *Request) { value.RunID += "-drift" },
		"bidi":             func(value *Request) { value.ProjectID = "project\u202eoverride" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			candidate := request
			mutate(&candidate)
			if _, err := Project(candidate); err == nil {
				t.Fatal("mutated request was accepted")
			}
		})
	}
}

func TestDecodeRejectsJSONShapeAndCanonicalDrift(t *testing.T) {
	_, expected, _, _ := loadGolden(t)
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, expected, "", "  "); err != nil {
		t.Fatal(err)
	}
	var object map[string]any
	if err := json.Unmarshal(expected, &object); err != nil {
		t.Fatal(err)
	}
	object["unexpected"] = false
	unknown, err := json.Marshal(object)
	if err != nil {
		t.Fatal(err)
	}
	duplicate := bytes.Replace(expected, []byte(`{"api_version":`),
		[]byte(`{"api_version":"duplicate","api_version":`), 1)
	cases := map[string][]byte{
		"pretty": pretty.Bytes(), "unknown": unknown, "duplicate": duplicate,
		"trailing": append(append([]byte(nil), expected...), []byte("{}")...),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Decode(raw); err == nil {
				t.Fatal("invalid JSON envelope was accepted")
			}
		})
	}
}

func TestBuildRequestProjectAndBuildAreIdentical(t *testing.T) {
	_, expected, ownership, project := loadGolden(t)
	request, err := BuildRequest(ownership, project)
	if err != nil {
		t.Fatal(err)
	}
	fromRequest, err := Project(request)
	if err != nil {
		t.Fatal(err)
	}
	direct, err := Build(ownership, project)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(fromRequest.JSON(), direct.JSON()) ||
		!bytes.Equal(direct.JSON(), expected) {
		t.Fatal("BuildRequest/Project and direct Build diverged")
	}
}

func TestNilProductionAccessorsAreDefensive(t *testing.T) {
	var value *Production
	if value.JSON() != nil || value.RequestJSON() != nil || value.SnapshotJSON() != nil ||
		value.Envelope().APIVersion != "" || Validate(value) == nil {
		t.Fatal("nil production behavior drifted")
	}
}

func loadGolden(t *testing.T) (goldenFixture, []byte, []byte, []byte) {
	t.Helper()
	raw, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatal(err)
	}
	var fixture goldenFixture
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	expected := []byte(fixture.Expected.CanonicalEnvelopeJSON)
	var envelope Envelope
	if err := json.Unmarshal(expected, &envelope); err != nil {
		t.Fatal(err)
	}
	ownership := decodeGoldenBase64(t, envelope.Request.OwnershipProjectionBase64URL)
	project := decodeGoldenBase64(t, envelope.Request.ProjectSourceSnapshotProductionBase64)
	return fixture, expected, ownership, project
}

func decodeGoldenBase64(t *testing.T, value string) []byte {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func assertGoldenSeals(t *testing.T, fixture goldenFixture, value Envelope) {
	t.Helper()
	actual := []string{
		value.Snapshot.CoverageSHA256, value.Snapshot.CrosswalkSetSHA256,
		value.Snapshot.EdgeSetSHA256, value.EnvelopeSHA256,
		value.Snapshot.ExtractorSetSHA256, value.Snapshot.NodeSetSHA256,
		value.Request.RequestSHA256, value.Snapshot.SnapshotID,
		value.Snapshot.SnapshotIdentitySHA256, value.Snapshot.SnapshotSHA256,
		value.Snapshot.SourceSetSHA256, value.Snapshot.UnresolvedEdgeSetSHA256,
		value.Snapshot.UnresolvedNodeSetSHA256,
	}
	want := []string{
		fixture.Expected.CoverageSHA256, fixture.Expected.CrosswalkSetSHA256,
		fixture.Expected.EdgeSetSHA256, fixture.Expected.EnvelopeSHA256,
		fixture.Expected.ExtractorSetSHA256, fixture.Expected.NodeSetSHA256,
		fixture.Expected.RequestSHA256, fixture.Expected.SnapshotID,
		fixture.Expected.SnapshotIdentitySHA256, fixture.Expected.SnapshotSHA256,
		fixture.Expected.SourceSetSHA256, fixture.Expected.UnresolvedEdgeSetSHA256,
		fixture.Expected.UnresolvedNodeSetSHA256,
	}
	for index := range want {
		if actual[index] != want[index] {
			t.Fatalf("golden seal %d = %q, want %q", index, actual[index], want[index])
		}
	}
}

func assertLocatorBindings(t *testing.T, value Snapshot) {
	t.Helper()
	projectID := ""
	for _, source := range value.Sources {
		if source.SourceType == projectSourceType {
			projectID = source.SourceID
		}
	}
	for _, node := range value.Nodes {
		for _, locator := range node.SourceLocators {
			if locator.SourceID != projectID {
				t.Fatal("node locator cites a non-observing source")
			}
		}
	}
	for _, edge := range value.Edges {
		for _, locator := range edge.SourceLocators {
			if locator.SourceID != projectID {
				t.Fatal("edge locator cites a non-observing source")
			}
		}
	}
}
