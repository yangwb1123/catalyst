//go:build linux

package aadmdiscretion

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"forgeos/forge-core/internal/minimalunsatisfiedcore"
)

func TestBoundHardConflictClosesSelectedRuleInventoryAndWitnesses(t *testing.T) {
	request := knownHardConflictFixture(t)
	subject := fixtureSubject(t, request)
	if len(subject.RuleRefs) != 2 {
		t.Fatalf("expect the selected invariant and matching data hard gate: %+v", subject.RuleRefs)
	}
	for _, ref := range subject.RuleRefs {
		if !known(ref.RuleID, "DATA-INTEGRITY", "TRUTH") || ref.Selection != "activated" {
			t.Fatalf("unexpected authoritative inventory claim: %+v", ref)
		}
	}
	matrix := declaredConflictMatrix(t, subject, false)
	exact := mustBuildBoundConflict(t, request, matrix)
	assertConflictSummary(t, exact, "inclusion_minimal_conflict_in_supplied_matrix", 2, 0)
	altered := request
	// This input remains high-risk with the same selected hard rules, but
	// native planning provenance changes. A valid old matrix cannot carry.
	altered.Planning.Floor.BackendTriggers = []string{"production_data"}
	if raw, err := BuildHardConflict(altered, encodeConflictMatrix(t, matrix)); err == nil || raw != nil {
		t.Fatal("the unchanged valid matrix was reattributed to different native planning input")
	}
	dropped := subject
	dropped.Constraints = slices.Clone(subject.Constraints[1:])
	dropped.RuleRefs = slices.Clone(subject.RuleRefs[1:])
	partial := declaredConflictMatrix(t, dropped, false)
	raw := encodeConflictMatrix(t, partial)
	if _, err := minimalunsatisfiedcore.Build(raw); err != nil {
		t.Fatalf("the transplanted smaller matrix must be independently valid: %v", err)
	}
	if result, err := BuildHardConflict(request, raw); err == nil || result != nil {
		t.Fatal("a valid matrix missing an exact hard rule passed the join")
	}
}

func TestBoundConflictCannotClaimEvaluationOfRetainedHardGate(t *testing.T) {
	request, _ := discretionFixture(t, false)
	subject := fixtureSubject(t, request)
	matrix := declaredConflictMatrix(t, subject, true)
	exact := mustBuildBoundConflict(t, request, matrix)
	assertConflictSummary(t, exact, "unknown_evaluation_present", 0, 4)
	rated := declaredConflictMatrix(t, subject, false)
	raw := encodeConflictMatrix(t, rated)
	if _, err := minimalunsatisfiedcore.Build(raw); err != nil {
		t.Fatalf("synthetic rated matrix must remain structurally valid by itself: %v", err)
	}
	if report, err := BuildHardConflict(request, raw); err == nil || report != nil || !strings.Contains(err.Error(), "requires UNKNOWN") {
		t.Fatal("unknown hard applicability was silently converted into a concrete evaluation")
	}
	var detached conflictPreview
	if err := json.Unmarshal(exact, &detached); err != nil {
		t.Fatal(err)
	}
	detached.Authorization = "effective"
	resealed, err := sealConflict(detached)
	if err != nil || ReplayHardConflict(resealed, request, encodeConflictMatrix(t, matrix)) == nil {
		t.Fatal("a resealed false authorization passed the exact joined replay")
	}
}

func TestBoundConflictRejectsSameCaptureEqualContentWitnessSwitch(t *testing.T) {
	request, _ := discretionFixture(t, false)
	const aliasProfile, aliasRules = "draft/another-profile.json", "draft/another-rules.json"
	adjustFixtureSource(&request, aliasProfile, fixtureSource(t, request, fixtureProfile))
	adjustFixtureSource(&request, aliasRules, fixtureSource(t, request, fixtureRules))
	recaptureFixture(t, &request)
	subject := fixtureSubject(t, request)
	matrix := declaredConflictMatrix(t, subject, true)
	encode := encodeConflictMatrix(t, matrix)
	mustBuildBoundConflict(t, request, matrix)
	for _, variation := range []struct{ profile, rules string }{
		{aliasProfile, fixtureRules}, {fixtureProfile, aliasRules},
	} {
		other := request
		other.ProfilePath, other.RulesPath = variation.profile, variation.rules
		otherSubject := fixtureSubject(t, other)
		if otherSubject.Binding.SourceSHA256 != subject.Binding.SourceSHA256 ||
			otherSubject.Binding.PolicySHA256 == subject.Binding.PolicySHA256 {
			t.Fatal("expected the same capture with a different exact selected witness identity")
		}
		if output, err := BuildHardConflict(other, encode); err == nil || output != nil {
			t.Fatal("an unchanged matrix was replayed against another equal-content witness")
		}
	}
}

func knownHardConflictFixture(t *testing.T) Request {
	t.Helper()
	request, profile := discretionFixture(t, true)
	var inventory RuleInventory
	if err := json.Unmarshal(fixtureSource(t, request, fixtureRules), &inventory); err != nil {
		t.Fatal(err)
	}
	inventory.Rules = slices.DeleteFunc(inventory.Rules, func(rule Rule) bool { return rule.ID == "DIST-CRITICAL" })
	rules, err := CanonicalRuleInventoryJSON(inventory)
	if err != nil {
		t.Fatal(err)
	}
	profile.RuleCatalogSHA256 = rawSHA(rules)
	adjustFixtureSource(&request, fixtureRules, rules)
	recaptureProfile(t, &request, profile)
	return request
}

func fixtureSubject(t *testing.T, request Request) HardRuleSubject {
	t.Helper()
	subject, err := PrepareHardRuleSubject(request, "synthetic-task", rawSHA([]byte("synthetic declared world")))
	if err != nil {
		t.Fatal(err)
	}
	return subject
}

func declaredConflictMatrix(t *testing.T, subject HardRuleSubject, pendingUnknown bool) minimalunsatisfiedcore.Request {
	t.Helper()
	matrix := minimalunsatisfiedcore.Request{
		APIVersion: minimalunsatisfiedcore.RequestAPI, Binding: subject.Binding, Canonicalization: minimalunsatisfiedcore.Canonicalization,
		Candidates: []minimalunsatisfiedcore.Candidate{{ID: "alpha", SHA256: rawSHA([]byte("alpha"))},
			{ID: "beta", SHA256: rawSHA([]byte("beta"))}}, Constraints: subject.Constraints,
	}
	subjectSHA, err := minimalunsatisfiedcore.SubjectSHA256(matrix.Binding, matrix.Candidates, matrix.Constraints)
	if err != nil {
		t.Fatal(err)
	}
	for i, candidate := range matrix.Candidates {
		binding, err := minimalunsatisfiedcore.EvaluationBindingSHA256(subjectSHA, candidate.ID)
		if err != nil {
			t.Fatal(err)
		}
		row := minimalunsatisfiedcore.Evaluation{BindingSHA256: binding, CandidateID: candidate.ID}
		for j, rule := range subject.RuleRefs {
			status := minimalunsatisfiedcore.Satisfied
			if i%len(subject.RuleRefs) == j {
				status = minimalunsatisfiedcore.Unsatisfied
			}
			cell := minimalunsatisfiedcore.Cell{ConstraintID: rule.ConstraintID, Status: status}
			if pendingUnknown && rule.Selection == "pending_applicability" {
				cell.Status = minimalunsatisfiedcore.Unknown
			} else {
				evidence := rawSHA([]byte("synthetic-evidence:" + candidate.ID + ":" + rule.RuleID))
				cell.EvidenceSHA256 = &evidence
			}
			row.Results = append(row.Results, cell)
		}
		matrix.Evaluations = append(matrix.Evaluations, row)
	}
	return matrix
}

func encodeConflictMatrix(t *testing.T, matrix minimalunsatisfiedcore.Request) []byte {
	t.Helper()
	raw, err := minimalunsatisfiedcore.CanonicalRequestJSON(matrix)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func mustBuildBoundConflict(t *testing.T, request Request, matrix minimalunsatisfiedcore.Request) []byte {
	t.Helper()
	raw := encodeConflictMatrix(t, matrix)
	out, err := BuildHardConflict(request, raw)
	if err != nil || ReplayHardConflict(out, request, raw) != nil {
		t.Fatalf("cannot replay the exact joined conflict: %v", err)
	}
	return out
}

func assertConflictSummary(t *testing.T, raw []byte, status string, core, unknown int) {
	t.Helper()
	var payload struct {
		Authorization  string `json:"authorization"`
		FiniteConflict struct {
			CoreConstraintIDs []string          `json:"core_constraint_ids"`
			EvaluationStatus  string            `json:"evaluation_status"`
			UnknownCells      []json.RawMessage `json:"unknown_cells"`
		} `json:"finite_conflict"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Authorization != "none" || payload.FiniteConflict.EvaluationStatus != status ||
		len(payload.FiniteConflict.CoreConstraintIDs) != core || len(payload.FiniteConflict.UnknownCells) != unknown {
		t.Fatalf("unexpected joined conflict outcome: %+v", payload)
	}
}
