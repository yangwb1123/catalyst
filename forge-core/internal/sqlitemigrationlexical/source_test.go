package sqlitemigrationlexical

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"forgeos/forge-core/internal/projectsnapshot"
)

func TestExactSelectedADR0070File(t *testing.T) {
	path := "data/migration.rs"
	raw := []byte(`const MIGRATION: &str = "CREATE TABLE t (id TEXT);";`)
	production := captureFixture(t, path, raw)
	source, err := bindFile(production, raw, path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	if source.projectID != "example-data" || source.runID != "migration-fixture" ||
		source.proof.Path != path || source.proof.ContentSHA256 != hex.EncodeToString(sum[:]) ||
		len(source.proof.EntrySHA256) != 64 || len(source.proof.PathSHA256) != 64 ||
		len(source.proof.EnvelopeSHA256) != 64 || len(source.proof.SnapshotSHA256) != 64 ||
		len(source.proof.ManifestSHA256) != 64 {
		t.Fatalf("source proof failed to bind the captured entry: %+v", source.proof)
	}
	content := bytes.Clone(raw)
	raw[0] ^= 1
	if !bytes.Equal(source.raw, content) {
		t.Fatal("selected source aliases caller bytes")
	}
	for _, tc := range []struct {
		production, raw []byte
		path            string
	}{
		{production, raw, path}, {production, content, "migration.rs"},
		{production, content, "data/absent.rs"}, {production, content, "secrets/excluded.rs"},
		{append(bytes.Clone(production), '\n'), content, path},
	} {
		if bound, err := bindFile(tc.production, tc.raw, tc.path); err == nil || bound.raw != nil {
			t.Fatalf("unsupported exact source for %q returned a bound file", tc.path)
		}
	}
}

func captureFixture(t *testing.T, path string, raw []byte) []byte {
	t.Helper()
	return captureFixtureAtRun(t, path, raw, "migration-fixture")
}

func captureFixtureAtRun(t *testing.T, path string, raw []byte, runID string) []byte {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for _, name := range []string{path, "data/absent.rs", "secrets/excluded.rs"} {
		full := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runFixtureGit(t, git, root, "init", "-q", "--object-format=sha1")
	runFixtureGit(t, git, root, "add", "--", path, "data/absent.rs", "secrets/excluded.rs")
	runFixtureGit(t, git, root, "-c", "user.name=Fixture", "-c", "user.email=f@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-qm", "synthetic source")
	if err := os.Remove(filepath.Join(root, "data", "absent.rs")); err != nil {
		t.Fatal(err)
	}
	value, err := projectsnapshot.Capture(context.Background(), root,
		[]string{"PATH=" + filepath.Dir(git)}, "example-data", runID)
	if err != nil {
		t.Fatal(err)
	}
	return value.JSON()
}

func runFixtureGit(t *testing.T, git, root string, args ...string) {
	t.Helper()
	command := exec.Command(git, append([]string{"-C", root}, args...)...)
	command.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_AUTHOR_DATE=2020-01-02T03:04:05Z", "GIT_COMMITTER_DATE=2020-01-02T03:04:05Z")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("synthetic Git fixture: %v: %s", err, output)
	}
}
