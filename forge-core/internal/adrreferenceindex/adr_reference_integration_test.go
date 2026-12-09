//go:build unix

package adrreferenceindex

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"forgeos/forge-core/internal/adrdeclarationlexical"
	"forgeos/forge-core/internal/adrv2"
	"forgeos/forge-core/internal/projectsnapshot"
	"forgeos/forge-core/internal/sourcealignedindex"
)

const (
	adrIndexBoundaryPath  = "docs/contracts/fixtures/ADR-9001-proposed-boundary.md"
	adrIndexSnapshotPath  = "docs/adr/ADR-0070-local-project-source-snapshot-v1.md"
	adrIndexFixtureDomain = "forgeos.governance.source-aligned-adr-reference-index.v1\x00"
)

func TestADRReferenceIndexBindsExtendedCaptureAndNativeReceipts(t *testing.T) {
	_, request := adrIndexCorpus(t)
	index := mustBuildADRIndex(t, request)
	before := index.JSON()
	checkADRIndexWire(t, request, before)
	assertADRReceipt(t, request.Base.ProjectProduction, request.ADRs[0],
		lookupIndexADR(t, index, "owner_refs", "role:architect", adrIndexBoundaryPath).Declarations[0])
	assertADRReceipt(t, request.Base.ProjectProduction, request.ADRs[1],
		lookupIndexADR(t, index, "owner_refs", "architecture", adrIndexSnapshotPath).Declarations[0])
	request.ADRs = []ContractSource{request.ADRs[1], request.ADRs[0]}
	if !bytes.Equal(before, mustBuildADRIndex(t, request).JSON()) || ReplayADRReferenceIndex(before, request) != nil {
		t.Fatal("selection order changed the cold wire or exact replay")
	}
	if request.ADRs[0].Path != adrIndexSnapshotPath {
		t.Fatal("derivation reordered the caller's selection")
	}
}

func TestADRReferenceIndexSeparatesLiteralFamiliesAndReturnsDetachedProofs(t *testing.T) {
	corpus, request := adrIndexCorpus(t)
	prior := mustBuildADRIndex(t, request)
	changed := adrIndexCollisionVariant(t, request.ADRs[0].Source)
	writeAlignedSource(t, corpus.root, adrIndexBoundaryPath, changed)
	request.Base.ProjectProduction = captureDriftSnapshot(t, corpus, alignedProject, alignedRun)
	if out, err := RefreshADRReferenceIndex(prior, request); out != nil || err == nil {
		t.Fatal("refresh reused the original ADR despite changed bytes in the newly supplied capture")
	}
	request.ADRs[0].Source = changed
	index := assertADRIndexColdParity(t, prior, request)
	owner := lookupIndexADR(t, index, "owner_refs", "architecture", adrIndexSnapshotPath, adrIndexBoundaryPath)
	lookupIndexADR(t, index, "approver_refs", "architecture", adrIndexBoundaryPath)
	lookupIndexADR(t, index, "scope_refs", "architecture")
	lookupIndexADR(t, index, "owner_refs", "Architecture")
	lookupIndexADR(t, index, "implementation_refs", adrIndexSnapshotPath, adrIndexSnapshotPath)
	owner.Declarations[0].Path = "caller-modified"
	raw := index.JSON()
	raw[0] ^= 1
	lookupIndexADR(t, index, "owner_refs", "architecture", adrIndexSnapshotPath, adrIndexBoundaryPath)
	if ReplayADRReferenceIndex(index.JSON(), request) != nil || ReplayADRReferenceIndex(raw, request) == nil {
		t.Fatal("caller mutation contaminated retained bytes or was accepted on replay")
	}
}

func TestADRReferenceIndexRefreshRebindsAndRetiresOldCaptureEvidence(t *testing.T) {
	corpus, request := adrIndexCorpus(t)
	first := mustBuildADRIndex(t, request)
	firstMatch := lookupIndexADR(t, first, "owner_refs", "architecture", adrIndexSnapshotPath)
	writeAlignedSource(t, corpus.root, "unselected-note.txt", []byte("not an ADR dependency\n"))
	request.Base.ProjectProduction = captureDriftSnapshot(t, corpus, alignedProject, alignedRun)
	second := assertADRIndexColdParity(t, first, request)
	secondMatch := lookupIndexADR(t, second, "owner_refs", "architecture", adrIndexSnapshotPath)
	oldReceipt, newReceipt := firstMatch.Declarations[0], secondMatch.Declarations[0]
	if firstMatch.SourceEnvelopeSHA256 == secondMatch.SourceEnvelopeSHA256 ||
		oldReceipt.ContentSHA256 != newReceipt.ContentSHA256 || oldReceipt.EntrySHA256 != newReceipt.EntrySHA256 ||
		oldReceipt.ArtifactSHA256 == newReceipt.ArtifactSHA256 || oldReceipt.DeclarationSHA256 == newReceipt.DeclarationSHA256 {
		t.Fatal("unchanged ADR bytes did not gain distinct receipts for the newly supplied capture")
	}
	missing := filepath.Join(corpus.root, filepath.FromSlash(adrIndexBoundaryPath))
	if err := os.Remove(missing); err != nil {
		t.Fatal(err)
	}
	request.Base.ProjectProduction = captureDriftSnapshot(t, corpus, alignedProject, alignedRun)
	entries := fixtureSpine(t, request.Base.ProjectProduction).Snapshot.SourceManifest.Entries
	if !slices.ContainsFunc(entries, func(entry projectsnapshot.Entry) bool {
		return entry.Path == adrIndexBoundaryPath && entry.Kind == "tracked_absent"
	}) {
		t.Fatal("test capture did not record the removed ADR as tracked absent")
	}
	if out, err := RefreshADRReferenceIndex(second, request); out != nil || err == nil {
		t.Fatal("refresh rescued an explicitly selected, now-absent source with its old receipt")
	}
	request.ADRs = request.ADRs[1:]
	third := assertADRIndexColdParity(t, second, request)
	lookupIndexADR(t, third, "owner_refs", "role:architect")
	lookupIndexADR(t, third, "owner_refs", "architecture", adrIndexSnapshotPath)
	lookupIndexADR(t, second, "owner_refs", "role:architect", adrIndexBoundaryPath)
	request.ADRs = []ContractSource{}
	last := assertADRIndexColdParity(t, third, request)
	if last.view.ADRCoverage != "not_observed" || last.view.Documents == nil || last.view.ReferenceRows == nil {
		t.Fatal("an empty explicit selection claimed ADR coverage or encoded null collections")
	}
	lookupIndexADR(t, last, "owner_refs", "architecture")
}

func TestADRReferenceIndexRejectsDuplicateAndUnboundInputs(t *testing.T) {
	corpus, request := adrIndexCorpus(t)
	first := mustBuildADRIndex(t, request)
	moved := request.ADRs[0]
	moved.Path = "alternate/" + filepath.Base(moved.Path)
	writeAlignedSource(t, corpus.root, moved.Path, moved.Source)
	request.Base.ProjectProduction = captureDriftSnapshot(t, corpus, alignedProject, alignedRun)
	drift := request.ADRs[0]
	drift.Source = bytes.Clone(drift.Source)
	drift.Source[len(drift.Source)-1] ^= 1
	for _, c := range []struct {
		name string
		adrs []ContractSource
	}{
		{"duplicate path", []ContractSource{request.ADRs[0], request.ADRs[0]}},
		{"duplicate ADR identity across distinct paths", []ContractSource{request.ADRs[0], moved}},
		{"same-size unbound ADR bytes", []ContractSource{drift}},
		{"logical path alias", []ContractSource{{Path: "./" + moved.Path, Source: moved.Source}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			invalid := ADRReferenceIndexRequest{Base: request.Base, ADRs: c.adrs}
			if out, err := BuildADRReferenceIndex(invalid); out != nil || err == nil {
				t.Fatal("invalid input produced a cold index")
			}
			if out, err := RefreshADRReferenceIndex(first, invalid); out != nil || err == nil {
				t.Fatal("reusing opaque state admitted invalid input")
			}
		})
	}
	other := request
	other.Base.ProjectProduction = captureDriftSnapshot(t, corpus, "different-declared-project", alignedRun)
	if out, err := RefreshADRReferenceIndex(first, other); out != nil || err == nil {
		t.Fatal("refresh crossed different declared projects")
	}
	other.Base.ProjectProduction = captureDriftSnapshot(t, corpus, alignedProject, "different-declared-run")
	if out, err := BuildADRReferenceIndex(other); out != nil || err == nil {
		t.Fatal("the Go production and new capture can only be joined within the same declared run")
	}
}

func TestADRReferenceIndexColdReplayRejectsForgedOrReframedWire(t *testing.T) {
	_, request := adrIndexCorpus(t)
	index := mustBuildADRIndex(t, request)
	wire := index.JSON()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(wire, &fields); err != nil {
		t.Fatal(err)
	}
	// Make a real but incomplete assertion under the correct wire digest; a
	// valid-looking seal alone is not sufficient for exact reconstruction.
	fields["reference_rows"] = json.RawMessage(`[]`)
	forged := independentlySealADRIndex(t, fields)
	for _, wrong := range [][]byte{nil, append(bytes.Clone(wire), '\n'), forged, index.base.JSON()} {
		if ReplayADRReferenceIndex(wrong, request) == nil {
			t.Fatal("replay accepted empty, reframed, self-resealed or another profile's bytes")
		}
	}
	if err := ReplayADRReferenceIndex(wire, request); err != nil {
		t.Fatal(err)
	}
}

func TestADRReferenceIndexRejectsExcessSelectionResources(t *testing.T) {
	// This helper checks bounds before parsing any source as a document.
	selected := make([]ContractSource, 16)
	preimage := []byte{'-'}
	for i := range selected {
		selected[i] = ContractSource{Path: fmt.Sprintf("fixture-%02d.md", i), Source: preimage}
	}
	if _, _, err := prepareADRReferenceSelections(selected); err != nil {
		t.Fatalf("exact selection count rejected before binding: %v", err)
	}
	if _, _, err := prepareADRReferenceSelections(append(selected, ContractSource{Path: "extra.md", Source: preimage})); err == nil {
		t.Fatal("17 document selections passed the 16 document bound")
	}
	preimage = make([]byte, adrv2.MaxDocumentBytes)
	selected = selected[:8]
	for i := range selected {
		selected[i].Source = preimage
	}
	if _, _, err := prepareADRReferenceSelections(selected); err != nil {
		t.Fatalf("exact raw byte budget rejected before binding: %v", err)
	}
	if _, _, err := prepareADRReferenceSelections(append(selected, ContractSource{Path: "one-more.md", Source: []byte{'-'}})); err == nil {
		t.Fatal("2 MiB plus one raw source byte passed the aggregate limit")
	}
}

func TestADRReferenceIndexRejectsExcessAuthoredReferences(t *testing.T) {
	tokens := make([]string, 64)
	for i := range tokens {
		tokens[i] = fmt.Sprintf("claim-%02d", i)
	}
	// The production accumulator sees the following declarations after native
	// parsing. Repeated family/token pairs still cost one occurrence per path.
	families := map[string][]string{
		"affected_node_ids": {}, "approver_refs": {}, "assumption_claim_ids": tokens,
		"context_claim_ids": tokens, "decision_driver_claim_ids": tokens,
		"evidence_record_ids": tokens, "implementation_refs": {}, "owner_refs": {},
		"scope_refs": {}, "supersedes": {},
	}
	rows := make(map[adrNativeReferenceKey][]string)
	remaining := maxADRReferenceCount
	for i := range 16 {
		if err := appendADRReferenceRows(rows, families, fmt.Sprintf("fixture-%02d.md", i), &remaining); err != nil {
			t.Fatalf("exact authored-occurrence budget rejected: %v", err)
		}
	}
	if remaining != 0 || len(rows) != 256 {
		t.Fatalf("reference budget counted only unique tokens or rows: %d remaining, %d rows", remaining, len(rows))
	}
	families["assumption_claim_ids"] = tokens[:1]
	families["context_claim_ids"], families["decision_driver_claim_ids"], families["evidence_record_ids"] = []string{}, []string{}, []string{}
	if err := appendADRReferenceRows(rows, families, "another.md", &remaining); err == nil ||
		!strings.Contains(err.Error(), "occurrences exceed") {
		t.Fatalf("4097 references did not fail on authored occurrences: %v", err)
	}
}

func TestADRReferenceIndexDriftComparesExactPathsWithoutFreshnessOrImpact(t *testing.T) {
	corpus, request := adrIndexCorpus(t)
	base := mustBuildADRIndex(t, request)
	changed := adrIndexCollisionVariant(t, request.ADRs[0].Source)
	writeAlignedSource(t, corpus.root, adrIndexBoundaryPath, changed)
	recorded := captureDriftSnapshot(t, corpus, alignedProject, "another-declared-run")
	comparison := inspectADRIndexDrift(t, base, recorded)
	changedRow := findDrift(t, comparison.Rows, adrIndexBoundaryPath)
	matching := findDrift(t, comparison.Rows, adrIndexSnapshotPath)
	if changedRow.Status != "bytes_changed" || !changedRow.RetirePreviousEvidence || !changedRow.RequiresInvestigation ||
		changedRow.ComparisonContentSHA256 != digestBytes(changed) || changedRow.ComparisonBytes == nil ||
		*changedRow.ComparisonBytes != int64(len(changed)) || changedRow.BaselineContentSHA256 != digestBytes(request.ADRs[0].Source) {
		t.Fatalf("the changed captured ADR did not retire its old receipt: %+v", changedRow)
	}
	if matching.Status != "bytes_match" || matching.EntryMetadataStatus != "matched" ||
		matching.RetirePreviousEvidence || matching.RequiresInvestigation {
		t.Fatalf("same path and source should match without implying currentness: %+v", matching)
	}
	if err := os.Remove(filepath.Join(corpus.root, filepath.FromSlash(adrIndexBoundaryPath))); err != nil {
		t.Fatal(err)
	}
	writeAlignedSource(t, corpus.root, "other/"+filepath.Base(adrIndexBoundaryPath), request.ADRs[0].Source)
	comparison = inspectADRIndexDrift(t, base, captureDriftSnapshot(t, corpus, alignedProject, alignedRun))
	absent := findDrift(t, comparison.Rows, adrIndexBoundaryPath)
	if absent.Status != "not_visible" || !absent.RetirePreviousEvidence || !absent.RequiresInvestigation ||
		absent.ComparisonContentSHA256 != "" || absent.ComparisonBytes != nil {
		t.Fatalf("a same-byte file at a different path rescued the absent source: %+v", absent)
	}
	other := captureDriftSnapshot(t, corpus, "different-declared-project", alignedRun)
	if got, err := CompareADRReferencePreimages(base, other); got.Rows != nil || err == nil {
		t.Fatal("scoped drift accepted a capture from a different declared project")
	}
}

func inspectADRIndexDrift(t *testing.T, base *ADRReferenceIndex, recorded []byte) ADRReferenceDrift {
	t.Helper()
	comparison, err := CompareADRReferencePreimages(base, recorded)
	current := fixtureSpine(t, recorded)
	if err != nil || len(comparison.Rows) != 2 || comparison.ProjectID != alignedProject ||
		comparison.FreshnessStatus != "unknown" || comparison.ImpactStatus != "unknown" ||
		comparison.BaselineSourceEnvelopeSHA256 != base.view.SourceEnvelopeSHA256 ||
		comparison.ComparisonSourceEnvelopeSHA256 != current.EnvelopeSHA256 ||
		comparison.BaselineRunID != base.view.RunID || comparison.ComparisonRunID != current.Snapshot.RunID {
		t.Fatalf("drift comparison did not stay scoped to two declared captures: %+v (%v)", comparison, err)
	}
	return comparison
}

func adrIndexCorpus(t *testing.T) (adrIndexLiveFixture, ADRReferenceIndexRequest) {
	t.Helper()
	base := loadFrozenExtendedInputs(t)
	corpus := newADRIndexLiveFixture(t, base)
	adrs := []ContractSource{
		addDriftContract(t, corpus.root, adrIndexBoundaryPath),
		addDriftContract(t, corpus.root, adrIndexSnapshotPath),
	}
	corpus.gitCommit(t)
	base.ProjectProduction = captureDriftSnapshot(t, corpus, alignedProject, alignedRun)
	return corpus, ADRReferenceIndexRequest{Base: base, ADRs: adrs}
}

func mustBuildADRIndex(t *testing.T, request ADRReferenceIndexRequest) *ADRReferenceIndex {
	t.Helper()
	index, err := BuildADRReferenceIndex(request)
	if err != nil || index == nil {
		t.Fatalf("build ADR reference index: %v", err)
	}
	return index
}

func assertADRIndexColdParity(t *testing.T, previous *ADRReferenceIndex, request ADRReferenceIndexRequest) *ADRReferenceIndex {
	t.Helper()
	refreshed, err := RefreshADRReferenceIndex(previous, request)
	if err != nil || refreshed == nil {
		t.Fatalf("refresh ADR reference index: %v", err)
	}
	if !bytes.Equal(refreshed.JSON(), mustBuildADRIndex(t, request).JSON()) ||
		ReplayADRReferenceIndex(refreshed.JSON(), request) != nil || ReplayADRReferenceIndex(previous.JSON(), request) == nil {
		t.Fatal("warm result diverged from cold reassembly or older bytes survived re-binding")
	}
	return refreshed
}

func lookupIndexADR(t *testing.T, index *ADRReferenceIndex, family, token string, paths ...string) ADRReferenceMatch {
	t.Helper()
	match, err := index.Lookup(family, token)
	if err != nil {
		t.Fatal(err)
	}
	actual := make([]string, 0, len(match.Declarations))
	for _, declaration := range match.Declarations {
		actual = append(actual, declaration.Path)
	}
	status := "no_match_in_selected_documents"
	if len(paths) != 0 {
		status = "matched_declarations"
	}
	if !slices.Equal(actual, paths) || match.Status != status || match.Declarations == nil ||
		match.Family != family || match.Token != token || match.FreshnessStatus != "unknown" ||
		match.SystemKnowledgeStatus != "unknown" || match.ReferenceResolutionStatus != "not_performed" ||
		match.ProjectID != alignedProject || match.RunID != alignedRun ||
		match.SourceEnvelopeSHA256 != index.view.SourceEnvelopeSHA256 {
		t.Fatalf("exact authored reference query changed semantics: got %+v, paths wanted %v", match, paths)
	}
	return match
}

func assertADRReceipt(t *testing.T, capture []byte, source ContractSource, receipt ADRReferenceDeclaration) {
	t.Helper()
	doc, err := adrv2.ValidateDocument(filepath.Base(source.Path), source.Source)
	if err != nil {
		t.Fatalf("validate original Proposed ADR independently: %v", err)
	}
	spine := fixtureSpine(t, capture)
	entries := spine.Snapshot.SourceManifest.Entries
	i := slices.IndexFunc(entries, func(entry projectsnapshot.Entry) bool { return entry.Path == source.Path })
	if i < 0 {
		t.Fatalf("no fixture entry for %q", source.Path)
	}
	native, err := adrdeclarationlexical.Project(adrdeclarationlexical.Request{
		ProjectProduction: capture, ADRSource: source.Source, Path: source.Path,
	})
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		DeclarationSHA256 string `json:"declaration_sha256"`
	}
	if err := json.Unmarshal(native, &body); err != nil {
		t.Fatal(err)
	}
	entry, metadata := entries[i], doc.Frontmatter
	want := ADRReferenceDeclaration{
		ADRID: metadata.ADRID, ArtifactSHA256: digestBytes(native), BodySHA256: metadata.BodySHA256,
		Bytes: int64(len(source.Source)), ContentSHA256: digestBytes(source.Source), DeclarationSHA256: body.DeclarationSHA256,
		DocumentName: metadata.DocumentName, EntrySHA256: entry.EntrySHA256, Path: entry.Path,
		PathSHA256: entry.PathSHA256, SelfSHA256: metadata.SelfSHA256, Status: "proposed",
	}
	if receipt != want {
		t.Fatalf("source receipt lost original native or capture provenance: got %+v want %+v", receipt, want)
	}
}

func checkADRIndexWire(t *testing.T, request ADRReferenceIndexRequest, wire []byte) {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(wire, &fields); err != nil {
		t.Fatal(err)
	}
	if len(fields) != 19 || !bytes.Equal(wire, independentlySealADRIndex(t, fields)) {
		t.Fatal("ADR sidecar wire did not pass independent compact canonical seal reproduction")
	}
	base, err := sourcealignedindex.BuildExtended(request.Base)
	if err != nil {
		t.Fatalf("build independent v2 baseline: %v", err)
	}
	baseWire := base.JSON()
	var baseSeal struct {
		IndexSHA256 string `json:"index_sha256"`
	}
	if err := json.Unmarshal(baseWire, &baseSeal); err != nil {
		t.Fatal(err)
	}
	spine := fixtureSpine(t, request.Base.ProjectProduction)
	for key, expected := range map[string]string{
		"adr_coverage": "partial", "api_version": "forgeos.governance.source-aligned-adr-reference-index/v1",
		"base_api_version": "forgeos.governance.source-aligned-partial-observation-index/v2", "base_artifact_sha256": digestBytes(baseWire),
		"base_index_sha256": baseSeal.IndexSHA256, "project_id": alignedProject, "run_id": alignedRun,
		"source_envelope_sha256": spine.EnvelopeSHA256, "source_manifest_sha256": spine.Snapshot.SourceManifestSHA256,
		"source_snapshot_sha256": spine.Snapshot.SnapshotSHA256, "reference_resolution_status": "not_performed",
		"freshness_status": "unknown", "system_knowledge_status": "unknown",
	} {
		var got string
		if err := json.Unmarshal(fields[key], &got); err != nil || got != expected {
			t.Fatalf("%s: got %q want %q (%v)", key, got, expected, err)
		}
	}
	if string(fields["atomic"]) != "false" || string(fields["authority_attested"]) != "false" {
		t.Fatal("a bounded caller-supplied observation claimed atomicity or authority")
	}
}

func independentlySealADRIndex(t *testing.T, fields map[string]json.RawMessage) []byte {
	t.Helper()
	fields["index_sha256"] = json.RawMessage(`""`)
	digest := digestBytes(append([]byte(adrIndexFixtureDomain), jsonFields(t, fields)...))
	fields["index_sha256"] = json.RawMessage(`"` + digest + `"`)
	return jsonFields(t, fields)
}

func adrIndexCollisionVariant(t *testing.T, raw []byte) []byte {
	t.Helper()
	const separator = "\n---\n\n"
	frontmatter, body, found := strings.Cut(strings.TrimPrefix(string(raw), "---\n"), separator)
	if !found {
		t.Fatal("unexpected ADR-9001 fixture framing")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(frontmatter), &fields); err != nil {
		t.Fatal(err)
	}
	fields["owner_refs"] = json.RawMessage(`["architecture","role:architect"]`)
	fields["approver_refs"] = json.RawMessage(`["architecture","role:architecture-reviewer"]`)
	fields["self_sha256"] = json.RawMessage(`""`)
	blank := jsonFields(t, fields)
	preimage := bytes.Join([][]byte{[]byte("forgeos.architecture-decision-record.v2"), blank, []byte(body)}, []byte{0})
	fields["self_sha256"] = json.RawMessage(`"` + digestBytes(preimage) + `"`)
	return []byte("---\n" + string(jsonFields(t, fields)) + separator + body)
}
