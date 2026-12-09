package reviewcaseassessment

import "slices"

type dispositionIndex struct {
	closures map[string]Closure
	waivers  map[string]Waiver
}

func indexDispositions(value Case) dispositionIndex {
	out := dispositionIndex{
		closures: make(map[string]Closure, len(value.Closures)),
		waivers:  make(map[string]Waiver, len(value.Waivers)),
	}
	for _, closure := range value.Closures {
		out.closures[closure.FindingID] = closure
	}
	for _, waiver := range value.Waivers {
		out.waivers[waiver.FindingID] = waiver
	}
	return out
}

func applyDeclaredDisposition(row *findingResult, value Case, reporter string, index dispositionIndex) {
	if closure, exists := index.closures[row.FindingID]; exists {
		row.ClosureStatus = declaredDispositionStatus(row.FindingSHA256, closure.FindingSHA256, value, reporter,
			closure.ReviewerID, closure.ReviewedAtUnixMS, closure.ExpiresAtUnixMS)
		delete(index.closures, row.FindingID)
	}
	if waiver, exists := index.waivers[row.FindingID]; exists {
		row.WaiverStatus = declaredDispositionStatus(row.FindingSHA256, waiver.FindingSHA256, value, reporter,
			waiver.ApproverID, waiver.IssuedAtUnixMS, waiver.ExpiresAtUnixMS)
		delete(index.waivers, row.FindingID)
	}
}

func declaredDispositionStatus(expected, bound string, value Case, reporter, actor string, issued, expires int64) string {
	switch {
	case bound != expected:
		return "finding_binding_mismatch"
	case actor == reporter || slices.Contains(value.ImplementerIDs, actor):
		return "reporter_or_implementer_disallowed"
	case value.EvaluatedAtUnixMS < issued || value.EvaluatedAtUnixMS >= expires:
		return "outside_declared_validity"
	default:
		return "declared_only_authority_unverified"
	}
}
