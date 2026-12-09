package eventtopology

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"forgeos/forge-core/internal/projectsnapshot"
)

const (
	pathHandoffAPI      = "forgeos.governance.declared-event-handoffs/v1"
	pathHandoffDomain   = "forgeos.governance.declared-application-handoff.identity.v1\x00"
	maxPathHandoffBytes = 64 << 10
	maxPathHandoffPairs = 32
)

type pathHandoffPair struct {
	From Endpoint `json:"from"`
	To   Endpoint `json:"to"`
}

type pathHandoffDocument struct {
	APIVersion string            `json:"api_version"`
	Handoffs   []pathHandoffPair `json:"handoffs"`
}

type pathHandoffCheck struct {
	EdgeID     string   `json:"edge_id"`
	From       Endpoint `json:"from"`
	ReasonCode string   `json:"reason_code"`
	Status     string   `json:"status"`
	To         Endpoint `json:"to"`
}

type pathHandoffEvidence struct {
	Binding      *registryEvidence  `json:"binding"`
	Checks       []pathHandoffCheck `json:"checks"`
	SelectedPath string             `json:"selected_path"`
	Status       string             `json:"status"`
}

type pathHandoffGraph struct {
	Edges    []pathEdge
	Nodes    map[string]*endpointEvidence
	Evidence pathHandoffEvidence
}

func projectPathHandoffs(spine projectsnapshot.Envelope, docs map[string]attachedDocument, path string, raw []byte) (pathHandoffGraph, error) {
	declaration, proof, err := bindPathHandoffs(spine, path, raw)
	if err != nil {
		return pathHandoffGraph{}, err
	}
	result := pathHandoffGraph{
		Edges: []pathEdge{},
		Nodes: map[string]*endpointEvidence{},
		Evidence: pathHandoffEvidence{
			Binding: proof, Checks: []pathHandoffCheck{}, SelectedPath: path, Status: "unknown",
		},
	}
	if declaration == nil {
		return result, nil
	}
	result.Evidence.Status = "captured_declaration"
	for _, pair := range declaration.Handoffs {
		if err := result.addPair(docs, spine.Snapshot.ProjectID, pair); err != nil {
			return pathHandoffGraph{}, err
		}
	}
	return result, nil
}

func bindPathHandoffs(spine projectsnapshot.Envelope, path string, raw []byte) (*pathHandoffDocument, *registryEvidence, error) {
	if path == "" && len(raw) == 0 {
		return nil, nil, nil
	}
	if !validRegistryPath(path) || !strings.HasSuffix(path, ".json") || len(raw) > maxPathHandoffBytes {
		return nil, nil, fmt.Errorf("explicit event handoff selection is outside bounds")
	}
	entry, err := exactRegistryEntry(spine.Snapshot.SourceManifest.Entries, path)
	if err != nil {
		return nil, nil, fmt.Errorf("event handoff source: %w", err)
	}
	if len(raw) == 0 && (entry == nil || entry.Kind == "tracked_absent") {
		return nil, nil, nil
	}
	if len(raw) == 0 || entry == nil || entry.Kind != "regular" ||
		entry.Bytes != int64(len(raw)) || entry.ContentSHA256 == nil || *entry.ContentSHA256 != rawDigest(raw) {
		return nil, nil, fmt.Errorf("event handoff does not match exact regular capture entry")
	}
	document, err := decodePathHandoffDocument(raw)
	if err != nil {
		return nil, nil, err
	}
	return document, &registryEvidence{
		Bytes: entry.Bytes, ContentSHA256: *entry.ContentSHA256, EndByte: len(raw),
		EntrySHA256: entry.EntrySHA256, Path: entry.Path, PathSHA256: entry.PathSHA256,
	}, nil
}

func decodePathHandoffDocument(raw []byte) (*pathHandoffDocument, error) {
	var document pathHandoffDocument
	if len(raw) == 0 || len(raw) > maxPathHandoffBytes || json.Unmarshal(raw, &document) != nil {
		return nil, fmt.Errorf("invalid explicit event handoff JSON")
	}
	canonical, err := encodeCanonical(document)
	if err != nil || !bytes.Equal(raw, canonical) {
		return nil, fmt.Errorf("explicit event handoffs require exact canonical JSON")
	}
	if document.APIVersion != pathHandoffAPI || document.Handoffs == nil || len(document.Handoffs) > maxPathHandoffPairs {
		return nil, fmt.Errorf("unsupported explicit event handoff profile")
	}
	for i, pair := range document.Handoffs {
		if !validEndpoint(pair.From) || !validEndpoint(pair.To) || pair.From.ApplicationID != pair.To.ApplicationID ||
			i > 0 && comparePathHandoffPairs(document.Handoffs[i-1], pair) >= 0 {
			return nil, fmt.Errorf("event handoff endpoints must be within one application and pairs must be sorted and unique")
		}
	}
	return &document, nil
}

func comparePathHandoffPairs(left, right pathHandoffPair) int {
	if order := comparePathEndpoints(left.From, right.From); order != 0 {
		return order
	}
	return comparePathEndpoints(left.To, right.To)
}

func (g *pathHandoffGraph) addPair(docs map[string]attachedDocument, projectID string, pair pathHandoffPair) error {
	from, err := findEndpoint(docs, pair.From, projectID)
	if err != nil {
		return err
	}
	to, err := findEndpoint(docs, pair.To, projectID)
	if err != nil {
		return err
	}
	row := pathHandoffCheck{From: pair.From, To: pair.To, Status: "unknown"}
	switch {
	case from == nil:
		row.ReasonCode = "handoff_source_operation_not_observed"
	case from.Operation.Action != "receive":
		row.ReasonCode = "handoff_source_action_not_receive"
	case to == nil:
		row.ReasonCode = "handoff_target_operation_not_observed"
	case to.Operation.Action != "send":
		row.ReasonCode = "handoff_target_action_not_send"
	default:
		edge, err := pathHandoffEdge(g.Evidence.Binding, from, to)
		if err != nil {
			return err
		}
		g.Edges = append(g.Edges, edge)
		g.Nodes[from.NodeID], g.Nodes[to.NodeID] = from, to
		row.EdgeID, row.ReasonCode, row.Status = edge.EdgeID, edge.Relation, "declared_match"
	}
	g.Evidence.Checks = append(g.Evidence.Checks, row)
	return nil
}

func pathHandoffEdge(proof *registryEvidence, from, to *endpointEvidence) (pathEdge, error) {
	key, err := encodeCanonical(struct {
		FromNodeID string `json:"from_node_id"`
		ToNodeID   string `json:"to_node_id"`
	}{from.NodeID, to.NodeID})
	if err != nil {
		return pathEdge{}, err
	}
	return pathEdge{
		Association: proof, EdgeID: "declared-application-handoff-" + domainDigest(pathHandoffDomain, key),
		FromNodeID: from.NodeID, Relation: "declared_application_handoff", ToNodeID: to.NodeID,
	}, nil
}
