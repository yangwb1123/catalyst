//go:build unix

package eventtopology

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"forgeos/forge-core/internal/apicontractlexical"
	"forgeos/forge-core/internal/projectsnapshot"
)

const (
	topologyCorpusDir    = "docs/contracts/fixtures/order-event-topology-synthetic/"
	topologyRegistryPath = topologyCorpusDir + "selected-registry.json"
	topologyProjectID    = "synthetic-order-event-topology"
	topologyRunID        = "synthetic-order-event-topology-fixture"
)

type fixtureRegistry struct {
	APIVersion  string                    `json:"api_version"`
	EventName   string                    `json:"event_name"`
	Receivers   []fixtureRegistryReceiver `json:"receivers"`
	Sender      Endpoint                  `json:"sender"`
	TransportID string                    `json:"transport_id"`
}

type fixtureRegistryReceiver struct {
	Endpoint Endpoint `json:"endpoint"`
	Role     string   `json:"role"`
}

type fixtureConsumerBinding struct {
	Binding    *fixtureReportedEdge     `json:"binding"`
	ReasonCode string                   `json:"reason_code"`
	Receiver   *fixtureReportedEndpoint `json:"receiver"`
	Role       string                   `json:"role"`
	Status     string                   `json:"status"`
}

type fixtureReportedEdge struct {
	FromNodeID string `json:"from_node_id"`
	Relation   string `json:"relation"`
	ToNodeID   string `json:"to_node_id"`
}

type fixtureReportedEndpoint struct {
	Endpoint            Endpoint                 `json:"endpoint"`
	NodeID              string                   `json:"node_id"`
	Operation           fixtureReportedOperation `json:"operation"`
	SourceContentSHA256 string                   `json:"source_content_sha256"`
}

type fixtureReportedOperation struct {
	Action         string `json:"action"`
	ChannelAddress string `json:"channel_address"`
	MessageName    string `json:"message_name"`
	PayloadRange   struct {
		EndByte   int `json:"end_byte"`
		StartByte int `json:"start_byte"`
	} `json:"payload_range"`
	PayloadSHA256 string `json:"payload_sha256"`
}

type fixtureTopologyReport struct {
	ActualConsumerStatus  string                    `json:"actual_consumer_status"`
	Atomic                *bool                     `json:"atomic"`
	ConsumerBindings      []fixtureConsumerBinding  `json:"consumer_bindings"`
	EventSupportStatus    string                    `json:"event_support_status"`
	FreshnessStatus       string                    `json:"freshness_status"`
	RequiresInvestigation bool                      `json:"requires_investigation"`
	SelectedDocuments     []fixtureSelectedDocument `json:"selected_documents"`
	SelectedRegistryPath  string                    `json:"selected_registry_path"`
	Sender                *fixtureReportedEndpoint  `json:"sender"`
	SupportSurfaces       map[string]string         `json:"support_surfaces"`
	SystemKnowledgeStatus string                    `json:"system_knowledge_status"`
}

type fixtureSelectedDocument struct {
	ApplicationID       string `json:"application_id"`
	ArtifactSHA256      string `json:"artifact_sha256"`
	Path                string `json:"path"`
	SourceContentSHA256 string `json:"source_content_sha256"`
}

func TestSyntheticOrderTopologyRequiresExplicitRegistry(t *testing.T) {
	request := capturedOrderFixture(t, proposedOrderFixture(t, true))
	wire, report := mustBuildTopologyFixture(t, request)
	assertDeclaredConsumer(t, report, "inventory")
	assertDeclaredConsumer(t, report, "payment")
	assertUnknownConsumer(t, report, "audit", "receiver_binding_not_declared")
	checkFixturePayloadBindings(t, report, request)
	if err := Replay(wire, request); err != nil {
		t.Fatal(err)
	}
	recaptured := capturedOrderFixture(t, proposedOrderFixture(t, true))
	if rebuilt, _ := mustBuildTopologyFixture(t, recaptured); !bytes.Equal(rebuilt, wire) {
		t.Fatal("separate synthetic Git roots did not independently reproduce the exact topology artifact")
	}
	selection := request
	selection.RegistryPath, selection.RegistrySource = "", nil
	_, noSelection := mustBuildTopologyFixture(t, selection)
	assertNoRegistryBindings(t, noSelection)
	if Replay(wire, selection) == nil ||
		Replay(append(bytes.Clone(wire), '\n'), request) == nil {
		t.Fatal("topology replay accepted an omitted registry or noncanonical report bytes")
	}
	_, absent := mustBuildTopologyFixture(t, capturedOrderFixture(t, proposedOrderFixture(t, false)))
	assertNoRegistryBindings(t, absent)
}

func TestSyntheticOrderTopologyRetainsSelectedMissingRegistryPath(t *testing.T) {
	target := capturedOrderFixture(t, proposedOrderFixture(t, false))
	unselected, first := mustBuildTopologyFixture(t, target)
	target.RegistryPath = topologyRegistryPath
	selected, second := mustBuildTopologyFixture(t, target)
	assertNoRegistryBindings(t, first)
	assertNoRegistryBindings(t, second)
	if first.SelectedRegistryPath != "" || second.SelectedRegistryPath != target.RegistryPath ||
		bytes.Equal(unselected, selected) || Replay(unselected, target) == nil {
		t.Fatal("replay conflated an explicitly selected missing registry with no registry selection")
	}
}

func TestSyntheticOrderTopologyAllDeclaredConsumersStillDoNotProveRuntime(t *testing.T) {
	proposed := proposedOrderFixture(t, true)
	proposed.RegistrySource = canonicalTopologyRegistry(t, proposed.Sender, []fixtureRegistryReceiver{
		{Endpoint: fixtureOrderEndpoint("audit"), Role: "audit"},
		{Endpoint: fixtureOrderEndpoint("inventory"), Role: "inventory"},
		{Endpoint: fixtureOrderEndpoint("payment"), Role: "payment"},
	})
	_, report := mustBuildTopologyFixture(t, capturedOrderFixture(t, proposed))
	for _, role := range proposed.ExpectedConsumerRoles {
		assertDeclaredConsumer(t, report, role)
	}
}

func TestSyntheticOrderTopologyKeepsWrongDirectionUnknown(t *testing.T) {
	alleged := proposedOrderFixture(t, true)
	changeTopologyDocument(t, &alleged, "payment", `"action": "receive"`, `"action": "send"`)
	_, report := mustBuildTopologyFixture(t, capturedOrderFixture(t, alleged))
	assertUnknownConsumer(t, report, "payment", "receiver_action_not_receive")
	assertDeclaredConsumer(t, report, "inventory")
	assertUnknownConsumer(t, report, "audit", "receiver_binding_not_declared")
}

func TestSyntheticOrderTopologyRejectsStaleSameSizeBytesAndDoesNotInferNewSchema(t *testing.T) {
	alleged := capturedOrderFixture(t, proposedOrderFixture(t, true))
	wire, _ := mustBuildTopologyFixture(t, alleged)
	before, after := changeTopologyDocument(t, &alleged, "payment", `"paid"`, `"void"`)
	if len(before) != len(after) || bytes.Equal(before, after) {
		t.Fatal("fixture did not preserve length while changing payload preimage")
	}
	assertTopologyRejected(t, alleged)
	recaptured := capturedOrderFixture(t, alleged)
	_, report := mustBuildTopologyFixture(t, recaptured)
	assertUnknownConsumer(t, report, "payment", "receiver_channel_or_schema_mismatch")
	assertDeclaredConsumer(t, report, "inventory")
	if Replay(wire, recaptured) == nil {
		t.Fatal("topology replay conflated different payload schemas")
	}
}

func TestSyntheticOrderTopologyRejectsDuplicateDocumentAndApplicationIdentity(t *testing.T) {
	proposed := proposedOrderFixture(t, true)
	previous := capturedOrderFixture(t, proposed)
	duplicate := previous
	duplicate.Documents = append(slices.Clone(previous.Documents), previous.Documents[0])
	assertTopologyRejected(t, duplicate)
	changeTopologyDocument(t, &proposed, "audit", `"urn:forgeos:fixture:audit"`, `"urn:forgeos:fixture:payment"`)
	assertTopologyRejected(t, capturedOrderFixture(t, proposed))
}

func changeTopologyDocument(t *testing.T, request *Request, app, before, after string) ([]byte, []byte) {
	t.Helper()
	request.Documents = slices.Clone(request.Documents)
	path := fixtureOrderEndpoint(app).Path
	for index, file := range request.Documents {
		if file.Path != path {
			continue
		}
		if bytes.Count(file.Source, []byte(before)) != 1 {
			t.Fatalf("synthetic %s preimage does not contain exactly one edit location: %s", app, before)
		}
		changed := bytes.Replace(file.Source, []byte(before), []byte(after), 1)
		request.Documents[index].Source = changed
		return file.Source, changed
	}
	t.Fatalf("fixture lacks %s document", app)
	return nil, nil
}

func mustBuildTopologyFixture(t *testing.T, request Request) ([]byte, fixtureTopologyReport) {
	t.Helper()
	wire, err := Build(request)
	if err != nil {
		t.Fatal(err)
	}
	var report fixtureTopologyReport
	if err := json.Unmarshal(wire, &report); err != nil {
		t.Fatal(err)
	}
	if report.ActualConsumerStatus != "not_observed" || report.EventSupportStatus != "unknown" ||
		report.FreshnessStatus != "unknown" || report.SystemKnowledgeStatus != "unknown" ||
		report.Atomic == nil || *report.Atomic || !report.RequiresInvestigation ||
		len(report.ConsumerBindings) != 3 || len(report.SupportSurfaces) != 7 {
		t.Fatalf("topology inferred actual consumers or complete event support: %+v", report)
	}
	for index, role := range []string{"audit", "inventory", "payment"} {
		if report.ConsumerBindings[index].Role != role {
			t.Fatalf("declared ordered role %q was absent: %+v", role, report.ConsumerBindings)
		}
	}
	for _, surface := range []string{"idempotency", "observability", "ordering", "outbox", "replay"} {
		if report.SupportSurfaces[surface] != "not_observed" {
			t.Fatalf("fixture was mistaken for %s runtime evidence", surface)
		}
	}
	return wire, report
}

func assertDeclaredConsumer(t *testing.T, report fixtureTopologyReport, role string) {
	t.Helper()
	row := findTopologyConsumer(t, report, role)
	if row.Status != "declared_match" || row.ReasonCode != "declared_event_binding" || row.Binding == nil ||
		row.Receiver == nil || row.Receiver.Endpoint != fixtureOrderEndpoint(role) || report.Sender == nil ||
		row.Binding.Relation != "declared_event_binding" || row.Binding.FromNodeID != report.Sender.NodeID ||
		row.Binding.ToNodeID != row.Receiver.NodeID || row.Binding.FromNodeID == row.Binding.ToNodeID {
		t.Fatalf("explicit registry match for %q was not source-bound: %+v", role, row)
	}
}

func assertUnknownConsumer(t *testing.T, report fixtureTopologyReport, role, reason string) {
	t.Helper()
	row := findTopologyConsumer(t, report, role)
	if row.Status != "unknown" || row.ReasonCode != reason || row.Binding != nil {
		t.Fatalf("consumer %q was treated as declared without matching evidence: %+v", role, row)
	}
}

func checkFixturePayloadBindings(t *testing.T, report fixtureTopologyReport, request Request) {
	t.Helper()
	sources := make(map[string][]byte, len(request.Documents))
	for _, file := range request.Documents {
		sources[file.Path] = file.Source
	}
	if report.Sender == nil || report.Sender.Endpoint != request.Sender ||
		report.SupportSurfaces["registry"] != "partial" || report.SupportSurfaces["schema"] != "partial" {
		t.Fatal("selected source registry or sender did not produce partial declaration support")
	}
	checkFixtureEndpointPreimages(t, report.Sender, sources, "send")
	for _, role := range []string{"inventory", "payment"} {
		receiver := findTopologyConsumer(t, report, role).Receiver
		checkFixtureEndpointPreimages(t, receiver, sources, "receive")
		if receiver.Operation.PayloadSHA256 != report.Sender.Operation.PayloadSHA256 ||
			receiver.SourceContentSHA256 == report.Sender.SourceContentSHA256 {
			t.Fatal("equal event payload bytes were confused with equal whole application documents")
		}
	}
	confirmSelectedApplicationDeclarations(t, report, request)
}

func confirmSelectedApplicationDeclarations(t *testing.T, report fixtureTopologyReport, request Request) {
	t.Helper()
	if len(request.Documents) != 4 || len(report.SelectedDocuments) != len(request.Documents) ||
		report.SelectedRegistryPath != request.RegistryPath {
		t.Fatal("complete selected source identity is not retained in report")
	}
	for i, app := range []string{"audit", "inventory", "orders", "payment"} {
		input, proved := request.Documents[i], report.SelectedDocuments[i]
		endpoint := fixtureOrderEndpoint(app)
		projection, err := apicontractlexical.ProjectAsync(request.ProjectProduction, input.Source, input.Path)
		if err != nil {
			t.Fatal(err)
		}
		declaration := projection.Observation().Contract
		if input.Path != endpoint.Path || proved.Path != endpoint.Path ||
			proved.ApplicationID != endpoint.ApplicationID || declaration.ApplicationID != endpoint.ApplicationID ||
			proved.ArtifactSHA256 != fixtureRawSHA256(projection.JSON()) ||
			proved.SourceContentSHA256 != fixtureRawSHA256(input.Source) || len(declaration.Operations) != 1 {
			t.Fatalf("selected proof does not bind the distinct %s application source", app)
		}
		action := "receive"
		if app == "orders" {
			action = "send"
		}
		op := declaration.Operations[0]
		if op.Action != action || op.OperationID != endpoint.OperationID || op.ChannelAddress != "order.status.changed.v1" ||
			op.MessageName != "OrderStatusChanged" || op.PayloadSHA256 != report.Sender.Operation.PayloadSHA256 {
			t.Fatalf("%s differs from the intentionally matching sender declaration", app)
		}
	}
}

func checkFixtureEndpointPreimages(t *testing.T, endpoint *fixtureReportedEndpoint, sources map[string][]byte, action string) {
	t.Helper()
	source := sources[endpoint.Endpoint.Path]
	op := endpoint.Operation
	start, end := op.PayloadRange.StartByte, op.PayloadRange.EndByte
	if endpoint.SourceContentSHA256 != fixtureRawSHA256(source) || op.Action != action ||
		op.ChannelAddress != "order.status.changed.v1" || op.MessageName != "OrderStatusChanged" ||
		start < 0 || end > len(source) || start >= end ||
		fixtureRawSHA256(source[start:end]) != op.PayloadSHA256 {
		t.Fatalf("role %q did not trace an exact distinct source and payload preimage", action)
	}
}

func fixtureRawSHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func assertNoRegistryBindings(t *testing.T, report fixtureTopologyReport) {
	t.Helper()
	for _, role := range []string{"audit", "inventory", "payment"} {
		assertUnknownConsumer(t, report, role, "registry_not_observed")
	}
	if report.SupportSurfaces["registry"] != "not_observed" {
		t.Fatal("unselected registry was treated as observed")
	}
}

func findTopologyConsumer(t *testing.T, report fixtureTopologyReport, role string) fixtureConsumerBinding {
	t.Helper()
	for _, row := range report.ConsumerBindings {
		if row.Role == role {
			return row
		}
	}
	t.Fatalf("missing %q consumer row", role)
	return fixtureConsumerBinding{}
}

func assertTopologyRejected(t *testing.T, request Request) {
	t.Helper()
	wire, err := Build(request)
	if err == nil || wire != nil {
		t.Fatalf("invalid topology preimages did not fail closed: err=%v wire bytes=%d", err, len(wire))
	}
}

func fixtureOrderEndpoint(app string) Endpoint {
	operation := "onOrderStatusChanged"
	if app == "orders" {
		operation = "publishStatusChanged"
	}
	return Endpoint{
		ApplicationID: "urn:forgeos:fixture:" + app, OperationID: operation, Path: topologyCorpusDir + app + ".json",
	}
}

func proposedOrderFixture(t *testing.T, registered bool) Request {
	t.Helper()
	request := Request{
		Sender:                fixtureOrderEndpoint("orders"),
		ExpectedConsumerRoles: []string{"audit", "inventory", "payment"},
	}
	for _, app := range []string{"audit", "inventory", "orders", "payment"} {
		path := fixtureOrderEndpoint(app).Path
		raw, err := os.ReadFile(filepath.Join("..", "..", "..", filepath.FromSlash(path)))
		if err != nil {
			t.Fatal(err)
		}
		request.Documents = append(request.Documents, DocumentSource{Path: path, Source: raw})
	}
	if registered {
		request.RegistryPath = topologyRegistryPath
		request.RegistrySource = canonicalTopologyRegistry(t, request.Sender, []fixtureRegistryReceiver{
			{Endpoint: fixtureOrderEndpoint("inventory"), Role: "inventory"},
			{Endpoint: fixtureOrderEndpoint("payment"), Role: "payment"},
		})
	}
	return request
}

func canonicalTopologyRegistry(t *testing.T, sender Endpoint, receivers []fixtureRegistryReceiver) []byte {
	t.Helper()
	canonical, err := json.Marshal(fixtureRegistry{
		APIVersion: "forgeos.governance.explicit-event-topology/v1", EventName: "OrderStatusChanged",
		Receivers: receivers, Sender: sender, TransportID: "fixture-order-bus-v1",
	})
	if err != nil || bytes.ContainsAny(canonical, "\r\n") {
		t.Fatalf("failed to encode exact canonical synthetic registry: %v", err)
	}
	return canonical
}

func capturedOrderFixture(t *testing.T, request Request) Request {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range request.Documents {
		writeTopologyFixtureFile(t, root, file.Path, file.Source)
	}
	if request.RegistryPath != "" {
		writeTopologyFixtureFile(t, root, request.RegistryPath, request.RegistrySource)
	}
	gitTopologyFixture(t, git, root, "init", "-q", "--object-format=sha1")
	gitTopologyFixture(t, git, root, "add", "--", ".")
	gitTopologyFixture(t, git, root, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-qm", "synthetic order event topology fixture")
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	actual, err := projectsnapshot.Capture(ctx, root, []string{"PATH=" + filepath.Dir(git)}, topologyProjectID, topologyRunID)
	if err != nil {
		t.Fatal(err)
	}
	request.ProjectProduction = actual.JSON()
	return request
}

func writeTopologyFixtureFile(t *testing.T, root, path string, raw []byte) {
	t.Helper()
	destination := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(destination, raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

func gitTopologyFixture(t *testing.T, git, root string, args ...string) {
	t.Helper()
	command := exec.Command(git, append([]string{"-C", root, "-c", "core.autocrlf=false"}, args...)...)
	command.Env = []string{
		"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_DATE=2020-01-02T03:04:05Z", "GIT_COMMITTER_DATE=2020-01-02T03:04:05Z",
	}
	if body, err := command.CombinedOutput(); err != nil {
		t.Fatalf("synthetic fixture Git %q: %v: %s", args, err, body)
	}
}
