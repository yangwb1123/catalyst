use std::fs;

use crate::runtime_domain::{
    BeginRun, BeginRunWithPrompt, ConversationScope, HubStore, RUN_STORE_VERSION, RunExecution,
    RunLimits, RunProvider, RunRecord, RunStore,
};
use rusqlite::{Connection, types::ValueRef};
use sha2::{Digest, Sha256};
use tempfile::TempDir;

use super::SqliteHubStore;

pub(super) struct Fixture {
    _root: TempDir,
    pub store: SqliteHubStore,
    pub request: BeginRunWithPrompt,
    pub record: RunRecord,
}

impl Fixture {
    pub fn new() -> Self {
        Self::with_prompt("inspect README")
    }

    pub fn with_prompt(prompt: &str) -> Self {
        let root = TempDir::new().unwrap();
        let path = root.path().join("project");
        fs::create_dir(&path).unwrap();
        let store = SqliteHubStore::open(root.path().join("state/hub.sqlite3")).unwrap();
        let project = store.open_project(&path.canonicalize().unwrap()).unwrap();
        let conversation = store
            .create_conversation(
                &ConversationScope::Project(project.id.clone()),
                "Run payload limits",
                "conversation-key",
            )
            .unwrap();
        let request = BeginRunWithPrompt {
            run: BeginRun {
                v: RUN_STORE_VERSION,
                run_id: "payload-run".into(),
                conversation_id: conversation.id,
                prompt_id: "payload-prompt".into(),
                project_id: project.id,
                execution: execution(),
                idempotency_key: "payload-run-key".into(),
                created_at_ms: crate::sqlite_hub::rows::now_ms().unwrap(),
            },
            prompt_content: prompt.into(),
            prompt_idempotency_key: "payload-prompt-key".into(),
        };
        let record = store.begin_run_with_prompt(&request).unwrap().run;
        Self {
            _root: root,
            store,
            request,
            record,
        }
    }

    pub fn connection(&self) -> Connection {
        let connection = self.store.connect_run().unwrap();
        connection
            .pragma_update(None, "ignore_check_constraints", true)
            .unwrap();
        connection
    }
}

fn execution() -> RunExecution {
    RunExecution {
        provider: RunProvider::DeterministicRead {
            path: "README.md".into(),
        },
        system_prompt: "Read only the selected workspace.".into(),
        allowed_read_paths: vec!["README.md".into()],
        limits: RunLimits::default(),
    }
}

pub(super) fn corrupt_text(connection: &Connection, table: &str, column: &str, bytes: usize) {
    let predicate = if table == "run_events" {
        " WHERE seq=2"
    } else {
        ""
    };
    connection
        .execute(
            &format!("UPDATE {table} SET {column}=CAST(X'80'||zeroblob(?1) AS TEXT){predicate}"),
            [i64::try_from(bytes - 1).unwrap()],
        )
        .unwrap();
    let actual: (String, i64) = connection
        .query_row(
            &format!(
                "SELECT typeof({column}),length(CAST({column} AS BLOB)) FROM {table}{predicate}"
            ),
            [],
            |row| Ok((row.get(0)?, row.get(1)?)),
        )
        .unwrap();
    assert_eq!(actual, ("text".into(), i64::try_from(bytes).unwrap()));
}

/// Raw typed hashes avoid decoding poisoned UTF-8/JSON or copying large columns.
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
