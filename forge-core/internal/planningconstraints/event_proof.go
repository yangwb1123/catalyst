package planningconstraints

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"

	"forgeos/forge-core/internal/sourcealignedindex"
)

const (
	eventBridgeAPI    = "forgeos.governance.source-bound-http-event-impact-paths/v1"
	eventBridgeDomain = "forgeos.governance.source-bound-http-event-impact-paths.v1\x00"
)

type nativeEventBridge struct {
	APIVersion       string              `json:"api_version"`
	Atomic           *bool               `json:"atomic"`
	Authority        string              `json:"authority"`
	Bridge           *nativePublishLink  `json:"bridge"`
	Canonicalization string              `json:"canonicalization"`
	DeliveryStatus   string              `json:"delivery_status"`
	Event            eventBridgeIdentity `json:"event"`
	EventMatch       *nativeEventMatch   `json:"event_match"`
	FreshnessStatus  string              `json:"freshness_status"`
	G3Eligible       *bool               `json:"g3_eligible"`
	HTTP             eventBridgeIdentity `json:"http"`
	HTTPPrefix       *struct {
		TargetNodeID string `json:"target_node_id"`
	} `json:"http_prefix"`
	ProjectID             string   `json:"project_id"`
	ReportSHA256          string   `json:"report_sha256"`
	RequiresInvestigation *bool    `json:"requires_investigation"`
	RunID                 string   `json:"run_id"`
	SourceEnvelopeSHA256  string   `json:"source_envelope_sha256"`
	SourceManifestSHA256  string   `json:"source_manifest_sha256"`
	SourceSnapshotSHA256  string   `json:"source_snapshot_sha256"`
	SystemImpactStatus    string   `json:"system_impact_status"`
	TraceStatus           string   `json:"trace_status"`
	UnknownReasonCodes    []string `json:"unknown_reason_codes"`
}

type nativePublishLink struct {
	EdgeID     string `json:"edge_id"`
	FromNodeID string `json:"from_node_id"`
	Relation   string `json:"relation"`
	ToNodeID   string `json:"to_node_id"`
}

func projectEventConsumerProof(request RequestV3, planningRaw []byte, report constraintWire) (eventConsumerProof, error) {
	result := newEventConsumerProof(request.Event != nil)
	if request.Event == nil {
		return result, nil
	}
	wire, prescanSHA, err := buildSelectedEventBridge(request, planningRaw)
	if err != nil {
		return eventConsumerProof{}, err
	}
	native, err := decodeFreshEventBridge(wire, prescanSHA, report)
	if err != nil {
		return eventConsumerProof{}, err
	}
	result.DeclaredConsumers, err = projectDeclaredEventConsumers(native.EventMatch)
	if err != nil {
		return eventConsumerProof{}, err
	}
	result.Bridge = &eventBridgeIdentity{ArtifactSHA256: rawDigest(wire), ReportSHA256: native.ReportSHA256}
	result.Status = native.TraceStatus
	result.UnknownReasonCodes = slices.Clone(native.UnknownReasonCodes)
	if len(result.DeclaredConsumers) == 0 {
		result.UnknownReasonCodes = append(result.UnknownReasonCodes, "no_declared_receive_target_observed")
	}
	slices.Sort(result.UnknownReasonCodes)
	result.UnknownReasonCodes = slices.Compact(result.UnknownReasonCodes)
	return result, nil
}

func buildSelectedEventBridge(request RequestV3, planningRaw []byte) ([]byte, string, error) {
	selected := request.Planning.Impact
	if selected == nil || selected.Index == nil {
		return nil, "", fmt.Errorf("selected event consumer evidence requires the planning HTTP prescan and index")
	}
	if graph := request.Assessment.Graph; graph != nil && !bytes.Equal(graph.JSON(), selected.Index.JSON()) {
		return nil, "", fmt.Errorf("assessment graph differs from the selected planning HTTP index")
	}
	var planning struct {
		Impact struct {
			EvidenceStatus    string `json:"evidence_status"`
			PrescanWireSHA256 string `json:"prescan_wire_sha256"`
			Status            string `json:"status"`
		} `json:"impact"`
	}
	if json.Unmarshal(planningRaw, &planning) != nil || !validDigest(planning.Impact.PrescanWireSHA256) ||
		planning.Impact.Status != "unknown" || (planning.Impact.EvidenceStatus != "source_bound_lexical_only" &&
		planning.Impact.EvidenceStatus != "lexical_scope_unresolved") {
		return nil, "", fmt.Errorf("selected event consumer evidence requires the fresh capture-bound HTTP prescan")
	}
	wire, err := sourcealignedindex.TraceHTTPEventBridge(selected.Index, sourcealignedindex.HTTPEventBridgeRequest{
		ProjectProduction: request.Planning.ProjectProduction, HTTPSelector: selected.Selector,
		RouteBindingPath: selected.BindingPath, RouteBindingSource: selected.BindingSource,
		AssociationPath: request.Event.AssociationPath, AssociationSource: request.Event.AssociationSource,
		Event: request.Event.Event,
	})
	if err != nil {
		return nil, "", fmt.Errorf("constraint HTTP/event bridge evidence: %w", err)
	}
	return wire, planning.Impact.PrescanWireSHA256, nil
}

// Only called on the native bridge wire just rebuilt from typed inputs.
func decodeFreshEventBridge(raw []byte, prescanSHA string, report constraintWire) (nativeEventBridge, error) {
	var native nativeEventBridge
	if len(raw) == 0 || len(raw) > maxWireBytes || json.Unmarshal(raw, &native) != nil ||
		!native.inScope(report, prescanSHA) || !native.declarationOnly() || !native.validTraceShape() {
		return nativeEventBridge{}, fmt.Errorf("native HTTP/event bridge differs from the bound planning prescan or declaration scope")
	}
	if err := verifyNativeEventBridgeSeal(raw, native.ReportSHA256); err != nil {
		return nativeEventBridge{}, err
	}
	return native, nil
}

func (n nativeEventBridge) inScope(report constraintWire, prescanSHA string) bool {
	return n.ProjectID == report.ProjectID && n.RunID == report.RunID &&
		n.SourceEnvelopeSHA256 == report.SourceEnvelopeSHA256 &&
		n.SourceManifestSHA256 == report.SourceManifestSHA256 &&
		n.SourceSnapshotSHA256 == report.SourceSnapshotSHA256 &&
		n.HTTP.ArtifactSHA256 == prescanSHA && validDigest(n.HTTP.ReportSHA256) &&
		validDigest(n.Event.ArtifactSHA256) && validDigest(n.Event.ReportSHA256)
}

func (n nativeEventBridge) declarationOnly() bool {
	return n.APIVersion == eventBridgeAPI && n.Canonicalization == "forgeos.canonical-json/v1" &&
		n.Atomic != nil && !*n.Atomic && n.G3Eligible != nil && !*n.G3Eligible &&
		n.RequiresInvestigation != nil && *n.RequiresInvestigation && n.Authority == "none" &&
		n.DeliveryStatus == "not_observed" && n.FreshnessStatus == "unknown" && n.SystemImpactStatus == "unknown" &&
		slices.Contains(n.UnknownReasonCodes, "runtime_event_delivery_not_observed") &&
		slices.Contains(n.UnknownReasonCodes, "system_impact_not_established") &&
		!slices.Contains(n.UnknownReasonCodes, "index_not_bound_to_supplied_capture")
}

func (n nativeEventBridge) validTraceShape() bool {
	if n.TraceStatus == "unknown" {
		return n.Bridge == nil && n.HTTPPrefix == nil && n.EventMatch == nil
	}
	if n.Bridge == nil || n.HTTPPrefix == nil || n.EventMatch == nil ||
		n.Bridge.EdgeID == "" || n.Bridge.Relation != "declared_publish_association" ||
		n.Bridge.FromNodeID == "" || n.Bridge.FromNodeID != n.HTTPPrefix.TargetNodeID ||
		n.Bridge.ToNodeID == "" || n.Bridge.ToNodeID != n.EventMatch.SeedNodeID ||
		n.EventMatch.Paths == nil {
		return false
	}
	return n.TraceStatus == "declared_publisher_link_observed" && len(n.EventMatch.Paths) == 0 ||
		n.TraceStatus == "declared_cross_surface_paths_observed" && len(n.EventMatch.Paths) != 0
}

func verifyNativeEventBridgeSeal(raw []byte, seal string) error {
	var fields map[string]json.RawMessage
	if !validDigest(seal) || json.Unmarshal(raw, &fields) != nil {
		return fmt.Errorf("invalid native HTTP/event report seal")
	}
	canonical, err := encodeWire(fields)
	if err != nil || !bytes.Equal(raw, canonical) {
		return fmt.Errorf("native HTTP/event report is not its exact canonical wire")
	}
	fields["report_sha256"] = json.RawMessage(`""`)
	preimage, err := encodeWire(fields)
	if err != nil || rawDigest(append([]byte(eventBridgeDomain), preimage...)) != seal {
		return fmt.Errorf("native HTTP/event report seal does not match its exact preimage")
	}
	return nil
}
