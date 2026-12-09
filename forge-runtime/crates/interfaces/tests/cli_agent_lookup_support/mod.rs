use std::{path::PathBuf, process::Output, sync::Arc};

use forge_runtime_application::HubService;
use forge_runtime_domain::{ConversationOwner, ConversationScope};
use forge_runtime_infrastructure::SqliteHubStore;
use rusqlite::{Connection, types::Value};
use tempfile::TempDir;

use crate::e2e_support::{invoke_keyed_agent, invoke_keyed_agent_json};

mod responses;
use responses::Responses;

const KEY: &str = "exact-agent-lookup-key";
const PROMPT: &str = "inspect the selected session";
pub(super) type DatabaseState = Vec<(String, Vec<Vec<Value>>)>;

pub(super) struct Fixture {
    _root: TempDir,
    pub(super) state: PathBuf,
    pub(super) project: PathBuf,
    pub(super) other_project: PathBuf,
    pub(super) project_id: String,
    pub(super) other_project_id: String,
    pub(super) session_id: String,
    pub(super) group_id: String,
    server: Responses,
}

impl Fixture {
    pub(super) fn new() -> Self {
        let root = TempDir::new().expect("isolated Agent lookup fixture");
        let project = root.path().join("project");
        let other_project = root.path().join("other-project");
        let state = root.path().join("state");
        for path in [&project, &other_project, &state] {
            std::fs::create_dir(path).expect("create fixture directory");
        }
        let store = Arc::new(SqliteHubStore::open(state.join("hub.sqlite3")).unwrap());
        let hub = HubService::new(store);
        let project_id = hub.open_project(&project).unwrap().id;
        let other_project_id = hub.open_project(&other_project).unwrap().id;
        let group_id = hub
            .create_group("unrelated group", "other-group-key")
            .unwrap()
            .id;
        let session_id = hub
            .create_session(
                &ConversationScope::Project(project_id.clone()),
                "Forge Dev Agent",
                &format!("forge-dev-agent-session:{project_id}"),
            )
            .unwrap()
            .id;
        Self {
            _root: root,
            state,
            project,
            other_project,
            project_id,
            other_project_id,
            session_id,
            group_id,
            server: Responses::start(),
        }
    }

    pub(super) fn completed() -> Self {
        let fixture = Self::new();
        assert_completed(&fixture.invoke(None));
        fixture.assert_run_counts(1, 2);
        fixture
    }

    pub(super) fn invoke(&self, selected: Option<&str>) -> Output {
        self.invoke_at(&self.project, selected)
    }

    #[allow(dead_code)]
    pub(super) fn invoke_json(&self) -> Output {
        invoke_keyed_agent_json(
            &self.server.endpoint,
            &self.state,
            &self.project,
            KEY,
            &["--model", "offline-test-model"],
            PROMPT,
        )
    }

    pub(super) fn invoke_at(&self, project: &std::path::Path, selected: Option<&str>) -> Output {
        let mut options = vec!["--model", "offline-test-model"];
        if let Some(id) = selected {
            options.extend(["--session", id]);
        }
        invoke_keyed_agent(
            &self.server.endpoint,
            &self.state,
            project,
            KEY,
            &options,
            PROMPT,
        )
    }

    pub(super) fn session(&self, scope: &ConversationScope, key: &str) -> String {
        self.hub()
            .create_session(scope, "custom session title", key)
            .unwrap()
            .id
    }

    pub(super) fn owned_session(&self) -> String {
        self.hub()
            .create_owned_conversation(
                &ConversationOwner {
                    issuer: "https://identity.example".into(),
                    subject: "local-account".into(),
                    tenant_id: "tenant-1".into(),
                },
                &ConversationScope::Project(self.project_id.clone()),
                "Owned custom title",
                "owned-session-key",
            )
            .unwrap()
            .id
    }

    fn hub(&self) -> HubService {
        HubService::new(Arc::new(
            SqliteHubStore::open(self.state.join("hub.sqlite3")).unwrap(),
        ))
    }

    pub(super) fn mutate(&self, sql: &str, id: &str) {
        assert_eq!(
            self.database()
                .execute(sql, [id])
                .expect("fixture mutation"),
            1
        );
    }

    pub(super) fn remove_original_session(&self) {
        let connection = self.database();
        connection
            .pragma_update(None, "foreign_keys", false)
            .unwrap();
        assert_eq!(
            connection
                .execute(
                    "DELETE FROM conversations WHERE id = ?1",
                    [&self.session_id]
                )
                .unwrap(),
            1
        );
    }

    pub(super) fn snapshot(&self) -> DatabaseState {
        let connection = self.database();
        let mut names = connection.prepare(
            "SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name",
        ).unwrap();
        names
            .query_map([], |row| row.get::<_, String>(0))
            .unwrap()
            .map(|name| {
                let name = name.unwrap();
                let rows = raw_rows(&connection, &name);
                (name, rows)
            })
            .collect()
    }

    pub(super) fn assert_run_counts(&self, runs: i64, prompts: i64) {
        for (table, expected) in [("runs", runs), ("prompts", prompts)] {
            let count: i64 = self
                .database()
                .query_row(&format!("SELECT count(*) FROM {table}"), [], |row| {
                    row.get(0)
                })
                .unwrap();
            assert_eq!(count, expected, "{table} row count");
        }
    }

    pub(super) fn assert_run_session(&self, session: &str) {
        let stored: String = self
            .database()
            .query_row("SELECT conversation_id FROM runs", [], |row| row.get(0))
            .unwrap();
        assert_eq!(stored, session);
    }

    pub(super) fn finish(self, expected_requests: usize) {
        assert_eq!(
            self.server.finish(),
            expected_requests,
            "model request count"
        );
    }

    fn database(&self) -> Connection {
        Connection::open(self.state.join("hub.sqlite3")).expect("fixture SQL connection")
    }
}

fn raw_rows(connection: &Connection, table: &str) -> Vec<Vec<Value>> {
    assert!(
        table
            .bytes()
            .all(|byte| byte.is_ascii_alphanumeric() || byte == b'_')
    );
    let query = format!("SELECT * FROM {table}");
    let columns = connection.prepare(&query).unwrap().column_count();
    let order = (1..=columns)
        .map(|index| index.to_string())
        .collect::<Vec<_>>()
        .join(",");
    connection
        .prepare(&format!("{query} ORDER BY {order}"))
        .unwrap()
        .query_map([], |row| {
            (0..columns)
                .map(|column| row.get::<_, Value>(column))
                .collect()
        })
        .unwrap()
        .map(Result::unwrap)
        .collect()
}

pub(super) fn assert_completed(output: &Output) {
    assert!(
        output.status.success(),
        "{}",
        String::from_utf8_lossy(&output.stderr)
    );
    let stdout = String::from_utf8_lossy(&output.stdout);
    assert!(
        stdout.contains("[assistant] exact lookup answer"),
        "{stdout}"
    );
    assert!(stdout.contains("[run] completed"), "{stdout}");
}

pub(super) fn assert_rejected(output: &Output, expected: &str) {
    assert!(!output.status.success(), "unexpected successful Agent");
    let stderr = String::from_utf8_lossy(&output.stderr);
    assert!(stderr.contains(expected), "expected {expected:?}: {stderr}");
}
