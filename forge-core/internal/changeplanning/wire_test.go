//go:build unix

package changeplanning

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
)

func TestPlanningCanonicalWireAndIndependentDomainSeal(t *testing.T) {
	request := planningFixture(t)
	request.Cost.Items[0].Basis = "source states <estimate> & caveat"
	wire, _ := mustBuildPlanning(t, request)
	decoder := json.NewDecoder(bytes.NewReader(wire))
	decoder.UseNumber()
	var ordered map[string]any
	if err := decoder.Decode(&ordered); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(wire, canonicalPlanningTestJSON(t, ordered)) {
		t.Fatal("wire is not compact with recursively ordered JSON keys")
	}
	want := ordered["report_sha256"]
	ordered["report_sha256"] = ""
	preimage := append([]byte("forgeos.governance.change-planning-assessment-preview.v1\x00"), canonicalPlanningTestJSON(t, ordered)...)
	digest := sha256.Sum256(preimage)
	if want != hex.EncodeToString(digest[:]) {
		t.Fatal("wire digest does not independently verify")
	}
	if Replay(append(bytes.Clone(wire), '\n'), request) == nil {
		t.Fatal("equivalent but noncanonical output replayed")
	}
}

func canonicalPlanningTestJSON(t *testing.T, fields map[string]any) []byte {
	t.Helper()
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(fields); err != nil {
		t.Fatal(err)
	}
	return bytes.TrimSuffix(out.Bytes(), []byte{'\n'})
}
