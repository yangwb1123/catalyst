package decisiondrift

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"forgeos/forge-core/internal/transitionreceiptcontract"
)

const fixtureTime = 1700000010000

type fixture struct {
	base json.RawMessage
}

func loadFixture(t *testing.T) fixture {
	t.Helper()
	raw, err := os.ReadFile("../../../docs/contracts/fixtures/transition-receipt-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var wrapper struct {
		Receipt json.RawMessage `json:"transition_receipt"`
	}
	if err := json.Unmarshal(raw, &wrapper); err != nil {
		t.Fatal(err)
	}
	return fixture{base: wrapper.Receipt}
}

func (f fixture) route(t *testing.T, states []string) (map[string]any, map[string]any) {
	t.Helper()
	from := stateDraft
	var prior, head map[string]any
	for _, to := range states {
		prior, head = head, f.step(t, head, from, to, nil, nil)
		from = to
	}
	return head, prior
}

func (f fixture) step(t *testing.T, previous map[string]any, from, to string, rework, resume *string) map[string]any {
	t.Helper()
	value, err := transitionreceiptcontract.DecodeCanonicalReceipt(f.base)
	if err != nil {
		t.Fatal(err)
	}
	value["sequence"] = int64(1)
	if previous != nil {
		value["sequence"] = previous["sequence"].(int64) + 1
		value["previous_receipt_id"] = previous["receipt_id"]
		value["previous_receipt_sha256"] = previous["receipt_sha256"]
	}
	setFixtureTransition(value, previous, from, to, rework, resume)
	return sealReceipt(t, value)
}

func setFixtureTransition(value, previous map[string]any, from, to string, rework, resume *string) {
	transition := value["transition"].(map[string]any)
	transition["from_state"], transition["to_state"] = from, to
	transition["declared_at_unix_ms"] = fixtureTime - 30 + value["sequence"].(int64)
	transition["rework_target"], transition["resume_state"] = nil, nil
	value["applicability"].(map[string]any)["stage_id"] = to
	if to == stateRework {
		transition["rework_target"] = "VERIFYING"
		if rework != nil {
			transition["rework_target"] = *rework
		}
	}
	if to == stateBlocked || to == stateNeedsInfo {
		transition["resume_state"] = from
		if from == stateNeedsInfo && to == stateBlocked && previous != nil {
			transition["resume_state"] = previous["transition"].(map[string]any)["resume_state"]
		}
		if resume != nil {
			transition["resume_state"] = *resume
		}
	}
}

func sealReceipt(t *testing.T, value map[string]any) map[string]any {
	t.Helper()
	value["receipt_id"], value["receipt_sha256"] = "", ""
	hash, err := transitionreceiptcontract.TransitionReceiptSHA256(value)
	if err != nil {
		t.Fatal(err)
	}
	value["receipt_id"], value["receipt_sha256"] = "transition-receipt-"+hash, hash
	return value
}

func assessedBasis(t *testing.T, receipt, previous map[string]any, at int64) ([]byte, string) {
	t.Helper()
	target, err := transitionreceiptcontract.DeclaredTarget(receipt)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := transitionreceiptcontract.DeclaredTargetSHA256(target)
	if err != nil {
		t.Fatal(err)
	}
	value := map[string]any{
		"api_version": "forgeos.transition-receipt-declared-assessment-request/v1", "canonicalization": canonicalization,
		"evaluated_at_unix_ms": at, "expected_target": target, "expected_target_sha256": hash,
		"previous_receipt": nil, "request_sha256": "", "transition_receipt": receipt,
	}
	if previous != nil {
		value["previous_receipt"] = previous
	}
	preimage := testJSON(t, value)
	seal := sha256.Sum256(append([]byte("forgeos.transition-receipt-declared-assessment-request.v1\x00"), preimage...))
	sealed := hex.EncodeToString(seal[:])
	value["request_sha256"] = sealed
	raw, err := transitionreceiptcontract.CanonicalAssessmentRequestJSON(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw, sealed
}

func requestFor(t *testing.T, head, prior map[string]any) (Request, []byte) {
	t.Helper()
	value := Request{
		APIVersion: RequestAPIVersion, Canonicalization: canonicalization, EvaluatedAtUnixMS: fixtureTime,
		Baseline: Fingerprints{ContextSHA256: strings.Repeat("1", 64), PolicySHA256: strings.Repeat("5", 64), WorldSHA256: strings.Repeat("7", 64)},
		Current:  Head{State: stateDraft}, Scope: Scope{ChangeID: "change-0056", ProjectID: "forgeos", WorkID: "work-transition-fixture-0060"},
		ReworkTarget: stringPointer("DESIGNED"),
	}
	baseline := value.Baseline
	value.Observed = Observation{ContextSHA256: &baseline.ContextSHA256, PolicySHA256: &baseline.PolicySHA256,
		WorldSHA256: &baseline.WorldSHA256, ObservedAtUnixMS: fixtureTime - 1, Scope: value.Scope, ExternalEffect: "none"}
	if head == nil {
		return value, nil
	}
	basis, hash := assessedBasis(t, head, prior, value.EvaluatedAtUnixMS)
	value.BasisRequestSHA256 = &hash
	value.Current = Head{ReceiptSHA256: stringPointer(head["receipt_sha256"].(string)),
		Sequence: head["sequence"].(int64), State: head["transition"].(map[string]any)["to_state"].(string)}
	return value, basis
}

func testJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func stringPointer(value string) *string { return &value }

func buildReport(t *testing.T, input Request, basis []byte) report {
	t.Helper()
	request, err := CanonicalRequestJSON(input)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := Build(request, basis)
	if err != nil {
		t.Fatal(err)
	}
	var value report
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	if value.AuthorizationDecision != "none" || value.CASVerification != "not_performed" ||
		value.StateAuthentication != "not_evaluated" || value.EffectAttestation || value.TransitionAttestation {
		t.Fatalf("disposition overclaims authority: %s", raw)
	}
	if err := Replay(raw, request, basis); err != nil {
		t.Fatal(err)
	}
	return value
}
