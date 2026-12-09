package assessmentinput

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"forgeos/forge-core/internal/projectsnapshot"
)

const (
	wireAPI      = "forgeos.governance.assessment-input-alignment-preview/v1"
	wireDomain   = "forgeos.governance.assessment-input-alignment-preview.v1\x00"
	maxWireBytes = 2 << 20
)

type inputWire struct {
	AlignmentStatus       string              `json:"alignment_status"`
	APIVersion            string              `json:"api_version"`
	AssessmentJoinStatus  string              `json:"assessment_join_status"`
	AssessmentReceipt     *string             `json:"assessment_receipt"`
	Authority             string              `json:"authority"`
	Canonicalization      string              `json:"canonicalization"`
	ChangeID              string              `json:"change_id"`
	Context               contextEvidence     `json:"context"`
	Design                designEvidence      `json:"design"`
	FreshnessStatus       string              `json:"freshness_status"`
	G3Eligible            bool                `json:"g3_eligible"`
	Graph                 graphEvidence       `json:"graph"`
	Participants          participantEvidence `json:"participants"`
	ProjectID             string              `json:"project_id"`
	ReportSHA256          string              `json:"report_sha256"`
	RequiresInvestigation bool                `json:"requires_investigation"`
	RunID                 string              `json:"run_id"`
	SourceEnvelopeSHA256  string              `json:"source_envelope_sha256"`
	SourceManifestSHA256  string              `json:"source_manifest_sha256"`
	SourceRevision        string              `json:"source_revision"`
	SourceSnapshotSHA256  string              `json:"source_snapshot_sha256"`
}

func newInputWire(spine projectsnapshot.Envelope, changeID string) inputWire {
	snapshot := spine.Snapshot
	return inputWire{
		AlignmentStatus: "unknown", APIVersion: wireAPI,
		AssessmentJoinStatus: "not_performed", Authority: "none", Canonicalization: "forgeos.canonical-json/v1",
		ChangeID: changeID, FreshnessStatus: "unknown", ProjectID: snapshot.ProjectID,
		RequiresInvestigation: true, RunID: snapshot.RunID, SourceEnvelopeSHA256: spine.EnvelopeSHA256,
		SourceManifestSHA256: snapshot.SourceManifestSHA256, SourceRevision: snapshot.SourceManifest.SourceRevision,
		SourceSnapshotSHA256: snapshot.SnapshotSHA256,
	}
}

func sealInputWire(value inputWire) ([]byte, error) {
	value.ReportSHA256 = ""
	preimage, err := encodeWire(value)
	if err != nil {
		return nil, err
	}
	value.ReportSHA256 = domainDigest(wireDomain, preimage)
	return encodeWire(value)
}

func encodeWire(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	if buffer.Len() > maxWireBytes+1 {
		return nil, fmt.Errorf("assessment input report exceeds wire bounds")
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte{'\n'}), nil
}

func domainDigest(domain string, value []byte) string {
	hash := sha256.New()
	_, _ = hash.Write([]byte(domain))
	_, _ = hash.Write(value)
	return hex.EncodeToString(hash.Sum(nil))
}

func rawDigest(value []byte) string {
	digest := sha256.Sum256(value)
	return hex.EncodeToString(digest[:])
}

func validDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, c := range value {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func validLabel(value string) bool {
	if len(value) == 0 || len(value) > 160 {
		return false
	}
	for i, c := range value {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			continue
		}
		if i == 0 || c != '.' && c != '_' && c != '-' && c != ':' && c != '/' {
			return false
		}
	}
	return true
}
