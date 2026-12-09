//go:build unix

package overlaydrift

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"forgeos/forge-core/internal/eventtopology"
	"forgeos/forge-core/internal/projectsnapshot"
	"forgeos/forge-core/internal/sourcealignedindex"
)

const (
	fixtureDriftAPI        = "forgeos.governance.source-aligned-observation-overlay-drift/v1"
	fixtureDriftDomain     = "forgeos.governance.source-aligned-observation-overlay-drift.v1\x00"
	fixtureAsyncProfile    = "asyncapi-3.0-declarations-v1"
	fixtureRegistryProfile = "explicit-event-topology-registry-v1"
	fixtureWorkflowProfile = "forgeos-closed-deploy-planning-workflow-v1"
	fixtureReplacementPath = "docs/contracts/fixtures/same-bytes-not-the-original-asyncapi.json"
)

func TestOverlayDriftComparesOnlyExactPriorWitnessPaths(t *testing.T) {
	fixture := loadDriftFixture(t)
	query := fixture.request.Overlay.Event
	comparison := newDriftComparison(t, fixture.request)
	missing, metadata := query.Documents[0], query.Documents[1]
	changedRegistry := mutateDriftSources(t, comparison, query, missing, metadata)
	original := decodeFixtureCapture(t, fixture.request.Baseline.ProjectProduction)
	fixture.request.ComparisonProduction = comparison.capture(t, original.Snapshot.ProjectID, "overlay-drift-comparison")
	actual := requireDriftReport(t, fixture.request)
	assertDriftBindings(t, fixture, actual)
	if actual.MissingWitnessProfiles == nil || len(actual.MissingWitnessProfiles) != 0 || len(actual.Rows) != 6 {
		t.Fatal("a later withdrawal changed baseline witness classes or introduced unrelated rows")
	}
	assertDriftRows(t, fixture, actual.Rows)
	assertSelectiveDrift(t, actual.Rows, query.RegistryPath, changedRegistry, missing.Path, metadata.Path)
}

func mutateDriftSources(t *testing.T, comparison driftComparison, query *sourcealignedindex.EventOverlayInput,
	missing, metadata eventtopology.DocumentSource) []byte {
	t.Helper()
	changed := bytes.Replace(query.RegistrySource, []byte("fixture-order-bus-v1"), []byte("fixture-order-bus-v2"), 1)
	if len(changed) != len(query.RegistrySource) || bytes.Equal(changed, query.RegistrySource) {
		t.Fatal("comparison registry must change the exact bytes without changing their size")
	}
	comparison.write(t, query.RegistryPath, changed)
	if err := os.Remove(filepath.Join(comparison.root, filepath.FromSlash(missing.Path))); err != nil {
		t.Fatal(err)
	}
	comparison.write(t, fixtureReplacementPath, missing.Source)
	if err := os.Chmod(filepath.Join(comparison.root, filepath.FromSlash(metadata.Path)), 0o755); err != nil {
		t.Fatal(err)
	}
	return changed
}

func assertSelectiveDrift(t *testing.T, rows []comparisonRow, registry string, changed []byte, missing, metadata string) {
	t.Helper()
	for _, row := range rows {
		var status, reason, entry string
		investigate, retire := false, false
		switch row.Baseline.Path {
		case registry:
			status, reason, entry = "bytes_changed", "declared_regular_bytes_differ", "not_evaluated"
			investigate, retire = true, true
			if row.Comparison == nil || row.Comparison.Bytes != row.Baseline.Bytes ||
				row.Comparison.ContentSHA256 != driftFixtureDigest(changed) {
				t.Fatal("changed registry did not retain exact same-size comparison evidence")
			}
		case missing:
			status, reason, entry = "not_visible", "exact_regular_path_not_observed", "not_evaluated"
			investigate, retire = true, true
			if row.Comparison != nil {
				t.Fatal("same bytes at another path rescued the withdrawn witness")
			}
		case metadata:
			status, reason, entry = "bytes_match", "declared_bytes_match_entry_metadata_changed", "changed"
			investigate = true
			if row.Comparison == nil || row.Comparison.EntrySHA256 == row.Baseline.EntrySHA256 ||
				row.Comparison.ContentSHA256 != row.Baseline.ContentSHA256 {
				t.Fatal("metadata-only edit was confused with content drift")
			}
		default:
			status, reason, entry = "bytes_match", "declared_regular_bytes_match", "matched"
			if row.Comparison == nil || *row.Comparison != row.Baseline {
				t.Fatal("unchanged release/document lost exact witness identity")
			}
		}
		if row.Status != status || row.Reason != reason || row.EntryMetadataStatus != entry ||
			row.RequiresInvestigation != investigate || row.RetirePreviousEvidence != retire {
			t.Fatalf("wrong scoped result for %s: %+v", row.Baseline.Path, row)
		}
	}
}

func TestOverlayDriftRecordsMissingOptionalWitnessClasses(t *testing.T) {
	fixture := loadDriftFixture(t)
	request := fixture.request
	request.ComparisonProduction = request.Baseline.ProjectProduction
	query := *request.Overlay.Event
	query.RegistryPath, query.RegistrySource = "", nil
	empty := query
	empty.Documents = nil
	for _, scenario := range []struct {
		name    string
		input   sourcealignedindex.OverlayInputs
		rows    int
		missing []string
	}{
		{"release only", sourcealignedindex.OverlayInputs{ReleaseWorkflow: request.Overlay.ReleaseWorkflow}, 1,
			[]string{fixtureAsyncProfile, fixtureRegistryProfile}},
		{"documents without registry", sourcealignedindex.OverlayInputs{Event: &query}, 4,
			[]string{fixtureRegistryProfile, fixtureWorkflowProfile}},
		{"selected event without any witness", sourcealignedindex.OverlayInputs{Event: &empty}, 0,
			[]string{fixtureAsyncProfile, fixtureRegistryProfile, fixtureWorkflowProfile}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			request.Overlay = scenario.input
			result := requireDriftReport(t, request)
			if result.Rows == nil || len(result.Rows) != scenario.rows || !slices.Equal(result.MissingWitnessProfiles, scenario.missing) {
				t.Fatalf("omitted evidence was conflated with unchanged or complete evidence: %+v", result)
			}
		})
	}
}

func TestOverlayDriftRejectsAnotherProjectAndNoncanonicalComparison(t *testing.T) {
	fixture := loadDriftFixture(t)
	request := fixture.request
	comparison := newDriftComparison(t, request)
	request.ComparisonProduction = comparison.capture(t, "unrelated-declared-project", "overlay-drift-comparison")
	if raw, err := Build(request); err == nil || raw != nil {
		t.Fatal("a real but unrelated project's capture was compared as if it were the baseline")
	}
	request.ComparisonProduction = append(bytes.Clone(request.Baseline.ProjectProduction), '\n')
	if raw, err := Build(request); err == nil || raw != nil {
		t.Fatal("a reframed comparison capture was accepted")
	}
}

func TestOverlayDriftReplayRebuildsWithoutGit(t *testing.T) {
	fixture := loadDriftFixture(t)
	request := fixture.request
	request.ComparisonProduction = request.Baseline.ProjectProduction
	t.Setenv("PATH", t.TempDir())
	t.Chdir(t.TempDir())
	wire, err := Build(request)
	if err != nil || Replay(wire, request) != nil {
		t.Fatalf("exact original inputs did not cold-rebuild drift without Git: %v", err)
	}
	fields := readDriftFields(t, wire)
	comparison, ok := fields["comparison"].(map[string]any)
	if !ok {
		t.Fatal("overlay drift lost comparison capture identity")
	}
	comparison["run_id"] = "different-valid-looking-run"
	resealed := resealDriftFields(t, fields)
	for _, invalid := range [][]byte{nil, append(bytes.Clone(wire), '\n'), fixture.baselineOverlay, resealed} {
		if Replay(invalid, request) == nil {
			t.Fatal("replay consumed nil, reframed, wrong-profile, or self-resealed bytes as proof")
		}
	}
}

func requireDriftReport(t *testing.T, request Request) report {
	t.Helper()
	raw, err := Build(request)
	if err != nil {
		t.Fatal(err)
	}
	fields := readDriftFields(t, raw)
	if len(fields) != 15 || !bytes.Equal(raw, resealDriftFields(t, fields)) {
		t.Fatal("report is not the independent compact ordered JSON and exact domain seal")
	}
	var value report
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	if value.APIVersion != fixtureDriftAPI || value.Canonicalization != "forgeos.canonical-json/v1" ||
		value.Atomic || value.Authority != "none" || !value.InvestigationRequired || value.FreshnessStatus != "unknown" ||
		value.ImpactStatus != "unknown" || value.SystemKnowledgeStatus != "unknown" {
		t.Fatalf("bounded drift changed its profile or promoted partial evidence: %+v", value)
	}
	return value
}

func readDriftFields(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var fields map[string]any
	if err := decoder.Decode(&fields); err != nil {
		t.Fatal(err)
	}
	return fields
}

func resealDriftFields(t *testing.T, fields map[string]any) []byte {
	t.Helper()
	fields["report_sha256"] = ""
	fields["report_sha256"] = driftFixtureDigest(append([]byte(fixtureDriftDomain), driftFixtureCanonical(t, fields)...))
	return driftFixtureCanonical(t, fields)
}

func assertDriftBindings(t *testing.T, fixture driftFixture, actual report) {
	t.Helper()
	request := fixture.request
	assertDriftCapture(t, actual.Baseline, decodeFixtureCapture(t, request.Baseline.ProjectProduction))
	assertDriftCapture(t, actual.Comparison, decodeFixtureCapture(t, request.ComparisonProduction))
	if actual.Baseline.RunID == actual.Comparison.RunID || actual.Baseline.EnvelopeSHA256 == actual.Comparison.EnvelopeSHA256 {
		t.Fatal("test requires distinct captures; changed comparison cannot inherit the baseline anchor")
	}
	base, err := sourcealignedindex.BuildExtended(request.Baseline)
	if err != nil {
		t.Fatal(err)
	}
	if sourcealignedindex.ReplayObservationOverlay(fixture.baselineOverlay, request.Baseline, request.Overlay) != nil {
		t.Fatal("exact upstream overlay inputs did not replay their original frozen artifact")
	}
	assertDriftArtifact(t, actual.BaselineBaseIndex, base.JSON(), "index_sha256")
	assertDriftArtifact(t, actual.BaselineOverlay, fixture.baselineOverlay, "overlay_sha256")
}

func assertDriftCapture(t *testing.T, actual captureAnchor, source projectsnapshot.Envelope) {
	t.Helper()
	if actual.EnvelopeSHA256 != source.EnvelopeSHA256 || actual.ManifestSHA256 != source.Snapshot.SourceManifestSHA256 ||
		actual.SnapshotSHA256 != source.Snapshot.SnapshotSHA256 || actual.RunID != source.Snapshot.RunID ||
		actual.ProjectID != source.Snapshot.ProjectID {
		t.Fatalf("wrong supplied capture identity: %+v", actual)
	}
}

func assertDriftArtifact(t *testing.T, actual artifactIdentity, source []byte, sealField string) {
	t.Helper()
	fields := readDriftFields(t, source)
	if actual.APIVersion != fields["api_version"] || actual.ArtifactSHA256 != driftFixtureDigest(source) ||
		actual.SealSHA256 != fields[sealField] || actual.ArtifactSHA256 == actual.SealSHA256 {
		t.Fatalf("artifact raw digest and distinct native seal were not bound: %+v", actual)
	}
}

func assertDriftRows(t *testing.T, fixture driftFixture, rows []comparisonRow) {
	t.Helper()
	var upstream struct {
		Attachments []struct {
			Profile   string          `json:"profile"`
			Witnesses []sourceWitness `json:"witnesses"`
		} `json:"attachments"`
	}
	if err := json.Unmarshal(fixture.baselineOverlay, &upstream); err != nil {
		t.Fatal(err)
	}
	comparison := decodeFixtureCapture(t, fixture.request.ComparisonProduction)
	visible := make(map[string]projectsnapshot.Entry)
	for _, entry := range comparison.Snapshot.SourceManifest.Entries {
		visible[entry.Path] = entry
	}
	missing := fixture.request.Overlay.Event.Documents[0]
	copyEntry := visible[fixtureReplacementPath]
	if visible[missing.Path].Kind != "tracked_absent" || copyEntry.Kind != "regular" ||
		copyEntry.ContentSHA256 == nil || *copyEntry.ContentSHA256 != driftFixtureDigest(missing.Source) {
		t.Fatal("test did not observe both tracked-absent origin and distinct same-byte substitute")
	}
	ordinal := 0
	for _, attachment := range upstream.Attachments {
		for _, witness := range attachment.Witnesses {
			if ordinal >= len(rows) || rows[ordinal].AttachmentProfile != attachment.Profile || rows[ordinal].Baseline != witness {
				t.Fatal("overlay drift failed to preserve each exact prior witness in canonical order")
			}
			assertDriftComparisonEntry(t, rows[ordinal], visible[witness.Path])
			ordinal++
		}
	}
	if ordinal != len(rows) {
		t.Fatal("comparison invented rows apart from admitted prior overlay witnesses")
	}
}

func assertDriftComparisonEntry(t *testing.T, row comparisonRow, entry projectsnapshot.Entry) {
	t.Helper()
	if entry.Kind != "regular" || entry.ContentSHA256 == nil {
		if row.Comparison != nil {
			t.Fatal("non-regular comparison admitted a witness")
		}
		return
	}
	want := sourceWitness{Bytes: entry.Bytes, ContentSHA256: *entry.ContentSHA256, EntrySHA256: entry.EntrySHA256,
		Path: entry.Path, PathSHA256: entry.PathSHA256, Profile: row.Baseline.Profile}
	if row.Comparison == nil || *row.Comparison != want {
		t.Fatalf("comparison witness differs from exact captured entry: got %+v, want %+v", row.Comparison, want)
	}
}
