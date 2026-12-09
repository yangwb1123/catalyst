package employeescenario

import (
	"context"
	"database/sql"
	"path/filepath"
	"reflect"
	"testing"

	runtimefixture "forgeos/forge-core/internal/deletionimpact/testdata/employee_runtime"
)

type retentionSeed struct {
	deadline *int64
	hold     string
	cleared  *int64
}

type retentionCase struct {
	name string
	seed *retentionSeed
	want runtimefixture.FixtureRetentionObservation
}

func TestSyntheticEmployeeRetentionDeadlineBoundaryAndHold(t *testing.T) {
	active := &retentionSeed{retentionTick(30), "active", retentionTick(8)}
	clear := &retentionSeed{retentionTick(30), "clear", retentionTick(15)}
	for _, tc := range []retentionCase{
		{"before_deadline", clear, retentionWant(1, 29, 30, 15, "clear", "window_not_elapsed", "retention_window_open")},
		{"at_clearance", clear, retentionWant(1, 15, 30, 15, "clear", "window_not_elapsed", "retention_window_open")},
		{"at_deadline", clear, retentionWant(1, 30, 30, 15, "clear", "window_elapsed_under_fixture_inputs", "retention_window_elapsed")},
		{"after_deadline", clear, retentionWant(1, 31, 30, 15, "clear", "window_elapsed_under_fixture_inputs", "retention_window_elapsed")},
		{"hold_before_deadline", active, retentionWant(1, 29, 30, 0, "active", "blocked_by_hold", "legal_hold_active")},
		{"hold_at_deadline", active, retentionWant(1, 30, 30, 0, "active", "blocked_by_hold", "legal_hold_active")},
		{"hold_overrides_elapsed_deadline_and_stale_clearance", active, retentionWant(1, 31, 30, 0, "active", "blocked_by_hold", "legal_hold_active")},
		{"hold_without_deadline", &retentionSeed{nil, "active", nil}, retentionWant(1, 31, 0, 0, "active", "blocked_by_hold", "legal_hold_active")},
	} {
		t.Run(tc.name, func(t *testing.T) { verifyRetentionCase(t, tc) })
	}
}

func TestSyntheticEmployeeRetentionIncompleteEvidence(t *testing.T) {
	for _, tc := range []retentionCase{
		{"missing_employee", &retentionSeed{retentionTick(30), "clear", retentionTick(15)}, retentionWant(99, 31, 0, 0, "unknown", "unknown", "employee_not_observed")},
		{"missing_retention_row", nil, retentionWant(1, 31, 0, 0, "unknown", "unknown", "retention_facts_not_observed")},
		{"unknown_hold_despite_clearance", &retentionSeed{retentionTick(30), "unknown", retentionTick(15)}, retentionWant(1, 31, 30, 0, "unknown", "unknown", "hold_status_not_observed")},
		{"no_clearance", &retentionSeed{retentionTick(30), "clear", nil}, retentionWant(1, 31, 30, 0, "unknown", "unknown", "hold_clearance_not_observed")},
		{"future_clearance", &retentionSeed{retentionTick(30), "clear", retentionTick(32)}, retentionWant(1, 31, 30, 0, "unknown", "unknown", "hold_clearance_not_observed")},
		{"nonpositive_clearance", &retentionSeed{retentionTick(30), "clear", retentionTick(0)}, retentionWant(1, 31, 30, 0, "unknown", "unknown", "hold_clearance_not_observed")},
		{"missing_deadline", &retentionSeed{nil, "clear", retentionTick(15)}, retentionWant(1, 31, 0, 15, "clear", "unknown", "retention_deadline_not_observed")},
		{"nonpositive_deadline", &retentionSeed{retentionTick(0), "clear", retentionTick(15)}, retentionWant(1, 31, 0, 15, "clear", "unknown", "retention_deadline_not_observed")},
	} {
		t.Run(tc.name, func(t *testing.T) { verifyRetentionCase(t, tc) })
	}
}

func retentionWant(id, asOf, deadline, cleared int64, hold, eligibility, reason string) runtimefixture.FixtureRetentionObservation {
	want := runtimefixture.FixtureRetentionObservation{
		EmployeeID: id, AsOfTick: asOf, HoldState: hold, Eligibility: eligibility, Reason: reason,
		Authorization: "none", RetentionExecutionStatus: "not_performed", ProductionPolicyStatus: "unknown",
	}
	if deadline > 0 {
		want.RetainUntilTick = retentionTick(deadline)
	}
	if cleared > 0 {
		want.HoldClearedAtTick = retentionTick(cleared)
	}
	return want
}

func retentionTick(v int64) *int64 { return &v }

func verifyRetentionCase(t *testing.T, tc retentionCase) {
	t.Helper()
	ctx := t.Context()
	source, restored := openSyntheticRetentionCase(t, ctx, tc.seed)
	sourceBefore := readRetentionState(t, ctx, source)
	restoredBefore := readRetentionState(t, ctx, restored)
	if sourceBefore.rows != restoredBefore.rows || restoredBefore.changes != 0 {
		t.Fatal("read-only restore differs from the seeded fixture")
	}
	observed, err := runtimefixture.ObserveFixtureRetention(ctx, restored, tc.want.EmployeeID, tc.want.AsOfTick)
	if err != nil {
		t.Fatalf("observe isolated retention: %v", err)
	}
	if !reflect.DeepEqual(observed, tc.want) {
		t.Fatalf("wrong retention observation: got %+v, want %+v", observed, tc.want)
	}
	if readRetentionState(t, ctx, source) != sourceBefore || readRetentionState(t, ctx, restored) != restoredBefore {
		t.Fatal("retention observation changed employee, visibility, audit, or retention state")
	}
	assertStoreState(t, ctx, restored, 1, 1)
}

func openSyntheticRetentionCase(t *testing.T, ctx context.Context, seed *retentionSeed) (*sql.DB, *sql.DB) {
	t.Helper()
	source := openFixtureDatabase(t, ctx, filepath.Join(t.TempDir(), "retention-source.db"), "rwc")
	if err := runtimefixture.Initialize(ctx, source); err != nil {
		t.Fatalf("initialize synthetic employee data: %v", err)
	}
	const setup = `UPDATE employee_account SET deleted_at = 1 WHERE employee_id = 2;
INSERT INTO employee_visibility_audit(employee_id, action) VALUES (2, 'fixture_employee_hidden');
CREATE TABLE employee_fixture_retention (
	employee_id INTEGER PRIMARY KEY REFERENCES employee_account(employee_id),
	retain_until_tick INTEGER,
	hold_state TEXT,
	hold_cleared_at_tick INTEGER
);`
	if _, err := source.ExecContext(ctx, setup); err != nil {
		t.Fatalf("initialize fixture-only retention facts: %v", err)
	}
	if seed != nil {
		const insert = `INSERT INTO employee_fixture_retention
	(employee_id, retain_until_tick, hold_state, hold_cleared_at_tick) VALUES (1, ?, ?, ?)`
		if _, err := source.ExecContext(ctx, insert, seed.deadline, seed.hold, seed.cleared); err != nil {
			t.Fatalf("seed fixture-only retention facts: %v", err)
		}
	}
	checkpoint := filepath.Join(t.TempDir(), "retention-checkpoint.db")
	if _, err := source.ExecContext(ctx, "VACUUM INTO ?", checkpoint); err != nil {
		t.Fatalf("write isolated retention checkpoint: %v", err)
	}
	return source, restoreCheckpoint(t, ctx, checkpoint)
}

type retentionFixtureState struct {
	rows    [3]string
	changes int64
}

func readRetentionState(t *testing.T, ctx context.Context, db *sql.DB) retentionFixtureState {
	t.Helper()
	const query = `SELECT
	(SELECT json_group_array(json_array(employee_id, display_name, work_email, deleted_at) ORDER BY employee_id)
	 FROM employee_account),
	(SELECT json_group_array(json_array(employee_id, action) ORDER BY employee_id)
	 FROM employee_visibility_audit),
	(SELECT json_group_array(json_array(employee_id, retain_until_tick, hold_state, hold_cleared_at_tick) ORDER BY employee_id)
	 FROM employee_fixture_retention),
	total_changes()`
	var state retentionFixtureState
	if err := db.QueryRowContext(ctx, query).Scan(&state.rows[0], &state.rows[1], &state.rows[2], &state.changes); err != nil {
		t.Fatalf("read isolated retention state: %v", err)
	}
	return state
}
