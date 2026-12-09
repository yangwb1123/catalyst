//go:build unix

package adrreferenceindex

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"forgeos/forge-core/internal/projectsnapshot"
	"forgeos/forge-core/internal/sourcealignedindex"
)

const (
	alignedProject = "taskd-data-fixture"
	alignedRun     = "source-aligned-index-fixture"
)

type adrIndexLiveFixture struct {
	root string
	git  string
}

func newADRIndexLiveFixture(t *testing.T, base sourcealignedindex.ExtendedRequest) adrIndexLiveFixture {
	t.Helper()
	spine := fixtureSpine(t, base.ProjectProduction)
	if spine.Snapshot.ProjectID != alignedProject || spine.Snapshot.RunID != alignedRun {
		t.Fatal("pinned v2 fixture changed the declared project or run")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range base.GoFiles {
		writeAlignedSource(t, root, file.Path, file.Content)
	}
	writeAlignedSource(t, root, base.SQLitePath, base.SQLiteSource)
	writeAlignedSource(t, root, base.Event.Path, base.Event.Source)
	writeAlignedSource(t, root, base.HTTP.Path, base.HTTP.Source)
	fixture := adrIndexLiveFixture{root: root, git: git}
	fixture.runGit(t, "init", "-q", "--object-format=sha1")
	return fixture
}

func (f adrIndexLiveFixture) gitCommit(t *testing.T) {
	t.Helper()
	f.runGit(t, "add", "--", ".")
	f.runGit(t, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
		"-c", "commit.gpgsign=false", "-c", "core.hooksPath="+os.DevNull, "commit", "-qm", "synthetic shared source fixture")
}

func (f adrIndexLiveFixture) runGit(t *testing.T, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, f.git, append([]string{"-C", f.root, "-c", "core.autocrlf=false"}, args...)...)
	command.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_DATE=2020-01-02T03:04:05Z", "GIT_COMMITTER_DATE=2020-01-02T03:04:05Z"}
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("temporary ADR fixture Git %q: %v: %s", args, err, output)
	}
}

func writeAlignedSource(t *testing.T, root, path string, raw []byte) {
	t.Helper()
	location := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(location), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(location, raw, 0o644); err != nil {
		t.Fatal(err)
	}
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

func captureDriftSnapshot(t *testing.T, corpus adrIndexLiveFixture, projectID, runID string) []byte {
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

func fixtureSpine(t *testing.T, raw []byte) projectsnapshot.Envelope {
	t.Helper()
	capture, err := projectsnapshot.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	return capture.Envelope()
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

func jsonFields(t *testing.T, fields map[string]json.RawMessage) []byte {
	t.Helper()
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(fields); err != nil {
		t.Fatal(err)
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte{'\n'})
}

func digestBytes(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
