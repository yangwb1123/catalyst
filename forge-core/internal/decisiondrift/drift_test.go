package decisiondrift

import (
	"slices"
	"strings"
	"testing"

	"forgeos/forge-core/internal/transitionreceiptcontract"
)

func legalRoutes() map[string][]string {
	main := []string{"NEEDS_EVIDENCE", "BASELINED", "DESIGN_DRAFTED", "ASSESSED", "DESIGNED", "PLANNED",
		"AUTHORIZED", "IMPLEMENTING", "VERIFYING", "REVIEWING", "RELEASE_READY", "RELEASING", "OBSERVING",
		"REFLECTING", "LEARNING", "CLOSED"}
	routes := map[string][]string{stateDraft: nil}
	for i, state := range main {
		routes[state] = main[:i+1]
	}
	for _, state := range []string{stateNeedsInfo, "REJECTED", "SUPERSEDED"} {
		routes[state] = []string{state}
	}
	routes[stateRework] = append(slices.Clone(routes["VERIFYING"]), stateRework)
	routes[stateBlocked] = append(slices.Clone(routes["PLANNED"]), stateBlocked)
	routes[stateQuarantined] = append(slices.Clone(routes["AUTHORIZED"]), stateQuarantined)
	return routes
}

func TestEveryFrozenHeadUsesAtMostOneDeclaredEdge(t *testing.T) {
	f := loadFixture(t)
	graph, err := frozenLifecycle()
	if err != nil {
		t.Fatal(err)
	}
	routes := legalRoutes()
	if len(routes) != 23 || len(routes) != len(graph.states) {
		t.Fatalf("test matrix does not cover the exact frozen vocabulary: %d", len(routes))
	}
	for state := range graph.states {
		t.Run(state, func(t *testing.T) {
			route, ok := routes[state]
			if !ok {
				t.Fatalf("missing fixture for state %s", state)
			}
			head, prior := f.route(t, route)
			testStateOutcomes(t, f, state, head, prior)
		})
	}
}

func testStateOutcomes(t *testing.T, f fixture, state string, head, prior map[string]any) {
	t.Helper()
	input, basis := requestFor(t, head, prior)
	clean := buildReport(t, input, basis)
	if clean.Candidate != nil || clean.PreferredState != nil || clean.Disposition != "no_declared_drift" {
		t.Fatalf("matching observation entered drift path: %+v", clean)
	}
	for _, trigger := range []string{"declared_fingerprint_drift", "unknown_fingerprints", "unknown_external_effect"} {
		value := input
		switch trigger {
		case "declared_fingerprint_drift":
			value.Observed.WorldSHA256 = stringPointer(strings.Repeat("a", 64))
		case "unknown_fingerprints":
			value.Observed.PolicySHA256 = nil
		case "unknown_external_effect":
			value.Observed.ExternalEffect = "unknown"
		}
		got := buildReport(t, value, basis)
		want := expectedEdge(state, trigger == "unknown_external_effect")
		if got.Trigger != trigger {
			t.Fatalf("trigger = %s, want %s", got.Trigger, trigger)
		}
		assertDeclaredEdge(t, f, head, got, want)
	}
}

func expectedEdge(state string, uncertainEffect bool) string {
	if uncertainEffect {
		switch state {
		case "AUTHORIZED", "IMPLEMENTING", "VERIFYING", "REVIEWING", "RELEASE_READY", "RELEASING", "OBSERVING":
			return stateQuarantined
		default:
			return ""
		}
	}
	switch state {
	case "IMPLEMENTING", "VERIFYING", "REVIEWING", "OBSERVING", "REFLECTING":
		return stateRework
	case stateReleasing:
		return stateQuarantined
	case stateDraft, stateBlocked, "CLOSED", "REJECTED", "SUPERSEDED":
		return ""
	default:
		return stateBlocked
	}
}

func assertDeclaredEdge(t *testing.T, f fixture, head map[string]any, got report, want string) {
	t.Helper()
	if want == "" {
		if got.Candidate != nil || got.Disposition != "manual_reconciliation_required" || got.PreferredState == nil {
			t.Fatalf("expected no legal candidate: %+v", got)
		}
		return
	}
	if got.Candidate == nil || got.Disposition != "declared_transition_candidate" {
		t.Fatalf("expected one declared candidate %s: %+v", want, got)
	}
	item := got.Candidate
	if item.FromState != got.Current.State || item.ToState != want || item.FromState == item.ToState {
		t.Fatalf("candidate creates unexpected edge: %+v", item)
	}
	// Independently check the projected edge as a declaration against ADR-0060
	// with the actual exact predecessor. This hypothetical receipt exists only
	// in tests, not in the projector's wire output or state.
	synthetic := f.step(t, head, item.FromState, item.ToState, item.ReworkTarget, item.ResumeState)
	raw, _ := assessedBasis(t, synthetic, head, fixtureTime)
	input, err := transitionreceiptcontract.DecodeCanonicalAssessmentRequest(raw)
	if err != nil {
		t.Fatal(err)
	}
	assessed, err := transitionreceiptcontract.AssessDeclared(input)
	if err != nil || len(assessed["reason_codes"].([]any)) != 0 {
		t.Fatalf("ADR-0060 rejects projected candidate: %v (%v)", err, assessed)
	}
}

func TestExactReworkAndInheritedBlockedResume(t *testing.T) {
	f := loadFixture(t)
	head, prior := f.route(t, legalRoutes()["VERIFYING"])
	input, basis := requestFor(t, head, prior)
	input.Observed.ContextSHA256 = stringPointer(strings.Repeat("d", 64))
	input.Observed.PolicySHA256 = stringPointer(strings.Repeat("d", 64))
	got := buildReport(t, input, basis)
	if got.Relations != (relations{Context: "changed", Policy: "changed", World: "match"}) ||
		got.Candidate == nil || got.Candidate.ReworkTarget == nil || *got.Candidate.ReworkTarget != "DESIGNED" {
		t.Fatalf("wrong exact comparison or rework target: %+v", got)
	}
	input.ReworkTarget = nil
	got = buildReport(t, input, basis)
	if got.Candidate != nil || got.ReasonCode != "declared_rework_target_required" {
		t.Fatalf("missing target fabricated a rework: %+v", got)
	}
	head, prior = f.route(t, []string{"NEEDS_EVIDENCE", stateNeedsInfo})
	input, basis = requestFor(t, head, prior)
	input.Observed.ContextSHA256 = nil
	got = buildReport(t, input, basis)
	if got.Candidate == nil || got.Candidate.ResumeState == nil || *got.Candidate.ResumeState != "NEEDS_EVIDENCE" {
		t.Fatalf("NEEDS_INFO→BLOCKED failed to preserve prior resume: %+v", got)
	}
}

func TestUnknownEffectUsesOnlyExactPredecessorBoundQuarantineEdge(t *testing.T) {
	f := loadFixture(t)
	route := append(slices.Clone(legalRoutes()[stateQuarantined]), stateBlocked)
	head, prior := f.route(t, route)
	input, basis := requestFor(t, head, prior)
	input.Observed.ExternalEffect = "unknown"
	got := buildReport(t, input, basis)
	assertDeclaredEdge(t, f, head, got, stateQuarantined)
	if got.Candidate.EdgeBasis != "declared_predecessor_resume_edge" || got.Candidate.ResumeState != nil {
		t.Fatalf("quarantine resume basis was not retained: %+v", got)
	}
}

func TestResumedDraftStillRequiresAndBindsItsReceipt(t *testing.T) {
	f := loadFixture(t)
	head, prior := f.route(t, []string{stateNeedsInfo, stateBlocked, stateDraft})
	input, basis := requestFor(t, head, prior)
	input.Observed.PolicySHA256 = nil
	got := buildReport(t, input, basis)
	if got.Current.Sequence != 3 || got.BasisAssessmentSHA256 == nil || got.Candidate != nil ||
		got.ReasonCode != "preferred_edge_unlisted" {
		t.Fatalf("resumed DRAFT discarded its exact head or jumped to BLOCKED: %+v", got)
	}
	assertBuildRejected(t, input, nil)
}
