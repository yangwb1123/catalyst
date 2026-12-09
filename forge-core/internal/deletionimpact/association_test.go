package deletionimpact

import (
	"bytes"
	"strings"
	"testing"

	"forgeos/forge-core/internal/sourcealignedindex"
)

func TestLiteralDeleteSelectorVocabulary(t *testing.T) {
	for _, path := range []string{"/", "/employee/", "/employees/~former/a.b_1-2"} {
		if !validDeleteSelector(sourcealignedindex.ContractOperation{Method: "DELETE", Path: path, OperationID: "employee.delete_1"}) {
			t.Errorf("valid literal path rejected: %q", path)
		}
	}
	for _, path := range []string{"//employee", "/./employee", "/employee/..", "/employee/{id}", "/employee?q=x", "/employee%2Fid", "/员工", "/\x00", "/" + strings.Repeat("a", 512)} {
		if validDeleteSelector(sourcealignedindex.ContractOperation{Method: "DELETE", Path: path, OperationID: "employeeDelete"}) {
			t.Errorf("invalid literal path admitted: %q", path)
		}
	}
	for _, id := range []string{"", "a b", "a:b", "a~b", "a\x00b", strings.Repeat("a", 129)} {
		if validDeleteSelector(sourcealignedindex.ContractOperation{Method: "DELETE", Path: "/employee", OperationID: id}) {
			t.Errorf("invalid operation ID admitted: %q", id)
		}
	}
	for _, method := range []string{"GET", "delete", ""} {
		if _, err := Build(Request{Selector: sourcealignedindex.ContractOperation{Method: method, Path: "/employee", OperationID: "employeeDelete"}}); err == nil || !strings.Contains(err.Error(), "literal DELETE") {
			t.Errorf("non-DELETE selector %q bypassed input validation: %v", method, err)
		}
	}
}

func TestCapturedAssociationRejectsNoncanonicalAndUnknownMembers(t *testing.T) {
	fixture := newEmployeeGitFixture(t)
	declaration := fixture.declaration(t, fixture.witness(t), employeeTable)
	for _, tc := range []struct {
		name string
		raw  []byte
	}{
		{"trailing newline", append(bytes.Clone(declaration), '\n')},
		{"duplicate member", append([]byte(`{"api_version":"forgeos.governance.declared-delete-data-association/v1",`), declaration[1:]...)},
		{"unknown member", append([]byte(`{"authorized":true,`), declaration[1:]...)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, req := fixture.withAssociation(t, tc.raw)
			if raw, err := Build(req); len(raw) != 0 || err == nil || !strings.Contains(err.Error(), "not exact canonical JSON") {
				t.Fatalf("captured noncanonical input was not rejected: %v", err)
			}
		})
	}
}

func TestCapturedAssociationDoesNotInferUnselectedAsset(t *testing.T) {
	fixture := newEmployeeGitFixture(t)
	_, req := fixture.withAssociation(t, fixture.declaration(t, fixture.witness(t), employeeTable))
	req.Asset = nil
	t.Setenv("PATH", t.TempDir())
	wire, report := buildEmployeeReport(t, req)
	assertEmployeeUnknown(t, report, "declared_data_target_not_observed")
	if err := Replay(wire, req); err != nil {
		t.Fatalf("cold replay for missing asset: %v", err)
	}
}

func TestDeclaredLinkWithoutLexicalTestReference(t *testing.T) {
	fixture := newEmployeeGitFixture(t)
	direct := fixture.witness(t)
	declaration := fixture.declaration(t, direct, employeeTable)
	fixture.write(t, employeeTestPath, []byte(strings.ReplaceAll(employeeTestSource, employeeOperationPath, "/unrelated")))
	_, req := fixture.withAssociation(t, declaration)
	wire, report := buildEmployeeReport(t, req)
	if report.Status != "declared_cross_surface_path_observed" || report.Link == nil ||
		report.Link.Tests == nil || len(report.Link.Tests) != 0 {
		t.Fatal("native empty test references must remain an empty array without suppressing the declaration")
	}
	assertEmployeeKnowledgeLimits(t, report)
	if err := Replay(wire, req); err != nil {
		t.Fatalf("replay without lexical test references: %v", err)
	}
}

func TestAssociationPathsRejectNoncanonicalInventoryNames(t *testing.T) {
	for _, path := range []string{"/association.json", "a//b.json", "../a.json", "a/./b.json", "a\\b.json", "C:a.json", "a\ufeff.json", "a\u061c.json", "a\u2067.json", "a\x1f.json", "a\xff.json", strings.Repeat("a/", 256) + "b.json", strings.Repeat("a", 4096) + ".json"} {
		if validPath(path, ".json") {
			t.Errorf("noncanonical capture path admitted: %q", path)
		}
	}
	if !validPath("employee/关联 数据.json", ".json") {
		t.Fatal("literal Canonical inventory name with non-ASCII scalars rejected")
	}
}
