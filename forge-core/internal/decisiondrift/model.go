// Package decisiondrift projects a read-only, declared reconciliation candidate.
// It does not authenticate state, verify permissions, or perform a transition.
package decisiondrift

const (
	RequestAPIVersion = "forgeos.governance.decision-drift-request/v1"
	ReportAPIVersion  = "forgeos.governance.decision-drift-disposition/v1"
	canonicalization  = "forgeos.canonical-json/v1"
	maxRequestBytes   = 16 * 1024
	maxBasisBytes     = 4 * 1024 * 1024 // ADR-0060 assessment request limit.
	maxReportBytes    = 16 * 1024
)

// Scope is the exact work/project/change identity shared by both observations
// and (outside DRAFT) the declared ADR-0060 receipt chain.
type Scope struct {
	ChangeID  string `json:"change_id"`
	ProjectID string `json:"project_id"`
	WorkID    string `json:"work_id"`
}

// Fingerprints are exact opaque lowercase SHA-256 values. World is a declared
// world fingerprint, not a source tree or an independently observed snapshot.
type Fingerprints struct {
	ContextSHA256 string `json:"context_sha256"`
	PolicySHA256  string `json:"policy_sha256"`
	WorldSHA256   string `json:"world_sha256"`
}

// Observation is a scoped declaration, not runtime evidence. Null fingerprints
// are explicitly unknown. ExternalEffect is none, known, or unknown.
type Observation struct {
	ContextSHA256    *string `json:"context_sha256"`
	ExternalEffect   string  `json:"external_effect"`
	ObservedAtUnixMS int64   `json:"observed_at_unix_ms"`
	PolicySHA256     *string `json:"policy_sha256"`
	Scope            Scope   `json:"scope"`
	WorldSHA256      *string `json:"world_sha256"`
}

// Head is a declared state binding. Only an initial DRAFT has sequence zero
// and a null receipt hash. DRAFT reached by a resume edge is receipt-bound.
type Head struct {
	ReceiptSHA256 *string `json:"receipt_sha256"`
	Sequence      int64   `json:"sequence"`
	State         string  `json:"state"`
}

// Request names one comparison and its explicit declaration time.
// BasisRequestSHA256 pins the separate exact canonical ADR-0060 assessment
// request (the head receipt and its predecessor), or null for initial DRAFT.
type Request struct {
	APIVersion         string       `json:"api_version"`
	Baseline           Fingerprints `json:"baseline"`
	BasisRequestSHA256 *string      `json:"basis_request_sha256"`
	Canonicalization   string       `json:"canonicalization"`
	Current            Head         `json:"current"`
	EvaluatedAtUnixMS  int64        `json:"evaluated_at_unix_ms"`
	Observed           Observation  `json:"observed"`
	ReworkTarget       *string      `json:"rework_target"`
	Scope              Scope        `json:"scope"`
}

type relations struct {
	Context string `json:"context"`
	Policy  string `json:"policy"`
	World   string `json:"world"`
}

type candidate struct {
	EdgeBasis    string  `json:"edge_basis"`
	FromState    string  `json:"from_state"`
	ResumeState  *string `json:"resume_state"`
	ReworkTarget *string `json:"rework_target"`
	ToState      string  `json:"to_state"`
}

type report struct {
	APIVersion                 string     `json:"api_version"`
	AuthorizationDecision      string     `json:"authorization_decision"`
	BasisAssessmentSHA256      *string    `json:"basis_assessment_sha256"`
	Candidate                  *candidate `json:"candidate"`
	Canonicalization           string     `json:"canonicalization"`
	CASVerification            string     `json:"cas_verification"`
	Current                    Head       `json:"current"`
	Disposition                string     `json:"disposition"`
	EffectAttestation          bool       `json:"effect_attestation"`
	EvaluatedAtUnixMS          int64      `json:"evaluated_at_unix_ms"`
	ExternalEffect             string     `json:"external_effect"`
	PreferredState             *string    `json:"preferred_state"`
	ReasonCode                 string     `json:"reason_code"`
	Relations                  relations  `json:"relations"`
	ReportSHA256               string     `json:"report_sha256"`
	RequestSHA256              string     `json:"request_sha256"`
	Scope                      Scope      `json:"scope"`
	StateAuthentication        string     `json:"state_authentication"`
	TransitionAttestation      bool       `json:"transition_attestation"`
	TransitionVocabularySHA256 string     `json:"transition_vocabulary_sha256"`
	Trigger                    string     `json:"trigger"`
}
