//go:build unix

package sourcealignedindex

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/gopackagedependencyobservationproducer"
	"forgeos/forge-core/internal/projectsnapshot"
	"forgeos/forge-core/internal/sqlitemigrationlexical"
)

const (
	alignedModule   = "examples/go-taskd"
	alignedSQLite   = "forge-runtime/crates/infrastructure/src/sqlite_hub/schema_v9_sql.rs"
	alignedConstant = "MIGRATE_V8_TO_V9_SQL"
	alignedProject  = "taskd-data-fixture"
	alignedRun      = "source-aligned-index-fixture"
	alignedClockMS  = 1577934245000 // 2020-01-02T03:04:05Z; synthetic test capture only.
)

type alignedFixture struct {
	root, git string
	request   Request
}

func newAlignedFixture(t *testing.T) alignedFixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	fixture := alignedFixture{root: root, git: git}
	raw := copyAlignedCorpus(t, root)
	fixture.runGit(t, "init", "-q", "--object-format=sha1")
	fixture.runGit(t, "add", "--", ".")
	fixture.runGit(t, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-qm", "synthetic shared source fixture")
	fixture.request = Request{SQLitePath: alignedSQLite, SQLiteConstant: alignedConstant, SQLiteSource: raw}
	fixture.request.GoProduction, fixture.request.GoFiles = fixture.captureGo(t)
	fixture.request.GoView = fixture.projectGo(t)
	fixture.request = fixture.recaptureProject(t, alignedRun)
	return fixture
}

func copyAlignedCorpus(t *testing.T, destination string) []byte {
	t.Helper()
	source := os.DirFS(filepath.Join("..", "..", ".."))
	err := fs.WalkDir(source, alignedModule, func(path string, item fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !item.Type().IsRegular() || path != alignedModule+"/go.mod" && !strings.HasSuffix(path, ".go") {
			return nil
		}
		raw, err := fs.ReadFile(source, path)
		if err == nil {
			writeAlignedSource(t, destination, path, raw)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := fs.ReadFile(source, alignedSQLite)
	if err != nil {
		t.Fatal(err)
	}
	writeAlignedSource(t, destination, alignedSQLite, raw)
	return raw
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

func (fixture alignedFixture) runGit(t *testing.T, args ...string) string {
	t.Helper()
	command := exec.Command(fixture.git, append([]string{"-C", fixture.root, "-c", "core.autocrlf=false"}, args...)...)
	command.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_DATE=2020-01-02T03:04:05Z", "GIT_COMMITTER_DATE=2020-01-02T03:04:05Z"}
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("temporary fixture Git %q: %v: %s", args, err, output)
	}
	return strings.TrimSpace(string(output))
}

func (fixture alignedFixture) captureGo(t *testing.T) ([]byte, []golexicalhttp.SourceFile) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	actual, preimages, err := gopackagedependencyobservationproducer.ProduceWithSelectedSource(
		ctx, fixture.root, alignedModule, alignedRun)
	if err != nil {
		t.Fatal(err)
	}
	production := actual.Package()
	production.GraphObservation.ObservedAtUnixMS = alignedClockMS
	canonical, err := json.Marshal(production)
	if err != nil {
		t.Fatal(err)
	}
	files := make([]golexicalhttp.SourceFile, len(preimages))
	for i, file := range preimages {
		files[i] = golexicalhttp.SourceFile{Path: file.Path, Content: file.Content}
	}
	return canonical, files
}

func (fixture alignedFixture) projectGo(t *testing.T) []byte {
	t.Helper()
	source, err := golexicalhttp.Bind(fixture.request.GoProduction, fixture.request.GoFiles)
	if err != nil {
		t.Fatal(err)
	}
	projection, err := golexicalhttp.Extract(source, alignedProject)
	if err != nil {
		t.Fatal(err)
	}
	view, err := golexicalhttp.Compose(projection)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := view.JSON()
	if err != nil {
		t.Fatal(err)
	}
	return wire
}

func (fixture alignedFixture) recaptureProject(t *testing.T, run string) Request {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	current, err := projectsnapshot.Capture(ctx, fixture.root,
		[]string{"PATH=" + filepath.Dir(fixture.git)}, alignedProject, run)
	if err != nil {
		t.Fatal(err)
	}
	request := fixture.request
	request.ProjectProduction = current.JSON()
	view, err := sqlitemigrationlexical.Project(request.ProjectProduction,
		request.SQLiteSource, request.SQLitePath, request.SQLiteConstant)
	if err != nil {
		t.Fatal(err)
	}
	request.SQLiteView = view.JSON()
	return request
}
