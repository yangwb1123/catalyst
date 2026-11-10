use std::path::PathBuf;

use rusqlite::{Connection, types::Value};
use tempfile::TempDir;

use crate::{SqliteHubStore, runtime_domain::HubStoreError};

use super::{
    DROP_V36_LOCAL_INTENT_CANCELLATION_OBJECTS_SQL, V36_LOCAL_INTENT_CANCELLATION_OBJECTS,
    migrate_with_before_final_fault_for_test, open_database, restrict_fixture_root,
    schema_full_validation_tests::schema_snapshot, schema_object_named, schema_version,
};

const PRESERVED_TABLES: &[&str] = &[
    "projects",
    "conversations",
    "prompts",
    "runs",
    "run_events",
    "project_execution_consent_grants",
    "project_execution_consent_events",
    "pending_run_intents",
    "pending_run_intent_events",
    "intent_run_bindings",
];

#[test]
fn v35_to_v36_preserves_admission_binding_and_run_rows_and_creates_backup() {
    let (root, database) = v35_fixture();
    let legacy = Connection::open(&database).expect("v35 connection");
    let before = data_snapshot(&legacy);
    drop(legacy);
    let migrated = open_database(&database).expect("migrate v35");
    assert_eq!(schema_version(&migrated), 36);
    assert_eq!(data_snapshot(&migrated), before);
    assert_empty_cancellations(&migrated);
    for object in V36_LOCAL_INTENT_CANCELLATION_OBJECTS {
        assert!(schema_object_named(&migrated, object), "missing {object}");
    }
    drop(migrated);
    let reopened = open_database(&database).expect("reopen v36");
    assert_eq!(data_snapshot(&reopened), before);
    assert_empty_cancellations(&reopened);
    let backups = std::fs::read_dir(root.path().join("backups"))
        .expect("backups")
        .map(|entry| entry.expect("backup entry").path())
        .collect::<Vec<_>>();
    assert_eq!(backups.len(), 1);
    let backup = Connection::open(&backups[0]).expect("backup");
    assert_eq!(schema_version(&backup), 35);
    assert_eq!(data_snapshot(&backup), before);
    assert!(!schema_object_named(&backup, "local_intent_cancellations"));
}

#[test]
fn v36_final_validation_failure_rolls_back_to_exact_populated_v35() {
    let (_root, database) = v35_fixture();
    let connection = Connection::open(&database).expect("v35 connection");
    let before_schema = schema_snapshot(&connection);
    let before_rows = data_snapshot(&connection);
    let error = migrate_with_before_final_fault_for_test(&connection, |current| {
        assert_eq!(schema_version(current), 36);
        current.execute_batch("CREATE TABLE rogue_v36(id TEXT)")
    })
    .expect_err("reject unexpected schema");
    assert!(matches!(error, HubStoreError::Corrupt { .. }));
    assert_eq!(schema_version(&connection), 35);
    assert_eq!(schema_snapshot(&connection), before_schema);
    assert_eq!(data_snapshot(&connection), before_rows);
}

#[test]
fn v36_cancellation_constraints_bind_owner_project_and_optional_unique_run() {
    let (_root, database) = v35_fixture();
    let connection = open_database(&database).expect("v36 connection");
    for (column, value) in [
        ("intent_id", "'missing'"),
        ("issuer", "'other'"),
        ("subject", "'other'"),
        ("tenant_id", "'other'"),
        ("project_id", "'missing'"),
        ("run_id", "'missing'"),
        ("run_id", "''"),
        ("run_id", "zeroblob(1)"),
        ("cancelled_at_ms", "-1"),
        ("cancelled_at_ms", "0.5"),
    ] {
        connection
            .execute_batch("SAVEPOINT invalid_cancel")
            .unwrap();
        insert_cancellation(&connection, "intent", None).expect("valid pending cancellation");
        let sql = format!("UPDATE local_intent_cancellations SET {column}={value}");
        assert!(connection.execute_batch(&sql).is_err(), "accepted {sql}");
        connection
            .execute_batch("ROLLBACK TO invalid_cancel; RELEASE invalid_cancel")
            .unwrap();
    }
    insert_cancellation(&connection, "intent", Some("run")).expect("bound cancellation");
    assert!(insert_cancellation(&connection, "intent-two", Some("run")).is_err());
    insert_cancellation(&connection, "intent-two", None).expect("unbound cancellation");
    insert_cancellation(&connection, "intent-three", None).expect("multiple NULL Runs");
    for table in ["runs", "projects", "pending_run_intents"] {
        assert!(
            connection
                .execute_batch(&format!("DELETE FROM {table}"))
                .is_err()
        );
    }
}

#[test]
fn v35_live_read_requires_upgrade_but_reentry_accepts_it_and_future_v37_is_rejected() {
    let (_root, database) = v35_fixture();
    let error = super::super::schema::open_existing_current_live_read_only_database(&database)
        .expect_err("v35 needs explicit upgrade");
    assert!(
        matches!(error, HubStoreError::Unavailable { message } if message.contains("upgrade required"))
    );
    let legacy = super::open_existing_dispatch_reentry_read_only_database(&database)
        .expect("v35 reentry remains supported");
    assert_eq!(schema_version(&legacy), 35);
    drop(legacy);
    let current = open_database(&database).expect("migrate");
    current.pragma_update(None, "user_version", 37).unwrap();
    drop(current);
    assert!(matches!(
        open_database(&database),
        Err(HubStoreError::Corrupt { .. })
    ));
    let unchanged = Connection::open(&database).unwrap();
    assert_eq!(schema_version(&unchanged), 37);
}

#[test]
fn v36_missing_owner_project_index_is_rejected_without_repair() {
    let (_root, database) = v35_fixture();
    let connection = open_database(&database).expect("v36");
    connection
        .execute_batch("DROP INDEX pending_run_intents_owner_project_page")
        .unwrap();
    let before = schema_snapshot(&connection);
    drop(connection);
    assert!(matches!(
        open_database(&database),
        Err(HubStoreError::Corrupt { .. })
    ));
    let unchanged = Connection::open(&database).unwrap();
    assert_eq!(schema_snapshot(&unchanged), before);
    assert_eq!(schema_version(&unchanged), 36);
}

fn insert_cancellation(
    connection: &Connection,
    intent: &str,
    run: Option<&str>,
) -> rusqlite::Result<usize> {
    connection.execute(
        "INSERT INTO local_intent_cancellations VALUES(?1,'issuer','subject','tenant','project',?2,30)",
        rusqlite::params![intent, run],
    )
}

fn data_snapshot(connection: &Connection) -> Vec<Vec<Vec<Value>>> {
    PRESERVED_TABLES
        .iter()
        .map(|table| {
            let mut statement = connection
                .prepare(&format!("SELECT * FROM {table} ORDER BY 1"))
                .unwrap();
            let columns = statement.column_count();
            statement
                .query_map([], |row| (0..columns).map(|index| row.get(index)).collect())
                .unwrap()
                .collect::<rusqlite::Result<Vec<_>>>()
                .unwrap()
        })
        .collect()
}

fn assert_empty_cancellations(connection: &Connection) {
    let count: i64 = connection
        .query_row(
            "SELECT COUNT(*) FROM local_intent_cancellations",
            [],
            |row| row.get(0),
        )
        .unwrap();
    assert_eq!(count, 0);
}

fn v35_fixture() -> (TempDir, PathBuf) {
    let root = tempfile::tempdir().expect("v35 fixture");
    restrict_fixture_root(&root);
    let database = root.path().join("hub.sqlite3");
    drop(SqliteHubStore::open(&database).expect("current schema"));
    let connection = Connection::open(&database).expect("connection");
    connection
        .pragma_update(None, "foreign_keys", true)
        .unwrap();
    connection
        .execute_batch(DROP_V36_LOCAL_INTENT_CANCELLATION_OBJECTS_SQL)
        .unwrap();
    connection.execute_batch("PRAGMA user_version=35").unwrap();
    seed_v35_rows(&connection);
    assert!(schema_object_named(&connection, "intent_run_bindings"));
    drop(connection);
    (root, database)
}

fn seed_v35_rows(connection: &Connection) {
    connection.execute_batch(
        "INSERT INTO projects VALUES('project','Fixture','/fixture/v36',1);
         INSERT INTO conversations VALUES('conversation','project','project','Fixture','conversation-key',1,1);
         INSERT INTO prompts VALUES('prompt','conversation','user','preserve me','prompt-key',2);
         INSERT INTO prompts VALUES('prompt-two','conversation','user','second','prompt-two-key',3);
         INSERT INTO prompts VALUES('prompt-three','conversation','user','third','prompt-three-key',4);
         INSERT INTO runs VALUES('run','conversation','prompt','project','{}','{}',2,'run-key',1,10);
         INSERT INTO run_events VALUES('run',1,'{\"v\":1}');
         INSERT INTO project_execution_consent_grants VALUES('grant','issuer','subject','tenant','project','profile',zeroblob(32),1,100);
         INSERT INTO project_execution_consent_events VALUES('grant-event','grant',1,'granted','issuer','subject','tenant','grant-key',1);
         INSERT INTO pending_run_intents VALUES('intent','issuer','subject','tenant','conversation','prompt','project','grant','profile',zeroblob(32),'intent-key',1,5,'pending');
         INSERT INTO pending_run_intents VALUES('intent-two','issuer','subject','tenant','conversation','prompt-two','project','grant','profile',zeroblob(32),'intent-two-key',2,6,'pending');
         INSERT INTO pending_run_intents VALUES('intent-three','issuer','subject','tenant','conversation','prompt-three','project','grant','profile',zeroblob(32),'intent-three-key',3,7,'pending');
         INSERT INTO pending_run_intent_events VALUES('intent-event','intent',1,'submitted','issuer','subject','tenant',5);
         INSERT INTO intent_run_bindings VALUES('intent','issuer','subject','tenant','run','project','profile',zeroblob(32),10);"
    ).expect("seed populated v35");
}
