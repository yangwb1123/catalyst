package apicontractlexical

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
)

type httpComponentWitness struct {
	BodySHA256 string      `json:"body_sha256"`
	Range      sourceRange `json:"range"`
}

type httpComponentDelta struct {
	Baseline  *httpComponentWitness `json:"baseline"`
	Candidate *httpComponentWitness `json:"candidate"`
	Name      string                `json:"name"`
	Status    string                `json:"status"`
}

type httpComponentSlice struct {
	body []byte
	span sourceRange
}

// compareHTTPComponents compares the complete declared component inventory,
// including unused schema names. A row supplies only byte-drift evidence;
// no component body is interpreted as a schema or compatibility ruling.
func compareHTTPComponents(before []httpSchema, beforeRaw []byte, after []httpSchema, afterRaw []byte) ([]httpComponentDelta, error) {
	baseline, err := indexHTTPComponents(before, beforeRaw)
	if err != nil {
		return nil, fmt.Errorf("baseline components: %w", err)
	}
	candidate, err := indexHTTPComponents(after, afterRaw)
	if err != nil {
		return nil, fmt.Errorf("candidate components: %w", err)
	}
	names := make([]string, 0, len(baseline)+len(candidate))
	for name := range baseline {
		names = append(names, name)
	}
	for name := range candidate {
		if _, exists := baseline[name]; !exists {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	deltas := make([]httpComponentDelta, 0, len(names))
	for _, name := range names {
		left, right := baseline[name], candidate[name]
		if bytes.Equal(left.body, right.body) {
			continue
		}
		row := httpComponentDelta{Name: name, Baseline: left.witness(), Candidate: right.witness(), Status: "changed_bytes"}
		if row.Baseline == nil {
			row.Status = "added"
		} else if row.Candidate == nil {
			row.Status = "removed"
		}
		deltas = append(deltas, row)
	}
	return deltas, nil
}

func (value httpComponentSlice) witness() *httpComponentWitness {
	if value.body == nil {
		return nil
	}
	return &httpComponentWitness{BodySHA256: rawDigest(value.body), Range: value.span}
}

func indexHTTPComponents(schemas []httpSchema, raw []byte) (map[string]httpComponentSlice, error) {
	if len(schemas) > maxHTTPSchemas || len(raw) > maxDocumentBytes {
		return nil, fmt.Errorf("OpenAPI component witnesses exceed native bounds")
	}
	index := make(map[string]httpComponentSlice, len(schemas))
	spans := make([]sourceRange, 0, len(schemas))
	for _, schema := range schemas {
		span := schema.Range
		if !validHTTPIdentifier(schema.Name) || span.StartByte < 0 || span.EndByte <= span.StartByte || span.EndByte > len(raw) {
			return nil, fmt.Errorf("invalid OpenAPI component name or source range")
		}
		if _, exists := index[schema.Name]; exists {
			return nil, fmt.Errorf("duplicate OpenAPI component witness")
		}
		index[schema.Name] = httpComponentSlice{body: raw[span.StartByte:span.EndByte], span: span}
		spans = append(spans, span)
	}
	slices.SortFunc(spans, func(a, b sourceRange) int { return cmp.Compare(a.StartByte, b.StartByte) })
	for i, span := range spans {
		if i > 0 && spans[i-1].EndByte > span.StartByte {
			return nil, fmt.Errorf("overlapping OpenAPI component witnesses")
		}
		if !validHTTPComponentBody(raw[span.StartByte:span.EndByte]) {
			return nil, fmt.Errorf("invalid exact OpenAPI component body")
		}
	}
	return index, nil
}

func validHTTPComponentBody(body []byte) bool {
	if bytes.Equal(body, []byte("true")) || bytes.Equal(body, []byte("false")) {
		return true
	}
	return len(body) > 0 && body[0] == '{' && body[len(body)-1] == '}' && json.Valid(body)
}
