//go:build unix

package planningconstraints

import (
	"encoding/json"
	"testing"

	"forgeos/forge-core/internal/changeplanning"
	"forgeos/forge-core/internal/eventtopology"
	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/sourcealignedindex"
)

const (
	eventV3FixtureFile = "docs/contracts/fixtures/planning-control-constraints-event-proof-v3.json"
	eventV3FixtureSHA  = "c4dc5ebe2ca4ab5a2cb39ef8027111bbc7f8840fa5e7e38f9c0911522cdd2a63"
	eventV3FixtureAPI  = "forgeos.governance.planning-control-constraints-event-proof-fixture/v3"
	eventV3FixtureNote = "synthetic_same_capture_rebound_planning_and_declared_event_paths_not_runtime"
	eventV3CaptureSeal = "9678e701422fab3f695246b94e6982ffd55899ae36def957f3d589a7dc4c3af2"
	eventV3Manifest    = "0f533871c9d6f09d163206961aa885c5447671e4d47e0f2aab4aeb408f2bf9e1"
	eventV3BridgeFile  = "docs/contracts/fixtures/source-bound-http-event-impact-paths-v1.json"
	eventV3BridgeSHA   = "86e992288d8bfe7084f47bffe43dbc7b6d9bd9f315a6deccf5848518c9721d6d"
	eventV3HTTPFile    = "docs/contracts/fixtures/source-bound-http-contract-impact-prescan-v1.json"
	eventV3HTTPSHA     = "7137bf31d41c46bdb3aa29873d412747ae997faf481a635ef37efe5b3c2f859a"
	eventV3PathsFile   = "docs/contracts/fixtures/source-bound-declared-event-impact-paths-v1.json"
	eventV3PathsSHA    = "cf64e217b1d68a017d5bb1d2a039fbb119c4573ec4ac21ab851a21127a0e2f5d"
)

type eventV3Fixture struct {
	APIVersion     string `json:"api_version"`
	BridgeSHA      string `json:"bridge_fixture_sha256"`
	Capture        string `json:"capture_base64url"`
	ContextPackage string `json:"context_package_base64url"`
	ContextRequest string `json:"context_request_base64url"`
	FixtureScope   string `json:"fixture_scope"`
	FrontendSHA    string `json:"frontend_fixture_sha256"`
}

type eventV3BridgeFixture struct {
	AssociationPath string                               `json:"association_path"`
	AssociationRaw  string                               `json:"association_source_base64url"`
	Capture         string                               `json:"capture_base64url"`
	EventFixtureSHA string                               `json:"event_fixture_sha256"`
	HTTPFixtureSHA  string                               `json:"http_fixture_sha256"`
	Selector        sourcealignedindex.ContractOperation `json:"http_selector"`
	BindingPath     string                               `json:"route_binding_path"`
	BindingRaw      string                               `json:"route_binding_source_base64url"`
}

type eventV3TestInputs struct {
	request        RequestV3
	extended       sourcealignedindex.ExtendedRequest
	previousSource []byte
}

func loadEventV3Inputs(t *testing.T) eventV3TestInputs {
	t.Helper()
	var union eventV3Fixture
	var bridge eventV3BridgeFixture
	readEventV3PinnedFixture(t, eventV3FixtureFile, eventV3FixtureSHA, &union)
	readEventV3PinnedFixture(t, eventV3BridgeFile, eventV3BridgeSHA, &bridge)
	if union.APIVersion != eventV3FixtureAPI || union.FixtureScope != eventV3FixtureNote ||
		union.BridgeSHA != eventV3BridgeSHA || union.FrontendSHA != frontendGoldenSHA ||
		bridge.HTTPFixtureSHA != eventV3HTTPSHA || bridge.EventFixtureSHA != eventV3PathsSHA {
		t.Fatal("fixture provenance or advisory scope changed")
	}
	capture := decodeGoldenConstraintBytes(t, union.Capture)
	envelope := constraintsDecodeCapture(t, capture)
	if envelope.EnvelopeSHA256 != eventV3CaptureSeal || envelope.Snapshot.SourceManifestSHA256 != eventV3Manifest ||
		len(envelope.Snapshot.SourceManifest.Entries) != 32 {
		t.Fatal("strict same-capture union drifted")
	}
	indexInputs := eventV3Extended(t, capture)
	index, err := sourcealignedindex.BuildExtended(indexInputs)
	if err != nil {
		t.Fatal(err)
	}
	base := eventV3ReboundPlanning(t, union, capture)
	base.Planning.Impact = &changeplanning.PrescanInput{
		Index: index, Selector: bridge.Selector, BindingPath: bridge.BindingPath,
		BindingSource: decodeGoldenConstraintBytes(t, bridge.BindingRaw),
	}
	base.Assessment.Graph = index
	return eventV3TestInputs{
		request: RequestV3{RequestV2: base, Event: &EventConsumerInput{
			AssociationPath: bridge.AssociationPath, AssociationSource: decodeGoldenConstraintBytes(t, bridge.AssociationRaw),
			Event: eventV3NativeEventInput(t),
		}},
		extended: indexInputs, previousSource: decodeGoldenConstraintBytes(t, bridge.Capture),
	}
}

func eventV3ReboundPlanning(t *testing.T, union eventV3Fixture, capture []byte) RequestV2 {
	t.Helper()
	var frontend frontendGolden
	readEventV3PinnedFixture(t, frontendGoldenFile, frontendGoldenSHA, &frontend)
	base := frontend.Baseline.request(t)
	setFrontendGoldenBackend(&base)
	base.Planning.ProjectProduction, base.Assessment.ProjectProduction = capture, capture
	base.Assessment.ContextRequest = decodeGoldenConstraintBytes(t, union.ContextRequest)
	base.Assessment.ContextPackage = decodeGoldenConstraintBytes(t, union.ContextPackage)
	var updated int
	for i, file := range base.Planning.Evidence {
		if file.Path == constraintsContextPath {
			base.Planning.Evidence[i].Content = base.Assessment.ContextPackage
			updated++
		}
	}
	if updated != 1 {
		t.Fatal("union must replace only the selected captured context package")
	}
	return frontendConstraintsRequest(base, frontend.FrontendTriggers)
}

func eventV3Extended(t *testing.T, capture []byte) sourcealignedindex.ExtendedRequest {
	t.Helper()
	var fixture struct {
		Common struct {
			EventPath    string `json:"event_path"`
			EventSource  string `json:"event_source_base64url"`
			GoProduction string `json:"go_dependency_production_base64url"`
			GoFiles      []struct {
				Path    string `json:"path"`
				Content string `json:"content_base64url"`
			} `json:"go_selected_files"`
			HTTPPath       string `json:"http_path"`
			SQLiteConstant string `json:"sqlite_const_identifier"`
			SQLitePath     string `json:"sqlite_path"`
			SQLiteSource   string `json:"sqlite_source_base64url"`
		} `json:"common"`
		Index struct {
			HTTPSource string `json:"http_source_base64url"`
		} `json:"index"`
	}
	readEventV3PinnedFixture(t, eventV3HTTPFile, eventV3HTTPSHA, &fixture)
	common := fixture.Common
	request := sourcealignedindex.ExtendedRequest{
		ProjectProduction: capture, GoProduction: decodeGoldenConstraintBytes(t, common.GoProduction),
		SQLitePath: common.SQLitePath, SQLiteConstant: common.SQLiteConstant,
		SQLiteSource: decodeGoldenConstraintBytes(t, common.SQLiteSource),
		Event:        sourcealignedindex.ContractSource{Path: common.EventPath, Source: decodeGoldenConstraintBytes(t, common.EventSource)},
		HTTP:         sourcealignedindex.ContractSource{Path: common.HTTPPath, Source: decodeGoldenConstraintBytes(t, fixture.Index.HTTPSource)},
	}
	for _, file := range common.GoFiles {
		request.GoFiles = append(request.GoFiles, golexicalhttp.SourceFile{
			Path: file.Path, Content: decodeGoldenConstraintBytes(t, file.Content),
		})
	}
	return request
}

func eventV3NativeEventInput(t *testing.T) sourcealignedindex.EventBridgeInput {
	t.Helper()
	var fixture struct {
		Documents []struct {
			Path   string `json:"path"`
			Source string `json:"source_base64url"`
		} `json:"documents"`
		HandoffPath   string `json:"handoff_path"`
		HandoffSource string `json:"handoff_source_base64url"`
		Routes        []struct {
			Roles          []string               `json:"expected_consumer_roles"`
			RegistryPath   string                 `json:"registry_path"`
			RegistrySource string                 `json:"registry_source_base64url"`
			Sender         eventtopology.Endpoint `json:"sender"`
		} `json:"routes"`
		Seeds []eventtopology.Endpoint `json:"seeds"`
	}
	readEventV3PinnedFixture(t, eventV3PathsFile, eventV3PathsSHA, &fixture)
	result := sourcealignedindex.EventBridgeInput{
		HandoffPath: fixture.HandoffPath, HandoffSource: decodeGoldenConstraintBytes(t, fixture.HandoffSource), Seeds: fixture.Seeds,
	}
	for _, file := range fixture.Documents {
		result.Documents = append(result.Documents, eventtopology.DocumentSource{
			Path: file.Path, Source: decodeGoldenConstraintBytes(t, file.Source),
		})
	}
	for _, route := range fixture.Routes {
		result.Routes = append(result.Routes, eventtopology.DeclaredRouteInput{
			ExpectedConsumerRoles: route.Roles, RegistryPath: route.RegistryPath, Sender: route.Sender,
			RegistrySource: decodeGoldenConstraintBytes(t, route.RegistrySource),
		})
	}
	return result
}

func readEventV3PinnedFixture(t *testing.T, path, digest string, decoded any) {
	t.Helper()
	raw := constraintsReadRepo(t, path)
	if len(raw) == 0 || len(raw) > 256<<10 || constraintsTestDigest(raw) != digest {
		t.Fatalf("fixture %s outside bounds or changed its exact bytes", path)
	}
	if err := json.Unmarshal(raw, decoded); err != nil {
		t.Fatal(err)
	}
}
