package apicontractlexical

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestHTTPOperationAndPathBounds(t *testing.T) {
	paths := make(map[string]any, maxHTTPPaths)
	for i := 0; i < maxHTTPPaths; i++ {
		item := make(map[string]any)
		for _, method := range []string{"get", "post", "put", "delete"} {
			item[method] = boundOperation(fmt.Sprintf("%s%d", method, i))
		}
		paths[fmt.Sprintf("/p%d", i)] = item
	}
	result, err := extractHTTPMaps(t, paths, nil)
	if err != nil || len(result.Operations) != maxHTTPOperations {
		t.Fatalf("supported exact operation limit: %d, %v", len(result.Operations), err)
	}
	first := paths["/p0"].(map[string]any)
	first["patch"] = boundOperation("more")
	if _, err := extractHTTPMaps(t, paths, nil); err == nil {
		t.Fatal("operation limit exceeded")
	}
	delete(first, "patch")
	paths["/extra"] = map[string]any{"get": boundOperation("extra")}
	if _, err := extractHTTPMaps(t, paths, nil); err == nil {
		t.Fatal("path limit exceeded")
	}
}

func TestHTTPSchemaAndResponseBounds(t *testing.T) {
	responses := make(map[string]any, maxHTTPResponses)
	schemas := make(map[string]any, maxHTTPSchemas)
	for i := 0; i < maxHTTPResponses; i++ {
		responses[fmt.Sprint(200+i)] = map[string]any{"description": "example"}
	}
	for i := 0; i < maxHTTPSchemas; i++ {
		schemas[fmt.Sprintf("S%d", i)] = true
	}
	operation := map[string]any{"operationId": "list", "responses": responses}
	paths := map[string]any{"/things": map[string]any{"get": operation}}
	result, err := extractHTTPMaps(t, paths, schemas)
	if err != nil || len(result.Schemas) != maxHTTPSchemas ||
		len(result.Operations[0].Responses) != maxHTTPResponses {
		t.Fatalf("supported exact schema and response limits: %d, %v", len(result.Schemas), err)
	}
	schemas["Extra"] = false
	if _, err := extractHTTPMaps(t, paths, schemas); err == nil {
		t.Fatal("schema declaration limit exceeded")
	}
	delete(schemas, "Extra")
	responses["599"] = map[string]any{"description": "example"}
	if _, err := extractHTTPMaps(t, paths, schemas); err == nil {
		t.Fatal("response limit exceeded")
	}
}

func extractHTTPMaps(t *testing.T, paths, schemas map[string]any) (httpContract, error) {
	t.Helper()
	doc := map[string]any{
		"openapi": "3.1.0", "info": map[string]string{"title": "Test fixture", "version": "1"},
		"paths": paths,
	}
	if schemas != nil {
		doc["components"] = map[string]any{"schemas": schemas}
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return extractHTTPSource(string(raw))
}

func boundOperation(id string) map[string]any {
	return map[string]any{
		"operationId": id,
		"responses":   map[string]any{"204": map[string]string{"description": "example"}},
	}
}
