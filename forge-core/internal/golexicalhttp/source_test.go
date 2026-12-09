//go:build unix

package golexicalhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"forgeos/forge-core/internal/gopackagedependencyobservationproducer"
	"forgeos/forge-core/internal/gopackagegraph"
)

func TestBindActualTaskdSource(t *testing.T) {
	const moduleDirectory = "examples/go-taskd"
	material := taskdSourceMaterial(t, moduleDirectory)
	production := captureBindFixture(t, moduleDirectory, material)
	inputs := sortedSourceMaterial(material)
	source, err := Bind(production.ProductionJSON(), inputs)
	if err != nil {
		t.Fatal(err)
	}
	if source.selectedModuleDirectory() != moduleDirectory || source.selectedModulePath() != "example/taskd" ||
		source.selectedProductionSHA256() != production.SHA256() || source.hasObservationDiagnostics() {
		t.Fatal("unexpected bound source identity or diagnostics")
	}
	files := source.goSourceFiles()
	if len(files) != len(inputs)-1 {
		t.Fatalf("got %d Go files from %d total inputs", len(files), len(inputs))
	}
	for _, file := range files {
		want, present := material[file.Path]
		if !present || !strings.HasSuffix(file.Path, ".go") || !bytes.Equal(want, file.Content) {
			t.Fatalf("incorrect bound taskd source: %s", file.Path)
		}
	}
	assertMaterialDetached(t, source, inputs, files)
}

func TestBindRejectsInexactMaterial(t *testing.T) {
	material := map[string][]byte{
		"go.mod":        []byte("module example.com/exact\n"),
		"main.go":       []byte("package exact\n"),
		"nested/go.mod": []byte("module example.com/nested\n"),
		"nested/run.go": []byte("package nested\n"),
	}
	production := captureBindFixture(t, ".", material)
	inputs := []SourceFile{
		{Path: "go.mod", Content: material["go.mod"]},
		{Path: "main.go", Content: material["main.go"]},
	}
	source, err := Bind(production.ProductionJSON(), inputs)
	if err != nil || source.selectedModuleDirectory() != "." {
		t.Fatalf("canonical root or nested exclusion did not bind: %v", err)
	}
	cases := map[string][]SourceFile{
		"missing":          inputs[1:],
		"duplicate":        {inputs[0], inputs[0]},
		"unsorted":         {inputs[1], inputs[0]},
		"aliased path":     {inputs[0], {Path: "./main.go", Content: inputs[1].Content}},
		"nested module":    append(slices.Clone(inputs), SourceFile{Path: "nested/run.go", Content: material["nested/run.go"]}),
		"wrong size":       {inputs[0], {Path: "main.go", Content: inputs[1].Content[:1]}},
		"wrong digest":     {inputs[0], {Path: "main.go", Content: []byte("package wrong\n")}},
		"wrong mod digest": {{Path: "go.mod", Content: []byte("module example.com/wrong\n")}, inputs[1]},
	}
	for name, candidate := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Bind(production.ProductionJSON(), candidate); err == nil {
				t.Fatal("invalid source set accepted")
			}
		})
	}
	if _, err := Bind(production.GraphObservationJSON(), inputs); err == nil {
		t.Fatal("a bare observation cannot stand in for a complete production")
	}
}

func TestBindRejectsStructurallyValidObservationThatBytesDoNotReproduce(t *testing.T) {
	material := map[string][]byte{
		"go.mod":  []byte("module example.com/real\n"),
		"main.go": []byte("package real\n"),
	}
	production := captureBindFixture(t, ".", material)
	alternate := production.Package()
	otherModule := "example.com/claimed"
	alternate.GraphObservation.Module.ModulePath = otherModule
	alternate.GraphObservation.Packages[0].ImportPath = &otherModule
	canonical, err := json.Marshal(alternate)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gopackagedependencyobservationproducer.DecodeProduction(canonical); err != nil {
		t.Fatalf("test requires structurally valid upstream claims: %v", err)
	}
	if _, err := Bind(canonical, sortedSourceMaterial(material)); err == nil ||
		!strings.Contains(err.Error(), "differs from exact byte reconstruction") {
		t.Fatalf("expected full source reconstruction failure, got %v", err)
	}
}

func TestBindKeepsReadableObservationDiagnosticExplicit(t *testing.T) {
	material := map[string][]byte{
		"go.mod":    []byte("module example.com/gapped\n"),
		"broken.go": []byte("package broken\nimport (\n"),
	}
	production := captureBindFixture(t, ".", material)
	source, err := Bind(production.ProductionJSON(), sortedSourceMaterial(material))
	if err != nil {
		t.Fatal(err)
	}
	if !source.hasObservationDiagnostics() || len(source.goSourceFiles()) != 1 {
		t.Fatal("readable diagnostic source or gap marker was hidden")
	}
}

func TestBindRejectsUnreadableSelectedOversizedSources(t *testing.T) {
	goMod := []byte("module example.com/bounded\n")
	large := bytes.Repeat([]byte{' '}, int(gopackagegraph.ReadLimits().GoFileBytes)+1)
	production := captureBindFixture(t, ".", map[string][]byte{
		"go.mod": goMod,
		"big.go": large,
	})
	if diagnostics := production.Package().GraphObservation.Diagnostics; len(diagnostics) != 1 ||
		diagnostics[0].Code != "go_file_exceeds_parser_limit" {
		t.Fatalf("unexpected upstream diagnostics: %v", diagnostics)
	}
	if _, err := Bind(production.ProductionJSON(), []SourceFile{{Path: "go.mod", Content: goMod}}); err == nil ||
		!strings.Contains(err.Error(), "selected regular Go files exceed") {
		t.Fatalf("expected partial-preimage rejection, got %v", err)
	}
}

func TestBindRejectsOversizedSetBeforeDecoding(t *testing.T) {
	inputs := make([]SourceFile, gopackagegraph.ReadLimits().GoFiles+2)
	if _, err := Bind(nil, inputs); err == nil || !strings.Contains(err.Error(), "count") {
		t.Fatalf("expected file-count rejection, got %v", err)
	}
}

func assertMaterialDetached(t *testing.T, source *BoundSource, inputs, files []SourceFile) {
	t.Helper()
	path, recorded := files[0].Path, bytes.Clone(files[0].Content)
	for _, input := range inputs {
		if input.Path == path {
			input.Content[0] = '!'
		}
	}
	files[0].Path, files[0].Content[0] = "mutated", '?'
	roundtrip := source.goSourceFiles()[0]
	if roundtrip.Path != path || !bytes.Equal(roundtrip.Content, recorded) {
		t.Fatal("caller mutation escaped source ownership boundary")
	}
}

func taskdSourceMaterial(t *testing.T, moduleDirectory string) map[string][]byte {
	t.Helper()
	example := os.DirFS(filepath.Join("..", "..", "..", moduleDirectory))
	material := make(map[string][]byte)
	err := fs.WalkDir(example, ".", func(relative string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		if !entry.Type().IsRegular() || relative != "go.mod" && !strings.HasSuffix(relative, ".go") {
			return nil
		}
		content, err := fs.ReadFile(example, relative)
		if err != nil {
			return err
		}
		material[moduleDirectory+"/"+relative] = content
		return nil
	})
	if err != nil || len(material) < 2 {
		t.Fatalf("cannot read go-taskd source: %v", err)
	}
	return material
}

func sortedSourceMaterial(material map[string][]byte) []SourceFile {
	result := make([]SourceFile, 0, len(material))
	for relative, content := range material {
		result = append(result, SourceFile{Path: relative, Content: content})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Path < result[j].Path })
	return result
}

func captureBindFixture(
	t *testing.T, moduleDirectory string, material map[string][]byte,
) *gopackagedependencyobservationproducer.Production {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for relative, content := range material {
		path := filepath.Join(root, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitBindFixture(t, root, "init", "-q")
	gitBindFixture(t, root, "add", "--", ".")
	gitBindFixture(t, root, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
		"commit", "-qm", "fixture")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	production, err := gopackagedependencyobservationproducer.Produce(ctx, root, moduleDirectory, "bind-fixture")
	if err != nil {
		t.Fatal(err)
	}
	return production
}

func gitBindFixture(t *testing.T, root string, args ...string) {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", root}, args...)...)
	command.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + os.DevNull}
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("fixture git %q failed: %v: %s", args, err, output)
	}
}
