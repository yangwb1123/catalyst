package transactionpreflight

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"forgeos/forge-core/internal/approvalrecordcontract"
	grant "forgeos/forge-core/internal/capabilitygrantcontract"
	kd "forgeos/forge-core/internal/kerneldecisioncontract"
	pb "forgeos/forge-core/internal/proposalboundgrantrequestcontract"
)

func TestReadOnlyAndExactReplacementRemainAuthorityNeutral(t *testing.T) {
	for _, mode := range []string{ReadOnly, ReplaceMode} {
		t.Run(mode, func(t *testing.T) {
			fixture := makeFixture(t, mode)
			input := fixture.inputs(t)
			raw := must(Build(input))(t)
			result := parseReport(t, raw)
			upstream := must(pb.DecodeClosure(input.Upstream))(t)
			if result.Mode != mode || result.Authorization != "none" || result.Committed || result.Verified ||
				result.Disposition != "consistent_declarations_only" || result.GrantAuthentication != "not_evaluated" ||
				result.PlanAuthorityBinding != "not_bound_by_upstream_issuance" {
				t.Fatalf("authority promotion: %+v", result)
			}
			if result.GrantEnvelopeSHA256 != upstream.GrantEnvelopeSHA256 ||
				result.SpecSHA256 != upstream.ATSProjectionClosure.UnsignedSpec.SpecSHA256 ||
				result.TransactionSHA256 != fixture.txn.DecisionTransactionSHA256 ||
				result.ClosureSHA256 != upstream.ClosureSHA256 || result.ReadCount != 2 ||
				result.WriteCount != len(fixture.plan.Writes) || result.ProofCount != 2 ||
				result.WorldVersion != fixture.world.Version || result.EvaluatedAtUnixMS != input.EvaluatedAtUnixMS {
				t.Fatalf("exact comparison result differs: %+v", result)
			}
			if bytes.Contains(raw, []byte(fixture.plan.Reads[0].Resource.Path)) {
				t.Fatal("report exposes raw resource paths")
			}
			if err := Replay(raw, input); err != nil {
				t.Fatal(err)
			}
			checkReportSeal(t, raw, result.ReportSHA256)
		})
	}
}

func checkReportSeal(t *testing.T, raw []byte, claimed string) {
	t.Helper()
	node := make(map[string]any)
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&node); err != nil {
		t.Fatal(err)
	}
	canonical := must(json.Marshal(node))(t)
	if !bytes.Equal(raw, canonical) {
		t.Fatal("report keys do not match independently sorted encoding")
	}
	node["report_sha256"] = ""
	if claimed != hash(reportDomain, must(json.Marshal(node))(t)) {
		t.Fatal("report hash differs under independent reseal")
	}
}

func TestNoReportOnMissingOrNoncanonicalPreimages(t *testing.T) {
	fixture := makeFixture(t, ReplaceMode)
	for _, test := range []struct {
		name   string
		mutate func(*Inputs)
	}{
		{"grant-bearing closure", func(v *Inputs) { v.Upstream = nil }},
		{"versioned plan", func(v *Inputs) { v.Plan = nil }},
		{"world read", func(v *Inputs) { v.World = nil }},
		{"proofs", func(v *Inputs) { v.Proofs = nil }},
		{"plan trailing LF", func(v *Inputs) { v.Plan = append(v.Plan, '\n') }},
		{"unknown world field", func(v *Inputs) {
			v.World = append([]byte(`{"verified":true,`), v.World[1:]...)
		}},
		{"duplicate proof field", func(v *Inputs) {
			v.Proofs = append([]byte(`{"api_version":"`+ProofAPI+`",`), v.Proofs[1:]...)
		}},
		{"out of profile bytes", func(v *Inputs) { v.World = make([]byte, maxInputBytes+1) }},
		{"expiry boundary", func(v *Inputs) { v.EvaluatedAtUnixMS = fixture.txn.CreatedAtUnixMS + 3_600_000 }},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := fixture.inputs(t)
			test.mutate(&input)
			reject(t, input, "")
		})
	}
}

func TestReplayRejectsResealedAuthorityAndWorldOrProofSplice(t *testing.T) {
	fixture := makeFixture(t, ReplaceMode)
	input := fixture.inputs(t)
	raw := must(Build(input))(t)
	result := parseReport(t, raw)
	result.Committed, result.Verified = true, true
	result.Authorization = "allow"
	if err := Replay(must(seal(result))(t), input); err == nil {
		t.Fatal("resealed authority-bearing report was accepted")
	}
	fixture.world.ObservedAtUnixMS++
	input.World = must(CanonicalWorldJSON(fixture.world))(t)
	fixture.proofs.BasisSHA256 = must(ProofBasisSHA256(input.Plan, input.World))(t)
	input.Proofs = must(CanonicalProofsJSON(fixture.proofs))(t)
	reject(t, input, "proof receipt must bind")
}

func TestIndependentUpstreamMayOmitReadsOrCASButPreflightRefuses(t *testing.T) {
	for _, shrink := range []string{"reads", "writes"} {
		t.Run(shrink, func(t *testing.T) {
			value := makeFixture(t, ReplaceMode)
			txn := *value.txn
			txn.DecisionTransactionID, txn.DecisionTransactionSHA256 = "", ""
			if shrink == "reads" {
				txn.ReadArtifactReceiptRefs = txn.ReadArtifactReceiptRefs[:0]
			} else {
				txn.WritePreconditions, txn.WriteSlots = txn.WritePreconditions[:0], txn.WriteSlots[:0]
			}
			sealed := must(kd.SealDecisionTransaction(&txn))(t)
			base := baseClosure(t)
			action, scope := actionAndScope(t, base, ReplaceMode, []string{"docs/README.md", "docs/spec.md"})
			closure := newUpstream(t, base, sealed, action, scope)
			value.upstream = must(pb.CanonicalJSON(closure))(t)
			value.plan.ClosureSHA256 = closure.ClosureSHA256
			expected := "total declared reads"
			if shrink == "writes" {
				expected = "frozen write preconditions and slots"
			}
			reject(t, value.inputs(t), expected)
		})
	}
}

func TestValidUpstreamBootstrapPhaseOrRevokedApprovalIsOutsideProfile(t *testing.T) {
	for _, change := range []string{"bootstrap", "revoked"} {
		t.Run(change, func(t *testing.T) {
			value := makeFixture(t, ReadOnly)
			base := baseClosure(t)
			action, scope := actionAndScope(t, base, ReadOnly, []string{"docs/README.md", "docs/spec.md"})
			expected := "plan-finalization Grant declaration"
			if change == "bootstrap" {
				obj := must(grant.DecodeCanonicalGrant(base.ATSProjectionClosure.CapabilityGrant))(t)
				obj["issuance_phase"] = "bootstrap_planning"
				base.ATSProjectionClosure.CapabilityGrant = fixtureGrant(t, obj)
			} else {
				record := must(approvalrecordcontract.DecodeCanonicalRecord(base.ATSProjectionClosure.ApprovalRecords[0]))(t)
				record["validity"].(map[string]any)["revoked_at_unix_ms"] = value.eval
				base.ATSProjectionClosure.ApprovalRecords[0] = sealFixtureApproval(t, record)
				expected = "ApprovalRecord validity"
			}
			closure := newUpstream(t, base, value.txn, action, scope)
			value.upstream = must(pb.CanonicalJSON(closure))(t)
			_ = must(pb.DecodeClosure(value.upstream))(t)
			value.plan.ClosureSHA256 = closure.ClosureSHA256
			value.world.PlanSHA256 = must(PlanSHA256(must(CanonicalPlanJSON(value.plan))(t)))(t)
			value.proofs = fixtureProofs(t, value)
			reject(t, value.inputs(t), expected)
		})
	}
}

func reject(t *testing.T, input Inputs, message string) {
	t.Helper()
	data, err := Build(input)
	if data != nil || err == nil || !strings.Contains(err.Error(), message) {
		t.Fatalf("expected no report and %q, got bytes=%d error=%v", message, len(data), err)
	}
}
