package deletionimpact

import (
	"bytes"
	"encoding/json"
	"runtime"
	"slices"
	"strings"
	"testing"

	"forgeos/forge-core/internal/governancecontract"
)

func TestEmployeeKnowledgeSeparatesCapturedTableAndLDAPAssumption(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("native ADR-0070 source capture requires Linux")
	}
	fixture, _, request := newLinkedEmployeeFixture(t)
	declaration := linkedEmployeeAssociation(t, request, traceLinkedEmployee(t, request).Direct)
	fixture.write(t, linkedEmployeeJoin, declaration)
	fixture.commit(t)
	request = captureLinkedEmployee(t, fixture, request)
	request.Association = &FileInput{Path: linkedEmployeeJoin, Source: declaration}

	t.Setenv("PATH", t.TempDir())
	t.Chdir(t.TempDir())
	wire, assessment := requireEmployeeAssessment(t, request)
	if err := ReplayAssessment(wire, request); err != nil {
		t.Fatalf("cold replay of captured employee fixture: %v", err)
	}
	evidence := employeeClaimAssessmentEvidence(t, request, assessment, wire)
	t.Run("captured_table_name_is_not_users", func(t *testing.T) {
		assertCapturedEmployeeTableName(t, request, wire, assessment)
	})
	t.Run("unobserved_ldap_stays_open_assumption", func(t *testing.T) {
		assertEmployeeLDAPAssumption(t, evidence)
	})
}

func assertCapturedEmployeeTableName(t *testing.T, req Request, wire []byte, assessment employeeAssessmentTestWire) {
	t.Helper()
	data, impact := compareEmployeeAssessmentOwners(t, req, assessment)
	if data.Migration == nil || data.Migration.Table == nil || impact.Link == nil {
		t.Fatal("employee assessment is missing the selected table or associated router")
	}
	source, table := req.Index.SQLiteSource, data.Migration.Table
	name := table.NameRange
	if name.StartByte < 0 || name.EndByte <= name.StartByte || name.EndByte > len(source) ||
		string(source[name.StartByte:name.EndByte]) != "employee_account" || table.Name != "employee_account" ||
		impact.Link.Table.Name.Start != name.StartByte || impact.Link.Table.Name.End != name.EndByte ||
		impact.Link.Table.SQLite.Table != table.Name {
		t.Fatal("the selected name is not the exact employee_account declaration in captured source")
	}
	forged := forgedUsersAssessment(t, wire)
	if bytes.Equal(wire, forged) || bytes.Contains(forged, []byte(`"table":"employee_account"`)) ||
		!bytes.Contains(forged, []byte(`"table":"users"`)) {
		t.Fatal("counterexample must actually substitute the table throughout the assessment")
	}
	if err := ReplayAssessment(forged, req); err == nil || !strings.Contains(err.Error(), "not the exact input reconstruction") {
		t.Fatalf("resealed users substitution must fail against the original capture: %v", err)
	}
}

func assertEmployeeLDAPAssumption(t *testing.T, employeeEvidence *governancecontract.Record) {
	t.Helper()
	claim := newEmployeeLDAPAssumption(*employeeEvidence.Header())
	assumption := decodeEmployeeClaim(t, claim)
	if err := governancecontract.ValidateRecordSet([]*governancecontract.Record{employeeEvidence, assumption}); err != nil {
		t.Fatalf("employee source evidence and independent LDAP assumption should coexist: %v", err)
	}
	spec, status := assumption.Claim.Spec, assumption.Claim.Status
	if spec.ClaimType != "assumption" || status.State != "open" || spec.Subject != "employee-directory" ||
		spec.Predicate != "ldap_sync" || spec.ObjectValue != (governancecontract.Scalar{Kind: "boolean", Boolean: true}) ||
		len(spec.SupportingEvidenceRecordIDs)+len(spec.ContradictingEvidenceRecordIDs)+len(spec.DerivedFromClaimRecordIDs) != 0 ||
		spec.DecisionAuthority != nil || spec.Owner.PrincipalID == "" || spec.ValidationPlan == nil ||
		spec.ValidationPlan.OwnerID != spec.Owner.PrincipalID || spec.ValidationPlan.Method == "" ||
		spec.ValidationPlan.ImpactIfFalse == "" || spec.ValidationPlan.DueAtUnixMS <= assumption.Claim.Metadata.CreatedAtUnixMS ||
		status.ValidUntilUnixMS == nil || *status.ValidUntilUnixMS <= spec.ValidationPlan.DueAtUnixMS ||
		!slices.Equal(spec.ValidationPlan.RequiredEvidenceTypes, []string{"repo_locator", "test_run"}) {
		t.Fatal("LDAP must be an unsupported open assumption with a responsible owner, bounded plan and impact")
	}
	assertEmployeeClaimPromotionsRejected(t, claim)
	assertEmployeeEvidenceNotSubstitutable(t, claim, employeeEvidence, assumption)
}

func assertEmployeeClaimPromotionsRejected(t *testing.T, claim governancecontract.KnowledgeClaim) {
	t.Helper()
	for _, test := range []struct {
		name, want string
		mutate     func(*governancecontract.KnowledgeClaim)
	}{
		{"no_validation_plan", "validation_plan presence", func(c *governancecontract.KnowledgeClaim) { c.Spec.ValidationPlan = nil }},
		{"validated_assumption", "requires unavailable authority", func(c *governancecontract.KnowledgeClaim) { c.Status.State = "validated" }},
		{"candidate_fact_without_evidence", "fact claim requires supporting evidence", func(c *governancecontract.KnowledgeClaim) { *c = employeeLDAPFactCandidate(*c) }},
		{"confirmed_fact", "requires unavailable authority", func(c *governancecontract.KnowledgeClaim) {
			*c = employeeLDAPFactCandidate(*c)
			c.Status.State = "confirmed"
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			forged := claim
			test.mutate(&forged)
			if record, err := governancecontract.DecodeRecord(sealEmployeeClaimFixture(t, forged)); record != nil || err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("promotion unexpectedly admitted or rejected at the wrong boundary: %v", err)
			}
		})
	}
}

func assertEmployeeEvidenceNotSubstitutable(t *testing.T, claim governancecontract.KnowledgeClaim, employeeEvidence, assumption *governancecontract.Record) {
	t.Helper()
	fact := employeeLDAPFactCandidate(claim)
	fact.Spec.SupportingEvidenceRecordIDs = []string{employeeEvidence.Header().RecordID}
	if err := governancecontract.ValidateRecordSet([]*governancecontract.Record{employeeEvidence, decodeEmployeeClaim(t, fact)}); err == nil || !strings.Contains(err.Error(), `does not contain claim subject "employee-directory"`) {
		t.Fatalf("employee table evidence must not support the LDAP claim: %v", err)
	}

	// This checks the existing evidence-slot type boundary, not a gate verdict.
	// Governance validation cannot certify a gate or issue a verification receipt.
	fact.Spec.SupportingEvidenceRecordIDs = []string{assumption.Header().RecordID}
	if err := governancecontract.ValidateRecordSet([]*governancecontract.Record{assumption, decodeEmployeeClaim(t, fact)}); err == nil || !strings.Contains(err.Error(), `references missing EvidenceRecord`) {
		t.Fatalf("an open LDAP assumption must not occupy a typed evidence slot: %v", err)
	}
}

func forgedUsersAssessment(t *testing.T, wire []byte) []byte {
	t.Helper()
	var assessment deletionAssessment
	var data nativeDataPreview
	var filter assessmentNativeFilter
	var impact report
	decodeEmployeeFixtureJSON(t, wire, &assessment)
	decodeEmployeeFixtureJSON(t, assessment.DataLifecycle, &data)
	decodeEmployeeFixtureJSON(t, assessment.QueryFilter, &filter)
	decodeEmployeeFixtureJSON(t, assessment.DeleteDataImpact, &impact)
	if data.Asset == nil || data.Migration == nil || data.Migration.Table == nil || impact.Link == nil {
		t.Fatal("counterexample requires all selected employee reports")
	}
	data.Asset.Migration.Table, data.Migration.Table.Name = "users", "users"
	data.ReportSHA256 = ""
	data.ReportSHA256 = domainDigest(nativeDataDomain, encodeEmployeeClaimFixture(t, data))
	assessment.DataLifecycle = encodeEmployeeClaimFixture(t, data)

	filter.Table, filter.ReportSHA256 = "users", ""
	filter.ReportSHA256 = domainDigest(assessmentFilterDomain, encodeEmployeeClaimFixture(t, filter))
	assessment.QueryFilter = encodeEmployeeClaimFixture(t, filter)

	impact.Link.Table.SQLite.Table = "users"
	impact.Data = artifactIdentity{ArtifactSHA256: rawDigest(assessment.DataLifecycle), ReportSHA256: data.ReportSHA256}
	var err error
	if assessment.DeleteDataImpact, err = sealReport(impact); err != nil {
		t.Fatal(err)
	}
	forged, err := sealAssessment(assessment)
	if err != nil {
		t.Fatal(err)
	}
	decodeEmployeeFixtureJSON(t, forged, &assessment)
	assertEmployeeAssessmentSeal(t, forged, assessment.ReportSHA256)
	return forged
}

func decodeEmployeeFixtureJSON(t *testing.T, wire []byte, target any) {
	t.Helper()
	if err := json.Unmarshal(wire, target); err != nil {
		t.Fatal(err)
	}
}
