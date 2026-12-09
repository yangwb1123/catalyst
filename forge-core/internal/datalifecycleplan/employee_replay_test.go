package datalifecycleplan

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
)

func TestEmployeeLifecycleOmittedSourcesNeverMeanNoImpact(t *testing.T) {
	f := loadEmployeeFixture(t)
	base := f.inputs(t, f.Observed)
	for _, variant := range []struct {
		name      string
		asset     bool
		migration bool
	}{
		{"neither_selected", false, false}, {"asset_only", true, false}, {"migration_only", false, true},
	} {
		t.Run(variant.name, func(t *testing.T) {
			req := base
			if !variant.asset {
				req.Asset = nil
			}
			if !variant.migration {
				req.Migration = nil
			}
			raw, report := requireEmployeeReport(t, req)
			if (report.Asset != nil) != variant.asset || (report.Migration != nil) != variant.migration {
				t.Fatal("omitted source became an observed report field")
			}
			if m := report.Migration; m != nil &&
				(m.Status != "asset_not_selected" || m.Table != nil || len(m.Columns) != 0 ||
					len(m.Indexes) != 0 || len(m.UnmatchedClassifications) != 0) {
				t.Fatalf("automatically selected an asset from the raw migration: %+v", m)
			}
			assertEmployeeAdvisory(t, report)
			if err := Replay(raw, req); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestEmployeeLifecycleUnsupportedTableIsUnobserved(t *testing.T) {
	f := loadEmployeeFixture(t)
	req := f.inputs(t, f.UnobservedTable)
	raw, report := requireEmployeeReport(t, req)
	if report.Asset == nil || report.Migration == nil || report.Migration.Status != "selected_table_not_observed" ||
		report.Migration.Table != nil || len(report.Migration.Columns) != 0 || len(report.Migration.Indexes) != 0 ||
		!slices.Equal(report.Migration.UnmatchedClassifications, []string{"employee_id", "retired_contact", "team_id", "work_email"}) {
		t.Fatalf("unsupported CREATE TABLE AS SELECT was treated as observed schema: %+v", report.Migration)
	}
	assertEmployeeAdvisory(t, report)
	if err := Replay(raw, req); err != nil {
		t.Fatal(err)
	}
}

func TestEmployeeLifecycleRejectsTamperedOrMismatchedPreimages(t *testing.T) {
	f := loadEmployeeFixture(t)
	base := f.inputs(t, f.Observed)
	asset := *base.Asset
	migration := *base.Migration
	asset.Source = employeeSameLengthEdit(t, asset.Source, "employee-account", "employee-accounx")
	migration.Source = employeeSameLengthEdit(t, migration.Source, "Synthetic", "Synthetjc")
	for _, v := range []struct {
		name  string
		input Request
	}{
		{"same_size_asset", Request{ProjectProduction: base.ProjectProduction, Asset: &asset, Migration: base.Migration}},
		{"same_size_carrier", Request{ProjectProduction: base.ProjectProduction, Asset: base.Asset, Migration: &migration}},
		{"other_capture", Request{ProjectProduction: f.inputs(t, f.UnobservedTable).ProjectProduction, Asset: base.Asset, Migration: base.Migration}},
	} {
		t.Run(v.name, func(t *testing.T) {
			if output, err := Build(v.input); err == nil || output != nil {
				t.Fatalf("accepted changed preimage: %v", err)
			}
		})
	}
}

func employeeSameLengthEdit(t *testing.T, raw []byte, old, replacement string) []byte {
	t.Helper()
	changed := bytes.Replace(raw, []byte(old), []byte(replacement), 1)
	if bytes.Equal(raw, changed) || len(raw) != len(changed) {
		t.Fatal("fixture mutation does not preserve changed byte length")
	}
	return changed
}

func TestEmployeeLifecycleReplayRejectsResealedDecisionAndReframing(t *testing.T) {
	f := loadEmployeeFixture(t)
	req := f.inputs(t, f.Observed)
	raw, _ := requireEmployeeReport(t, req)
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	// Compute the exact domain seal independently; a seal is not a decision.
	old := fields["report_sha256"]
	resealed := employeeResealReport(t, fields)
	if !bytes.Equal(raw, resealed) || !bytes.Equal(old, fields["report_sha256"]) {
		t.Fatal("original fixture report and its independently recomputed bytes disagree")
	}
	fields["selected_alternative"] = json.RawMessage(`"hard_delete"`)
	tampered := employeeResealReport(t, fields)
	if Replay(tampered, req) == nil || Replay(append(bytes.Clone(raw), '\n'), req) == nil {
		t.Fatal("replay accepts a resealed deletion decision or noncanonical framing")
	}
}

func employeeResealReport(t *testing.T, fields map[string]json.RawMessage) []byte {
	t.Helper()
	fields["report_sha256"] = json.RawMessage(`""`)
	preimage, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	domain := []byte("forgeos.governance.source-bound-data-lifecycle-preview.v1\x00")
	sealed, err := json.Marshal(employeeFixtureDigest(append(domain, preimage...)))
	if err != nil {
		t.Fatal(err)
	}
	fields["report_sha256"] = sealed
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
