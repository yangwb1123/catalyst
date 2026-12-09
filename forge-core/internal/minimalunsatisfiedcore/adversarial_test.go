package minimalunsatisfiedcore

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestMalformedMatrixAndNonHardConstraintsAreRejected(t *testing.T) {
	for _, scenario := range []struct {
		name   string
		mutate func(*Request)
	}{
		{"no candidates", func(r *Request) { r.Candidates = nil }},
		{"no constraints", func(r *Request) { r.Constraints = nil }},
		{"orphan row", func(r *Request) { r.Evaluations = append(r.Evaluations, r.Evaluations[0]) }},
		{"missing row", func(r *Request) { r.Evaluations = r.Evaluations[:1] }},
		{"reordered rows", func(r *Request) { slices.Reverse(r.Evaluations) }},
		{"missing column", func(r *Request) { r.Evaluations[0].Results = r.Evaluations[0].Results[:1] }},
		{"duplicated cell", func(r *Request) { r.Evaluations[0].Results[1] = r.Evaluations[0].Results[0] }},
		{"reordered results", func(r *Request) { slices.Reverse(r.Evaluations[0].Results) }},
		{"soft enforcement", func(r *Request) { r.Constraints[0].Enforcement = "guidance" }},
		{"heuristic claims hard", func(r *Request) { r.Constraints[0].AuthorityLevel = "heuristic" }},
		{"wrong evidence digest", func(r *Request) { x := strings.Repeat("F", 64); r.Evaluations[0].Results[0].EvidenceSHA256 = &x }},
		{"unanchored known denial", func(r *Request) { r.Evaluations[0].Results[0].EvidenceSHA256 = nil }},
		{"unknown masquerades as known", func(r *Request) { r.Evaluations[0].Results[0].Status = Unknown }},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			req := requestFixture(t, [][]string{{Unsatisfied, Satisfied}, {Satisfied, Unsatisfied}})
			scenario.mutate(&req)
			raw, err := json.Marshal(req)
			if err != nil {
				t.Fatal(err)
			}
			assertInvalid(t, raw, "")
		})
	}
}

func TestExactUnchangedEvaluationCannotBeTransplantedAcrossDrift(t *testing.T) {
	base := requestWire(t, requestFixture(t, [][]string{{Unsatisfied}, {Satisfied}}))
	_, baseRows := detachedRows(t, base)
	for _, change := range []func(*Request){
		func(r *Request) { r.Binding.ContextSHA256 = digestFixture("new context") },
		func(r *Request) { r.Binding.PolicySHA256 = digestFixture("new policy") },
		func(r *Request) { r.Binding.WorldSHA256 = digestFixture("new world") },
		func(r *Request) { r.Candidates[0].SHA256 = digestFixture("new candidate") },
		func(r *Request) { r.Constraints[0].SHA256 = digestFixture("new hard constraint") },
	} {
		target := requestFixture(t, [][]string{{Unsatisfied}, {Satisfied}})
		change(&target)
		targetWire := requestWire(t, bindFixtureRows(t, target))
		if _, err := Build(targetWire); err != nil {
			t.Fatalf("independently valid changed request does not build: %v", err)
		}
		node, targetRows := detachedRows(t, targetWire)
		targetRows[0] = baseRows[0]
		replacement, err := json.Marshal(targetRows)
		if err != nil || !bytes.Contains(replacement, baseRows[0]) {
			t.Fatal("test did not preserve the exact old row bytes")
		}
		node["evaluations"] = replacement
		spliced, err := json.Marshal(node)
		if err != nil {
			t.Fatal(err)
		}
		assertInvalid(t, spliced, "wrong subject or candidate binding")
	}
}

func detachedRows(t *testing.T, raw []byte) (map[string]json.RawMessage, []json.RawMessage) {
	t.Helper()
	var node map[string]json.RawMessage
	var rows []json.RawMessage
	if json.Unmarshal(raw, &node) != nil || json.Unmarshal(node["evaluations"], &rows) != nil || len(rows) == 0 {
		t.Fatal("invalid detached matrix fixture")
	}
	return node, rows
}

func TestCandidateWithoutCurrentBindingCannotReuseAnotherRowsBinding(t *testing.T) {
	input := requestFixture(t, [][]string{{Unsatisfied}, {Satisfied}})
	input.Evaluations[0].BindingSHA256 = input.Evaluations[1].BindingSHA256
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	assertInvalid(t, raw, "wrong subject or candidate binding")
}

func TestExactCanonicalInputAndResealedForgery(t *testing.T) {
	req := requestFixture(t, [][]string{{Unsatisfied, Satisfied}, {Satisfied, Unsatisfied}})
	canonical := requestWire(t, req)
	for _, bad := range [][]byte{
		nil, {0xff},
		append(bytes.Clone(canonical), '\n'),
		append([]byte(`{"auth":true,`), canonical[1:]...),
		append([]byte(`{"api_version":"`+RequestAPI+`",`), canonical[1:]...),
		bytes.Replace(canonical, []byte(`"status":`), []byte(`"Status":`), 1),
		bytes.Repeat([]byte(" "), maxRequestBytes+1),
	} {
		assertInvalid(t, bad, "")
	}
	result, exact := projectFixture(t, req)
	result.Authorization, result.GlobalFeasibility, result.OverrideIssued = "allow", "feasible", true
	forged, err := sealAssessment(result)
	if err != nil || Replay(forged, canonical) == nil || Replay(nil, canonical) == nil {
		t.Fatal("forged authority or absent report passed exact replay")
	}
	changed := req
	changed.Binding.WorldSHA256 = digestFixture("later world")
	changed = bindFixtureRows(t, changed)
	if Replay(exact, requestWire(t, changed)) == nil {
		t.Fatal("replay adopted a different world with the same declared conflict")
	}
}

func TestMaximumClosedMatrixAndCoordinateLengths(t *testing.T) {
	matrix := make([][]string, maxOptions)
	for i := range matrix {
		matrix[i] = make([]string, maxConstraints)
		for j := range matrix[i] {
			matrix[i][j] = Unknown
		}
	}
	req := requestFixture(t, matrix)
	for i := range req.Constraints {
		req.Constraints[i].ID = fmt.Sprintf("c%02d%s", i, strings.Repeat("x", 93))
	}
	for i := range req.Candidates {
		req.Candidates[i].ID = fmt.Sprintf("p%02d%s", i, strings.Repeat("x", 93))
		req.Evaluations[i].CandidateID = req.Candidates[i].ID
		for j := range req.Constraints {
			req.Evaluations[i].Results[j].ConstraintID = req.Constraints[j].ID
		}
	}
	req = bindFixtureRows(t, req)
	result, report := projectFixture(t, req)
	if result.EvaluationStatus != statusUnknown || len(result.UnknownCells) != maxOptions*maxConstraints ||
		len(report) > maxReportBytes || result.UnknownCells[len(result.UnknownCells)-1].ConstraintID != req.Constraints[maxConstraints-1].ID {
		t.Fatal("largest admitted unknown matrix lost coordinates or exceeded its output bound")
	}
	req.Candidates = append(req.Candidates, Candidate{"zz", digestFixture("extra candidate")})
	if !rejectsRequestEncoding(req) {
		t.Fatal("greater than maximum candidate count was admitted")
	}
	req.Candidates = req.Candidates[:maxOptions]
	req.Constraints = append(req.Constraints, Constraint{"contract", "zz", digestFixture("extra constraint"), "hard_gate"})
	if !rejectsRequestEncoding(req) {
		t.Fatal("greater than maximum constraint count was admitted")
	}
}

func rejectsRequestEncoding(req Request) bool {
	raw, err := CanonicalRequestJSON(req)
	return raw == nil && err != nil
}

func assertInvalid(t *testing.T, raw []byte, reason string) {
	t.Helper()
	report, err := Build(raw)
	if err == nil || report != nil || (reason != "" && !strings.Contains(err.Error(), reason)) {
		t.Fatalf("expected invalid matrix (%s), got %v", reason, err)
	}
}
