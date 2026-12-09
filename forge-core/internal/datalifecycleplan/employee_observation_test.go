package datalifecycleplan

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"forgeos/forge-core/internal/sqlitemigrationlexical"
)

type employeeReport struct {
	APIVersion               string             `json:"api_version"`
	Asset                    *employeeAssetRow  `json:"asset"`
	Atomic                   bool               `json:"atomic"`
	Authorization            string             `json:"authorization"`
	Canonicalization         string             `json:"canonicalization"`
	FreshnessStatus          string             `json:"freshness_status"`
	ImpactStatus             string             `json:"impact_status"`
	Migration                *employeeMigration `json:"migration"`
	MigrationExecutionStatus string             `json:"migration_execution_status"`
	PIIStatus                string             `json:"pii_status"`
	RequiresInvestigation    bool               `json:"requires_investigation"`
	SelectedAlternative      json.RawMessage    `json:"selected_alternative"`
	SystemKnowledgeStatus    string             `json:"system_knowledge_status"`
	UnobservedSurfaces       []string           `json:"unobserved_surfaces"`
	Alternatives             []struct {
		ID                  string   `json:"id"`
		DecisionStatus      string   `json:"decision_status"`
		Requirements        []string `json:"requirements"`
		ReversibilityStatus string   `json:"reversibility_status"`
		Tradeoffs           []string `json:"tradeoffs"`
	} `json:"alternatives"`
	ReviewRequests []struct {
		Lane       string   `json:"lane"`
		ProofKinds []string `json:"proof_kinds"`
		Status     string   `json:"status"`
	} `json:"review_requests"`
	Capture struct {
		EnvelopeSHA256 string `json:"envelope_sha256"`
		ProjectID      string `json:"project_id"`
		RunID          string `json:"run_id"`
	} `json:"capture"`
}

type employeeSource struct {
	Bytes         int    `json:"bytes"`
	ContentSHA256 string `json:"content_sha256"`
	Path          string `json:"path"`
}

type employeeAssetRow struct {
	AssetID              string         `json:"asset_id"`
	ClassificationStatus string         `json:"classification_status"`
	Source               employeeSource `json:"source"`
}

type employeeRange struct {
	Start int `json:"start_byte"`
	End   int `json:"end_byte"`
}

type employeeMigration struct {
	ArtifactSHA256     string         `json:"artifact_sha256"`
	Columns            []employeeCol  `json:"columns"`
	Constant           string         `json:"constant"`
	DeclarationsSHA256 string         `json:"declarations_sha256"`
	GapCount           int            `json:"gap_count"`
	Indexes            []employeeIdx  `json:"indexes"`
	Source             employeeSource `json:"source"`
	Status             string         `json:"status"`
	Table              *struct {
		Name        string        `json:"name"`
		NameRange   employeeRange `json:"name_range"`
		SourceRange employeeRange `json:"source_range"`
	} `json:"table"`
	UnmatchedClassifications []string `json:"unmatched_classifications"`
}

type employeeCol struct {
	Classification string        `json:"classification"`
	DeclaredType   string        `json:"declared_type"`
	Name           string        `json:"name"`
	NameRange      employeeRange `json:"name_range"`
	Reference      *struct {
		Column      string        `json:"column"`
		Resolution  string        `json:"resolution"`
		SourceRange employeeRange `json:"source_range"`
		Table       string        `json:"table"`
	} `json:"reference"`
	SourceRange employeeRange `json:"source_range"`
}

type employeeIdx struct {
	Columns     []string      `json:"columns"`
	Name        string        `json:"name"`
	SourceRange employeeRange `json:"source_range"`
	Unique      bool          `json:"unique"`
}

func TestEmployeeLifecycleObservesOnlyBoundDeclarations(t *testing.T) {
	fixture := loadEmployeeFixture(t)
	req := fixture.inputs(t, fixture.Observed)
	t.Setenv("PATH", t.TempDir())
	t.Chdir(t.TempDir())
	raw, report := requireEmployeeReport(t, req)
	if err := Replay(raw, req); err != nil {
		t.Fatal(err)
	}
	if report.Asset == nil || report.Asset.AssetID != "employee-account" || report.Asset.ClassificationStatus != "declared_only" {
		t.Fatalf("asset declarations wrongly classified: %+v", report.Asset)
	}
	assertEmployeeSource(t, report.Asset.Source, req.Asset.Path, req.Asset.Source)
	observeEmployeeTable(t, report.Migration, req.Migration)
	requireEmployeeNativeIdentity(t, req, report.Migration)
	assertEmployeeAdvisory(t, report)
}

func requireEmployeeNativeIdentity(t *testing.T, req Request, report *employeeMigration) {
	t.Helper()
	m := req.Migration
	native, err := sqlitemigrationlexical.Project(req.ProjectProduction, m.Source, m.Path, m.Constant)
	if err != nil {
		t.Fatal(err)
	}
	raw := native.JSON()
	var declared struct {
		DeclarationsSHA256 string `json:"declarations_sha256"`
	}
	if err := json.Unmarshal(raw, &declared); err != nil {
		t.Fatal(err)
	}
	if report.ArtifactSHA256 != employeeFixtureDigest(raw) || report.DeclarationsSHA256 != declared.DeclarationsSHA256 {
		t.Fatal("advisory report remapped an exact upstream migration identity")
	}
}

func requireEmployeeReport(t *testing.T, req Request) ([]byte, employeeReport) {
	t.Helper()
	raw, err := Build(req)
	if err != nil {
		t.Fatal(err)
	}
	var report employeeReport
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	var capture struct {
		EnvelopeSHA256 string `json:"envelope_sha256"`
	}
	if err := json.Unmarshal(req.ProjectProduction, &capture); err != nil {
		t.Fatal(err)
	}
	if report.Capture.ProjectID != "synthetic-employee-deletion" || report.Capture.RunID != "data-lifecycle-fixture-v1" ||
		report.Capture.EnvelopeSHA256 == "" || report.Capture.EnvelopeSHA256 != capture.EnvelopeSHA256 {
		t.Fatalf("report did not preserve the exact synthetic capture identity: %+v", report.Capture)
	}
	return raw, report
}

func assertEmployeeSource(t *testing.T, proof employeeSource, path string, raw []byte) {
	t.Helper()
	if proof.Path != path || proof.Bytes != len(raw) || proof.ContentSHA256 != employeeFixtureDigest(raw) {
		t.Fatalf("source witness not bound to %s and its exact bytes", path)
	}
}

func observeEmployeeTable(t *testing.T, m *employeeMigration, input *MigrationInput) {
	t.Helper()
	raw := input.Source
	if m == nil || m.Status != "declared_table_observed" || m.Table == nil || m.Table.Name != "employee_account" ||
		m.Constant != input.Constant || len(m.ArtifactSHA256) != 64 || len(m.DeclarationsSHA256) != 64 {
		t.Fatalf("failed to observe exact synthetic employee migration: %+v", m)
	}
	assertEmployeeSource(t, m.Source, input.Path, raw)
	if employeeRangeText(t, raw, m.Table.NameRange) != "employee_account" ||
		!strings.HasPrefix(employeeRangeText(t, raw, m.Table.SourceRange), "CREATE TABLE employee_account") {
		t.Fatal("table range is not an exact span of the selected Rust literal")
	}
	if m.GapCount != 2 || !slices.Equal(m.UnmatchedClassifications, []string{"retired_contact"}) {
		t.Fatal("unknown query and unsupported CREATE AS SELECT or unmatched classification were promoted")
	}
	observeEmployeeColumns(t, m, raw)
	if len(m.Indexes) != 1 || m.Indexes[0].Name != "employee_work_email" || !m.Indexes[0].Unique ||
		!slices.Equal(m.Indexes[0].Columns, []string{"work_email"}) ||
		!strings.HasPrefix(employeeRangeText(t, raw, m.Indexes[0].SourceRange), "CREATE UNIQUE INDEX employee_work_email") {
		t.Fatalf("unique index did not retain its exact source evidence: %+v", m.Indexes)
	}
}

func observeEmployeeColumns(t *testing.T, m *employeeMigration, raw []byte) {
	t.Helper()
	want := map[string]string{
		"employee_id": "unknown", "display_name": "not_declared", "work_email": "personal_data",
		"team_id": "not_personal_data", "deleted_at": "not_declared",
	}
	if len(m.Columns) != len(want) {
		t.Fatalf("unexpected column count: %+v", m.Columns)
	}
	for _, column := range m.Columns {
		if expected, ok := want[column.Name]; !ok || column.Classification != expected ||
			employeeRangeText(t, raw, column.NameRange) != column.Name ||
			!strings.HasPrefix(employeeRangeText(t, raw, column.SourceRange), column.Name+" ") {
			t.Fatalf("column did not retain only its own bound classification: %+v", column)
		}
		delete(want, column.Name)
		if column.Name == "team_id" {
			ref := column.Reference
			if ref == nil || ref.Table != "team" || ref.Column != "id" ||
				ref.Resolution != "declared_in_selected_source" || employeeRangeText(t, raw, ref.SourceRange) != "REFERENCES team(id)" {
				t.Fatalf("foreign key is not tied to exact selected source: %+v", ref)
			}
		} else if column.Reference != nil {
			t.Fatalf("invented reference on %s", column.Name)
		}
		if column.Name == "work_email" && column.DeclaredType != "TEXT" {
			t.Fatal("work_email type no longer matches the lexical declaration")
		}
	}
}

func employeeRangeText(t *testing.T, raw []byte, span employeeRange) string {
	t.Helper()
	if span.Start < 0 || span.Start >= span.End || span.End > len(raw) {
		t.Fatalf("source range outside selected original bytes: %+v (length %d)", span, len(raw))
	}
	return string(raw[span.Start:span.End])
}

func assertEmployeeAdvisory(t *testing.T, report employeeReport) {
	t.Helper()
	if report.APIVersion != "forgeos.governance.source-bound-data-lifecycle-preview/v1" ||
		report.Canonicalization != "forgeos.canonical-json/v1" || report.Atomic || report.Authorization != "none" ||
		report.FreshnessStatus != "unknown" || report.ImpactStatus != "unknown" || report.PIIStatus != "not_verified" ||
		report.MigrationExecutionStatus != "not_observed" || report.SystemKnowledgeStatus != "unknown" ||
		!report.RequiresInvestigation || string(report.SelectedAlternative) != "null" || len(report.UnobservedSurfaces) == 0 {
		t.Fatalf("source declarations gained authority, execution, or no-impact status: %+v", report)
	}
	wantUnobserved := []string{"api_behavior", "audit_behavior", "backend_use_case", "deployed_schema", "erasure",
		"migration_execution", "query_filter", "rbac", "restore_validation", "retention_execution",
		"test_execution", "ui_behavior"}
	if !slices.Equal(report.UnobservedSurfaces, wantUnobserved) {
		t.Fatalf("scope missing an unresolved surface: %v", report.UnobservedSurfaces)
	}
	assertEmployeeAlternatives(t, report)
	assertEmployeeReviewRequests(t, report)
}

func assertEmployeeAlternatives(t *testing.T, report employeeReport) {
	t.Helper()
	wantRequirement := map[string]string{
		"anonymize_and_retain": "reidentification_assessment",
		"hard_delete":          "restore_from_backup_rehearsal",
		"soft_delete":          "default_query_filter_coverage",
	}
	ids := make([]string, 0, len(report.Alternatives))
	for _, option := range report.Alternatives {
		ids = append(ids, option.ID)
		if option.DecisionStatus != "not_evaluated" || option.ReversibilityStatus != "unknown" ||
			len(option.Tradeoffs) == 0 || !slices.Contains(option.Requirements, wantRequirement[option.ID]) {
			t.Fatalf("alternative claims a decision/recovery or omits tradeoffs/proof: %+v", option)
		}
	}
	if !slices.Equal(ids, []string{"anonymize_and_retain", "hard_delete", "soft_delete"}) {
		t.Fatalf("missing or unstable alternatives: %v", ids)
	}
}

func assertEmployeeReviewRequests(t *testing.T, report employeeReport) {
	t.Helper()
	wantProof := map[string]string{
		"data": "classification", "qa": "filter_regression",
		"release": "restore_terminal_evidence", "security": "access_control_and_audit",
	}
	lanes := make([]string, 0, len(report.ReviewRequests))
	for _, review := range report.ReviewRequests {
		lanes = append(lanes, review.Lane)
		if review.Status != "requires_investigation" || !slices.Contains(review.ProofKinds, wantProof[review.Lane]) {
			t.Fatalf("review lane is not a proof-bearing investigation: %+v", review)
		}
	}
	if !slices.Equal(lanes, []string{"data", "qa", "release", "security"}) {
		t.Fatalf("missing or unstable review lanes: %v", lanes)
	}
}
