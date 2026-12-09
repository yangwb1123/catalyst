package eventtopology

import (
	"fmt"

	"forgeos/forge-core/internal/apicontractlexical"
)

type attachedDocument struct {
	artifactSHA256 string
	observation    apicontractlexical.AsyncObservation
}

type documentEvidence struct {
	ApplicationID       string `json:"application_id"`
	ArtifactSHA256      string `json:"artifact_sha256"`
	Path                string `json:"path"`
	SourceContentSHA256 string `json:"source_content_sha256"`
}

func selectedDocumentProofs(files []DocumentSource, documents map[string]attachedDocument) []documentEvidence {
	result := make([]documentEvidence, 0, len(files))
	for _, file := range files {
		view := documents[file.Path]
		result = append(result, documentEvidence{
			ApplicationID:  view.observation.Contract.ApplicationID,
			ArtifactSHA256: view.artifactSHA256,
			Path:           file.Path, SourceContentSHA256: view.observation.SourceContentSHA256,
		})
	}
	return result
}

type endpointEvidence struct {
	ArtifactSHA256      string                            `json:"artifact_sha256"`
	Endpoint            Endpoint                          `json:"endpoint"`
	NodeID              string                            `json:"node_id"`
	Operation           apicontractlexical.AsyncOperation `json:"operation"`
	SourceContentSHA256 string                            `json:"source_content_sha256"`
}

func bindAsyncDocuments(files []DocumentSource, production []byte, envelopeSHA string) (map[string]attachedDocument, error) {
	documents := make(map[string]attachedDocument, len(files))
	applications := make(map[string]bool, len(files))
	for _, file := range files {
		projection, err := apicontractlexical.ProjectAsync(production, file.Source, file.Path)
		if err != nil {
			return nil, fmt.Errorf("bound AsyncAPI declaration: %w", err)
		}
		view := projection.Observation()
		if view.SourceEnvelopeSHA256 != envelopeSHA || view.SourcePath != file.Path ||
			applications[view.Contract.ApplicationID] {
			return nil, fmt.Errorf("ambiguous application or mismatched source envelope")
		}
		documents[file.Path] = attachedDocument{rawDigest(projection.JSON()), view}
		applications[view.Contract.ApplicationID] = true
	}
	return documents, nil
}

func findEndpoint(documents map[string]attachedDocument, selected Endpoint, projectID string) (*endpointEvidence, error) {
	document, found := documents[selected.Path]
	if !found || document.observation.Contract.ApplicationID != selected.ApplicationID {
		return nil, nil
	}
	for _, operation := range document.observation.Contract.Operations {
		if operation.OperationID == selected.OperationID {
			key, err := encodeCanonical(struct {
				Endpoint  Endpoint `json:"endpoint"`
				ProjectID string   `json:"project_id"`
			}{selected, projectID})
			if err != nil {
				return nil, err
			}
			return &endpointEvidence{
				ArtifactSHA256: document.artifactSHA256, Endpoint: selected,
				NodeID:    "event-declaration-" + domainDigest(endpointDomain, key),
				Operation: operation, SourceContentSHA256: document.observation.SourceContentSHA256,
			}, nil
		}
	}
	return nil, nil
}
