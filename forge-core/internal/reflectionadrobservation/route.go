package reflectionadrobservation

import (
	"bytes"
	"encoding/json"
	"fmt"

	"forgeos/forge-core/internal/reflectioncase"
)

const (
	maxReportBytes = 128 << 10
	proposalOnly   = "proposal_only_not_submitted"
	keyPrefix      = "reflection-adr-v1:"
	keyDomain      = "forgeos.governance.reflection-adr-idempotency.v1"
)

type reportExcerpt struct {
	APIVersion      string `json:"api_version"`
	Authorization   string `json:"authorization"`
	LifecycleEffect string `json:"lifecycle_effect"`
	ReportSHA256    string `json:"report_sha256"`
	RouteClosure    string `json:"route_closure"`
	FirstPass       struct {
		FirstPassSHA256 string                   `json:"first_pass_sha256"`
		Findings        []reflectioncase.Finding `json:"findings"`
		Basis           struct {
			CaseSHA256 string `json:"case_sha256"`
		} `json:"basis"`
	} `json:"first_pass"`
	RoutingReceipts []receiptExcerpt `json:"routing_receipts"`
}

type receiptExcerpt struct {
	Applied        bool    `json:"applied"`
	Disposition    string  `json:"disposition"`
	Reason         string  `json:"reason"`
	ReceiptSHA256  string  `json:"receipt_sha256"`
	ProposalSHA256 string  `json:"proposal_sha256"`
	TargetState    *string `json:"target_state"`
	Proposal       struct {
		CaseSHA256      string `json:"case_sha256"`
		Destination     string `json:"destination"`
		FindingID       string `json:"finding_id"`
		FirstPassSHA256 string `json:"first_pass_sha256"`
	} `json:"proposal"`
}

type routeSelection struct{ report, receipt, key string }

// DeriveAcceptanceKey returns the receipt-only correlation key for the exact
// replayed ADR route. It does not author, sign, or submit an acceptance.
func DeriveAcceptanceKey(input Reflection) (string, error) {
	selected, err := selectRoute(input)
	return selected.key, err
}

func selectRoute(input Reflection) (routeSelection, error) {
	selectedSHA := decodeSHA(input.ReceiptSHA256)
	if selectedSHA == nil || len(input.ReportJSON) == 0 || len(input.ReportJSON) > maxReportBytes {
		return routeSelection{}, fmt.Errorf("reflection report or receipt selector violates bounds")
	}
	raw := bytes.Clone(input.ReportJSON)
	if err := reflectioncase.Replay(raw, input.FirstPass, input.LockedJSON, input.RoutingJSON, input.Rationale); err != nil {
		return routeSelection{}, fmt.Errorf("replay R0 report: %w", err)
	}
	var report reportExcerpt
	if err := json.Unmarshal(raw, &report); err != nil || report.APIVersion != reflectioncase.ReportAPI ||
		report.Authorization != "none" || report.LifecycleEffect != "none" ||
		report.RouteClosure != "declared_proposal_descriptors_only" || decodeSHA(report.ReportSHA256) == nil {
		return routeSelection{}, fmt.Errorf("unexpected reflection report profile")
	}
	count := 0
	for _, receipt := range report.RoutingReceipts {
		if receipt.ReceiptSHA256 == input.ReceiptSHA256 {
			if !report.requiredADR(receipt) {
				return routeSelection{}, fmt.Errorf("selected receipt is not an unapplied required ADR proposal")
			}
			count++
		}
	}
	if count != 1 {
		return routeSelection{}, fmt.Errorf("exact selected ADR receipt is missing or ambiguous")
	}
	return routeSelection{report.ReportSHA256, input.ReceiptSHA256, keyPrefix + sealedSHA(keyDomain, selectedSHA)}, nil
}

func (report reportExcerpt) requiredADR(receipt receiptExcerpt) bool {
	if receipt.Applied || receipt.Disposition != proposalOnly || receipt.TargetState != nil ||
		receipt.Reason != "selected_required_follow_up" || receipt.Proposal.Destination != "adr" ||
		decodeSHA(receipt.ProposalSHA256) == nil || receipt.Proposal.CaseSHA256 != report.FirstPass.Basis.CaseSHA256 ||
		receipt.Proposal.FirstPassSHA256 != report.FirstPass.FirstPassSHA256 {
		return false
	}
	for _, finding := range report.FirstPass.Findings {
		if finding.FindingID == receipt.Proposal.FindingID {
			return finding.Required
		}
	}
	return false
}
