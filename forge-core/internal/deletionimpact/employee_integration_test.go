package deletionimpact

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"testing"

	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/projectsnapshot"
)

const employeeAssetID, employeeTable = "employee-account", "employee_account"

type employeeReport struct {
	Association *struct {
		Bytes         int    `json:"bytes"`
		ContentSHA256 string `json:"content_sha256"`
		Path          string `json:"path"`
	} `json:"association"`
	Atomic             bool     `json:"atomic"`
	Authorization      string   `json:"authorization"`
	Freshness          string   `json:"freshness_status"`
	Impact             string   `json:"system_impact_status"`
	Investigation      bool     `json:"requires_investigation"`
	MigrationExecution string   `json:"migration_execution_status"`
	PII                string   `json:"pii_status"`
	Status             string   `json:"status"`
	TestExecution      string   `json:"test_execution_status"`
	Unknown            []string `json:"unknown_reason_codes"`
	Unobserved         []string `json:"unobserved_surfaces"`
	Capture            struct {
		EnvelopeSHA256 string `json:"envelope_sha256"`
	} `json:"capture"`
	Link *struct {
		Relation string                               `json:"relation"`
		Prefix   employeeNativePath                   `json:"http_prefix"`
		Tests    []golexicalhttp.OverlayTestReference `json:"test_references"`
		Target   struct {
			Definition golexicalhttp.Evidence `json:"definition"`
			NodeID     string                 `json:"node_id"`
		} `json:"go_target"`
		Table struct {
			AssetID string `json:"asset_id"`
			Name    struct {
				Start int `json:"start_byte"`
				End   int `json:"end_byte"`
			} `json:"name_range"`
			SQLite struct {
				Constant      string `json:"constant"`
				ContentSHA256 string `json:"content_sha256"`
				Path          string `json:"path"`
				Table         string `json:"table"`
			} `json:"sqlite"`
		} `json:"table"`
	} `json:"link"`
}

func TestSyntheticEmployeeDeleteDataTrace(t *testing.T) {
	initial := newEmployeeGitFixture(t)
	direct := initial.witness(t)
	declaration := initial.declaration(t, direct, employeeTable)
	fixture, request := initial.withAssociation(t, declaration)
	if got := fixture.witness(t); !reflect.DeepEqual(got, direct) {
		t.Fatal("adding the association changed the native call or test identity")
	}
	t.Run("build and replay without Git", func(t *testing.T) {
		// Both real producers have completed. Only captured inputs should be
		// needed from here; the actual Git executable is no longer discoverable.
		t.Setenv("PATH", t.TempDir())
		if git, err := exec.LookPath("git"); err == nil {
			t.Fatalf("Git unexpectedly remains on the isolated PATH: %s", git)
		}
		wire, report := buildEmployeeReport(t, request)
		fixture.assertLink(t, report, direct, declaration)
		if err := Replay(wire, request); err != nil {
			t.Fatalf("exact cold replay without Git: %v", err)
		}
		forged := bytes.Replace(wire, []byte("declared_delete_data_use"), []byte("observed_delete_data_use"), 1)
		if bytes.Equal(forged, wire) || Replay(forged, request) == nil {
			t.Fatal("replay accepted tampered link semantics")
		}
	})
	stale := request
	stale.Index = initial.index
	if wire, err := Build(stale); err == nil || len(wire) != 0 {
		t.Fatal("association from a different capture was admitted")
	}
}

func TestSyntheticEmployeeDeleteDataMissingAndFalseWitnesses(t *testing.T) {
	initial := newEmployeeGitFixture(t)
	direct := initial.witness(t)
	declaration := initial.declaration(t, direct, employeeTable)
	_, request := initial.withAssociation(t, declaration)
	t.Run("not selected", func(t *testing.T) {
		absent := request
		absent.Association = nil
		_, got := buildEmployeeReport(t, absent)
		assertEmployeeUnknown(t, got, "explicit_delete_data_association_not_selected")
		if got.Association != nil {
			t.Fatal("an unselected captured association became evidence")
		}
	})
	t.Run("same length byte tampering", func(t *testing.T) {
		tampered := request
		tampered.Association = &FileInput{
			Path:   employeeDataAssociationPath,
			Source: bytes.Replace(declaration, []byte(employeeTable), []byte("employee_archive"), 1),
		}
		if len(tampered.Association.Source) != len(declaration) || bytes.Equal(tampered.Association.Source, declaration) {
			t.Fatal("expected distinct equal-length source bytes")
		}
		if wire, err := Build(tampered); err == nil || len(wire) != 0 {
			t.Fatal("association with wrong exact preimage was admitted")
		}
	})
	t.Run("wrong selected operation", func(t *testing.T) {
		bad := request
		bad.Selector.OperationID = "deleteDifferentEmployee"
		_, got := buildEmployeeReport(t, bad)
		assertEmployeeUnknown(t, got, "declared_http_target_not_observed")
	})
	t.Run("captured but wrong table", func(t *testing.T) {
		_, wrong := initial.withAssociation(t, initial.declaration(t, direct, "employee_archive"))
		_, got := buildEmployeeReport(t, wrong)
		assertEmployeeUnknown(t, got, "declared_data_target_not_observed")
	})
	checkEmployeeIncorrectNativeProof(t, initial, direct)
}

func checkEmployeeIncorrectNativeProof(t *testing.T, fixture employeeGitFixture, direct employeeDirectWitness) {
	t.Helper()
	t.Run("captured non-call edge from the same operation", func(t *testing.T) {
		wrong := direct
		wrong.Path.Steps = slices.Clone(direct.Path.Steps)
		wrong.Path.Steps[2].EdgeID = direct.Path.Steps[1].EdgeID
		_, request := fixture.withAssociation(t, fixture.declaration(t, wrong, employeeTable))
		_, got := buildEmployeeReport(t, request)
		assertEmployeeUnknown(t, got, "declared_http_target_not_observed")
	})
	t.Run("captured wrong range in the correct Go source", func(t *testing.T) {
		wrong := direct
		wrong.Definition.EndByte--
		_, request := fixture.withAssociation(t, fixture.declaration(t, wrong, employeeTable))
		_, got := buildEmployeeReport(t, request)
		assertEmployeeUnknown(t, got, "declared_http_target_not_observed")
	})
	t.Run("captured association exceeds byte bound", func(t *testing.T) {
		declaration := fixture.declaration(t, direct, employeeTable)
		overlarge := append(bytes.Clone(declaration), bytes.Repeat([]byte(" "), 32<<10)...)
		_, request := fixture.withAssociation(t, overlarge)
		if wire, err := Build(request); err == nil || len(wire) != 0 || !strings.Contains(err.Error(), "outside bounds") {
			t.Fatalf("oversized captured association was not rejected at the input bound: %v", err)
		}
	})
}

func employeeDigest(raw []byte) string {
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}

func (fixture employeeGitFixture) declaration(t *testing.T, direct employeeDirectWitness, table string) []byte {
	t.Helper()
	locator := func(path string, source []byte) map[string]string {
		return map[string]string{"content_sha256": employeeDigest(source), "path": path}
	}
	asset := locator(fixture.asset.Path, fixture.asset.Source)
	asset["asset_id"] = employeeAssetID
	sqlite := locator(fixture.index.SQLitePath, fixture.index.SQLiteSource)
	sqlite["constant"], sqlite["table"] = fixture.index.SQLiteConstant, table
	raw, err := json.Marshal(map[string]any{
		"api_version":        employeeAssociationVersion,
		"data_asset":         asset,
		"delete_operation":   fixture.selector,
		"go_call_edge_id":    direct.Path.Steps[2].EdgeID,
		"go_target":          map[string]any{"definition": direct.Definition, "node_id": direct.Path.Target},
		"http_contract":      locator(employeeContractPath, []byte(employeeOpenAPI)),
		"http_route_binding": locator(employeeRouteBindingPath, []byte(employeeRouteBinding)),
		"sqlite":             sqlite,
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func (fixture employeeGitFixture) withAssociation(t *testing.T, declaration []byte) (employeeGitFixture, Request) {
	t.Helper()
	fixture.write(t, employeeDataAssociationPath, declaration)
	fixture.commit(t)
	fixture = fixture.capture(t)
	return fixture, Request{
		Index: fixture.index, Asset: fixture.asset, Selector: fixture.selector,
		RouteBindingPath: employeeRouteBindingPath, RouteBindingSource: []byte(employeeRouteBinding),
		Association: &FileInput{Path: employeeDataAssociationPath, Source: declaration},
	}
}

func buildEmployeeReport(t *testing.T, request Request) ([]byte, employeeReport) {
	t.Helper()
	wire, err := Build(request)
	if err != nil {
		t.Fatal(err)
	}
	var report employeeReport
	if err := json.Unmarshal(wire, &report); err != nil {
		t.Fatal(err)
	}
	return wire, report
}

func (fixture employeeGitFixture) assertLink(t *testing.T, got employeeReport, direct employeeDirectWitness, association []byte) {
	t.Helper()
	link := got.Link
	if got.Status != "declared_cross_surface_path_observed" || link == nil || link.Relation != "declared_delete_data_use" {
		t.Fatalf("explicit employee link not observed (status %q, reasons %v)", got.Status, got.Unknown)
	}
	if !reflect.DeepEqual(link.Prefix, direct.Path) || link.Target.Definition != direct.Definition ||
		link.Target.NodeID != direct.Path.Target || !slices.Equal(link.Tests, direct.Tests) {
		t.Fatal("report omitted or changed the exact native call/test prefix")
	}
	name, raw := link.Table.Name, fixture.index.SQLiteSource
	sqlite := link.Table.SQLite
	if name.Start < 0 || name.End <= name.Start || name.End > len(raw) || string(raw[name.Start:name.End]) != employeeTable ||
		link.Table.AssetID != employeeAssetID || sqlite.Table != employeeTable || sqlite.Path != fixture.index.SQLitePath ||
		sqlite.Constant != fixture.index.SQLiteConstant || sqlite.ContentSHA256 != employeeDigest(raw) {
		t.Fatalf("report table did not bind exact synthetic Rust preimage: %+v", link.Table)
	}
	production, err := projectsnapshot.Decode(fixture.index.ProjectProduction)
	if err != nil {
		t.Fatal(err)
	}
	if got.Capture.EnvelopeSHA256 != production.Envelope().EnvelopeSHA256 || got.Association == nil ||
		got.Association.Path != employeeDataAssociationPath || got.Association.ContentSHA256 != employeeDigest(association) ||
		got.Association.Bytes != len(association) {
		t.Fatal("report failed to preserve the owning capture and exact association preimage")
	}
	assertEmployeeKnowledgeLimits(t, got)
}

func assertEmployeeUnknown(t *testing.T, got employeeReport, reason string) {
	t.Helper()
	if got.Status != "unknown" || got.Link != nil || !slices.Contains(got.Unknown, reason) {
		t.Fatalf("expected unknown without a link (%s); got %q, reasons %v", reason, got.Status, got.Unknown)
	}
	assertEmployeeKnowledgeLimits(t, got)
}

func assertEmployeeKnowledgeLimits(t *testing.T, got employeeReport) {
	t.Helper()
	if got.Atomic || got.Authorization != "none" || got.Freshness != "unknown" || got.Impact != "unknown" ||
		!got.Investigation || got.MigrationExecution != "not_observed" || got.PII != "not_verified" ||
		got.TestExecution != "not_observed" || !slices.Contains(got.Unknown, "runtime_delete_not_observed") {
		t.Fatal("static evidence was promoted to execution, authority or completeness")
	}
	for _, surface := range strings.Fields("audit_behavior query_filter rbac restore_validation retention_execution ui_behavior") {
		if !slices.Contains(got.Unobserved, surface) {
			t.Fatalf("report lost unobserved surface %q", surface)
		}
	}
}
