package reflectionadrobservation

import (
	"bytes"
	"encoding/json"
	"fmt"
	"unicode/utf8"

	lifecycle "forgeos/forge-core/internal/authenticatedadrlifecycleauthority"
)

const (
	maxRequestBytes = 1 << 20
	maxStateBytes   = 80 << 20
	maxEntries      = 256
)

type requestExcerpt struct {
	APIVersion          string            `json:"api_version"`
	Kind                string            `json:"kind"`
	Key                 string            `json:"idempotency_key"`
	ExpectedSequence    int64             `json:"expected_next_sequence"`
	RequestID           string            `json:"request_id"`
	RequestSHA256       string            `json:"request_sha256"`
	SupersessionTargets []json.RawMessage `json:"supersession_targets"`
	Prerequisite        struct {
		ProposalBinding struct {
			ADRID  string `json:"adr_id"`
			SHA256 string `json:"proposal_binding_sha256"`
		} `json:"proposal_binding"`
	} `json:"acceptance_prerequisite"`
}

type stateExcerpt struct {
	APIVersion  string `json:"api_version"`
	StateSHA256 string `json:"state_sha256"`
	Ledger      struct {
		LedgerSHA256 string         `json:"ledger_sha256"`
		Entries      []entryExcerpt `json:"entries"`
	} `json:"ledger"`
}

type entryExcerpt struct {
	Sequence             int64             `json:"sequence"`
	EntrySHA256          string            `json:"entry_sha256"`
	Request              json.RawMessage   `json:"request"`
	SupersessionReceipts []json.RawMessage `json:"supersession_receipts"`
	Acceptance           receiptIdentity   `json:"acceptance_receipt"`
}

type receiptIdentity struct {
	APIVersion            string   `json:"api_version"`
	Kind                  string   `json:"kind"`
	ID                    string   `json:"acceptance_id"`
	SHA256                string   `json:"acceptance_sha256"`
	ADRID                 string   `json:"adr_id"`
	ProposalBindingSHA256 string   `json:"proposal_binding_sha256"`
	RequestSHA256         string   `json:"request_sha256"`
	Sequence              int64    `json:"ledger_sequence"`
	Supersedes            []string `json:"supersedes"`
}

// This prefilter does not attest canonicalization or a signature: only the
// frozen replay verifies both and proves the exact same request is stored.
func parseRequest(raw []byte, key string) (requestExcerpt, error) {
	var req requestExcerpt
	if !utf8.Valid(raw) || json.Unmarshal(raw, &req) != nil ||
		req.APIVersion != "forgeos.architecture-decision-lifecycle-transition-request/v1" ||
		req.Kind != "ArchitectureDecisionLifecycleTransitionRequest" || req.Key != key ||
		req.ExpectedSequence < 1 || req.ExpectedSequence > maxEntries ||
		req.SupersessionTargets == nil || len(req.SupersessionTargets) != 0 ||
		decodeSHA(req.RequestSHA256) == nil || req.RequestID != "architecture-decision-lifecycle-request-"+req.RequestSHA256 ||
		req.Prerequisite.ProposalBinding.ADRID == "" || decodeSHA(req.Prerequisite.ProposalBinding.SHA256) == nil {
		return requestExcerpt{}, fmt.Errorf("request is not the selected receipt-bound native accept profile")
	}
	return req, nil
}

func citeAcceptance(stored *lifecycle.StoredTransition, requestBytes []byte, request requestExcerpt) (observation, error) {
	if stored == nil || stored.Disposition() != "exact_replay" || stored.Sequence() != request.ExpectedSequence {
		return observation{}, fmt.Errorf("exact persisted native replay result is absent")
	}
	// StateJSON is a detached copy of the signed canonical image this same
	// replay authenticated. Historical ResultJSON is not evidence here.
	raw := stored.StateJSON()
	var state stateExcerpt
	if len(raw) == 0 || len(raw) > maxStateBytes || !utf8.Valid(raw) ||
		json.Unmarshal(raw, &state) != nil || state.APIVersion != "forgeos.architecture-decision-lifecycle-state/v1" ||
		decodeSHA(state.StateSHA256) == nil || decodeSHA(state.Ledger.LedgerSHA256) == nil ||
		len(state.Ledger.Entries) > maxEntries || int64(len(state.Ledger.Entries)) < request.ExpectedSequence {
		return observation{}, fmt.Errorf("authenticated replay did not carry bounded signed state")
	}
	entry := state.Ledger.Entries[request.ExpectedSequence-1]
	if !entry.matches(requestBytes, request) {
		return observation{}, fmt.Errorf("authenticated state lacks the exact native acceptance entry")
	}
	return observation{
		AcceptanceID: entry.Acceptance.ID, AcceptanceSHA256: entry.Acceptance.SHA256, ADRID: entry.Acceptance.ADRID,
		LifecycleEntrySHA256: entry.EntrySHA256, LifecycleLedgerSHA256: state.Ledger.LedgerSHA256,
		LifecycleStateSHA256: state.StateSHA256, LifecycleSequence: entry.Sequence,
		ProposalBindingSHA256: entry.Acceptance.ProposalBindingSHA256, SignedRequestSHA256: request.RequestSHA256,
	}, nil
}

func (entry entryExcerpt) matches(raw []byte, request requestExcerpt) bool {
	receipt := entry.Acceptance
	return entry.Sequence == request.ExpectedSequence && decodeSHA(entry.EntrySHA256) != nil &&
		bytes.Equal(entry.Request, raw) && entry.SupersessionReceipts != nil && len(entry.SupersessionReceipts) == 0 &&
		receipt.APIVersion == "forgeos.architecture-decision-lifecycle-acceptance-receipt/v1" &&
		receipt.Kind == "ArchitectureDecisionLifecycleAcceptanceReceipt" &&
		receipt.Sequence == entry.Sequence && receipt.RequestSHA256 == request.RequestSHA256 &&
		receipt.ADRID == request.Prerequisite.ProposalBinding.ADRID &&
		receipt.ProposalBindingSHA256 == request.Prerequisite.ProposalBinding.SHA256 &&
		decodeSHA(receipt.SHA256) != nil && receipt.ID == "architecture-decision-acceptance-"+receipt.SHA256 &&
		receipt.Supersedes != nil && len(receipt.Supersedes) == 0
}
