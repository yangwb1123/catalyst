package minimalunsatisfiedcore

import (
	"slices"
	"testing"
)

func TestEverySmallKnownMatrixAgainstIndependentWitnessOracle(t *testing.T) {
	for bits := 0; bits < 1<<9; bits++ {
		matrix := make([][]string, 3)
		for row := range matrix {
			matrix[row] = make([]string, 3)
			for col := range matrix[row] {
				matrix[row][col] = Satisfied
				if bits&(1<<(row*3+col)) != 0 {
					matrix[row][col] = Unsatisfied
				}
			}
		}
		request := requestFixture(t, matrix)
		value, _ := projectFixture(t, request)
		if expected := satisfyingCandidate(request, []int{0, 1, 2}, -1); expected != "" {
			if value.EvaluationStatus != statusFeasible || value.SatisfyingCandidateID == nil ||
				*value.SatisfyingCandidateID != expected || len(value.CoreConstraintIDs) != 0 {
				t.Fatalf("matrix %09b rejected an eligible supplied witness: %+v", bits, value)
			}
			continue
		}
		if value.EvaluationStatus != statusConflict || value.SatisfyingCandidateID != nil {
			t.Fatalf("matrix %09b did not declare a scoped conflict: %+v", bits, value)
		}
		assertWitnesses(t, request, value)
	}
}

func TestEverySmallTernaryMatrixPreservesAllUnknownCoordinates(t *testing.T) {
	choices := []string{Satisfied, Unsatisfied, Unknown}
	for code := 0; code < 81; code++ {
		matrix := [][]string{make([]string, 2), make([]string, 2)}
		knownCode := code
		wanted := []cellCoordinate{}
		for row := range matrix {
			for col := range matrix[row] {
				matrix[row][col] = choices[knownCode%3]
				knownCode /= 3
				if matrix[row][col] == Unknown {
					wanted = append(wanted, cellCoordinate{
						[]string{"p00", "p01"}[row], []string{"c00", "c01"}[col],
					})
				}
			}
		}
		if len(wanted) == 0 {
			continue // The independent binary oracle covers complete known cases.
		}
		value, _ := projectFixture(t, requestFixture(t, matrix))
		if value.EvaluationStatus != statusUnknown || !slices.Equal(value.UnknownCells, wanted) || value.SatisfyingCandidateID != nil ||
			len(value.CoreConstraintIDs)+len(value.BlockingWitnesses)+len(value.RemovalWitnesses) != 0 {
			t.Fatalf("ternary matrix %d lost unknown or overclaimed: %+v", code, value)
		}
	}
}

func assertWitnesses(t *testing.T, request Request, value assessment) {
	t.Helper()
	core := coreColumns(t, request, value.CoreConstraintIDs)
	if len(core) == 0 || len(value.BlockingWitnesses) != len(request.Candidates) || len(value.RemovalWitnesses) != len(core) ||
		satisfyingCandidate(request, core, -1) != "" {
		t.Fatalf("core does not bar every supplied candidate: %+v", value)
	}
	for i, witness := range value.BlockingWitnesses {
		row := request.Evaluations[i]
		if witness.CandidateID != row.CandidateID {
			t.Fatalf("out-of-order blocking witness: %+v", witness)
		}
		first := firstBlockedCell(row, core)
		if first == nil || first.ConstraintID != witness.ConstraintID || first.EvidenceSHA256 == nil ||
			*first.EvidenceSHA256 != witness.EvidenceSHA256 {
			t.Fatalf("blocking witness is not the first exact denial: %+v", witness)
		}
	}
	for pos, witness := range value.RemovalWitnesses {
		removed := value.CoreConstraintIDs[pos]
		want := make([]string, 0, len(core)-1)
		want = append(want, value.CoreConstraintIDs[:pos]...)
		want = append(want, value.CoreConstraintIDs[pos+1:]...)
		first := satisfyingCandidate(request, core, core[pos])
		if first == "" || witness.CandidateID != first || witness.RemovedConstraintID != removed ||
			!slices.Equal(witness.RemainingSatisfiedConstraintIDs, want) {
			t.Fatalf("no concrete satisfying witness after removal of %q: %+v", removed, witness)
		}
	}
}

func coreColumns(t *testing.T, request Request, ids []string) []int {
	t.Helper()
	var columns []int
	last := -1
	for _, id := range ids {
		col := slices.IndexFunc(request.Constraints, func(value Constraint) bool { return value.ID == id })
		if col <= last {
			t.Fatalf("unknown, duplicate, or unsorted core IDs: %v", ids)
		}
		last = col
		columns = append(columns, col)
	}
	return columns
}

func satisfyingCandidate(request Request, columns []int, removed int) string {
	for _, row := range request.Evaluations {
		remainingKnownSatisfied := true
		for _, col := range columns {
			if col != removed && row.Results[col].Status != Satisfied {
				remainingKnownSatisfied = false
			}
		}
		if remainingKnownSatisfied {
			return row.CandidateID
		}
	}
	return ""
}

func firstBlockedCell(row Evaluation, columns []int) *Cell {
	for _, col := range columns {
		if row.Results[col].Status == Unsatisfied {
			return &row.Results[col]
		}
	}
	return nil
}
