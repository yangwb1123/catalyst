package proposalboundgrantrequestcontract

import (
	"encoding/json"

	ats "forgeos/forge-core/internal/authorizedtransactionspeccontract"
	kd "forgeos/forge-core/internal/kerneldecisioncontract"
	op "forgeos/forge-core/internal/kerneloperationalcontract"
)

type ApprovalRef struct {
	ApprovalID      string `json:"approval_id"`
	ApprovalSHA256  string `json:"approval_sha256"`
	AuthorityDomain string `json:"authority_domain"`
}

type RequestBindings struct {
	ContextSHA256    string `json:"context_sha256"`
	ImpactSHA256     string `json:"impact_sha256"`
	PlanSHA256       string `json:"plan_sha256"`
	PolicySHA256     string `json:"policy_sha256"`
	RiskSHA256       string `json:"risk_sha256"`
	SourceRevision   string `json:"source_revision"`
	SourceTreeSHA256 string `json:"source_tree_sha256"`
}

type ProposalRef struct {
	DecisionTransactionID     string `json:"decision_transaction_id"`
	DecisionTransactionSHA256 string `json:"decision_transaction_sha256"`
}

type ScopeClause struct {
	Resources []json.RawMessage `json:"resources"`
}

type Scope struct {
	Allow    []ScopeClause     `json:"allow"`
	Deny     []json.RawMessage `json:"deny"`
	EffectID string            `json:"effect_id"`
}

type SeparationOfDuty struct {
	Requester            op.Principal `json:"requester"`
	RequiredDistinctions []string     `json:"required_distinctions"`
}

type UsagePolicy struct {
	AtomicReservationRequired bool   `json:"atomic_reservation_required"`
	ConcurrentUse             string `json:"concurrent_use"`
	ConsumptionMode           string `json:"consumption_mode"`
	Replay                    string `json:"replay"`
	UncertainEffect           string `json:"uncertain_effect"`
	UsageLedgerRequired       bool   `json:"usage_ledger_required"`
}

type Request struct {
	APIVersion                   string                  `json:"api_version"`
	ApprovalAuthenticationState  string                  `json:"approval_authentication_state"`
	ApprovalRefs                 []ApprovalRef           `json:"approval_refs"`
	Attestations                 kd.DecisionAttestations `json:"attestations"`
	AuthorizationDecision        string                  `json:"authorization_decision"`
	Bindings                     RequestBindings         `json:"bindings"`
	Budget                       kd.Budget               `json:"budget"`
	Canonicalization             string                  `json:"canonicalization"`
	Capability                   op.CapabilityIdentity   `json:"capability"`
	ExpiresAtUnixMS              int64                   `json:"expires_at_unix_ms"`
	GrantAuthenticationState     string                  `json:"grant_authentication_state"`
	IdempotencyKey               string                  `json:"idempotency_key"`
	IssuancePhase                string                  `json:"issuance_phase"`
	Kind                         string                  `json:"kind"`
	ProposalBindingState         string                  `json:"proposal_binding_state"`
	ProposalRef                  ProposalRef             `json:"proposal_ref"`
	RequestID                    string                  `json:"request_id"`
	RequestMode                  string                  `json:"request_mode"`
	RequestSHA256                string                  `json:"request_sha256"`
	RequestedActionSHA256        string                  `json:"requested_action_sha256"`
	RequestedAtUnixMS            int64                   `json:"requested_at_unix_ms"`
	RequestedTTLMS               int64                   `json:"requested_ttl_ms"`
	RequesterAuthenticationState string                  `json:"requester_authentication_state"`
	Scope                        Scope                   `json:"scope"`
	SelectedOptionID             string                  `json:"selected_option_id"`
	SeparationOfDuty             SeparationOfDuty        `json:"separation_of_duty"`
	Subject                      op.Principal            `json:"subject"`
	TaskBinding                  op.TaskBinding          `json:"task_binding"`
	UsagePolicy                  UsagePolicy             `json:"usage_policy"`
}

type RequestMetadata struct {
	RequestedAtUnixMS int64
	ExpiresAtUnixMS   int64
	RequestedTTLMS    int64
	IdempotencyKey    string
}

type Closure struct {
	APIVersion                string                  `json:"api_version"`
	ApprovalEnvelopeSHA256s   []string                `json:"approval_envelope_sha256s"`
	ATSProjectionClosure      ats.ProjectionClosure   `json:"ats_projection_closure"`
	Attestations              kd.DecisionAttestations `json:"attestations"`
	Canonicalization          string                  `json:"canonicalization"`
	ClosureID                 string                  `json:"closure_id"`
	ClosureSHA256             string                  `json:"closure_sha256"`
	GrantEnvelopeSHA256       string                  `json:"grant_envelope_sha256"`
	Kind                      string                  `json:"kind"`
	ProposalBoundGrantRequest Request                 `json:"proposal_bound_grant_request"`
	Result                    string                  `json:"result"`
}
