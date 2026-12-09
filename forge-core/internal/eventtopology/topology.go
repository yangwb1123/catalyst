// Package eventtopology rebuilds explicit sender/receiver declarations from
// independently selected captured sources. It does not operate a broker or
// attest delivery, consumers, runtime effects, or whole-system impact.
package eventtopology

import (
	"bytes"
	"fmt"

	"forgeos/forge-core/internal/projectsnapshot"
)

const (
	maxDocuments          = 32
	maxDocumentInputBytes = 4 << 20
	maxExpectedRoles      = 64
)

// DocumentSource is one explicitly selected whole AsyncAPI document.
type DocumentSource struct {
	Path   string
	Source []byte
}

// Request supplies exact complete source capture, ordered selected documents,
// and optional explicit registry. Expected roles are a caller-declared query,
// not a claim that undiscovered receivers do not exist.
type Request struct {
	ProjectProduction     []byte
	Documents             []DocumentSource
	RegistryPath          string
	RegistrySource        []byte
	Sender                Endpoint
	ExpectedConsumerRoles []string
}

// Build derives a canonical report without fetching or executing anything.
// Input slices must not be modified during build or replay.
func Build(request Request) ([]byte, error) {
	if err := validateQuery(request); err != nil {
		return nil, err
	}
	capture, err := projectsnapshot.Decode(request.ProjectProduction)
	if err != nil {
		return nil, fmt.Errorf("event topology capture: %w", err)
	}
	envelope := capture.Envelope()
	registry, proof, err := bindRegistry(envelope, request.RegistryPath, request.RegistrySource)
	if err != nil {
		return nil, err
	}
	documents, err := bindAsyncDocuments(request.Documents, request.ProjectProduction, envelope.EnvelopeSHA256)
	if err != nil {
		return nil, err
	}
	report := newEventReport(envelope, request.Sender, proof)
	report.SelectedRegistryPath = request.RegistryPath
	report.SelectedDocuments = selectedDocumentProofs(request.Documents, documents)
	if err := report.connect(documents, request.ExpectedConsumerRoles, request.Sender, registry); err != nil {
		return nil, err
	}
	return sealReport(report)
}

// Replay compares complete bytes after independently reconstructing the report.
// Expected bytes cannot supply a transport, role, path, or readiness fact.
func Replay(expected []byte, request Request) error {
	if len(expected) == 0 || len(expected) > maxWireBytes {
		return fmt.Errorf("expected event topology is outside wire bounds")
	}
	actual, err := Build(request)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual) {
		return fmt.Errorf("event topology does not match exact declared-evidence replay")
	}
	return nil
}

func validateQuery(request Request) error {
	if !validEndpoint(request.Sender) || len(request.ExpectedConsumerRoles) == 0 ||
		len(request.ExpectedConsumerRoles) > maxExpectedRoles || len(request.Documents) > maxDocuments {
		return fmt.Errorf("event topology query exceeds selected profile bounds")
	}
	for i, role := range request.ExpectedConsumerRoles {
		if !validRole(role) || i > 0 && request.ExpectedConsumerRoles[i-1] >= role {
			return fmt.Errorf("expected consumer roles are not unique, bounded and sorted")
		}
	}
	total := 0
	for i, document := range request.Documents {
		if len(document.Source) == 0 || len(document.Source) > maxDocumentInputBytes-total ||
			i > 0 && request.Documents[i-1].Path >= document.Path {
			return fmt.Errorf("selected AsyncAPI documents are not unique, bounded and sorted")
		}
		total += len(document.Source)
	}
	return nil
}
