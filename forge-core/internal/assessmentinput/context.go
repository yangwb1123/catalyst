package assessmentinput

import (
	"fmt"

	"forgeos/forge-core/internal/contextpackagecontract"
	"forgeos/forge-core/internal/projectsnapshot"
)

type contextEvidence struct {
	ContextSHA256           string `json:"context_sha256"`
	FreshnessStatus         string `json:"freshness_status"`
	PackageArtifactSHA256   string `json:"package_artifact_sha256"`
	ProjectionSHA256        string `json:"projection_sha256"`
	RequestArtifactSHA256   string `json:"request_artifact_sha256"`
	RequestSHA256           string `json:"request_sha256"`
	SourceRevision          string `json:"source_revision"`
	SourceRevisionAlignment string `json:"source_revision_alignment"`
	SourceTreeAlignment     string `json:"source_tree_alignment"`
	SourceTreeSHA256        string `json:"source_tree_sha256"`
}

func projectContext(requestRaw, packageRaw []byte, capture projectsnapshot.Envelope, changeID string) (contextEvidence, error) {
	request, err := contextpackagecontract.DecodeCanonicalRequest(requestRaw)
	if err != nil {
		return contextEvidence{}, fmt.Errorf("context request: %w", err)
	}
	if err := checkContextScope(request, capture.Snapshot, changeID); err != nil {
		return contextEvidence{}, err
	}
	pkg, err := contextpackagecontract.DecodeCanonicalPackage(packageRaw)
	if err != nil {
		return contextEvidence{}, fmt.Errorf("context package: %w", err)
	}
	if err := contextpackagecontract.ValidatePackage(request, pkg, contextByteCounter{}); err != nil {
		return contextEvidence{}, fmt.Errorf("context package replay: %w", err)
	}
	return contextEvidence{
		ContextSHA256: pkg.ContextSHA256, FreshnessStatus: "unknown",
		PackageArtifactSHA256: rawDigest(packageRaw), ProjectionSHA256: pkg.ProjectionSHA256,
		RequestArtifactSHA256: rawDigest(requestRaw), RequestSHA256: pkg.RequestSHA256,
		SourceRevision:          pkg.SourceBinding.SourceRevision,
		SourceRevisionAlignment: "matched_declared_label_only",
		SourceTreeAlignment:     "unknown", SourceTreeSHA256: pkg.SourceBinding.SourceTreeSHA256,
	}, nil
}

func checkContextScope(request *contextpackagecontract.BuildRequest, capture projectsnapshot.Snapshot, changeID string) error {
	task := request.TaskBinding
	if task.ProjectID != capture.ProjectID || task.RunID != capture.RunID || task.ChangeID != changeID {
		return fmt.Errorf("context request does not bind the selected project, run and change")
	}
	if request.SourceBinding.SourceRevision != capture.SourceManifest.SourceRevision {
		return fmt.Errorf("context request and source capture have different declared revision labels")
	}
	return nil
}

// contextByteCounter is the ADR-0071 fixed UTF-8-byte reference counter. It
// counts exact canonical projection bytes, not any provider's model tokens.
type contextByteCounter struct{}

func (contextByteCounter) Identity() contextpackagecontract.TokenizerIdentity {
	return contextpackagecontract.TokenizerIdentity{
		TokenizerID:     "forgeos.token-counter.utf8-bytes/v1",
		TokenizerSHA256: "44799f99769528ecb46bcad483faf2d8ff4ab086bf32b2fe692a18f0eebea3cf",
	}
}

func (contextByteCounter) Count(projection []byte) (uint64, error) {
	return uint64(len(projection)), nil
}
