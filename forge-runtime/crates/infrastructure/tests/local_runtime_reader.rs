use std::{fs, path::PathBuf};

use forge_runtime_domain::{
    BeginRun, BeginRunWithPrompt, Conversation, ConversationOwner, ConversationScope, HubEntity,
    HubStore, HubStoreError, OwnedRunCursor, OwnedRunStatus, OwnedRunTimelineEventType,
    PROTOCOL_VERSION, Project, RUN_STORE_VERSION, RunExecution, RunLimits, RunOutcome, RunProvider,
    RunStore, RuntimeEvent, RuntimeEventKind,
};
use forge_runtime_infrastructure::{LocalRuntimeReader, SqliteHubStore};
use rusqlite::Connection;
use tempfile::TempDir;

struct Fixture {
    root: TempDir,
    database: PathBuf,
    store: SqliteHubStore,
    project: Project,
}

impl Fixture {
    fn new() -> Self {
        let root = TempDir::new().unwrap();
        let database = root.path().join("state/hub.sqlite3");
        let store = SqliteHubStore::open(&database).unwrap();
        let directory = root.path().join("Project");
        fs::create_dir(&directory).unwrap();
        let project = store
            .open_project(&directory.canonicalize().unwrap())
            .unwrap();
        Self {
            root,
            database,
            store,
            project,
        }
    }

    fn reader(&self) -> LocalRuntimeReader {
        LocalRuntimeReader::open(&self.database, &self.project.path).unwrap()
    }

    fn scope(&self) -> ConversationScope {
        ConversationScope::Project(self.project.id.clone())
    }

    fn session(&self, title: &str) -> Conversation {
        self.store
            .create_conversation(&self.scope(), title, title)
            .unwrap()
    }

    fn run(&self, session: &Conversation, run_id: &str, seeded: bool) {
        let request = BeginRun {
            v: RUN_STORE_VERSION,
            run_id: run_id.into(),
            conversation_id: session.id.clone(),
            prompt_id: format!("prompt-{run_id}"),
            project_id: self.project.id.clone(),
            execution: RunExecution {
                provider: RunProvider::DeterministicRead {
                    path: "README.md".into(),
                },
                system_prompt: "private system content".into(),
                allowed_read_paths: vec!["README.md".into()],
                limits: RunLimits::default(),
            },
            idempotency_key: format!("key-{run_id}"),
            created_at_ms: session.created_at_ms,
        };
        let prompt = "private user content";
        if seeded {
            self.store
                .begin_run_with_prompt(&BeginRunWithPrompt {
                    run: request,
                    prompt_content: prompt.into(),
                    prompt_idempotency_key: format!("prompt-key-{run_id}"),
                })
                .unwrap();
        } else {
            let user = self
                .store
                .append_prompt(&session.id, "user", prompt, run_id)
                .unwrap();
            self.store
                .begin_run(&BeginRun {
                    prompt_id: user.id,
                    ..request
                })
                .unwrap();
        }
    }
}

#[test]
fn open_requires_current_existing_state_and_exact_project_binding() {
    let fixture = Fixture::new();
    let path = &fixture.project.path;
    let missing = fixture.root.path().join("uncreated/hub.sqlite3");
    assert!(LocalRuntimeReader::open(&missing, path).is_err());
    assert!(!missing.parent().unwrap().exists());
    for wrong in [
        path.join("child"),
        path.with_file_name("project"),
        path.join("."),
    ] {
        assert!(LocalRuntimeReader::open(&fixture.database, &wrong).is_err());
    }
    let reader = fixture.reader();
    assert_eq!(reader.project_id(), fixture.project.id);
    assert_eq!(reader.sessions(None, 32).unwrap(), (vec![], false));
    let writer = Connection::open(&fixture.database).unwrap();
    writer
        .execute("UPDATE projects SET canonical_path='moved'", [])
        .unwrap();
    assert!(matches!(
        reader.sessions(None, 32),
        Err(HubStoreError::NotFound {
            entity: HubEntity::Project,
            ..
        })
    ));
    drop(reader);
    writer
        .execute(
            "UPDATE projects SET canonical_path=?1",
            [path.to_str().unwrap()],
        )
        .unwrap();
    writer.pragma_update(None, "user_version", 35).unwrap();
    assert!(LocalRuntimeReader::open(&fixture.database, path).is_err());
    assert_eq!(
        writer
            .pragma_query_value(None, "user_version", |row| row.get::<_, i64>(0))
            .unwrap(),
        35
    );
}

#[test]
fn only_ownerless_project_sessions_and_their_runs_are_visible() {
    let fixture = Fixture::new();
    let local = fixture.session("Local");
    let global = fixture
        .store
        .create_conversation(&ConversationScope::Global, "Global", "g")
        .unwrap();
    let other = fixture
        .store
        .open_project(&fixture.root.path().canonicalize().unwrap())
        .unwrap();
    let foreign = fixture
        .store
        .create_conversation(&ConversationScope::Project(other.id), "Other", "other")
        .unwrap();
    let principal = ConversationOwner {
        issuer: "issuer".into(),
        subject: "subject".into(),
        tenant_id: "tenant".into(),
    };
    let owned = fixture
        .store
        .create_owned_conversation(&principal, &fixture.scope(), "Private", "owned")
        .unwrap();
    fixture.run(&owned, "private", true);
    let reader = fixture.reader();
    let (visible, more) = reader.sessions(None, 1).unwrap();
    assert!(!more);
    assert_eq!(visible.as_slice(), std::slice::from_ref(&local));
    for hidden in [owned, foreign, global] {
        assert!(matches!(
            reader.runs(&hidden.id, None, 1),
            Err(HubStoreError::NotFound { .. })
        ));
        assert!(
            reader
                .sessions(Some((hidden.created_at_ms, &hidden.id)), 1)
                .is_err()
        );
        assert!(reader.events(&hidden.id, "private", 0, 1).is_err());
    }
    assert!(reader.events(&local.id, "private", 0, 1).is_err());
}

#[test]
fn session_and_run_keysets_are_exclusive_and_break_creation_ties_by_id() {
    let fixture = Fixture::new();
    let first = fixture.session("One");
    let second = fixture.session("Two");
    let older = fixture.session("Older");
    let writer = Connection::open(&fixture.database).unwrap();
    writer
        .execute(
            "UPDATE conversations SET created_at_ms=10, updated_at_ms=10",
            [],
        )
        .unwrap();
    writer
        .execute(
            "UPDATE conversations SET created_at_ms=1, updated_at_ms=100 WHERE id=?1",
            [&older.id],
        )
        .unwrap();
    let reader = fixture.reader();
    let (page, more) = reader.sessions(None, 1).unwrap();
    assert!(more);
    let mut tied = [first.id, second.id];
    tied.sort();
    assert_eq!(page[0].id, tied[1]);
    let (page, more) = reader.sessions(Some((10, &tied[1])), 2).unwrap();
    assert!(!more);
    assert_eq!(page[0].id, tied[0]);
    assert_eq!(page[1].title, "Older");
    fixture.run(&older, "run-a", true);
    fixture.run(&older, "run-b", false);
    let newest = reader.runs(&older.id, None, 1).unwrap();
    assert!(newest.has_more);
    assert_eq!(newest.runs[0].run_id, "run-b");
    assert_eq!(newest.runs[0].latest_sequence, 0);
    let (empty, head) = reader.events(&older.id, "run-b", 0, 32).unwrap();
    assert_eq!(head, newest.runs[0]);
    assert_eq!(head.status, OwnedRunStatus::Nonterminal);
    assert!(empty.events.is_empty() && !empty.has_more);
    let next = reader
        .runs(&older.id, newest.next_cursor.as_ref(), 32)
        .unwrap();
    assert_eq!(next.runs[0].run_id, "run-a");
    assert!(!next.has_more && next.next_cursor.is_none());
}

#[test]
fn invalid_limits_foreign_or_fabricated_positions_and_future_sequences_fail() {
    let fixture = Fixture::new();
    let session = fixture.session("One");
    let other = fixture.session("Two");
    fixture.run(&session, "run", true);
    let reader = fixture.reader();
    for limit in [0, 33, usize::MAX] {
        assert!(reader.sessions(None, limit).is_err());
        assert!(reader.runs(&session.id, None, limit).is_err());
        assert!(reader.events(&session.id, "run", 0, limit).is_err());
    }
    for time in [0, u64::MAX] {
        assert!(reader.sessions(Some((time, &session.id)), 1).is_err());
        let key = OwnedRunCursor {
            created_at_ms: time,
            run_id: "run".into(),
        };
        assert!(reader.runs(&session.id, Some(&key), 1).is_err());
    }
    let key = OwnedRunCursor {
        created_at_ms: session.created_at_ms,
        run_id: "run".into(),
    };
    assert!(reader.runs(&other.id, Some(&key), 1).is_err());
    assert!(reader.events(&other.id, "run", 0, 1).is_err());
    for after in [3, u64::MAX] {
        assert!(matches!(
            reader.events(&session.id, "run", after, 1),
            Err(HubStoreError::Conflict { .. })
        ));
    }
}

#[test]
fn live_reader_sees_hot_wal_and_new_commits_with_an_independent_head_summary() {
    let fixture = Fixture::new();
    let mut writer = Connection::open(&fixture.database).unwrap();
    writer.pragma_update(None, "wal_autocheckpoint", 0).unwrap();
    let session = fixture.session("Visible");
    fixture.run(&session, "run", true);
    writer
        .execute("UPDATE conversations SET title='Committed'", [])
        .unwrap();
    assert!(SqliteHubStore::open_existing_current_read_only(&fixture.database).is_err());
    let reader = fixture.reader();
    assert_eq!(reader.sessions(None, 1).unwrap().0[0].title, "Committed");
    let tx = writer.transaction().unwrap();
    tx.execute("UPDATE conversations SET title='Next'", [])
        .unwrap();
    assert_eq!(reader.sessions(None, 1).unwrap().0[0].title, "Committed");
    tx.commit().unwrap();
    assert_eq!(reader.sessions(None, 1).unwrap().0[0].title, "Next");
    check_terminal_head(&fixture, &reader, &session);
}

fn check_terminal_head(fixture: &Fixture, reader: &LocalRuntimeReader, session: &Conversation) {
    let (page, summary) = reader.events(&session.id, "run", 0, 1).unwrap();
    assert!(page.has_more);
    assert_eq!(page.scanned_through_sequence, 1);
    assert_eq!(summary.latest_sequence, 2);
    assert_eq!(summary.status, OwnedRunStatus::Nonterminal);
    let event = RuntimeEvent {
        v: PROTOCOL_VERSION,
        session_id: session.id.clone(),
        run_id: "run".into(),
        seq: 3,
        emitted_at_ms: session.created_at_ms + 1,
        kind: RuntimeEventKind::RunFinished {
            outcome: RunOutcome::Cancelled,
        },
    };
    fixture.store.append_event(&event).unwrap();
    let (page, summary) = reader.events(&session.id, "run", 1, 1).unwrap();
    assert!(page.has_more);
    assert_eq!(
        page.events[0].event_type,
        OwnedRunTimelineEventType::Activity
    );
    assert_eq!(summary.latest_sequence, 3);
    assert_eq!(summary.status, OwnedRunStatus::Cancelled);
    let (last, _) = reader.events(&session.id, "run", 2, 1).unwrap();
    assert_eq!(
        last.events[0].event_type,
        OwnedRunTimelineEventType::RunFinished
    );
    assert!(!last.has_more);
    let (empty, _) = reader.events(&session.id, "run", 3, 1).unwrap();
    assert!(empty.events.is_empty());
    assert!(
        !serde_json::to_string(&(page, summary))
            .unwrap()
            .contains("private")
    );
}

#[test]
fn corrupted_envelopes_and_cross_project_runs_cannot_escape_the_scope() {
    let fixture = Fixture::new();
    let session = fixture.session("One");
    fixture.run(&session, "run", true);
    let reader = fixture.reader();
    let writer = Connection::open(&fixture.database).unwrap();
    writer
        .execute(
            "UPDATE run_events SET event_json=json_set(event_json,'$.run_id','other') WHERE seq=1",
            [],
        )
        .unwrap();
    assert!(matches!(
        reader.events(&session.id, "run", 0, 1),
        Err(HubStoreError::Corrupt { .. })
    ));
    let other = fixture
        .store
        .open_project(&fixture.root.path().canonicalize().unwrap())
        .unwrap();
    writer
        .execute("UPDATE runs SET project_id=?1", [other.id])
        .unwrap();
    assert!(reader.runs(&session.id, None, 32).unwrap().runs.is_empty());
    assert!(matches!(
        reader.events(&session.id, "run", 1, 1),
        Err(HubStoreError::NotFound { .. })
    ));
}

#[test]
fn cold_reader_keeps_immutable_run_list_and_show_available() {
    let fixture = Fixture::new();
    let session = fixture.session("One");
    fixture.run(&session, "run", true);
    let reader = fixture.reader();
    assert_eq!(reader.sessions(None, 1).unwrap().0[0].id, session.id);
    assert_eq!(reader.runs(&session.id, None, 1).unwrap().runs.len(), 1);
    assert_eq!(
        reader
            .events(&session.id, "run", 0, 32)
            .unwrap()
            .0
            .events
            .len(),
        2
    );
    drop(reader);
    let immutable = SqliteHubStore::open_existing_current_read_only(&fixture.database).unwrap();
    assert_eq!(
        immutable.list_runs(Some(&session.id), 1).unwrap()[0].run_id,
        "run"
    );
    assert_eq!(immutable.inspect_run("run").unwrap().events.len(), 2);
}

#[test]
fn cold_reader_reloads_after_checkpoint_and_switches_to_a_live_writer() {
    let fixture = Fixture::new();
    let reader = fixture.reader();
    assert!(reader.sessions(None, 32).unwrap().0.is_empty());
    let session = fixture.session("One");
    fixture.run(&session, "run", true);
    assert_eq!(
        reader
            .events(&session.id, "run", 0, 32)
            .unwrap()
            .1
            .latest_sequence,
        2
    );
    let writer = Connection::open(&fixture.database).unwrap();
    writer
        .execute("UPDATE conversations SET title='Hot'", [])
        .unwrap();
    assert!(SqliteHubStore::open_existing_current_read_only(&fixture.database).is_err());
    assert_eq!(reader.sessions(None, 32).unwrap().0[0].title, "Hot");
    writer
        .execute("UPDATE conversations SET title='Latest'", [])
        .unwrap();
    assert_eq!(reader.sessions(None, 32).unwrap().0[0].title, "Latest");
    // Close the last writer, then start a new WAL generation. A reader
    // holding a stale handle must never return the previous visibility.
    drop(writer);
    SqliteHubStore::open_existing_current_read_only(&fixture.database).unwrap();
    let writer = Connection::open(&fixture.database).unwrap();
    writer
        .execute(
            "INSERT INTO conversation_owners VALUES (?1, 'issuer', 'subject', 'tenant', 1)",
            [&session.id],
        )
        .unwrap();
    assert!(reader.sessions(None, 32).unwrap().0.is_empty());
    assert!(reader.runs(&session.id, None, 32).is_err());
    assert!(reader.events(&session.id, "run", 2, 32).is_err());
}

#[test]
fn a_local_run_must_not_reference_an_owned_conversations_prompt() {
    let fixture = Fixture::new();
    let local = fixture.session("Local");
    fixture.run(&local, "seeded", true);
    fixture.run(&local, "empty", false);
    let principal = ConversationOwner {
        issuer: "issuer".into(),
        subject: "subject".into(),
        tenant_id: "tenant".into(),
    };
    let private = fixture
        .store
        .create_owned_conversation(&principal, &fixture.scope(), "Private", "private")
        .unwrap();
    fixture.run(&private, "foreign", true);
    let writer = Connection::open(&fixture.database).unwrap();
    writer
        .execute(
            "UPDATE runs SET prompt_id='prompt-foreign' WHERE conversation_id=?1",
            [&local.id],
        )
        .unwrap();
    let reader = fixture.reader();
    assert!(matches!(
        reader.runs(&local.id, None, 32),
        Err(HubStoreError::Corrupt { .. })
    ));
    for id in ["seeded", "empty"] {
        assert!(matches!(
            reader.events(&local.id, id, 0, 32),
            Err(HubStoreError::Corrupt { .. })
        ));
    }
    let page = fixture
        .store
        .owned_run_page(&principal, &private.id, None, 1)
        .unwrap();
    assert_eq!(page.runs[0].run_id, "foreign");
    verify_missing_prompt(&writer, &reader, &local);
}

fn verify_missing_prompt(writer: &Connection, reader: &LocalRuntimeReader, local: &Conversation) {
    writer.pragma_update(None, "foreign_keys", false).unwrap();
    writer
        .execute(
            "UPDATE runs SET prompt_id='absent' WHERE conversation_id=?1",
            [&local.id],
        )
        .unwrap();
    assert!(matches!(
        reader.runs(&local.id, None, 32),
        Err(HubStoreError::Corrupt { .. })
    ));
    assert!(matches!(
        reader.events(&local.id, "seeded", 0, 32),
        Err(HubStoreError::Corrupt { .. })
    ));
}

#[cfg(unix)]
#[test]
fn stable_truncated_wal_remains_corrupt() {
    use std::os::unix::fs::PermissionsExt;
    let fixture = Fixture::new();
    let reader = fixture.reader();
    for (suffix, size) in [("wal", 1), ("shm", 32_768)] {
        let path = fixture.database.with_extension(format!("sqlite3-{suffix}"));
        fs::write(&path, vec![0; size]).unwrap();
        fs::set_permissions(&path, fs::Permissions::from_mode(0o600)).unwrap();
    }
    let error = reader.sessions(None, 32).unwrap_err();
    assert!(matches!(error, HubStoreError::Corrupt { .. }));
}
