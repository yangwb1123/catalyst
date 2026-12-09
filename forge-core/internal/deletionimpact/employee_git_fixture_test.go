package deletionimpact

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"forgeos/forge-core/internal/datalifecycleplan"
	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/gopackagedependencyobservationproducer"
	"forgeos/forge-core/internal/projectsnapshot"
	"forgeos/forge-core/internal/sourcealignedindex"
)

const (
	employeeProject             = "synthetic-employee-delete-lexical"
	employeeRun                 = "synthetic-employee-delete-fixture"
	employeeOperationPath       = "/employees/delete"
	employeeOperationID         = "deleteEmployee"
	employeeContractPath        = "employee/openapi.json"
	employeeEventPath           = "employee/fixture-marker.schema.json"
	employeeRouterPath          = "employee/httpapi/router.go"
	employeeTestPath            = "employee/httpapitest/delete_test.go"
	employeeRouteBindingPath    = "employee/openapi-go-association.json"
	employeeDataAssociationPath = "employee/delete-data-association.json"
	employeeAssociationVersion  = "forgeos.governance.declared-delete-data-association/v1"
	employeeFixtureTimeout      = 10 * time.Second
)

// These Go files are written only to a temporary Git capture, not compiled or
// executed by the real test. The selected function contains neither SQL nor
// deletion. The unrelated event is required by the extended-index input profile.
const employeeRouterSource = `package httpapi
import "net/http"
func New() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/employees/delete", employee)
	return mux
}
func employee(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodDelete:
		deleteEmployee(w, r)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}
func deleteEmployee(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
`

const employeeTestSource = `package httpapitest
import (
	"net/http"
	"net/http/httptest"
	"testing"
	"example.test/employee/httpapi"
)
func server(t *testing.T) *httptest.Server { return httptest.NewServer(httpapi.New()) }
func send(t *testing.T, method, url, body string) (int, string) {
	r, err := http.NewRequest(method, url, nil)
	if err != nil { t.Fatal(err) }
	resp, err := http.DefaultClient.Do(r)
	if err != nil { t.Fatal(err) }
	return resp.StatusCode, ""
}
func TestSyntheticDeleteEmployeeRequest(t *testing.T) {
	s := server(t)
	send(t, http.MethodDelete, s.URL+"/employees/delete", "")
}
`

const employeeOpenAPI = `{"info":{"title":"Synthetic employee deletion","version":"1"},"openapi":"3.1.0","paths":{"/employees/delete":{"delete":{"operationId":"deleteEmployee","responses":{"204":{"description":"Synthetic response"}}}}}}`
const employeeEvent = `{"$id":"https://example.test/synthetic-fixture-marker.schema.json","$schema":"https://json-schema.org/draft/2020-12/schema","additionalProperties":false,"properties":{"event_type":{"const":"fixture.marker"},"schema_id":{"const":"fixture.marker"},"schema_version":{"const":1}},"required":["event_type","schema_id","schema_version"],"type":"object"}`
const employeeRouteBinding = `{"api_version":"forgeos.governance.declared-openapi-go-association/v1","contract_path":"employee/openapi.json","contract_selector":{"method":"DELETE","operation_id":"deleteEmployee","path":"/employees/delete"},"go_selector":{"constructor_name":"New","constructor_package":"example.test/employee/httpapi","method":"DELETE","mux_pattern":"/employees/delete"}}`

type employeeGitFixture struct {
	root     string
	index    sourcealignedindex.ExtendedRequest
	asset    *datalifecycleplan.DocumentInput
	selector sourcealignedindex.ContractOperation
}

type employeeNativeStep struct {
	Direction string                   `json:"direction"`
	EdgeID    string                   `json:"edge_id"`
	From      string                   `json:"from_node_id"`
	Relation  string                   `json:"relation"`
	Ranges    []golexicalhttp.Evidence `json:"source_ranges"`
	To        string                   `json:"to_node_id"`
}

type employeeNativePath struct {
	Steps  []employeeNativeStep `json:"steps"`
	Target string               `json:"target_node_id"`
}

type employeeDirectWitness struct {
	Path       employeeNativePath
	Definition golexicalhttp.Evidence
	Tests      []golexicalhttp.OverlayTestReference
}

func newEmployeeGitFixture(t *testing.T) employeeGitFixture {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the native project snapshot producer requires Linux")
	}
	// Resolved roots let the native capture keep its no-symlink boundary
	// even when a caller's otherwise valid TMPDIR is a symbolic link.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fixture := employeeGitFixture{
		root: root,
		index: sourcealignedindex.ExtendedRequest{
			HTTP:  sourcealignedindex.ContractSource{Path: employeeContractPath, Source: []byte(employeeOpenAPI)},
			Event: sourcealignedindex.ContractSource{Path: employeeEventPath, Source: []byte(employeeEvent)},
		},
		selector: sourcealignedindex.ContractOperation{
			Method: "DELETE", OperationID: employeeOperationID, Path: employeeOperationPath,
		},
	}
	fixture.loadEmployeeData(t)
	fixture.git(t, "init", "--quiet", "--template=")
	for path, source := range map[string][]byte{
		"employee/go.mod":        []byte("module example.test/employee\n\ngo 1.23\n"),
		employeeRouterPath:       []byte(employeeRouterSource),
		employeeTestPath:         []byte(employeeTestSource),
		employeeRouteBindingPath: []byte(employeeRouteBinding),
		employeeContractPath:     fixture.index.HTTP.Source,
		employeeEventPath:        fixture.index.Event.Source,
		fixture.asset.Path:       fixture.asset.Source,
		fixture.index.SQLitePath: fixture.index.SQLiteSource,
	} {
		fixture.write(t, path, source)
	}
	fixture.commit(t)
	return fixture.capture(t)
}

func (fixture *employeeGitFixture) loadEmployeeData(t *testing.T) {
	t.Helper()
	var source struct {
		AssetPath         string `json:"asset_path"`
		Migration         string `json:"migration_base64url"`
		MigrationConstant string `json:"migration_constant"`
		MigrationPath     string `json:"migration_path"`
		Observed          struct {
			Asset string `json:"asset_base64url"`
		} `json:"observed"`
	}
	// The earlier fixture supplies only existing explicitly synthetic declaration
	// and migration bytes. The Git capture is independently rebuilt here.
	path := filepath.Join("..", "..", "..", "docs", "contracts", "fixtures",
		"data-lifecycle-employee-synthetic", "fixture.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &source); err != nil {
		t.Fatal(err)
	}
	fixture.asset = &datalifecycleplan.DocumentInput{
		Path: source.AssetPath, Source: employeeFixtureDecode(t, source.Observed.Asset),
	}
	fixture.index.SQLitePath = source.MigrationPath
	fixture.index.SQLiteConstant = source.MigrationConstant
	fixture.index.SQLiteSource = employeeFixtureDecode(t, source.Migration)
}

func employeeFixtureDecode(t *testing.T, source string) []byte {
	t.Helper()
	raw, err := base64.RawURLEncoding.Strict().DecodeString(source)
	if err != nil || len(raw) == 0 {
		t.Fatalf("invalid synthetic fixture source: %v", err)
	}
	return raw
}

func (fixture employeeGitFixture) write(t *testing.T, path string, data []byte) {
	t.Helper()
	path = filepath.Join(fixture.root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func (fixture employeeGitFixture) git(t *testing.T, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), employeeFixtureTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = fixture.root
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(entry), "GIT_") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("synthetic fixture git %v: %v: %s", args, err, out)
	}
}

func (fixture employeeGitFixture) commit(t *testing.T) {
	t.Helper()
	fixture.git(t, "add", "--", ".")
	fixture.git(t, "-c", "user.name=Synthetic Fixture", "-c", "user.email=fixture@example.test",
		"-c", "commit.gpgSign=false", "commit", "--quiet", "-m", "synthetic declarations only")
}

func (fixture employeeGitFixture) capture(t *testing.T) employeeGitFixture {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), employeeFixtureTimeout)
	defer cancel()
	goProd, files, err := gopackagedependencyobservationproducer.ProduceWithSelectedSource(
		ctx, fixture.root, "employee", employeeRun)
	if err != nil {
		t.Fatal(err)
	}
	project, err := projectsnapshot.Capture(ctx, fixture.root, os.Environ(), employeeProject, employeeRun)
	if err != nil {
		t.Fatal(err)
	}
	fixture.index.ProjectProduction = project.JSON()
	fixture.index.GoProduction = goProd.ProductionJSON()
	fixture.index.GoFiles = make([]golexicalhttp.SourceFile, len(files))
	for i, file := range files {
		fixture.index.GoFiles[i] = golexicalhttp.SourceFile{Path: file.Path, Content: file.Content}
	}
	return fixture
}

func (fixture employeeGitFixture) witness(t *testing.T) employeeDirectWitness {
	t.Helper()
	index, err := sourcealignedindex.BuildExtended(fixture.index)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sourcealignedindex.TraceContractImpact(index, sourcealignedindex.ContractImpactRequest{
		ProjectProduction: fixture.index.ProjectProduction,
		Selector:          fixture.selector, BindingPath: employeeRouteBindingPath, BindingSource: []byte(employeeRouteBinding),
	})
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Status string                               `json:"trace_status"`
		Nodes  []golexicalhttp.OverlayNode          `json:"native_nodes"`
		Paths  []employeeNativePath                 `json:"paths"`
		Tests  []golexicalhttp.OverlayTestReference `json:"test_references"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	if wire.Status != "lexical_paths_observed" || len(wire.Tests) != 1 {
		t.Fatalf("native employee route/test reference was not observed: %s", raw)
	}
	for _, node := range wire.Nodes {
		if slices.Contains(node.Components, employeeOperationID) && len(node.Evidence) == 1 {
			for _, path := range wire.Paths {
				if path.Target == node.NodeID && len(path.Steps) == 3 && path.Steps[2].Relation == "calls" {
					return employeeDirectWitness{Path: path, Definition: node.Evidence[0], Tests: wire.Tests}
				}
			}
		}
	}
	t.Fatalf("native direct employee call was not observed: %s", raw)
	return employeeDirectWitness{}
}

func TestSyntheticEmployeeNativeWitness(t *testing.T) {
	fixture := newEmployeeGitFixture(t)
	witness := fixture.witness(t)
	wantRelations, wantDirections := []string{"declared_route_binding", "implements", "calls"}, []string{"forward", "reverse", "forward"}
	for i, step := range witness.Path.Steps {
		if step.Relation != wantRelations[i] || step.Direction != wantDirections[i] || len(step.Ranges) == 0 ||
			(i > 0 && step.From != witness.Path.Steps[i-1].To) {
			t.Fatalf("native step %d is not the expected proof-bearing lexical edge: %+v", i, step)
		}
	}
	ref, definition := witness.Tests[0], witness.Definition
	if ref.TestDefinition.Path != employeeTestPath || ref.RequestTargetLiteral != employeeOperationPath ||
		definition.Path != employeeRouterPath || definition.StartByte < 0 ||
		definition.EndByte < definition.StartByte || definition.EndByte > len(employeeRouterSource) ||
		employeeRouterSource[definition.StartByte:definition.EndByte] != employeeOperationID {
		t.Fatalf("native trace selected the wrong employee source: %+v", witness)
	}
}
