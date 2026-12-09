package sourcealignedindex

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"forgeos/forge-core/internal/eventtopology"
	"forgeos/forge-core/internal/projectsnapshot"
)

const publishEventFixturePath = "../../../docs/contracts/fixtures/source-bound-declared-event-impact-paths-v1.json"

type publishEventFixture struct {
	Capture   string `json:"capture_base64url"`
	Documents []struct {
		Path   string `json:"path"`
		Source string `json:"source_base64url"`
	} `json:"documents"`
	Expected      string `json:"expected_paths_base64url"`
	HandoffPath   string `json:"handoff_path"`
	HandoffSource string `json:"handoff_source_base64url"`
	Routes        []struct {
		ExpectedConsumerRoles []string               `json:"expected_consumer_roles"`
		RegistryPath          string                 `json:"registry_path"`
		RegistrySource        string                 `json:"registry_source_base64url"`
		Sender                eventtopology.Endpoint `json:"sender"`
	} `json:"routes"`
	Seeds []eventtopology.Endpoint `json:"seeds"`
}

func TestPublishEventProjectsOnlyExactNativeSuffix(t *testing.T) {
	capture, spine, input, native := loadPublishEventFixture(t)
	projection := mustProjectPublishEvent(t, capture, spine, input)
	if projection.ArtifactSHA256 != rawDigest(native) || projection.ReportSHA256 != "ce0fc89c210ba383ab88219f3c32e2c90b5001d706bea9976ac82a3bbe3aed31" {
		t.Fatal("projection lost the frozen native artifact or its digest domain")
	}
	sender := publishFixtureSender(t, input, 0)
	match, err := projection.matchSender(sender)
	if err != nil || match == nil {
		t.Fatalf("match exact captured sender: %v", err)
	}
	if !slices.EqualFunc(match.Edges, projection.view.Edges, equalPublishRaw) ||
		!slices.EqualFunc(match.Nodes, projection.view.Nodes, equalPublishRaw) || len(match.Edges) != 3 || len(match.Nodes) != 4 {
		t.Fatal("match lost native edge association proofs or endpoint witnesses")
	}
	if match.SeedNodeID != projection.view.Seeds[0].NodeID || len(match.Paths) != 3 ||
		!slices.ContainsFunc(match.Paths, func(path eventPublishPath) bool { return path.Distance == 3 }) {
		t.Fatal("match lost the selected seed or three-step suffix")
	}
}

func TestPublishEventRequiresExplicitRouteSeedAndExactDocument(t *testing.T) {
	capture, spine, input, _ := loadPublishEventFixture(t)
	projection := mustProjectPublishEvent(t, capture, spine, input)
	valid := publishFixtureSender(t, input, 0)
	wrongDigest := valid
	wrongDigest.SourceContentSHA256 = rawDigest([]byte("stale document"))
	for _, d := range []declaredPublishSender{wrongDigest, publishFixtureSender(t, input, 1)} {
		if match, err := projection.matchSender(d); err != nil || match != nil {
			t.Fatalf("incorrect digest or unqueried seed matched: %#v %v", match, err)
		}
	}
	input.Routes = input.Routes[1:]
	projection = mustProjectPublishEvent(t, capture, spine, input)
	if match, err := projection.matchSender(valid); err != nil || match != nil {
		t.Fatalf("observed send seed without selected route matched: %#v %v", match, err)
	}
	spine.Snapshot.RunID = "different-run"
	if _, err := projectPublishEvent(spine, capture, input); err == nil {
		t.Fatal("native report from a different capture identity was accepted")
	}
}

func TestPublishEventPublisherOnlyNeverLiftsUnrelatedSuffix(t *testing.T) {
	capture, spine, input, _ := loadPublishEventFixture(t)
	input.Routes[0].RegistryPath = ""
	input.Routes[0].RegistrySource = nil
	projection := mustProjectPublishEvent(t, capture, spine, input)
	match, err := projection.matchSender(publishFixtureSender(t, input, 0))
	if err != nil || match == nil {
		t.Fatalf("exact publisher with no registry should still match: %v", err)
	}
	if len(projection.view.Edges) == 0 || len(match.Nodes) != 1 || match.Edges == nil || match.Paths == nil ||
		len(match.Edges) != 0 || len(match.Paths) != 0 {
		t.Fatal("publisher-only match lifted unrelated native graph edges")
	}
}

func TestPublishEventWithMissingHandoffDoesNotLiftUnjoinedRoute(t *testing.T) {
	capture, spine, input, _ := loadPublishEventFixture(t)
	input.HandoffPath, input.HandoffSource = "", nil
	projection := mustProjectPublishEvent(t, capture, spine, input)
	match, err := projection.matchSender(publishFixtureSender(t, input, 0))
	if err != nil || match == nil {
		t.Fatalf("the exact sender and direct registry edge should still match: %v", err)
	}
	if len(projection.view.Edges) != 2 || len(match.Nodes) != 2 || len(match.Edges) != 1 ||
		len(match.Paths) != 1 || match.Paths[0].Distance != 1 {
		t.Fatal("missing handoff allowed a discontinuous downstream route into the suffix")
	}
}

func TestPublishEventRejectsDiscontinuousSuffixAndNonNativeSeal(t *testing.T) {
	capture, spine, input, native := loadPublishEventFixture(t)
	projection := mustProjectPublishEvent(t, capture, spine, input)
	projection.view.Seeds[0].Paths[0].EdgeIDs[0] = "absent-edge"
	if match, err := projection.matchSender(publishFixtureSender(t, input, 0)); err == nil || match != nil {
		t.Fatalf("unwitnessed suffix was retained: %#v %v", match, err)
	}
	forged := bytes.Replace(native, []byte(`"event_name":"OrderChanged"`), []byte(`"event_name":"MadeUpEvent"`), 1)
	if bytes.Equal(forged, native) {
		t.Fatal("fixture native report is missing the expected event")
	}
	if _, err := decodePublishEvent(spine, forged); err == nil {
		t.Fatal("copied native report seal accepted after a canonical content change")
	}
}

func loadPublishEventFixture(t *testing.T) ([]byte, projectsnapshot.Envelope, EventBridgeInput, []byte) {
	t.Helper()
	raw, err := os.ReadFile(publishEventFixturePath)
	if err != nil || rawDigest(raw) != "cf64e217b1d68a017d5bb1d2a039fbb119c4573ec4ac21ab851a21127a0e2f5d" {
		t.Fatalf("frozen event path fixture unavailable or changed: %v", err)
	}
	var fixture publishEventFixture
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	capture := decodePublishEventFixtureField(t, fixture.Capture)
	observation, err := projectsnapshot.Decode(capture)
	if err != nil {
		t.Fatal(err)
	}
	input := EventBridgeInput{HandoffPath: fixture.HandoffPath, HandoffSource: decodePublishEventFixtureField(t, fixture.HandoffSource), Seeds: fixture.Seeds}
	for _, document := range fixture.Documents {
		input.Documents = append(input.Documents, eventtopology.DocumentSource{Path: document.Path, Source: decodePublishEventFixtureField(t, document.Source)})
	}
	for _, route := range fixture.Routes {
		input.Routes = append(input.Routes, eventtopology.DeclaredRouteInput{
			Sender: route.Sender, ExpectedConsumerRoles: route.ExpectedConsumerRoles, RegistryPath: route.RegistryPath,
			RegistrySource: decodePublishEventFixtureField(t, route.RegistrySource),
		})
	}
	return capture, observation.Envelope(), input, decodePublishEventFixtureField(t, fixture.Expected)
}

func decodePublishEventFixtureField(t *testing.T, value string) []byte {
	t.Helper()
	out, err := base64.RawURLEncoding.Strict().DecodeString(value)
	if err != nil || len(out) == 0 {
		t.Fatalf("invalid frozen event path fixture field: %v", err)
	}
	return out
}

func publishFixtureSender(t *testing.T, input EventBridgeInput, route int) declaredPublishSender {
	t.Helper()
	endpoint := input.Routes[route].Sender
	for _, selected := range input.Documents {
		if selected.Path == endpoint.Path {
			return declaredPublishSender{Endpoint: endpoint, SourceContentSHA256: rawDigest(selected.Source)}
		}
	}
	t.Fatal("fixture route sender has no document")
	return declaredPublishSender{}
}

func mustProjectPublishEvent(t *testing.T, capture []byte, spine projectsnapshot.Envelope, input EventBridgeInput) eventPublishProjection {
	t.Helper()
	out, err := projectPublishEvent(spine, capture, input)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func equalPublishRaw(left, right json.RawMessage) bool { return bytes.Equal(left, right) }
