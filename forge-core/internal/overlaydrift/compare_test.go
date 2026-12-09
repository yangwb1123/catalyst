package overlaydrift

import (
	"testing"

	"forgeos/forge-core/internal/sourceevidence"
)

func TestComparisonSeparatesMatchingBytesFromEntryMetadata(t *testing.T) {
	const path = ".github/workflows/deploy.yml"
	const digest = "raw-bytes-digest"
	baseline := overlayWitness{AttachmentProfile: workflowWitnessProfile, Source: sourceWitness{
		Path: path, Bytes: 1, ContentSHA256: digest, EntrySHA256: "old-entry", Profile: workflowWitnessProfile,
	}}
	entry := sourceevidence.RegularWitness{Path: path, Bytes: 1, ContentSHA256: digest, EntrySHA256: "new-entry"}
	row := compareOne(baseline, entry, true)
	if row.Status != "bytes_match" || row.EntryMetadataStatus != "changed" ||
		row.Reason != "declared_bytes_match_entry_metadata_changed" || !row.RequiresInvestigation || row.RetirePreviousEvidence ||
		row.Comparison == nil || row.Comparison.EntrySHA256 != "new-entry" || row.Baseline.EntrySHA256 != "old-entry" {
		t.Fatalf("metadata change collapsed into a byte verdict: %+v", row)
	}
}
