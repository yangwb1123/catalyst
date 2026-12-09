package deletionimpact

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os/exec"
	"testing"

	"forgeos/forge-core/internal/datalifecycleplan"
	"forgeos/forge-core/internal/sourceevidence"
	"forgeos/forge-core/internal/sqlitemigrationlexical"
)

type employeeAssessmentTestWire struct {
	APIVersion            string                `json:"api_version"`
	Atomic                bool                  `json:"atomic"`
	Authorization         string                `json:"authorization"`
	Capture               sourceevidence.Anchor `json:"capture"`
	Data                  json.RawMessage       `json:"data_lifecycle"`
	Delete                json.RawMessage       `json:"delete_data_impact"`
	Freshness             string                `json:"freshness_status"`
	Filter                json.RawMessage       `json:"query_filter"`
	ReportSHA256          string                `json:"report_sha256"`
	RequiresInvestigation bool                  `json:"requires_investigation"`
	SystemImpact          string                `json:"system_impact_status"`
}

type employeeAssessmentFilterTestWire struct {
	APIVersion       string          `json:"api_version"`
	Authorization    string          `json:"authorization"`
	CurrentSchema    string          `json:"current_schema_status"`
	DefaultCoverage  string          `json:"default_query_coverage"`
	MigrationRun     string          `json:"migration_execution_status"`
	QueryExecution   string          `json:"query_execution_status"`
	SelectedStrategy json.RawMessage `json:"selected_strategy"`
	Status           string          `json:"status"`
	Table            string          `json:"table"`
	Queries          []struct {
		Predicate struct {
			Column struct {
				Name string `json:"name"`
			} `json:"column"`
			Operator string `json:"operator"`
		} `json:"predicate"`
		Projected struct {
			Name string `json:"name"`
		} `json:"projected_column"`
		Source byteRange `json:"source_range"`
	} `json:"queries"`
}

func TestEmployeeAssessmentReplaysIndependentNativeEvidence(t *testing.T) {
	request := employeeAssessmentRequest(t)
	// The genuine Git captures have finished. Report construction and replay
	// must not depend on Git availability or the caller's working tree.
	t.Setenv("PATH", t.TempDir())
	t.Chdir(t.TempDir())
	if git, err := exec.LookPath("git"); err == nil {
		t.Fatalf("unexpected Git on isolated PATH: %s", git)
	}
	wire, assessment := requireEmployeeAssessment(t, request)
	data, impact := compareEmployeeAssessmentOwners(t, request, assessment)
	if impact.Status != "declared_cross_surface_path_observed" || impact.Link == nil ||
		len(impact.Link.Tests) != 1 {
		t.Fatal("the composed report lost the exact declared route linkage and lexical test reference")
	}
	assertEmployeeKnowledgeLimits(t, impact)
	assertEmployeeAssessmentData(t, data)
	assertEmployeeAssessmentFilter(t, request, assessment.Filter)
	assertEmployeeAssessmentSeal(t, wire, assessment.ReportSHA256)
	if err := ReplayAssessment(wire, request); err != nil {
		t.Fatalf("cold exact assessment replay without Git: %v", err)
	}
	assertEmployeeAssessmentRejectsPromotions(t, request, wire)
}

func TestEmployeeAssessmentDoesNotInferMissingSelections(t *testing.T) {
	request := employeeAssessmentRequest(t)
	full, _ := requireEmployeeAssessment(t, request)
	t.Run("no selected association", func(t *testing.T) {
		missing := request
		missing.Association = nil
		wire, assessment := requireEmployeeAssessment(t, missing)
		_, impact := compareEmployeeAssessmentOwners(t, missing, assessment)
		assertEmployeeUnknown(t, impact, "explicit_delete_data_association_not_selected")
		assertEmployeeAssessmentFilter(t, missing, assessment.Filter)
		if ReplayAssessment(wire, missing) != nil || ReplayAssessment(full, missing) == nil {
			t.Fatal("assessment replay ignored association selection")
		}
	})
	t.Run("no selected asset", func(t *testing.T) {
		missing := request
		missing.Asset = nil
		wire, assessment := requireEmployeeAssessment(t, missing)
		data, impact := compareEmployeeAssessmentOwners(t, missing, assessment)
		assertEmployeeUnknown(t, impact, "declared_data_target_not_observed")
		if string(assessment.Filter) != "null" || data.Asset != nil || data.Migration == nil ||
			data.Migration.Status != "asset_not_selected" || data.Migration.Table != nil {
			t.Fatal("assessment inferred a selected table/filter from unselected data")
		}
		if ReplayAssessment(wire, missing) != nil || ReplayAssessment(full, missing) == nil {
			t.Fatal("assessment replay ignored asset selection")
		}
	})
}

func employeeAssessmentRequest(t *testing.T) Request {
	t.Helper()
	fixture := newEmployeeGitFixture(t)
	direct := fixture.witness(t)
	_, req := fixture.withAssociation(t, fixture.declaration(t, direct, employeeTable))
	return req
}

func requireEmployeeAssessment(t *testing.T, req Request) ([]byte, employeeAssessmentTestWire) {
	t.Helper()
	wire, err := BuildAssessment(req)
	if err != nil {
		t.Fatal(err)
	}
	var assessment employeeAssessmentTestWire
	if err := json.Unmarshal(wire, &assessment); err != nil {
		t.Fatal(err)
	}
	capture, err := sourceevidence.Decode(req.Index.ProjectProduction)
	if err != nil {
		t.Fatal(err)
	}
	if assessment.APIVersion != "forgeos.governance.source-bound-delete-assessment/v1" ||
		assessment.Capture != capture.Anchor() || assessment.Atomic || assessment.Authorization != "none" ||
		assessment.Freshness != "unknown" || assessment.SystemImpact != "unknown" || !assessment.RequiresInvestigation {
		t.Fatal("assessment detached from its capture or promoted knowledge, impact, or authority")
	}
	return wire, assessment
}

func compareEmployeeAssessmentOwners(t *testing.T, req Request, assessment employeeAssessmentTestWire) (nativeDataPreview, employeeReport) {
	t.Helper()
	old, impact := buildEmployeeReport(t, req)
	if !bytes.Equal(old, assessment.Delete) || impact.Capture.EnvelopeSHA256 != assessment.Capture.EnvelopeSHA256 {
		t.Fatal("assessment changed the old delete/data report or its capture")
	}
	selected := datalifecycleplan.MigrationInput{
		Path: req.Index.SQLitePath, Constant: req.Index.SQLiteConstant, Source: req.Index.SQLiteSource,
	}
	native, err := datalifecycleplan.Build(datalifecycleplan.Request{
		ProjectProduction: req.Index.ProjectProduction, Asset: req.Asset, Migration: &selected,
	})
	if err != nil || !bytes.Equal(native, assessment.Data) {
		t.Fatalf("assessment did not retain byte-exact native lifecycle output: %v", err)
	}
	var data nativeDataPreview
	if err := json.Unmarshal(assessment.Data, &data); err != nil {
		t.Fatal(err)
	}
	if data.Capture != assessment.Capture {
		t.Fatal("nested lifecycle report used a different capture")
	}
	return data, impact
}

func assertEmployeeAssessmentData(t *testing.T, data nativeDataPreview) {
	t.Helper()
	if data.Asset == nil || data.Asset.AssetID != employeeAssetID || data.Asset.ClassificationStatus != "declared_only" ||
		data.Migration == nil || data.Migration.Table == nil || data.Migration.Table.Name != employeeTable ||
		data.Migration.Status != "declared_table_observed" {
		t.Fatal("assessment lost the exact declared employee asset and table")
	}
	hasWorkEmail := false
	for _, column := range data.Migration.Columns {
		if column.Name == "work_email" && column.Classification == "personal_data" {
			hasWorkEmail = true
		}
	}
	if !hasWorkEmail || data.PIIStatus != "not_verified" || data.Atomic || data.Authorization != "none" ||
		data.MigrationExecutionStatus != "not_observed" || data.SystemKnowledgeStatus != "unknown" ||
		data.ImpactStatus != "unknown" || data.SelectedAlternative != nil || !data.RequiresInvestigation {
		t.Fatal("lifecycle declaration became runtime, PII verification, strategy selection, or approval")
	}
	strategies := []string{"anonymize_and_retain", "hard_delete", "soft_delete"}
	if len(data.Alternatives) != len(strategies) {
		t.Fatal("expected exactly three unchosen lifecycle alternatives")
	}
	for i, choice := range data.Alternatives {
		if choice.ID != strategies[i] || choice.DecisionStatus != "not_evaluated" ||
			choice.ReversibilityStatus != "unknown" || len(choice.Requirements) == 0 || len(choice.Tradeoffs) == 0 {
			t.Fatalf("unexpected lifecycle alternative: %+v", choice)
		}
	}
	lanes := []string{"data", "qa", "release", "security"}
	if len(data.ReviewRequests) != len(lanes) {
		t.Fatal("expected exactly four advisory review lanes")
	}
	for i, review := range data.ReviewRequests {
		if review.Lane != lanes[i] || review.Status != "requires_investigation" || len(review.ProofKinds) == 0 {
			t.Fatalf("review lane became an approval or lost its requested evidence: %+v", review)
		}
	}
}

func assertEmployeeAssessmentFilter(t *testing.T, req Request, got []byte) {
	t.Helper()
	input := sqlitemigrationlexical.SQLiteDeltaInput{
		ProjectProduction: req.Index.ProjectProduction, RustSource: req.Index.SQLiteSource,
	}
	native, err := sqlitemigrationlexical.BuildQueryFilter(input, req.Index.SQLitePath, req.Index.SQLiteConstant, employeeTable)
	if err != nil || !bytes.Equal(native, got) {
		t.Fatalf("assessment changed exact native filter evidence: %v", err)
	}
	var filter employeeAssessmentFilterTestWire
	if err := json.Unmarshal(got, &filter); err != nil {
		t.Fatal(err)
	}
	if filter.APIVersion != "forgeos.governance.source-bound-sqlite-query-filter/v1" ||
		filter.Status != "selected_sql_null_filter_declared" || filter.Table != employeeTable || len(filter.Queries) != 1 ||
		filter.Authorization != "none" || filter.DefaultCoverage != "unknown" || filter.CurrentSchema != "unknown" ||
		filter.MigrationRun != "not_observed" || filter.QueryExecution != "not_observed" || string(filter.SelectedStrategy) != "null" {
		t.Fatal("filter observation was missing, promoted to runtime/deployment/default coverage, or used to select a strategy")
	}
	query := filter.Queries[0]
	raw, span := req.Index.SQLiteSource, query.Source
	if query.Projected.Name != "employee_id" || query.Predicate.Column.Name != "deleted_at" || query.Predicate.Operator != "is_null" ||
		span.StartByte < 0 || span.EndByte <= span.StartByte || span.EndByte > len(raw) ||
		string(raw[span.StartByte:span.EndByte]) != "SELECT employee_id FROM employee_account WHERE deleted_at IS NULL" {
		t.Fatal("assessment filter did not observe the exact selected Rust literal occurrence")
	}
}

func assertEmployeeAssessmentSeal(t *testing.T, wire []byte, hash string) {
	t.Helper()
	old := []byte(`"report_sha256":"` + hash + `"`)
	preimage := bytes.Replace(wire, old, []byte(`"report_sha256":""`), 1)
	sum := sha256.Sum256(append([]byte("forgeos.governance.source-bound-delete-assessment.v1\x00"), preimage...))
	if bytes.Equal(wire, preimage) || hash != hex.EncodeToString(sum[:]) {
		t.Fatal("assessment digest does not cover its complete original nested reports")
	}
}

func assertEmployeeAssessmentRejectsPromotions(t *testing.T, req Request, wire []byte) {
	t.Helper()
	for _, change := range []struct{ from, to string }{
		{`"authorization":"none"`, `"authorization":"approved"`},
		{`"default_query_coverage":"unknown"`, `"default_query_coverage":"covered"`},
		{`"test_execution_status":"not_observed"`, `"test_execution_status":"passed"`},
		{`"pii_status":"not_verified"`, `"pii_status":"verified"`},
		{`"selected_alternative":null`, `"selected_alternative":"soft_delete"`},
	} {
		forged := bytes.Replace(wire, []byte(change.from), []byte(change.to), 1)
		if bytes.Equal(forged, wire) || ReplayAssessment(forged, req) == nil {
			t.Fatalf("assessment replay accepted promotion: %s", change.to)
		}
	}
}
