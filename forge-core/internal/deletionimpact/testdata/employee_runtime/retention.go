package employee_runtime

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// FixtureRetentionObservation describes an eligibility check at one synthetic
// tick. Even an elapsed window does not authorize, select, or execute a
// deletion strategy. The visibility marker is not a retention clock.
type FixtureRetentionObservation struct {
	EmployeeID               int64
	AsOfTick                 int64
	RetainUntilTick          *int64
	HoldClearedAtTick        *int64
	HoldState                string
	Eligibility              string
	Reason                   string
	Authorization            string
	RetentionExecutionStatus string
	ProductionPolicyStatus   string
	SelectedAlternative      *string
}

type fixtureRetentionFacts struct {
	employee sql.NullInt64
	deadline sql.NullInt64
	hold     sql.NullString
	cleared  sql.NullInt64
}

const observeRetentionSQL = `SELECT r.employee_id, r.retain_until_tick, r.hold_state, r.hold_cleared_at_tick
FROM employee_account AS e
LEFT JOIN employee_fixture_retention AS r ON r.employee_id = e.employee_id
WHERE e.employee_id = ?`

// ObserveFixtureRetention reads only a caller-owned synthetic SQLite fixture.
// The scenario supplies the facts table and clock; neither an ambient clock
// nor a wildcard read of employees supplies missing hold or deadline evidence.
func ObserveFixtureRetention(ctx context.Context, db *sql.DB, employeeID, asOfTick int64) (FixtureRetentionObservation, error) {
	if ctx == nil || db == nil || employeeID <= 0 || asOfTick <= 0 {
		return FixtureRetentionObservation{}, fmt.Errorf("retention fixture requires a database and a positive employee ID and as-of tick")
	}
	observation := FixtureRetentionObservation{
		EmployeeID: employeeID, AsOfTick: asOfTick, HoldState: "unknown", Eligibility: "unknown",
		Authorization: "none", RetentionExecutionStatus: "not_performed", ProductionPolicyStatus: "unknown",
	}
	var facts fixtureRetentionFacts
	err := db.QueryRowContext(ctx, observeRetentionSQL, employeeID).Scan(&facts.employee, &facts.deadline, &facts.hold, &facts.cleared)
	if errors.Is(err, sql.ErrNoRows) {
		observation.Reason = "employee_not_observed"
		return observation, nil
	}
	if err != nil {
		return FixtureRetentionObservation{}, fmt.Errorf("read retention fixture facts: %w", err)
	}
	observation.recordFixtureEligibility(facts)
	return observation, nil
}

func (observation *FixtureRetentionObservation) recordFixtureEligibility(facts fixtureRetentionFacts) {
	if !facts.employee.Valid {
		observation.Reason = "retention_facts_not_observed"
		return
	}
	if facts.deadline.Valid && facts.deadline.Int64 > 0 {
		observation.RetainUntilTick = &facts.deadline.Int64
	}
	switch {
	case facts.hold.Valid && facts.hold.String == "active":
		observation.HoldState = "active"
		observation.Eligibility = "blocked_by_hold"
		observation.Reason = "legal_hold_active"
	case !facts.hold.Valid || facts.hold.String != "clear":
		observation.Reason = "hold_status_not_observed"
	case !facts.cleared.Valid || facts.cleared.Int64 <= 0 || facts.cleared.Int64 > observation.AsOfTick:
		observation.Reason = "hold_clearance_not_observed"
	default:
		observation.HoldState = "clear"
		observation.HoldClearedAtTick = &facts.cleared.Int64
		observation.recordFixtureWindow()
	}
}

func (observation *FixtureRetentionObservation) recordFixtureWindow() {
	switch {
	case observation.RetainUntilTick == nil:
		observation.Reason = "retention_deadline_not_observed"
	case observation.AsOfTick < *observation.RetainUntilTick:
		observation.Eligibility = "window_not_elapsed"
		observation.Reason = "retention_window_open"
	default:
		observation.Eligibility = "window_elapsed_under_fixture_inputs"
		observation.Reason = "retention_window_elapsed"
	}
}
