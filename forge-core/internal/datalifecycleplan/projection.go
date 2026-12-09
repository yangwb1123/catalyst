// Package datalifecycleplan binds authored asset classifications to selected
// SQLite declarations and compares proposed deletion strategies. It neither
// inspects a live database nor chooses, authorizes, or executes a strategy.
package datalifecycleplan

import (
	"bytes"
	"fmt"

	"forgeos/forge-core/internal/sourceevidence"
)

// DocumentInput selects a capture path and its exact canonical declaration.
type DocumentInput struct {
	Path   string
	Source []byte
}

// MigrationInput selects an exact captured Rust preimage and one named SQL
// constant. This is not an applied migration or a database query.
type MigrationInput struct {
	Path     string
	Constant string
	Source   []byte
}

// Request provides one exact capture and optional witness selections. A nil
// selection means evidence was not selected, not evidence of no impact.
// Callers must not mutate the inputs during Build or Replay.
type Request struct {
	ProjectProduction []byte
	Asset             *DocumentInput
	Migration         *MigrationInput
}

// Build independently rebuilds and binds any selected lexical evidence,
// then emits unchosen alternatives and advisory investigation requests.
func Build(request Request) ([]byte, error) {
	capture, err := sourceevidence.Decode(request.ProjectProduction)
	if err != nil {
		return nil, fmt.Errorf("data lifecycle source capture: %w", err)
	}
	declaration, asset, err := bindAsset(capture, request.Asset)
	if err != nil {
		return nil, err
	}
	migration, err := projectMigration(request, capture, declaration)
	if err != nil {
		return nil, err
	}
	return sealReport(report{
		Alternatives: deletionAlternatives(), APIVersion: reportAPI, Asset: asset, Authorization: "none",
		Canonicalization: "forgeos.canonical-json/v1", Capture: capture.Anchor(),
		FreshnessStatus: "unknown", ImpactStatus: "unknown", Migration: migration,
		MigrationExecutionStatus: "not_observed", PIIStatus: "not_verified", RequiresInvestigation: true,
		ReviewRequests: evidenceReviewRequests(), SystemKnowledgeStatus: "unknown", UnobservedSurfaces: unobservedSurfaces(),
	})
}

// Replay compares only exact reconstructed bytes. Expected bytes cannot
// claim facts, choose a strategy, or satisfy an evidence request.
func Replay(expected []byte, request Request) error {
	if len(expected) == 0 || len(expected) > maxWireBytes {
		return fmt.Errorf("expected data lifecycle preview is outside byte bounds")
	}
	actual, err := Build(request)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual) {
		return fmt.Errorf("data lifecycle preview does not match exact input reconstruction")
	}
	return nil
}
