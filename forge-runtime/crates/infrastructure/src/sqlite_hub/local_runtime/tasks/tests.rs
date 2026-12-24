use std::fs;

use super::*;
use crate::{
    runtime_domain::{
        BeginRun, BeginRunWithPrompt, Conversation, ConversationScope, HubStore,
        MAX_RUN_EVENT_JSON_BYTES, OwnedRunStatus, PROTOCOL_VERSION, Project, RUN_STORE_VERSION,
        RunExecution, RunLimits, RunOutcome, RunProvider, RunStore, RuntimeEvent, RuntimeEventKind,
    },
    sqlite_hub::SqliteHubStore,
};
use tempfile::TempDir;

struct Fixture {
    _root: TempDir,
    store: SqliteHubStore,
    project: Project,
    reader: LocalRuntimeReader,
}

impl Fixture {
    fn new() -> Self {
        let root = TempDir::new().unwrap();
        let store = SqliteHubStore::open(root.path().join("state/hub.sqlite3")).unwrap();
        let project = store
            .open_project(&root.path().canonicalize().unwrap())
            .unwrap();
        let reader = LocalRuntimeReader::open(&store.database_path, &project.path).unwrap();
        Self {
            _root: root,
            store,
            project,
            reader,
        }
    }

    fn session(&self, title: &str) -> Conversation {
        self.store
            .create_local_session(&self.project, title, title)
            .unwrap()
    }

    fn run(&self, session: &Conversation, id: &str, time: u64) {
        self.store
            .begin_run_with_prompt(&request(session, id, time))
            .unwrap();
    }

    fn page(&self, before: Option<&OwnedRunCursor>, limit: usize) -> (Vec<LocalTask>, bool) {
        self.reader.tasks(before, limit).unwrap()
    }

    fn reject(&self, time: u64, id: &str) {
        let key = OwnedRunCursor {
            run_id: id.into(),
            created_at_ms: time,
        };
        assert!(matches!(
            self.reader.tasks(Some(&key), 1),
            Err(HubStoreError::Conflict { .. })
        ));
    }
}

fn request(session: &Conversation, id: &str, time: u64) -> BeginRunWithPrompt {
    let ConversationScope::Project(project_id) = &session.scope else {
        panic!("expected project")
    };
    BeginRunWithPrompt {
        run: BeginRun {
            v: RUN_STORE_VERSION,
            run_id: id.into(),
            prompt_id: format!("prompt-{id}"),
            conversation_id: session.id.clone(),
            project_id: project_id.clone(),
            created_at_ms: time,
            idempotency_key: format!("run-key-{id}"),
            execution: RunExecution {
                provider: RunProvider::DeterministicRead {
                    path: "README.md".into(),
                },
                allowed_read_paths: vec!["README.md".into()],
                system_prompt: "Private system prompt".into(),
                limits: RunLimits::default(),
            },
        },
        prompt_content: "Private user prompt".into(),
        prompt_idempotency_key: format!("prompt-key-{id}"),
    }
}

fn cursor(task: &LocalTask) -> OwnedRunCursor {
    OwnedRunCursor {
        created_at_ms: task.summary.created_at_ms,
        run_id: task.summary.run_id.clone(),
    }
}

#[test]
fn project_tasks_interleave_sessions_with_a_stable_exclusive_key() {
    let f = Fixture::new();
    assert_eq!(f.page(None, 32), (vec![], false));
    let first = f.session("One");
    let second = f.session("Two");
    let time = second.created_at_ms;
    f.run(&first, "zz", time);
    f.run(&second, "aa", time + 1);
    f.run(&first, "bb", time + 1);
    let (tasks, more) = f.page(None, 1);
    assert!(more);
    assert_eq!(tasks.len(), 1);
    assert_eq!(tasks[0].summary.run_id, "bb");
    assert_eq!(tasks[0].conversation_id, first.id);
    assert_eq!(tasks[0].title, "One");
    assert_eq!(tasks[0].summary.latest_sequence, 2);
    assert!(!tasks[0].control);
    f.run(&second, "newer", time + 2);
    let (rest, more) = f.page(Some(&cursor(&tasks[0])), 2);
    assert!(!more);
    assert_eq!(rest.len(), 2);
    assert_eq!(rest[0].summary.run_id, "aa");
    assert_eq!(rest[0].title, "Two");
    assert_eq!(rest[0].conversation_id, second.id);
    assert_eq!(rest[1].summary.run_id, "zz");
    assert_eq!(f.page(Some(&cursor(&rest[1])), 1), (vec![], false));
    assert_eq!(f.page(None, 1).0[0].summary.run_id, "newer");
}

#[test]
fn each_snapshot_rechecks_ownership_and_project_for_rows_and_cursor() {
    let f = Fixture::new();
    let first = f.session("One");
    let second = f.session("Two");
    let other = f.store.open_project(&f.project.path.join("other")).unwrap();
    let foreign = f
        .store
        .create_local_session(&other, "Other", "other")
        .unwrap();
    let time = foreign.created_at_ms;
    f.run(&foreign, "outside", time + 2);
    f.run(&first, "latest", time + 1);
    f.run(&second, "older", time);
    assert_eq!(f.page(None, 32).0.len(), 2);
    f.reject(time + 2, "outside");
    let writer = f.store.connect().unwrap();
    writer
        .execute(
            "INSERT INTO conversation_owners VALUES(?1,'issuer','subject','tenant',1)",
            [&first.id],
        )
        .unwrap();
    f.reject(time + 1, "latest");
    let (tasks, more) = f.page(None, 32);
    assert_eq!(tasks.len(), 1);
    assert!(!more);
    assert_eq!(tasks[0].summary.run_id, "older");
    writer
        .execute(
            "UPDATE runs SET project_id=?1 WHERE id='older'",
            [&other.id],
        )
        .unwrap();
    f.reject(time, "older");
    assert!(f.page(None, 32).0.is_empty());
    writer
        .execute(
            "UPDATE projects SET canonical_path='moved' WHERE id=?1",
            [&f.project.id],
        )
        .unwrap();
    assert!(matches!(
        f.reader.tasks(None, 1),
        Err(HubStoreError::NotFound { .. })
    ));
}

#[test]
fn global_or_group_sessions_never_contribute_runs_with_a_matching_project_column() {
    let f = Fixture::new();
    let session = f.session("Scoped");
    f.run(&session, "local", session.created_at_ms);
    let writer = f.store.connect().unwrap();
    for (kind, id) in [("global", None), ("group", Some(f.project.id.as_str()))] {
        writer
            .execute(
                "UPDATE conversations SET scope_kind=?1,scope_id=?2 WHERE id=?3",
                params![kind, id, &session.id],
            )
            .unwrap();
        f.reject(session.created_at_ms, "local");
        assert_eq!(f.page(None, 1), (vec![], false));
    }
}

#[test]
fn hidden_wrongly_bound_or_invalid_cursor_positions_cannot_skip_tasks() {
    let f = Fixture::new();
    let session = f.session("One");
    let other = f.session("Two");
    let time = other.created_at_ms;
    f.run(&session, "good", time);
    for limit in [0, 33, usize::MAX] {
        assert!(f.reader.tasks(None, limit).is_err());
    }
    f.reject(time + 1, "good");
    f.reject(u64::MAX, "good");
    f.reject(time, "missing");
    f.reject(time, "");
    let writer = f.store.connect().unwrap();
    writer
        .execute("UPDATE prompts SET conversation_id=?1", [&other.id])
        .unwrap();
    f.reject(time, "good");
    assert!(matches!(
        f.reader.tasks(None, 32),
        Err(HubStoreError::Corrupt { .. })
    ));
    writer
        .execute(
            "UPDATE prompts SET conversation_id=?1, role='assistant'",
            [&session.id],
        )
        .unwrap();
    f.reject(time, "good");
    assert!(matches!(
        f.reader.tasks(None, 32),
        Err(HubStoreError::Corrupt { .. })
    ));
}

#[test]
fn the_control_marker_and_control_reader_agree_on_both_keys_and_exact_run_id() {
    let f = Fixture::new();
    let session = f.session("One");
    for (digit, count) in [("a", 64), ("b", 64), ("c", 64), ("D", 64), ("e", 63)] {
        let suffix = digit.repeat(count);
        let id = format!("rt1-{suffix}");
        let mut job = request(&session, &id, session.created_at_ms);
        if digit != "b" {
            job.run.idempotency_key = format!("runtime-run-{suffix}");
        }
        if digit != "c" {
            job.prompt_idempotency_key = format!("runtime-prompt-{suffix}");
        }
        f.store.begin_local_run(&f.project, &job).unwrap();
    }
    let (tasks, more) = f.page(None, 32);
    assert_eq!(tasks.len(), 5);
    assert!(!more);
    for task in &tasks {
        let run = &task.summary.run_id;
        assert_eq!(task.control, run.starts_with("rt1-a"));
        assert_eq!(
            task.control,
            f.reader.control_result(&session.id, run).is_ok()
        );
    }
}

#[test]
fn budget_exhaustion_continues_at_the_last_returned_task() {
    let f = Fixture::new();
    let first = f.session("One");
    let second = f.session("Two");
    let time = second.created_at_ms;
    f.run(&first, "first", time + 1);
    f.run(&second, "second", time);
    let writer = f.store.connect().unwrap();
    // Valid trailing JSON whitespace counts against the source byte budget.
    writer
        .execute(
            "UPDATE run_events SET event_json=event_json || ?1 WHERE seq=2",
            [" ".repeat(MAX_RUN_EVENT_JSON_BYTES / 2)],
        )
        .unwrap();
    let (tasks, more) = f.page(None, 32);
    assert!(more);
    assert_eq!(tasks.len(), 1);
    assert_eq!(tasks[0].summary.run_id, "first");
    let (rest, more) = f.page(Some(&cursor(&tasks[0])), 32);
    assert!(!more);
    assert_eq!(rest.len(), 1);
    assert_eq!(rest[0].summary.run_id, "second");
    writer
        .execute(
            "UPDATE run_events SET event_json=event_json || ?1 WHERE seq=2",
            [" ".repeat(MAX_RUN_EVENT_JSON_BYTES / 2)],
        )
        .unwrap();
    assert!(matches!(
        f.reader.tasks(None, 32),
        Err(HubStoreError::Corrupt { .. })
    ));
}

#[test]
fn cold_pages_leave_the_hub_immutable_and_use_the_latest_summary() {
    let f = Fixture::new();
    let session = f.session("One");
    let time = session.created_at_ms;
    f.run(&session, "read", time);
    assert_eq!(
        f.page(None, 1).0[0].summary.status,
        OwnedRunStatus::Nonterminal
    );
    f.store
        .append_event(&RuntimeEvent {
            v: PROTOCOL_VERSION,
            run_id: "read".into(),
            session_id: session.id.clone(),
            seq: 3,
            emitted_at_ms: time + 1,
            kind: RuntimeEventKind::RunFinished {
                outcome: RunOutcome::Cancelled,
            },
        })
        .unwrap();
    let db = &f.store.database_path;
    let before = fs::read(db).unwrap();
    let (tasks, more) = f.page(None, 32);
    assert!(!more);
    assert_eq!(tasks[0].summary.status, OwnedRunStatus::Cancelled);
    assert_eq!(tasks[0].summary.latest_sequence, 3);
    assert_eq!(fs::read(db).unwrap(), before);
    for suffix in ["-wal", "-shm", "-journal"] {
        assert!(!db.with_file_name(format!("hub.sqlite3{suffix}")).exists());
    }
}

#[test]
fn oversized_or_blank_session_titles_fail_closed() {
    let f = Fixture::new();
    let session = f.session("Title");
    f.run(&session, "title-run", session.created_at_ms);
    let writer = f.store.connect().unwrap();
    for title in ["é".repeat(129), " ".into()] {
        writer
            .execute("UPDATE conversations SET title=?1", [title])
            .unwrap();
        assert!(matches!(
            f.reader.tasks(None, 1),
            Err(HubStoreError::Corrupt { .. })
        ));
    }
}
