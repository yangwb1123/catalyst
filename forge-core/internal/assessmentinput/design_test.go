package assessmentinput

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"forgeos/forge-core/internal/outputbinding"
	"forgeos/forge-core/internal/projectsnapshot"
)

func TestDesignEvidenceBindsOrderedPartitionAndDistinctDomain(t *testing.T) {
	wire, choices, sources, spine := designUnitFixture(t)
	result, err := projectDesign(wire, choices, sources, spine)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := outputbinding.DecodeCanonicalManifest(wire)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "source_bound_declarations" || result.ManifestSHA256 != manifest.ManifestSHA256 ||
		result.ManifestRawSHA256 != rawDigest(wire) || result.DesignSHA256 == result.ManifestSHA256 ||
		result.SourceEnvelopeSHA256 != spine.EnvelopeSHA256 || result.SourceManifestSHA256 != spine.Snapshot.SourceManifestSHA256 ||
		len(result.Nodes) != 6 || result.Nodes[1].Status != "declared_not_applicable" ||
		result.Nodes[1].Reason != "ux_exemption_claimed" || len(result.Nodes[1].Witnesses) != 1 ||
		result.Nodes[2].Status != "unknown" || result.Nodes[2].Witnesses == nil || len(result.Nodes[2].Witnesses) != 0 {
		t.Fatalf("selected evidence lost its native/source identities or uncertainty: %+v", result)
	}
	witness := result.Nodes[1].Witnesses[0]
	entry := spine.Snapshot.SourceManifest.Entries[0]
	if witness.Path != entry.Path || witness.Bytes != entry.Bytes || witness.ContentSHA256 != *entry.ContentSHA256 ||
		witness.EntrySHA256 != entry.EntrySHA256 || witness.PathSHA256 != entry.PathSHA256 {
		t.Fatalf("design witness does not preserve exact capture entry: %+v", witness)
	}
	requireDesignUnitSeal(t, result)
	choices[2].Reason = "domain_reassessment_needed"
	changed, err := projectDesign(wire, choices, sources, spine)
	if err != nil || changed.DesignSHA256 == result.DesignSHA256 || changed.ManifestSHA256 != result.ManifestSHA256 {
		t.Fatal("slot-only drift did not change the design binding independently of the manifest")
	}
	spine.EnvelopeSHA256 = rawDigest([]byte("other unit envelope with unchanged selected files"))
	recaptured, err := projectDesign(wire, choices, sources, spine)
	if err != nil || recaptured.DesignSHA256 == changed.DesignSHA256 || recaptured.ManifestSHA256 != changed.ManifestSHA256 {
		t.Fatal("design binding survived a different capture identity")
	}
}

func TestDesignEvidenceRejectsManifestAndCaptureDrift(t *testing.T) {
	for _, variant := range []string{"noncanonical", "reordered", "omit", "changed_bytes", "resealed_on_old_capture", "absent", "nonregular", "copied_entry"} {
		t.Run(variant, func(t *testing.T) {
			wire, choices, sources, spine := designUnitFixture(t)
			entries := spine.Snapshot.SourceManifest.Entries
			switch variant {
			case "noncanonical":
				wire = append(bytes.Clone(wire), '\n')
			case "reordered":
				sources[0], sources[1] = sources[1], sources[0]
			case "omit":
				sources = sources[:2]
			case "changed_bytes", "resealed_on_old_capture":
				sources[1].Content = bytes.Clone(sources[1].Content)
				sources[1].Content[0] ^= 1
				if variant == "resealed_on_old_capture" {
					wire = sealDesignUnitManifest(t, sources)
				}
			case "absent":
				spine.Snapshot.SourceManifest.Entries = entries[1:]
			case "nonregular":
				entries[0].Kind = "tracked_absent"
			case "copied_entry":
				spine.Snapshot.SourceManifest.Entries = append(entries, entries[0])
			}
			assertDesignUnitRejected(t, wire, choices, sources, spine)
		})
	}
}

func TestDesignEvidenceRefusesIncompleteOrInventedApplicability(t *testing.T) {
	for name, mutate := range map[string]func([]DesignNodeInput) []DesignNodeInput{
		"missing_07":       func(v []DesignNodeInput) []DesignNodeInput { return v[:5] },
		"out_of_order":     func(v []DesignNodeInput) []DesignNodeInput { v[0], v[1] = v[1], v[0]; return v },
		"present_empty":    func(v []DesignNodeInput) []DesignNodeInput { v[0].Paths = nil; return v },
		"present_reason":   func(v []DesignNodeInput) []DesignNodeInput { v[0].Reason = "fake-proof"; return v },
		"na_empty":         func(v []DesignNodeInput) []DesignNodeInput { v[1].Paths = nil; return v },
		"na_unsafe_reason": func(v []DesignNodeInput) []DesignNodeInput { v[1].Reason = "new\nline"; return v },
		"na_promoted":      func(v []DesignNodeInput) []DesignNodeInput { v[1].Status = "not_applicable"; return v },
		"unknown_paths":    func(v []DesignNodeInput) []DesignNodeInput { v[2].Paths = v[0].Paths; return v },
		"unknown_empty":    func(v []DesignNodeInput) []DesignNodeInput { v[2].Reason = ""; return v },
		"orphaned_row": func(v []DesignNodeInput) []DesignNodeInput {
			v[0].Status, v[0].Reason, v[0].Paths = "unknown", "not_observed", nil
			return v
		},
		"borrowed_path": func(v []DesignNodeInput) []DesignNodeInput { v[3].Paths = v[0].Paths; return v },
		"outsized_path": func(v []DesignNodeInput) []DesignNodeInput {
			v[0].Paths = []string{strings.Repeat("x", maxDesignArtifactPathBytes+1)}
			return v
		},
		"unsorted_paths": func(v []DesignNodeInput) []DesignNodeInput {
			v[0].Paths = append(slices.Clone(v[0].Paths), v[3].Paths...)
			return v
		},
	} {
		t.Run(name, func(t *testing.T) {
			wire, choices, sources, spine := designUnitFixture(t)
			assertDesignUnitRejected(t, wire, mutate(choices), sources, spine)
		})
	}
}

func TestDesignEvidenceAllowsExplicitUnknownWithoutFileClaims(t *testing.T) {
	_, choices, _, spine := designUnitFixture(t)
	wire := sealDesignUnitManifest(t, nil)
	for i := range choices {
		choices[i].Status, choices[i].Reason, choices[i].Paths = "unknown", "not_observed", nil
	}
	result, err := projectDesign(wire, choices, nil, spine)
	if err != nil || len(result.Nodes) != 6 {
		t.Fatalf("exact empty manifest with six unknown slots could not be replayed: %v", err)
	}
	for _, node := range result.Nodes {
		if node.Status != "unknown" || node.Witnesses == nil || len(node.Witnesses) != 0 {
			t.Fatal("empty manifest was promoted or omitted the explicit unknown evidence object")
		}
	}
}

func TestDesignEvidenceBoundsBeforeHashingExcessiveInputs(t *testing.T) {
	_, choices, _, spine := designUnitFixture(t)
	assertDesignUnitRejected(t, make([]byte, maxDesignManifestBytes+1), choices, nil, spine)
	assertDesignUnitRejected(t, sealDesignUnitManifest(t, nil), choices, make([]DesignSource, maxDesignFiles+1), spine)
	content := make([]byte, 1+maxDesignFileBytes)
	for _, variant := range []struct{ count, size int }{{1, len(content)}, {9, maxDesignFileBytes}} {
		sources := make([]DesignSource, 0, variant.count)
		for i := 0; i < variant.count; i++ {
			sources = append(sources, DesignSource{fmt.Sprintf("design/%02d.md", i), content[:variant.size]})
		}
		assertDesignUnitRejected(t, sealDesignUnitManifest(t, sources), choices, sources, spine)
	}
}

func requireDesignUnitSeal(t *testing.T, result designEvidence) {
	t.Helper()
	want := result.DesignSHA256
	result.DesignSHA256 = ""
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	decoded, err := json.Marshal(fields)
	if err != nil || !bytes.Equal(raw, decoded) {
		t.Fatal("design evidence keys are not recursively canonical")
	}
	digest := sha256.Sum256(append([]byte("forgeos.governance.assessment-input-design-bindings.v1\x00"), decoded...))
	if hex.EncodeToString(digest[:]) != want {
		t.Fatal("design digest does not independently verify in its dedicated domain")
	}
}

func assertDesignUnitRejected(t *testing.T, wire []byte, choices []DesignNodeInput, sources []DesignSource, spine projectsnapshot.Envelope) {
	t.Helper()
	result, err := projectDesign(wire, choices, sources, spine)
	if err == nil || result.DesignSHA256 != "" || result.Nodes != nil {
		t.Fatalf("invalid design input produced a result or lost its error: %+v, %v", result, err)
	}
}

// This unit fixture supplies capture entries directly to isolate design binding.
// The composed integration tests exercise Build's independent capture validation.
func designUnitFixture(t *testing.T) ([]byte, []DesignNodeInput, []DesignSource, projectsnapshot.Envelope) {
	t.Helper()
	sources := []DesignSource{
		{"design/architecture.md", []byte("Bounded synthetic architecture specification")},
		{"design/product.md", []byte("Bounded synthetic product specification")},
		{"design/ux-claim.md", []byte("Caller declares that no interaction design is applicable")},
	}
	choices := []DesignNodeInput{
		{NodeID: "02", Status: "present", Paths: []string{sources[1].Path}},
		{NodeID: "03", Status: "declared_not_applicable", Reason: "ux_exemption_claimed", Paths: []string{sources[2].Path}},
		{NodeID: "04", Status: "unknown", Reason: "domain_unresolved"},
		{NodeID: "05", Status: "present", Paths: []string{sources[0].Path}},
		{NodeID: "06", Status: "unknown", Reason: "data_unresolved"},
		{NodeID: "07", Status: "unknown", Reason: "api_unresolved"},
	}
	spine := projectsnapshot.Envelope{EnvelopeSHA256: rawDigest([]byte("unit envelope"))}
	spine.Snapshot.SourceManifestSHA256 = rawDigest([]byte("unit manifest"))
	for _, source := range slices.Backward(sources) {
		content := rawDigest(source.Content)
		entry := projectsnapshot.Entry{
			Bytes: int64(len(source.Content)), ContentSHA256: &content, Kind: "regular", Path: source.Path,
			EntrySHA256: rawDigest([]byte("unit entry " + source.Path)), PathSHA256: rawDigest([]byte("unit path " + source.Path)),
		}
		spine.Snapshot.SourceManifest.Entries = append(spine.Snapshot.SourceManifest.Entries, entry)
	}
	return sealDesignUnitManifest(t, sources), choices, sources, spine
}

func sealDesignUnitManifest(t *testing.T, sources []DesignSource) []byte {
	t.Helper()
	items := make([]outputbinding.ManifestItem, 0, len(sources))
	for _, source := range sources {
		items = append(items, outputbinding.ManifestItem{Bytes: int64(len(source.Content)), Path: source.Path, SHA256: rawDigest(source.Content)})
	}
	manifest, err := outputbinding.SealManifest(items)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := outputbinding.CanonicalManifestJSON(manifest)
	if err != nil {
		t.Fatal(err)
	}
	return wire
}
