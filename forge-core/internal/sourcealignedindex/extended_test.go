//go:build unix

package sourcealignedindex

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestExtendedNativeRefreshRebindsUnchangedFactsAndReprojectsEdit(t *testing.T) {
	corpus, base := extendedCorpus(t)
	previous := buildExtendedFixture(t, base)
	next := base
	next.HTTP.Source = bytes.Replace(base.HTTP.Source, []byte(`"listTasks"`), []byte(`"scanTasks"`), 1)
	if len(next.HTTP.Source) != len(base.HTTP.Source) || bytes.Equal(next.HTTP.Source, base.HTTP.Source) {
		t.Fatal("fixture must change HTTP declaration bytes without changing size")
	}
	writeAlignedSource(t, corpus.root, next.HTTP.Path, next.HTTP.Source)
	next.ProjectProduction = captureDriftSnapshot(t, corpus, alignedProject, alignedRun)
	refresh, stats := verifyColdParity(t, previous, next)
	if stats != (Reuse{Go: true, SQLite: true, Event: true}) {
		t.Fatalf("refresh reused the changed projection or failed to reuse independent facts: %+v", stats)
	}
	if bytes.Equal(refresh.JSON(), previous.JSON()) ||
		refresh.view.SourceEnvelopeSHA256 == previous.view.SourceEnvelopeSHA256 ||
		refresh.view.Attachments[0] != previous.view.Attachments[0] {
		t.Fatal("refresh did not rebind a changed spine while preserving independent Go evidence")
	}
	for n := 1; n < 4; n++ {
		current, old := refresh.view.Attachments[n], previous.view.Attachments[n]
		if current.ArtifactSHA256 == old.ArtifactSHA256 || current.UpstreamSHA256 != refresh.view.SourceEnvelopeSHA256 {
			t.Fatal("a native declaration reused its old externally sealed capture evidence")
		}
	}
	drift, err := ComparePreimages(previous, next.ProjectProduction)
	if err != nil || findDrift(t, drift.Rows, next.HTTP.Path).Status != "bytes_changed" {
		t.Fatalf("unchanged HEAD masked changed HTTP declaration: %v", err)
	}
}

func TestExtendedRejectsNewVisibleGoInputAndNestedBoundaryUntilRecaptured(t *testing.T) {
	for _, nested := range []bool{false, true} {
		corpus, next := extendedCorpus(t)
		previous := buildExtendedFixture(t, next)
		path := alignedModule + "/added_after_capture.go"
		if nested {
			writeAlignedSource(t, corpus.root, alignedModule+"/nested/go.mod", []byte("module example.com/nested\n"))
			path = alignedModule + "/nested/ignored_in_parent.go"
		}
		writeAlignedSource(t, corpus.root, path, []byte("package main\n"))
		next.ProjectProduction = captureDriftSnapshot(t, corpus, alignedProject, alignedRun)
		stale, stats, err := RefreshExtended(previous, next)
		if err == nil || stale != nil || stats != (Reuse{}) ||
			!strings.Contains(err.Error(), "visible") {
			t.Fatalf("retaining old Go source across changed visible selection returned state: %+v, %v", stats, err)
		}
		if cold, err := BuildExtended(next); err == nil || cold != nil {
			t.Fatal("cold build admitted contradicted Go selection")
		}
		next.GoProduction, next.GoFiles = corpus.captureGo(t)
		result, stats := verifyColdParity(t, previous, next)
		wantCount := len(previous.view.MatchedPreimages)
		if !nested {
			wantCount++
		}
		if stats != (Reuse{SQLite: true, Event: true, HTTP: true}) ||
			len(result.view.MatchedPreimages) != wantCount ||
			result.view.InventoryParity != "not_evaluated" || result.view.FreshnessStatus != "unknown" {
			t.Fatalf("source selection change failed to retire old native Go artifact: %+v", stats)
		}
	}
}

func TestExtendedRejectsWireProfileAndCallerAliasing(t *testing.T) {
	corpus, request := extendedCorpus(t)
	previous := buildExtendedFixture(t, request)
	raw := previous.JSON()
	raw[0] ^= 1
	if ReplayExtended(raw, request) == nil {
		t.Fatal("one caller's mutable bytes served as valid state")
	}
	if ReplayExtended(mustBuildIndex(t, corpus.request), request) == nil {
		t.Fatal("v1 output was accepted for a v2 input")
	}
	crossProfile := request
	crossProfile.HTTP = crossProfile.Event
	if out, reuse, err := RefreshExtended(previous, crossProfile); err == nil || out != nil || reuse != (Reuse{}) {
		t.Fatal("conflated contract paths could be re-used")
	}
	raw = bytes.Clone(request.GoFiles[0].Content)
	request.GoFiles[0].Content[0] ^= 1
	if out, reuse, err := RefreshExtended(previous, request); err == nil || out != nil || reuse != (Reuse{}) {
		t.Fatal("changed caller input was rescued by previous cached bytes")
	}
	copy(request.GoFiles[0].Content, raw)
	_, reuse := verifyColdParity(t, previous, request)
	if reuse != (Reuse{Go: true, SQLite: true, Event: true, HTTP: true}) {
		t.Fatal("restored exact request did not reuse every lexical profile")
	}
}

func extendedCorpus(t *testing.T) (alignedFixture, ExtendedRequest) {
	t.Helper()
	corpus := newAlignedFixture(t)
	event := addDriftContract(t, corpus.root, "docs/contracts/forge-prompt-accepted-audit-v1.schema.json")
	http := addDriftContract(t, corpus.root, "docs/contracts/fixtures/openapi-taskd-contract-source.json")
	request := ExtendedRequest{
		ProjectProduction: captureDriftSnapshot(t, corpus, alignedProject, alignedRun),
		GoProduction:      corpus.request.GoProduction, GoFiles: corpus.request.GoFiles,
		SQLitePath: corpus.request.SQLitePath, SQLiteConstant: corpus.request.SQLiteConstant,
		SQLiteSource: corpus.request.SQLiteSource, Event: event, HTTP: http,
	}
	return corpus, request
}

func buildExtendedFixture(t *testing.T, request ExtendedRequest) *ExtendedProjection {
	t.Helper()
	output, err := BuildExtended(request)
	if err != nil {
		t.Fatal(err)
	}
	return output
}

func verifyColdParity(t *testing.T, previous *ExtendedProjection, request ExtendedRequest) (*ExtendedProjection, Reuse) {
	t.Helper()
	warm, reuse, err := RefreshExtended(previous, request)
	if err != nil {
		t.Fatal(err)
	}
	cold := buildExtendedFixture(t, request)
	if !bytes.Equal(warm.JSON(), cold.JSON()) || ReplayExtended(warm.JSON(), request) != nil {
		t.Fatal("incremental source index differs byte for byte from independent cold replay")
	}
	var view indexWire
	if err := json.Unmarshal(warm.JSON(), &view); err != nil || view.APIVersion != extendedAPI ||
		len(view.Attachments) != 4 || len(view.IndexSHA256) != 64 ||
		view.CrossSurfaceDependencies != "unknown" || view.Atomic {
		t.Fatalf("index lost v2 domain/profile separation or claimed unobserved dependencies: %v", err)
	}
	return warm, reuse
}
