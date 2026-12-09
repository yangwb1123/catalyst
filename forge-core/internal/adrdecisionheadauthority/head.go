// Package adrdecisionheadauthority projects Accepted decision context from one
// exact authenticated lifecycle replay; it has no transition or signing API.
package adrdecisionheadauthority

import (
	"fmt"
	"regexp"
	"slices"

	"forgeos/forge-core/internal/adrdecisioncontext"
	lifecycle "forgeos/forge-core/internal/authenticatedadrlifecycleauthority"
)

var decisionHeadID = regexp.MustCompile(`^ADR-[0-9]{4}$`)
var decisionScopeRef = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]{0,159}$`)

// DecisionHeadSelector names one ADR and requires exact membership in its
// signed proposal's declared scope refs; scope membership is not project identity.
type DecisionHeadSelector struct {
	ADRID    string
	ScopeRef string
}

// AcceptedDecision contains detached evidence from one bounded lifecycle read.
// It carries narrative as untrusted data and is not an authorization capability.
type AcceptedDecision = adrdecisioncontext.HeadObservation

// ReadAcceptedDecision runs the exact read-only historical replay to re-open
// and authenticate a lifecycle state under explicit external trust. It selects
// only a nonexpired Accepted head from that same state, not the replayed
// transition's historical status. It takes no new locks or filesystem actions
// beyond exact replay and says nothing about changes after that observation.
func ReadAcceptedDecision(config lifecycle.Config, replay lifecycle.EncodedTransitionInput, trust lifecycle.ExternalTrust,
	selector DecisionHeadSelector) (AcceptedDecision, error) {
	state, err := readDecisionState(config, replay, trust, selector)
	if err != nil {
		return AcceptedDecision{}, err
	}
	return projectAcceptedDecision(state, selector, trust.ObservedAtUnixMS)
}

func readDecisionState(config lifecycle.Config, replay lifecycle.EncodedTransitionInput, trust lifecycle.ExternalTrust,
	selector DecisionHeadSelector) (*decisionSnapshot, error) {
	if len(selector.ADRID) != 8 || selector.ADRID == "ADR-0000" || !decisionHeadID.MatchString(selector.ADRID) ||
		len(selector.ScopeRef) > 160 || !decisionScopeRef.MatchString(selector.ScopeRef) {
		return nil, coded(codeInputRejected, fmt.Errorf("decision selector requires an exact ADR ID and scope ref"))
	}
	stored, err := lifecycle.ReplayStored(config, replay, trust)
	if err != nil {
		return nil, err
	}
	return observedDecisionSnapshot(stored)
}

func projectAcceptedDecision(state *decisionSnapshot, selector DecisionHeadSelector, observed int64) (AcceptedDecision, error) {
	admission, err := selectHeadAdmission(state, selector.ADRID, observed)
	if err != nil {
		return AcceptedDecision{}, err
	}
	document, err := acceptedHeadDocument(state.ledger, admission)
	if err != nil {
		return AcceptedDecision{}, coded(codeStateRejected, err)
	}
	if !slices.Contains(document.Frontmatter.ScopeRefs, selector.ScopeRef) {
		return AcceptedDecision{}, coded(codeInputRejected, fmt.Errorf("selected decision does not declare the required scope"))
	}
	narrative, err := decodeDecisionNarrative(document.Body)
	if err != nil {
		return AcceptedDecision{}, coded(codeStateRejected, err)
	}
	admission.ScopeRef, admission.ObservedAtUnixMS = selector.ScopeRef, observed
	admission.Context, admission.DecisionNarrative, admission.Consequences = narrative.context, narrative.decision, narrative.consequences
	admission.Decision = document.Frontmatter.Decision
	admission.Alternatives = slices.Clone(document.Frontmatter.Alternatives)
	admission.DecisionDriverClaimIDs = slices.Clone(document.Frontmatter.DecisionDriverClaimIDs)
	admission.ScopeRefs = slices.Clone(document.Frontmatter.ScopeRefs)
	return admission, nil
}

func selectHeadAdmission(state *decisionSnapshot, identifier string, observed int64) (AcceptedDecision, error) {
	if state == nil {
		return AcceptedDecision{}, coded(codeStateRejected, fmt.Errorf("authenticated lifecycle observation is absent"))
	}
	if err := requireListedHead(state.view, identifier); err != nil {
		return AcceptedDecision{}, err
	}
	decision, err := findHeadDecision(state.view, identifier)
	if err != nil {
		return AcceptedDecision{}, coded(codeStateRejected, err)
	}
	admission, err := decodeHeadAdmission(state, decision)
	if err != nil {
		return AcceptedDecision{}, coded(codeStateRejected, err)
	}
	if admission.AcceptedAtUnixMS > observed || (admission.ExpiresAtUnixMS != nil && observed >= *admission.ExpiresAtUnixMS) {
		return AcceptedDecision{}, coded(codeTimeRejected, fmt.Errorf("selected Accepted head is outside its observation interval"))
	}
	return admission, nil
}

func requireListedHead(view map[string]any, identifier string) error {
	identifiers, err := arrayField(view, "head_adr_ids")
	if err != nil {
		return coded(codeStateRejected, err)
	}
	for _, id := range identifiers {
		if id == identifier {
			return nil
		}
	}
	return coded(codeInputRejected, fmt.Errorf("selected ADR is not an Accepted head in this observation"))
}

func findHeadDecision(view map[string]any, identifier string) (map[string]any, error) {
	decisions, err := arrayField(view, "decisions")
	if err != nil {
		return nil, err
	}
	for _, value := range decisions {
		decision, nodeErr := objectValue(value, "authenticated lifecycle decision row")
		if nodeErr != nil {
			return nil, nodeErr
		}
		if decision["adr_id"] == identifier && decision["status"] == "accepted" {
			return decision, nil
		}
	}
	return nil, fmt.Errorf("authenticated Accepted head row is absent")
}

func decodeHeadAdmission(state *decisionSnapshot, decision map[string]any) (AcceptedDecision, error) {
	var admission AcceptedDecision
	for _, field := range []struct {
		node        map[string]any
		key         string
		destination *string
	}{
		{decision, "adr_id", &admission.ADRID},
		{decision, "document_name", &admission.DocumentName},
		{decision, "source_physical_sha256", &admission.SourcePhysicalSHA256},
		{decision, "source_body_sha256", &admission.SourceBodySHA256},
		{decision, "source_self_sha256", &admission.SourceSelfSHA256},
		{decision, "proposal_binding_sha256", &admission.ProposalBindingSHA256},
		{decision, "acceptance_id", &admission.AcceptanceID},
		{decision, "acceptance_sha256", &admission.AcceptanceSHA256},
		{state.state, "state_sha256", &admission.StateSHA256},
		{state.ledger, "current_head_set_sha256", &admission.HeadSetSHA256},
	} {
		value, err := stringField(field.node, field.key)
		if err != nil {
			return AcceptedDecision{}, err
		}
		*field.destination = value
	}
	accepted, err := intField(decision, "accepted_at_unix_ms")
	if err != nil {
		return AcceptedDecision{}, err
	}
	admission.AcceptedAtUnixMS = accepted
	if decision["expires_at_unix_ms"] != nil {
		expires, err := intField(decision, "expires_at_unix_ms")
		if err != nil {
			return AcceptedDecision{}, err
		}
		admission.ExpiresAtUnixMS = &expires
	}
	return admission, nil
}
