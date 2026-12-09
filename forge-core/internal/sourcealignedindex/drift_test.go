//go:build unix

package sourcealignedindex

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"forgeos/forge-core/internal/projectsnapshot"
)

func TestComparePreimagesSeparatesChangedHiddenAndMatchingBytes(t *testing.T) {
	corpus, previous := buildDriftBaseline(t)
	const changedPath = alignedModule + "/main.go"
	const unavailablePath = alignedModule + "/go.mod"
	const copiedPath = alignedModule + "/copied_go_mod.txt"
	old := sourceByPath(t, corpus.request.GoFiles, changedPath)
	changed := append(bytes.Clone(bytes.TrimSuffix(old, []byte("\n"))), ' ')
	if len(changed) != len(old) || bytes.Equal(changed, old) {
		t.Fatal("fixture edit must change bytes without changing length")
	}
	writeAlignedSource(t, corpus.root, changedPath, changed)
	writeAlignedSource(t, corpus.root, copiedPath, sourceByPath(t, corpus.request.GoFiles, unavailablePath))
	if err := os.Remove(filepath.Join(corpus.root, filepath.FromSlash(unavailablePath))); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(corpus.root, filepath.FromSlash(alignedSQLite)), 0o755); err != nil {
		t.Fatal(err)
	}
	compared := captureDriftSnapshot(t, corpus, alignedProject, "new-declared-run")
	oldSnapshot := fixtureSpine(t, corpus.request.ProjectProduction).Snapshot
	newSnapshot := fixtureSpine(t, compared).Snapshot
	if oldSnapshot.SourceManifest.SourceRevision != newSnapshot.SourceManifest.SourceRevision ||
		oldSnapshot.SourceManifestSHA256 == newSnapshot.SourceManifestSHA256 {
		t.Fatal("fixture must retain Git HEAD while changing captured source facts")
	}
	report := inspectDriftReport(t, previous, compared)
	drift := findDrift(t, report.Rows, changedPath)
	if drift.Status != "bytes_changed" || !drift.RequiresInvestigation || !drift.RetirePreviousEvidence ||
		drift.ComparisonBytes == nil || *drift.ComparisonBytes != int64(len(old)) ||
		drift.ComparisonContentSHA256 != rawDigest(changed) {
		t.Fatalf("same-HEAD same-size edit did not invalidate current reliance: %+v", drift)
	}
	hidden := findDrift(t, report.Rows, unavailablePath)
	if hidden.Status != "not_visible" || !hidden.RetirePreviousEvidence || !hidden.RequiresInvestigation ||
		hidden.ComparisonBytes != nil || hidden.ComparisonContentSHA256 != "" ||
		slices.ContainsFunc(report.Rows, func(row PreimageDrift) bool { return row.Path == copiedPath }) {
		t.Fatalf("different path must not rescue the baseline input: %+v", hidden)
	}
	mode := findDrift(t, report.Rows, alignedSQLite)
	if mode.Status != "bytes_match" || mode.EntryMetadataStatus != "changed" || mode.RetirePreviousEvidence ||
		!mode.RequiresInvestigation || mode.BaselineEntrySHA256 == mode.ComparisonEntrySHA256 {
		t.Fatalf("entry metadata change was confused with byte drift: %+v", mode)
	}
}

func TestComparePreimagesMatchDoesNotProveFreshnessOrCompleteInventory(t *testing.T) {
	corpus, previous := buildDriftBaseline(t)
	writeAlignedSource(t, corpus.root, alignedModule+"/spare_after_capture.go", []byte("package main\n"))
	report := inspectDriftReport(t, previous, captureDriftSnapshot(t, corpus, alignedProject, "separate-run"))
	if !report.GoSelectionRequiresInvestigation || report.GoSelectionStatus != "visible_selection_changed_or_unresolved" {
		t.Fatal("unchanged earlier path bytes hid the new visible scoped Go file")
	}
	for _, row := range report.Rows {
		if row.Status != "bytes_match" || row.EntryMetadataStatus != "matched" ||
			row.RequiresInvestigation || row.RetirePreviousEvidence ||
			row.ComparisonContentSHA256 != row.BaselineContentSHA256 ||
			row.ComparisonEntrySHA256 != row.BaselineEntrySHA256 {
			t.Fatalf("an unrelated path should not change path-scoped byte comparison: %+v", row)
		}
	}
}

func TestComparePreimagesRepeatDoesNotShareWritableReportState(t *testing.T) {
	corpus, previous := buildDriftBaseline(t)
	compared := corpus.request.ProjectProduction
	first := inspectDriftReport(t, previous, compared)
	want, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	*first.Rows[0].ComparisonBytes = -1
	first.Rows[0].Path = "caller-mutated"
	again := inspectDriftReport(t, previous, compared)
	got, err := json.Marshal(again)
	if err != nil || !bytes.Equal(want, got) {
		t.Fatal("changing the previous report contaminated the deterministic comparison")
	}
}

func TestComparePreimagesRejectsUnbuiltBaselineAndInvalidCapture(t *testing.T) {
	corpus, previous := buildDriftBaseline(t)
	valid := corpus.request.ProjectProduction
	withOtherProject := captureDriftSnapshot(t, corpus, "different-project", alignedRun)
	for _, test := range []struct {
		baseline *ExtendedProjection
		capture  []byte
	}{
		{nil, valid},
		{&ExtendedProjection{}, valid},
		{&ExtendedProjection{wire: previous.JSON()}, valid},
		{previous, append(bytes.Clone(valid), '\n')},
		{previous, withOtherProject},
	} {
		if report, err := ComparePreimages(test.baseline, test.capture); err == nil || report.Rows != nil {
			t.Fatalf("comparison accepted invalid inputs or produced a partial report: %+v", report)
		}
	}
}

func buildDriftBaseline(t *testing.T) (alignedFixture, *ExtendedProjection) {
	t.Helper()
	corpus := newAlignedFixture(t)
	event := addDriftContract(t, corpus.root, "docs/contracts/forge-prompt-accepted-audit-v1.schema.json")
	http := addDriftContract(t, corpus.root, "docs/contracts/fixtures/openapi-taskd-contract-source.json")
	corpus.request.ProjectProduction = captureDriftSnapshot(t, corpus, alignedProject, alignedRun)
	request := ExtendedRequest{
		ProjectProduction: corpus.request.ProjectProduction, GoProduction: corpus.request.GoProduction,
		GoFiles: corpus.request.GoFiles, SQLitePath: corpus.request.SQLitePath,
		SQLiteConstant: corpus.request.SQLiteConstant, SQLiteSource: corpus.request.SQLiteSource,
		Event: event, HTTP: http,
	}
	previous, err := BuildExtended(request)
	if err != nil {
		t.Fatal(err)
	}
	return corpus, previous
}

func addDriftContract(t *testing.T, root, path string) ContractSource {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", filepath.FromSlash(path)))
	if err != nil {
		t.Fatal(err)
	}
	writeAlignedSource(t, root, path, raw)
	return ContractSource{Path: path, Source: raw}
}

func captureDriftSnapshot(t *testing.T, corpus alignedFixture, projectID, runID string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	capture, err := projectsnapshot.Capture(ctx, corpus.root,
		[]string{"PATH=" + filepath.Dir(corpus.git)}, projectID, runID)
	if err != nil {
		t.Fatal(err)
	}
	return capture.JSON()
}

func inspectDriftReport(t *testing.T, previous *ExtendedProjection, comparison []byte) DriftReport {
	t.Helper()
	report, err := ComparePreimages(previous, comparison)
	if err != nil {
		t.Fatal(err)
	}
	capture := fixtureSpine(t, comparison)
	if report.ProjectID != alignedProject || report.BaselineRunID != alignedRun ||
		report.ComparisonRunID != capture.Snapshot.RunID ||
		report.BaselineSourceEnvelopeSHA256 != previous.view.SourceEnvelopeSHA256 ||
		report.ComparisonSourceEnvelopeSHA256 != capture.EnvelopeSHA256 {
		t.Fatal("drift result lost either scoped capture binding")
	}
	if report.InventoryParity != "not_evaluated" || report.ImpactStatus != "unknown" ||
		report.CrossSurfaceDependencies != "unknown" || report.FreshnessStatus != "unknown" ||
		len(report.Rows) != len(previous.view.MatchedPreimages) {
		t.Fatal("path-local evidence was promoted into an impact, inventory, or freshness verdict")
	}
	for i, source := range previous.view.MatchedPreimages {
		row := report.Rows[i]
		if row.Path != source.Path || row.Profile != source.Profile || row.BaselineBytes != source.Bytes ||
			row.BaselineContentSHA256 != source.ContentSHA256 || row.BaselineEntrySHA256 != source.EntrySHA256 {
			t.Fatalf("drift rows lost exact sorted input crosswalk at index %d", i)
		}
	}
	return report
}

func findDrift(t *testing.T, rows []PreimageDrift, path string) PreimageDrift {
	t.Helper()
	for _, row := range rows {
		if row.Path == path {
			return row
		}
	}
	t.Fatalf("no drift report for consumed path %q", path)
	return PreimageDrift{}
}
