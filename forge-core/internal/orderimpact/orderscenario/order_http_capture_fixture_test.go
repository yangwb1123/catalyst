package orderscenario

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"forgeos/forge-core/internal/eventtopology"
	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/gopackagedependencyobservationproducer"
	"forgeos/forge-core/internal/projectsnapshot"
	"forgeos/forge-core/internal/sourcealignedindex"
	"forgeos/forge-core/internal/sourceevidence"
)

const (
	orderHTTPDirectory  = "forge-core/internal/orderimpact/testdata/ordersynthetic/"
	orderHTTPRouter     = orderHTTPDirectory + "router.go"
	orderHTTPContract   = orderHTTPDirectory + "openapi.json"
	orderHTTPBinding    = orderHTTPDirectory + "route-association.json"
	orderHTTPPublish    = orderHTTPDirectory + "http-publish-association.json"
	orderHTTPProject    = "synthetic-order-http-event-source"
	orderHTTPCaptureRun = "synthetic-order-http-event-source-capture"
)

type orderHTTPCaptureFixture struct {
	Extended   sourcealignedindex.ExtendedRequest
	Request    sourcealignedindex.HTTPEventBridgeRequest
	Index      *sourcealignedindex.ExtendedProjection
	Previous   *sourcealignedindex.ExtendedProjection
	Topology   eventtopology.Request
	Anchor     sourceevidence.Anchor
	Direct     orderHTTPDirectPath
	RuleSource []byte
}

func newOrderHTTPCapture(t *testing.T) orderHTTPCaptureFixture {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("native ADR-0070 source capture requires Linux")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	checkout, err := os.OpenRoot("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	defer checkout.Close()
	extended, request, topology, material := stageOrderHTTPInputs(t, checkout, root)
	ctx := orderSourceCommitFixture(t, git, root)
	extended = captureOrderHTTPInputs(t, ctx, root, git, extended, material)
	request.ProjectProduction = extended.ProjectProduction
	previous := buildOrderHTTPIndex(t, extended)
	native, direct := traceOrderHTTP(t, previous, request)
	if native.Contract.ContentSHA256 != orderSourceDigest(extended.HTTP.Source) {
		t.Fatal("native trace did not retain the exact captured Order OpenAPI bytes")
	}
	assertOrderHTTPRouter(t, material[orderHTTPRouter], direct)
	request.AssociationSource = declareOrderHTTPPublish(t, native, direct, topology)
	orderSourceWriteFixture(t, root, request.AssociationPath, request.AssociationSource)
	// The written declaration is captured as temporary untracked source. The
	// actual Go/OpenAPI bytes and Git HEAD stay unchanged.
	extended = captureOrderHTTPInputs(t, ctx, root, git, extended, material)
	request.ProjectProduction, topology.ProjectProduction = extended.ProjectProduction, extended.ProjectProduction
	capture, err := sourceevidence.Decode(extended.ProjectProduction)
	if err != nil {
		t.Fatal(err)
	}
	index := buildOrderHTTPIndex(t, extended)
	if _, final := traceOrderHTTP(t, index, request); !reflect.DeepEqual(final, direct) {
		t.Fatal("capturing the explicit publish declaration changed the native HTTP witness")
	}
	return orderHTTPCaptureFixture{extended, request, index, previous, topology, capture.Anchor(), direct, material[orderSourceRulePath]}
}

func stageOrderHTTPInputs(t *testing.T, checkout *os.Root, root string) (sourcealignedindex.ExtendedRequest,
	sourcealignedindex.HTTPEventBridgeRequest, eventtopology.Request, map[string][]byte) {
	t.Helper()
	material := make(map[string][]byte)
	for _, path := range []string{
		"forge-core/go.mod", orderHTTPDirectory + "consumer.go", orderHTTPDirectory + "consumer_ledger.go",
		orderHTTPDirectory + "order.go", orderSourceRulePath, orderHTTPRouter, orderHTTPDirectory + "store.go",
		orderHTTPDirectory + "store_outbox.go",
	} {
		material[path] = orderSourceCopyFixture(t, checkout, root, path)
	}
	orderSourceCopyFixture(t, checkout, root, orderHTTPDirectory+"schema.sql")
	orderSourceCopyFixture(t, checkout, root, orderHTTPDirectory+"consumer_schema.sql")
	extended := stageOrderHTTPAuxiliaryProfiles(t, root)
	extended.HTTP = sourcealignedindex.ContractSource{Path: orderHTTPContract, Source: orderSourceCopyFixture(t, checkout, root, orderHTTPContract)}
	topology := orderSourceTopologyInput(t, checkout, root)
	request := sourcealignedindex.HTTPEventBridgeRequest{
		HTTPSelector:     sourcealignedindex.ContractOperation{Method: "PATCH", OperationID: "changeOrderStatus", Path: "/orders/status"},
		RouteBindingPath: orderHTTPBinding, RouteBindingSource: orderSourceCopyFixture(t, checkout, root, orderHTTPBinding),
		AssociationPath: orderHTTPPublish,
		Event: sourcealignedindex.EventBridgeInput{
			Documents: topology.Documents, Seeds: []eventtopology.Endpoint{topology.Sender},
			Routes: []eventtopology.DeclaredRouteInput{{
				Sender: topology.Sender, RegistryPath: topology.RegistryPath, RegistrySource: topology.RegistrySource,
				ExpectedConsumerRoles: topology.ExpectedConsumerRoles,
			}},
		},
	}
	return extended, request, topology, material
}

func stageOrderHTTPAuxiliaryProfiles(t *testing.T, root string) sourcealignedindex.ExtendedRequest {
	t.Helper()
	// The extended index requires these two independent lexical profiles. The
	// markers are unrelated to the Order event and confer no runtime evidence.
	result := sourcealignedindex.ExtendedRequest{
		SQLitePath: "synthetic-metadata/order-http-profile-only.rs", SQLiteConstant: "ORDER_HTTP_AUXILIARY_SQL",
		SQLiteSource: []byte("const ORDER_HTTP_AUXILIARY_SQL: &str = \"\nCREATE TABLE profile_marker (id INTEGER PRIMARY KEY);\n\";\n"),
		Event: sourcealignedindex.ContractSource{
			Path:   "synthetic-metadata/order-http-profile-only.schema.json",
			Source: []byte(`{"$id":"https://example.test/synthetic-order-http-profile-marker.schema.json","$schema":"https://json-schema.org/draft/2020-12/schema","additionalProperties":false,"properties":{"event_type":{"const":"fixture.marker"},"schema_id":{"const":"fixture.marker"},"schema_version":{"const":1}},"required":["event_type","schema_id","schema_version"],"type":"object"}`),
		},
	}
	orderSourceWriteFixture(t, root, result.SQLitePath, result.SQLiteSource)
	orderSourceWriteFixture(t, root, result.Event.Path, result.Event.Source)
	return result
}

func captureOrderHTTPInputs(t *testing.T, ctx context.Context, root, git string,
	request sourcealignedindex.ExtendedRequest, material map[string][]byte) sourcealignedindex.ExtendedRequest {
	t.Helper()
	project, err := projectsnapshot.Capture(ctx, root, []string{"PATH=" + filepath.Dir(git)}, orderHTTPProject, orderHTTPCaptureRun)
	if err != nil {
		t.Fatal(err)
	}
	production, selected, err := gopackagedependencyobservationproducer.ProduceWithSelectedSource(ctx, root, "forge-core", orderHTTPCaptureRun)
	if err != nil {
		t.Fatal(err)
	}
	request.ProjectProduction, request.GoProduction = project.JSON(), production.ProductionJSON()
	request.GoFiles = make([]golexicalhttp.SourceFile, len(selected))
	if len(selected) != len(material) {
		t.Fatalf("native package selection captured %d Go inputs, want %d", len(selected), len(material))
	}
	for i, file := range selected {
		if !bytes.Equal(file.Content, material[file.Path]) || material[file.Path] == nil {
			t.Fatalf("selected Go input %s differs from its checked-in bytes", file.Path)
		}
		request.GoFiles[i] = golexicalhttp.SourceFile{Path: file.Path, Content: file.Content}
	}
	return request
}

func buildOrderHTTPIndex(t *testing.T, extended sourcealignedindex.ExtendedRequest) *sourcealignedindex.ExtendedProjection {
	t.Helper()
	index, err := sourcealignedindex.BuildExtended(extended)
	if err != nil {
		t.Fatalf("build exact Order HTTP source index: %v", err)
	}
	return index
}

func declareOrderHTTPPublish(t *testing.T, native orderHTTPNativeTrace, direct orderHTTPDirectPath, topology eventtopology.Request) []byte {
	t.Helper()
	var sender []byte
	for _, document := range topology.Documents {
		if document.Path == topology.Sender.Path {
			sender = document.Source
		}
	}
	if len(sender) == 0 {
		t.Fatal("exact Order sender source missing")
	}
	// Canonical, closed authored selection of the exact proof; no inferred
	// relation from similar spelling of the Go symbol or AsyncAPI sender.
	raw, err := json.Marshal(map[string]any{
		"api_version": "forgeos.governance.declared-go-event-publish-association/v1",
		"event_sender": map[string]any{
			"endpoint": topology.Sender, "source_content_sha256": orderSourceDigest(sender),
		},
		"go_call_edge_id": direct.Path.Steps[2].EdgeID,
		"go_target":       map[string]any{"definition": direct.Definition, "node_id": direct.Path.TargetNodeID},
		"http_contract":   native.Contract, "http_route_binding": native.Binding,
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
