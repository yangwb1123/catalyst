// Package minimalunsatisfiedcore derives a scoped conflict witness from one
// exact caller-declared, finite candidate-by-hard-constraint matrix. It does
// not discover candidates, activate rules, verify evidence or change policy.
package minimalunsatisfiedcore

const (
	RequestAPI       = "forgeos.governance.declared-minimal-unsatisfied-core-request/v1"
	reportAPI        = "forgeos.governance.declared-minimal-unsatisfied-core/v1"
	Canonicalization = "forgeos.canonical-json/v1"
	maxOptions       = 32
	maxConstraints   = 32
	maxRequestBytes  = 384 << 10
	maxReportBytes   = 256 << 10
)

const (
	subjectDomain    = "forgeos.governance.minimal-unsatisfied-core-subject.v1\x00"
	evaluationDomain = "forgeos.governance.minimal-unsatisfied-core-evaluation-binding.v1\x00"
	requestDomain    = "forgeos.governance.minimal-unsatisfied-core-request.v1\x00"
	reportDomain     = "forgeos.governance.minimal-unsatisfied-core.v1\x00"
)

const (
	Satisfied   = "satisfied"
	Unsatisfied = "unsatisfied"
	Unknown     = "unknown"
)

// Binding contains declared identities, not externally resolved snapshots.
type Binding struct {
	ArtifactSHA256 string `json:"artifact_sha256"`
	ChangeID       string `json:"change_id"`
	ContextSHA256  string `json:"context_sha256"`
	PolicySHA256   string `json:"policy_sha256"`
	ProjectID      string `json:"project_id"`
	SourceSHA256   string `json:"source_sha256"`
	TaskID         string `json:"task_id"`
	WorldSHA256    string `json:"world_sha256"`
}

type Candidate struct {
	ID     string `json:"candidate_id"`
	SHA256 string `json:"candidate_sha256"`
}

// Constraint is a caller-selected active hard gate. The classification and
// digest are declarations; this package does not resolve the underlying rule.
type Constraint struct {
	AuthorityLevel string `json:"authority_level"`
	ID             string `json:"constraint_id"`
	SHA256         string `json:"constraint_sha256"`
	Enforcement    string `json:"enforcement"`
}

type Cell struct {
	ConstraintID   string  `json:"constraint_id"`
	EvidenceSHA256 *string `json:"evidence_sha256"`
	Status         string  `json:"status"`
}

type Evaluation struct {
	BindingSHA256 string `json:"binding_sha256"`
	CandidateID   string `json:"candidate_id"`
	Results       []Cell `json:"results"`
}

// Request provides a complete matrix in candidate and constraint ID order.
// Completeness is an exact shape property over these declared finite lists,
// not an assertion that the lists cover all possible choices or policies.
type Request struct {
	APIVersion       string       `json:"api_version"`
	Binding          Binding      `json:"binding"`
	Candidates       []Candidate  `json:"candidates"`
	Canonicalization string       `json:"canonicalization"`
	Constraints      []Constraint `json:"constraints"`
	Evaluations      []Evaluation `json:"evaluations"`
}
