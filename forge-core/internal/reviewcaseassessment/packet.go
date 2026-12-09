// Package reviewcaseassessment projects exact declared review findings and
// domain coverage. It does not authenticate reviewers, establish independence,
// accept risk, clear blockers, or grant permission to release.
package reviewcaseassessment

const (
	CaseAPI       = "forgeos.governance.declared-review-case/v1"
	PolicyAPI     = "forgeos.governance.declared-review-finding-policy/v1"
	assessmentAPI = "forgeos.governance.declared-review-finding-assessment/v1"
	canonicalV1   = "forgeos.canonical-json/v1"
)

// Subject binds all inputs to a single exact declared change. These identifiers
// and digests do not resolve or authenticate the underlying artifacts.
type Subject struct {
	ArtifactSHA256 string `json:"artifact_sha256"`
	CaseID         string `json:"case_id"`
	ChangeID       string `json:"change_id"`
	ContextSHA256  string `json:"context_sha256"`
	SourceRevision string `json:"source_revision"`
	SourceSHA256   string `json:"source_sha256"`
}

type DomainRequirement struct {
	Domain       string `json:"domain"`
	ReviewerRole string `json:"reviewer_role"`
}

// Policy is a detached caller declaration for one case. No policy issuer or
// semantic applicability is authenticated here.
type Policy struct {
	APIVersion      string              `json:"api_version"`
	RequiredDomains []DomainRequirement `json:"required_domains"`
	Subject         Subject             `json:"subject"`
}

// Case is an authored packet. PolicySHA256 is raw SHA-256 of the exact compact
// Declared Policy bytes passed alongside it.
type Case struct {
	APIVersion        string    `json:"api_version"`
	Closures          []Closure `json:"closure_declarations"`
	EvaluatedAtUnixMS int64     `json:"evaluated_at_unix_ms"`
	ImplementerIDs    []string  `json:"implementer_ids"`
	PolicySHA256      string    `json:"policy_sha256"`
	Reviews           []Review  `json:"reviews"`
	Subject           Subject   `json:"subject"`
	Waivers           []Waiver  `json:"waiver_declarations"`
}

type Review struct {
	// BindingSHA256 is computed by DeclaredReviewBindingSHA256. It cannot
	// authenticate a reviewer or prevent reauthoring a different declaration.
	BindingSHA256 string    `json:"binding_sha256"`
	Checks        []Check   `json:"checks"`
	Domain        string    `json:"domain"`
	Findings      []Finding `json:"findings"`
	FreshContext  bool      `json:"fresh_context"` // authored intent, not independently verified freshness
	Model         string    `json:"model"`
	ReviewID      string    `json:"review_id"`
	ReviewerID    string    `json:"reviewer_id"`
	ReviewerRole  string    `json:"reviewer_role"`
	Verdict       string    `json:"verdict"`
}

type Check struct {
	CheckID      string   `json:"check_id"`
	EvidenceRefs []string `json:"evidence_refs"`
	Kind         string   `json:"kind"`
}

// Finding separates delivery disposition from domain risk; the original
// labels are never collapsed into a score or rewritten.
type Finding struct {
	DomainRisk      string   `json:"domain_risk"`
	EvidenceRefs    []string `json:"evidence_refs"`
	FailureScenario string   `json:"failure_scenario"`
	FindingID       string   `json:"finding_id"`
	FindingSeverity string   `json:"finding_severity"`
	Fix             string   `json:"fix"`
	Likelihood      string   `json:"likelihood"`
	Location        string   `json:"location"`
	OwnerID         string   `json:"owner_id"`
	Premise         string   `json:"premise"`
	Test            string   `json:"test"`
	Title           string   `json:"title"`
}

type Closure struct {
	EvidenceRefs     []string `json:"evidence_refs"`
	ExpiresAtUnixMS  int64    `json:"expires_at_unix_ms"`
	FindingID        string   `json:"finding_id"`
	FindingSHA256    string   `json:"finding_sha256"`
	ReviewedAtUnixMS int64    `json:"reviewed_at_unix_ms"`
	ReviewerID       string   `json:"reviewer_id"`
}

type Waiver struct {
	ApprovalRecordSHA256 string   `json:"approval_record_sha256"`
	ApproverID           string   `json:"approver_id"`
	AuthorityDomain      string   `json:"authority_domain"`
	CompensatingControls []string `json:"compensating_controls"`
	ExpiresAtUnixMS      int64    `json:"expires_at_unix_ms"`
	FindingID            string   `json:"finding_id"`
	FindingSHA256        string   `json:"finding_sha256"`
	IssuedAtUnixMS       int64    `json:"issued_at_unix_ms"`
	RiskAcceptanceRef    string   `json:"risk_acceptance_ref"`
}
