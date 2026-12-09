package adrdecisionheadauthority

import (
	"errors"
	"fmt"
	"slices"

	"forgeos/forge-core/internal/adrdecisioncontext"
	lifecycle "forgeos/forge-core/internal/authenticatedadrlifecycleauthority"
	"forgeos/forge-core/internal/contextpackagecontract"
)

// DatabaseDecisionContextRequest binds a scoped Context task to one explicitly
// replayed lifecycle observation. Inputs must remain stable for the call.
type DatabaseDecisionContextRequest struct {
	ADRID   string
	Config  lifecycle.Config
	Context adrdecisioncontext.Request
	Replay  lifecycle.EncodedTransitionInput
	Trust   lifecycle.ExternalTrust
}

// BuildDatabaseDecisionContext reads a signed Accepted head and derives one
// required data-only ADR source for a v1 ContextPackage. It performs no
// lifecycle transition and conveys no approval, instructions or future state.
func BuildDatabaseDecisionContext(input DatabaseDecisionContextRequest, tokens contextpackagecontract.TokenCounter) ([]byte, error) {
	prepared, err := adrdecisioncontext.Prepare(input.Context)
	if err != nil {
		return nil, err
	}
	selector := DecisionHeadSelector{ADRID: input.ADRID, ScopeRef: prepared.ScopeRef()}
	head, err := readUniqueAcceptedDatabaseDecision(input, selector)
	if err != nil {
		return nil, fmt.Errorf("database decision accepted head: %w", err)
	}
	return prepared.Assemble(head, tokens)
}

func readUniqueAcceptedDatabaseDecision(input DatabaseDecisionContextRequest, selector DecisionHeadSelector) (AcceptedDecision, error) {
	state, err := readDecisionState(input.Config, input.Replay, input.Trust, selector)
	if err != nil {
		return AcceptedDecision{}, err
	}
	now := input.Trust.ObservedAtUnixMS
	head, err := projectAcceptedDecision(state, selector, now)
	if err != nil {
		return AcceptedDecision{}, err
	}
	if err := requireUniqueDatabaseScope(state, head, now); err != nil {
		return AcceptedDecision{}, err
	}
	return head, nil
}

func requireUniqueDatabaseScope(state *decisionSnapshot, head AcceptedDecision, observed int64) error {
	ids, err := arrayField(state.view, "head_adr_ids")
	if err != nil {
		return coded(codeStateRejected, err)
	}
	for _, raw := range ids {
		id, ok := raw.(string)
		if !ok {
			return coded(codeStateRejected, fmt.Errorf("authenticated head identifier is not a string"))
		}
		if id == head.ADRID {
			continue
		}
		other, err := selectHeadAdmission(state, id, observed)
		if errors.Is(err, codeTimeRejected) {
			continue
		}
		if err != nil {
			return err
		}
		document, err := acceptedHeadDocument(state.ledger, other)
		if err != nil {
			return coded(codeStateRejected, err)
		}
		if slices.Contains(document.Frontmatter.ScopeRefs, head.ScopeRef) {
			return coded(codeInputRejected, fmt.Errorf("multiple open Accepted decisions declare the same database scope"))
		}
	}
	return nil
}
