package employeescenario

import (
	"context"
	"database/sql"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	// Use the repository's only reviewed driver registration. Do not open a
	// control-store database; this fixture opens only its caller's temp path.
	_ "forgeos/forge-core/internal/controlstore"
)

func openFixtureDatabase(t *testing.T, ctx context.Context, path, mode string) *sql.DB {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the reviewed SQLite driver registration requires non-Android Linux")
	}
	query := url.Values{"mode": {mode}, "_pragma": {"foreign_keys(1)"}}
	dsn := url.URL{Scheme: "file", Path: path, RawQuery: query.Encode()}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	return db
}

func restoreCheckpoint(t *testing.T, ctx context.Context, source string) *sql.DB {
	t.Helper()
	target := filepath.Join(t.TempDir(), "restored-fixture.db")
	input, err := os.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	output, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	n, copyErr := io.Copy(output, input)
	closeErr := output.Close()
	if n == 0 || copyErr != nil || closeErr != nil {
		t.Fatalf("restore isolated SQLite checkpoint: bytes=%d copy=%v close=%v", n, copyErr, closeErr)
	}
	db := openFixtureDatabase(t, ctx, target, "ro")
	verifyRestoredCheckpoint(t, ctx, db)
	return db
}

func verifyRestoredCheckpoint(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	var integrity string
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("restored fixture failed integrity check: %v", err)
	}
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil || version != 1 {
		t.Fatalf("restored fixture has wrong version: %d, %v", version, err)
	}
	rows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() || rows.Err() != nil {
		t.Fatal("restored fixture has invalid foreign keys")
	}
}

func assertStoreState(t *testing.T, ctx context.Context, db *sql.DB, hidden, audits int) {
	t.Helper()
	const count = `SELECT count(*), count(deleted_at), (SELECT count(*) FROM employee_visibility_audit)
FROM employee_account`
	var total, gotHidden, gotAudits int
	if err := db.QueryRowContext(ctx, count).Scan(&total, &gotHidden, &gotAudits); err != nil {
		t.Fatal(err)
	}
	if total != 2 || gotHidden != hidden || gotAudits != audits {
		t.Fatalf("wrong fixture state: employees=%d hidden=%d audits=%d; want 2/%d/%d", total, gotHidden, gotAudits, hidden, audits)
	}
}
