//go:build linux

package releaseworkflowlexical

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"forgeos/forge-core/internal/projectsnapshot"
)

func TestProjectExactCaptureReplayAndRetainsUnknownDelivery(t *testing.T) {
	raw := checkedInWorkflow(t)
	production := captureFixture(t, WorkflowPath, raw, false)
	actual, err := Project(production, raw)
	if err != nil {
		t.Fatal(err)
	}
	var result projectionWire
	if err := json.Unmarshal(actual, &result); err != nil {
		t.Fatal(err)
	}
	checkEvidence(t, result, production, raw)
	if err := Replay(actual, production, raw); err != nil {
		t.Fatal(err)
	}
	forged := result
	forged.DeploymentStatus, forged.ApprovalStatus, forged.OutputExistenceStatus = "observed", "approved", "existing"
	claimed, err := seal(forged)
	if err != nil {
		t.Fatal(err)
	}
	if Replay(claimed, production, raw) == nil || Replay(append(bytes.Clone(actual), '\n'), production, raw) == nil {
		t.Fatal("replay accepted a newly sealed false claim or noncanonical bytes")
	}
}

func checkEvidence(t *testing.T, result projectionWire, production, raw []byte) {
	t.Helper()
	project, err := projectsnapshot.Decode(production)
	if err != nil {
		t.Fatal(err)
	}
	envelope := project.Envelope()
	entry := envelope.Snapshot.SourceManifest.Entries[0]
	if result.Source != (sourceEvidence{
		Bytes: entry.Bytes, ContentSHA256: rawDigest(raw), EntrySHA256: entry.EntrySHA256,
		EnvelopeSHA256: envelope.EnvelopeSHA256, ManifestSHA256: envelope.Snapshot.SourceManifestSHA256,
		Path: WorkflowPath, PathSHA256: entry.PathSHA256, SnapshotSHA256: envelope.Snapshot.SnapshotSHA256,
	}) || result.ProjectID != envelope.Snapshot.ProjectID || result.RunID != envelope.Snapshot.RunID {
		t.Fatal("projection lost its exact source binding")
	}
	if result.Atomic || result.ReleaseWorkflowCoverage != "partial" ||
		result.DeploymentEnvironmentCoverage != "not_observed" ||
		result.ApprovalStatus != "not_observed" || result.DeploymentStatus != "not_observed" ||
		result.ExternalApplicationStatus != "not_observed" || result.OutputExistenceStatus != "not_observed" ||
		result.FreshnessStatus != "unknown" || result.SystemKnowledgeStatus != "unknown" {
		t.Fatal("planning declarations were elevated into runtime evidence")
	}
}

func TestProjectRejectsCaptureDriftAliasesAbsentAndWrongShape(t *testing.T) {
	raw := checkedInWorkflow(t)
	valid := captureFixture(t, WorkflowPath, raw, false)
	alias := captureFixture(t, "copy/deploy.yml", raw, false)
	absent := captureFixture(t, WorkflowPath, raw, true)
	ci := readRepositorySource(t, ".github/workflows/forge.yml")
	wrongShape := captureFixture(t, WorkflowPath, ci, false)
	sameSize := bytes.Clone(raw)
	sameSize[0] = '!'
	for _, in := range []struct{ capture, source []byte }{
		{valid, sameSize},
		{alias, raw},
		{absent, raw},
		{wrongShape, ci},
		{append(bytes.Clone(valid), '\n'), raw},
	} {
		if out, err := Project(in.capture, in.source); err == nil || out != nil {
			t.Fatal("non-exact or unsupported source produced a projection")
		}
	}
}

func captureFixture(t *testing.T, path string, raw []byte, absent bool) []byte {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	file := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	runFixtureGit(t, root, git, "init", "-q", "--object-format=sha1")
	runFixtureGit(t, root, git, "add", "--", path)
	runFixtureGit(t, root, git, "-c", "user.name=Fixture", "-c", "user.email=f@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-qm", "synthetic deploy workflow source capture")
	if absent {
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	project, err := projectsnapshot.Capture(ctx, root, []string{"PATH=" + filepath.Dir(git)},
		"release-planning-fixture", "planning-capture")
	if err != nil {
		t.Fatal(err)
	}
	return project.JSON()
}

func runFixtureGit(t *testing.T, root, git string, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, git, append([]string{"-C", root}, args...)...)
	command.Env = []string{"PATH=" + filepath.Dir(git), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_DATE=2020-01-02T03:04:05Z", "GIT_COMMITTER_DATE=2020-01-02T03:04:05Z"}
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("synthetic capture git %q: %v: %s", args, err, output)
	}
}
