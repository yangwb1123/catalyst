//go:build unix

package sourcealignedindex

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"forgeos/forge-core/internal/eventtopology"
	"forgeos/forge-core/internal/golexicalhttp"
)

const (
	publishBridgeEventArchive       = "../../../docs/contracts/fixtures/source-bound-declared-event-impact-paths-v1.json"
	publishBridgeEventArchiveSHA256 = "cf64e217b1d68a017d5bb1d2a039fbb119c4573ec4ac21ab851a21127a0e2f5d"
	publishBridgeAssociationPath    = "docs/contracts/fixtures/http-event-publish-association-synthetic.json"
	publishBridgeOrdersApp          = "urn:forgeos:fixture:orders"
	publishBridgeAuditApp           = "urn:forgeos:fixture:audit"
)

type publishBridgeIntegrationFixture struct {
	Corpus   alignedFixture
	Extended ExtendedRequest
	Bridge   HTTPEventBridgeRequest
	Index    *ExtendedProjection
	Previous *ExtendedProjection
}

// Test-owned source DTO: it is intentionally independent of the bridge parser.
type publishBridgeRecordedAssociation struct {
	APIVersion       string                    `json:"api_version"`
	EventSender      publishBridgeSourceSender `json:"event_sender"`
	GoCallEdgeID     string                    `json:"go_call_edge_id"`
	GoTarget         publishBridgeSourceTarget `json:"go_target"`
	HTTPContract     publishBridgeSourceFile   `json:"http_contract"`
	HTTPRouteBinding publishBridgeSourceFile   `json:"http_route_binding"`
}

type publishBridgeSourceSender struct {
	Endpoint            eventtopology.Endpoint `json:"endpoint"`
	SourceContentSHA256 string                 `json:"source_content_sha256"`
}

type publishBridgeSourceTarget struct {
	Definition golexicalhttp.Evidence `json:"definition"`
	NodeID     string                 `json:"node_id"`
}

type publishBridgeSourceFile struct {
	ContentSHA256 string `json:"content_sha256"`
	Path          string `json:"path"`
}

func newPublishBridgeIntegrationFixture(t *testing.T) publishBridgeIntegrationFixture {
	t.Helper()
	sources, extended, request := publishBridgeInputs(t)
	corpus := publishBridgeTrackSources(t, sources)
	extended.ProjectProduction = captureDriftSnapshot(t, corpus, alignedProject, alignedRun)
	request.ProjectProduction = extended.ProjectProduction
	previous := buildExtendedFixture(t, extended)
	association := declarePublishBridgeFromWitness(t, previous, request)
	request.AssociationSource = marshalPublishBridgeTest(t, association)
	writeAlignedSource(t, corpus.root, request.AssociationPath, request.AssociationSource)
	current := captureDriftSnapshot(t, corpus, alignedProject, alignedRun)
	oldSnapshot := fixtureSpine(t, request.ProjectProduction).Snapshot
	nextSnapshot := fixtureSpine(t, current).Snapshot
	if oldSnapshot.SourceManifest.SourceRevision != nextSnapshot.SourceManifest.SourceRevision ||
		oldSnapshot.SourceManifestSHA256 == nextSnapshot.SourceManifestSHA256 {
		t.Fatal("captured association did not change the manifest while preserving exact Git HEAD")
	}
	extended.ProjectProduction, request.ProjectProduction = current, current
	return publishBridgeIntegrationFixture{
		Corpus: corpus, Extended: extended, Bridge: request, Index: buildExtendedFixture(t, extended), Previous: previous,
	}
}

func publishBridgeInputs(t *testing.T) (map[string][]byte, ExtendedRequest, HTTPEventBridgeRequest) {
	t.Helper()
	base := readOverlayFixtureFile(t, impactGoldenPath)
	if digestBytes(base) != impactGoldenSHA256 {
		t.Fatal("recorded HTTP source fixture drifted")
	}
	archived := decodeImpactGolden(t, base)
	extended, route := archived.requests(t)
	selector := ContractOperation{Method: "POST", OperationID: "createTask", Path: "/tasks"}
	routeDeclaration := declaredBinding{
		APIVersion: bindingAPI, ContractPath: extended.HTTP.Path, ContractSelector: selector,
		GoSelector: golexicalhttp.Query{
			ConstructorName: "New", ConstructorPackage: "example/taskd/internal/httpapi",
			Method: "POST", MuxPattern: "/tasks",
		},
	}
	sources := make(map[string][]byte)
	for _, file := range extended.GoFiles {
		addPublishBridgeSource(t, sources, file.Path, file.Content)
	}
	for _, source := range []ContractSource{
		extended.Event, extended.HTTP, {Path: extended.SQLitePath, Source: extended.SQLiteSource},
	} {
		addPublishBridgeSource(t, sources, source.Path, source.Source)
	}
	routeBytes := marshalPublishBridgeTest(t, routeDeclaration)
	addPublishBridgeSource(t, sources, route.BindingPath, routeBytes)
	return sources, extended, HTTPEventBridgeRequest{
		HTTPSelector: selector, RouteBindingPath: route.BindingPath, RouteBindingSource: routeBytes,
		AssociationPath: publishBridgeAssociationPath, Event: publishBridgeEventInputs(t, sources),
	}
}

func publishBridgeEventInputs(t *testing.T, sources map[string][]byte) EventBridgeInput {
	t.Helper()
	var archived struct {
		Documents []struct {
			Path   string `json:"path"`
			Source string `json:"source_base64url"`
		} `json:"documents"`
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
	raw := readOverlayFixtureFile(t, publishBridgeEventArchive)
	if digestBytes(raw) != publishBridgeEventArchiveSHA256 {
		t.Fatal("recorded event source fixture drifted")
	}
	if err := json.Unmarshal(raw, &archived); err != nil {
		t.Fatal(err)
	}
	event := EventBridgeInput{
		HandoffPath: archived.HandoffPath, HandoffSource: decodeAlignedBase64(t, archived.HandoffSource), Seeds: archived.Seeds,
	}
	addPublishBridgeSource(t, sources, event.HandoffPath, event.HandoffSource)
	for _, file := range archived.Documents {
		content := decodeAlignedBase64(t, file.Source)
		addPublishBridgeSource(t, sources, file.Path, content)
		event.Documents = append(event.Documents, eventtopology.DocumentSource{Path: file.Path, Source: content})
	}
	for _, route := range archived.Routes {
		content := decodeAlignedBase64(t, route.RegistrySource)
		addPublishBridgeSource(t, sources, route.RegistryPath, content)
		event.Routes = append(event.Routes, eventtopology.DeclaredRouteInput{
			ExpectedConsumerRoles: route.ExpectedConsumerRoles, RegistryPath: route.RegistryPath,
			RegistrySource: content, Sender: route.Sender,
		})
	}
	return event
}

func addPublishBridgeSource(t *testing.T, sources map[string][]byte, path string, raw []byte) {
	t.Helper()
	if _, found := sources[path]; found || path == "" || len(raw) == 0 {
		t.Fatalf("invalid or overlapping source role in synthetic fixture: %s", path)
	}
	sources[path] = raw
}

func publishBridgeTrackSources(t *testing.T, sources map[string][]byte) alignedFixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	corpus := alignedFixture{root: root, git: git}
	for path, raw := range sources {
		writeAlignedSource(t, root, path, raw)
	}
	corpus.runGit(t, "init", "-q", "--object-format=sha1")
	corpus.runGit(t, "add", "--", ".")
	corpus.runGit(t, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-qm", "synthetic HTTP and event sources, no runtime coverage claim")
	return corpus
}

func publishBridgeHTTPQuery(request HTTPEventBridgeRequest) ContractImpactRequest {
	return ContractImpactRequest{
		ProjectProduction: request.ProjectProduction, Selector: request.HTTPSelector,
		BindingPath: request.RouteBindingPath, BindingSource: request.RouteBindingSource,
	}
}

func declarePublishBridgeFromWitness(t *testing.T, index *ExtendedProjection, request HTTPEventBridgeRequest) publishBridgeRecordedAssociation {
	t.Helper()
	wire, err := TraceContractImpact(index, publishBridgeHTTPQuery(request))
	if err != nil {
		t.Fatal(err)
	}
	observed := readImpactTestWire(t, wire)
	target, edge := directPublishBridgeTarget(t, observed)
	if observed.Binding == nil || observed.Contract == nil {
		t.Fatal("provisional trace has no captured HTTP operation or route association")
	}
	var sender eventtopology.Endpoint
	for _, route := range request.Event.Routes {
		if route.Sender.ApplicationID == publishBridgeOrdersApp {
			sender = route.Sender
		}
	}
	return publishBridgeRecordedAssociation{
		APIVersion:   "forgeos.governance.declared-go-event-publish-association/v1",
		EventSender:  publishBridgeSourceSender{sender, publishBridgeEventSourceSHA(t, request.Event, sender)},
		GoCallEdgeID: edge.EdgeID, GoTarget: target,
		HTTPContract:     publishBridgeSourceFile{observed.Contract.ContentSHA256, observed.Contract.Path},
		HTTPRouteBinding: publishBridgeSourceFile{observed.Binding.ContentSHA256, observed.Binding.Path},
	}
}

func directPublishBridgeTarget(t *testing.T, observed impactWire) (publishBridgeSourceTarget, impactStep) {
	t.Helper()
	for _, node := range observed.NativeNodes {
		if node.IdentityProfile != "go-package-function-lexical-v1" || !slices.Contains(node.Components, "createTask") ||
			len(node.Evidence) != 1 {
			continue
		}
		for _, path := range observed.Paths {
			if path.TargetNodeID != node.NodeID || len(path.Steps) != 3 {
				continue
			}
			step := path.Steps[2]
			if step.Relation == "calls" && step.Direction == "forward" &&
				slices.Contains(step.SourceRanges, impactEvidence(node.Evidence[0])) {
				return publishBridgeSourceTarget{node.Evidence[0], node.NodeID}, step
			}
		}
	}
	t.Fatal("synthetic fixture has no exact direct POST /tasks → createTask call")
	return publishBridgeSourceTarget{}, impactStep{}
}

func publishBridgeEventSourceSHA(t *testing.T, event EventBridgeInput, endpoint eventtopology.Endpoint) string {
	t.Helper()
	for _, doc := range event.Documents {
		if doc.Path == endpoint.Path {
			return digestBytes(doc.Source)
		}
	}
	t.Fatalf("no selected exact event document for endpoint %+v", endpoint)
	return ""
}

func marshalPublishBridgeTest(t *testing.T, value any) []byte {
	t.Helper()
	wire, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return wire
}

func recapturePublishBridge(t *testing.T, fixture publishBridgeIntegrationFixture, request HTTPEventBridgeRequest) (ExtendedRequest, HTTPEventBridgeRequest, *ExtendedProjection) {
	t.Helper()
	extended := fixture.Extended
	extended.ProjectProduction = captureDriftSnapshot(t, fixture.Corpus, alignedProject, alignedRun)
	if bytes.Equal(extended.ProjectProduction, request.ProjectProduction) {
		t.Fatal("expected changed captured bytes")
	}
	request.ProjectProduction = extended.ProjectProduction
	return extended, request, buildExtendedFixture(t, extended)
}
