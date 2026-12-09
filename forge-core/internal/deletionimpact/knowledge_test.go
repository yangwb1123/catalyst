package deletionimpact

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"forgeos/forge-core/internal/cognitiveatomcontract"
	"forgeos/forge-core/internal/governancecontract"
	"forgeos/forge-core/internal/sourceevidence"
	"forgeos/forge-core/internal/sqlitemigrationlexical"
)

func TestSourceBoundEmployeeKnowledgeReplaysWithoutGit(t *testing.T) {
	req := newKnowledgeFixture(t, employeeAssessmentRequest(t))
	t.Setenv("PATH", t.TempDir())
	t.Chdir(t.TempDir())
	if _, err := exec.LookPath("git"); err == nil {
		t.Fatal("expected no ambient Git in the test")
	}
	raw, result := requireKnowledge(t, req)
	assertKnowledgeObservation(t, req, result)
	assertKnowledgeAssumption(t, req, result.Assumption)
	checkKnowledgeDigest(t, raw, result)
	if err := ReplayKnowledgeAssessment(raw, req); err != nil {
		t.Fatalf("cold exact replay: %v", err)
	}
}

func assertKnowledgeObservation(t *testing.T, req KnowledgeRequest, result knowledgeAssessment) {
	t.Helper()
	capture, err := sourceevidence.Decode(req.Source.Index.ProjectProduction)
	if err != nil {
		t.Fatal(err)
	}
	if result.APIVersion != knowledgeAPI || result.Atomic || result.Capture != capture.Anchor() || result.Authorization != "none" ||
		!result.RequiresInvestigation || result.CurrentSchemaStatus != "unknown" || result.FreshnessStatus != "unknown" ||
		result.SystemKnowledgeStatus != "unknown" || result.TableStatus != "declared_table_observed" {
		t.Fatal("knowledge lost source-bound scope or asserted undeclared authority or real-world schema")
	}
	table := result.SelectedTable
	if table == nil || table.Name != "employee_account" || table.AssetID != employeeAssetID ||
		table.Constant != req.Source.Index.SQLiteConstant {
		t.Fatal("selected observation did not retain the captured data asset and exact table")
	}
	path, source := req.Source.Index.SQLitePath, req.Source.Index.SQLiteSource
	witness, ok := capture.Witness(path)
	if !ok || table.Source != proofForWitness(witness) || table.Source.ContentSHA256 != rawDigest(source) ||
		!matchesDataTable(nativeDataTable{Name: table.Name, NameRange: table.NameRange, SourceRange: table.SourceRange}, source) ||
		!bytes.HasPrefix(source[table.SourceRange.StartByte:table.SourceRange.EndByte], []byte("CREATE TABLE employee_account")) {
		t.Fatal("table or byte spans were not physically witnessed by the selected source file")
	}
	if result.TableComparison == nil || *result.TableComparison != (knowledgeTableComparison{
		ProposedName: "users", Status: "differs_from_selected_declaration_spelling",
	}) {
		t.Fatal("the proposed users name must differ from the exact selected declaration")
	}
}

func assertKnowledgeAssumption(t *testing.T, req KnowledgeRequest, observed knowledgeAssumption) {
	t.Helper()
	record := decodeSourceKnowledgeFixture(t, req.AssumptionJSON)
	claim := record.Claim
	if observed.ClaimType != "assumption" || observed.State != "open" || observed.ClaimRecordID != claim.Metadata.RecordID ||
		observed.ClaimSHA256 != claim.Integrity.CanonicalSHA256 || observed.Owner != claim.Spec.Owner ||
		observed.ValidationPlan.DueAtUnixMS != claim.Spec.ValidationPlan.DueAtUnixMS ||
		observed.ValidationPlan.OwnerID != observed.Owner.PrincipalID ||
		observed.ValidationPlan.Method != claim.Spec.ValidationPlan.Method || observed.ValidationPlan.ImpactIfFalse != claim.Spec.ValidationPlan.ImpactIfFalse ||
		!slices.Equal(observed.ValidationPlan.RequiredEvidenceTypes, []string{"repo_locator", "test_run"}) ||
		observed.ValidUntilUnixMS != *claim.Status.ValidUntilUnixMS || observed.ValidUntilUnixMS <= observed.ValidationPlan.DueAtUnixMS {
		t.Fatal("typed assumption lost its owner, verification, expiry, or error impact")
	}
	if observed.EvidenceStatus != "no_supporting_evidence_supplied" || observed.Currentness != "not_evaluated" ||
		observed.AuthorityRef != nil || observed.HardGateEligible || observed.InstructionAllowed || observed.Hardness != "none" ||
		observed.Proposition != (cognitiveatomcontract.Proposition{Subject: "employee-directory", Predicate: "ldap_sync", ObjectType: "boolean", ObjectValue: governancecontract.Scalar{Kind: "boolean", Boolean: true}}) {
		t.Fatal("unsupported LDAP assumption cannot meet a hard gate or act as evidence, authority, or an instruction")
	}
	atoms, err := cognitiveatomcontract.ProjectRecordSet(req.TaskID, []byte("["+string(req.AssumptionJSON)+"]"))
	if err != nil || len(atoms.Atoms) != 1 || observed.AtomSHA256 != atoms.Atoms[0].Digest() {
		t.Fatalf("assumption lost exact owner-package atom identity: %v", err)
	}
}

func TestSourceBoundEmployeeKnowledgeComparisonDoesNotSelectOrInfer(t *testing.T) {
	base := newKnowledgeFixture(t, employeeAssessmentRequest(t))
	for _, test := range []struct {
		name, proposal, tableStatus, comparison string
		omitAsset                               bool
	}{
		{"no proposal", "", "declared_table_observed", "", false},
		{"matching spelling", employeeTable, "declared_table_observed", "matches_selected_declaration_spelling", false},
		{"different spelling", "EMPLOYEE_ACCOUNT", "declared_table_observed", "differs_from_selected_declaration_spelling", false},
		{"no selected asset", "users", "asset_not_selected", "selected_declaration_not_observed", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := base
			req.ProposedTable = nil
			if test.proposal != "" {
				req.ProposedTable = &test.proposal
			}
			if test.omitAsset {
				req.Source.Asset = nil
			}
			wire, result := requireKnowledge(t, req)
			if result.TableStatus != test.tableStatus || (result.SelectedTable == nil) != test.omitAsset ||
				result.SelectedTable != nil && result.SelectedTable.Name != employeeTable || (result.TableComparison == nil) != (test.comparison == "") ||
				result.TableComparison != nil && result.TableComparison.Status != test.comparison {
				t.Fatal("proposed name changed the source selection or missing evidence was promoted")
			}
			if err := ReplayKnowledgeAssessment(wire, req); err != nil {
				t.Fatalf("exact comparison replay: %v", err)
			}
		})
	}
}

func TestSourceBoundEmployeeKnowledgeDoesNotAssertProposedTableAbsent(t *testing.T) {
	fixture, _, source := newLinkedEmployeeFixture(t)
	edited := bytes.Replace(source.Index.SQLiteSource, []byte("PRAGMA user_version = 1;"),
		[]byte("CREATE TABLE users (user_id INTEGER PRIMARY KEY);\nPRAGMA user_version = 1;"), 1)
	if bytes.Equal(edited, source.Index.SQLiteSource) {
		t.Fatal("fixture did not insert the proposed table")
	}
	fixture.write(t, source.Index.SQLitePath, edited)
	fixture.commit(t)
	source.Index.SQLiteSource = edited
	source = captureLinkedEmployee(t, fixture, source)
	declarations, err := sqlitemigrationlexical.Project(source.Index.ProjectProduction, edited, source.Index.SQLitePath, source.Index.SQLiteConstant)
	if err != nil || !bytes.Contains(declarations.JSON(), []byte(`"name":"users"`)) {
		t.Fatalf("owning projection must actually observe the other table: %v", err)
	}
	req := newKnowledgeFixture(t, source)
	wire, result := requireKnowledge(t, req)
	assertKnowledgeObservation(t, req, result)
	if bytes.Contains(wire, []byte(`"absent_from_repository"`)) || ReplayKnowledgeAssessment(wire, req) != nil {
		t.Fatal("a scoped spelling comparison leaked into an absence claim or could not be replayed")
	}
}

func newKnowledgeFixture(t *testing.T, source Request) KnowledgeRequest {
	t.Helper()
	old, assessment := requireEmployeeAssessment(t, source)
	evidence := employeeClaimAssessmentEvidence(t, source, assessment, old)
	claim := newEmployeeLDAPAssumption(*evidence.Header())
	proposed := "users"
	return KnowledgeRequest{
		Source: source, AssumptionJSON: sealEmployeeClaimFixture(t, claim), ProposedTable: &proposed, TaskID: "employee-fact-assumption-review",
	}
}

func requireKnowledge(t *testing.T, req KnowledgeRequest) ([]byte, knowledgeAssessment) {
	t.Helper()
	var result knowledgeAssessment
	raw, err := BuildKnowledgeAssessment(req)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	return raw, result
}

func decodeSourceKnowledgeFixture(t *testing.T, raw []byte) *governancecontract.Record {
	t.Helper()
	record, err := governancecontract.DecodeRecord(raw)
	if err != nil || record.Claim == nil {
		t.Fatalf("not the exact test claim: %v", err)
	}
	return record
}

func checkKnowledgeDigest(t *testing.T, wire []byte, v knowledgeAssessment) {
	t.Helper()
	seal := v.ReportSHA256
	blank := []byte(`"report_sha256":""`)
	filled := []byte(`"report_sha256":"` + seal + `"`)
	preimage := bytes.Replace(wire, filled, blank, 1)
	if !validDigest(seal) || bytes.Equal(preimage, wire) || strings.Count(string(wire), string(filled)) != 1 ||
		domainDigest("forgeos.governance.source-bound-employee-knowledge-assessment.v1\x00", preimage) != seal {
		t.Fatal("knowledge report lacks its separate exact domain seal")
	}
}
