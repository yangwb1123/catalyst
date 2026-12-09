package assessmentinput

import (
	"fmt"

	"forgeos/forge-core/internal/materiality"
)

// ParticipantInput declares references, not authenticated principals or roles.
// A lower minimum never establishes that independent review is unnecessary.
type ParticipantInput struct {
	DeclaredMinimum      string
	AssessorRef          string
	PrincipalDesignerRef string
}

type participantEvidence struct {
	AssessorRef             string `json:"assessor_ref"`
	AuthenticationStatus    string `json:"authentication_status"`
	DeclaredMinimum         string `json:"declared_minimum"`
	IndependenceRequirement string `json:"independence_requirement"`
	IndependenceStatus      string `json:"independence_status"`
	PrincipalDesignerRef    string `json:"principal_designer_ref"`
}

func projectParticipants(input ParticipantInput) (participantEvidence, error) {
	minimum, err := materiality.Normalize(input.DeclaredMinimum)
	if err != nil {
		return participantEvidence{}, err
	}
	if input.AssessorRef != "" && !validLabel(input.AssessorRef) ||
		input.PrincipalDesignerRef != "" && !validLabel(input.PrincipalDesignerRef) {
		return participantEvidence{}, fmt.Errorf("participant references must be bounded declaration identifiers")
	}
	result := participantEvidence{
		AssessorRef: input.AssessorRef, AuthenticationStatus: "not_evaluated",
		DeclaredMinimum: minimum, IndependenceRequirement: "undetermined",
		IndependenceStatus: "unverified", PrincipalDesignerRef: input.PrincipalDesignerRef,
	}
	if materiality.RequiresStrictReview(minimum) {
		result.IndependenceRequirement = "required_by_declared_floor"
	}
	if input.AssessorRef != "" && input.AssessorRef == input.PrincipalDesignerRef {
		result.IndependenceStatus = "declared_identity_conflict"
	}
	return result, nil
}
