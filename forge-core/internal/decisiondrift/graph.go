package decisiondrift

import "forgeos/forge-core/internal/transitionreceiptcontract"

const (
	stateDraft       = "DRAFT"
	stateNeedsInfo   = "NEEDS_INFO"
	stateRework      = "CHANGES_REQUESTED"
	stateBlocked     = "BLOCKED"
	stateReleasing   = "RELEASING"
	stateQuarantined = "QUARANTINED"
)

type lifecycle struct {
	sha256        string
	states        map[string]bool
	edges         map[string]map[string]bool
	reworkTargets map[string]bool
	earliest      map[string]int64
}

func frozenLifecycle() (lifecycle, error) {
	wire, err := transitionreceiptcontract.TransitionVocabulary()
	if err != nil {
		return lifecycle{}, err
	}
	// This object is generated locally by the frozen ADR-0060 package, not
	// decoded from a caller-supplied graph or reconstructed from parallel rules.
	value := lifecycle{
		sha256:        wire["vocabulary_sha256"].(string),
		states:        stringSet(wire["states"].([]any)),
		edges:         make(map[string]map[string]bool),
		reworkTargets: stringSet(wire["rework_targets"].([]any)),
	}
	for _, row := range wire["edges"].([]any) {
		edge := row.(map[string]any)
		value.edges[edge["from_state"].(string)] = stringSet(edge["allowed_to_states"].([]any))
	}
	value.earliest = earliestStaticArrival(value.edges)
	return value, nil
}

// A recovery edge returns to a state already entered before suspension;
// it cannot shorten the first arrival found in the frozen static graph.
func earliestStaticArrival(edges map[string]map[string]bool) map[string]int64 {
	distances := map[string]int64{stateDraft: 0}
	queue := []string{stateDraft}
	for index := 0; index < len(queue); index++ {
		from := queue[index]
		for to := range edges[from] {
			if _, known := distances[to]; !known {
				distances[to] = distances[from] + 1
				queue = append(queue, to)
			}
		}
	}
	return distances
}

func stringSet(items []any) map[string]bool {
	result := make(map[string]bool, len(items))
	for _, value := range items {
		result[value.(string)] = true
	}
	return result
}

func (graph lifecycle) edgeBasis(from, to string, basis declaredBasis) string {
	if graph.edges[from][to] {
		return "frozen_static_edge"
	}
	if (from == stateNeedsInfo || from == stateBlocked) && basis.resumeState != nil && *basis.resumeState == to {
		return "declared_predecessor_resume_edge"
	}
	return ""
}

func (graph lifecycle) possiblePredecessor(receipt map[string]any) bool {
	transition := receipt["transition"].(map[string]any)
	from := transition["from_state"].(string)
	to := transition["to_state"].(string)
	sequence := receipt["sequence"].(int64)
	if !graph.possiblePriorEdge(from, to, sequence) {
		return false
	}
	// The frozen receipt's intrinsic validator cannot verify the inherited
	// resume of an earlier NEEDS_INFO→BLOCKED without its own predecessor.
	// Its declared resume must fit the prefix resume→NEEDS_INFO→BLOCKED.
	inheritsResume := from == stateNeedsInfo && to == stateBlocked
	if inheritsResume {
		resume := transition["resume_state"].(string)
		if !graph.edges[resume][stateNeedsInfo] || !graph.prefixFits(resume, 2, sequence) {
			return false
		}
	}
	if sequence != 2 {
		return true
	}
	// At sequence two the source is an immediate authored successor of DRAFT;
	// if suspended on the first edge, its only possible resume is DRAFT.
	if !graph.edges[stateDraft][from] {
		return false
	}
	if inheritsResume {
		return transition["resume_state"] == stateDraft
	}
	return graph.edges[from][to] || (from == stateNeedsInfo && to == stateDraft)
}

// A head basis provides one predecessor, not its complete history. The
// earliest-prefix bound excludes impossible pivots without attesting that
// the unknown history executed such a prefix.
func (graph lifecycle) possiblePriorEdge(from, to string, sequence int64) bool {
	if graph.edges[from][to] {
		return graph.prefixFits(from, 1, sequence)
	}
	switch from {
	case stateNeedsInfo:
		return graph.edges[to][stateNeedsInfo] && graph.prefixFits(to, 2, sequence)
	case stateBlocked:
		return to != stateNeedsInfo && graph.possibleBlockedResume(to, sequence)
	default:
		return false
	}
}

func (graph lifecycle) possibleBlockedResume(target string, sequence int64) bool {
	direct := graph.edges[target][stateBlocked] && graph.prefixFits(target, 2, sequence)
	inherited := graph.edges[target][stateNeedsInfo] && graph.edges[stateNeedsInfo][stateBlocked] &&
		graph.prefixFits(target, 3, sequence)
	return direct || inherited
}

func (graph lifecycle) prefixFits(firstArrival string, extra, sequence int64) bool {
	minimum, reachable := graph.earliest[firstArrival]
	return reachable && minimum+extra <= sequence
}
