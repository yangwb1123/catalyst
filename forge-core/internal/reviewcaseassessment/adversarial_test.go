package reviewcaseassessment

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestDetachedValidLookingClosureAndWaiverNeverClearBlocker(t *testing.T) {
	value, policy := exampleReview()
	value.Reviews[1].Findings = []Finding{exampleFinding("finding:security", "BLOCKER", "CRITICAL")}
	initial, _, _, _ := assessFixture(t, value, policy)
	id, seal := initial.Findings[0].FindingID, initial.Findings[0].FindingSHA256
	for _, tc := range []struct {
		name, actor, status string
		change              func(*Closure, *Waiver)
	}{
		{"different names are not independence proof", "auditor:operator", "declared_only_authority_unverified", nil},
		{"reporter cannot clear their own", "auditor:security", "reporter_or_implementer_disallowed", nil},
		{"implementer cannot clear", "dev:writer", "reporter_or_implementer_disallowed", nil},
		{"expired at precise boundary", "auditor:operator", "outside_declared_validity", func(c *Closure, w *Waiver) {
			c.ExpiresAtUnixMS, w.ExpiresAtUnixMS = 128, 128
		}},
		{"before issuance", "auditor:operator", "outside_declared_validity", func(c *Closure, w *Waiver) {
			c.ReviewedAtUnixMS, w.IssuedAtUnixMS = 129, 129
		}},
		{"same-shaped cross-finding digest", "auditor:operator", "finding_binding_mismatch", func(c *Closure, w *Waiver) {
			c.FindingSHA256, w.FindingSHA256 = strings.Repeat("d", 64), strings.Repeat("d", 64)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := value
			input.Closures = []Closure{fixtureClosure(id, seal, tc.actor)}
			input.Waivers = []Waiver{fixtureWaiver(id, seal, tc.actor)}
			if tc.change != nil {
				tc.change(&input.Closures[0], &input.Waivers[0])
			}
			report, _, _, _ := assessFixture(t, input, policy)
			finding := report.Findings[0]
			if report.FindingGateStatus != "blocked" || finding.ClosureStatus != tc.status || finding.WaiverStatus != tc.status {
				t.Fatalf("detached disposition cleared a finding or hid its status: %#v", report)
			}
			expectFinding(t, finding, "BLOCKER", "CRITICAL", "finding_severity_blocker", "required_domain_critical_or_high_risk")
		})
	}
}

func TestScopeBindsEveryCaseDimensionAndExactPolicy(t *testing.T) {
	value, policy := exampleReview()
	caseBytes, policyBytes := reviewWire(t, value, policy)
	for _, tc := range []struct {
		name   string
		mutate func(*Subject)
	}{
		{"case", func(s *Subject) { s.CaseID = "case:other" }},
		{"change", func(s *Subject) { s.ChangeID = "change:other" }},
		{"revision", func(s *Subject) { s.SourceRevision = "git:other" }},
		{"source", func(s *Subject) { s.SourceSHA256 = strings.Repeat("1", 64) }},
		{"context", func(s *Subject) { s.ContextSHA256 = strings.Repeat("2", 64) }},
		{"artifact", func(s *Subject) { s.ArtifactSHA256 = strings.Repeat("3", 64) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			other := value
			tc.mutate(&other.Subject)
			movedCase, _ := reviewWire(t, other, policy)
			expectCaseReject(t, movedCase, policyBytes, "does not bind the exact")
		})
	}
	policy.RequiredDomains = policy.RequiredDomains[:1]
	if changed, err := CanonicalPolicyJSON(policy); err != nil {
		t.Fatal(err)
	} else {
		expectCaseReject(t, caseBytes, changed, "does not bind the exact")
	}
}

func TestRejectsNonCanonicalOrAuthorityBearingCase(t *testing.T) {
	value, policy := exampleReview()
	caseBytes, policyBytes := reviewWire(t, value, policy)
	for _, tc := range []struct {
		name string
		raw  []byte
	}{
		{"padding", append(bytes.Clone(caseBytes), '\n')},
		{"duplicate field", replaceCase(t, caseBytes, `"fresh_context":true`, `"fresh_context":true,"fresh_context":true`)},
		{"aliased field", replaceCase(t, caseBytes, `"fresh_context"`, `"FRESH_CONTEXT"`)},
		{"missing default field", replaceCase(t, caseBytes, `"closure_declarations":[],`, "")},
		{"null collection", replaceCase(t, caseBytes, `"closure_declarations":[]`, `"closure_declarations":null`)},
		{"legacy approval text", replaceCase(t, caseBytes, `"verdict":"APPROVE"`, `"verdict":"VERDICT: APPROVE"`)},
		{"scope marked authorized", replaceCase(t, caseBytes, `"subject":{`, `"authorization":"granted","subject":{`)},
		{"score overrides risk", replaceCase(t, caseBytes, `"subject":{`, `"score":100,"subject":{`)},
		{"trailing value", append(bytes.Clone(caseBytes), []byte("{}")...)},
		{"exceeds byte bound", make([]byte, maxCaseBytes+1)},
	} {
		t.Run(tc.name, func(t *testing.T) { expectCaseReject(t, tc.raw, policyBytes, "") })
	}
}

func TestUnchangedReviewRowCannotMoveToNewValidCaseOrPolicy(t *testing.T) {
	value, policy := exampleReview()
	value.Reviews[1].Findings = []Finding{exampleFinding("finding:security", "MAJOR", "HIGH")}
	original, _ := reviewWire(t, value, policy)
	priorRow := fixtureReviewRow(t, original, 1)
	for _, tc := range []struct {
		name   string
		mutate func(*Case, *Policy)
	}{
		{"new source revision and artifacts", func(current *Case, rules *Policy) {
			current.Subject.SourceRevision = "git:recaptured"
			current.Subject.SourceSHA256 = strings.Repeat("6", 64)
			current.Subject.ArtifactSHA256 = strings.Repeat("7", 64)
			rules.Subject = current.Subject
		}},
		{"new exact policy with same subject", func(_ *Case, rules *Policy) {
			rules.RequiredDomains = rules.RequiredDomains[:1]
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			current, rules := value, policy
			tc.mutate(&current, &rules)
			newCase, newPolicy := reviewWire(t, current, rules)
			if _, err := Build(newCase, newPolicy); err != nil {
				t.Fatalf("new version must independently be admissible: %v", err)
			}
			currentRow := fixtureReviewRow(t, newCase, 1)
			joined := replaceCase(t, newCase, string(currentRow), string(priorRow))
			if bytes.Equal(joined, newCase) || !bytes.Equal(fixtureReviewRow(t, joined, 1), priorRow) {
				t.Fatal("splice did not preserve an exact unchanged old review row")
			}
			expectCaseReject(t, joined, newPolicy, "review entry does not bind the exact case subject and policy")
		})
	}
}

func fixtureReviewRow(t *testing.T, input []byte, index int) json.RawMessage {
	t.Helper()
	var value struct {
		Reviews []json.RawMessage `json:"reviews"`
	}
	if err := json.Unmarshal(input, &value); err != nil || index < 0 || len(value.Reviews) <= index {
		t.Fatalf("fixture did not contain the selected detached review row: %v", err)
	}
	return value.Reviews[index]
}

func TestClosureTargetAndCallerResealCannotOverrideReconstruction(t *testing.T) {
	value, policy := exampleReview()
	value.Reviews[1].Findings = []Finding{exampleFinding("finding:security", "BLOCKER", "CRITICAL")}
	report, _, caseBytes, policyBytes := assessFixture(t, value, policy)
	report.Authorization, report.FindingGateStatus = "granted", "no_blocking_finding_in_supplied_case"
	report.AssessmentSHA256 = ""
	raw, err := encode(report, maxResultBytes)
	if err != nil {
		t.Fatal(err)
	}
	report.AssessmentSHA256 = contentDigest(assessmentDomain, raw)
	raw, err = encode(report, maxResultBytes)
	if err != nil {
		t.Fatal(err)
	}
	if err := Replay(raw, caseBytes, policyBytes); err == nil {
		t.Fatal("forged report was admitted despite evaluating exact inputs")
	}
	value.Closures = []Closure{fixtureClosure("finding:unknown", report.Findings[0].FindingSHA256, "auditor:operator")}
	missing, _ := reviewWire(t, value, policy)
	expectCaseReject(t, missing, policyBytes, "does not resolve to a finding")
}

func TestStrictDispositionAndMissingEvidenceReject(t *testing.T) {
	value, policy := exampleReview()
	value.Reviews[1].Findings = []Finding{exampleFinding("finding:security", "MAJOR", "HIGH")}
	report, _, _, _ := assessFixture(t, value, policy)
	value.PolicySHA256 = report.PolicySHA256
	bindFixtureReviewRows(t, &value)
	waiver := fixtureWaiver("finding:security", report.Findings[0].FindingSHA256, "auditor:operator")
	for _, mutate := range []func(*Waiver){
		func(w *Waiver) { w.AuthorityDomain = "" },
		func(w *Waiver) { w.CompensatingControls = []string{} },
		func(w *Waiver) { w.ExpiresAtUnixMS = w.IssuedAtUnixMS },
	} {
		candidate := waiver
		mutate(&candidate)
		copy := value
		copy.Waivers = []Waiver{candidate}
		if _, err := CanonicalCaseJSON(copy); err == nil {
			t.Fatal("waiver omitted required authority reference, controls, or time window")
		}
	}
	value.Reviews[1].Findings[0].EvidenceRefs = []string{}
	if _, err := CanonicalCaseJSON(value); err == nil {
		t.Fatal("observed finding with no evidence ref was admitted")
	}
}

func expectCaseReject(t *testing.T, caseBytes, policyBytes []byte, message string) {
	t.Helper()
	result, err := Build(caseBytes, policyBytes)
	if err == nil || result != nil || !strings.Contains(err.Error(), message) {
		t.Fatalf("expected no assessment and error %q, got %q / %v", message, result, err)
	}
}

func replaceCase(t *testing.T, original []byte, old, next string) []byte {
	t.Helper()
	if !json.Valid(original) || !bytes.Contains(original, []byte(old)) {
		t.Fatal("test input was not modified")
	}
	return bytes.Replace(original, []byte(old), []byte(next), 1)
}

func fixtureClosure(id, digest, actor string) Closure {
	return Closure{FindingID: id, FindingSHA256: digest, ReviewerID: actor,
		ReviewedAtUnixMS: 100, ExpiresAtUnixMS: 140, EvidenceRefs: []string{"evidence:fix-retest"}}
}

func fixtureWaiver(id, digest, actor string) Waiver {
	return Waiver{FindingID: id, FindingSHA256: digest, ApproverID: actor, AuthorityDomain: "declared:safety",
		ApprovalRecordSHA256: strings.Repeat("e", 64), RiskAcceptanceRef: "risk:temporary",
		IssuedAtUnixMS: 100, ExpiresAtUnixMS: 140, CompensatingControls: []string{"control:reduce-exposure"}}
}
