package deletionimpact

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"forgeos/forge-core/internal/datalifecycleplan"
	"forgeos/forge-core/internal/gitworktreesource"
	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/gopackagedependencyobservationproducer"
	"forgeos/forge-core/internal/sourcealignedindex"
	"forgeos/forge-core/internal/sourceevidence"
)

// Bind the authored declaration in the same full Git corpus that the fixed
// employee test will execute. Only the isolated corpus changes. Its source
// assessment is reconstructed independently of any observed process result.
func bindEmployeeAssessmentForExecution(t *testing.T, corpus employeeObservedCorpus) (employeeObservedSource, Request, []byte) {
	t.Helper()
	prior := corpus.capture(t)
	initial := employeeExecutionAssessmentRequest(t, corpus, prior)
	direct := traceLinkedEmployee(t, initial)
	router := slices.IndexFunc(initial.Index.GoFiles, func(file golexicalhttp.SourceFile) bool { return file.Path == linkedEmployeeRouter })
	if router < 0 {
		t.Fatal("employee executable router is missing from the full Go source selection")
	}
	assertLinkedEmployeeRouter(t, initial.Index.GoFiles[router].Content, direct)
	declaration := linkedEmployeeAssociation(t, initial, direct.Direct)
	initial.Association = &FileInput{Path: linkedEmployeeJoin, Source: declaration}
	if raw, err := BuildAssessment(initial); err == nil || len(raw) != 0 ||
		!strings.Contains(err.Error(), "association lacks exact regular source evidence") {
		t.Fatalf("new association unexpectedly bound to the prior capture: %v", err)
	}
	if err := addEmployeeExecutionAssociation(corpus, declaration); err != nil {
		t.Fatal(err)
	}
	fixture := employeeGitFixture{root: corpus.root}
	fixture.commit(t)
	before := corpus.capture(t)
	if before.revision == prior.revision || before.projectManifestSHA256 == prior.projectManifestSHA256 {
		t.Fatal("new association did not produce a separately captured source revision and manifest")
	}
	request := employeeExecutionAssessmentRequest(t, corpus, before)
	request.Association = initial.Association
	if !reflect.DeepEqual(initial.Index.GoFiles, request.Index.GoFiles) ||
		!reflect.DeepEqual(direct, traceLinkedEmployee(t, request)) {
		t.Fatal("authored declaration changed the full module's Go source inputs or native route proof")
	}
	wire := coldEmployeeExecutionAssessment(t, request, direct.Direct, declaration)
	return before, request, wire
}

func employeeExecutionAssessmentRequest(t *testing.T, corpus employeeObservedCorpus, source employeeObservedSource) Request {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), employeeFixtureTimeout)
	defer cancel()
	selected := []string{linkedEmployeeAsset, linkedEmployeeBinding, linkedEmployeeContract, linkedEmployeeEvent, linkedEmployeeSchema}
	slices.Sort(selected)
	files, err := gitworktreesource.ReadSingleLinkRegularFiles(ctx, source.tree, selected, gitworktreesource.RegularReadLimits{
		MaxFiles: len(selected), MaxFileBytes: employeeObservedMaxFile, MaxTotalBytes: employeeObservedMaxBytes, MaxPathDepth: 12,
	})
	if err != nil {
		t.Fatalf("read selected employee assessment declarations from captured source: %v", err)
	}
	content := make(map[string][]byte, len(files))
	for _, file := range files {
		content[file.Path] = file.Content
	}
	goProduction, goFiles := employeeExecutionGoSelection(t, ctx, corpus, source)
	return Request{
		Index: sourcealignedindex.ExtendedRequest{
			ProjectProduction: source.projectJSON, GoProduction: goProduction, GoFiles: goFiles,
			HTTP:       sourcealignedindex.ContractSource{Path: linkedEmployeeContract, Source: content[linkedEmployeeContract]},
			Event:      sourcealignedindex.ContractSource{Path: linkedEmployeeEvent, Source: content[linkedEmployeeEvent]},
			SQLitePath: linkedEmployeeSchema, SQLiteConstant: "EMPLOYEE_RUNTIME_SQL", SQLiteSource: content[linkedEmployeeSchema],
		},
		Selector:         sourcealignedindex.ContractOperation{Method: "DELETE", OperationID: "deleteEmployee", Path: "/employees"},
		Asset:            &datalifecycleplan.DocumentInput{Path: linkedEmployeeAsset, Source: content[linkedEmployeeAsset]},
		RouteBindingPath: linkedEmployeeBinding, RouteBindingSource: content[linkedEmployeeBinding],
	}
}

func employeeExecutionGoSelection(t *testing.T, ctx context.Context, corpus employeeObservedCorpus,
	source employeeObservedSource) ([]byte, []golexicalhttp.SourceFile) {
	t.Helper()
	project, err := sourceevidence.Decode(source.projectJSON)
	if err != nil {
		t.Fatal(err)
	}
	production, chosen, err := gopackagedependencyobservationproducer.ProduceWithSelectedSource(ctx,
		corpus.root, "forge-core", project.Anchor().RunID)
	if err != nil {
		t.Fatalf("capture Go selection over the full employee execution corpus: %v", err)
	}
	if !reflect.DeepEqual(production.Package().SourceManifest, source.tree.Manifest) {
		t.Fatal("Go producer did not observe the same command-capture manifest")
	}
	wanted := make(map[string]employeeObservedFile)
	for path, file := range corpus.files {
		if path == "forge-core/go.mod" || strings.HasSuffix(path, ".go") {
			wanted[path] = file
		}
	}
	result := make([]golexicalhttp.SourceFile, len(chosen))
	for i, file := range chosen {
		expected, ok := wanted[file.Path]
		if !ok || int64(len(file.Content)) != expected.bytes || file.SHA256 != expected.digest {
			t.Fatalf("native Go selection contains missing, changed, or duplicate source %q", file.Path)
		}
		delete(wanted, file.Path)
		result[i] = golexicalhttp.SourceFile{Path: file.Path, Content: file.Content}
	}
	if len(wanted) != 0 {
		t.Fatalf("native Go selection omitted %d sources from the execution corpus", len(wanted))
	}
	return production.ProductionJSON(), result
}

func addEmployeeExecutionAssociation(corpus employeeObservedCorpus, declaration []byte) error {
	if len(declaration) == 0 || len(declaration) > 32<<10 || len(corpus.files) >= employeeObservedMaxFiles {
		return fmt.Errorf("employee execution association exceeds fixture bounds")
	}
	var parsed associationDeclaration
	if err := json.Unmarshal(declaration, &parsed); err != nil || !parsed.valid() ||
		parsed.DataAsset.Path != linkedEmployeeAsset || parsed.HTTPContract.Path != linkedEmployeeContract ||
		parsed.HTTPRouteBinding.Path != linkedEmployeeBinding || parsed.SQLite.Path != linkedEmployeeSchema ||
		parsed.GoTarget.Definition.Path != linkedEmployeeRouter {
		return fmt.Errorf("employee execution association does not describe the selected isolated fixture")
	}
	canonical, err := encodeCanonical(parsed)
	if err != nil || !bytes.Equal(canonical, declaration) {
		return fmt.Errorf("employee execution association is not the exact canonical declaration")
	}
	if _, exists := corpus.files[linkedEmployeeJoin]; exists {
		return fmt.Errorf("employee execution association is already captured")
	}
	total := int64(len(declaration))
	for _, file := range corpus.files {
		total += file.bytes
	}
	if total > employeeObservedMaxBytes {
		return fmt.Errorf("employee execution association exceeds the source corpus byte bound")
	}
	root, err := os.OpenRoot(corpus.root)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := checkEmployeeObservedParents(root, linkedEmployeeJoin); err != nil {
		return err
	}
	file, err := root.OpenFile(linkedEmployeeJoin, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return fmt.Errorf("create new employee execution association in the isolated corpus: %w", err)
	}
	count, writeErr := file.Write(declaration)
	closeErr := file.Close()
	if count != len(declaration) || writeErr != nil || closeErr != nil {
		return fmt.Errorf("write exact employee execution association: bytes=%d, write=%v, close=%v", count, writeErr, closeErr)
	}
	corpus.files[linkedEmployeeJoin] = employeeObservedFile{bytes: int64(len(declaration)), digest: rawDigest(declaration)}
	return nil
}

func coldEmployeeExecutionAssessment(t *testing.T, req Request, direct employeeDirectWitness, declaration []byte) []byte {
	t.Helper()
	var wire []byte
	if !t.Run("same_full_capture_cold_assessment", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		t.Chdir(t.TempDir())
		if _, err := exec.LookPath("git"); err == nil {
			t.Fatal("assessment reconstruction found Git on its isolated PATH")
		}
		rebuilt, assessment := requireEmployeeAssessment(t, req)
		data, impact := compareEmployeeAssessmentOwners(t, req, assessment)
		assertLinkedEmployeeImpact(t, impact, direct, declaration)
		assertEmployeeAssessmentData(t, data)
		assertEmployeeAssessmentFilter(t, req, assessment.Filter)
		assertLinkedEmployeeAuditTable(t, req)
		if err := ReplayAssessment(rebuilt, req); err != nil {
			t.Fatalf("cold employee assessment replay failed: %v", err)
		}
		wire = rebuilt
	}) {
		t.Fatal("the full observation corpus did not support a cold employee assessment")
	}
	return wire
}

func TestEmployeeExecutionAssessmentUsesCompleteCorpus(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("native ADR-0070 source capture requires Linux")
	}
	corpus := prepareEmployeeObservedCorpus(t)
	before, req, assessment := bindEmployeeAssessmentForExecution(t, corpus)
	if len(assessment) == 0 || !bytes.Equal(req.Index.ProjectProduction, before.projectJSON) ||
		!before.sameStableSource(corpus.capture(t)) {
		t.Fatal("execution-ready source detached from the same-capture assessment")
	}
}

func TestEmployeeExecutionAssessmentPreservesExistingAssociation(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("native ADR-0070 source capture requires Linux")
	}
	corpus := prepareEmployeeObservedCorpus(t)
	initial := employeeExecutionAssessmentRequest(t, corpus, corpus.capture(t))
	witness := traceLinkedEmployee(t, initial)
	declaration := linkedEmployeeAssociation(t, initial, witness.Direct)
	existing := []byte("existing fixture file must not be replaced")
	fixture := employeeGitFixture{root: corpus.root}
	fixture.write(t, linkedEmployeeJoin, existing)
	if err := addEmployeeExecutionAssociation(corpus, declaration); !errors.Is(err, os.ErrExist) {
		t.Fatalf("association did not reject a preexisting file: %v", err)
	}
	actual, err := os.ReadFile(filepath.Join(corpus.root, linkedEmployeeJoin))
	if err != nil || !bytes.Equal(actual, existing) {
		t.Fatal("existing association was changed")
	}
	if _, added := corpus.files[linkedEmployeeJoin]; added {
		t.Fatal("rejected association was added to the capture expectations")
	}
}
