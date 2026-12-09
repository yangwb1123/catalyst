// Package transactionpreflight compares typed transaction declarations and
// produces no approval, authorization, currentness, execution or verification.
package transactionpreflight

import "encoding/json"

const (
	PlanAPI     = "forgeos.aadm.transaction-consistency-plan/v1"
	WorldAPI    = "forgeos.aadm.declared-transaction-world/v1"
	ProofAPI    = "forgeos.aadm.declared-transaction-proofs/v1"
	ReplaceMode = "repo_replace"
	ReadOnly    = "repo_read_only"
)

// Inputs contain exact canonical documents and a declared comparison time.
// Upstream is the existing ADR-0134 closure, including its unsigned v1 ATS.
type Inputs struct {
	Upstream, Plan, World, Proofs []byte
	EvaluatedAtUnixMS             int64
}

// Plan is separate from the frozen v1 proposal, Grant, and unsigned spec. Its
// digest is not covered by the old issuance protocol.
type Plan struct {
	APIVersion           string        `json:"api_version"`
	ClosureSHA256        string        `json:"closure_sha256"`
	ExpectedWorldVersion int64         `json:"expected_world_version"`
	Mode                 string        `json:"mode"`
	Reads                []ReadVersion `json:"reads"`
	Writes               []CASWrite    `json:"writes"`
}

type ReadVersion struct {
	Resource ResourceVersion `json:"resource"`
	Receipt  json.RawMessage `json:"receipt"`
}

type ResourceVersion struct {
	ContentSHA256 string `json:"content_sha256"`
	Path          string `json:"path"`
	Version       int64  `json:"version"`
}

type CASWrite struct {
	ExpectedSHA256  string `json:"expected_sha256"`
	ExpectedVersion int64  `json:"expected_version"`
	NextSHA256      string `json:"next_sha256"`
	Path            string `json:"path"`
	PreconditionID  string `json:"precondition_id"`
	Slot            string `json:"slot"`
}

// World is one caller-declared snapshot, not an actual state read.
type World struct {
	APIVersion       string            `json:"api_version"`
	ObservedAtUnixMS int64             `json:"observed_at_unix_ms"`
	PlanSHA256       string            `json:"plan_sha256"`
	Resources        []ResourceVersion `json:"resources"`
	Version          int64             `json:"version"`
}

// ProofSet compares declared obligation satisfaction. Nothing in the packet
// authenticates the verifier, the predicate outcome, or the proof's origin.
type ProofSet struct {
	APIVersion  string            `json:"api_version"`
	BasisSHA256 string            `json:"basis_sha256"`
	Proofs      []ProofComparison `json:"proofs"`
}

type ProofComparison struct {
	Evidence        []ProofEvidence `json:"evidence"`
	ObligationID    string          `json:"obligation_id"`
	PredicateSHA256 string          `json:"predicate_sha256"`
	Result          string          `json:"result"`
}

type ProofEvidence struct {
	Kind    string          `json:"kind"`
	Receipt json.RawMessage `json:"receipt"`
}

const (
	maxUpstreamBytes = 2 << 20
	maxInputBytes    = 128 << 10
	maxReceiptBytes  = 16 << 10
	maxReportBytes   = 16 << 10
	maxRows          = 32
	maxAgeMS         = 60_000
)
