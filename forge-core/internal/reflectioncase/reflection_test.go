package reflectioncase

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	command "forgeos/forge-core/internal/commandobservationevidencecontract"
)

func TestEvidenceFirstLocksFindingsBeforeRationaleOrRouting(t *testing.T) {
	input, _ := fixtureInputs(t, 0)
	locked, lock := canonicalLock(t, input)
	checkFixtureLock(t, lock)
	var prior report
	for _, destination := range []string{"claim", "debt", "eval", "rule", "adr", "new_work_intent"} {
		routes := canonicalRoutes(t, selectRoute(lock, destination))
		a := []byte("Executor claims all checks passed and rules have been upgraded.")
		raw, first := build(t, input, locked, routes, a)
		secondRaw, second := build(t, input, locked, routes, []byte("Executor claims a different cause."))
		if !reflect.DeepEqual(first.FirstPass, second.FirstPass) || !reflect.DeepEqual(first.RoutingReceipts, second.RoutingReceipts) ||
			!reflect.DeepEqual(first.FirstPass, lock) || first.ReportSHA256 == second.ReportSHA256 || bytes.Equal(raw, secondRaw) ||
			bytes.Contains(raw, a) || first.RationaleSHA256 == nil || *first.RationaleSHA256 != rawDigest(a) || first.RationaleTreatment != "unverified_non_evidentiary" {
			t.Fatalf("rationale escaped its treatment: %+v\n%+v", first, second)
		}
		if first.Authorization != "none" || first.LifecycleEffect != "none" || len(first.RoutingReceipts) != 3 {
			t.Fatalf("unexpected report authority or closure: %+v", first)
		}
		for i, receipt := range first.RoutingReceipts {
			if receipt.Applied || receipt.TargetState != nil || receipt.Disposition != "proposal_only_not_submitted" ||
				receipt.Proposal.Destination != destination || receipt.Proposal.FindingID != lock.Findings[i].FindingID ||
				receipt.Proposal.FirstPassSHA256 != lock.FirstPassSHA256 || receipt.Proposal.CaseSHA256 != lock.Basis.CaseSHA256 {
				t.Fatalf("route is not a scoped inert proposal: %+v", receipt)
			}
			independentlyCheckReceipt(t, receipt)
		}
		independentlyCheckSeal(t, raw, "report_sha256", "forgeos.governance.r0-reflection-report.v1")
		if prior.ReportSHA256 != "" && prior.ReportSHA256 == first.ReportSHA256 {
			t.Fatal("different route selection did not change report identity")
		}
		prior = first
		if err := Replay(raw, input, locked, routes, a); err != nil {
			t.Fatal(err)
		}
		_, absent := build(t, input, locked, routes, nil)
		if absent.RationaleSHA256 != nil || absent.RationaleTreatment != "absent" || !reflect.DeepEqual(first.RoutingReceipts, absent.RoutingReceipts) {
			t.Fatal("omitting rationale changed closure or fabricated a rationale")
		}
	}
	independentlyCheckSeal(t, locked, "first_pass_sha256", "forgeos.governance.r0-reflection-first-pass.v1")
}

func checkFixtureLock(t *testing.T, lock firstPass) {
	t.Helper()
	if lock.Authorization != "none" || lock.EvidenceAuthority != "not_authenticated" || lock.Status != "follow_up_required_no_clearance_claim" {
		t.Fatalf("lock claimed authority: %+v", lock)
	}
	if len(lock.Findings) != 3 || len(lock.AssumptionAudit) != 1 || lock.AssumptionAudit[0].Status != "open" ||
		lock.AssumptionAudit[0].ValidationPlanSHA256 == nil || lock.AssumptionAudit[0].RecordSHA256 == nil || len(lock.VerificationAudit) != 2 ||
		lock.VerificationAudit[0].Status != "declared_exit_zero_not_a_pass" || lock.VerificationAudit[1].Status != "missing_selected_command_observation" {
		t.Fatalf("unexpected audit facts: %+v", lock)
	}
	for _, f := range lock.Findings {
		if !f.Required || f.DomainRisk != "unknown" || (f.Kind == "unverified_assumption" && f.Severity != "BLOCKER") {
			t.Fatalf("unexpected finding: %+v", f)
		}
	}
}

func TestReportedExitDoesNotAuthenticateARealRunOrInventClearance(t *testing.T) {
	input, c := fixtureInputs(t, 0)
	observation := commandEvidence(t, c.Binding, 0)
	c.Assumptions = []AssumptionRequirement{}
	c.RequiredVerifications = c.RequiredVerifications[:1]
	input.CaseJSON, input.RecordsJSON = canonicalCase(t, c), exactSet(t, observation.EvidenceJSON())
	locked, lock := canonicalLock(t, input)
	if lock.Status != "follow_up_required_no_clearance_claim" || lock.EvidenceAuthority != "not_authenticated" || len(lock.Findings) != 1 ||
		lock.Findings[0].Kind != "verification_not_authenticated" || lock.VerificationAudit[0].Status != "declared_exit_zero_not_a_pass" {
		t.Fatalf("exit code became a clearance claim: %+v", lock)
	}
	_, result := build(t, input, locked, canonicalRoutes(t, selectRoute(lock, "eval")), nil)
	if len(result.RoutingReceipts) != 1 || result.RoutingReceipts[0].Proposal.FindingID != lock.Findings[0].FindingID {
		t.Fatalf("an unauthenticated observation left no explicit follow-up: %+v", result.RoutingReceipts)
	}
	input.CommandWitnesses = nil
	_, absent := canonicalLock(t, input)
	if absent.VerificationAudit[0].Status != "command_adaptation_witness_missing" || len(absent.Findings) != 1 {
		t.Fatalf("evidence record label supplied a missing witness: %+v", absent)
	}
}

func TestNonzeroObservationAndExpiredAssumptionRemainExplicit(t *testing.T) {
	input, c := fixtureInputs(t, 31)
	failed := commandEvidence(t, c.Binding, 31)
	input.RecordsJSON = exactSet(t, fixtureAssumption(t, c.Binding, true), failed.EvidenceJSON())
	_, lock := canonicalLock(t, input)
	if lock.AssumptionAudit[0].Status != "expired_at_declared_time" || lock.VerificationAudit[0].Status != "declared_nonzero_exit" || len(lock.Findings) != 3 {
		t.Fatalf("missing scoped expiration/exit classification: %+v", lock)
	}
	for _, finding := range lock.Findings {
		if (finding.EntityID == "architecture" || finding.EntityID == "assumption-ldap-v1") && finding.Severity != "BLOCKER" {
			t.Fatalf("expected scoped blocker: %+v", finding)
		}
	}
}

func TestExactWitnessDoesNotBindAFutureTimeOrAnAdditionalCheck(t *testing.T) {
	input, c := fixtureInputs(t, 0)
	future := adaptCommand(t, c.Binding, 0, func(req *command.Request) {
		req.Observation.StartedAtUnixMS, req.Observation.EndedAtUnixMS = c.Binding.AsOfUnixMS+1, c.Binding.AsOfUnixMS+2
	})
	_, lock := canonicalLock(t, selectObservation(t, input, c, future))
	if lock.VerificationAudit[0].Status != "stale_unavailable_or_ineligible_command_observation" {
		t.Fatalf("future witness became a current observation: %+v", lock.VerificationAudit[0])
	}
	broader := adaptCommand(t, c.Binding, 0, func(req *command.Request) {
		req.Binding.Subjects = append(req.Binding.Subjects, "check:integration")
	})
	_, err := LockFirstPass(selectObservation(t, input, c, broader))
	requireFailure(t, err, "exact declared check, artifact and task")
}

func selectObservation(t *testing.T, input FirstPassInput, c Case, observation *command.Adaptation) FirstPassInput {
	t.Helper()
	ref := observation.Evidence.Header().RecordID
	c.RequiredVerifications[0].EvidenceID = &ref
	input.CaseJSON = canonicalCase(t, c)
	input.RecordsJSON = exactSet(t, observation.EvidenceJSON(), fixtureAssumption(t, c.Binding, false))
	input.CommandWitnesses = []CommandWitness{{EvidenceID: ref, RequestJSON: observation.RequestJSON()}}
	return input
}

func build(t *testing.T, input FirstPassInput, locked, routes, rationale []byte) ([]byte, report) {
	t.Helper()
	raw, err := BuildReport(input, locked, routes, rationale)
	if err != nil {
		t.Fatal(err)
	}
	var result report
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	return raw, result
}

func independentCanonical(t *testing.T, fields map[string]any) []byte {
	t.Helper()
	var b bytes.Buffer
	writer := json.NewEncoder(&b)
	writer.SetEscapeHTML(false)
	if err := writer.Encode(fields); err != nil {
		t.Fatal(err)
	}
	return bytes.TrimSuffix(b.Bytes(), []byte{'\n'})
}

func independentlyCheckSeal(t *testing.T, raw []byte, key, domain string) {
	t.Helper()
	fields := map[string]any{}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&fields); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, independentCanonical(t, fields)) {
		t.Fatalf("%s wire order or encoding is not canonical", key)
	}
	saved := fields[key]
	fields[key] = ""
	if expected := independentHash(domain, independentCanonical(t, fields)); saved != expected {
		t.Fatalf("%s mismatched independent seal: %v ≠ %s", key, saved, expected)
	}
}

func independentlyCheckReceipt(t *testing.T, receipt routingReceipt) {
	t.Helper()
	raw, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	proposal, err := json.Marshal(receipt.Proposal)
	if err != nil {
		t.Fatal(err)
	}
	independentlyCheckSeal(t, raw, "receipt_sha256", "forgeos.governance.declared-reflection-routing-receipt.v1")
	if independently := independentHash("forgeos.governance.reflection-proposal-descriptor.v1", proposal); independently != receipt.ProposalSHA256 {
		t.Fatalf("incorrect proposal seal: %s ≠ %s", independently, receipt.ProposalSHA256)
	}
}

func independentHash(domain string, content []byte) string {
	digest := sha256.Sum256([]byte(strings.Join([]string{domain, string(content)}, "\x00")))
	return hex.EncodeToString(digest[:])
}
