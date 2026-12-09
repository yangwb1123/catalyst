package grantrequestsetcontract

import (
	"encoding/json"

	kd "forgeos/forge-core/internal/kerneldecisioncontract"
	pb "forgeos/forge-core/internal/proposalboundgrantrequestcontract"
)

type Entry struct {
	ProposalBoundGrantRequest pb.Request             `json:"proposal_bound_grant_request"`
	RequestedAction           json.RawMessage        `json:"requested_action"`
	Transaction               kd.DecisionTransaction `json:"transaction"`
}

type GrantRelation struct {
	PrimaryRequestSHA256 string `json:"primary_request_sha256"`
	RequestRole          string `json:"request_role"`
	RequestSHA256        string `json:"request_sha256"`
}

type GrantRequestSet struct {
	AggregateBudget                 kd.Budget               `json:"aggregate_budget"`
	APIVersion                      string                  `json:"api_version"`
	ApprovalAuthenticationState     string                  `json:"approval_authentication_state"`
	Attestations                    kd.DecisionAttestations `json:"attestations"`
	AuthorizationDecision           string                  `json:"authorization_decision"`
	Bindings                        pb.RequestBindings      `json:"bindings"`
	BudgetEvaluationState           string                  `json:"budget_evaluation_state"`
	Canonicalization                string                  `json:"canonicalization"`
	Entries                         []Entry                 `json:"entries"`
	ExpiresAtUnixMS                 int64                   `json:"expires_at_unix_ms"`
	FinalRiskEvaluationState        string                  `json:"final_risk_evaluation_state"`
	GrantAuthenticationState        string                  `json:"grant_authentication_state"`
	GrantIssuanceState              string                  `json:"grant_issuance_state"`
	GrantRelationMatrix             []GrantRelation         `json:"grant_relation_matrix"`
	IdempotencyKey                  string                  `json:"idempotency_key"`
	IssuancePhase                   string                  `json:"issuance_phase"`
	Kind                            string                  `json:"kind"`
	Persistence                     string                  `json:"persistence"`
	PolicyEvaluationState           string                  `json:"policy_evaluation_state"`
	ProposalBindingState            string                  `json:"proposal_binding_state"`
	RequestSetID                    string                  `json:"request_set_id"`
	RequestSetMode                  string                  `json:"request_set_mode"`
	RequestSetSHA256                string                  `json:"request_set_sha256"`
	RequestedAtUnixMS               int64                   `json:"requested_at_unix_ms"`
	RequesterAuthenticationState    string                  `json:"requester_authentication_state"`
	ScopeEvaluationState            string                  `json:"scope_evaluation_state"`
	SeparationOfDutyEvaluationState string                  `json:"separation_of_duty_evaluation_state"`
}
