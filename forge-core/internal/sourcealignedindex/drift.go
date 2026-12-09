package sourcealignedindex

import (
	"cmp"
	"fmt"
	"slices"

	"forgeos/forge-core/internal/projectsnapshot"
)

// DriftReport compares earlier consumed inputs with one supplied ADR-0070
// capture. It is a scoped investigation aid, not an attestation of when
// either capture occurred, when changes happened, or what they affect.
type DriftReport struct {
	BaselineRunID                    string          `json:"baseline_run_id"`
	BaselineSourceEnvelopeSHA256     string          `json:"baseline_source_envelope_sha256"`
	ComparisonRunID                  string          `json:"comparison_run_id"`
	ComparisonSourceEnvelopeSHA256   string          `json:"comparison_source_envelope_sha256"`
	CrossSurfaceDependencies         string          `json:"cross_surface_dependencies"`
	FreshnessStatus                  string          `json:"freshness_status"`
	GoSelectionRequiresInvestigation bool            `json:"go_selection_requires_investigation"`
	GoSelectionStatus                string          `json:"go_selection_status"`
	ImpactStatus                     string          `json:"impact_status"`
	InventoryParity                  string          `json:"inventory_parity"`
	ProjectID                        string          `json:"project_id"`
	Rows                             []PreimageDrift `json:"rows"`
}

// PreimageDrift refers to exactly one formerly consumed path. A matching
// digest only compares declared bytes; it cannot establish currentness or
// make the old evidence point to the new capture. Retired evidence may still
// be used as historical evidence of its original capture.
type PreimageDrift struct {
	BaselineBytes           int64  `json:"baseline_bytes"`
	BaselineContentSHA256   string `json:"baseline_content_sha256"`
	BaselineEntrySHA256     string `json:"baseline_entry_sha256"`
	ComparisonBytes         *int64 `json:"comparison_bytes,omitempty"`
	ComparisonContentSHA256 string `json:"comparison_content_sha256,omitempty"`
	ComparisonEntrySHA256   string `json:"comparison_entry_sha256,omitempty"`
	EntryMetadataStatus     string `json:"entry_metadata_status"`
	Path                    string `json:"path"`
	Profile                 string `json:"profile"`
	Reason                  string `json:"reason"`
	RequiresInvestigation   bool   `json:"requires_investigation"`
	RetirePreviousEvidence  bool   `json:"retire_previous_evidence"`
	Status                  string `json:"status"`
}

// ComparePreimages only accepts an opaque built projection and one strictly
// validated ADR-0070 capture from the same declared project. Different run
// declarations are allowed and do not establish chronological ordering.
// It neither reads paths nor discovers that a missing path was deleted.
func ComparePreimages(previous *ExtendedProjection, projectProduction []byte) (DriftReport, error) {
	if previous == nil || len(previous.wire) == 0 ||
		previous.view.APIVersion != extendedAPI || previous.view.IndexSHA256 == "" ||
		previous.view.ProjectID == "" || previous.view.RunID == "" ||
		previous.view.SourceEnvelopeSHA256 == "" || len(previous.view.MatchedPreimages) == 0 {
		return DriftReport{}, fmt.Errorf("source drift requires an opaque built baseline")
	}
	comparison, err := projectsnapshot.Decode(projectProduction)
	if err != nil {
		return DriftReport{}, fmt.Errorf("source drift comparison capture: %w", err)
	}
	next := comparison.Envelope()
	if next.Snapshot.ProjectID != previous.view.ProjectID {
		return DriftReport{}, fmt.Errorf("source drift captures do not declare the same project")
	}
	entries := next.Snapshot.SourceManifest.Entries
	selectionStatus := "visible_selection_matches"
	selectionUnproved := validateVisibleGoSelection(entries, previous.goScope, previous.goSources) != nil
	if selectionUnproved {
		selectionStatus = "visible_selection_changed_or_unresolved"
	}
	return DriftReport{
		BaselineRunID: previous.view.RunID, BaselineSourceEnvelopeSHA256: previous.view.SourceEnvelopeSHA256,
		ComparisonRunID: next.Snapshot.RunID, ComparisonSourceEnvelopeSHA256: next.EnvelopeSHA256,
		CrossSurfaceDependencies: "unknown", FreshnessStatus: "unknown", ImpactStatus: "unknown",
		GoSelectionRequiresInvestigation: selectionUnproved, GoSelectionStatus: selectionStatus,
		InventoryParity: "not_evaluated", ProjectID: next.Snapshot.ProjectID,
		Rows: compareSources(previous.view.MatchedPreimages, entries),
	}, nil
}

func compareSources(baseline []preimage, entries []projectsnapshot.Entry) []PreimageDrift {
	visible := make(map[string]projectsnapshot.Entry, len(entries))
	for _, entry := range entries {
		if entry.Kind == "regular" && entry.ContentSHA256 != nil {
			visible[entry.Path] = entry
		}
	}
	rows := make([]PreimageDrift, 0, len(baseline))
	for _, source := range baseline {
		rows = append(rows, compareSource(source, visible[source.Path]))
	}
	slices.SortFunc(rows, func(left, right PreimageDrift) int {
		return cmp.Compare(left.Path, right.Path)
	})
	return rows
}

func compareSource(baseline preimage, comparison projectsnapshot.Entry) PreimageDrift {
	row := PreimageDrift{
		BaselineBytes: baseline.Bytes, BaselineContentSHA256: baseline.ContentSHA256,
		BaselineEntrySHA256: baseline.EntrySHA256, Path: baseline.Path, Profile: baseline.Profile,
		EntryMetadataStatus: "not_evaluated",
	}
	if comparison.ContentSHA256 == nil {
		row.Status, row.Reason = "not_visible", "exact_regular_path_not_observed"
		row.RetirePreviousEvidence, row.RequiresInvestigation = true, true
		return row
	}
	row.ComparisonBytes = &comparison.Bytes
	row.ComparisonContentSHA256 = *comparison.ContentSHA256
	row.ComparisonEntrySHA256 = comparison.EntrySHA256
	if baseline.Bytes != comparison.Bytes || baseline.ContentSHA256 != *comparison.ContentSHA256 {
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
