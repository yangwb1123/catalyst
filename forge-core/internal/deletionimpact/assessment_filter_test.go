package deletionimpact

import (
	"bytes"
	"slices"
	"testing"

	"forgeos/forge-core/internal/sourceevidence"
	"forgeos/forge-core/internal/sqlitemigrationlexical"
)

func TestAssessmentFilterPreservesExactNativeEvidence(t *testing.T) {
	fixture := newEmployeeGitFixture(t)
	request := Request{Index: fixture.index, Asset: fixture.asset}
	capture, data := projectAssessmentFilterInput(t, request)
	got, err := assessmentFilter(request, capture.Anchor(), data)
	if err != nil {
		t.Fatal(err)
	}
	input := sqlitemigrationlexical.SQLiteDeltaInput{ProjectProduction: fixture.index.ProjectProduction, RustSource: fixture.index.SQLiteSource}
	want, err := sqlitemigrationlexical.BuildQueryFilter(input, fixture.index.SQLitePath, fixture.index.SQLiteConstant, employeeTable)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("assessment did not preserve native query-filter bytes: %v", err)
	}
	view, err := decodeAssessmentFilter(got)
	if err != nil || view.Status != "selected_sql_null_filter_declared" || len(view.Queries) != 1 {
		t.Fatalf("expected exactly one declared filter: %v", err)
	}
	badAnchor := capture.Anchor()
	badAnchor.RunID = "a-different-fixture-run"
	if raw, err := assessmentFilter(request, badAnchor, data); err == nil || raw != nil {
		t.Fatal("native sidecar adopted a different capture identity")
	}
	wrongData := *data.migration
	wrongData.Columns = slices.Clone(wrongData.Columns)
	wrongData.Columns[0].NameRange.StartByte++
	data.migration = &wrongData
	if raw, err := assessmentFilter(request, capture.Anchor(), data); err == nil || raw != nil {
		t.Fatal("native sidecar used a contradictory declaration range")
	}
}

func TestAssessmentFilterDistinguishesMissingTableFromFilterUnknown(t *testing.T) {
	fixture := newEmployeeGitFixture(t)
	request := Request{Index: fixture.index}
	capture, data := projectAssessmentFilterInput(t, request)
	if raw, err := assessmentFilter(request, capture.Anchor(), data); err != nil || raw != nil {
		t.Fatalf("assessment guessed a table without a selected asset: %v", err)
	}
	t.Run("same-source declaration without selected query", func(t *testing.T) {
		got := buildAssessmentFilterForFixtureTable(t, fixture, "team")
		view, err := decodeAssessmentFilter(got)
		if err != nil || view.Status != "unknown" || view.Table != "team" || view.TableDeclaration == nil || len(view.Queries) != 0 {
			t.Fatalf("did not preserve native known-table unknown-filter proof: %v", err)
		}
	})
	t.Run("no native table declaration", func(t *testing.T) {
		if got := buildAssessmentFilterForFixtureTable(t, fixture, "employee_missing"); got != nil {
			t.Fatal("assessment attached a filter report without a native table binding")
		}
	})
}

func projectAssessmentFilterInput(t *testing.T, request Request) (*sourceevidence.Capture, dataEvidence) {
	t.Helper()
	capture, err := sourceevidence.Decode(request.Index.ProjectProduction)
	if err != nil {
		t.Fatal(err)
	}
	data, err := projectData(request, capture)
	if err != nil {
		t.Fatal(err)
	}
	return capture, data
}

func buildAssessmentFilterForFixtureTable(t *testing.T, fixture employeeGitFixture, table string) []byte {
	t.Helper()
	asset := *fixture.asset
	asset.Source = bytes.Replace(asset.Source, []byte(`"table":"employee_account"`), []byte(`"table":"`+table+`"`), 1)
	if bytes.Equal(asset.Source, fixture.asset.Source) {
		t.Fatal("fixture did not select a different table")
	}
	fixture.write(t, asset.Path, asset.Source)
	fixture.commit(t)
	fixture = fixture.capture(t)
	request := Request{Index: fixture.index, Asset: &asset}
	capture, data := projectAssessmentFilterInput(t, request)
	got, err := assessmentFilter(request, capture.Anchor(), data)
	if err != nil {
		t.Fatal(err)
	}
	return got
}
