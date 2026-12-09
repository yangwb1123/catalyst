use rusqlite::{Connection, TransactionBehavior, params};
use sha2::{Digest, Sha256};

use super::super::{
    CREATE_V1_SCHEMA_SQL, MIGRATE_V1_TO_V2_SQL, MIGRATE_V2_TO_V3_SQL, MIGRATE_V3_TO_V4_SQL,
    MIGRATE_V4_TO_V5_SQL, MIGRATE_V5_TO_V6_SQL, MIGRATE_V6_TO_V7_SQL, MIGRATE_V7_TO_V8_SQL,
    MIGRATE_V8_TO_V9_SQL, schema_full_validation_tests::schema_snapshot, schema_version,
};

const RUN_ID: &str = "graph-run-v9-checkpoint-marker";
const RUN_KEY: &str = "graph-run-v9-checkpoint-marker-key";
const PROJECT_ID: &str = "project-v9-checkpoint-marker";
const PROJECT_NAME: &str = "After v9 checkpoint";
const PROJECT_PATH: &str = "/checkpoint-fixtures/v9-marker";
const PLAN: &[u8] = br#"{"checkpoint_plan":9}"#;
const EVENT: &[u8] = br#"{"checkpoint_event":9}"#;

pub(super) fn apply(connection: &mut Connection) {
    connection
        .pragma_update(None, "foreign_keys", true)
        .expect("enable foreign keys for historical v9 migration");
    let foreign_keys: bool = connection
        .pragma_query_value(None, "foreign_keys", |row| row.get(0))
        .expect("read foreign keys setting");
    assert!(foreign_keys);

    let expected = expected_v9_catalog();
    let transaction = connection
        .transaction_with_behavior(TransactionBehavior::Immediate)
        .expect("begin historical v8-to-v9 transaction");
    assert_eq!(schema_version(&transaction), 8);
    transaction
        .execute_batch(MIGRATE_V8_TO_V9_SQL)
        .expect("apply compiled historical v8-to-v9 SQL");
    assert_eq!(schema_version(&transaction), 9);
    assert_eq!(schema_snapshot(&transaction), expected);
    transaction
        .commit()
        .expect("commit historical v8-to-v9 transaction");
    assert_eq!(schema_version(connection), 9);
}

fn expected_v9_catalog() -> Vec<super::super::schema_full_validation_tests::SchemaRow> {
    // The production full validator is private to schema; reproduce only the
    // published historical prefix in memory, without invoking the current opener.
    let reference = Connection::open_in_memory().expect("open independent v9 reference database");
    for batch in [
        CREATE_V1_SCHEMA_SQL,
        MIGRATE_V1_TO_V2_SQL,
        MIGRATE_V2_TO_V3_SQL,
        MIGRATE_V3_TO_V4_SQL,
        MIGRATE_V4_TO_V5_SQL,
        MIGRATE_V5_TO_V6_SQL,
        MIGRATE_V6_TO_V7_SQL,
        MIGRATE_V7_TO_V8_SQL,
        MIGRATE_V8_TO_V9_SQL,
    ] {
        reference
            .execute_batch(batch)
            .expect("build independent historical schema reference");
    }
    assert_eq!(schema_version(&reference), 9);
    schema_snapshot(&reference)
}

pub(super) fn insert_markers(connection: &Connection) {
    assert_eq!(schema_version(connection), 9);
    let transaction = connection
        .unchecked_transaction()
        .expect("begin v9 marker transaction");
    assert_eq!(
        transaction
            .execute(
                "INSERT INTO projects(id,name,canonical_path,created_at_ms) VALUES(?1,?2,?3,91)",
                params![PROJECT_ID, PROJECT_NAME, PROJECT_PATH],
            )
            .expect("insert v9 checkpoint marker on legacy table"),
        1
    );
    insert_graph_run_markers(&transaction);
    transaction.commit().expect("commit historical v9 markers");
}

fn insert_graph_run_markers(connection: &Connection) {
    let plan_sha = Sha256::digest(PLAN);
    let run_rows = connection
        .execute(
            "INSERT INTO group_agent_graph_runs(
                id,graph_id,run_version,status,source_snapshot_sha256,
                graph_manifest_sha256,scheduler_protocol_version,plan_blob,plan_bytes,
                plan_sha256,node_count,wave_count,execution_contract_present,
                dispatch_authority_released,last_event_seq,journal_bytes,idempotency_key,created_at_ms
             ) VALUES(
                ?1,'graph-legacy',1,'awaiting_execution_contract',zeroblob(32),
                zeroblob(32),1,?2,length(?2),?3,1,1,0,0,1,length(?4),?5,92
             )",
            params![RUN_ID, PLAN, &plan_sha[..], EVENT, RUN_KEY],
        )
        .expect("insert historical v9 Graph Run marker");
    assert_eq!(run_rows, 1);
    let event_sha = Sha256::digest(EVENT);
    let event_rows = connection
        .execute(
            "INSERT INTO group_agent_graph_run_events(
                graph_run_id,seq,event_version,kind,event_blob,event_bytes,event_sha256,created_at_ms
             ) VALUES(?1,1,1,'graph_run_prepared',?2,length(?2),?3,92)",
            params![RUN_ID, EVENT, &event_sha[..]],
        )
        .expect("insert historical v9 Graph Run Event marker");
    assert_eq!(event_rows, 1);
}

pub(super) fn assert_markers(connection: &Connection) {
    assert_eq!(schema_version(connection), 9);
    let project: (String, String, i64) = connection
        .query_row(
            "SELECT name,canonical_path,created_at_ms FROM projects WHERE id=?1",
            [PROJECT_ID],
            |row| Ok((row.get(0)?, row.get(1)?, row.get(2)?)),
        )
        .expect("read v9 checkpoint marker on legacy table");
    assert_eq!(project, (PROJECT_NAME.into(), PROJECT_PATH.into(), 91));
    assert_graph_run_markers(connection);
}

fn assert_graph_run_markers(connection: &Connection) {
    let plan_sha = Sha256::digest(PLAN);
    let run_rows: i64 = connection
        .query_row(
            "SELECT count(*) FROM group_agent_graph_runs
             WHERE id=?1 AND graph_id='graph-legacy' AND run_version=1
               AND status='awaiting_execution_contract' AND source_snapshot_sha256=zeroblob(32)
               AND graph_manifest_sha256=zeroblob(32) AND scheduler_protocol_version=1
               AND plan_blob=?2 AND plan_bytes=length(?2) AND plan_sha256=?3
               AND node_count=1 AND wave_count=1 AND execution_contract_present=0
               AND dispatch_authority_released=0 AND last_event_seq=1 AND journal_bytes=length(?4)
               AND idempotency_key=?5 AND created_at_ms=92",
            params![RUN_ID, PLAN, &plan_sha[..], EVENT, RUN_KEY],
            |row| row.get(0),
        )
        .expect("read historical v9 Graph Run marker");
    assert_eq!(run_rows, 1);
    let event_sha = Sha256::digest(EVENT);
    let event_rows: i64 = connection
        .query_row(
            "SELECT count(*) FROM group_agent_graph_run_events
             WHERE graph_run_id=?1 AND seq=1 AND event_version=1 AND kind='graph_run_prepared'
               AND event_blob=?2 AND event_bytes=length(?2) AND event_sha256=?3 AND created_at_ms=92",
            params![RUN_ID, EVENT, &event_sha[..]],
            |row| row.get(0),
        )
        .expect("read historical v9 Graph Run Event marker");
    assert_eq!(event_rows, 1);
}

pub(super) fn assert_legacy_marker_absent(connection: &Connection) {
    let marker_count: i64 = connection
        .query_row(
            "SELECT count(*) FROM projects WHERE id=?1",
            [PROJECT_ID],
            |row| row.get(0),
        )
        .expect("count v9 checkpoint markers on restored legacy table");
    assert_eq!(marker_count, 0);
}
