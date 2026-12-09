package sourcealignedindex

import (
	"encoding/json"
	"fmt"
)

type operationRange struct {
	EndByte   int `json:"end_byte"`
	StartByte int `json:"start_byte"`
}

type contractEvidence struct {
	ArtifactSHA256 string         `json:"artifact_sha256"`
	ContentSHA256  string         `json:"content_sha256"`
	NodeID         string         `json:"node_id"`
	Path           string         `json:"path"`
	Range          operationRange `json:"range"`
}

type opaqueHTTPProjection struct {
	Contract struct {
		Operations []struct {
			ContractOperation
			Range operationRange `json:"range"`
		} `json:"operations"`
	} `json:"http_contract"`
	Source struct {
		Bytes         int64  `json:"bytes"`
		ContentSHA256 string `json:"content_sha256"`
		Path          string `json:"path"`
	} `json:"source"`
}

type contractNodeKey struct {
	Operation  ContractOperation `json:"operation"`
	ProjectID  string            `json:"project_id"`
	SourcePath string            `json:"source_path"`
}

func exactContractOperation(index *ExtendedProjection, selector ContractOperation) (*contractEvidence, error) {
	// These bytes can only come from the opaque, checked producer in the index;
	// this narrow decoding never admits a caller-supplied HTTP artifact.
	wire := index.http.JSON()
	var native opaqueHTTPProjection
	if err := json.Unmarshal(wire, &native); err != nil {
		return nil, fmt.Errorf("invalid owned HTTP observation: %w", err)
	}
	var result *contractEvidence
	for _, row := range native.Contract.Operations {
		if row.ContractOperation != selector {
			continue
		}
		if result != nil || row.Range.StartByte < 0 || row.Range.EndByte <= row.Range.StartByte ||
			int64(row.Range.EndByte) > native.Source.Bytes {
			return nil, fmt.Errorf("ambiguous or invalid owned HTTP operation range")
		}
		identity, err := encodeCanonicalWire(contractNodeKey{selector, index.view.ProjectID, native.Source.Path})
		if err != nil {
			return nil, err
		}
		result = &contractEvidence{
			ArtifactSHA256: rawDigest(wire), ContentSHA256: native.Source.ContentSHA256,
			NodeID: "contract-operation-" + domainDigest("forgeos.governance.contract-operation.identity.v1\x00", identity),
			Path:   native.Source.Path, Range: row.Range,
		}
	}
	return result, nil
}

func declaredRouteStep(contract contractEvidence, routeID string, proof bindingProof) (impactStep, error) {
	identity, err := encodeCanonicalWire(struct {
		BindingPath string `json:"binding_path"`
		FromNodeID  string `json:"from_node_id"`
		ToNodeID    string `json:"to_node_id"`
	}{proof.Path, contract.NodeID, routeID})
	if err != nil {
		return impactStep{}, err
	}
	return impactStep{
		Direction: "forward", FromNodeID: contract.NodeID, ToNodeID: routeID, Relation: "declared_route_binding",
		EdgeID: "contract-binding-" + domainDigest("forgeos.governance.declared-route-binding.identity.v1\x00", identity),
		SourceRanges: []impactEvidence{{
			ContentSHA256: proof.ContentSHA256, EndByte: proof.EndByte, Path: proof.Path, StartByte: proof.StartByte,
		}},
	}, nil
}
