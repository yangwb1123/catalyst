package reviewcaseassessment

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestRequiredHighRiskAndAnyBlockerRemainOrthogonal(t *testing.T) {
	value, policy := exampleReview()
	value.Reviews[1].Findings = []Finding{exampleFinding("finding:security", "INFO", "HIGH")}
	value.Reviews = append(value.Reviews, exampleReviewFor("z", "operations", "operations-reviewer", "auditor:operations",
		exampleFinding("finding:operations", "BLOCKER", "NA")))
	report, output, caseBytes, policyBytes := assessFixture(t, value, policy)
	if report.FindingGateStatus != "blocked" ||
		!slices.Equal(report.Reasons, []string{"blocking_finding_unresolved"}) {
		t.Fatalf("a positive verdict cannot hide either hard finding: %#v", report)
	}
	expectFinding(t, report.Findings[0], "INFO", "HIGH", "required_domain_critical_or_high_risk")
	expectFinding(t, report.Findings[1], "BLOCKER", "NA", "finding_severity_blocker")
	assertScopedReviewReport(t, report)
	if err := Replay(output, caseBytes, policyBytes); err != nil {
		t.Fatal(err)
	}
	assertReviewReportSeal(t, output)
}

func TestFindingGateCannotOverstateScopedNoBlocker(t *testing.T) {
	value, policy := exampleReview()
	value.Reviews = append(value.Reviews, exampleReviewFor("z", "operations", "operations-reviewer", "auditor:operations",
		exampleFinding("finding:operations", "MAJOR", "CRITICAL")))
	report, _, _, _ := assessFixture(t, value, policy)
	if report.FindingGateStatus != "no_blocking_finding_in_supplied_case" || len(report.Reasons) != 0 ||
		len(report.Findings) != 1 || report.Findings[0].Blocking || report.Findings[0].DomainRisk != "CRITICAL" {
		t.Fatalf("optional domain risk disappeared or was treated as a required finding: %#v", report)
	}
	assertScopedReviewReport(t, report)
}

func TestUnknownWhenRequiredReviewCoverageIsMissingOrAmbiguous(t *testing.T) {
	for _, tc := range []struct {
		name, coverage string
		mutate         func(*Case)
	}{
		{"empty report", "missing", func(value *Case) { value.Reviews = []Review{} }},
		{"missing", "missing", func(value *Case) { value.Reviews = value.Reviews[:1] }},
		{"implements change", "incomplete_or_ambiguous", func(value *Case) { value.Reviews[1].ReviewerID = "dev:writer" }},
		{"wrong role", "incomplete_or_ambiguous", func(value *Case) { value.Reviews[1].ReviewerRole = "architecture-reviewer" }},
		{"no checks", "incomplete_or_ambiguous", func(value *Case) { value.Reviews[1].Checks = []Check{} }},
		{"non-fresh", "incomplete_or_ambiguous", func(value *Case) { value.Reviews[1].FreshContext = false }},
		{"abstaining", "incomplete_or_ambiguous", func(value *Case) { value.Reviews[1].Verdict = "ABSTAIN" }},
		{"duplicate reviewer", "incomplete_or_ambiguous", duplicateSecurityReviewer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value, policy := exampleReview()
			tc.mutate(&value)
			report, _, _, _ := assessFixture(t, value, policy)
			if report.FindingGateStatus != "unknown" || report.DeclaredCoverage[1].Status != tc.coverage ||
				!slices.Contains(report.Reasons, "required_declared_coverage_unresolved") {
				t.Fatalf("required coverage ambiguity became a favorable finding signal: %#v", report)
			}
			assertScopedReviewReport(t, report)
		})
	}
}

func duplicateSecurityReviewer(value *Case) {
	copy := value.Reviews[1]
	copy.ReviewID = "review:z"
	value.Reviews = append(value.Reviews, copy)
}

func assertScopedReviewReport(t *testing.T, report assessment) {
	t.Helper()
	if report.Authorization != "none" || report.IndependenceVerification != "not_performed" ||
		report.PolicyTrust != "caller_declared_only" || report.ReleaseReadiness != "not_evaluated" ||
		report.RiskAcceptance != "not_evaluated" {
		t.Fatalf("report attributes authority to detached declarations: %#v", report)
	}
}

func assertReviewReportSeal(t *testing.T, output []byte) {
	t.Helper()
	var fields map[string]any
	if err := json.Unmarshal(output, &fields); err != nil {
		t.Fatal(err)
	}
	got := fields["assessment_sha256"]
	fields["assessment_sha256"] = ""
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(fields); err != nil {
		t.Fatal(err)
	}
	preimage := "forgeos.governance.declared-review-finding-assessment.v1\x00" + strings.TrimSuffix(buffer.String(), "\n")
	digest := sha256.Sum256([]byte(preimage))
	if got != hex.EncodeToString(digest[:]) {
		t.Fatal("assessment seal is not the expected domain plus recursively sorted canonical JSON")
	}
}

func expectFinding(t *testing.T, row findingResult, severity, risk string, reasons ...string) {
	t.Helper()
	if row.FindingSeverity != severity || row.DomainRisk != risk || !row.Blocking ||
		!slices.Equal(row.BlockingReasons, reasons) || !validSHA(row.FindingSHA256) {
		t.Fatalf("wrong orthogonal finding projection: %#v", row)
	}
}

func assessFixture(t *testing.T, value Case, policy Policy) (assessment, []byte, []byte, []byte) {
	t.Helper()
	caseBytes, policyBytes := reviewWire(t, value, policy)
	output, err := Build(caseBytes, policyBytes)
	if err != nil {
		t.Fatal(err)
	}
	var report assessment
	if err := json.Unmarshal(output, &report); err != nil {
		t.Fatal(err)
	}
	if report.CaseSHA256 != rawTestDigest(caseBytes) || report.PolicySHA256 != rawTestDigest(policyBytes) {
		t.Fatal("report did not retain both exact raw input identities")
	}
	return report, output, caseBytes, policyBytes
}

func reviewWire(t *testing.T, value Case, policy Policy) ([]byte, []byte) {
	t.Helper()
	policyBytes, err := CanonicalPolicyJSON(policy)
	if err != nil {
		t.Fatal(err)
	}
	value.PolicySHA256 = rawTestDigest(policyBytes)
	bindFixtureReviewRows(t, &value)
	caseBytes, err := CanonicalCaseJSON(value)
	if err != nil {
		t.Fatal(err)
	}
	return caseBytes, policyBytes
}

func bindFixtureReviewRows(t *testing.T, value *Case) {
	t.Helper()
	binding, err := DeclaredReviewBindingSHA256(value.Subject, value.PolicySHA256)
	if err != nil {
		t.Fatal(err)
	}
	value.Reviews = slices.Clone(value.Reviews)
	for i := range value.Reviews {
		value.Reviews[i].BindingSHA256 = binding
	}
}

func rawTestDigest(value []byte) string {
	digest := sha256.Sum256(value)
	return hex.EncodeToString(digest[:])
}

func exampleReview() (Case, Policy) {
	subject := Subject{CaseID: "case:checkout", ChangeID: "change:checkout", SourceRevision: "git:synthetic",
		ArtifactSHA256: strings.Repeat("a", 64), ContextSHA256: strings.Repeat("b", 64), SourceSHA256: strings.Repeat("c", 64)}
	policy := Policy{APIVersion: PolicyAPI, Subject: subject, RequiredDomains: []DomainRequirement{
		{Domain: "architecture", ReviewerRole: "architecture-reviewer"},
		{Domain: "security", ReviewerRole: "security-reviewer"},
	}}
	value := Case{APIVersion: CaseAPI, Subject: subject, ImplementerIDs: []string{"dev:writer"},
		EvaluatedAtUnixMS: 128, Closures: []Closure{}, Waivers: []Waiver{}, Reviews: []Review{
			exampleReviewFor("architecture", "architecture", "architecture-reviewer", "auditor:architecture"),
			exampleReviewFor("security", "security", "security-reviewer", "auditor:security"),
		}}
	return value, policy
}

func exampleReviewFor(id, domain, role, reviewer string, findings ...Finding) Review {
	return Review{ReviewID: "review:" + id, Domain: domain, ReviewerID: reviewer, ReviewerRole: role,
		Model: "synthetic:local", Verdict: "APPROVE", FreshContext: true,
		Checks:   []Check{{CheckID: "check:scoped", Kind: "executed", EvidenceRefs: []string{"evidence:scoped"}}},
		Findings: append([]Finding{}, findings...)}
}

func exampleFinding(id, severity, risk string) Finding {
	return Finding{FindingID: id, Title: "Scoped synthetic issue", Location: "example/config.go:12",
		Premise: "observed", EvidenceRefs: []string{"evidence:regression"}, OwnerID: "dev:writer",
		DomainRisk: risk, FindingSeverity: severity, FailureScenario: "A scoped invariant differs.", Likelihood: "<known limit>",
		Fix: "Retain the invariant across the change.", Test: "Run the exact scoped regression."}
}
