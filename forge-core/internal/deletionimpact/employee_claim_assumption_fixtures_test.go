package deletionimpact

import (
	"bytes"
	"slices"
	"testing"
	"time"

	"forgeos/forge-core/internal/artifact"
	"forgeos/forge-core/internal/artifactevidencecontract"
	"forgeos/forge-core/internal/gopackagedependencyobservationproducer"
	"forgeos/forge-core/internal/governancecontract"
)

func employeeClaimAssessmentEvidence(t *testing.T, req Request, assessment employeeAssessmentTestWire, report []byte) *governancecontract.Record {
	t.Helper()
	production, err := gopackagedependencyobservationproducer.DecodeProduction(req.Index.GoProduction)
	if err != nil {
		t.Fatal(err)
	}
	observation := production.Package().GraphObservation
	digest := rawDigest(report)
	// The declaration names a synthetic, in-memory artifact. The caller has
	// already replayed its bytes; Adapt does not open the path or attest truth.
	input := artifactevidencecontract.Request{
		APIVersion: artifactevidencecontract.APIVersion, Canonicalization: artifactevidencecontract.Canonicalization,
		Artifact: artifact.Record{
			Format: artifact.FormatV1, RunID: assessment.Capture.RunID, Workflow: "synthetic-employee-knowledge",
			Phase: "fixture", Agent: "synthetic-test", Model: "none", Path: "synthetic/employee-assessment.json",
			SHA256: digest, Size: int64(len(report)), CreatedAt: time.UnixMilli(observation.ObservedAtUnixMS).UTC().Format(time.RFC3339Nano),
			PromptSHA256: rawDigest([]byte("synthetic test; no model invocation")),
		},
		Binding: artifactevidencecontract.Binding{
			AggregateID: "employee-account-assessment", ContextSHA256: assessment.Capture.EnvelopeSHA256,
			PolicySHA256: rawDigest([]byte("synthetic test; shadow only")), ProjectID: assessment.Capture.ProjectID,
			Scope: "fixture/employee-account", Sensitivity: "internal", Sequence: 1,
			SourceRevision: observation.Source.SourceRevision, SourceTreeSHA256: observation.Source.SourceTreeSHA256,
			Subjects: []string{employeeAssetID}, SupersedesRecordIDs: []string{},
		},
	}
	adaptation, err := artifactevidencecontract.Adapt(input)
	if err != nil {
		t.Fatal(err)
	}
	if err := artifactevidencecontract.CompareEvidence(adaptation.RequestJSON(), adaptation.EvidenceJSON()); err != nil {
		t.Fatalf("employee artifact shadow replay: %v", err)
	}
	spec := adaptation.Evidence.Evidence.Spec
	if adaptation.Result != artifactevidencecontract.AdaptedShadow || !slices.Equal(spec.Subjects, []string{employeeAssetID}) ||
		spec.ArtifactSHA256 == nil || *spec.ArtifactSHA256 != digest || spec.Locator.ContentSHA256 != digest ||
		digest == assessment.ReportSHA256 || spec.SourceTrust != "observed" || spec.ContentRole != "untrusted_data" {
		t.Fatal("employee assessment evidence lost its exact artifact binding or promoted its authority")
	}
	return adaptation.Evidence
}

func newEmployeeLDAPAssumption(metadata governancecontract.Metadata) governancecontract.KnowledgeClaim {
	const owner = "synthetic-directory-reviewer"
	const day = int64(24 * time.Hour / time.Millisecond)
	due, expiry, confidence := metadata.CreatedAtUnixMS+day, metadata.CreatedAtUnixMS+2*day, int64(250_000)
	metadata.AggregateID, metadata.RecordID, metadata.Scope = "ldap-assumption", "ldap-assumption", "fixture/employee-directory"
	metadata.CreatedBy = governancecontract.Principal{
		AuthorityDomain: "shadow", PrincipalID: "synthetic-test-author", PrincipalType: "tool",
		Role: "fixture-author", RunID: metadata.CreatedBy.RunID,
	}
	return governancecontract.KnowledgeClaim{
		APIVersion: governancecontract.APIVersion, Kind: governancecontract.ClaimKind,
		Integrity: governancecontract.Integrity{Canonicalization: governancecontract.Canonicalization},
		Metadata:  metadata,
		Spec: governancecontract.ClaimSpec{
			ClaimType: "assumption", ConfidenceMicros: &confidence,
			ContradictingEvidenceRecordIDs: []string{}, DerivedFromClaimRecordIDs: []string{},
			ObjectType: "boolean", ObjectValue: governancecontract.Scalar{Kind: "boolean", Boolean: true},
			Owner:     governancecontract.ClaimOwner{PrincipalID: owner, PrincipalType: "human"},
			Predicate: "ldap_sync", Subject: "employee-directory",
			Reasoning:                   "The selected employee assessment supplies no observation of LDAP synchronization.",
			SupportingEvidenceRecordIDs: []string{},
			ValidationPlan: &governancecontract.ValidationPlan{
				DueAtUnixMS: due, OwnerID: owner, RequiredEvidenceTypes: []string{"repo_locator", "test_run"},
				Method:        "Locate a declared directory integration and verify synchronization in an isolated test fixture.",
				ImpactIfFalse: "Do not depend on LDAP reconciliation for employee access or release eligibility.",
			},
		},
		Status: governancecontract.Status{
			ReasonCodes: []string{"ldap_evidence_unobserved"}, State: "open",
			ValidFromUnixMS: metadata.CreatedAtUnixMS, ValidUntilUnixMS: &expiry,
		},
	}
}

func employeeLDAPFactCandidate(claim governancecontract.KnowledgeClaim) governancecontract.KnowledgeClaim {
	claim.Metadata.AggregateID, claim.Metadata.RecordID = "ldap-fact-candidate", "ldap-fact-candidate"
	claim.Spec.ClaimType, claim.Status.State = "fact", "candidate"
	claim.Spec.ConfidenceMicros, claim.Spec.ValidationPlan = nil, nil
	return claim
}

func decodeEmployeeClaim(t *testing.T, claim governancecontract.KnowledgeClaim) *governancecontract.Record {
	t.Helper()
	wire := sealEmployeeClaimFixture(t, claim)
	result, err := governancecontract.DecodeRecord(wire)
	if err != nil || result.Claim == nil || !bytes.Equal(result.RecordJSON(), wire) {
		t.Fatalf("decode exact canonical fixture claim: %v", err)
	}
	return result
}

// Build only local fixture preimages to exercise the production's strict
// decoder. The digest is not a signature or a claim authoring API.
func sealEmployeeClaimFixture(t *testing.T, claim governancecontract.KnowledgeClaim) []byte {
	t.Helper()
	claim.Integrity.CanonicalSHA256 = ""
	claim.Integrity.CanonicalSHA256 = domainDigest("forgeos.governance.knowledge-claim.v1\x00", encodeEmployeeClaimFixture(t, claim))
	return encodeEmployeeClaimFixture(t, claim)
}

func encodeEmployeeClaimFixture(t *testing.T, value any) []byte {
	t.Helper()
	wire, err := encodeCanonicalWithin(value, maxAssessmentWireBytes)
	if err != nil {
		t.Fatal(err)
	}
	return wire
}
