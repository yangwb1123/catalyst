//go:build unix

package eventtopology

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"forgeos/forge-core/internal/apicontractlexical"
	"forgeos/forge-core/internal/projectsnapshot"
)

func TestDeclaredEventPathTrackedTransitiveWitness(t *testing.T) {
	request := capturedDeclaredPathFixture(t)
	wire, report := requirePathIntegration(t, request)
	if err := ReplayDeclaredEventPaths(wire, request); err != nil {
		t.Fatal(err)
	}
	if len(report.Edges) != 3 || len(report.Nodes) != 4 || len(report.Seeds) != 2 ||
		report.Seeds[0].Endpoint != pathFixtureOrders || report.Seeds[0].Status != "declared_paths_observed" ||
		len(report.Seeds[0].Paths) != 3 || report.Seeds[1].Endpoint != pathFixtureUnobserved ||
		report.Seeds[1].Status != "seed_not_observed" || report.Seeds[1].NodeID != "" ||
		report.Seeds[1].Paths == nil || len(report.Seeds[1].Paths) != 0 {
		t.Fatalf("unexpected scope or observed seed set: %+v", report.Seeds)
	}
	assertIntegrationPath(t, report, pathFixturePaymentReceive, []string{pathFixtureOrdersRegistry})
	assertIntegrationPath(t, report, pathFixturePaymentSend, []string{pathFixtureOrdersRegistry, pathFixtureHandoff})
	assertIntegrationPath(t, report, pathFixtureAudit, []string{pathFixtureOrdersRegistry, pathFixtureHandoff, pathFixturePaymentRegistry})
	checkIntegrationSources(t, request, report)
	checkIntegrationNativeRoutes(t, request, report)
	checkIntegrationUnknownRole(t, report)
	checkIntegrationReportSeal(t, wire, report)
}

func TestDeclaredEventPathNeedsBothExplicitAssociations(t *testing.T) {
	request := capturedDeclaredPathFixture(t)
	full, _ := requirePathIntegration(t, request)
	unlinked := request
	unlinked.HandoffPath, unlinked.HandoffSource = "", nil
	_, withoutHandoff := requirePathIntegration(t, unlinked)
	if len(withoutHandoff.Edges) != 2 || len(withoutHandoff.Seeds[0].Paths) != 1 ||
		withoutHandoff.Handoffs.Status != "unknown" || ReplayDeclaredEventPaths(full, unlinked) == nil {
		t.Fatal("withdrawing explicit handoff did not remove transitive reachability")
	}
	assertIntegrationPath(t, withoutHandoff, pathFixturePaymentReceive, []string{pathFixtureOrdersRegistry})
	unlinked = request
	unlinked.Routes = slices.Clone(request.Routes)
	unlinked.Routes[1].RegistryPath, unlinked.Routes[1].RegistrySource = "", nil
	_, withoutRegistry := requirePathIntegration(t, unlinked)
	downstream := withoutRegistry.Routes[1].ConsumerRoles[0]
	if len(withoutRegistry.Edges) != 2 || len(withoutRegistry.Seeds[0].Paths) != 2 ||
		downstream.Status != "unknown" || downstream.EdgeID != "" ||
		downstream.ReasonCode != "registry_not_observed" || ReplayDeclaredEventPaths(full, unlinked) == nil {
		t.Fatal("withdrawing downstream registry did not remove audit reachability")
	}
	assertIntegrationPath(t, withoutRegistry, pathFixturePaymentSend, []string{pathFixtureOrdersRegistry, pathFixtureHandoff})
}

func TestDeclaredEventPathRejectsStalePreimageAndChangesOnRecapture(t *testing.T) {
	original := capturedDeclaredPathFixture(t)
	full, before := requirePathIntegration(t, original)
	changed := original
	changed.Documents = slices.Clone(original.Documents)
	source := changed.Documents[0].Source
	changed.Documents[0].Source = bytes.Replace(source, []byte(`"name":"PaymentChanged"`), []byte(`"name":"Paymentchanged"`), 1)
	if len(source) != len(changed.Documents[0].Source) || bytes.Equal(source, changed.Documents[0].Source) {
		t.Fatal("expected a distinct, same-size document preimage")
	}
	assertIntegrationPathRejected(t, changed)
	recaptured := capturePathIntegration(t, changed)
	_, after := requirePathIntegration(t, recaptured)
	downstream := after.Routes[1].ConsumerRoles[0]
	if after.SourceEnvelopeSHA256 == before.SourceEnvelopeSHA256 ||
		after.SourceManifestSHA256 == before.SourceManifestSHA256 ||
		len(after.Seeds[0].Paths) != 2 || downstream.Status != "unknown" ||
		downstream.ReasonCode != "receiver_channel_or_schema_mismatch" ||
		ReplayDeclaredEventPaths(full, recaptured) == nil {
		t.Fatal("recapture did not require a new proof and remove unsupported downstream route")
	}
	recaptured.Documents = original.Documents
	assertIntegrationPathRejected(t, recaptured)
}

func TestDeclaredEventPathReplayRejectsResealedForgedPathOrAuthority(t *testing.T) {
	request := capturedDeclaredPathFixture(t)
	wire, report := requirePathIntegration(t, request)
	for i := range report.Seeds[0].Paths {
		path := &report.Seeds[0].Paths[i]
		if len(path.EdgeIDs) == 3 {
			path.EdgeIDs[0], path.EdgeIDs[1] = path.EdgeIDs[1], path.EdgeIDs[0]
		}
	}
	seeds := jsonFixturePathBytes(t, report.Seeds)
	base := independentPathFields(t, wire)
	mutations := []struct {
		key   string
		value json.RawMessage
	}{
		{"seeds", seeds},
		{"g3_eligible", json.RawMessage(`true`)},
		{"authority", json.RawMessage(`"grant"`)},
		{"system_impact_status", json.RawMessage(`"no_impact"`)},
	}
	for _, mutation := range mutations {
		base[mutation.key] = mutation.value
		forged := independentPathReseal(t, base)
		if bytes.Equal(forged, wire) || ReplayDeclaredEventPaths(forged, request) == nil {
			t.Fatalf("exact replay accepted independently re-sealed %s", mutation.key)
		}
		base = independentPathFields(t, wire)
	}
	if ReplayDeclaredEventPaths(append(bytes.Clone(wire), '\n'), request) == nil {
		t.Fatal("exact replay accepted noncanonical expected bytes")
	}
}

func requirePathIntegration(t *testing.T, request DeclaredPathRequest) ([]byte, declaredPathReport) {
	t.Helper()
	wire, err := TraceDeclaredEventPaths(request)
	if err != nil {
		t.Fatal(err)
	}
	var report declaredPathReport
	if err := json.Unmarshal(wire, &report); err != nil {
		t.Fatal(err)
	}
	if report.APIVersion != "forgeos.governance.source-bound-declared-event-impact-paths/v1" ||
		report.SystemImpactStatus != "unknown" || report.EventSupportStatus != "unknown" ||
		report.FreshnessStatus != "unknown" || report.ActualConsumerStatus != "not_observed" ||
		report.TraversalScope != "selected_bound_declarations_only" || !report.RequiresInvestigation ||
		report.Authority != "none" || report.Atomic || report.G3Eligible {
		t.Fatal("declaration traversal claimed currentness, authority, or runtime")
	}
	return wire, report
}

func assertIntegrationPathRejected(t *testing.T, request DeclaredPathRequest) {
	t.Helper()
	if wire, err := TraceDeclaredEventPaths(request); err == nil || wire != nil {
		t.Fatalf("invalid captured preimage unexpectedly produced %d bytes: %v", len(wire), err)
	}
}

func assertIntegrationPath(t *testing.T, report declaredPathReport, target Endpoint, associations []string) {
	t.Helper()
	seed := report.Seeds[0]
	targetID := findIntegrationEndpoint(t, report, target).NodeID
	at := slices.IndexFunc(seed.Paths, func(p declaredPath) bool { return p.TargetNodeID == targetID })
	if at < 0 || seed.Paths[at].Distance != len(associations) || len(seed.Paths[at].EdgeIDs) != len(associations) {
		t.Fatalf("missing exact path to %s, paths: %+v", target.OperationID, seed.Paths)
	}
	cursor := seed.NodeID
	for i, id := range seed.Paths[at].EdgeIDs {
		position := slices.IndexFunc(report.Edges, func(edge pathEdge) bool { return edge.EdgeID == id })
		if position < 0 {
			t.Fatalf("missing path edge %s", id)
		}
		edge := report.Edges[position]
		relation := "declared_event_binding"
		if associations[i] == pathFixtureHandoff {
			relation = "declared_application_handoff"
		}
		if edge.FromNodeID != cursor || edge.Association == nil || edge.Association.Path != associations[i] || edge.Relation != relation {
			t.Fatalf("path edge %s was disconnected or had the wrong exact association", id)
		}
		cursor = edge.ToNodeID
	}
	if cursor != targetID {
		t.Fatal("path stopped at the wrong endpoint")
	}
}

func findIntegrationEndpoint(t *testing.T, report declaredPathReport, endpoint Endpoint) *endpointEvidence {
	t.Helper()
	for _, node := range report.Nodes {
		if node.Endpoint == endpoint {
			return node
		}
	}
	t.Fatalf("missing exact endpoint %s", endpoint.OperationID)
	return nil
}

func checkIntegrationUnknownRole(t *testing.T, report declaredPathReport) {
	t.Helper()
	unknown := report.Routes[0].ConsumerRoles[0]
	if unknown.Role != "loyalty" || unknown.Status != "unknown" ||
		unknown.EdgeID != "" || unknown.ReceiverNodeID != "" ||
		unknown.ReasonCode != "receiver_binding_not_declared" {
		t.Fatalf("undeclared role was treated as reachable: %+v", unknown)
	}
}

func checkIntegrationSources(t *testing.T, request DeclaredPathRequest, report declaredPathReport) {
	t.Helper()
	capture, err := projectsnapshot.Decode(request.ProjectProduction)
	if err != nil {
		t.Fatal(err)
	}
	spine := capture.Envelope()
	if report.SourceEnvelopeSHA256 != spine.EnvelopeSHA256 ||
		report.SourceSnapshotSHA256 != spine.Snapshot.SnapshotSHA256 ||
		report.SourceManifestSHA256 != spine.Snapshot.SourceManifestSHA256 {
		t.Fatal("report did not preserve exact source capture identities")
	}
	sources := map[string][]byte{request.HandoffPath: request.HandoffSource}
	for _, route := range request.Routes {
		sources[route.RegistryPath] = route.RegistrySource
	}
	if len(report.Documents) != len(request.Documents) {
		t.Fatal("report did not preserve all selected source documents")
	}
	for i, document := range request.Documents {
		sources[document.Path] = document.Source
		proof := report.Documents[i].Source
		if proof.Path != document.Path {
			t.Fatal("document source path was relabeled")
		}
		assertIntegrationManifestProof(t, spine, proof, document.Source)
	}
	for _, edge := range report.Edges {
		assertIntegrationManifestProof(t, spine, *edge.Association, sources[edge.Association.Path])
	}
	for _, node := range report.Nodes {
		checkIntegrationEndpointRanges(t, node, sources[node.Endpoint.Path])
	}
}

func assertIntegrationManifestProof(t *testing.T, spine projectsnapshot.Envelope, proof registryEvidence, source []byte) {
	t.Helper()
	if len(source) == 0 || proof.Bytes != int64(len(source)) || proof.ContentSHA256 != fixtureRawSHA256(source) ||
		proof.StartByte != 0 || proof.EndByte != len(source) {
		t.Fatalf("wrong supplied preimage or source range for %s", proof.Path)
	}
	for _, entry := range spine.Snapshot.SourceManifest.Entries {
		if entry.Path == proof.Path && entry.Kind == "regular" && entry.EntrySHA256 == proof.EntrySHA256 &&
			entry.PathSHA256 == proof.PathSHA256 && entry.Bytes == proof.Bytes && entry.ContentSHA256 != nil &&
			*entry.ContentSHA256 == proof.ContentSHA256 {
			return
		}
	}
	t.Fatalf("selected witness did not identify a captured regular entry: %s", proof.Path)
}

func checkIntegrationEndpointRanges(t *testing.T, node *endpointEvidence, source []byte) {
	t.Helper()
	if node.SourceContentSHA256 != fixtureRawSHA256(source) {
		t.Fatal("endpoint digest did not identify its exact source bytes")
	}
	op := node.Operation
	operation := integrationRange(t, source, op.OperationRange)
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(operation, &fields); err != nil || string(fields["action"]) != `"`+op.Action+`"` ||
		op.OperationID != node.Endpoint.OperationID {
		t.Fatal("operation range did not reproduce the exact typed source operation")
	}
	channel := integrationRange(t, source, op.ChannelRange)
	message := integrationRange(t, source, op.MessageRange)
	payload := integrationRange(t, source, op.PayloadRange)
	if !bytes.Contains(channel, jsonFixturePathBytes(t, op.ChannelAddress)) ||
		!bytes.Contains(message, jsonFixturePathBytes(t, op.MessageName)) || !bytes.Contains(message, payload) ||
		fixtureRawSHA256(payload) != op.PayloadSHA256 {
		t.Fatal("endpoint source ranges did not reproduce channel, message and payload evidence")
	}
}

func integrationRange(t *testing.T, raw []byte, span apicontractlexical.AsyncRange) []byte {
	t.Helper()
	if span.StartByte < 0 || span.EndByte <= span.StartByte || span.EndByte > len(raw) {
		t.Fatalf("invalid endpoint source range: %+v", span)
	}
	return raw[span.StartByte:span.EndByte]
}

func checkIntegrationNativeRoutes(t *testing.T, request DeclaredPathRequest, report declaredPathReport) {
	t.Helper()
	if len(report.Routes) != len(request.Routes) {
		t.Fatal("report lost selected explicit routes")
	}
	for i, route := range request.Routes {
		native, err := Build(Request{
			ProjectProduction: request.ProjectProduction, Documents: request.Documents,
			Sender: route.Sender, RegistryPath: route.RegistryPath, RegistrySource: route.RegistrySource,
			ExpectedConsumerRoles: route.ExpectedConsumerRoles,
		})
		if err != nil {
			t.Fatal(err)
		}
		proof := report.Routes[i]
		if proof.Sender != route.Sender || proof.NativeArtifactSHA256 != fixtureRawSHA256(native) ||
			proof.NativeReportSHA256 != checkTopologyGoldenSeal(t, native) {
			t.Fatal("cross-application path used a different native v1 route result")
		}
	}
}

func checkIntegrationReportSeal(t *testing.T, wire []byte, report declaredPathReport) {
	t.Helper()
	fields := independentPathFields(t, wire)
	ordered := jsonFixturePathBytes(t, fields)
	if !bytes.Equal(wire, ordered) || !bytes.Equal(wire, independentPathReseal(t, fields)) ||
		report.ReportSHA256 == "" {
		t.Fatal("declared path report is not independently reproduced canonical JSON")
	}
}

func independentPathFields(t *testing.T, raw []byte) map[string]json.RawMessage {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	return fields
}

func independentPathReseal(t *testing.T, fields map[string]json.RawMessage) []byte {
	t.Helper()
	const domain = "forgeos.governance.source-bound-declared-event-impact-paths.v1\x00"
	fields["report_sha256"] = json.RawMessage(`""`)
	raw := jsonFixturePathBytes(t, fields)
	fields["report_sha256"] = jsonFixturePathBytes(t, fixtureRawSHA256(append([]byte(domain), raw...)))
	return jsonFixturePathBytes(t, fields)
}
