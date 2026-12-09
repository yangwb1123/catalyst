//go:build unix

package golexicalhttp

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
)

func TestComposedWireCanonicalKeysAndIndependentSeals(t *testing.T) {
	material := taskdSourceMaterial(t, "examples/go-taskd")
	// Exercise nested gap/registration/symbol records, as well as all three
	// resolved overlays, in the recursive key-order verification.
	material[taskdServerPath] = []byte(modifySource(t, string(material[taskdServerPath]),
		"id, ok := parseID(r.URL.Path)",
		"alias := r\n alias.Method = http.MethodGet\n id, ok := parseID(r.URL.Path)"))
	composite, _ := taskdComposite(t, material)
	value := checkCanonicalComposedEncoding(t, composite)
	if value["canonicalization"] != "forgeos.canonical-json/v1" {
		t.Fatal("wrong canonicalization profile")
	}
	for _, set := range []struct{ value, seal, domain string }{
		{"overlay_nodes", "overlay_node_set_sha256", "forgeos.governance.go-lexical-http-overlay-node-set.v1"},
		{"overlay_edges", "overlay_edge_set_sha256", "forgeos.governance.go-lexical-http-overlay-edge-set.v1"},
		{"overlay_coverage", "overlay_coverage_sha256", "forgeos.governance.go-lexical-http-overlay-coverage.v1"},
	} {
		items := value[set.value].([]any)
		expected := independentJSONSeal(t, set.domain, map[string]any{"item_count": len(items), "items": items})
		if value[set.seal] != expected {
			t.Fatalf("%s does not bind exact ordered records", set.seal)
		}
	}
	seal := value["composed_view_sha256"]
	value["composed_view_sha256"] = ""
	if seal != independentJSONSeal(t, "forgeos.governance.go-lexical-http-composed-view.v1", value) {
		t.Fatal("view self seal does not bind its complete byte representation")
	}
}

func checkCanonicalComposedEncoding(t *testing.T, composite *CompositeProjection) map[string]any {
	t.Helper()
	raw, err := composite.JSON()
	if err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value map[string]any
	if err := decoder.Decode(&value); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, independentSortedJSON(t, value)) {
		t.Fatal("typed wire must match independent recursively sorted map encoding")
	}
	return value
}

func independentSortedJSON(t *testing.T, value any) []byte {
	t.Helper()
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		t.Fatal(err)
	}
	return bytes.TrimSuffix(out.Bytes(), []byte{'\n'})
}

func independentJSONSeal(t *testing.T, domain string, value any) string {
	t.Helper()
	prefix := []byte(domain + "\x00")
	digest := sha256.Sum256(append(prefix, independentSortedJSON(t, value)...))
	return hex.EncodeToString(digest[:])
}
