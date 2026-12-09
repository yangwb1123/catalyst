package adrdecisioncontext

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"forgeos/forge-core/internal/adrv2"
	"forgeos/forge-core/internal/contextpackagecontract"
)

const acceptedSourceID = "database-accepted-adr"
const acceptedRefPrefix = "selected-database-adr:"
const maxDecisionContent = 128 << 10

// HeadObservation is detached, supplied data, never a lifecycle authority.
// Only a caller performing a strict independent read can authenticate its source.
type HeadObservation struct {
	ADRID                  string
	ScopeRef               string
	ScopeRefs              []string
	DocumentName           string
	StateSHA256            string
	HeadSetSHA256          string
	SourcePhysicalSHA256   string
	SourceBodySHA256       string
	SourceSelfSHA256       string
	ProposalBindingSHA256  string
	AcceptanceID           string
	AcceptanceSHA256       string
	AcceptedAtUnixMS       int64
	ObservedAtUnixMS       int64
	ExpiresAtUnixMS        *int64
	Context                string
	Decision               string
	DecisionNarrative      string
	Consequences           string
	Alternatives           []adrv2.Alternative
	DecisionDriverClaimIDs []string
}

type decisionData struct {
	AcceptanceID            string               `json:"acceptance_id"`
	AcceptanceSHA256        string               `json:"acceptance_sha256"`
	AcceptedAtUnixMS        int64                `json:"accepted_at_unix_ms"`
	AcceptedDriverClaimIDs  []string             `json:"accepted_driver_claim_ids"`
	AcceptedOption          string               `json:"accepted_option"`
	ADRID                   string               `json:"adr_id"`
	Alternatives            []adrv2.Alternative  `json:"alternatives"`
	Authorization           string               `json:"authorization"`
	Conflict                driverResolution     `json:"conflict"`
	Consequences            string               `json:"consequences"`
	Context                 string               `json:"context"`
	Decision                string               `json:"decision"`
	DecisionNarrative       string               `json:"decision_narrative"`
	DriverAssessmentTrust   string               `json:"driver_assessment_trust"`
	HeadSetSHA256           string               `json:"head_set_sha256"`
	ObservationVerification string               `json:"observation_verification"`
	ObservedAtUnixMS        int64                `json:"observed_at_unix_ms"`
	Profile                 string               `json:"profile"`
	ProposalBindingSHA256   string               `json:"proposal_binding_sha256"`
	ProposedOption          string               `json:"proposed_option"`
	Replacement             *replacementEvidence `json:"replacement"`
	Scope                   string               `json:"scope"`
	SourceBodySHA256        string               `json:"source_body_sha256"`
	SourcePhysicalSHA256    string               `json:"source_physical_sha256"`
	SourceSelfSHA256        string               `json:"source_self_sha256"`
	StateSHA256             string               `json:"state_sha256"`
}

func buildDecisionSource(input Request, head HeadObservation) (contextpackagecontract.Source, error) {
	if !exclusiveDatabaseScope(head.ScopeRefs, head.ScopeRef) {
		return contextpackagecontract.Source{}, fmt.Errorf("accepted database decision scope is ambiguous")
	}
	option, err := selectedDatabaseOption(head.ScopeRefs, head.Alternatives)
	if err != nil {
		return contextpackagecontract.Source{}, err
	}
	outcome := resolveDrivers(option, input.ProposedOption, head.DecisionDriverClaimIDs, input.CurrentDrivers)
	candidate, err := checkReplacement(input.ProposedADR, head.ADRID, head.ScopeRef, input.ProposedOption, outcome)
	if err != nil {
		return contextpackagecontract.Source{}, err
	}
	value := decisionData{
		AcceptanceID: head.AcceptanceID, AcceptanceSHA256: head.AcceptanceSHA256, AcceptedAtUnixMS: head.AcceptedAtUnixMS,
		AcceptedOption:         option,
		AcceptedDriverClaimIDs: append([]string{}, head.DecisionDriverClaimIDs...), ADRID: head.ADRID,
		Alternatives: head.Alternatives, Authorization: "none", Conflict: outcome, Consequences: head.Consequences,
		Context: head.Context, Decision: head.Decision, DecisionNarrative: head.DecisionNarrative,
		DriverAssessmentTrust: "caller_declared_current_refs_not_authenticated", HeadSetSHA256: head.HeadSetSHA256,
		ObservationVerification: "not_evaluated_by_context_projection",
		ObservedAtUnixMS:        head.ObservedAtUnixMS, Profile: "accepted_database_decision_conflict_data_v1",
		ProposalBindingSHA256: head.ProposalBindingSHA256,
		ProposedOption:        input.ProposedOption, Replacement: candidate, Scope: head.ScopeRef, SourceBodySHA256: head.SourceBodySHA256,
		SourcePhysicalSHA256: head.SourcePhysicalSHA256, SourceSelfSHA256: head.SourceSelfSHA256, StateSHA256: head.StateSHA256,
	}
	return toDecisionContextSource(value, head.DocumentName, head.ExpiresAtUnixMS)
}

func exclusiveDatabaseScope(refs []string, expected string) bool {
	matches := 0
	for _, ref := range refs {
		if strings.HasPrefix(ref, databaseScopePrefix) {
			if ref != expected {
				return false
			}
			matches++
		}
	}
	return matches == 1
}

func toDecisionContextSource(value decisionData, name string, expiry *int64) (contextpackagecontract.Source, error) {
	wire, err := json.Marshal(value)
	if err != nil || len(wire) > maxDecisionContent {
		return contextpackagecontract.Source{}, fmt.Errorf("accepted database decision content exceeds its context wire bounds")
	}
	content := string(wire)
	digest := sha256.Sum256(wire)
	digestHex := hex.EncodeToString(digest[:])
	return contextpackagecontract.Source{
		Availability: "available", Category: "adr", Content: &content, ContentSHA256: &digestHex,
		DeclaredLane: "untrusted_data", DeclaredTrust: "untrusted", Disposition: "allow", ExpiresAtUnixMS: expiry,
		Freshness: "fresh", InjectionRisk: "none", MaxBytes: maxDecisionContent, Priority: 1000, Required: true,
		SourceClass: "governance_record", SourceID: acceptedSourceID, SourceRef: acceptedRefPrefix + name,
		SourceRevision: "sha256:" + value.SourceSelfSHA256, Truncation: "forbidden",
	}, nil
}
