//go:build unix && !aix && !solaris

package adrdecisionheadauthority

import (
	"testing"

	lifecycle "forgeos/forge-core/internal/authenticatedadrlifecycleauthority"
)

// AcceptedDecisionContextFixture establishes an actual signed, isolated
// Accepted PostgreSQL head for the external Go test package only.
func AcceptedDecisionContextFixture(t *testing.T) (Config, EncodedTransitionInput, ExternalTrust) {
	t.Helper()
	fixture := newAuthorityFixture(t)
	storageHeadProposal(t, fixture, "ADR-9157", "PostgreSQL", nil)
	_, request := acceptFirstStorageHead(t, fixture)
	return fixture.lifecycleConfig, request, fixture.lifecycleTrust()
}

// AmbiguousDecisionContextFixture creates two independently Accepted, still
// active heads declaring the same synthetic database scope.
func AmbiguousDecisionContextFixture(t *testing.T) (Config, EncodedTransitionInput, ExternalTrust) {
	t.Helper()
	fixture := newAuthorityFixture(t)
	storageHeadProposal(t, fixture, "ADR-9157", "PostgreSQL", nil)
	initial, historical := acceptFirstStorageHead(t, fixture)
	storageHeadProposal(t, fixture, "ADR-9158", "MongoDB", nil)
	approval := fixture.approvalStoredIn(t, "approval-state-other-head")
	ledger, heads, _ := statePosition(t, initial.StateJSON())
	second := fixture.lifecycleInputAt(t, approval, 2, ledger, heads, nil)
	if _, err := lifecycle.TransitionAndStore(fixture.lifecycleConfig, second, approval, fixture.lifecycleTrust()); err != nil {
		t.Fatal(err)
	}
	return fixture.lifecycleConfig, historical, fixture.lifecycleTrust()
}

// ProposedDecisionContextFixture supplies a strict immutable candidate
// without authorizing or accepting it.
func ProposedDecisionContextFixture(t *testing.T) (string, []byte) {
	t.Helper()
	fixture := newAuthorityFixture(t)
	name := storageHeadProposalWithDrivers(t, fixture, "ADR-9158", "MongoDB",
		[]string{"ADR-9157"}, []string{"driver:document-locality-v2"})
	return name, cloneBytes(fixture.proposal)
}
