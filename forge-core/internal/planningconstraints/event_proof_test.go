package planningconstraints

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"testing"
)

func TestEventProofKeepsOnlyBoundReceivers(t *testing.T) {
	raw, native, report := frozenEventProofInputs(t)
	verified, err := decodeFreshEventBridge(raw, native.HTTP.ArtifactSHA256, report)
	if err != nil {
		t.Fatal(err)
	}
	targets, err := projectDeclaredEventConsumers(verified.EventMatch)
	if err != nil || len(targets) != 2 {
		t.Fatalf("expected two declared receive targets and no send target: %+v, %v", targets, err)
	}
	want := map[string]struct {
		Role     string
		Distance int
	}{"receiveOrder": {"payments", 1}, "receivePayment": {"audit", 3}}
	for _, target := range targets {
		expected, ok := want[target.Endpoint.OperationID]
		if !ok || target.DeclaredRole != expected.Role || target.Distance != expected.Distance ||
			len(target.EdgeIDs) != expected.Distance || target.Status != "unknown" {
			t.Fatalf("wrong terminal consumer role, edge chain, or advisory state: %+v", target)
		}
		delete(want, target.Endpoint.OperationID)
	}
}

func TestEventProofRejectsPathOrTerminalRoleSubstitution(t *testing.T) {
	for name, change := range map[string]func(*nativeEventMatch){
		"missing edge":    func(match *nativeEventMatch) { match.Paths[0].EdgeIDs[0] = "no-such-edge" },
		"swapped targets": func(match *nativeEventMatch) { match.Paths[0], match.Paths[1] = match.Paths[1], match.Paths[0] },
		"missing role": func(match *nativeEventMatch) {
			for i := range match.Edges {
				if match.Edges[i].Relation == "declared_event_binding" {
					match.Edges[i].Role = ""
				}
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, native, _ := frozenEventProofInputs(t)
			change(native.EventMatch)
			if rows, err := projectDeclaredEventConsumers(native.EventMatch); err == nil || rows != nil {
				t.Fatalf("ambiguous proof became consumer rows: %+v, %v", rows, err)
			}
		})
	}
}

func TestEventProofRejectsOtherPrescanCaptureAndResealedStaleBridge(t *testing.T) {
	raw, native, report := frozenEventProofInputs(t)
	if _, err := decodeFreshEventBridge(raw, rawDigest([]byte("other prescan")), report); err == nil {
		t.Fatal("native bridge was accepted for an unrelated HTTP prescan")
	}
	otherReport := report
	otherReport.SourceSnapshotSHA256 = rawDigest([]byte("other snapshot"))
	if _, err := decodeFreshEventBridge(raw, native.HTTP.ArtifactSHA256, otherReport); err == nil {
		t.Fatal("native bridge was accepted for an unrelated capture")
	}
	if _, err := decodeFreshEventBridge(append(bytes.Clone(raw), '\n'), native.HTTP.ArtifactSHA256, report); err == nil {
		t.Fatal("noncanonical native bridge was accepted")
	}
	forged := rewriteFrozenEventProof(t, raw, "unknown_reason_codes",
		`["index_not_bound_to_supplied_capture","runtime_event_delivery_not_observed","system_impact_not_established"]`)
	if _, err := decodeFreshEventBridge(forged, native.HTTP.ArtifactSHA256, report); err == nil {
		t.Fatal("resealed stale bridge was accepted")
	}
}

func frozenEventProofInputs(t *testing.T) ([]byte, nativeEventBridge, constraintWire) {
	t.Helper()
	const fixture = "../../../docs/contracts/fixtures/source-bound-http-event-impact-paths-v1.json"
	data, err := os.ReadFile(fixture)
	if err != nil || rawDigest(data) != "86e992288d8bfe7084f47bffe43dbc7b6d9bd9f315a6deccf5848518c9721d6d" {
		t.Fatalf("cannot read exact frozen native bridge fixture: %v", err)
	}
	var archived struct {
		Report string `json:"expected_report_base64url"`
	}
	if err := json.Unmarshal(data, &archived); err != nil {
		t.Fatal(err)
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(archived.Report)
	if err != nil || rawDigest(raw) != "424f70eb7900c52ed8de5679d4a0d038e19e2b8fe9eb66557c33f260008e7588" {
		t.Fatalf("cannot decode exact frozen native report: %v", err)
	}
	var native nativeEventBridge
	if err := json.Unmarshal(raw, &native); err != nil {
		t.Fatal(err)
	}
	return raw, native, constraintWire{
		ProjectID: native.ProjectID, RunID: native.RunID, SourceEnvelopeSHA256: native.SourceEnvelopeSHA256,
		SourceManifestSHA256: native.SourceManifestSHA256, SourceSnapshotSHA256: native.SourceSnapshotSHA256,
	}
}

func rewriteFrozenEventProof(t *testing.T, raw []byte, field, value string) []byte {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	fields[field] = json.RawMessage(value)
	fields["report_sha256"] = json.RawMessage(`""`)
	preimage, err := encodeWire(fields)
	if err != nil {
		t.Fatal(err)
	}
	fields["report_sha256"], err = json.Marshal(rawDigest(append([]byte(eventBridgeDomain), preimage...)))
	if err != nil {
		t.Fatal(err)
	}
	result, err := encodeWire(fields)
	if err != nil {
		t.Fatal(err)
	}
	return result
}
