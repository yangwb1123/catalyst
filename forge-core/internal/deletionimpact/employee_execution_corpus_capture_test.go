package deletionimpact

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"testing"

	"forgeos/forge-core/internal/gitworktreesource"
	"forgeos/forge-core/internal/projectsnapshot"
)

type employeeObservedSource struct {
	revision              string
	treeSHA256            string
	projectManifestSHA256 string
	projectEnvelopeSHA256 string
	projectJSON           []byte
	tree                  gitworktreesource.Snapshot
}

func (source employeeObservedSource) sameStableSource(other employeeObservedSource) bool {
	return source.revision == other.revision && source.treeSHA256 == other.treeSHA256 &&
		source.projectManifestSHA256 == other.projectManifestSHA256 &&
		gitworktreesource.SameCapturedRoot(source.tree, other.tree)
}

func (corpus employeeObservedCorpus) capture(t *testing.T) employeeObservedSource {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), employeeFixtureTimeout)
	defer cancel()
	environment := []string{"PATH=" + os.Getenv("PATH")}
	tree, err := gitworktreesource.Capture(ctx, corpus.root, environment)
	if err != nil {
		t.Fatalf("capture employee execution Git source tree: %v", err)
	}
	project, err := projectsnapshot.Capture(ctx, corpus.root, environment, linkedEmployeeProject, "synthetic-employee-observed-execution")
	if err != nil {
		t.Fatalf("capture employee execution project snapshot: %v", err)
	}
	envelope := project.Envelope()
	manifest := envelope.Snapshot.SourceManifest
	if err := matchEmployeeObservedManifests(corpus.files, tree.Manifest, manifest); err != nil {
		t.Fatal(err)
	}
	return employeeObservedSource{
		revision: tree.Manifest.SourceRevision, treeSHA256: tree.SHA256,
		projectManifestSHA256: manifest.SourceManifestSHA256,
		projectEnvelopeSHA256: envelope.EnvelopeSHA256, projectJSON: project.JSON(), tree: tree,
	}
}

func matchEmployeeObservedManifests(files map[string]employeeObservedFile, tree gitworktreesource.SourceManifest, project projectsnapshot.SourceManifest) error {
	if tree.SourceRevision != project.SourceRevision || len(tree.Entries) != len(files) || len(project.Entries) != len(files) ||
		len(project.Excluded) != 0 || project.IgnoredPathCount != 0 || project.UniverseCount != int64(len(files)) {
		return fmt.Errorf("employee execution source inventories disagree with the exact corpus or revision")
	}
	for _, entry := range tree.Entries {
		if !matchesEmployeeObservedFile(files, entry.Path, entry.Kind, entry.Tracking, entry.Bytes,
			entry.ContentSHA256, entry.IndexMode, entry.Executable) {
			return fmt.Errorf("employee command source differs from corpus file %q", entry.Path)
		}
	}
	for _, entry := range project.Entries {
		if !matchesEmployeeObservedFile(files, entry.Path, entry.Kind, entry.Tracking, entry.Bytes,
			entry.ContentSHA256, entry.IndexMode, entry.Executable) {
			return fmt.Errorf("employee ADR-0070 source differs from corpus file %q", entry.Path)
		}
	}
	return nil
}

func matchesEmployeeObservedFile(files map[string]employeeObservedFile, path, kind, tracking string, length int64,
	digest, mode *string, executable *bool) bool {
	file, ok := files[path]
	return ok && kind == "regular" && tracking == "tracked" && length == file.bytes &&
		digest != nil && *digest == file.digest && mode != nil && *mode == "100644" && executable != nil && !*executable
}

func TestEmployeeObservedCorpusCapturesExactSourceTwice(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("native ADR-0070 source capture requires Linux")
	}
	corpus := prepareEmployeeObservedCorpus(t)
	before, after := corpus.capture(t), corpus.capture(t)
	if !before.sameStableSource(after) || before.revision == "" || before.treeSHA256 == "" ||
		before.projectManifestSHA256 == "" || before.projectEnvelopeSHA256 == "" || after.projectEnvelopeSHA256 == "" {
		t.Fatal("independent endpoints did not prove a stable temporary source corpus")
	}
	for _, path := range []string{linkedEmployeeRouter, linkedEmployeeStore, linkedEmployeeSchema,
		observedEmployeeRuntime + "/retention.go", observedEmployeePackage + "/retention_test.go",
		"forge-core/internal/controlstore/open_linux.go", "forge-core/go.sum"} {
		if _, ok := corpus.files[path]; !ok {
			t.Errorf("required employee execution preimage absent: %s", path)
		}
	}
	project, err := projectsnapshot.Decode(before.projectJSON)
	if err != nil {
		t.Fatal(err)
	}
	manifest := project.Envelope().Snapshot.SourceManifest
	changed := gitworktreesource.CloneManifest(after.tree.Manifest)
	wrong := rawDigest([]byte("not the selected source bytes"))
	changed.Entries[0].ContentSHA256 = &wrong
	if err := matchEmployeeObservedManifests(corpus.files, changed, manifest); err == nil {
		t.Fatal("an equal-length command-capture entry with changed content was accepted")
	}
}
