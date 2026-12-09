package employee_runtime

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"slices"
	"strings"
)

//go:embed schema.rs
var fixtureSQL string

const (
	carrierPrefix   = "const EMPLOYEE_RUNTIME_SQL: &str = \"\n"
	carrierSuffix   = "\";\n"
	readQueryMarker = "-- fixture-read-query\n"
)

// Initialize installs the embedded fixture schema and two synthetic employees
// in a caller-owned empty temporary database. No path or driver is selected.
func Initialize(ctx context.Context, db *sql.DB) error {
	schema, _, err := splitFixtureSQL()
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, schema); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO employee_account (employee_id, display_name, work_email) VALUES
		(1, 'Synthetic First', 'first@example.invalid'), (2, 'Synthetic Second', 'second@example.invalid')`); err != nil {
		return err
	}
	return tx.Commit()
}

// The same checked-in carrier supplies the DDL and read SQL. The fixed marker
// separates them without copying or rewriting the filtering query at runtime.
func splitFixtureSQL() (string, string, error) {
	body, prefix := strings.CutPrefix(fixtureSQL, carrierPrefix)
	body, suffix := strings.CutSuffix(body, carrierSuffix)
	schema, tail, marker := strings.Cut(body, readQueryMarker)
	query, newline := strings.CutSuffix(tail, "\n")
	if !prefix || !suffix || !marker || !newline || schema == "" || !strings.HasPrefix(query, "SELECT ") ||
		!strings.HasSuffix(query, ";") || strings.Count(query, ";") != 1 || strings.Contains(query, "\n") {
		return "", "", fmt.Errorf("embedded employee fixture does not contain one exact delimited read query")
	}
	return schema, query, nil
}

func visibleEmployees(ctx context.Context, db *sql.DB) ([]int64, error) {
	_, query, err := splitFixtureSQL()
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids, rows.Err()
}

func hideFixtureEmployee(ctx context.Context, db *sql.DB, id int64) (bool, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	// The constant marker is only for visibility testing, not an actual time,
	// erasure, retention policy, or a selected production delete strategy.
	result, err := tx.ExecContext(ctx, `UPDATE employee_account SET deleted_at = 1
		WHERE employee_id = ? AND deleted_at IS NULL`, id)
	if err != nil {
		return false, err
	}
	changed, err := result.RowsAffected()
	if err != nil || changed == 0 {
		return false, err
	}
	if changed != 1 {
		return false, fmt.Errorf("employee fixture changed more than one row")
	}
	// Audit is in the same transaction and stores no claims, employee fields,
	// credentials, or request material.
	if _, err := tx.ExecContext(ctx, `INSERT INTO employee_visibility_audit (employee_id, action)
		VALUES (?, 'fixture_employee_hidden')`, id); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}
