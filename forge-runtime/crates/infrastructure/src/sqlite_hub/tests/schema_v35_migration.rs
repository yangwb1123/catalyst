use super::{open_database, restrict_fixture_root, schema_version};
use crate::SqliteHubStore;
use rusqlite::Connection;

#[test]
fn v34_to_v35_preserves_pending_tables_and_adds_an_empty_binding_sidecar() {
    let (_root, database) = v34_fixture();
    let connection = open_database(&database).expect("migrate v34");
    assert_eq!(schema_version(&connection), super::SCHEMA_VERSION);
    let count: i64 = connection
        .query_row("SELECT COUNT(*) FROM intent_run_bindings", [], |row| {
            row.get(0)
        })
        .expect("empty binding table");
    assert_eq!(count, 0);
    let status: String = connection
        .query_row(
            "SELECT sql FROM sqlite_schema WHERE name='pending_run_intents'",
            [],
            |row| row.get(0),
        )
        .unwrap();
    assert!(status.contains("status = 'pending'"));
}

#[test]
fn v35_final_validation_failure_rolls_back_to_exact_v34() {
    let (_root, database) = v34_fixture();
    let connection = Connection::open(&database).expect("v34 connection");
    let error = super::migrate_with_before_final_fault_for_test(&connection, |current| {
        assert_eq!(schema_version(current), super::SCHEMA_VERSION);
        current.execute_batch("CREATE TABLE rogue_v35(id TEXT)")
    })
    .expect_err("reject unexpected schema");
    assert!(matches!(
        error,
        crate::runtime_domain::HubStoreError::Corrupt { .. }
    ));
    assert_eq!(schema_version(&connection), 34);
    let count: i64 = connection
        .query_row(
            "SELECT COUNT(*) FROM sqlite_schema WHERE name IN ('intent_run_bindings','rogue_v35')",
            [],
            |row| row.get(0),
        )
        .unwrap();
    assert_eq!(count, 0);
}

fn v34_fixture() -> (tempfile::TempDir, std::path::PathBuf) {
    let root = tempfile::tempdir().expect("fixture");
    restrict_fixture_root(&root);
    let database = root.path().join("hub.sqlite3");
    drop(SqliteHubStore::open(&database).expect("current schema"));
    let connection = Connection::open(&database).expect("connection");
    connection
        .execute_batch(super::DROP_V36_LOCAL_INTENT_CANCELLATION_OBJECTS_SQL)
        .expect("remove v36 objects");
    connection
        .execute_batch("DROP TABLE intent_run_bindings; PRAGMA user_version=34;")
        .unwrap();
    drop(connection);
    (root, database)
}
