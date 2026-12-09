package sourcealignedindex

import (
	"strings"
	"testing"

	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/projectsnapshot"
)

const (
	testAssociationPath = "examples/go-taskd/contracts/route-openapi.json"
	testAssociation     = `{"api_version":"forgeos.governance.declared-openapi-go-association/v1",` +
		`"contract_path":"docs/contracts/fixtures/openapi-taskd-contract-source.json",` +
		`"contract_selector":{"method":"GET","operation_id":"listTasks","path":"/tasks"},` +
		`"go_selector":{"constructor_name":"New","constructor_package":"example/taskd/internal/httpapi",` +
		`"method":"GET","mux_pattern":"/tasks"}}`
)

func TestRouteAssociationBindsExactCapturedSource(t *testing.T) {
	raw := []byte(testAssociation)
	source := associationEntry(raw)
	got, proof, err := bindRouteDeclaration([]projectsnapshot.Entry{source}, testAssociationPath, raw)
	if err != nil || proof == nil {
		t.Fatalf("admitted declaration rejected: %v", err)
	}
	query := golexicalhttp.Query{
		ConstructorName: "New", ConstructorPackage: "example/taskd/internal/httpapi",
		Method: "GET", MuxPattern: "/tasks",
	}
	if got.APIVersion != bindingAPI || got.ContractPath != "docs/contracts/fixtures/openapi-taskd-contract-source.json" ||
		got.GoSelector != query || got.ContractSelector != (ContractOperation{"GET", "listTasks", "/tasks"}) {
		t.Fatalf("wrong explicit selectors: %+v", got)
	}
	if proof.Path != source.Path || proof.EntrySHA256 != source.EntrySHA256 ||
		proof.PathSHA256 != source.PathSHA256 || proof.ContentSHA256 != *source.ContentSHA256 ||
		proof.Bytes != source.Bytes || proof.StartByte != 0 || proof.EndByte != len(raw) {
		t.Fatalf("inexact captured association evidence: %+v", proof)
	}
}

func TestRouteAssociationAbsentIsNotAnInvalidClaim(t *testing.T) {
	cases := []struct {
		path    string
		entries []projectsnapshot.Entry
	}{
		{},
		{path: testAssociationPath},
		{path: testAssociationPath, entries: []projectsnapshot.Entry{{Path: testAssociationPath, Kind: "tracked_absent"}}},
	}
	for _, item := range cases {
		got, proof, err := bindRouteDeclaration(item.entries, item.path, nil)
		if err != nil || proof != nil || got != (declaredBinding{}) {
			t.Fatalf("unobserved declaration fabricated an association or error: %+v, %+v, %v", got, proof, err)
		}
	}
}

func TestRouteAssociationRejectsPreimageAndSourceFailures(t *testing.T) {
	raw := []byte(testAssociation)
	entry := associationEntry(raw)
	wrongLength := entry
	wrongLength.Bytes--
	cases := []struct {
		name, path string
		entries    []projectsnapshot.Entry
		raw        []byte
	}{
		{"missing", testAssociationPath, nil, raw},
		{"preimage omitted", testAssociationPath, []projectsnapshot.Entry{entry}, nil},
		{"same size modified", testAssociationPath, []projectsnapshot.Entry{entry},
			[]byte(strings.Replace(testAssociation, "listTasks", "scanTasks", 1))},
		{"wrong bytes", testAssociationPath, []projectsnapshot.Entry{wrongLength}, raw},
		{"wrong kind", testAssociationPath,
			[]projectsnapshot.Entry{{Path: testAssociationPath, Kind: "tracked_absent"}}, raw},
		{"ambiguous entries", testAssociationPath, []projectsnapshot.Entry{entry, entry}, raw},
		{"same bytes other path", "different/path.json", []projectsnapshot.Entry{entry}, raw},
		{"path omitted", "", []projectsnapshot.Entry{entry}, raw},
		{"traversal path", "../binding.json", nil, nil},
		{"too many bytes", testAssociationPath, nil, make([]byte, maxBindingBytes+1)},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			got, proof, err := bindRouteDeclaration(item.entries, item.path, item.raw)
			if err == nil || proof != nil || got != (declaredBinding{}) {
				t.Fatalf("inexact source not rejected: %+v, %+v, %v", got, proof, err)
			}
		})
	}
}

func TestRouteAssociationRejectsUnclosedShapesAndSelectorDisagreement(t *testing.T) {
	cases := map[string]string{
		"noncompact":      " " + testAssociation,
		"trailing":        testAssociation + "\n",
		"two values":      testAssociation + "{}",
		"duplicate":       strings.Replace(testAssociation, `"method":"GET"`, `"method":"GET","method":"GET"`, 1),
		"unknown field":   strings.Replace(testAssociation, `"method":"GET"`, `"note":"not evidence","method":"GET"`, 1),
		"escaped key":     strings.Replace(testAssociation, `"method"`, `"m\u0065thod"`, 1),
		"version drift":   strings.Replace(testAssociation, "/v1", "/v2", 1),
		"method mismatch": strings.Replace(testAssociation, `"method":"GET"`, `"method":"POST"`, 1),
		"path mismatch":   strings.Replace(testAssociation, `"path":"/tasks"`, `"path":"/tasks/"`, 1),
		"foreign id":      strings.Replace(testAssociation, "listTasks", "list/tasks", 1),
		"identifier cap":  strings.Replace(testAssociation, "listTasks", strings.Repeat("a", maxOperationIDLen+1), 1),
		"absolute path":   strings.Replace(testAssociation, "docs/contracts", "/docs/contracts", 1),
		"template":        strings.ReplaceAll(testAssociation, `/tasks"`, `/tasks/{id}"`),
		"invalid Go":      strings.Replace(testAssociation, `"New"`, `"New/alt"`, 1),
		"null":            "null",
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			raw := []byte(source)
			got, proof, err := bindRouteDeclaration([]projectsnapshot.Entry{associationEntry(raw)}, testAssociationPath, raw)
			if err == nil || proof != nil || got != (declaredBinding{}) {
				t.Fatalf("malformed captured declaration not rejected: %+v, %+v, %v", got, proof, err)
			}
		})
	}
}

func TestContractOperationValidationUsesExactBoundedLiteralSelectors(t *testing.T) {
	for _, valid := range []ContractOperation{
		{"GET", "get", "/"}, {"HEAD", "Head-1._", "/tasks/"},
		{"POST", strings.Repeat("A", maxOperationIDLen), "/" + strings.Repeat("x", maxContractPathLen-1)},
	} {
		if !validContractOperation(valid) {
			t.Fatalf("valid literal selector rejected: %+v", valid)
		}
	}
	for _, invalid := range []ContractOperation{
		{"get", "get", "/"}, {"CONNECT", "connect", "/"}, {"GET", "", "/"},
		{"GET", "name space", "/"}, {"GET", "get", ""}, {"GET", "get", "//tasks"},
		{"GET", "get", "/tasks/../all"}, {"GET", "get", "/tasks/./all"}, {"GET", "get", "/%74asks"},
		{"GET", "get", "/tasks?x=1"}, {"GET", "get", "/{id}"},
		{"GET", "get", "/" + strings.Repeat("x", maxContractPathLen)},
	} {
		if validContractOperation(invalid) {
			t.Fatalf("invalid literal selector accepted: %+v", invalid)
		}
	}
}

func associationEntry(raw []byte) projectsnapshot.Entry {
	sum := rawDigest(raw)
	return projectsnapshot.Entry{
		Bytes: int64(len(raw)), ContentSHA256: &sum, Kind: "regular", Path: testAssociationPath,
		EntrySHA256: strings.Repeat("a", 64), PathSHA256: strings.Repeat("b", 64),
	}
}
