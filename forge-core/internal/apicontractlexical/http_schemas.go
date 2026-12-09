package apicontractlexical

import (
	"fmt"
	"strings"
)

const (
	httpLocalSchemaRoot = "#/components/schemas/"
	httpJSONMedia       = "application/json"
	maxHTTPSchemas      = 256
)

type httpSchema struct {
	Name  string      `json:"name"`
	Range sourceRange `json:"range"`
}

type httpSchemaUse struct {
	Component      string      `json:"component"`
	ComponentRange sourceRange `json:"component_range"`
	MediaType      string      `json:"media_type"`
	Reference      string      `json:"reference"`
	ReferenceRange sourceRange `json:"reference_range"`
}

func httpSchemas(components *jsonNode) ([]httpSchema, error) {
	declared := make([]httpSchema, 0)
	if components == nil {
		return declared, nil
	}
	if !components.is(objectJSON) || !components.only("schemas") {
		return nil, fmt.Errorf("unsupported OpenAPI components declaration")
	}
	schemas := components.at("schemas")
	if schemas == nil {
		return declared, nil
	}
	if !schemas.is(objectJSON) || len(schemas.object) > maxHTTPSchemas {
		return nil, fmt.Errorf("OpenAPI components.schemas must be an object within bounds")
	}
	for _, name := range schemas.keys() {
		schema := schemas.at(name)
		if !validHTTPIdentifier(name) || (!schema.is(objectJSON) && !schema.is(boolJSON)) ||
			!standaloneHTTPSchema(schema) {
			return nil, fmt.Errorf("unsupported or reference-bearing OpenAPI component schema")
		}
		declared = append(declared, httpSchema{Name: name, Range: schema.rangeInSource})
	}
	return declared, nil
}

// Component bodies remain opaque. Conservatively forbid reference/resource
// scope markers even in an uninterpreted nested object, without resolving them.
func standaloneHTTPSchema(node *jsonNode) bool {
	for key, child := range node.object {
		switch key {
		case "$ref", "$dynamicRef", "$recursiveRef", "$id", "$schema", "$anchor", "$dynamicAnchor", "$recursiveAnchor":
			return false
		}
		if !standaloneHTTPSchema(child) {
			return false
		}
	}
	for _, child := range node.array {
		if !standaloneHTTPSchema(child) {
			return false
		}
	}
	return true
}

func readHTTPJSONContent(content *jsonNode, schemas map[string]sourceRange) (httpSchemaUse, error) {
	media := content.at(httpJSONMedia)
	schema := media.at("schema")
	reference := schema.at("$ref")
	if !content.is(objectJSON) || !content.only(httpJSONMedia) ||
		!media.is(objectJSON) || !media.only("schema") ||
		!schema.is(objectJSON) || !schema.only("$ref") || !reference.is(stringJSON) {
		return httpSchemaUse{}, fmt.Errorf("OpenAPI content requires a single direct JSON component reference")
	}
	name, prefix := strings.CutPrefix(reference.text, httpLocalSchemaRoot)
	rangeInSource, exists := schemas[name]
	if !prefix || !validHTTPIdentifier(name) || !exists {
		return httpSchemaUse{}, fmt.Errorf("OpenAPI content reference does not name a declared local component")
	}
	return httpSchemaUse{
		Component: name, ComponentRange: rangeInSource, MediaType: httpJSONMedia,
		Reference: reference.text, ReferenceRange: reference.rangeInSource,
	}, nil
}

func validHTTPIdentifier(text string) bool {
	if len(text) == 0 || len(text) > 128 {
		return false
	}
	for i := 0; i < len(text); i++ {
		if !httpIdentifierByte(text[i]) {
			return false
		}
	}
	return true
}

func httpIdentifierByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' ||
		c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-'
}
