use super::*;
use crate::runtime_domain::{
    MAX_PROMPT_CONTENT_BYTES, MAX_RUN_CURSOR_JSON_BYTES, MAX_RUN_EVENT_JSON_BYTES, MAX_RUN_EVENTS,
    MAX_RUN_EXECUTION_JSON_BYTES,
};
use rusqlite::types::ValueRef;
use sha2::{Digest, Sha256};

#[derive(Clone, Copy, Debug)]
pub(super) enum Oversize {
    Execution,
    Cursor,
    Event,
    EventCount,
    Journal,
    Prompt,
}

pub(super) fn prepare(fixture: &Fixture) -> crate::runtime_domain::RunRecord {
    fixture
        .store
        .prepare_intent_run(&fixture.request)
        .unwrap()
        .result
        .run
}

pub(super) fn corrupt_size(connection: &Connection, run_id: &str, kind: Oversize) {
    let (sql, maximum) = match kind {
        Oversize::Execution => (
            "UPDATE runs SET execution_json=CAST(zeroblob(?2) AS TEXT) WHERE id=?1",
            MAX_RUN_EXECUTION_JSON_BYTES,
        ),
        Oversize::Cursor => (
            "UPDATE runs SET cursor_json=CAST(zeroblob(?2) AS TEXT) WHERE id=?1",
            MAX_RUN_CURSOR_JSON_BYTES,
        ),
        Oversize::Event => (
            "UPDATE run_events SET event_json=CAST(zeroblob(?2) AS TEXT)
             WHERE run_id=?1 AND seq=2",
            MAX_RUN_EVENT_JSON_BYTES,
        ),
        Oversize::Prompt => (
            "UPDATE prompts SET content=CAST(zeroblob(?2) AS TEXT)
             WHERE id=(SELECT prompt_id FROM runs WHERE id=?1)",
            MAX_PROMPT_CONTENT_BYTES,
        ),
        Oversize::EventCount => {
            insert_events(connection, run_id, 3, MAX_RUN_EVENTS + 1, 2);
            return;
        }
        Oversize::Journal => {
            insert_events(connection, run_id, 3, 34, MAX_RUN_EVENT_JSON_BYTES);
            return;
        }
    };
    connection
        .execute(sql, params![run_id, i64::try_from(maximum + 1).unwrap()])
        .unwrap();
}

pub(super) fn insert_events(
    connection: &Connection,
    run_id: &str,
    first: usize,
    last: usize,
    bytes: usize,
) {
    connection
        .execute(
            "WITH RECURSIVE numbers(n) AS (
             SELECT ?2 UNION ALL SELECT n+1 FROM numbers WHERE n<?3)
             INSERT INTO run_events(run_id,seq,event_json)
             SELECT ?1,n,CAST(zeroblob(?4) AS TEXT) FROM numbers",
            params![
                run_id,
                i64::try_from(first).unwrap(),
                i64::try_from(last).unwrap(),
                i64::try_from(bytes).unwrap()
            ],
        )
        .unwrap();
}

pub(super) fn add_lineage(connection: &Connection, run_id: &str) {
    connection
        .pragma_update(None, "foreign_keys", false)
        .unwrap();
    connection
        .execute(
            "INSERT INTO run_lineages VALUES (?1,1,'branch','root_input',
             'missing-parent',1,zeroblob(32),zeroblob(32),0)",
            [run_id],
        )
        .unwrap();
}

pub(super) fn clone_corrupt_run(connection: &Connection, run_id: &str, new_key: &str) {
    connection
        .execute(
            "INSERT INTO runs(id,conversation_id,prompt_id,project_id,execution_json,
             cursor_json,journal_bytes,idempotency_key,protocol_version,created_at_ms)
             SELECT 'other-run',conversation_id,prompt_id,project_id,
             CAST(zeroblob(?3) AS TEXT),cursor_json,journal_bytes,?2,
             protocol_version,created_at_ms FROM runs WHERE id=?1",
            params![
                run_id,
                new_key,
                i64::try_from(MAX_RUN_EXECUTION_JSON_BYTES + 1).unwrap()
            ],
        )
        .unwrap();
}

/// Hash raw typed values one row at a time, including deliberately invalid JSON.
pub(super) fn state_digest(connection: &Connection) -> [u8; 32] {
    let tables: Vec<String> = connection
        .prepare("SELECT name FROM sqlite_master WHERE type='table' ORDER BY name")
        .unwrap()
        .query_map([], |row| row.get(0))
        .unwrap()
        .collect::<Result<_, _>>()
        .unwrap();
    let mut state = Sha256::new();
    for table in tables {
        hash_bytes(&mut state, table.as_bytes());
        let mut statement = connection
            .prepare(&format!("SELECT * FROM \"{}\"", table.replace('"', "\"\"")))
            .unwrap();
        let columns = statement.column_count();
        let mut rows = statement.query([]).unwrap();
        let mut digests = Vec::new();
        while let Some(row) = rows.next().unwrap() {
            digests.push(row_digest(row, columns));
        }
        digests.sort_unstable();
        for digest in digests {
            state.update(digest);
        }
    }
    state.finalize().into()
}

fn row_digest(row: &rusqlite::Row<'_>, columns: usize) -> [u8; 32] {
    let mut digest = Sha256::new();
    for index in 0..columns {
        match row.get_ref(index).unwrap() {
            ValueRef::Null => digest.update([0]),
            ValueRef::Integer(value) => {
                digest.update([1]);
                digest.update(value.to_le_bytes());
            }
            ValueRef::Real(value) => {
                digest.update([2]);
                digest.update(value.to_bits().to_le_bytes());
            }
            ValueRef::Text(value) => {
                digest.update([3]);
                hash_bytes(&mut digest, value);
            }
            ValueRef::Blob(value) => {
                digest.update([4]);
                hash_bytes(&mut digest, value);
            }
        }
    }
    digest.finalize().into()
}

fn hash_bytes(digest: &mut Sha256, bytes: &[u8]) {
    digest.update(u64::try_from(bytes.len()).unwrap().to_le_bytes());
    digest.update(bytes);
}
