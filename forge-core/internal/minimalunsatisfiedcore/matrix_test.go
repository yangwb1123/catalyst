package minimalunsatisfiedcore

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestDeclaredConflictProducesDeterministicInclusionMinimalNotMinimumCardinalityCore(t *testing.T) {
	// c02 alone would also block both candidates. Reverse-ID deletion selects
	// c00+c01, an inclusion-minimal core without a minimum-cardinality claim.
	input := requestFixture(t, [][]string{
		{Unsatisfied, Satisfied, Unsatisfied},
		{Satisfied, Unsatisfied, Unsatisfied},
	})
	result, raw := projectFixture(t, input)
	if result.EvaluationStatus != statusConflict || !slices.Equal(result.CoreConstraintIDs, []string{"c00", "c01"}) ||
		len(result.BlockingWitnesses) != 2 || len(result.RemovalWitnesses) != 2 {
		t.Fatalf("wrong deterministic scoped core: %+v", result)
	}
	assertWitnesses(t, input, result)
	assertCanonicalReport(t, raw, result.ReportSHA256)
}

func TestUnknownRetainsCoordinatesWithoutCoreOrFeasibleCandidate(t *testing.T) {
	input := requestFixture(t, [][]string{{Unsatisfied, Unknown, Unknown}, {Satisfied, Unsatisfied, Satisfied}})
	result, _ := projectFixture(t, input)
	want := []cellCoordinate{{"p00", "c01"}, {"p00", "c02"}}
	if result.EvaluationStatus != statusUnknown || !slices.Equal(result.UnknownCells, want) || result.SatisfyingCandidateID != nil ||
		len(result.CoreConstraintIDs)+len(result.BlockingWitnesses)+len(result.RemovalWitnesses) != 0 {
		t.Fatalf("unknown was lost, interpreted, or overclaimed: %+v", result)
	}
}

func TestKnownFeasibleWitnessIsScopedToSuppliedMatrix(t *testing.T) {
	request := requestFixture(t, [][]string{{Satisfied, Unsatisfied}, {Satisfied, Satisfied}, {Satisfied, Satisfied}})
	value, _ := projectFixture(t, request)
	if value.EvaluationStatus != statusFeasible || value.SatisfyingCandidateID == nil || *value.SatisfyingCandidateID != "p01" ||
		len(value.CoreConstraintIDs)+len(value.BlockingWitnesses)+len(value.RemovalWitnesses)+len(value.UnknownCells) != 0 {
		t.Fatalf("did not select first exact satisfying witness: %+v", value)
	}
}

func requestFixture(t *testing.T, matrix [][]string) Request {
	t.Helper()
	digest := digestFixture("scope")
	value := Request{APIVersion: RequestAPI, Canonicalization: Canonicalization, Binding: Binding{
		ArtifactSHA256: digest, ChangeID: "change", ContextSHA256: digest, PolicySHA256: digest,
		ProjectID: "project", SourceSHA256: digest, TaskID: "task", WorldSHA256: digest,
	}}
	for i := range matrix {
		id := fmt.Sprintf("p%02d", i)
		value.Candidates = append(value.Candidates, Candidate{id, digestFixture(id)})
		row := Evaluation{CandidateID: id, Results: []Cell{}}
		for j, status := range matrix[i] {
			criterion := fmt.Sprintf("c%02d", j)
			cell := Cell{ConstraintID: criterion, Status: status}
			if status != Unknown {
				evidence := digestFixture(id + "/" + criterion + "/" + status)
				cell.EvidenceSHA256 = &evidence
			}
			row.Results = append(row.Results, cell)
		}
		value.Evaluations = append(value.Evaluations, row)
	}
	for i := range matrix[0] {
		id := fmt.Sprintf("c%02d", i)
		levels := []string{"contract", "invariant", "policy"}
		value.Constraints = append(value.Constraints, Constraint{levels[i%len(levels)], id, digestFixture(id), "hard_gate"})
	}
	return bindFixtureRows(t, value)
}

func bindFixtureRows(t *testing.T, value Request) Request {
	t.Helper()
	subject, err := SubjectSHA256(value.Binding, value.Candidates, value.Constraints)
	if err != nil {
		t.Fatal(err)
	}
	for i := range value.Evaluations {
		value.Evaluations[i].BindingSHA256, err = EvaluationBindingSHA256(subject, value.Evaluations[i].CandidateID)
		if err != nil {
			t.Fatal(err)
		}
	}
	return value
}

func projectFixture(t *testing.T, request Request) (assessment, []byte) {
	t.Helper()
	var result assessment
	raw := requestWire(t, request)
	output, err := Build(raw)
	if err != nil || json.Unmarshal(output, &result) != nil {
		t.Fatalf("fixture projection failed: %v", err)
	}
	if result.Authorization != "none" || result.OverrideIssued || result.GlobalFeasibility != "unknown" ||
		result.EvidenceVerification != "not_evaluated" || result.FeasibilityScope != "supplied_closed_matrix_only" ||
		result.APIVersion != reportAPI || result.Canonicalization != Canonicalization {
		t.Fatalf("unexpected authority or scope: %+v", result)
	}
	if len(result.InputSHA256) != 64 || len(result.SubjectSHA256) != 64 || len(result.ReportSHA256) != 64 {
		t.Fatalf("missing bound identities: %+v", result)
	}
	if err := Replay(output, raw); err != nil {
		t.Fatal(err)
	}
	return result, output
}

func requestWire(t *testing.T, request Request) []byte {
	t.Helper()
	raw, err := CanonicalRequestJSON(request)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func digestFixture(value string) string {
	return domainDigest("minimal-core-fixture\x00", []byte(value))
}

func assertCanonicalReport(t *testing.T, raw []byte, expected string) {
	t.Helper()
	node := make(map[string]any)
	if err := json.Unmarshal(raw, &node); err != nil {
		t.Fatal(err)
	}
	canonical, err := json.Marshal(node)
	if err != nil || string(canonical) != string(raw) {
		t.Fatal("report is not independently reproduced with lexically sorted keys")
	}
	node["report_sha256"] = ""
	preimage, err := json.Marshal(node)
	if err != nil || domainDigest(reportDomain, preimage) != expected || !strings.HasPrefix(string(raw), "{") {
		t.Fatal("report seal does not cover canonical preimage")
	}
}
