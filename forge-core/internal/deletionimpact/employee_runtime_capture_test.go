package deletionimpact

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"forgeos/forge-core/internal/datalifecycleplan"
	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/gopackagedependencyobservationproducer"
	"forgeos/forge-core/internal/projectsnapshot"
	"forgeos/forge-core/internal/sourcealignedindex"
	"forgeos/forge-core/internal/sqlitemigrationlexical"
)

const (
	linkedEmployeeDirectory = "forge-core/internal/deletionimpact/testdata/employee_runtime/"
	linkedEmployeeRouter    = linkedEmployeeDirectory + "router.go"
	linkedEmployeeStore     = linkedEmployeeDirectory + "store.go"
	linkedEmployeeSchema    = linkedEmployeeDirectory + "schema.rs"
	linkedEmployeeContract  = linkedEmployeeDirectory + "openapi.json"
	linkedEmployeeEvent     = linkedEmployeeDirectory + "fixture-marker.schema.json"
	linkedEmployeeBinding   = linkedEmployeeDirectory + "route-association.json"
	linkedEmployeeAsset     = linkedEmployeeDirectory + "lifecycle-asset.json"
	linkedEmployeeJoin      = linkedEmployeeDirectory + "delete-data-association.json"
	linkedEmployeeProject   = "synthetic-employee-executable-source"
	linkedEmployeeRun       = "synthetic-employee-executable-source-capture"
)

type linkedEmployeeTrace struct {
	Direct       employeeDirectWitness
	Registration []golexicalhttp.Evidence
}

func TestExecutableEmployeeFixtureHasSameCaptureAssessment(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("native ADR-0070 source capture requires Linux")
	}
	fixture, material, initial := newLinkedEmployeeFixture(t)
	direct := traceLinkedEmployee(t, initial)
	assertLinkedEmployeeRouter(t, material[linkedEmployeeRouter], direct)
	declaration := linkedEmployeeAssociation(t, initial, direct.Direct)
	fixture.write(t, linkedEmployeeJoin, declaration)
	fixture.commit(t)
	request := captureLinkedEmployee(t, fixture, initial)
	request.Association = &FileInput{Path: linkedEmployeeJoin, Source: declaration}

	// Rebuild only from the captured bytes. This does not run the HTTP,
	// SQLite, or authn fixture, nor inherit any result from those tests.
	t.Setenv("PATH", t.TempDir())
	t.Chdir(t.TempDir())
	if git, err := exec.LookPath("git"); err == nil {
		t.Fatalf("unexpected Git on isolated PATH: %s", git)
	}
	if recaptured := traceLinkedEmployee(t, request); !reflect.DeepEqual(recaptured, direct) {
		t.Fatal("adding the authored association changed the native lexical route identity")
	}
	wire, assessment := requireEmployeeAssessment(t, request)
	data, impact := compareEmployeeAssessmentOwners(t, request, assessment)
	assertLinkedEmployeeImpact(t, impact, direct.Direct, declaration)
	assertEmployeeAssessmentData(t, data)
	assertEmployeeAssessmentFilter(t, request, assessment.Filter)
	assertLinkedEmployeeAuditTable(t, request)
	if err := ReplayAssessment(wire, request); err != nil {
		t.Fatalf("cold linked employee source replay: %v", err)
	}
	assertLinkedEmployeeRejectsPriorCapture(t, request, initial.Index.ProjectProduction)
}

func newLinkedEmployeeFixture(t *testing.T) (employeeGitFixture, map[string][]byte, Request) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fixture := employeeGitFixture{root: root}
	material := make(map[string][]byte)
	for _, relative := range []string{
		"forge-core/go.mod", linkedEmployeeRouter, linkedEmployeeStore, linkedEmployeeSchema,
		linkedEmployeeContract, linkedEmployeeEvent, linkedEmployeeBinding, linkedEmployeeAsset,
	} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "..", filepath.FromSlash(relative)))
		if err != nil {
			t.Fatal(err)
		}
		material[relative] = raw
		fixture.write(t, relative, raw)
	}
	fixture.git(t, "init", "--quiet", "--object-format=sha1", "--template=")
	fixture.commit(t)
	request := Request{
		Index: sourcealignedindex.ExtendedRequest{
			HTTP:       sourcealignedindex.ContractSource{Path: linkedEmployeeContract, Source: material[linkedEmployeeContract]},
			Event:      sourcealignedindex.ContractSource{Path: linkedEmployeeEvent, Source: material[linkedEmployeeEvent]},
			SQLitePath: linkedEmployeeSchema, SQLiteConstant: "EMPLOYEE_RUNTIME_SQL", SQLiteSource: material[linkedEmployeeSchema],
		},
		Selector:         sourcealignedindex.ContractOperation{Method: "DELETE", OperationID: "deleteEmployee", Path: "/employees"},
		Asset:            &datalifecycleplan.DocumentInput{Path: linkedEmployeeAsset, Source: material[linkedEmployeeAsset]},
		RouteBindingPath: linkedEmployeeBinding, RouteBindingSource: material[linkedEmployeeBinding],
	}
	captured := captureLinkedEmployee(t, fixture, request)
	assertLinkedEmployeeGoInputs(t, captured.Index.GoFiles, material)
	return fixture, material, captured
}

func captureLinkedEmployee(t *testing.T, fixture employeeGitFixture, req Request) Request {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), employeeFixtureTimeout)
	defer cancel()
	production, files, err := gopackagedependencyobservationproducer.ProduceWithSelectedSource(ctx,
		fixture.root, "forge-core", linkedEmployeeRun)
	if err != nil {
		t.Fatal(err)
	}
	project, err := projectsnapshot.Capture(ctx, fixture.root, os.Environ(), linkedEmployeeProject, linkedEmployeeRun)
	if err != nil {
		t.Fatal(err)
	}
	req.Index.ProjectProduction, req.Index.GoProduction = project.JSON(), production.ProductionJSON()
	req.Index.GoFiles = make([]golexicalhttp.SourceFile, len(files))
	for i, file := range files {
		req.Index.GoFiles[i] = golexicalhttp.SourceFile{Path: file.Path, Content: file.Content}
	}
	return req
}

func assertLinkedEmployeeGoInputs(t *testing.T, chosen []golexicalhttp.SourceFile, material map[string][]byte) {
	t.Helper()
	want := []string{"forge-core/go.mod", linkedEmployeeRouter, linkedEmployeeStore}
	if len(chosen) != len(want) {
		t.Fatalf("unexpected bounded fixture module selection of %d files", len(chosen))
	}
	for i, file := range chosen {
		if file.Path != want[i] || !bytes.Equal(file.Content, material[want[i]]) {
			t.Fatalf("selected Go input %s differs from its checked-in bytes", file.Path)
		}
	}
}

func traceLinkedEmployee(t *testing.T, req Request) linkedEmployeeTrace {
	t.Helper()
	index, err := sourcealignedindex.BuildExtended(req.Index)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sourcealignedindex.TraceContractImpact(index, sourcealignedindex.ContractImpactRequest{
		ProjectProduction: req.Index.ProjectProduction, Selector: req.Selector,
		BindingPath: req.RouteBindingPath, BindingSource: req.RouteBindingSource,
	})
	if err != nil {
		t.Fatal(err)
	}
	var native struct {
		Status string                               `json:"trace_status"`
		Nodes  []golexicalhttp.OverlayNode          `json:"native_nodes"`
		Paths  []employeeNativePath                 `json:"paths"`
		Tests  []golexicalhttp.OverlayTestReference `json:"test_references"`
		Gaps   []string                             `json:"unknown_reason_codes"`
	}
	if err := json.Unmarshal(raw, &native); err != nil {
		t.Fatal(err)
	}
	if native.Status != "lexical_paths_observed" {
		t.Fatalf("real router closure was not observed: %s (%v)", native.Status, native.Gaps)
	}
	for _, path := range native.Paths {
		if direct, ok := linkedEmployeeDirectPath(path, native.Nodes, native.Tests); ok {
			return direct
		}
	}
	t.Fatal("real DELETE branch did not expose its direct deleteEmployee declaration")
	return linkedEmployeeTrace{}
}

func linkedEmployeeDirectPath(path employeeNativePath, nodes []golexicalhttp.OverlayNode,
	tests []golexicalhttp.OverlayTestReference) (linkedEmployeeTrace, bool) {
	if len(path.Steps) != 3 || path.Steps[2].Relation != "calls" {
		return linkedEmployeeTrace{}, false
	}
	var direct linkedEmployeeTrace
	for _, node := range nodes {
		if node.NodeID == path.Target && node.NodeType == "symbol" && len(node.Evidence) == 1 &&
			slices.Contains(node.Components, "deleteEmployee") {
			direct.Direct = employeeDirectWitness{Path: path, Definition: node.Evidence[0], Tests: tests}
		}
		if node.NodeID == path.Steps[0].To && node.NodeType == "api" {
			direct.Registration = node.Evidence
		}
	}
	return direct, direct.Direct.Path.Target != "" && len(direct.Registration) != 0
}

func assertLinkedEmployeeRouter(t *testing.T, raw []byte, trace linkedEmployeeTrace) {
	t.Helper()
	direct := trace.Direct
	if linkedEmployeeRangeText(t, raw, direct.Definition) != "deleteEmployee" {
		t.Fatal("wrong native definition range in the executable router")
	}
	steps := direct.Path.Steps
	if steps[0].Relation != "declared_route_binding" || steps[1].Relation != "implements" || steps[2].Relation != "calls" {
		t.Fatal("unexpected native contract→route→method→call witness")
	}
	usesExactCall := slices.ContainsFunc(steps[2].Ranges, func(proof golexicalhttp.Evidence) bool {
		return linkedEmployeeRangeText(t, raw, proof) == "deleteEmployee(w, r, db)"
	})
	usesLiteralMux := slices.ContainsFunc(trace.Registration, func(proof golexicalhttp.Evidence) bool {
		text := linkedEmployeeRangeText(t, raw, proof)
		return strings.HasPrefix(text, `mux.HandleFunc("/employees", func(`) && strings.Contains(text, "employee(w, r, db)")
	})
	usesDeleteCase := slices.ContainsFunc(steps[1].Ranges, func(proof golexicalhttp.Evidence) bool {
		text := linkedEmployeeRangeText(t, raw, proof)
		return strings.HasPrefix(text, "case http.MethodDelete:") && strings.Contains(text, "deleteEmployee(w, r, db)")
	})
	if !usesExactCall || !usesLiteralMux || !usesDeleteCase {
		t.Fatal("native witness did not retain the exact fixture mux, DELETE case and direct call bytes")
	}
}

func linkedEmployeeRangeText(t *testing.T, raw []byte, proof golexicalhttp.Evidence) string {
	t.Helper()
	if proof.Path != linkedEmployeeRouter || proof.ContentSHA256 != employeeDigest(raw) ||
		proof.StartByte < 0 || proof.EndByte <= proof.StartByte || proof.EndByte > len(raw) {
		t.Fatalf("invalid captured router evidence interval: %+v", proof)
	}
	return string(raw[proof.StartByte:proof.EndByte])
}

func linkedEmployeeAssociation(t *testing.T, req Request, witness employeeDirectWitness) []byte {
	t.Helper()
	locator := func(path string, raw []byte) map[string]string {
		return map[string]string{"content_sha256": employeeDigest(raw), "path": path}
	}
	asset := locator(req.Asset.Path, req.Asset.Source)
	asset["asset_id"] = employeeAssetID
	sqlite := locator(req.Index.SQLitePath, req.Index.SQLiteSource)
	sqlite["constant"], sqlite["table"] = req.Index.SQLiteConstant, employeeTable
	raw, err := json.Marshal(map[string]any{
		"api_version": employeeAssociationVersion, "data_asset": asset, "delete_operation": req.Selector,
		"go_call_edge_id":    witness.Path.Steps[2].EdgeID,
		"go_target":          map[string]any{"definition": witness.Definition, "node_id": witness.Path.Target},
		"http_contract":      locator(req.Index.HTTP.Path, req.Index.HTTP.Source),
		"http_route_binding": locator(req.RouteBindingPath, req.RouteBindingSource),
		"sqlite":             sqlite,
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func assertLinkedEmployeeImpact(t *testing.T, impact employeeReport, direct employeeDirectWitness, association []byte) {
	t.Helper()
	link := impact.Link
	if impact.Status != "declared_cross_surface_path_observed" || link == nil ||
		link.Relation != "declared_delete_data_use" || !reflect.DeepEqual(link.Prefix, direct.Path) ||
		link.Target.Definition != direct.Definition || link.Target.NodeID != direct.Path.Target ||
		!slices.Equal(link.Tests, direct.Tests) || link.Table.AssetID != employeeAssetID ||
		link.Table.SQLite.Path != linkedEmployeeSchema || link.Table.SQLite.Table != employeeTable {
		t.Fatal("assessment lost the authored link to the exact executable router and SQLite table")
	}
	if impact.Association == nil || impact.Association.Path != linkedEmployeeJoin ||
		impact.Association.ContentSHA256 != employeeDigest(association) || impact.Association.Bytes != len(association) {
		t.Fatal("assessment did not bind the exact same-capture association")
	}
	assertEmployeeKnowledgeLimits(t, impact)
}

func assertLinkedEmployeeAuditTable(t *testing.T, req Request) {
	t.Helper()
	index := req.Index
	projection, err := sqlitemigrationlexical.Project(index.ProjectProduction, index.SQLiteSource, index.SQLitePath, index.SQLiteConstant)
	if err != nil {
		t.Fatal(err)
	}
	var native struct {
		Declarations struct {
			Tables []nativeDataTable `json:"tables"`
		} `json:"declarations"`
	}
	if err := json.Unmarshal(projection.JSON(), &native); err != nil {
		t.Fatal(err)
	}
	const audit = "employee_visibility_audit"
	for _, table := range native.Declarations.Tables {
		if table.Name != audit {
			continue
		}
		name := table.NameRange
		if name.StartByte < 0 || name.EndByte <= name.StartByte || name.EndByte > len(index.SQLiteSource) ||
			string(index.SQLiteSource[name.StartByte:name.EndByte]) != audit {
			t.Fatal("audit table lacks its captured declaration range")
		}
		return
	}
	t.Fatal("no source declaration for the fixture's audit table")
}

func assertLinkedEmployeeRejectsPriorCapture(t *testing.T, req Request, prior []byte) {
	t.Helper()
	req.Index.ProjectProduction = prior
	if raw, err := BuildAssessment(req); err == nil || len(raw) != 0 {
		t.Fatal("association not present in the selected prior capture was admitted")
	}
}
