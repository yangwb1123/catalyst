package apicontractlexical

import (
	"fmt"
	"strconv"
	"strings"
)

const (
	eventSchemaDialect = "https://json-schema.org/draft/2020-12/schema"
	maxEventFieldCount = 128
)

type eventContract struct {
	EventType          string       `json:"event_type"`
	EventTypeRange     sourceRange  `json:"event_type_range"`
	Fields             []eventField `json:"fields"`
	Range              sourceRange  `json:"range"`
	SchemaID           string       `json:"schema_id"`
	SchemaIDRange      sourceRange  `json:"schema_id_range"`
	SchemaURI          string       `json:"schema_uri"`
	SchemaURIRange     sourceRange  `json:"schema_uri_range"`
	SchemaVersion      uint32       `json:"schema_version"`
	SchemaVersionRange sourceRange  `json:"schema_version_range"`
}

// A property range covers the exact declared definition value, not an
// evaluated subschema. RequiredRange covers its direct required-array token.
type eventField struct {
	Name          string       `json:"name"`
	PropertyRange sourceRange  `json:"property_range"`
	Required      bool         `json:"required"`
	RequiredRange *sourceRange `json:"required_range"`
}

// extractEvent recognizes a direct, closed object with three exact required
// singleton discriminators. It is not a general JSON Schema validator:
// property bodies are opaque, and references are never retrieved or evaluated.
func extractEvent(root *jsonNode) (eventContract, error) {
	if err := checkEventHeader(root); err != nil {
		return eventContract{}, err
	}
	properties := root.at("properties")
	fields, err := extractEventFields(properties, root.at("required"))
	if err != nil {
		return eventContract{}, err
	}
	eventType, schemaID, version := eventDiscriminators(properties, fields)
	if !eventType.is(stringJSON) || !validEventName(eventType.text) ||
		!schemaID.is(stringJSON) || schemaID.text != eventType.text || !version.is(numberJSON) {
		return eventContract{}, fmt.Errorf("event schema discriminators must be agreeing direct required singleton constants")
	}
	versionValue, err := strconv.ParseUint(version.text, 10, 32)
	if err != nil || versionValue == 0 || strconv.FormatUint(versionValue, 10) != version.text {
		return eventContract{}, fmt.Errorf("event schema version is not a bounded positive plain decimal integer")
	}
	uri := root.at("$id")
	return eventContract{
		EventType: eventType.text, EventTypeRange: eventType.rangeInSource,
		Fields: fields, Range: root.rangeInSource,
		SchemaID: schemaID.text, SchemaIDRange: schemaID.rangeInSource,
		SchemaURI: uri.text, SchemaURIRange: uri.rangeInSource,
		SchemaVersion: uint32(versionValue), SchemaVersionRange: version.rangeInSource,
	}, nil
}

func checkEventHeader(root *jsonNode) error {
	if !root.is(objectJSON) || !root.only("$schema", "$id", "title", "description",
		"type", "additionalProperties", "required", "properties") {
		return fmt.Errorf("unsupported event schema root declaration")
	}
	dialect, id, shape, openness := root.at("$schema"), root.at("$id"), root.at("type"), root.at("additionalProperties")
	if !dialect.is(stringJSON) || dialect.text != eventSchemaDialect ||
		!id.is(stringJSON) || !validEventSchemaURI(id.text) ||
		!shape.is(stringJSON) || shape.text != "object" ||
		!openness.is(boolJSON) || openness.truth {
		return fmt.Errorf("event schema must declare the supported dialect, a bounded identifier and a direct closed object")
	}
	for _, name := range []string{"title", "description"} {
		if value := root.at(name); value != nil && (!value.is(stringJSON) || len(value.text) > 4096) {
			return fmt.Errorf("event schema annotation is not a bounded string")
		}
	}
	return nil
}

func extractEventFields(properties, required *jsonNode) ([]eventField, error) {
	if !properties.is(objectJSON) || len(properties.object) < 3 || len(properties.object) > maxEventFieldCount ||
		!required.is(arrayJSON) || len(required.array) < 3 || len(required.array) > len(properties.object) {
		return nil, fmt.Errorf("event schema requires bounded direct properties and required fields")
	}
	requiredRanges := make(map[string]sourceRange, len(required.array))
	for _, member := range required.array {
		if !member.is(stringJSON) || properties.at(member.text) == nil {
			return nil, fmt.Errorf("event schema required field has no exact property declaration")
		}
		if _, duplicate := requiredRanges[member.text]; duplicate {
			return nil, fmt.Errorf("event schema repeats a required field")
		}
		requiredRanges[member.text] = member.rangeInSource
	}
	fields := make([]eventField, 0, len(properties.object))
	for _, name := range properties.keys() {
		if !eventNameSegment(name, 64) || !properties.at(name).is(objectJSON) {
			return nil, fmt.Errorf("event schema property is not a bounded named object definition")
		}
		field := eventField{Name: name, PropertyRange: properties.at(name).rangeInSource}
		if span, exists := requiredRanges[name]; exists {
			field.Required, field.RequiredRange = true, &span
		}
		fields = append(fields, field)
	}
	return fields, nil
}

func eventDiscriminators(properties *jsonNode, fields []eventField) (eventType, schemaID, version *jsonNode) {
	for _, field := range fields {
		switch field.Name {
		case "event_type":
			eventType = eventRequiredConstant(properties.at(field.Name), field.Required)
		case "schema_id":
			schemaID = eventRequiredConstant(properties.at(field.Name), field.Required)
		case "schema_version":
			version = eventRequiredConstant(properties.at(field.Name), field.Required)
		}
	}
	return eventType, schemaID, version
}

func eventRequiredConstant(property *jsonNode, required bool) *jsonNode {
	if !required || !property.is(objectJSON) || len(property.object) != 1 {
		return nil
	}
	return property.at("const")
}

func validEventName(value string) bool {
	if value == "" || len(value) > 160 {
		return false
	}
	segments := strings.Split(value, ".")
	if len(segments) < 2 || len(segments) > 8 {
		return false
	}
	for _, segment := range segments {
		if !eventNameSegment(segment, 64) {
			return false
		}
	}
	return true
}

func eventNameSegment(value string, maxLength int) bool {
	if value == "" || len(value) > maxLength || value[0] < 'a' || value[0] > 'z' {
		return false
	}
	for _, b := range []byte(value) {
		if !(b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '_') {
			return false
		}
	}
	return true
}

// Treat $id only as a literal profile token; no resolution, trust or
// network meaning follows. The admitted token form avoids URL ambiguity.
func validEventSchemaURI(value string) bool {
	if len(value) > 512 {
		return false
	}
	tail, ok := strings.CutPrefix(value, "https://")
	if !ok {
		return false
	}
	host, path, ok := strings.Cut(tail, "/")
	if !ok || len(host) > 253 || !strings.Contains(host, ".") {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' ||
			!eventURIChars(label, "-") {
			return false
		}
	}
	for _, segment := range strings.Split(path, "/") {
		if segment == "" || segment == "." || segment == ".." || !eventURIChars(segment, "-._") {
			return false
		}
	}
	return true
}

func eventURIChars(value, special string) bool {
	for _, b := range []byte(value) {
		if !(b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || strings.ContainsRune(special, rune(b))) {
			return false
		}
	}
	return true
}
