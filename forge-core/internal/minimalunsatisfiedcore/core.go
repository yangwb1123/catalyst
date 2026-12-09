package minimalunsatisfiedcore

import "fmt"

const (
	statusUnknown  = "unknown_evaluation_present"
	statusFeasible = "satisfying_candidate_in_supplied_matrix"
	statusConflict = "inclusion_minimal_conflict_in_supplied_matrix"
)

func evaluateMatrix(request Request, value *assessment) error {
	counts := matrixCounts(request.Evaluations, value)
	if len(value.UnknownCells) != 0 {
		value.EvaluationStatus = statusUnknown
		return nil
	}
	for i, count := range counts {
		if count == 0 {
			witness := request.Candidates[i].ID
			value.EvaluationStatus = statusFeasible
			value.SatisfyingCandidateID = &witness
			return nil
		}
	}
	columns := shrinkCore(request.Evaluations, len(request.Constraints), counts)
	value.EvaluationStatus = statusConflict
	return bindCoreWitnesses(request, columns, counts, value)
}

func matrixCounts(rows []Evaluation, value *assessment) []int {
	counts := make([]int, len(rows))
	for i, row := range rows {
		for _, cell := range row.Results {
			switch cell.Status {
			case Unknown:
				value.UnknownCells = append(value.UnknownCells, cellCoordinate{row.CandidateID, cell.ConstraintID})
			case Unsatisfied:
				counts[i]++
			}
		}
	}
	return counts
}

// Delete from greatest to least ID, retaining a column if it is the last
// denial for any candidate. Denial counts only decrease so its witness remains
// a witness. With a fully known matrix this yields an inclusion-minimal core.
func shrinkCore(rows []Evaluation, width int, counts []int) []bool {
	active := make([]bool, width)
	for col := width - 1; col >= 0; col-- {
		if onlyDenialWitness(rows, counts, col) >= 0 {
			active[col] = true
			continue
		}
		for i, row := range rows {
			if row.Results[col].Status == Unsatisfied {
				counts[i]--
			}
		}
	}
	return active
}

func onlyDenialWitness(rows []Evaluation, counts []int, column int) int {
	for i, row := range rows {
		if counts[i] == 1 && row.Results[column].Status == Unsatisfied {
			return i
		}
	}
	return -1
}

func bindCoreWitnesses(request Request, active []bool, counts []int, value *assessment) error {
	for i, selected := range active {
		if selected {
			value.CoreConstraintIDs = append(value.CoreConstraintIDs, request.Constraints[i].ID)
		}
	}
	for _, row := range request.Evaluations {
		witness, ok := firstDenialWitness(row, active)
		if !ok {
			return fmt.Errorf("minimal core invariant violated: missing blocking witness")
		}
		value.BlockingWitnesses = append(value.BlockingWitnesses, witness)
	}
	for i, selected := range active {
		if !selected {
			continue
		}
		witness := onlyDenialWitness(request.Evaluations, counts, i)
		if witness < 0 {
			return fmt.Errorf("minimal core invariant violated: missing single-removal witness")
		}
		value.RemovalWitnesses = append(value.RemovalWitnesses,
			makeRemovalWitness(value.CoreConstraintIDs, request.Constraints[i].ID, request.Candidates[witness].ID))
	}
	return nil
}

func firstDenialWitness(row Evaluation, active []bool) (blockingWitness, bool) {
	for j, cell := range row.Results {
		if active[j] && cell.Status == Unsatisfied {
			return blockingWitness{row.CandidateID, cell.ConstraintID, *cell.EvidenceSHA256}, true
		}
	}
	return blockingWitness{}, false
}

func makeRemovalWitness(core []string, removed, candidate string) removalWitness {
	row := removalWitness{CandidateID: candidate, RemovedConstraintID: removed,
		RemainingSatisfiedConstraintIDs: make([]string, 0, len(core)-1)}
	for _, id := range core {
		if id != removed {
			row.RemainingSatisfiedConstraintIDs = append(row.RemainingSatisfiedConstraintIDs, id)
		}
	}
	return row
}
