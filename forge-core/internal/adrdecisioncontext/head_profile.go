package adrdecisioncontext

import (
	"fmt"
	"regexp"
	"unicode/utf8"
)

var headDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)
var headID = regexp.MustCompile(`^ADR-[0-9]{4}$`)

// Bound even direct callers of the data-only projector. These are structural
// checks, not proof of the supplied head, signatures, or source bytes.
func validateHeadData(head HeadObservation) error {
	if len(head.ADRID) != 8 || !headID.MatchString(head.ADRID) || head.ADRID == "ADR-0000" ||
		len(head.DocumentName) == 0 || len(head.DocumentName) > 255 || !utf8.ValidString(head.DocumentName) ||
		len(head.AcceptanceID) == 0 || len(head.AcceptanceID) > 160 || !utf8.ValidString(head.AcceptanceID) {
		return fmt.Errorf("supplied database decision identifiers are outside their profile")
	}
	for _, digest := range []string{head.StateSHA256, head.HeadSetSHA256, head.ProposalBindingSHA256, head.AcceptanceSHA256,
		head.SourceBodySHA256, head.SourcePhysicalSHA256, head.SourceSelfSHA256} {
		if len(digest) != 64 || !headDigest.MatchString(digest) {
			return fmt.Errorf("supplied database decision digest is outside its profile")
		}
	}
	if head.AcceptedAtUnixMS < 0 || head.AcceptedAtUnixMS > head.ObservedAtUnixMS ||
		(head.ExpiresAtUnixMS != nil && head.ObservedAtUnixMS >= *head.ExpiresAtUnixMS) {
		return fmt.Errorf("supplied database decision does not cover its declared observation time")
	}
	if err := validateHeadLists(head); err != nil {
		return err
	}
	narrativeSize := 0
	for _, prose := range []string{head.Context, head.Decision, head.DecisionNarrative, head.Consequences} {
		if len(prose) == 0 || len(prose) > maxDecisionContent || !utf8.ValidString(prose) {
			return fmt.Errorf("supplied database decision narrative is outside its profile")
		}
		narrativeSize += len(prose)
	}
	if narrativeSize > maxDecisionContent {
		return fmt.Errorf("supplied database decision narrative exceeds its context byte bound")
	}
	return nil
}

func validateHeadLists(head HeadObservation) error {
	if len(head.ScopeRefs) == 0 || len(head.ScopeRefs) > 64 || len(head.Alternatives) == 0 || len(head.Alternatives) > 64 {
		return fmt.Errorf("supplied database decision list is outside its profile")
	}
	for i, scope := range head.ScopeRefs {
		if !claimID.MatchString(scope) || (i > 0 && head.ScopeRefs[i-1] >= scope) {
			return fmt.Errorf("supplied database decision scope is outside its profile")
		}
	}
	for i, alt := range head.Alternatives {
		if !claimID.MatchString(alt.AlternativeID) || (i > 0 && head.Alternatives[i-1].AlternativeID >= alt.AlternativeID) ||
			(alt.Disposition != "candidate" && alt.Disposition != "rejected") ||
			len(alt.Description) == 0 || len(alt.Description) > 4096 || !utf8.ValidString(alt.Description) ||
			len(alt.Rationale) == 0 || len(alt.Rationale) > 4096 || !utf8.ValidString(alt.Rationale) {
			return fmt.Errorf("supplied database decision alternative is outside its profile")
		}
	}
	return validateCurrentDrivers(&DriverInventory{ClaimIDs: head.DecisionDriverClaimIDs})
}
