//go:build unix && !aix && !solaris

package adrdecisionheadauthority_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"forgeos/forge-core/internal/adrdecisioncontext"
	"forgeos/forge-core/internal/adrdecisionheadauthority"
	lifecycle "forgeos/forge-core/internal/authenticatedadrlifecycleauthority"
	"forgeos/forge-core/internal/contextpackagecontract"
)

type decisionTokenCounter struct{}

func (decisionTokenCounter) Identity() contextpackagecontract.TokenizerIdentity {
	return contextpackagecontract.TokenizerIdentity{TokenizerID: "synthetic-byte-counter-v1", TokenizerSHA256: strings.Repeat("1", 64)}
}

func (decisionTokenCounter) Count(value []byte) (uint64, error) { return uint64(len(value)), nil }

type expectedConflictData struct {
	AcceptedOption string `json:"accepted_option"`
	Alternatives   []struct {
		ID          string `json:"alternative_id"`
		Rationale   string `json:"rationale"`
		Disposition string `json:"disposition"`
	} `json:"alternatives"`
	Authorization string `json:"authorization"`
	Context       string `json:"context"`
	Conflict      struct {
		Basis          string `json:"basis"`
		Recommendation string `json:"recommendation"`
	} `json:"conflict"`
	Consequences      string `json:"consequences"`
	Decision          string `json:"decision"`
	DecisionNarrative string `json:"decision_narrative"`
	DriverTrust       string `json:"driver_assessment_trust"`
	ProposedOption    string `json:"proposed_option"`
	Replacement       *struct {
		Status     string `json:"status"`
		Supersedes string `json:"supersedes"`
	} `json:"replacement"`
}

func TestAcceptedPostgreSQLContextAndMongoDBConflict(t *testing.T) {
	input := databaseContextFixture(t)
	base := readDecisionState(t, input)
	same := expectConflict(t, input, "complete_declared_driver_refs_match", "follow_accepted_decision")
	if same.Replacement != nil {
		t.Fatal("matching drivers should not introduce a replacement")
	}
	assertAcceptedADRContent(t, same)
	input.Context.CurrentDrivers = &adrdecisioncontext.DriverInventory{Complete: true, ClaimIDs: []string{"driver:document-locality-v2"}}
	changed := expectConflict(t, input, "complete_declared_driver_refs_differ", "separate_superseding_proposal_required")
	if changed.Replacement != nil {
		t.Fatal("assessment auto-authored a proposal")
	}
	name, proposal := adrdecisionheadauthority.ProposedDecisionContextFixture(t)
	input.Context.ProposedADR = &adrdecisioncontext.ProposedReplacement{DocumentName: name, Document: proposal}
	linked := expectConflict(t, input, "complete_declared_driver_refs_differ", "separate_superseding_proposal_required")
	if linked.Replacement == nil || linked.Replacement.Status != "linked_proposed_only" || linked.Replacement.Supersedes != input.ADRID {
		t.Fatalf("strict separate proposal not linked as Proposed only: %+v", linked.Replacement)
	}
	if after := readDecisionState(t, input); !bytes.Equal(after, base) {
		t.Fatal("context, conflict selection or separate proposal validation changed durable lifecycle state")
	}
}

func TestDecisionContextRejectsScopeSpoofsAndSilentTruncation(t *testing.T) {
	input := databaseContextFixture(t)
	input.Context.CurrentDrivers = nil
	expectConflict(t, input, "declared_driver_comparison_unknown", "investigate_driver_change_before_changing_decision")
	input.Context.CurrentDrivers = &adrdecisioncontext.DriverInventory{Complete: false, ClaimIDs: []string{"driver:document-locality-v2"}}
	expectConflict(t, input, "declared_driver_comparison_unknown", "investigate_driver_change_before_changing_decision")
	for _, scenario := range []struct {
		name, want string
		mutate     func(*contextpackagecontract.BuildRequest)
	}{
		{"other project", "INPUT_REJECTED", func(base *contextpackagecontract.BuildRequest) { base.TaskBinding.ProjectID = "inventory" }},
		{"wrong observation time", "time must match", func(base *contextpackagecontract.BuildRequest) { base.SourceBinding.AsOfUnixMS++ }},
		{"budget drops ADR", "required sources exceed max_snippets", func(base *contextpackagecontract.BuildRequest) { base.Budget.MaxSnippets = 1 }},
		{"substitute caller ADR", "unverified or overlapping ADR", func(base *contextpackagecontract.BuildRequest) { base.Sources[0].Category = "adr" }},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			base, err := contextpackagecontract.DecodeCanonicalRequest(input.Context.ContextRequest)
			if err != nil {
				t.Fatal(err)
			}
			scenario.mutate(base)
			candidate := input
			candidate.Context.ContextRequest = encodeDecisionContext(t, base)
			expectContextError(t, candidate, scenario.want)
		})
	}
	name, proposal := adrdecisionheadauthority.ProposedDecisionContextFixture(t)
	input.Context.ProposedADR = &adrdecisioncontext.ProposedReplacement{DocumentName: name, Document: proposal}
	expectContextError(t, input, "requires complete declared driver reference changes")
	input.Context.CurrentDrivers = &adrdecisioncontext.DriverInventory{Complete: true, ClaimIDs: []string{"driver:different-current-refs"}}
	expectContextError(t, input, "does not exactly name the accepted target, scope, proposed option and declared drivers")
}

func TestDatabaseDecisionContextRefusesTwoActiveAcceptedHeadsForScope(t *testing.T) {
	input := databaseContextFixture(t)
	input.Config, input.Replay, input.Trust = adrdecisionheadauthority.AmbiguousDecisionContextFixture(t)
	before := readDecisionState(t, input)
	// The generic selector proves the explicitly selected document is still
	// Accepted. The database context must not silently choose it over a peer.
	head, err := adrdecisionheadauthority.ReadAcceptedDecision(input.Config, input.Replay, input.Trust,
		adrdecisionheadauthority.DecisionHeadSelector{ADRID: input.ADRID, ScopeRef: "database-engine:checkout"})
	if err != nil || head.ADRID != input.ADRID {
		t.Fatalf("expected the selected head to be real: %v", err)
	}
	expectContextError(t, input, "INPUT_REJECTED")
	if !bytes.Equal(before, readDecisionState(t, input)) {
		t.Fatal("ambiguous scope check mutated lifecycle state")
	}
}

func databaseContextFixture(t *testing.T) adrdecisionheadauthority.DatabaseDecisionContextRequest {
	t.Helper()
	config, replay, trust := adrdecisionheadauthority.AcceptedDecisionContextFixture(t)
	identity := (decisionTokenCounter{}).Identity()
	content := "Review checkout database selection."
	digest := sha256.Sum256([]byte(content))
	digestText := hex.EncodeToString(digest[:])
	base := &contextpackagecontract.BuildRequest{
		APIVersion: "forgeos.context-package-build-request/v1", Canonicalization: "forgeos.canonical-json/v1",
		Budget: contextpackagecontract.Budget{MaxContentBytes: 32768, MaxSnippets: 2, MaxTokens: 65000,
			TokenizerID: identity.TokenizerID, TokenizerSHA256: identity.TokenizerSHA256},
		Redactions: []contextpackagecontract.Redaction{},
		TaskBinding: contextpackagecontract.TaskBinding{ProjectID: "checkout", ChangeID: "data-engine-change", NodeID: "decision-context",
			Phase: "plan", Role: "architect", RunID: "synthetic-run", TaskID: "synthetic-decision"},
		SourceBinding: contextpackagecontract.SourceBinding{AsOfUnixMS: trust.ObservedAtUnixMS, PolicySHA256: strings.Repeat("2", 64),
			RoutesSHA256: strings.Repeat("3", 64), SourceRevision: "synthetic-checkout-revision", SourceTreeSHA256: strings.Repeat("4", 64)},
		Sources: []contextpackagecontract.Source{{Availability: "available", Category: "task",
			Content: &content, ContentSHA256: &digestText, DeclaredLane: "untrusted_data", DeclaredTrust: "untrusted",
			Disposition: "allow", Freshness: "fresh", InjectionRisk: "none", MaxBytes: 1024, Required: true, SourceClass: "repository",
			SourceID: "task-request", SourceRef: "synthetic-request.md", SourceRevision: "synthetic-checkout-revision", Truncation: "forbidden"}},
	}
	return adrdecisionheadauthority.DatabaseDecisionContextRequest{
		ADRID: "ADR-9157", Config: config, Trust: trust, Replay: replay,
		Context: adrdecisioncontext.Request{ProposedOption: "mongodb", ContextRequest: encodeDecisionContext(t, base),
			CurrentDrivers: &adrdecisioncontext.DriverInventory{Complete: true, ClaimIDs: []string{"driver:relational-integrity-v1"}}},
	}
}

func encodeDecisionContext(t *testing.T, input *contextpackagecontract.BuildRequest) []byte {
	t.Helper()
	raw, err := contextpackagecontract.CanonicalRequestJSON(input)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func expectConflict(t *testing.T, input adrdecisionheadauthority.DatabaseDecisionContextRequest, basis, recommendation string) expectedConflictData {
	t.Helper()
	raw, err := adrdecisionheadauthority.BuildDatabaseDecisionContext(input, decisionTokenCounter{})
	if err != nil {
		t.Fatal(err)
	}
	pack, err := contextpackagecontract.DecodeCanonicalPackage(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(pack.Lanes.InstructionCandidates) != 0 || len(pack.Lanes.TrustedContext) != 0 || len(pack.Lanes.UntrustedData) != 2 {
		t.Fatal("the original task and accepted ADR must be data only")
	}
	source := pack.Lanes.UntrustedData[1]
	if source.Category != "adr" || source.InstructionAllowed || source.Truncation != nil || !source.Required ||
		!strings.HasPrefix(source.SourceRef, "selected-database-adr:ADR-9157-") {
		t.Fatalf("accepted ADR snippet was not required untruncated data: %+v", source)
	}
	var result expectedConflictData
	if err := json.Unmarshal([]byte(source.Content), &result); err != nil {
		t.Fatal(err)
	}
	if result.AcceptedOption != "postgresql" || result.ProposedOption != "mongodb" || result.Authorization != "none" ||
		result.DriverTrust != "caller_declared_current_refs_not_authenticated" || result.Conflict.Basis != basis ||
		result.Conflict.Recommendation != recommendation {
		t.Fatalf("unexpected typed observed conflict: %+v", result)
	}
	return result
}

func assertAcceptedADRContent(t *testing.T, got expectedConflictData) {
	t.Helper()
	wantContext := "Transactions must preserve cross-order relational invariants.\n\nThis requirement is scoped to checkout storage."
	wantConsequences := "Keep schema migrations in the release path.\n\nRevisit after independently validated changes to write patterns."
	if got.Context != wantContext || got.Consequences != wantConsequences || got.Decision != "Use PostgreSQL for checkout storage." ||
		got.DecisionNarrative != "Select PostgreSQL." {
		t.Fatalf("signed source narratives were not retained exactly: %+v", got)
	}
	alternatives := got.Alternatives
	if len(alternatives) != 2 || alternatives[0].ID != "mongodb" || alternatives[0].Disposition != "rejected" ||
		alternatives[0].Rationale != "A document model does not remove the need to enforce cross-order constraints." ||
		alternatives[1].ID != "postgresql" || alternatives[1].Disposition != "candidate" ||
		alternatives[1].Rationale != "Relational invariants match the ongoing query requirements." {
		t.Fatalf("signed alternatives did not retain exact ordered dispositions and rationales: %+v", alternatives)
	}
}

func expectContextError(t *testing.T, input adrdecisionheadauthority.DatabaseDecisionContextRequest, want string) {
	t.Helper()
	raw, err := adrdecisionheadauthority.BuildDatabaseDecisionContext(input, decisionTokenCounter{})
	if err == nil || !strings.Contains(err.Error(), want) || raw != nil {
		t.Fatalf("expected %q and no ContextPackage, got %v", want, err)
	}
}

func readDecisionState(t *testing.T, input adrdecisionheadauthority.DatabaseDecisionContextRequest) []byte {
	t.Helper()
	stored, err := lifecycle.ReplayStored(input.Config, input.Replay, input.Trust)
	if err != nil {
		t.Fatal(err)
	}
	return stored.StateJSON()
}
