//go:build unix

package golexicalhttp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"forgeos/forge-core/internal/gopackagedependencyobservationproducer"
)

const (
	compositeGoldenPath      = "../../../docs/contracts/fixtures/go-lexical-http-composed-view-v1.json"
	compositeGoldenAPI       = "forgeos.governance.go-lexical-http-composed-view-fixture/v1"
	compositeGoldenSemantics = "frozen-go-taskd-regression-fixture-not-live-or-current"
	compositeGoldenModule    = "examples/go-taskd"
	compositeGoldenProject   = "taskd-example"
	compositeGoldenEpochMS   = 1577934245000 // 2020-01-02T03:04:05Z, synthetic fixture timestamp.
)

type compositeGolden struct {
	APIVersion                      string                      `json:"api_version"`
	ExpectedCompositeBase64URL      string                      `json:"expected_composite_base64url"`
	FixtureSemantics                string                      `json:"fixture_semantics"`
	GoDependencyProductionBase64URL string                      `json:"go_dependency_production_base64url"`
	ProjectID                       string                      `json:"project_id"`
	SelectedFiles                   []compositeGoldenSourceFile `json:"selected_files"`
}

type compositeGoldenSourceFile struct {
	ContentBase64URL string `json:"content_base64url"`
	Path             string `json:"path"`
}

func TestCompositeGoldenReplay(t *testing.T) {
	fixture := readCompositeGolden(t)
	expected, production, files := fixture.preimages(t)
	composed, err := ReplayComposite(expected, production.ProductionJSON(), files, fixture.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	actual, err := composed.JSON()
	if err != nil || !bytes.Equal(expected, actual) {
		t.Fatalf("replayed composite differs from the frozen wire bytes: %v", err)
	}
	checkTaskdBase(t, composed.viewCopy(), production)
	trace, err := TraceComposite(composed, patchQuery())
	if err != nil || trace.Status != "lexical_paths_observed" || trace.Route == nil ||
		len(trace.Paths) != 6 || len(trace.TestReferences) != 2 {
		t.Fatalf("frozen go-taskd trace did not reconstruct the expected lexical paths: %v", err)
	}
	checkConnectedPaths(t, trace)
}

func TestCompositeGoldenPreimagesMatchFrozenADR0053(t *testing.T) {
	fixture := readCompositeGolden(t)
	_, production, files := fixture.preimages(t)
	value := production.Package()
	observation := value.GraphObservation
	if observation.ObservedAtUnixMS != compositeGoldenEpochMS ||
		observation.Producer.RunID != "go-lexical-http-composed-fixture" {
		t.Fatal("golden ADR-0053 production did not identify its synthetic capture")
	}
	if value.ParametersManifest.ModuleDirectory != compositeGoldenModule ||
		observation.Module.ModulePath != "example/taskd" ||
		observation.Coverage.RegularGoFilesSelected != int64(len(files)-1) ||
		len(files) != len(value.SourceManifest.Entries) ||
		!slices.ContainsFunc(files, func(file SourceFile) bool { return file.Path == compositeGoldenModule+"/go.mod" }) {
		t.Fatal("golden fixture must contain one selected go.mod and every selected Go file")
	}
	for i, file := range files {
		entry := value.SourceManifest.Entries[i]
		sum := sha256.Sum256(file.Content)
		if file.Path != entry.Path || int64(len(file.Content)) != entry.Bytes ||
			entry.ContentSHA256 == nil || *entry.ContentSHA256 != hex.EncodeToString(sum[:]) {
			t.Fatalf("golden source differs from its frozen ADR-0053 manifest at %s", file.Path)
		}
	}
}

func TestCompositeGoldenRejectsDetachedInputs(t *testing.T) {
	fixture := readCompositeGolden(t)
	expected, production, files := fixture.preimages(t)
	assertRejected := func(label string, wire, input []byte, source []SourceFile, projectID string) {
		t.Helper()
		got, err := ReplayComposite(wire, input, source, projectID)
		if got != nil || err == nil {
			t.Errorf("replay accepted %s", label)
		}
	}
	mutated := slices.Clone(files)
	last := &mutated[len(mutated)-1]
	last.Content = bytes.Clone(last.Content)
	last.Content[len(last.Content)-1] ^= 1
	input := production.ProductionJSON()
	assertRejected("a same-length byte change", expected, input, mutated, fixture.ProjectID)
	assertRejected("a missing selected preimage", expected, input, files[:len(files)-1], fixture.ProjectID)
	assertRejected("a bare graph observation", expected, production.GraphObservationJSON(), files, fixture.ProjectID)
	assertRejected("a different project", expected, input, files, "different-fixture-project")
	assertRejected("noncanonical expected JSON", append(bytes.Clone(expected), '\n'), input, files, fixture.ProjectID)
}

func readCompositeGolden(t *testing.T) compositeGolden {
	t.Helper()
	raw, err := os.ReadFile(compositeGoldenPath)
	if err != nil {
		t.Fatal(err)
	}
	var fixture compositeGolden
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(fixture)
	if err != nil || !bytes.Equal(raw, encoded) || fixture.APIVersion != compositeGoldenAPI ||
		fixture.FixtureSemantics != compositeGoldenSemantics || fixture.ProjectID != compositeGoldenProject {
		t.Fatal("composite fixture must have the exact canonical regression-fixture envelope")
	}
	return fixture
}

func (fixture compositeGolden) preimages(t *testing.T) ([]byte, *gopackagedependencyobservationproducer.Production, []SourceFile) {
	t.Helper()
	production, err := gopackagedependencyobservationproducer.DecodeProduction(
		decodeCompositeGoldenBase64URL(t, "ADR-0053 production", fixture.GoDependencyProductionBase64URL),
	)
	if err != nil {
		t.Fatal(err)
	}
	files := make([]SourceFile, len(fixture.SelectedFiles))
	if len(files) < 2 {
		t.Fatal("missing fixture source preimages")
	}
	for i, file := range fixture.SelectedFiles {
		if i > 0 && fixture.SelectedFiles[i-1].Path >= file.Path {
			t.Fatal("fixture source paths are not in strict order")
		}
		files[i] = SourceFile{Path: file.Path, Content: decodeCompositeGoldenBase64URL(t, file.Path, file.ContentBase64URL)}
	}
	return decodeCompositeGoldenBase64URL(t, "composite", fixture.ExpectedCompositeBase64URL), production, files
}

func decodeCompositeGoldenBase64URL(t *testing.T, label, encoded string) []byte {
	t.Helper()
	raw, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil || base64.RawURLEncoding.EncodeToString(raw) != encoded {
		t.Fatalf("%s must use unpadded, canonical Base64URL", label)
	}
	return raw
}

// Generate explicitly with FORGE_WRITE_COMPOSITE_FIXTURE=/absolute/new/path
// go test ./internal/golexicalhttp -run '^TestGenerateCompositeGolden$' -count=1.
// Ordinary tests never write or recapture this historical fixture.
func TestGenerateCompositeGolden(t *testing.T) {
	destination := os.Getenv("FORGE_WRITE_COMPOSITE_FIXTURE")
	if destination == "" {
		t.Skip("fixture generation is explicitly opt-in")
	}
	if !filepath.IsAbs(destination) || filepath.Clean(destination) != destination {
		t.Fatal("fixture destination must be a clean absolute path to a new file")
	}
	production, files := captureCompositeGolden(t)
	source, err := Bind(production, files)
	if err != nil {
		t.Fatal(err)
	}
	projection, err := Extract(source, compositeGoldenProject)
	if err != nil {
		t.Fatal(err)
	}
	composed, err := Compose(projection)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := composed.JSON()
	if err != nil {
		t.Fatal(err)
	}
	fixture := compositeGolden{
		APIVersion: compositeGoldenAPI, FixtureSemantics: compositeGoldenSemantics, ProjectID: compositeGoldenProject,
		ExpectedCompositeBase64URL:      base64.RawURLEncoding.EncodeToString(expected),
		GoDependencyProductionBase64URL: base64.RawURLEncoding.EncodeToString(production),
		SelectedFiles:                   make([]compositeGoldenSourceFile, len(files)),
	}
	for i, file := range files {
		fixture.SelectedFiles[i] = compositeGoldenSourceFile{Path: file.Path, ContentBase64URL: base64.RawURLEncoding.EncodeToString(file.Content)}
	}
	writeCompositeGolden(t, destination, fixture)
}

func captureCompositeGolden(t *testing.T) ([]byte, []SourceFile) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for path, content := range taskdSourceMaterial(t, compositeGoldenModule) {
		file := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitCompositeGolden(t, root, "init", "-q", "--object-format=sha1")
	gitCompositeGolden(t, root, "add", "--", ".")
	gitCompositeGolden(t, root, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
		"commit", "-qm", "go-taskd lexical composition fixture")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	production, selected, err := gopackagedependencyobservationproducer.ProduceWithSelectedSource(
		ctx, root, compositeGoldenModule, "go-lexical-http-composed-fixture",
	)
	if err != nil {
		t.Fatal(err)
	}
	value := production.Package()
	// Only this expressly synthetic test artifact normalizes its capture clock.
	value.GraphObservation.ObservedAtUnixMS = compositeGoldenEpochMS
	canonical, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	files := make([]SourceFile, len(selected))
	for i, file := range selected {
		files[i] = SourceFile{Path: file.Path, Content: file.Content}
	}
	return canonical, files
}

func gitCompositeGolden(t *testing.T, root string, args ...string) {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", root, "-c", "core.autocrlf=false"}, args...)...)
	command.Env = []string{
		"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_DATE=2020-01-02T03:04:05Z", "GIT_COMMITTER_DATE=2020-01-02T03:04:05Z",
	}
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("fixture git %q failed: %v: %s", args, err, output)
	}
}

func writeCompositeGolden(t *testing.T, destination string, fixture compositeGolden) {
	t.Helper()
	encoded, err := json.Marshal(fixture)
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := file.Write(encoded)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatalf("write composite golden: %v; close: %v", writeErr, closeErr)
	}
}
