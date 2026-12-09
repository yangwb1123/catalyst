package decisiondrift

import (
	"bytes"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"

	"forgeos/forge-core/internal/transitionreceiptcontract"
)

func TestExactRequestRejectsAmbiguityAndBounds(t *testing.T) {
	input, _ := requestFor(t, nil, nil)
	raw := testJSON(t, input)
	malformed := [][]byte{
		append(bytes.Clone(raw), '\n'),
		append(bytes.Clone(raw), []byte("{}")...),
		bytes.Replace(raw, []byte(`"basis_request_sha256":null`), []byte(`"bogus":null,"basis_request_sha256":null`), 1),
		bytes.Replace(raw, []byte(`"basis_request_sha256":null`), []byte(`"basis_request_sha256":null,"basis_request_sha256":null`), 1),
		bytes.Replace(raw, []byte(`"basis_request_sha256":null,`), nil, 1),
		bytes.Replace(raw, []byte(`"sequence":0`), []byte(`"sequence":-0`), 1),
		bytes.Replace(raw, []byte(`"state":"DRAFT"`), []byte(`"state":"DRA\u0046T"`), 1),
		bytes.Replace(raw, []byte(`"forgeos"`), []byte{'"', 0xff, '"'}, 1),
		bytes.Repeat([]byte("x"), maxRequestBytes+1),
	}
	for i, item := range malformed {
		if _, err := Build(item, nil); err == nil {
			t.Fatalf("malformed request %d passed", i)
		}
	}
	if _, err := Build(raw, []byte(`{}`)); err == nil {
		t.Fatal("initial DRAFT accepted a nonempty ADR-0060 basis")
	}
	if err := Replay(bytes.Repeat([]byte("x"), maxReportBytes+1), raw, nil); err == nil {
		t.Fatal("oversized replay expectation accepted")
	}
}

func TestInvalidScopeTimeOrFingerprintNeverProjects(t *testing.T) {
	for _, mutate := range []func(*Request){
		func(v *Request) { v.Observed.Scope.WorkID = "other-work" },
		func(v *Request) { v.Observed.ObservedAtUnixMS = v.EvaluatedAtUnixMS + 1 },
		func(v *Request) { v.Observed.ExternalEffect = "maybe" },
		func(v *Request) { v.Observed.WorldSHA256 = stringPointer("unknown") },
		func(v *Request) { v.Baseline.WorldSHA256 = strings.Repeat("A", 64) },
		func(v *Request) { v.ReworkTarget = stringPointer("AUTHORIZED") },
		func(v *Request) { v.Current.State = "RELEASING" },
		func(v *Request) { v.Current.Sequence = 1 },
	} {
		input, _ := requestFor(t, nil, nil)
		mutate(&input)
		if _, err := CanonicalRequestJSON(input); err == nil {
			t.Fatalf("invalid typed request serialized: %+v", input)
		}
		if _, err := Build(testJSON(t, input), nil); err == nil {
			t.Fatalf("invalid request produced a report: %+v", input)
		}
	}
}

func TestExactBasisMustBindSameStateScopeTimeAndBaseline(t *testing.T) {
	f := loadFixture(t)
	head, prior := f.route(t, legalRoutes()["VERIFYING"])
	input, basis := requestFor(t, head, prior)
	for _, mutate := range []func(*Request){
		func(v *Request) { v.BasisRequestSHA256 = stringPointer(strings.Repeat("b", 64)) },
		func(v *Request) { v.Current.ReceiptSHA256 = stringPointer(strings.Repeat("b", 64)) },
		func(v *Request) { v.Current.Sequence++ },
		func(v *Request) { v.Current.State = "IMPLEMENTING" },
		func(v *Request) { v.EvaluatedAtUnixMS++ },
		func(v *Request) { v.Observed.ObservedAtUnixMS -= 100 },
		func(v *Request) { v.Baseline.ContextSHA256 = strings.Repeat("b", 64) },
		func(v *Request) { v.Baseline.PolicySHA256 = strings.Repeat("b", 64) },
		func(v *Request) { v.Scope.ChangeID = "different"; v.Observed.Scope = v.Scope },
	} {
		mutated := input
		mutate(&mutated)
		assertBuildRejected(t, mutated, basis)
	}
	assertBuildRejected(t, input, nil)
	assertBuildRejected(t, input, append(bytes.Clone(basis), '\n'))
	assertBuildRejected(t, input, make([]byte, maxBasisBytes+1))
}

func assertBuildRejected(t *testing.T, input Request, basis []byte) {
	t.Helper()
	if _, err := Build(testJSON(t, input), basis); err == nil {
		t.Fatalf("invalid basis unexpectedly produced a report: %+v", input)
	}
}

func TestResealedHeadCannotInventPreviousRecoveryOrEdge(t *testing.T) {
	f := loadFixture(t)
	prior, _ := f.route(t, []string{"NEEDS_EVIDENCE", stateNeedsInfo})
	head := f.step(t, prior, stateNeedsInfo, stateBlocked, nil, stringPointer(stateQuarantined))
	input, raw := requestFor(t, head, prior)
	input.Observed.ExternalEffect = "unknown"
	assertBuildRejected(t, input, raw)
	head = f.step(t, prior, stateNeedsInfo, stateQuarantined, nil, nil)
	input, raw = requestFor(t, head, prior)
	assertBuildRejected(t, input, raw)
	prior["work_id"] = "cross-scope"
	sealReceipt(t, prior)
	head = f.step(t, prior, stateNeedsInfo, stateBlocked, nil, nil)
	input, raw = requestFor(t, head, prior)
	assertBuildRejected(t, input, raw)
}

func TestImpossiblePredecessorCannotSmuggleAResumeEdge(t *testing.T) {
	f := loadFixture(t)
	quarantined, _ := f.route(t, legalRoutes()[stateQuarantined])
	prior := f.step(t, quarantined, stateQuarantined, stateNeedsInfo, nil, nil)
	head := f.step(t, prior, stateNeedsInfo, stateBlocked, nil, nil)
	input, raw := requestFor(t, head, prior)
	input.Observed.ExternalEffect = "unknown"
	assertBuildRejected(t, input, raw)
	// An earlier receipt-bound resume is possible if the target could have
	// entered the suspended stage, and is not itself declared authenticated.
	head, prior = f.route(t, []string{stateNeedsInfo, stateBlocked, stateDraft, "NEEDS_EVIDENCE"})
	input, raw = requestFor(t, head, prior)
	input.Observed.WorldSHA256 = nil
	got := buildReport(t, input, raw)
	if got.Candidate == nil || got.Candidate.ToState != stateBlocked {
		t.Fatalf("structurally possible earlier resume lost its declared lineage: %+v", got)
	}
}

func TestResealedPredecessorStaticEdgeCannotSmuggleAnInheritedResume(t *testing.T) {
	f := loadFixture(t)
	for _, scenario := range []struct {
		name   string
		route  []string
		resume string
	}{
		{"no_frozen_entry", []string{"NEEDS_EVIDENCE", stateNeedsInfo}, stateQuarantined},
		{"wrong_resume_at_sequence_two", []string{stateNeedsInfo}, "NEEDS_EVIDENCE"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			info, _ := f.route(t, scenario.route)
			blocked := f.step(t, info, stateNeedsInfo, stateBlocked, nil, &scenario.resume)
			head := f.step(t, blocked, stateBlocked, scenario.resume, nil, nil)
			input, basis := requestFor(t, head, blocked)
			assertPriorFeasibilityRejects(t, input, basis)
		})
	}
}

func TestPredecessorSequenceTwoCannotStartFromAnUnreachableStage(t *testing.T) {
	f := loadFixture(t)
	first, _ := f.route(t, []string{"NEEDS_EVIDENCE"})
	prior := f.step(t, first, "BASELINED", stateBlocked, nil, nil)
	head := f.step(t, prior, stateBlocked, "BASELINED", nil, nil)
	input, basis := requestFor(t, head, prior)
	assertPriorFeasibilityRejects(t, input, basis)
}

func assertPriorFeasibilityRejects(t *testing.T, input Request, raw []byte) {
	t.Helper()
	basis, err := transitionreceiptcontract.DecodeCanonicalAssessmentRequest(raw)
	if err != nil {
		t.Fatal(err)
	}
	assessment, err := transitionreceiptcontract.AssessDeclared(basis)
	if err != nil || len(assessment["reason_codes"].([]any)) != 0 {
		t.Fatalf("fixture should pass the frozen head-local comparison: %v (%v)", err, assessment)
	}
	if _, err := Build(testJSON(t, input), raw); err == nil || !strings.Contains(err.Error(), "predecessor declares an impossible frozen edge or resume") {
		t.Fatalf("stricter predecessor feasibility did not independently reject the fixture: %v", err)
	}
}

func TestGenuineInheritedResumeEarlierInBasisRemainsPossible(t *testing.T) {
	f := loadFixture(t)
	head, prior := f.route(t, []string{"NEEDS_EVIDENCE", stateNeedsInfo, stateBlocked, "NEEDS_EVIDENCE"})
	input, basis := requestFor(t, head, prior)
	input.Observed.WorldSHA256 = nil
	got := buildReport(t, input, basis)
	if got.Candidate == nil || got.Candidate.ToState != stateBlocked || got.Candidate.ResumeState == nil ||
		*got.Candidate.ResumeState != "NEEDS_EVIDENCE" {
		t.Fatalf("real inherited resume lost its declared lineage: %+v", got)
	}
}

func TestResealedHeadLocalBasisRejectsTooEarlyPredecessors(t *testing.T) {
	f := loadFixture(t)
	firstTwo, _ := f.route(t, []string{"NEEDS_EVIDENCE", "BASELINED"})
	for _, scenario := range []struct {
		name, from, to, headTo string
		resume                 *string
	}{
		{"early_release_static", stateReleasing, stateBlocked, stateReleasing, nil},
		{"early_inherited_entry", stateNeedsInfo, stateBlocked, "DESIGN_DRAFTED", stringPointer("DESIGN_DRAFTED")},
		{"early_info_resume", stateNeedsInfo, "DESIGN_DRAFTED", stateBlocked, nil},
		{"early_blocked_resume", stateBlocked, stateReleasing, "OBSERVING", nil},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			prior := f.step(t, firstTwo, scenario.from, scenario.to, nil, scenario.resume)
			head := f.step(t, prior, scenario.to, scenario.headTo, nil, nil)
			input, basis := requestFor(t, head, prior)
			if prior["sequence"] != int64(3) || input.Current.Sequence != 4 {
				t.Fatal("fixture is not the actual resealed sequence-3 predecessor and sequence-4 head")
			}
			input.Observed.ExternalEffect = "unknown"
			assertPriorFeasibilityRejects(t, input, basis)
		})
	}
}

func TestReachabilityFloorAllowsGenuineEarliestPrefixes(t *testing.T) {
	f := loadFixture(t)
	for _, scenario := range []struct {
		name, next string
		priorSeq   int64
		route      []string
	}{
		{"release_to_blocked", stateQuarantined, 13, append(slices.Clone(legalRoutes()[stateReleasing]), stateBlocked, stateReleasing)},
		{"info_resume", stateBlocked, 5, []string{"NEEDS_EVIDENCE", "BASELINED", "DESIGN_DRAFTED", stateNeedsInfo, "DESIGN_DRAFTED", "ASSESSED"}},
		{"inherited_blocked_resume", stateBlocked, 3, []string{stateNeedsInfo, stateBlocked, stateDraft, "NEEDS_EVIDENCE"}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			head, prior := f.route(t, scenario.route)
			if prior["sequence"] != scenario.priorSeq {
				t.Fatalf("earliest-prefix fixture has wrong predecessor ordinal: %v", prior["sequence"])
			}
			input, basis := requestFor(t, head, prior)
			input.Observed.WorldSHA256 = nil
			got := buildReport(t, input, basis)
			assertDeclaredEdge(t, f, head, got, scenario.next)
		})
	}
}

func TestReceiptSequenceExhaustionDoesNotProposeUnconstructibleSuccessor(t *testing.T) {
	f := loadFixture(t)
	head, prior := f.route(t, slices.Clone(legalRoutes()["VERIFYING"]))
	prior["sequence"] = int64(math.MaxInt64 - 1)
	sealReceipt(t, prior)
	head["sequence"] = int64(math.MaxInt64)
	head["previous_receipt_id"] = prior["receipt_id"]
	head["previous_receipt_sha256"] = prior["receipt_sha256"]
	sealReceipt(t, head)
	input, raw := requestFor(t, head, prior)
	input.Observed.ExternalEffect = "unknown"
	got := buildReport(t, input, raw)
	if got.Candidate != nil || got.ReasonCode != "receipt_sequence_exhausted" {
		t.Fatalf("sequence exhaustion produced a candidate: %+v", got)
	}
}

func TestReplayRejectsResealedAuthorityAndUnlistedEdge(t *testing.T) {
	f := loadFixture(t)
	head, prior := f.route(t, legalRoutes()["REFLECTING"])
	input, basis := requestFor(t, head, prior)
	input.Observed.ExternalEffect = "unknown"
	request := testJSON(t, input)
	value := buildReport(t, input, basis)
	if value.TransitionVocabularySHA256 != "cc354fb2b440d81514045b50266d41d3964b6440ed9d40afa17f5991519d7d0d" ||
		value.BasisAssessmentSHA256 == nil {
		t.Fatal("report did not preserve frozen declared basis identities")
	}
	value.Candidate = &candidate{FromState: "REFLECTING", ToState: stateQuarantined}
	value.TransitionAttestation, value.AuthorizationDecision = true, "allowed"
	forged, err := sealReport(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := Replay(forged, request, basis); err == nil {
		t.Fatal("replay accepted resealed authority and an unlisted edge")
	}
	value = buildReport(t, input, basis)
	raw, err := sealReport(value)
	if err != nil {
		t.Fatal(err)
	}
	var generic map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&generic); err != nil || !bytes.Equal(testJSON(t, generic), raw) {
		t.Fatal("report is not in canonical key order")
	}
}
