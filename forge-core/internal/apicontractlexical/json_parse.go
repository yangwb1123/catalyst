package apicontractlexical

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"unicode/utf8"
)

const (
	maxDocumentBytes = 512 << 10
	maxStringBytes   = 16 << 10
	maxNumberBytes   = 128
	maxDepth         = 64
	maxTokens        = 32_768
)

type documentParser struct {
	decoder *json.Decoder
	raw     []byte
	remain  int
}

// parseDocument reconstructs one bounded JSON object with exact original
// offsets. It rejects duplicate decoded member names and unsupported scalars;
// it neither normalizes the input nor evaluates the declarations.
func parseDocument(raw []byte) (*jsonNode, error) {
	if len(raw) == 0 || len(raw) > maxDocumentBytes || !utf8.Valid(raw) {
		return nil, fmt.Errorf("contract source is not bounded UTF-8 JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	parser := documentParser{decoder: decoder, raw: raw, remain: maxTokens}
	result, err := parser.value(1)
	if err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF || !result.is(objectJSON) {
		return nil, fmt.Errorf("contract source must be exactly one JSON object")
	}
	return result, nil
}

func (p *documentParser) token() (json.Token, sourceRange, error) {
	if p.remain == 0 {
		return nil, sourceRange{}, fmt.Errorf("contract source exceeds JSON token bound")
	}
	p.remain--
	start := int(p.decoder.InputOffset())
	token, err := p.decoder.Token()
	if err != nil {
		return nil, sourceRange{}, fmt.Errorf("invalid JSON contract token at byte %d", start)
	}
	end := int(p.decoder.InputOffset())
	for start < end && jsonSeparator(p.raw[start]) {
		start++
	}
	if start >= end || end > len(p.raw) {
		return nil, sourceRange{}, fmt.Errorf("invalid JSON contract token source range")
	}
	return token, sourceRange{StartByte: start, EndByte: end}, nil
}

func jsonSeparator(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == ':' || c == ','
}

func (p *documentParser) value(depth int) (*jsonNode, error) {
	if depth > maxDepth {
		return nil, fmt.Errorf("contract source exceeds JSON nesting bound")
	}
	token, span, err := p.token()
	if err != nil {
		return nil, err
	}
	value := &jsonNode{rangeInSource: span}
	switch actual := token.(type) {
	case json.Delim:
		return p.collection(value, actual, depth)
	case string:
		if !supportedJSONText(actual) {
			return nil, fmt.Errorf("unsupported JSON string at byte %d", span.StartByte)
		}
		value.kind, value.text = stringJSON, actual
	case json.Number:
		if len(actual) > maxNumberBytes {
			return nil, fmt.Errorf("oversized JSON number at byte %d", span.StartByte)
		}
		value.kind, value.text = numberJSON, string(actual)
	case bool:
		value.kind, value.truth = boolJSON, actual
	case nil:
		value.kind = nullJSON
	default:
		return nil, fmt.Errorf("unsupported JSON contract token")
	}
	return value, nil
}

func (p *documentParser) collection(value *jsonNode, start json.Delim, depth int) (*jsonNode, error) {
	var end json.Delim
	switch start {
	case '{':
		value.kind, value.object, end = objectJSON, make(map[string]*jsonNode), '}'
		for p.decoder.More() {
			if err := p.member(value.object, depth+1); err != nil {
				return nil, err
			}
		}
	case '[':
		value.kind, value.array, end = arrayJSON, []*jsonNode{}, ']'
		for p.decoder.More() {
			item, err := p.value(depth + 1)
			if err != nil {
				return nil, err
			}
			value.array = append(value.array, item)
		}
	default:
		return nil, fmt.Errorf("unexpected JSON contract delimiter")
	}
	token, span, err := p.token()
	if err != nil || token != end {
		return nil, fmt.Errorf("invalid JSON contract collection terminator")
	}
	value.rangeInSource.EndByte = span.EndByte
	return value, nil
}

func (p *documentParser) member(fields map[string]*jsonNode, depth int) error {
	token, span, err := p.token()
	if err != nil {
		return err
	}
	name, ok := token.(string)
	if !ok || !supportedJSONText(name) {
		return fmt.Errorf("invalid JSON object member at byte %d", span.StartByte)
	}
	if fields[name] != nil {
		return fmt.Errorf("duplicate JSON object member at byte %d", span.StartByte)
	}
	child, err := p.value(depth)
	if err != nil {
		return err
	}
	fields[name] = child
	return nil
}
