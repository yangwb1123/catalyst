//go:build unix && !aix && !solaris

package adrdecisionheadauthority

import (
	"bytes"
	"path/filepath"
	"slices"
	"testing"

	"forgeos/forge-core/internal/adrv2"
	lifecycle "forgeos/forge-core/internal/authenticatedadrlifecycleauthority"
)

func TestReadAcceptedDecisionExtractsExactNarrativeAndAlternatives(t *testing.T) {
	fixture := newAuthorityFixture(t)
	selector := DecisionHeadSelector{ADRID: "ADR-9151", ScopeRef: storageHeadScope}
	documentName := storageHeadProposal(t, fixture, selector.ADRID, "PostgreSQL", nil)
	proposal, err := adrv2.ValidateDocument(documentName, fixture.proposal)
	if err != nil {
		t.Fatal(err)
	}
	repositoryFile := filepath.Join(fixture.lifecycleConfig.RepositoryRoot, documentName)
	unrelatedBytes := []byte("this worktree file is not the admitted proposal\n")
	writePrivateTest(t, repositoryFile, unrelatedBytes)
	stored, input := acceptFirstStorageHead(t, fixture)
	stateDir := lifecycleStateDir(fixture)
	before := directorySnapshot(t, stateDir)
	beforeImage := readTestFile(t, filepath.Join(stateDir, stateFile))
	trust := fixture.lifecycleTrust()
	trust.ObservedAtUnixMS++
	got, err := ReadAcceptedDecision(fixture.lifecycleConfig, input, trust, selector)
	if err != nil {
		t.Fatal(err)
	}
	assertStorageHeadSource(t, got, selector, documentName, fixture.proposal, stored.StateJSON(), trust)
	if got.Context != storageHeadContext || got.Decision != "Use PostgreSQL for checkout storage." ||
		got.DecisionNarrative != "Select PostgreSQL." || got.Consequences != storageHeadConsequences ||
		!slices.Equal(got.Alternatives, proposal.Frontmatter.Alternatives) ||
		!slices.Equal(got.ScopeRefs, []string{storageHeadScope, "database-option:postgresql"}) ||
		!slices.Equal(got.DecisionDriverClaimIDs, []string{"driver:relational-integrity-v1"}) {
		t.Fatalf("observed ADR evidence lost exact narrative or ordered alternatives: %+v", got)
	}
	got.Alternatives[0].Rationale, got.DecisionDriverClaimIDs[0], got.ScopeRefs[0], *got.ExpiresAtUnixMS = "drift", "drift", "drift", 0
	again, err := ReadAcceptedDecision(fixture.lifecycleConfig, input, trust, selector)
	if err != nil || !slices.Equal(again.Alternatives, proposal.Frontmatter.Alternatives) ||
		!slices.Equal(again.ScopeRefs, proposal.Frontmatter.ScopeRefs) ||
		!slices.Equal(again.DecisionDriverClaimIDs, proposal.Frontmatter.DecisionDriverClaimIDs) ||
		again.ExpiresAtUnixMS == nil || *again.ExpiresAtUnixMS != *proposal.Frontmatter.ExpiresAtUnixMS {
		t.Fatalf("detached result allowed mutation to affect repeated read: %+v / %v", again, err)
	}
	assertDirectoryUnchanged(t, stateDir, before)
	if !bytes.Equal(beforeImage, readTestFile(t, filepath.Join(stateDir, stateFile))) ||
		!bytes.Equal(unrelatedBytes, readTestFile(t, repositoryFile)) {
		t.Fatal("read selector modified the state image or repository bytes")
	}
}

func assertStorageHeadSource(t *testing.T, observed AcceptedDecision, selector DecisionHeadSelector,
	documentName string, raw, stateRaw []byte, trust ExternalTrust) {
	t.Helper()
	state := loadRawObject(t, stateRaw)
	_, head, rows := statePosition(t, stateRaw)
	var row map[string]any
	for _, decision := range rows {
		if candidate := decision.(map[string]any); candidate["adr_id"] == selector.ADRID {
			row = candidate
		}
	}
	if observed.ADRID != selector.ADRID || observed.ScopeRef != selector.ScopeRef ||
		observed.DocumentName != documentName || observed.SourcePhysicalSHA256 != sha256Bytes(raw) ||
		observed.SourceBodySHA256 != row["source_body_sha256"] || observed.SourceSelfSHA256 != row["source_self_sha256"] ||
		observed.ProposalBindingSHA256 != row["proposal_binding_sha256"] || observed.AcceptanceID != row["acceptance_id"] ||
		observed.AcceptanceSHA256 != row["acceptance_sha256"] || observed.AcceptedAtUnixMS != row["accepted_at_unix_ms"] ||
		observed.HeadSetSHA256 != head || observed.StateSHA256 != state["state_sha256"] ||
		observed.ObservedAtUnixMS != trust.ObservedAtUnixMS {
		t.Fatalf("observed decision does not link to exact accepted head and source: %+v", observed)
	}
	if observed.ExpiresAtUnixMS == nil || *observed.ExpiresAtUnixMS != storageHeadExpires {
		t.Fatalf("proposal expiry was not preserved: %+v", observed)
	}
}

func acceptFirstStorageHead(t *testing.T, fixture *authorityFixture) (*StoredTransition, EncodedTransitionInput) {
	t.Helper()
	approval := fixture.approvalStored(t)
	input := fixture.lifecycleInput(t, approval)
	stored, err := lifecycle.TransitionAndStore(fixture.lifecycleConfig, input, approval, fixture.lifecycleTrust())
	if err != nil {
		t.Fatal(err)
	}
	return stored, input
}

func TestReadAcceptedDecisionRejectsWrongScopeMissingHeadAndExpiration(t *testing.T) {
	fixture := newAuthorityFixture(t)
	const id = "ADR-9152"
	storageHeadProposal(t, fixture, id, "PostgreSQL", nil)
	_, input := acceptFirstStorageHead(t, fixture)
	for _, item := range []struct {
		name     string
		selector DecisionHeadSelector
		observe  int64
		code     Code
	}{
		{"missing", DecisionHeadSelector{"ADR-9159", storageHeadScope}, testObserved, codeInputRejected},
		{"wrong scope", DecisionHeadSelector{id, "database-engine:other"}, testObserved, codeInputRejected},
		{"unbounded scope", DecisionHeadSelector{id, ""}, testObserved, codeInputRejected},
		{"invalid decision ID", DecisionHeadSelector{"ADR-0000", storageHeadScope}, testObserved, codeInputRejected},
		{"head TTL boundary", DecisionHeadSelector{id, storageHeadScope}, storageHeadExpires, codeTimeRejected},
	} {
		t.Run(item.name, func(t *testing.T) {
			trust := fixture.lifecycleTrust()
			trust.ObservedAtUnixMS = item.observe
			got, err := ReadAcceptedDecision(fixture.lifecycleConfig, input, trust, item.selector)
			assertLifecycleCode(t, err, item.code)
			if got.ADRID != "" || got.Context != "" || got.Alternatives != nil {
				t.Fatal("failed selector returned content")
			}
		})
	}
}

func TestReadAcceptedDecisionHistoricalReplayDoesNotReselectSupersededADR(t *testing.T) {
	fixture := newAuthorityFixture(t)
	old := DecisionHeadSelector{"ADR-9153", storageHeadScope}
	storageHeadProposal(t, fixture, old.ADRID, "PostgreSQL", nil)
	initial, historical := acceptFirstStorageHead(t, fixture)
	newHead := DecisionHeadSelector{"ADR-9154", storageHeadScope}
	newName := storageHeadProposal(t, fixture, newHead.ADRID, "MongoDB", []string{old.ADRID})
	approval := fixture.approvalStoredIn(t, "approval-state-supersession")
	ledger, head, rows := statePosition(t, initial.StateJSON())
	update := fixture.lifecycleInputAt(t, approval, 2, ledger, head, targetRefs(rows, old.ADRID))
	superseded, err := lifecycle.TransitionAndStore(fixture.lifecycleConfig, update, approval, fixture.lifecycleTrust())
	if err != nil {
		t.Fatal(err)
	}
	stateDir := lifecycleStateDir(fixture)
	before := directorySnapshot(t, stateDir)
	trust := fixture.lifecycleTrust()
	replayed, err := lifecycle.ReplayStored(fixture.lifecycleConfig, historical, trust)
	if err != nil || replayed.Sequence() != 1 || !bytes.Equal(replayed.StateJSON(), superseded.StateJSON()) {
		t.Fatalf("fixture did not return exact historical transition within a newer view: %v", err)
	}
	got, err := ReadAcceptedDecision(fixture.lifecycleConfig, historical, trust, old)
	assertLifecycleCode(t, err, codeInputRejected)
	if got.ADRID != "" {
		t.Fatal("historical acceptance resurfaced as an Accepted head")
	}
	got, err = ReadAcceptedDecision(fixture.lifecycleConfig, historical, trust, newHead)
	if err != nil || got.Decision != "Use MongoDB for checkout storage." {
		t.Fatalf("new exact Accepted head was not visible through old request's re-open: %+v / %v", got, err)
	}
	assertStorageHeadSource(t, got, newHead, newName, fixture.proposal, superseded.StateJSON(), trust)
	assertDirectoryUnchanged(t, stateDir, before)
	if !bytes.Equal(readTestFile(t, filepath.Join(stateDir, stateFile)), superseded.StateJSON()) {
		t.Fatal("head selection rewrote the immutable lifecycle image")
	}
}
