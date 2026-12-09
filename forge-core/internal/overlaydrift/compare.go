package overlaydrift

import (
	"cmp"
	"slices"

	"forgeos/forge-core/internal/sourceevidence"
)

const (
	workflowWitnessProfile = "forgeos-closed-deploy-planning-workflow-v1"
	asyncWitnessProfile    = "asyncapi-3.0-declarations-v1"
	registryWitnessProfile = "explicit-event-topology-registry-v1"
)

func compareWitnesses(witnesses []overlayWitness, comparison *sourceevidence.Capture) []comparisonRow {
	rows := make([]comparisonRow, len(witnesses))
	for i, witness := range witnesses {
		entry, visible := comparison.Witness(witness.Source.Path)
		rows[i] = compareOne(witness, entry, visible)
	}
	slices.SortFunc(rows, func(a, b comparisonRow) int {
		return cmp.Or(cmp.Compare(a.AttachmentProfile, b.AttachmentProfile),
			cmp.Compare(a.Baseline.Path, b.Baseline.Path), cmp.Compare(a.Baseline.Profile, b.Baseline.Profile))
	})
	return rows
}

func compareOne(baseline overlayWitness, entry sourceevidence.RegularWitness, visible bool) comparisonRow {
	row := comparisonRow{
		AttachmentProfile: baseline.AttachmentProfile, Baseline: baseline.Source,
		EntryMetadataStatus: "not_evaluated",
	}
	if !visible {
		row.Status, row.Reason = "not_visible", "exact_regular_path_not_observed"
		row.RequiresInvestigation, row.RetirePreviousEvidence = true, true
		return row
	}
	row.Comparison = &sourceWitness{
		Bytes: entry.Bytes, ContentSHA256: entry.ContentSHA256, EntrySHA256: entry.EntrySHA256,
		Path: entry.Path, PathSHA256: entry.PathSHA256, Profile: baseline.Source.Profile,
	}
	if baseline.Source.Bytes != entry.Bytes || baseline.Source.ContentSHA256 != entry.ContentSHA256 {
		row.Status, row.Reason = "bytes_changed", "declared_regular_bytes_differ"
		row.RequiresInvestigation, row.RetirePreviousEvidence = true, true
		return row
	}
	row.Status = "bytes_match"
	if baseline.Source.EntrySHA256 != entry.EntrySHA256 {
		row.Reason, row.EntryMetadataStatus = "declared_bytes_match_entry_metadata_changed", "changed"
		row.RequiresInvestigation = true
		return row
	}
	row.Reason, row.EntryMetadataStatus = "declared_regular_bytes_match", "matched"
	return row
}

func missingProfiles(witnesses []overlayWitness) []string {
	seen := make(map[string]bool, 3)
	for _, witness := range witnesses {
		seen[witness.Source.Profile] = true
	}
	missing := make([]string, 0, 3)
	for _, profile := range []string{asyncWitnessProfile, registryWitnessProfile, workflowWitnessProfile} {
		if !seen[profile] {
			missing = append(missing, profile)
		}
	}
	return missing
}
