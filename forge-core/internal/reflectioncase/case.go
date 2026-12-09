package reflectioncase

import "fmt"

// Binding scopes this request to the exact declared task and selected
// ContextPackage. ArtifactSHA256 names a caller value, not a file read.
type Binding struct {
	ArtifactSHA256   string `json:"artifact_sha256"`
	AsOfUnixMS       int64  `json:"as_of_unix_ms"`
	ChangeID         string `json:"change_id"`
	ContextSHA256    string `json:"context_sha256"`
	PolicySHA256     string `json:"policy_sha256"`
	ProjectID        string `json:"project_id"`
	RunID            string `json:"run_id"`
	SourceRevision   string `json:"source_revision"`
	SourceTreeSHA256 string `json:"source_tree_sha256"`
	TaskID           string `json:"task_id"`
}

// AssumptionRequirement identifies an exact native assumption and separately
// declares whether the caller used it as a guard. It does not attest that use.
type AssumptionRequirement struct {
	RecordID    string `json:"record_id"`
	UsedAsGuard bool   `json:"used_as_guard"`
}

// VerificationRequirement may lack a command record. Missing or unavailable
// material is a finding, never an implied successful verification.
type VerificationRequirement struct {
	CheckID       string  `json:"check_id"`
	CommandSHA256 string  `json:"command_sha256"`
	EvidenceID    *string `json:"evidence_id"`
	EvidenceType  string  `json:"evidence_type"`
}

// Case is the closed bounded R0 inventory. Its omitted business dimensions
// cannot be judged by this limited deterministic profile.
type Case struct {
	APIVersion            string                    `json:"api_version"`
	Assumptions           []AssumptionRequirement   `json:"assumptions"`
	Binding               Binding                   `json:"binding"`
	Canonicalization      string                    `json:"canonicalization"`
	CaseID                string                    `json:"case_id"`
	RequiredVerifications []VerificationRequirement `json:"required_verifications"`
}

// CommandWitness provides optional exact native adaptation request bytes for
// one selected EvidenceRecord. The adapter does not authenticate an actual run.
type CommandWitness struct {
	EvidenceID  string
	RequestJSON []byte
}

// FirstPassInput intentionally has no Executor rationale. Context prose is
// structurally reassembled but never interpreted as findings or authority.
// Inputs must not be mutated while being assessed.
type FirstPassInput struct {
	CaseJSON           []byte
	CommandWitnesses   []CommandWitness
	ContextPackageJSON []byte
	ContextRequestJSON []byte
	RecordsJSON        []byte
}

// CanonicalCaseJSON encodes exactly one bounded declaration.
func CanonicalCaseJSON(value Case) ([]byte, error) {
	if value.APIVersion != CaseAPI || value.Canonicalization != Canonicalization || !identifier(value.CaseID) {
		return nil, fmt.Errorf("invalid reflection case identity or profile")
	}
	if !validBinding(value.Binding) {
		return nil, fmt.Errorf("invalid reflection case task or digest binding")
	}
	if err := validateCaseInventory(value.Assumptions, value.RequiredVerifications); err != nil {
		return nil, err
	}
	return encode(value, maxCaseBytes)
}

func validBinding(value Binding) bool {
	for _, label := range []string{value.ChangeID, value.ProjectID, value.RunID, value.SourceRevision, value.TaskID} {
		if !identifier(label) {
			return false
		}
	}
	return value.AsOfUnixMS >= 0 && digest(value.ArtifactSHA256) && digest(value.ContextSHA256) &&
		digest(value.PolicySHA256) && digest(value.SourceTreeSHA256)
}

func validateCaseInventory(assumptions []AssumptionRequirement, checks []VerificationRequirement) error {
	if assumptions == nil || len(assumptions) > maxSelection || len(checks) == 0 || len(checks) > maxSelection {
		return fmt.Errorf("reflection case must declare bounded ordered assumptions and at least one verification")
	}
	for i, item := range assumptions {
		if !identifier(item.RecordID) || i > 0 && assumptions[i-1].RecordID >= item.RecordID {
			return fmt.Errorf("assumptions must be uniquely ordered by exact record ID")
		}
	}
	seen := make(map[string]bool, len(checks))
	for i, item := range checks {
		if !identifier(item.CheckID) || !digest(item.CommandSHA256) ||
			(item.EvidenceType != "test_run" && item.EvidenceType != "gate_result") ||
			i > 0 && checks[i-1].CheckID >= item.CheckID {
			return fmt.Errorf("verifications must use supported evidence types and uniquely ordered check IDs")
		}
		if item.EvidenceID != nil {
			if !identifier(*item.EvidenceID) || seen[*item.EvidenceID] {
				return fmt.Errorf("a verification evidence record may bind only one selected verification")
			}
			seen[*item.EvidenceID] = true
		}
	}
	return nil
}
