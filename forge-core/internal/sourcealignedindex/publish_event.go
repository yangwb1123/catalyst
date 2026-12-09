package sourcealignedindex

import (
	"bytes"
	"encoding/json"
	"fmt"

	"forgeos/forge-core/internal/eventtopology"
	"forgeos/forge-core/internal/projectsnapshot"
)

const (
	publishEventAPI    = "forgeos.governance.source-bound-declared-event-impact-paths/v1"
	publishEventDomain = "forgeos.governance.source-bound-declared-event-impact-paths.v1\x00"
)

// EventBridgeInput selects event declarations within the outer request's capture.
type EventBridgeInput struct {
	Documents     []eventtopology.DocumentSource
	Routes        []eventtopology.DeclaredRouteInput
	HandoffPath   string
	HandoffSource []byte
	Seeds         []eventtopology.Endpoint
}

type eventPublishProjection struct {
	ArtifactSHA256 string
	ReportSHA256   string
	view           publishEventView
}

type publishEventView struct {
	ActualConsumerStatus  string              `json:"actual_consumer_status"`
	APIVersion            string              `json:"api_version"`
	Atomic                *bool               `json:"atomic"`
	Authority             string              `json:"authority"`
	Canonicalization      string              `json:"canonicalization"`
	Edges                 []json.RawMessage   `json:"edges"`
	EventSupportStatus    string              `json:"event_support_status"`
	FreshnessStatus       string              `json:"freshness_status"`
	G3Eligible            *bool               `json:"g3_eligible"`
	Nodes                 []json.RawMessage   `json:"nodes"`
	ProjectID             string              `json:"project_id"`
	ReportSHA256          string              `json:"report_sha256"`
	RequiresInvestigation *bool               `json:"requires_investigation"`
	Routes                []publishEventRoute `json:"routes"`
	RunID                 string              `json:"run_id"`
	Seeds                 []publishEventSeed  `json:"seeds"`
	SourceEnvelopeSHA256  string              `json:"source_envelope_sha256"`
	SourceManifestSHA256  string              `json:"source_manifest_sha256"`
	SourceSnapshotSHA256  string              `json:"source_snapshot_sha256"`
	SystemImpactStatus    string              `json:"system_impact_status"`
	TraversalScope        string              `json:"traversal_scope"`
}

type publishEventRoute struct {
	Sender       eventtopology.Endpoint `json:"sender"`
	SenderNodeID string                 `json:"sender_node_id"`
}

type publishEventSeed struct {
	Endpoint eventtopology.Endpoint `json:"endpoint"`
	NodeID   string                 `json:"node_id"`
	Paths    []eventPublishPath     `json:"paths"`
	Status   string                 `json:"status"`
}

type eventPublishPath struct {
	Distance     int      `json:"distance"`
	EdgeIDs      []string `json:"edge_ids"`
	TargetNodeID string   `json:"target_node_id"`
}

type eventPublishMatch struct {
	Edges      []json.RawMessage  `json:"edges"`
	Nodes      []json.RawMessage  `json:"nodes"`
	Paths      []eventPublishPath `json:"paths"`
	SeedNodeID string             `json:"seed_node_id"`
}

func projectPublishEvent(spine projectsnapshot.Envelope, production []byte, input EventBridgeInput) (eventPublishProjection, error) {
	wire, err := eventtopology.TraceDeclaredEventPaths(eventtopology.DeclaredPathRequest{
		ProjectProduction: production, Documents: input.Documents, Routes: input.Routes,
		HandoffPath: input.HandoffPath, HandoffSource: input.HandoffSource, Seeds: input.Seeds,
	})
	if err != nil {
		return eventPublishProjection{}, fmt.Errorf("declared event path observation: %w", err)
	}
	return decodePublishEvent(spine, wire)
}

// Only invoked on a fresh native projection, never a caller-supplied artifact.
func decodePublishEvent(spine projectsnapshot.Envelope, wire []byte) (eventPublishProjection, error) {
	var view publishEventView
	if len(wire) == 0 || len(wire) > maxWireBytes || json.Unmarshal(wire, &view) != nil {
		return eventPublishProjection{}, fmt.Errorf("invalid native declared event path observation")
	}
	if !view.boundTo(spine) || !view.declarationOnly() || view.Edges == nil || view.Nodes == nil ||
		len(view.Routes) == 0 || len(view.Seeds) == 0 {
		return eventPublishProjection{}, fmt.Errorf("native event report is outside the exact declaration scope")
	}
	if err := verifyPublishEventSeal(view.ReportSHA256, wire); err != nil {
		return eventPublishProjection{}, err
	}
	return eventPublishProjection{ArtifactSHA256: rawDigest(wire), ReportSHA256: view.ReportSHA256, view: view}, nil
}

func (v publishEventView) boundTo(spine projectsnapshot.Envelope) bool {
	return v.SourceEnvelopeSHA256 == spine.EnvelopeSHA256 && v.SourceManifestSHA256 == spine.Snapshot.SourceManifestSHA256 &&
		v.SourceSnapshotSHA256 == spine.Snapshot.SnapshotSHA256 && v.ProjectID == spine.Snapshot.ProjectID && v.RunID == spine.Snapshot.RunID
}

func (v publishEventView) declarationOnly() bool {
	return v.APIVersion == publishEventAPI && v.Canonicalization == "forgeos.canonical-json/v1" &&
		v.Atomic != nil && !*v.Atomic && v.G3Eligible != nil && !*v.G3Eligible &&
		v.RequiresInvestigation != nil && *v.RequiresInvestigation && v.Authority == "none" &&
		v.ActualConsumerStatus == "not_observed" && v.FreshnessStatus == "unknown" &&
		v.EventSupportStatus == "unknown" && v.SystemImpactStatus == "unknown" &&
		v.TraversalScope == "selected_bound_declarations_only"
}

func verifyPublishEventSeal(want string, wire []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(wire, &fields); err != nil {
		return fmt.Errorf("decode native event fields: %w", err)
	}
	canonical, err := encodeCanonicalWire(fields)
	if err != nil || !bytes.Equal(wire, canonical) {
		return fmt.Errorf("native event report differs from its canonical bytes")
	}
	fields["report_sha256"] = json.RawMessage(`""`)
	preimage, err := encodeCanonicalWire(fields)
	if err != nil || domainDigest(publishEventDomain, preimage) != want {
		return fmt.Errorf("native event report seal mismatch")
	}
	return nil
}

func (p eventPublishProjection) matchSender(d declaredPublishSender) (*eventPublishMatch, error) {
	sender, seed, err := p.view.selectedSender(d.Endpoint)
	if err != nil || sender == "" || seed == nil || seed.NodeID == "" {
		return nil, err
	}
	if sender != seed.NodeID {
		return nil, fmt.Errorf("native event route sender and seed disagree on endpoint identity")
	}
	nodes, err := indexPublishRows[publishEventNode](p.view.Nodes, func(n publishEventNode) string { return n.NodeID })
	if err != nil {
		return nil, err
	}
	native, ok := nodes.values[sender]
	if !ok || native.Endpoint != d.Endpoint || native.Operation.Action != "send" {
		return nil, fmt.Errorf("native event seed does not identify the selected send declaration")
	}
	if native.SourceContentSHA256 != d.SourceContentSHA256 {
		return nil, nil
	}
	return p.view.selectSuffixes(*seed, nodes)
}

func (v publishEventView) selectedSender(endpoint eventtopology.Endpoint) (string, *publishEventSeed, error) {
	var route *publishEventRoute
	for i := range v.Routes {
		if v.Routes[i].Sender == endpoint {
			if route != nil {
				return "", nil, fmt.Errorf("ambiguous native event route sender")
			}
			route = &v.Routes[i]
		}
	}
	if route == nil {
		return "", nil, nil
	}
	var seed *publishEventSeed
	for i := range v.Seeds {
		if v.Seeds[i].Endpoint == endpoint {
			if seed != nil {
				return "", nil, fmt.Errorf("ambiguous native event seed")
			}
			seed = &v.Seeds[i]
		}
	}
	return route.SenderNodeID, seed, nil
}

type publishEventNode struct {
	Endpoint  eventtopology.Endpoint `json:"endpoint"`
	NodeID    string                 `json:"node_id"`
	Operation struct {
		Action string `json:"action"`
	} `json:"operation"`
	SourceContentSHA256 string `json:"source_content_sha256"`
}

type publishEventEdge struct {
	Association *bindingProof `json:"association"`
	EdgeID      string        `json:"edge_id"`
	FromNodeID  string        `json:"from_node_id"`
	ToNodeID    string        `json:"to_node_id"`
}

type publishEventSelection struct {
	Nodes map[string]bool
	Edges map[string]bool
}

type publishEventRows[T any] struct {
	ids    []string
	raw    []json.RawMessage
	values map[string]T
}

func indexPublishRows[T any](raw []json.RawMessage, id func(T) string) (publishEventRows[T], error) {
	out := publishEventRows[T]{ids: make([]string, 0, len(raw)), raw: raw, values: make(map[string]T, len(raw))}
	for _, row := range raw {
		var value T
		if err := json.Unmarshal(row, &value); err != nil {
			return publishEventRows[T]{}, fmt.Errorf("invalid native event witness: %w", err)
		}
		key := id(value)
		if _, duplicate := out.values[key]; key == "" || duplicate {
			return publishEventRows[T]{}, fmt.Errorf("missing or ambiguous native event witness identity")
		}
		out.ids = append(out.ids, key)
		out.values[key] = value
	}
	return out, nil
}

func (r publishEventRows[T]) selectIDs(include map[string]bool) []json.RawMessage {
	out := make([]json.RawMessage, 0, len(include))
	for i, id := range r.ids {
		if include[id] {
			out = append(out, r.raw[i])
		}
	}
	return out
}

func (v publishEventView) selectSuffixes(seed publishEventSeed, nodes publishEventRows[publishEventNode]) (*eventPublishMatch, error) {
	if seed.Paths == nil || seed.Status != "no_bound_path_observed" && seed.Status != "declared_paths_observed" ||
		(len(seed.Paths) == 0) != (seed.Status == "no_bound_path_observed") {
		return nil, fmt.Errorf("native event seed status and suffix paths disagree")
	}
	edges, err := indexPublishRows[publishEventEdge](v.Edges, func(e publishEventEdge) string { return e.EdgeID })
	if err != nil {
		return nil, err
	}
	selected := publishEventSelection{Nodes: map[string]bool{seed.NodeID: true}, Edges: map[string]bool{}}
	previous := ""
	for _, suffix := range seed.Paths {
		if suffix.TargetNodeID <= previous {
			return nil, fmt.Errorf("native event suffix targets repeat or lack canonical order")
		}
		if err := selected.addSuffix(seed.NodeID, suffix, nodes.values, edges.values); err != nil {
			return nil, err
		}
		previous = suffix.TargetNodeID
	}
	return &eventPublishMatch{
		Edges: edges.selectIDs(selected.Edges), Nodes: nodes.selectIDs(selected.Nodes),
		Paths: seed.Paths, SeedNodeID: seed.NodeID,
	}, nil
}

func (s publishEventSelection) addSuffix(seed string, suffix eventPublishPath, nodes map[string]publishEventNode, edges map[string]publishEventEdge) error {
	if suffix.Distance <= 0 || suffix.Distance != len(suffix.EdgeIDs) || suffix.Distance > len(edges) {
		return fmt.Errorf("invalid native event suffix distance")
	}
	visited := map[string]bool{seed: true}
	current := seed
	for _, edgeID := range suffix.EdgeIDs {
		edge, ok := edges[edgeID]
		if !ok || edge.Association == nil || edge.FromNodeID != current || visited[edge.ToNodeID] {
			return fmt.Errorf("native event suffix is not supported by a simple chain of exact witnesses")
		}
		if _, ok := nodes[edge.ToNodeID]; !ok {
			return fmt.Errorf("native event suffix is missing an endpoint witness")
		}
		current = edge.ToNodeID
		visited[current], s.Nodes[current], s.Edges[edgeID] = true, true, true
	}
	if current != suffix.TargetNodeID {
		return fmt.Errorf("native event suffix does not end at its target identity")
	}
	return nil
}
