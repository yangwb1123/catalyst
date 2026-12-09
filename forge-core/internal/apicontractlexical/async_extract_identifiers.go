package apicontractlexical

import "strings"

func validAsyncIdentifier(value string) bool {
	return len(value) >= 1 && len(value) <= 128 && asyncSegment(value)
}

// The profile admits concrete topic-like addresses, including nonempty slash
// separated segments, with no templates, query, escaping or normalization.
func validAsyncAddress(value string) bool {
	if len(value) == 0 || len(value) > 256 {
		return false
	}
	for _, part := range strings.Split(value, "/") {
		if !asyncSegment(part) {
			return false
		}
	}
	return true
}

func validAsyncURN(value string) bool {
	if len(value) > 256 {
		return false
	}
	urn, prefixed := strings.CutPrefix(value, "urn:")
	nid, nss, split := strings.Cut(urn, ":")
	if !prefixed || !split || len(nid) < 2 || len(nid) > 32 ||
		!asyncLowerAlnum(nid[0]) || !asyncLowerAlnum(nid[len(nid)-1]) ||
		strings.HasPrefix(nid, "urn-") || nid == "urn" {
		return false
	}
	for i := range len(nid) {
		if nid[i] != '-' && !asyncLowerAlnum(nid[i]) {
			return false
		}
	}
	for _, part := range strings.Split(nss, ":") {
		if !asyncSegment(part) {
			return false
		}
	}
	return true
}

func asyncSegment(value string) bool {
	if value == "" || value == "." || value == ".." {
		return false
	}
	for i := range len(value) {
		c := value[i]
		if !asyncLowerAlnum(c) && !(c >= 'A' && c <= 'Z') && c != '.' && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

func asyncLowerAlnum(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9'
}

// Only one raw named fragment segment is allowed after the fixed prefix.
// Percent escapes and JSON Pointer escapes are deliberately not resolved.
func asyncReference(node *jsonNode, prefix string) (string, bool) {
	ref := node.at("$ref")
	if !node.only("$ref") || !ref.is(stringJSON) {
		return "", false
	}
	id, direct := strings.CutPrefix(ref.text, prefix)
	return id, direct && validAsyncIdentifier(id)
}

func asyncObjectCount(node *jsonNode, max int) bool {
	return node.is(objectJSON) && len(node.object) >= 1 && len(node.object) <= max
}

func asyncText(node *jsonNode, bound int) bool {
	return node.is(stringJSON) && len(node.text) <= bound && strings.TrimSpace(node.text) != ""
}

func asyncAnnotations(node *jsonNode) bool {
	for _, key := range []string{"description", "summary"} {
		if child := node.at(key); child != nil && !asyncText(child, 4096) {
			return false
		}
	}
	return true
}
