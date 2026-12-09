package adrreferenceindex

import (
	"cmp"
	"fmt"
	"slices"

	"forgeos/forge-core/internal/sourcealignedindex"
	"forgeos/forge-core/internal/sourceevidence"
)

// PreimageDrift is the base index's typed comparison row, used here only
// for previously bound ADR document paths.
type PreimageDrift = sourcealignedindex.PreimageDrift

// ADRReferenceDrift compares the formerly selected ADR inputs with a new
// caller-supplied capture. It does not restate old references as current,
// classify deletion, or infer impact. It is not part of the sealed index wire.
type ADRReferenceDrift struct {
	BaselineRunID                  string          `json:"baseline_run_id"`
	BaselineSourceEnvelopeSHA256   string          `json:"baseline_source_envelope_sha256"`
	ComparisonRunID                string          `json:"comparison_run_id"`
	ComparisonSourceEnvelopeSHA256 string          `json:"comparison_source_envelope_sha256"`
	FreshnessStatus                string          `json:"freshness_status"`
	ImpactStatus                   string          `json:"impact_status"`
	ProjectID                      string          `json:"project_id"`
	Rows                           []PreimageDrift `json:"rows"`
}

// CompareADRReferencePreimages reports matching, changed or not-visible bytes
// for exact earlier paths. It observes only the two supplied capture identities
// and does not establish age, ordering, currentness, or reference resolution.
func CompareADRReferencePreimages(previous *ADRReferenceIndex, projectProduction []byte) (ADRReferenceDrift, error) {
	if previous == nil || previous.base == nil || len(previous.wire) == 0 {
		return ADRReferenceDrift{}, fmt.Errorf("ADR reference drift requires an opaque built baseline")
	}
	comparison, err := sourceevidence.Decode(projectProduction)
	if err != nil {
		return ADRReferenceDrift{}, fmt.Errorf("ADR reference drift comparison capture: %w", err)
	}
	next := comparison.Anchor()
	if next.ProjectID != previous.view.ProjectID {
		return ADRReferenceDrift{}, fmt.Errorf("ADR reference drift captures do not declare the same project")
	}
	return ADRReferenceDrift{
		BaselineRunID: previous.view.RunID, BaselineSourceEnvelopeSHA256: previous.view.SourceEnvelopeSHA256,
		ComparisonRunID: next.RunID, ComparisonSourceEnvelopeSHA256: next.EnvelopeSHA256,
		FreshnessStatus: "unknown", ImpactStatus: "unknown", ProjectID: next.ProjectID,
		Rows: compareADRReferenceDocuments(previous.view.Documents, comparison),
	}, nil
}

func compareADRReferenceDocuments(documents []ADRReferenceDeclaration, capture *sourceevidence.Capture) []PreimageDrift {
	rows := make([]PreimageDrift, 0, len(documents))
	for _, doc := range documents {
		witness, visible := capture.Witness(doc.Path)
		rows = append(rows, compareADRReferenceDocument(doc, witness, visible))
	}
	slices.SortFunc(rows, func(a, b PreimageDrift) int { return cmp.Compare(a.Path, b.Path) })
	return rows
}

func compareADRReferenceDocument(baseline ADRReferenceDeclaration, comparison sourceevidence.RegularWitness, visible bool) PreimageDrift {
	row := PreimageDrift{
		BaselineBytes: baseline.Bytes, BaselineContentSHA256: baseline.ContentSHA256,
		BaselineEntrySHA256: baseline.EntrySHA256, Path: baseline.Path, Profile: adrReferenceNativeAPI,
		EntryMetadataStatus: "not_evaluated",
	}
	if !visible {
		row.Status, row.Reason = "not_visible", "exact_regular_path_not_observed"
		row.RetirePreviousEvidence, row.RequiresInvestigation = true, true
		return row
	}
	row.ComparisonBytes = &comparison.Bytes
	row.ComparisonContentSHA256 = comparison.ContentSHA256
	row.ComparisonEntrySHA256 = comparison.EntrySHA256
	if baseline.Bytes != comparison.Bytes || baseline.ContentSHA256 != comparison.ContentSHA256 {
		row.Status, row.Reason = "bytes_changed", "declared_regular_bytes_differ"
		row.RetirePreviousEvidence, row.RequiresInvestigation = true, true
		return row
	}
	if baseline.EntrySHA256 != comparison.EntrySHA256 {
		row.Status, row.Reason = "bytes_match", "declared_bytes_match_entry_metadata_changed"
		row.EntryMetadataStatus, row.RequiresInvestigation = "changed", true
		return row
	}
	row.Status, row.Reason = "bytes_match", "declared_regular_bytes_match"
	row.EntryMetadataStatus = "matched"
	return row
}
