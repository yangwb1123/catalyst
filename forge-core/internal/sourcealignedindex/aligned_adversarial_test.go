//go:build unix

package sourcealignedindex

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/projectsnapshot"
)

func TestSourceAlignedRejectsDifferentDeclaredRun(t *testing.T) {
	corpus := newAlignedFixture(t)
	want := fixtureSpine(t, corpus.request.ProjectProduction).Snapshot
	foreign := corpus.recaptureProject(t, "different-alignment-run")
	actual := fixtureSpine(t, foreign.ProjectProduction).Snapshot
	if want.SourceManifestSHA256 != actual.SourceManifestSHA256 || want.RunID == actual.RunID {
		t.Fatal("test must retain the exact source manifest but change its declared run")
	}
	assertRejectedIndex(t, foreign, "run declaration")
}

func TestSourceAlignedSameHeadDoesNotProveEqualPreimages(t *testing.T) {
	corpus := newAlignedFixture(t)
	before := fixtureSpine(t, corpus.request.ProjectProduction)
	path := alignedModule + "/main.go"
	original := sourceByPath(t, corpus.request.GoFiles, path)
	changed := bytes.Clone(original)
	if len(changed) == 0 || changed[len(changed)-1] != '\n' {
		t.Fatal("fixture source must end in a newline for same-size mutation")
	}
	changed[len(changed)-1] = ' '
	writeAlignedSource(t, corpus.root, path, changed)
	different := corpus.recaptureProject(t, alignedRun)
	after := fixtureSpine(t, different.ProjectProduction)
	if before.Snapshot.SourceManifest.SourceRevision != after.Snapshot.SourceManifest.SourceRevision ||
		before.Snapshot.SourceManifestSHA256 == after.Snapshot.SourceManifestSHA256 ||
		len(original) != len(changed) || digestBytes(original) == digestBytes(changed) {
		t.Fatal("test must change only the worktree bytes, not their length or Git HEAD")
	}
	assertRejectedIndex(t, different, "exact regular spine entry")
}

func TestSourceAlignedDoesNotInferInventoryParityFromSpareGoFile(t *testing.T) {
	corpus := newAlignedFixture(t)
	extra := alignedModule + "/spare_unconsumed.go"
	writeAlignedSource(t, corpus.root, extra, []byte("package main\n"))
	spine := corpus.recaptureProject(t, alignedRun)
	installed := fixtureSpine(t, spine.ProjectProduction).Snapshot.SourceManifest.Entries
	if !slices.ContainsFunc(installed, func(row projectsnapshot.Entry) bool { return row.Path == extra }) {
		t.Fatal("spare eligible source is absent from the project capture")
	}
	_, recaptured := corpus.captureGo(t)
	if !slices.ContainsFunc(recaptured, func(file golexicalhttp.SourceFile) bool { return file.Path == extra }) {
		t.Fatal("spare source must intersect a later Go preimage selection")
	}
	// The original Go capture is independently replayable but lacks the new
	// source. Byte agreement over its inputs does not establish inventory parity.
	wire := mustBuildIndex(t, spine)
	observeIndex(t, wire, spine)
	if bytes.Contains(wire, []byte(extra)) {
		t.Fatal("index treated an unconsumed source as a matched Go preimage")
	}
}

func TestSourceAlignedRejectsIncompleteOrSwappedNativeArtifacts(t *testing.T) {
	corpus := newAlignedFixture(t)
	missing := corpus.request
	missing.GoFiles = missing.GoFiles[1:]
	assertRejectedIndex(t, missing, "Go view replay")
	swapped := corpus.request
	swapped.GoView = corpus.request.SQLiteView
	assertRejectedIndex(t, swapped, "Go view replay")
	swapped = corpus.request
	swapped.SQLiteView = corpus.request.GoView
	assertRejectedIndex(t, swapped, "SQLite declaration replay")
}

func TestSourceAlignedReplayRejectsForgedResealedExpectation(t *testing.T) {
	corpus := newAlignedFixture(t)
	wire := mustBuildIndex(t, corpus.request)
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(wire, &fields); err != nil {
		t.Fatal(err)
	}
	fields["inventory_parity"] = json.RawMessage(`"same_inventory"`)
	alternate := independentlySeal(t, fields)
	checkIndexSeal(t, alternate)
	if bytes.Equal(wire, alternate) || Replay(alternate, corpus.request) == nil {
		t.Fatal("a well-formed, re-sealed but invented expectation was trusted")
	}
	if Replay(append(bytes.Clone(wire), '\n'), corpus.request) == nil {
		t.Fatal("replay accepted a non-canonical source index")
	}
}

func sourceByPath(t *testing.T, files []golexicalhttp.SourceFile, path string) []byte {
	t.Helper()
	for _, file := range files {
		if file.Path == path {
			return file.Content
		}
	}
	t.Fatalf("Go fixture source is missing %q", path)
	return nil
}
