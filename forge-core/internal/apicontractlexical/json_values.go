package apicontractlexical

import (
	"slices"
	"unicode"
	"unicode/utf8"
)

type sourceRange struct {
	EndByte   int `json:"end_byte"`
	StartByte int `json:"start_byte"`
}

type jsonKind uint8

const (
	objectJSON jsonKind = iota + 1
	arrayJSON
	stringJSON
	numberJSON
	boolJSON
	nullJSON
)

type jsonNode struct {
	kind          jsonKind
	rangeInSource sourceRange
	object        map[string]*jsonNode
	array         []*jsonNode
	text          string
	truth         bool
}

func (n *jsonNode) at(name string) *jsonNode {
	if !n.is(objectJSON) {
		return nil
	}
	return n.object[name]
}

func (n *jsonNode) is(kind jsonKind) bool { return n != nil && n.kind == kind }

func (n *jsonNode) only(names ...string) bool {
	if !n.is(objectJSON) {
		return false
	}
	for name := range n.object {
		if !slices.Contains(names, name) {
			return false
		}
	}
	return true
}

func (n *jsonNode) keys() []string {
	if !n.is(objectJSON) {
		return nil
	}
	keys := make([]string, 0, len(n.object))
	for name := range n.object {
		keys = append(keys, name)
	}
	slices.Sort(keys)
	return keys
}

func supportedJSONText(value string) bool {
	if len(value) > maxStringBytes {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) || r == utf8.RuneError || r == 0x061c || r == 0x200e || r == 0x200f ||
			r >= 0x2028 && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
			return false
		}
	}
	return true
}
