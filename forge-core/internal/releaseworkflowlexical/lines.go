package releaseworkflowlexical

import (
	"bytes"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxSourceBytes = 64 << 10
	maxLines       = 512
	maxLineBytes   = 2048
	maxIndent      = 6
)

type sourceRange struct {
	EndByte   int `json:"end_byte"`
	StartByte int `json:"start_byte"`
}

type sourceLine struct {
	text   string
	start  int
	indent int
	number int
}

func (l sourceLine) trivia() bool {
	return l.text == "" || strings.HasPrefix(l.text, "#")
}

func splitWorkflowSource(raw []byte) ([]sourceLine, error) {
	if len(raw) == 0 || len(raw) > maxSourceBytes || raw[len(raw)-1] != '\n' || !utf8.Valid(raw) {
		return nil, fmt.Errorf("deploy source requires bounded UTF-8 and a terminal LF")
	}
	if bytes.Count(raw, []byte{'\n'}) > maxLines {
		return nil, fmt.Errorf("deploy source exceeds line count bound")
	}
	lines := make([]sourceLine, 0, bytes.Count(raw, []byte{'\n'}))
	offset := 0
	for i, part := range bytes.Split(raw[:len(raw)-1], []byte{'\n'}) {
		line, err := checkedLine(part, i+1, offset)
		if err != nil {
			return nil, err
		}
		lines = append(lines, line)
		offset += len(part) + 1
	}
	return lines, nil
}

func checkedLine(raw []byte, number, offset int) (sourceLine, error) {
	if len(raw) > maxLineBytes {
		return sourceLine{}, fmt.Errorf("deploy source line %d exceeds byte bound", number)
	}
	line := string(raw)
	for _, r := range line {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' || r == utf8.RuneError {
			return sourceLine{}, fmt.Errorf("deploy source line %d contains unsupported characters", number)
		}
	}
	text := strings.TrimLeft(line, " ")
	indent := len(line) - len(text)
	if indent > maxIndent || indent%2 != 0 || strings.HasSuffix(text, " ") {
		return sourceLine{}, fmt.Errorf("deploy source line %d has unsupported indentation or padding", number)
	}
	return sourceLine{text: text, start: offset + indent, indent: indent, number: number}, nil
}

// Opaque descriptions are admitted only as simple plain prose. They are not
// interpreted as statements, authority, identifiers, or output commands.
func plainProse(value string) bool {
	if value == "" || strings.HasPrefix(value, " ") || strings.ContainsAny(value, "#&*!'\\\"[]{}%\x60") {
		return false
	}
	if strings.Contains(value, ": ") || strings.HasSuffix(value, ":") {
		return false
	}
	if strings.ContainsAny(value[:1], "-?:@|>") {
		return false
	}
	return true
}
