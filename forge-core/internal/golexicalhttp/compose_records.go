package golexicalhttp

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	overlayNodePrefix       = "http-overlay-node-"
	overlayEdgePrefix       = "http-overlay-edge-"
	overlayNodeDomain       = "forgeos.governance.go-lexical-http-overlay-node-identity.v1"
	overlayEdgeDomain       = "forgeos.governance.go-lexical-http-overlay-edge-identity.v1"
	maxOverlayNodes         = 32_768
	maxOverlayEdges         = 65_536
	maxOverlayProofs        = 262_144
	maxOverlayProofsPerRow  = 16_384
	maxOverlayTextBytes     = 16 << 10
	maxOverlayIdentityBytes = 16 << 20
	maxOverlayEvidenceBytes = 32 << 20
)

type overlayNodeRecord struct {
	view   OverlayNode
	proofs map[Evidence]struct{}
}

type overlayEdgeKey struct {
	from, to, relation, axis, role, discriminator string
}

type overlayEdgeRecord struct {
	key    overlayEdgeKey
	proofs map[Evidence]struct{}
}

// overlayBuilder retains only distinct records and proofs. Endpoint membership
// and the proof's correspondence to exact source bytes are checked by Compose.
type overlayBuilder struct {
	projectID         string
	nodes             map[string]overlayNodeRecord
	edges             map[string]overlayEdgeRecord
	nodesLeft         int
	edgesLeft         int
	proofsLeft        int
	identityBytesLeft int
	evidenceBytesLeft int
}

func newOverlayBuilder(projectID string) *overlayBuilder {
	return &overlayBuilder{
		projectID: projectID, nodes: make(map[string]overlayNodeRecord),
		edges:     make(map[string]overlayEdgeRecord),
		nodesLeft: maxOverlayNodes, edgesLeft: maxOverlayEdges, proofsLeft: maxOverlayProofs,
		identityBytesLeft: maxOverlayIdentityBytes, evidenceBytesLeft: maxOverlayEvidenceBytes,
	}
}

func (builder *overlayBuilder) node(kind, profile string, components []string, evidence ...Evidence) (string, error) {
	size, err := builder.nodeIdentitySize(kind, profile, components)
	if err != nil {
		return "", err
	}
	fields := append([]string{builder.projectID, kind, profile}, components...)
	id := overlayNodePrefix + overlayDigest(overlayNodeDomain, fields)
	record, present := builder.nodes[id]
	switch {
	case present:
		if record.view.NodeType != kind || record.view.IdentityProfile != profile ||
			record.view.ProjectID != builder.projectID || !slices.Equal(record.view.Components, components) {
			return "", fmt.Errorf("overlay node identity collision")
		}
	case builder.nodesLeft == 0 || size > builder.identityBytesLeft:
		return "", fmt.Errorf("overlay node or identity size limit exceeded")
	}
	additions, cost, err := builder.pendingEvidence(record.proofs, evidence)
	if err != nil {
		return "", err
	}
	if !present {
		builder.nodesLeft--
		builder.identityBytesLeft -= size
		record.view = OverlayNode{
			NodeID: id, NodeType: kind, IdentityProfile: profile, ProjectID: builder.projectID,
			Components: slices.Clone(components),
		}
	}
	record.proofs = builder.commitEvidence(record.proofs, additions, cost)
	builder.nodes[id] = record
	return id, nil
}

func (builder *overlayBuilder) nodeIdentitySize(kind, profile string, components []string) (int, error) {
	if !validProjectID(builder.projectID) || !validOverlayText(profile, 160) ||
		kind != "api" && kind != "symbol" && kind != "test" || len(components) == 0 || len(components) > 16 {
		return 0, fmt.Errorf("invalid overlay node identity")
	}
	size := len(builder.projectID) + len(kind) + len(profile)
	for _, part := range components {
		if !validOverlayText(part, maxOverlayTextBytes) || len(part) > maxOverlayTextBytes-size {
			return 0, fmt.Errorf("invalid or oversized overlay node identity component")
		}
		size += len(part)
	}
	return size, nil
}

func (builder *overlayBuilder) edge(from, to, relation, axis, role, discriminator string, evidence ...Evidence) (string, error) {
	key := overlayEdgeKey{from, to, relation, axis, role, discriminator}
	if !validProjectID(builder.projectID) || !validOverlayEndpoint(from) ||
		!validOverlayEndpoint(to) || !key.allowed() || !validOverlayText(discriminator, 512) {
		return "", fmt.Errorf("invalid overlay edge identity")
	}
	fields := []string{builder.projectID, from, to, relation, axis, role, discriminator}
	id := overlayEdgePrefix + overlayDigest(overlayEdgeDomain, fields)
	size := len(builder.projectID) + len(from) + len(to) + len(relation) +
		len(axis) + len(role) + len(discriminator)
	record, present := builder.edges[id]
	switch {
	case present:
		if record.key != key {
			return "", fmt.Errorf("overlay edge identity collision")
		}
	case builder.edgesLeft == 0 || size > builder.identityBytesLeft:
		return "", fmt.Errorf("overlay edge or identity size limit exceeded")
	}
	additions, cost, err := builder.pendingEvidence(record.proofs, evidence)
	if err != nil {
		return "", err
	}
	if !present {
		builder.edgesLeft--
		builder.identityBytesLeft -= size
		record.key = key
	}
	record.proofs = builder.commitEvidence(record.proofs, additions, cost)
	builder.edges[id] = record
	return id, nil
}

func (key overlayEdgeKey) allowed() bool {
	switch key.relation {
	case "exposes", "implements", "calls":
		return key.axis == "static_source" && key.role == "compile"
	case "depends_on":
		return key.axis == "static_source" && key.role == "test"
	case "contains":
		return key.axis == "structural" && key.role == ""
	default:
		return false
	}
}

func validOverlayEndpoint(value string) bool {
	if digest, ok := strings.CutPrefix(value, overlayNodePrefix); ok {
		return validOverlaySHA256(digest)
	}
	digest, ok := strings.CutPrefix(value, "graph-node-")
	return ok && validOverlaySHA256(digest)
}

func (builder *overlayBuilder) pendingEvidence(existing map[Evidence]struct{}, batch []Evidence) (map[Evidence]struct{}, int, error) {
	if len(batch) == 0 || len(batch) > maxOverlayProofsPerRow {
		return nil, 0, fmt.Errorf("overlay record requires a bounded nonempty evidence batch")
	}
	var pending map[Evidence]struct{}
	cost := 0
	for _, evidence := range batch {
		if _, found := existing[evidence]; found {
			continue
		}
		if _, found := pending[evidence]; found {
			continue
		}
		if !validOverlayText(evidence.Path, maxOverlayTextBytes) ||
			!validOverlaySHA256(evidence.ContentSHA256) || evidence.StartByte < 0 ||
			evidence.EndByte <= evidence.StartByte {
			return nil, 0, fmt.Errorf("invalid overlay source range")
		}
		size := len(evidence.Path) + len(evidence.ContentSHA256) + 16
		if len(existing)+len(pending) >= maxOverlayProofsPerRow ||
			len(pending) >= builder.proofsLeft || size > builder.evidenceBytesLeft-cost {
			return nil, 0, fmt.Errorf("overlay evidence count or size limit exceeded")
		}
		if pending == nil {
			pending = make(map[Evidence]struct{})
		}
		pending[evidence] = struct{}{}
		cost += size
	}
	return pending, cost, nil
}

func (builder *overlayBuilder) commitEvidence(existing, pending map[Evidence]struct{}, cost int) map[Evidence]struct{} {
	builder.proofsLeft -= len(pending)
	builder.evidenceBytesLeft -= cost
	if existing == nil {
		return pending
	}
	maps.Copy(existing, pending)
	return existing
}

// The profile frames the tuple count first and then each UTF-8 field's byte
// length, using unsigned base-128 integers. No source or evidence fact is
// part of either stable identity preimage.
func overlayDigest(domain string, fields []string) string {
	digest := sha256.New()
	_, _ = digest.Write([]byte(domain))
	_, _ = digest.Write([]byte{0})
	writeOverlayLength(digest, len(fields))
	for _, field := range fields {
		writeOverlayLength(digest, len(field))
		_, _ = digest.Write([]byte(field))
	}
	return hex.EncodeToString(digest.Sum(nil))
}

func writeOverlayLength(digest hash.Hash, size int) {
	var encoded [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(encoded[:], uint64(size))
	_, _ = digest.Write(encoded[:n])
}

func validOverlaySHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	for i := range len(value) {
		if ch := value[i]; (ch < '0' || ch > '9') && (ch < 'a' || ch > 'f') {
			return false
		}
	}
	return true
}

func validOverlayText(value string, maximum int) bool {
	if value == "" || len(value) > maximum || !utf8.ValidString(value) {
		return false
	}
	for _, ch := range value {
		if unicode.IsControl(ch) || ch == 0x061c || ch == 0x200e || ch == 0x200f ||
			ch >= 0x2028 && ch <= 0x202e || ch >= 0x2066 && ch <= 0x2069 {
			return false
		}
	}
	return true
}

func (builder *overlayBuilder) records() ([]OverlayNode, []OverlayEdge) {
	nodes := make([]OverlayNode, 0, len(builder.nodes))
	for _, record := range builder.nodes {
		view := record.view
		view.Components = slices.Clone(view.Components)
		view.Evidence = sortedOverlayEvidence(record.proofs)
		nodes = append(nodes, view)
	}
	slices.SortFunc(nodes, func(a, b OverlayNode) int { return cmp.Compare(a.NodeID, b.NodeID) })
	edges := make([]OverlayEdge, 0, len(builder.edges))
	for id, record := range builder.edges {
		key := record.key
		edges = append(edges, OverlayEdge{
			EdgeID: id, FromID: key.from, ToID: key.to, Relation: key.relation, Axis: key.axis,
			SourceRole: key.role, Discriminator: key.discriminator, Evidence: sortedOverlayEvidence(record.proofs),
		})
	}
	slices.SortFunc(edges, func(a, b OverlayEdge) int { return cmp.Compare(a.EdgeID, b.EdgeID) })
	return nodes, edges
}

func sortedOverlayEvidence(proofs map[Evidence]struct{}) []Evidence {
	evidence := make([]Evidence, 0, len(proofs))
	for proof := range proofs {
		evidence = append(evidence, proof)
	}
	slices.SortFunc(evidence, func(a, b Evidence) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.ContentSHA256, b.ContentSHA256),
			cmp.Compare(a.StartByte, b.StartByte), cmp.Compare(a.EndByte, b.EndByte))
	})
	return evidence
}
