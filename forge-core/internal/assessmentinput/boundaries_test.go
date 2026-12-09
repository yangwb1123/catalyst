package assessmentinput

import (
	"strings"
	"testing"

	"forgeos/forge-core/internal/projectsnapshot"
	"forgeos/forge-core/internal/sourcealignedindex"
)

func TestParticipantReferencesNeverAttestIndependence(t *testing.T) {
	cases := []struct {
		name, minimum, assessor, designer string
		wantRequirement, wantIndependence string
	}{
		{"unknown floor", "", "", "", "undetermined", "unverified"},
		{"local floor cannot clear strict review", "L1", "assessor", "designer", "undetermined", "unverified"},
		{"missing identity at strict floor", "L3", "", "principal", "required_by_declared_floor", "unverified"},
		{"matching identity at strict floor", "L4", "same", "same", "required_by_declared_floor", "declared_identity_conflict"},
		{"distinct IDs not proof of two people", "L4", "person:a", "person:b", "required_by_declared_floor", "unverified"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			found, err := projectParticipants(ParticipantInput{
				DeclaredMinimum: c.minimum, AssessorRef: c.assessor, PrincipalDesignerRef: c.designer,
			})
			if err != nil || found.IndependenceStatus != c.wantIndependence ||
				found.IndependenceRequirement != c.wantRequirement || found.AuthenticationStatus != "not_evaluated" {
				t.Fatalf("independence declarations were cleared or conflict was lost: %+v, %v", found, err)
			}
		})
	}
	for _, input := range []ParticipantInput{
		{DeclaredMinimum: "unconfigured"},
		{AssessorRef: "invalid\x00identity"},
		{PrincipalDesignerRef: strings.Repeat("a", 161)},
	} {
		if _, err := projectParticipants(input); err == nil {
			t.Fatal("invalid reference or materiality level accepted")
		}
	}
}

func TestGraphUnknownDiffersFromCallerConstructedZero(t *testing.T) {
	none, err := projectGraph(nil, projectsnapshot.Envelope{})
	if err != nil || none.Status != "not_observed" || none.FreshnessStatus != "unknown" ||
		none.SystemKnowledgeStatus != "unknown" || none.ArtifactSHA256 != "" || none.IndexSHA256 != "" {
		t.Fatal("absent graph was promoted to evidence")
	}
	if _, err := projectGraph(&sourcealignedindex.ExtendedProjection{}, projectsnapshot.Envelope{}); err == nil {
		t.Fatal("caller-constructed zero projection accepted")
	}
}
