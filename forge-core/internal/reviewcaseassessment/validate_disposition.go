package reviewcaseassessment

import "fmt"

func validateDispositions(closures []Closure, waivers []Waiver) error {
	for i, closure := range closures {
		if !validDisposition(closure.FindingID, closure.FindingSHA256, closure.ReviewerID,
			closure.ReviewedAtUnixMS, closure.ExpiresAtUnixMS) || !validRefs(closure.EvidenceRefs, 1) ||
			(i > 0 && closures[i-1].FindingID >= closure.FindingID) {
			return fmt.Errorf("declared closures must name an exact ordered finding, reviewer, window and evidence")
		}
	}
	for i, waiver := range waivers {
		if !validDisposition(waiver.FindingID, waiver.FindingSHA256, waiver.ApproverID,
			waiver.IssuedAtUnixMS, waiver.ExpiresAtUnixMS) ||
			!validID(waiver.AuthorityDomain) || !validID(waiver.RiskAcceptanceRef) ||
			!validSHA(waiver.ApprovalRecordSHA256) || !validRefs(waiver.CompensatingControls, 1) ||
			(i > 0 && waivers[i-1].FindingID >= waiver.FindingID) {
			return fmt.Errorf("declared waiver must name an exact ordered finding, approval, authority domain, window and compensating controls")
		}
	}
	return nil
}

func validDisposition(id, digest, actor string, issued, expires int64) bool {
	return validID(id) && validSHA(digest) && validID(actor) && validMillis(issued) && validMillis(expires) && issued < expires
}
