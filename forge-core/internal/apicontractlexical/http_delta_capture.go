package apicontractlexical

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"forgeos/forge-core/internal/projectsnapshot"
)

type deltaDocument struct {
	Evidence deltaSideEvidence
	Model    *httpContract
	Raw      []byte
}

type deltaSideEvidence struct {
	ArtifactSHA256       string          `json:"artifact_sha256"`
	DeclarationsSHA256   string          `json:"declarations_sha256"`
	PathsRange           *sourceRange    `json:"paths_range"`
	ProjectID            string          `json:"project_id"`
	RunID                string          `json:"run_id"`
	Source               *sourceEvidence `json:"source"`
	SourceEnvelopeSHA256 string          `json:"source_envelope_sha256"`
	SourceManifestSHA256 string          `json:"source_manifest_sha256"`
	SourceSnapshotSHA256 string          `json:"source_snapshot_sha256"`
	Status               string          `json:"status"`
}

// Bind before interpreting input bytes. A missing capture observation is
// not an empty paths map; an observed unsupported document is not a deletion.
func projectHTTPDeltaSide(request Request) (deltaDocument, error) {
	if request.Profile != OpenAPI31PayloadDeclarations || !validDeltaSourcePath(request.Path) ||
		len(request.ContractSource) > maxDocumentBytes {
		return deltaDocument{}, fmt.Errorf("HTTP delta requires a bounded OpenAPI JSON source selection")
	}
	production, err := projectsnapshot.Decode(request.ProjectProduction)
	if err != nil {
		return deltaDocument{}, fmt.Errorf("HTTP delta source capture: %w", err)
	}
	envelope := production.Envelope()
	for _, entry := range envelope.Snapshot.SourceManifest.Entries {
		if entry.Path != request.Path {
			continue
		}
		if entry.Kind == "tracked_absent" && request.ContractSource == nil {
			break
		}
		if request.ContractSource == nil {
			return deltaDocument{}, fmt.Errorf("HTTP delta requires the captured regular source preimage")
		}
		bound, err := bindEntry(request.ContractSource, envelope, entry)
		if err != nil {
			return deltaDocument{}, err
		}
		return projectBoundHTTPDelta(bound, newDeltaSideEvidence(envelope))
	}
	if request.ContractSource != nil {
		return deltaDocument{}, fmt.Errorf("HTTP delta preimage is not admitted by the source capture")
	}
	return deltaDocument{Evidence: newDeltaSideEvidence(envelope)}, nil
}

func newDeltaSideEvidence(envelope projectsnapshot.Envelope) deltaSideEvidence {
	snapshot := envelope.Snapshot
	return deltaSideEvidence{
		ProjectID: snapshot.ProjectID, RunID: snapshot.RunID, SourceEnvelopeSHA256: envelope.EnvelopeSHA256,
		SourceManifestSHA256: snapshot.SourceManifestSHA256, SourceSnapshotSHA256: snapshot.SnapshotSHA256,
		Status: "not_observed",
	}
}

func projectBoundHTTPDelta(bound boundDocument, evidence deltaSideEvidence) (deltaDocument, error) {
	evidence.Source = &bound.source
	evidence.Status = "unsupported_document"
	root, err := parseDocument(bound.raw)
	if err != nil {
		return deltaDocument{Evidence: evidence}, nil
	}
	http, err := extractHTTP(root)
	if err != nil {
		return deltaDocument{Evidence: evidence}, nil
	}
	artifact, declarations, err := sealDeltaNativeHTTP(bound, &http)
	if err != nil {
		return deltaDocument{}, err
	}
	evidence.ArtifactSHA256, evidence.DeclarationsSHA256 = artifact, declarations
	pathsRange := root.at("paths").rangeInSource
	evidence.PathsRange = &pathsRange
	evidence.Status = "observed"
	return deltaDocument{Evidence: evidence, Model: &http, Raw: bound.raw}, nil
}

// Preserve both the whole native artifact digest and the native v1
// domain digest. Only the exact projection of the bound bytes is sealed.
func sealDeltaNativeHTTP(bound boundDocument, http *httpContract) (string, string, error) {
	wire, err := sealContract(contractWire{
		APIVersion: wireAPI, APIEventCoverage: "partial", Canonicalization: "forgeos.canonical-json/v1",
		ConsumerStatus: "not_observed", ContractProfile: OpenAPI31PayloadDeclarations, FreshnessStatus: "unknown",
		HTTPContract: http, ProjectID: bound.projectID, RunID: bound.runID, SchemaEvaluationStatus: "not_performed",
		Source: bound.source, SystemKnowledgeStatus: "unknown", TransportStatus: "not_observed",
	})
	if err != nil {
		return "", "", err
	}
	var identity struct {
		DeclarationsSHA256 string `json:"declarations_sha256"`
	}
	if err := json.Unmarshal(wire, &identity); err != nil {
		return "", "", err
	}
	return rawDigest(wire), identity.DeclarationsSHA256, nil
}

func validDeltaSourcePath(value string) bool {
	if len(value) > maxPathBytes || !strings.HasSuffix(value, ".json") || strings.Contains(value, "\\") ||
		!utf8.ValidString(value) || utf8.RuneCountInString(value) > 4096 {
		return false
	}
	if value[1] == ':' && (value[0] >= 'a' && value[0] <= 'z' || value[0] >= 'A' && value[0] <= 'Z') {
		return false
	}
	parts := strings.Split(value, "/")
	if len(parts) > 256 {
		return false
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	for _, r := range value {
		if unicode.IsControl(r) || r == 0xfeff || r == 0x061c || r == 0x200e || r == 0x200f ||
			r >= 0x2028 && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
			return false
		}
	}
	return true
}
