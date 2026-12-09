//go:build unix

package sourcealignedindex

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"forgeos/forge-core/internal/eventtopology"
)

func TestPublishBridgeIntegrationJoinsOneExactHTTPAndEventWitness(t *testing.T) {
	fixture := newPublishBridgeIntegrationFixture(t)
	raw, report := tracePublishBridgeIntegration(t, fixture.Index, fixture.Bridge)
	if report.TraceStatus != "declared_cross_surface_paths_observed" || report.Bridge == nil ||
		report.HTTPPrefix == nil || report.EventMatch == nil || report.Association == nil {
		t.Fatalf("synthetic explicit declaration did not join its two exact proofs: %s, %v", report.TraceStatus, report.Unknown)
	}
	if ReplayHTTPEventBridge(raw, fixture.Extended, fixture.Bridge) != nil {
		t.Fatal("cold replay did not independently rebuild the same bound bridge")
	}
	assertPublishBridgeProof(t, fixture.Bridge, report)
	assertPublishBridgeNativeReports(t, fixture, report)
	assertPublishBridgeSuffix(t, report.EventMatch, true, 3)
	checkPublishBridgeReSeal(t, raw, fixture)
}

func TestPublishBridgeIntegrationWithdrawnAssociationOrRoutesRemainUnknown(t *testing.T) {
	fixture := newPublishBridgeIntegrationFixture(t)
	withdrawAssociation := fixture.Bridge
	withdrawAssociation.AssociationPath, withdrawAssociation.AssociationSource = "", nil
	checkNoPublishLink(t, fixture.Index, withdrawAssociation, "explicit_publish_association_not_observed")
	withdrawHTTP := fixture.Bridge
	withdrawHTTP.RouteBindingPath, withdrawHTTP.RouteBindingSource = "", nil
	checkNoPublishLink(t, fixture.Index, withdrawHTTP, "declared_native_http_call_not_observed")

	staged := fixture.Bridge
	staged.Event.HandoffPath, staged.Event.HandoffSource = "", nil
	_, noHandoff := tracePublishBridgeIntegration(t, fixture.Index, staged)
	assertPublishBridgeSuffix(t, noHandoff.EventMatch, false, 1)

	staged = fixture.Bridge
	staged.Event.Routes = slices.Clone(staged.Event.Routes)
	staged.Event.Routes[1].RegistryPath, staged.Event.Routes[1].RegistrySource = "", nil
	_, noDownstream := tracePublishBridgeIntegration(t, fixture.Index, staged)
	assertPublishBridgeSuffix(t, noDownstream.EventMatch, false, 2)

	staged.Event.Routes[0].RegistryPath, staged.Event.Routes[0].RegistrySource = "", nil
	_, noRegistry := tracePublishBridgeIntegration(t, fixture.Index, staged)
	if noRegistry.TraceStatus != "declared_publisher_link_observed" ||
		!slices.Contains(noRegistry.Unknown, "no_bound_downstream_event_path_observed") {
		t.Fatal("explicit publish association without bound downstream edges lost its investigation state")
	}
	assertPublishBridgeSuffix(t, noRegistry.EventMatch, false, 0)
}

func TestPublishBridgeIntegrationRejectsOldCaptureOrDetachedBytes(t *testing.T) {
	fixture := newPublishBridgeIntegrationFixture(t)
	raw, _ := tracePublishBridgeIntegration(t, fixture.Index, fixture.Bridge)
	checkNoPublishLink(t, fixture.Previous, fixture.Bridge, "index_not_bound_to_supplied_capture")
	mutated := fixture.Bridge
	mutated.AssociationSource = bytes.Clone(mutated.AssociationSource)
	mutated.AssociationSource[0] ^= 1
	requirePublishBridgeError(t, fixture.Index, mutated)
	aliasedRole := fixture.Bridge
	aliasedRole.AssociationPath, aliasedRole.AssociationSource = aliasedRole.RouteBindingPath, aliasedRole.RouteBindingSource
	requirePublishBridgeError(t, fixture.Index, aliasedRole)

	writeAlignedSource(t, fixture.Corpus.root, "bridge-worktree-note.txt", []byte("same HEAD, changed capture\n"))
	newInput, rebound, current := recapturePublishBridge(t, fixture, fixture.Bridge)
	checkNoPublishLink(t, fixture.Index, rebound, "index_not_bound_to_supplied_capture")
	currentRaw, report := tracePublishBridgeIntegration(t, current, rebound)
	if bytes.Equal(raw, currentRaw) || report.TraceStatus != "declared_cross_surface_paths_observed" ||
		ReplayHTTPEventBridge(raw, newInput, rebound) == nil ||
		ReplayHTTPEventBridge(raw, fixture.Extended, rebound) == nil {
		t.Fatal("new capture did not rebuild exact declared evidence or accepted an unequal old cold replay")
	}
}

func TestPublishBridgeIntegrationWrongGoWitnessRemainsUnknown(t *testing.T) {
	fixture := newPublishBridgeIntegrationFixture(t)
	var declared publishBridgeRecordedAssociation
	if err := json.Unmarshal(fixture.Bridge.AssociationSource, &declared); err != nil {
		t.Fatal(err)
	}
	for _, mutation := range []struct {
		name  string
		alter func(*publishBridgeRecordedAssociation)
	}{
		{"wrong_exact_domain_node", func(d *publishBridgeRecordedAssociation) {
			d.GoTarget.NodeID = "http-overlay-node-" + strings.Repeat("f", 64)
		}},
		{"wrong_exact_domain_edge", func(d *publishBridgeRecordedAssociation) {
			d.GoCallEdgeID = "http-overlay-edge-" + strings.Repeat("f", 64)
		}},
		{"wrong_definition_range", func(d *publishBridgeRecordedAssociation) {
			d.GoTarget.Definition.EndByte++
		}},
	} {
		t.Run(mutation.name, func(t *testing.T) {
			changed := declared
			mutation.alter(&changed)
			modified := recapturePublishDeclaration(t, fixture, changed)
			checkNoPublishLink(t, modified.Index, modified.Bridge, "declared_native_http_call_not_observed")
		})
	}
}

func TestPublishBridgeIntegrationSenderMustBeSelectedRouteAndSeed(t *testing.T) {
	fixture := newPublishBridgeIntegrationFixture(t)
	noSeed := fixture.Bridge
	noSeed.Event.Seeds = []eventtopology.Endpoint{noSeed.Event.Routes[1].Sender}
	checkNoPublishLink(t, fixture.Index, noSeed, "declared_event_sender_not_bound_to_selected_route_and_seed")
	noRoute := fixture.Bridge
	noRoute.Event.Routes = append([]eventtopology.DeclaredRouteInput{}, noRoute.Event.Routes[1:]...)
	checkNoPublishLink(t, fixture.Index, noRoute, "declared_event_sender_not_bound_to_selected_route_and_seed")

	var declared publishBridgeRecordedAssociation
	if err := json.Unmarshal(fixture.Bridge.AssociationSource, &declared); err != nil {
		t.Fatal(err)
	}
	declared.EventSender.Endpoint = eventtopology.Endpoint{
		ApplicationID: fixture.Bridge.Event.Routes[1].Sender.ApplicationID,
		OperationID:   "receiveOrder", Path: fixture.Bridge.Event.Routes[1].Sender.Path,
	}
	declared.EventSender.SourceContentSHA256 = publishBridgeEventSourceSHA(t, fixture.Bridge.Event, declared.EventSender.Endpoint)
	recaptured := recapturePublishDeclaration(t, fixture, declared)
	wrongAction := recaptured.Bridge
	wrongAction.Event.Seeds = []eventtopology.Endpoint{declared.EventSender.Endpoint}
	wrongAction.Event.Routes = []eventtopology.DeclaredRouteInput{
		{Sender: declared.EventSender.Endpoint, ExpectedConsumerRoles: []string{"audit"}},
	}
	checkNoPublishLink(t, recaptured.Index, wrongAction, "declared_event_sender_not_bound_to_selected_route_and_seed")
}

func recapturePublishDeclaration(t *testing.T, fixture publishBridgeIntegrationFixture, changed publishBridgeRecordedAssociation) publishBridgeIntegrationFixture {
	t.Helper()
	fixture.Bridge.AssociationSource = marshalPublishBridgeTest(t, changed)
	writeAlignedSource(t, fixture.Corpus.root, fixture.Bridge.AssociationPath, fixture.Bridge.AssociationSource)
	fixture.Extended, fixture.Bridge, fixture.Index = recapturePublishBridge(t, fixture, fixture.Bridge)
	return fixture
}

func tracePublishBridgeIntegration(t *testing.T, index *ExtendedProjection, request HTTPEventBridgeRequest) ([]byte, httpEventBridgeWire) {
	t.Helper()
	raw, err := TraceHTTPEventBridge(index, request)
	if err != nil {
		t.Fatal(err)
	}
	var report httpEventBridgeWire
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	if report.APIVersion != "forgeos.governance.source-bound-http-event-impact-paths/v1" ||
		report.Authority != "none" || report.G3Eligible || report.Atomic ||
		report.DeliveryStatus != "not_observed" || report.FreshnessStatus != "unknown" ||
		report.SystemImpactStatus != "unknown" || !report.RequiresInvestigation {
		t.Fatal("lexical bridge was promoted into a runtime conclusion or authority")
	}
	return raw, report
}

func checkNoPublishLink(t *testing.T, index *ExtendedProjection, request HTTPEventBridgeRequest, reason string) {
	t.Helper()
	_, report := tracePublishBridgeIntegration(t, index, request)
	if report.TraceStatus != "unknown" || report.Bridge != nil || report.HTTPPrefix != nil || report.EventMatch != nil ||
		!slices.Contains(report.Unknown, reason) {
		t.Fatalf("unobserved association fabricated a link or hid reason %q: status=%s reasons=%v", reason, report.TraceStatus, report.Unknown)
	}
}

func requirePublishBridgeError(t *testing.T, index *ExtendedProjection, request HTTPEventBridgeRequest) {
	t.Helper()
	if raw, err := TraceHTTPEventBridge(index, request); err == nil || raw != nil {
		t.Fatal("invalid selected association bytes produced a report")
	}
}
