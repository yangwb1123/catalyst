package apicontractlexical

import (
	"fmt"
	"strings"
	"unicode"
)

const (
	supportedOpenAPIVersion = "3.1.0"
	maxHTTPPaths            = 128
	maxHTTPOperations       = 512
	maxHTTPResponses        = 50
)

type httpContract struct {
	OpenAPIVersion string          `json:"openapi_version"`
	Operations     []httpOperation `json:"operations"`
	Schemas        []httpSchema    `json:"schemas"`
	Title          string          `json:"title"`
	Version        string          `json:"version"`
}

type httpOperation struct {
	Method      string           `json:"method"`
	OperationID string           `json:"operation_id"`
	Path        string           `json:"path"`
	Range       sourceRange      `json:"range"`
	RequestBody *httpRequestBody `json:"request_body"`
	Responses   []httpResponse   `json:"responses"`
}

type httpRequestBody struct {
	Range            sourceRange   `json:"range"`
	Required         bool          `json:"required"`
	RequiredDeclared bool          `json:"required_declared"`
	Schema           httpSchemaUse `json:"schema"`
}

type httpResponse struct {
	Range  sourceRange    `json:"range"`
	Schema *httpSchemaUse `json:"schema"`
	Status string         `json:"status"`
}

// extractHTTP reports only literal declarations from a closed OpenAPI 3.1.0
// JSON subset. It does not validate or execute a server or instance schema.
func extractHTTP(root *jsonNode) (httpContract, error) {
	dialect := root.at("openapi")
	if !root.is(objectJSON) || !root.only("openapi", "info", "paths", "components") ||
		!dialect.is(stringJSON) || dialect.text != supportedOpenAPIVersion {
		return httpContract{}, fmt.Errorf("unsupported OpenAPI document fields or version")
	}
	title, version, err := httpInfo(root.at("info"))
	if err != nil {
		return httpContract{}, err
	}
	schemas, err := httpSchemas(root.at("components"))
	if err != nil {
		return httpContract{}, err
	}
	operations, err := httpOperations(root.at("paths"), schemas)
	if err != nil {
		return httpContract{}, err
	}
	return httpContract{
		OpenAPIVersion: supportedOpenAPIVersion, Operations: operations,
		Schemas: schemas, Title: title, Version: version,
	}, nil
}

func httpInfo(info *jsonNode) (string, string, error) {
	title, version := info.at("title"), info.at("version")
	if !info.is(objectJSON) || !info.only("title", "version", "summary", "description") ||
		!validHTTPText(title, 256) || !validHTTPText(version, 128) || !validHTTPAnnotations(info) {
		return "", "", fmt.Errorf("unsupported OpenAPI info declaration")
	}
	return title.text, version.text, nil
}

func validHTTPAnnotations(node *jsonNode) bool {
	for _, key := range []string{"description", "summary"} {
		if annotation := node.at(key); annotation != nil && !validHTTPText(annotation, 4096) {
			return false
		}
	}
	return true
}

func validHTTPText(node *jsonNode, limit int) bool {
	if !node.is(stringJSON) || len(node.text) > limit || strings.TrimSpace(node.text) == "" {
		return false
	}
	for _, c := range node.text {
		if unicode.IsControl(c) || unicode.In(c, unicode.Cf, unicode.Zl, unicode.Zp) {
			return false
		}
	}
	return true
}

func httpOperations(paths *jsonNode, schemas []httpSchema) ([]httpOperation, error) {
	if !paths.is(objectJSON) || len(paths.object) < 1 || len(paths.object) > maxHTTPPaths {
		return nil, fmt.Errorf("OpenAPI paths must be nonempty and bounded")
	}
	index := make(map[string]sourceRange, len(schemas))
	for _, schema := range schemas {
		index[schema.Name] = schema.Range
	}
	operations := make([]httpOperation, 0)
	ids := make(map[string]bool)
	for _, path := range paths.keys() {
		item := paths.at(path)
		if !validHTTPPath(path) || !item.is(objectJSON) || len(item.object) == 0 {
			return nil, fmt.Errorf("unsupported or empty concrete OpenAPI path item")
		}
		for _, method := range item.keys() {
			if !validHTTPMethod(method) || len(operations) == maxHTTPOperations {
				return nil, fmt.Errorf("unsupported OpenAPI path item fields or operation count")
			}
			operation, err := readHTTPOperation(path, method, item.at(method), index)
			if err != nil {
				return nil, err
			}
			if ids[operation.OperationID] {
				return nil, fmt.Errorf("OpenAPI operationId must be globally unique")
			}
			ids[operation.OperationID] = true
			operations = append(operations, operation)
		}
	}
	return operations, nil
}

func validHTTPPath(path string) bool {
	if !strings.HasPrefix(path, "/") || len(path) > 512 || strings.Contains(path, "//") {
		return false
	}
	for _, component := range strings.Split(path[1:], "/") {
		if component == "." || component == ".." {
			return false
		}
		for i := 0; i < len(component); i++ {
			if !httpIdentifierByte(component[i]) && component[i] != '~' {
				return false
			}
		}
	}
	return true
}

func validHTTPMethod(method string) bool {
	switch method {
	case "get", "put", "post", "delete", "options", "head", "patch", "trace":
		return true
	}
	return false
}

func readHTTPOperation(
	path, method string, node *jsonNode, schemas map[string]sourceRange,
) (httpOperation, error) {
	id := node.at("operationId")
	if !node.is(objectJSON) || !node.only("operationId", "responses", "requestBody", "summary", "description") ||
		!id.is(stringJSON) || !validHTTPIdentifier(id.text) || !validHTTPAnnotations(node) {
		return httpOperation{}, fmt.Errorf("unsupported OpenAPI operation declaration")
	}
	request, err := readHTTPRequest(method, node.at("requestBody"), schemas)
	if err != nil {
		return httpOperation{}, err
	}
	responses, err := readHTTPResponses(node.at("responses"), schemas)
	if err != nil {
		return httpOperation{}, err
	}
	return httpOperation{
		Method: strings.ToUpper(method), OperationID: id.text, Path: path,
		Range: node.rangeInSource, RequestBody: request, Responses: responses,
	}, nil
}

func readHTTPRequest(
	method string, request *jsonNode, schemas map[string]sourceRange,
) (*httpRequestBody, error) {
	if request == nil {
		return nil, nil
	}
	if method != "post" && method != "put" && method != "patch" {
		return nil, fmt.Errorf("unsupported method for OpenAPI requestBody")
	}
	if !request.is(objectJSON) || !request.only("content", "description", "required") || !validHTTPAnnotations(request) {
		return nil, fmt.Errorf("unsupported OpenAPI requestBody declaration")
	}
	content, err := readHTTPJSONContent(request.at("content"), schemas)
	if err != nil {
		return nil, err
	}
	required := request.at("required")
	body := &httpRequestBody{Range: request.rangeInSource, Schema: content}
	if required != nil {
		if !required.is(boolJSON) {
			return nil, fmt.Errorf("OpenAPI requestBody.required must be a boolean")
		}
		body.Required, body.RequiredDeclared = required.truth, true
	}
	return body, nil
}

func readHTTPResponses(responses *jsonNode, schemas map[string]sourceRange) ([]httpResponse, error) {
	if !responses.is(objectJSON) || len(responses.object) < 1 || len(responses.object) > maxHTTPResponses {
		return nil, fmt.Errorf("OpenAPI responses must be nonempty and bounded")
	}
	result := make([]httpResponse, 0, len(responses.object))
	for _, status := range responses.keys() {
		response := responses.at(status)
		if !validHTTPStatus(status) || !response.is(objectJSON) || !response.only("description", "content") ||
			!validHTTPText(response.at("description"), 4096) {
			return nil, fmt.Errorf("unsupported OpenAPI response declaration")
		}
		projected := httpResponse{Range: response.rangeInSource, Status: status}
		if content := response.at("content"); content != nil {
			schema, err := readHTTPJSONContent(content, schemas)
			if err != nil {
				return nil, err
			}
			projected.Schema = &schema
		}
		result = append(result, projected)
	}
	return result, nil
}

func validHTTPStatus(status string) bool {
	return len(status) == 3 && status[0] >= '1' && status[0] <= '5' &&
		status[1] >= '0' && status[1] <= '9' && status[2] >= '0' && status[2] <= '9'
}
