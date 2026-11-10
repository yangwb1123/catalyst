use super::{
    Connection, HubStoreError, OpenAttemptError, SCHEMA_VERSION, contract, create_v1_schema,
    migrate_or_validate, migrate_or_validate_after_version_read, schema_version,
};

#[test]
fn stale_version_observation_accepts_a_completed_concurrent_migration() {
    for initial_version in [0, 1] {
        let root = tempfile::tempdir().expect("state directory");
        let database = root.path().join("hub.sqlite3");
        let first = Connection::open(&database).expect("first connection");
        if initial_version == 1 {
            create_v1_schema(&first).expect("legacy schema");
        }
        let observed_version = schema_version(&first).expect("first opener reads version");
        assert_eq!(observed_version, initial_version);

        let second = Connection::open(&database).expect("concurrent connection");
        assert!(migrate_or_validate(&second).is_ok());
        assert_eq!(schema_version(&second).unwrap(), SCHEMA_VERSION);

        // Resume the first opener after the second has committed. No timing or
        // scheduler assumptions: its pre-lock observation is now stale.
        let result = migrate_or_validate_after_version_read(&first, observed_version);
        assert!(
            result.is_ok(),
            "stale v{initial_version} must be re-read under lock"
        );
        assert!(first.is_autocommit());
        assert_eq!(schema_version(&first).unwrap(), SCHEMA_VERSION);
        contract::validate_version(&first, SCHEMA_VERSION).expect("complete current schema");
    }
}

#[test]
fn stale_version_observation_still_rejects_a_corrupt_concurrent_migration() {
    let root = tempfile::tempdir().expect("state directory");
    let database = root.path().join("hub.sqlite3");
    let first = Connection::open(&database).expect("first connection");
    let observed_version = schema_version(&first).expect("first opener reads version");
    let second = Connection::open(&database).expect("concurrent connection");
    assert!(migrate_or_validate(&second).is_ok());
    second
        .execute_batch("CREATE TABLE unexpected (id INTEGER)")
        .unwrap();

    let result = migrate_or_validate_after_version_read(&first, observed_version);
    assert!(matches!(
        result,
        Err(OpenAttemptError::Store(HubStoreError::Corrupt { .. }))
    ));
    assert!(
        first.is_autocommit(),
        "failed validation rolls back its transaction"
    );
    let unexpected: i64 = first
        .query_row(
            "SELECT count(*) FROM sqlite_schema WHERE name = 'unexpected'",
            [],
            |row| row.get(0),
        )
        .unwrap();
    assert_eq!(unexpected, 1, "invalid data is not silently repaired");
}
