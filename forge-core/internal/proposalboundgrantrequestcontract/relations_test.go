package proposalboundgrantrequestcontract

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	approvalcontract "forgeos/forge-core/internal/approvalrecordcontract"
	ats "forgeos/forge-core/internal/authorizedtransactionspeccontract"
	grantcontract "forgeos/forge-core/internal/capabilitygrantcontract"
)

func resealGrantForTest(t *testing.T, raw []byte, mutate func(map[string]any)) []byte {
	t.Helper()
	grant, err := grantcontract.DecodeCanonicalGrant(raw)
	if err != nil {
		t.Fatal(err)
	}
	proof := objectField(grant, "authority_proof")
	proofBytes := stringField(proof, "proof_base64url")
	grant["grant_id"], grant["grant_sha256"], proof["proof_base64url"] = "", "", ""
	mutate(grant)
	prepared, _, err := grantcontract.PrepareGrantForSigning(grant)
	if err != nil {
		t.Fatal(err)
	}
	final, err := grantcontract.FinalizeSignedGrant(prepared, proofBytes)
	if err != nil {
		t.Fatal(err)
	}
	result, err := grantcontract.CanonicalGrantJSON(final)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func resealApprovalForTest(t *testing.T, raw []byte, mutate func(map[string]any)) []byte {
	t.Helper()
	record, err := approvalcontract.DecodeCanonicalRecord(raw)
	if err != nil {
		t.Fatal(err)
	}
	record["approval_id"], record["approval_sha256"] = "", ""
	mutate(record)
	digest, err := approvalcontract.ApprovalRecordSHA256(record)
	if err != nil {
		t.Fatal(err)
	}
	record["approval_id"], record["approval_sha256"] = "approval-record-"+digest, digest
	result, err := approvalcontract.CanonicalRecordJSON(record)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func rebuildATSForTest(t *testing.T, base *ats.ProjectionClosure, grant []byte,
	approvals []json.RawMessage) *ats.ProjectionClosure {
	t.Helper()
	records := make([][]byte, len(approvals))
	for index, raw := range approvals {
		records[index] = append([]byte(nil), raw...)
	}
	result, err := ats.DeriveProjectionClosure(ats.DeclaredInputs{
		Transaction: &base.Transaction, CapabilityGrant: grant,
		RequestedAction: append([]byte(nil), base.RequestedAction...), ApprovalRecords: records,
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestGrantRequestDigestSlotAndValidityFailClosed(t *testing.T) {
	value, _ := golden(t)
	request := &value.ProposalBoundGrantRequest
	tests := []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"request digest slot", func(grant map[string]any) {
			objectField(grant, "bindings")["grant_request_sha256"] = strings.Repeat("0", 64)
		}},
		{"requested ttl", func(grant map[string]any) {
			validity := objectField(grant, "validity")
			validity["expires_at_unix_ms"] = intField(validity, "not_before_unix_ms") + request.RequestedTTLMS + 1
		}},
		{"requested ttl starts at issuance", func(grant map[string]any) {
			validity := objectField(grant, "validity")
			issued := intField(validity, "issued_at_unix_ms")
			validity["not_before_unix_ms"] = issued + 2*request.RequestedTTLMS
			validity["expires_at_unix_ms"] = issued + 3*request.RequestedTTLMS
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			grantRaw := resealGrantForTest(t, value.ATSProjectionClosure.CapabilityGrant, test.mutate)
			changed := rebuildATSForTest(t, &value.ATSProjectionClosure, grantRaw,
				value.ATSProjectionClosure.ApprovalRecords)
			if err := ValidateRequestRelations(changed, request); err == nil {
				t.Fatal("invalid Grant/request relation was accepted")
			}
		})
	}
}

func TestBootstrapPlanningGrantProjectsFixedPlanFinalizationRequest(t *testing.T) {
	value, _ := golden(t)
	grantRaw := resealGrantForTest(t, value.ATSProjectionClosure.CapabilityGrant,
		func(grant map[string]any) { grant["issuance_phase"] = "bootstrap_planning" })
	changed := rebuildATSForTest(t, &value.ATSProjectionClosure, grantRaw,
		value.ATSProjectionClosure.ApprovalRecords)
	derived, err := DeriveRequest(changed, metadataFromRequest(&value.ProposalBoundGrantRequest))
	if err != nil {
		t.Fatal(err)
	}
	if derived.IssuancePhase != "plan_finalization" {
		t.Fatalf("request issuance_phase = %q", derived.IssuancePhase)
	}
	if !reflect.DeepEqual(derived, &value.ProposalBoundGrantRequest) {
		t.Fatal("bootstrap Grant changed the fixed plan-finalization request projection")
	}
}

func TestApprovalProfileMutationsFailClosed(t *testing.T) {
	value, _ := golden(t)
	metadata := metadataFromRequest(&value.ProposalBoundGrantRequest)
	zeroHash := strings.Repeat("0", 64)
	tests := []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"decision", func(record map[string]any) { record["decision"] = "reject" }},
		{"subject", func(record map[string]any) { objectField(record, "subject")["principal_id"] = "drift-subject" }},
		{"artifact", func(record map[string]any) {
			artifact := objectField(record, "bindings")["artifacts"].([]any)[0].(map[string]any)
			artifact["artifact_sha256"] = zeroHash
		}},
		{"binding", func(record map[string]any) { objectField(record, "bindings")["context_sha256"] = zeroHash }},
		{"scope", func(record map[string]any) { objectField(record, "scope")["change_id"] = "different-change" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recordRaw := resealApprovalForTest(t, value.ATSProjectionClosure.ApprovalRecords[0], test.mutate)
			record, err := approvalcontract.DecodeCanonicalRecord(recordRaw)
			if err != nil {
				t.Fatal(err)
			}
			ref, err := approvalcontract.ApprovalRef(record)
			if err != nil {
				t.Fatal(err)
			}
			grantRaw := resealGrantForTest(t, value.ATSProjectionClosure.CapabilityGrant,
				func(grant map[string]any) { grant["approval_refs"] = []any{ref} })
			changed := rebuildATSForTest(t, &value.ATSProjectionClosure, grantRaw,
				[]json.RawMessage{recordRaw})
			grant, _ := decodeGrant(changed.CapabilityGrant)
			request, err := deriveRequestValidated(changed, grant, metadata)
			if err != nil {
				t.Fatal(err)
			}
			if err := validateApprovalProfile(changed, request); err == nil {
				t.Fatal("invalid ApprovalRecord profile was accepted")
			}
		})
	}
}

func TestCompleteEnvelopeDigestsIncludeProofBytes(t *testing.T) {
	value, _ := golden(t)
	t.Run("Grant proof", func(t *testing.T) {
		grant, err := grantcontract.DecodeCanonicalGrant(value.ATSProjectionClosure.CapabilityGrant)
		if err != nil {
			t.Fatal(err)
		}
		objectField(grant, "authority_proof")["proof_base64url"] = "AAAAAAAAAAAAAAAA"
		raw, err := grantcontract.CanonicalGrantJSON(grant)
		if err != nil {
			t.Fatal(err)
		}
		assertEnvelopeMutationRejected(t, value, raw, value.ATSProjectionClosure.ApprovalRecords)
	})
	t.Run("Approval proof", func(t *testing.T) {
		record, err := approvalcontract.DecodeCanonicalRecord(value.ATSProjectionClosure.ApprovalRecords[0])
		if err != nil {
			t.Fatal(err)
		}
		objectField(record, "authority_proof")["proof_base64url"] = "AAAAAAAAAAAAAAAA"
		raw, err := approvalcontract.CanonicalRecordJSON(record)
		if err != nil {
			t.Fatal(err)
		}
		assertEnvelopeMutationRejected(t, value, value.ATSProjectionClosure.CapabilityGrant,
			[]json.RawMessage{raw})
	})
	t.Run("Approval separation-of-duty proof", func(t *testing.T) {
		record, err := approvalcontract.DecodeCanonicalRecord(value.ATSProjectionClosure.ApprovalRecords[0])
		if err != nil {
			t.Fatal(err)
		}
		objectField(record, "separation_of_duty")["proof_base64url"] = "AAAAAAAAAAAAAAAA"
		raw, err := approvalcontract.CanonicalRecordJSON(record)
		if err != nil {
			t.Fatal(err)
		}
		assertEnvelopeMutationRejected(t, value, value.ATSProjectionClosure.CapabilityGrant,
			[]json.RawMessage{raw})
	})
}

func assertEnvelopeMutationRejected(t *testing.T, value *Closure, grant []byte,
	approvals []json.RawMessage) {
	t.Helper()
	changedATS := rebuildATSForTest(t, &value.ATSProjectionClosure, grant, approvals)
	if err := ValidateRequestRelations(changedATS, &value.ProposalBoundGrantRequest); err != nil {
		t.Fatalf("proof-only mutation changed structural request relations: %v", err)
	}
	candidate, err := cloneValue(value, maxClosureBytes)
	if err != nil {
		t.Fatal(err)
	}
	candidate.ATSProjectionClosure = *changedATS
	candidate.ClosureID, candidate.ClosureSHA256 = "", ""
	if _, err := SealClosure(candidate); err == nil {
		t.Fatal("stale complete-envelope digest was accepted")
	}
}

func TestEnvelopeDigestPinsAndOrderedApprovalBinding(t *testing.T) {
	value, _ := golden(t)
	grantDigest, err := GrantEnvelopeDigest(value.ATSProjectionClosure.CapabilityGrant)
	if err != nil || grantDigest != value.GrantEnvelopeSHA256 {
		t.Fatalf("Grant envelope digest = %s, %v", grantDigest, err)
	}
	approvalDigests, err := ApprovalEnvelopeDigests(value.ATSProjectionClosure.ApprovalRecords)
	if err != nil || !bytes.Equal([]byte(approvalDigests[0]), []byte(value.ApprovalEnvelopeSHA256s[0])) {
		t.Fatalf("Approval envelope digests = %v, %v", approvalDigests, err)
	}
	changed, _ := cloneValue(value, maxClosureBytes)
	changed.ClosureID, changed.ClosureSHA256 = "", ""
	changed.ApprovalEnvelopeSHA256s[0] = strings.Repeat("0", 64)
	if _, err := SealClosure(changed); err == nil {
		t.Fatal("stale ordered Approval envelope digest was accepted")
	}
}
