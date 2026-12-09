package apicontractlexical

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestHTTPExtractsConcreteOperationsAndDirectSchemaRanges(t *testing.T) {
	raw := testHTTPSource(t)
	contract, err := extractHTTPSource(raw)
	if err != nil {
		t.Fatal(err)
	}
	if contract.OpenAPIVersion != "3.1.0" || contract.Version != "0.0.0-proposed" ||
		contract.Title != "Synthetic Taskd contract declaration" || len(contract.Operations) != 2 {
		t.Fatalf("unexpected HTTP contract: %+v", contract)
	}
	gotSchemas := make([]string, 0, len(contract.Schemas))
	for _, schema := range contract.Schemas {
		gotSchemas = append(gotSchemas, schema.Name)
		if !json.Valid([]byte(httpSpan(t, raw, schema.Range))) {
			t.Fatalf("invalid component range for %s", schema.Name)
		}
	}
	if want := []string{"CreateTask", "Task", "TaskList"}; !reflect.DeepEqual(gotSchemas, want) {
		t.Fatalf("schema order = %v, want %v", gotSchemas, want)
	}
	get, post := contract.Operations[0], contract.Operations[1]
	assertTaskdReadDeclaration(t, raw, get)
	assertTaskdWriteDeclaration(t, raw, post)
}

func assertTaskdReadDeclaration(t *testing.T, raw string, get httpOperation) {
	t.Helper()
	if get.Path != "/tasks" || get.Method != "GET" || get.OperationID != "listTasks" ||
		get.RequestBody != nil || len(get.Responses) != 1 || get.Responses[0].Status != "200" {
		t.Fatalf("GET operation = %+v", get)
	}
	if !strings.Contains(httpSpan(t, raw, get.Range), `"operationId": "listTasks"`) {
		t.Fatal("GET operation range not bound to source")
	}
	assertHTTPReference(t, raw, get.Responses[0].Schema, "TaskList", `"type": "array"`)
}

func assertTaskdWriteDeclaration(t *testing.T, raw string, post httpOperation) {
	t.Helper()
	if post.Path != "/tasks" || post.Method != "POST" || post.OperationID != "createTask" ||
		post.RequestBody == nil || !post.RequestBody.RequiredDeclared || !post.RequestBody.Required {
		t.Fatalf("POST operation = %+v", post)
	}
	body := post.RequestBody
	if !strings.Contains(httpSpan(t, raw, body.Range), `"required": true`) {
		t.Fatal("request body range not bound to source")
	}
	assertHTTPReference(t, raw, &body.Schema, "CreateTask", `"required": ["title"]`)
	if len(post.Responses) != 2 || post.Responses[0].Status != "201" ||
		post.Responses[1].Status != "400" || post.Responses[1].Schema != nil {
		t.Fatalf("response declarations = %+v", post.Responses)
	}
	assertHTTPReference(t, raw, post.Responses[0].Schema, "Task", `"required": ["id", "title"]`)
	if !strings.Contains(httpSpan(t, raw, post.Responses[1].Range), "no declared content") {
		t.Fatal("response without declared content lost direct source range")
	}
}

func assertHTTPReference(t *testing.T, raw string, use *httpSchemaUse, name, evidence string) {
	t.Helper()
	want := "#/components/schemas/" + name
	if use == nil || use.Component != name || use.Reference != want || use.MediaType != "application/json" {
		t.Fatalf("reference = %+v, want %s", use, want)
	}
	if got := httpSpan(t, raw, use.ReferenceRange); got != "\""+want+"\"" {
		t.Fatalf("reference byte span = %q", got)
	}
	if !strings.Contains(httpSpan(t, raw, use.ComponentRange), evidence) {
		t.Fatal("range of component declaration not bound to literal schema")
	}
}

func TestHTTPDistinguishesAbsentRequestRequiredAndContent(t *testing.T) {
	raw := testHTTPSource(t)
	contract, err := extractHTTPSource(strings.Replace(raw, `"required": true,`, "", 1))
	if err != nil {
		t.Fatal(err)
	}
	body := contract.Operations[1].RequestBody
	if body == nil || body.Required || body.RequiredDeclared {
		t.Fatalf("default optional body = %+v", body)
	}
	const onlyNoContent = `{"openapi":"3.1.0","info":{"title":"Test","version":"1"},"paths":{"/":{"get":{"operationId":"get","responses":{"204":{"description":"No body declared"}}}}}}`
	without, err := extractHTTPSource(onlyNoContent)
	if err != nil {
		t.Fatal(err)
	}
	if without.Schemas == nil || len(without.Schemas) != 0 || without.Operations[0].Responses[0].Schema != nil {
		t.Fatalf("no-content surface = %+v", without)
	}
}

func TestHTTPRejectsUnsupportedOrAmbiguousDeclarations(t *testing.T) {
	raw := testHTTPSource(t)
	const taskRef = `"#/components/schemas/Task"`
	cases := []struct{ label, before, after string }{
		{"wrong dialect version", `"3.1.0"`, `"3.1.1"`},
		{"mixed dialect", `"openapi":`, `"asyncapi":"3.0.0","openapi":`},
		{"schema dialect override", `"openapi":`, `"jsonSchemaDialect":"https://example.invalid/other","openapi":`},
		{"templated path", `"/tasks"`, `"/tasks/{id}"`},
		{"ambiguous path", `"/tasks"`, `"/other/../tasks"`},
		{"method field", `"post":`, `"POST":`},
		{"operation ID collision", `"createTask"`, `"listTasks"`},
		{"ambiguous duplicate decoded key", `"operationId": "createTask"`, `"operationId":"createTask","operation\u0049d":"alias"`},
		{"missing operation ID", `"operationId": "createTask",`, ""},
		{"non-boolean required", `"required": true,`, `"required": "true",`},
		{"unsupported default status", `"400":`, `"default":`},
		{"unsupported status range", `"400":`, `"4XX":`},
		{"no response description", `"description": "Example response with no declared content"`, ""},
		{"null content unlike absent", `"description": "Example response with no declared content"`, `"description":"example","content":null`},
		{"unsupported media", `"application/json"`, `"application/xml"`},
		{"remote reference", taskRef, `"https://example.invalid/other.json#/components/schemas/Task"`},
		{"relative reference", taskRef, `"other.json#/components/schemas/Task"`},
		{"pointer alias", taskRef, `"#/components/schemas/T%61sk"`},
		{"dangling reference", taskRef, `"#/components/schemas/Unlisted"`},
		{"reference sibling", `"$ref": ` + taskRef, `"$ref": ` + taskRef + `,"title":"alias"`},
		{"direct component alias", `"Task": {`, `"Task": {"$ref":"#/components/schemas/CreateTask",`},
		{"nested component reference", `"items": {`, `"items": {"$dynamicRef":"#external",`},
		{"nested resource boundary", `"items": {`, `"items": {"$id":"https://example.invalid/resource",`},
		{"component type", `"items": {"type": "object"}`, `"items": [{"$schema":"https://example.invalid/other"}]`},
	}
	for _, tc := range cases {
		t.Run(tc.label, func(t *testing.T) {
			if !strings.Contains(raw, tc.before) {
				t.Fatalf("fixture lost replace anchor %q", tc.before)
			}
			if _, err := extractHTTPSource(strings.Replace(raw, tc.before, tc.after, 1)); err == nil {
				t.Fatal("unsupported contract was accepted")
			}
		})
	}
}

func TestHTTPPathSubsetRejectsNonLiteralOrAmbiguousPaths(t *testing.T) {
	for _, good := range []string{"/", "/tasks", "/tasks/", "/more/API-v1.2_~"} {
		if !validHTTPPath(good) {
			t.Errorf("did not accept %q", good)
		}
	}
	for _, bad := range []string{"", "tasks", "//tasks", "/tasks//kids", "/.", "/../tasks", "/x/{id}", "/x?y", "/x#y", "/%41", "/résumé", "/" + strings.Repeat("x", 512)} {
		if validHTTPPath(bad) {
			t.Errorf("accepted %q", bad)
		}
	}
}

func testHTTPSource(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../../../docs/contracts/fixtures/openapi-taskd-contract-source.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func extractHTTPSource(raw string) (httpContract, error) {
	tree, err := parseDocument([]byte(raw))
	if err != nil {
		return httpContract{}, err
	}
	return extractHTTP(tree)
}

func httpSpan(t *testing.T, raw string, span sourceRange) string {
	t.Helper()
	if span.StartByte < 0 || span.EndByte > len(raw) || span.StartByte >= span.EndByte {
		t.Fatalf("invalid source range %+v", span)
	}
	return raw[span.StartByte:span.EndByte]
}
