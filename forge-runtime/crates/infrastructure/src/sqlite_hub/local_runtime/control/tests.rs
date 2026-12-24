use super::*;
use crate::runtime_domain::{
    BeginRun, BeginRunDisposition, ConversationOwner, HubStore, Message, PROTOCOL_VERSION,
    RUN_STORE_VERSION, RunLimits, RunStore, RuntimeEvent, RuntimeEventKind, WorkspaceIdentity,
};
use tempfile::TempDir;

struct Fixture {
    _root: TempDir,
    store: SqliteHubStore,
    project: Project,
    session: Conversation,
}

impl Fixture {
    fn new() -> Self {
        let root = TempDir::new().unwrap();
        let store = SqliteHubStore::open(root.path().join("state/hub.sqlite3")).unwrap();
        let project = store
            .open_project(&root.path().canonicalize().unwrap())
            .unwrap();
        let session = store
            .create_local_session(&project, "Test", "session-key")
            .unwrap();
        Self {
            _root: root,
            store,
            project,
            session,
        }
    }

    fn request(&self) -> BeginRunWithPrompt {
        BeginRunWithPrompt {
            run: BeginRun {
                v: RUN_STORE_VERSION,
                run_id: "run-local".into(),
                conversation_id: self.session.id.clone(),
                prompt_id: "prompt-local".into(),
                project_id: self.project.id.clone(),
                execution: RunExecution {
                    provider: RunProvider::DeterministicRead {
                        path: "README.md".into(),
                    },
                    allowed_read_paths: vec!["README.md".into()],
                    system_prompt: "Read only".into(),
                    limits: RunLimits::default(),
                },
                idempotency_key: "run-key".into(),
                created_at_ms: self.session.created_at_ms + 1,
            },
            prompt_content: "Read this".into(),
            prompt_idempotency_key: "prompt-key".into(),
        }
    }

    fn counts(&self) -> (i64, i64, i64, i64, i64) {
        self.store.connect().unwrap().query_row(
            "SELECT (SELECT count(*) FROM conversations), (SELECT count(*) FROM conversation_changes),
                    (SELECT count(*) FROM prompts), (SELECT count(*) FROM runs),
                    (SELECT count(*) FROM run_events)",
            [],
            |r| Ok((r.get(0)?, r.get(1)?, r.get(2)?, r.get(3)?, r.get(4)?)),
        ).unwrap()
    }

    fn check(&self) -> Result<(), HubStoreError> {
        self.store
            .check_local_scope(&self.project, &self.session.id, Some("run-local"))
    }

    fn add_owner(&self) -> Connection {
        let writer = self.store.connect().unwrap();
        writer.execute(
            "INSERT INTO conversation_owners(conversation_id,issuer,subject,tenant_id,created_at_ms)
             VALUES (?1,'issuer','subject','tenant',0)", [&self.session.id],
        ).unwrap();
        writer
    }

    fn event(&self, seq: u64, kind: RuntimeEventKind) {
        self.store
            .append_event(&RuntimeEvent {
                v: PROTOCOL_VERSION,
                session_id: self.session.id.clone(),
                run_id: "run-local".into(),
                seq,
                emitted_at_ms: self.session.created_at_ms + seq,
                kind,
            })
            .unwrap();
    }

    fn complete(&self) {
        let kinds = [
            RuntimeEventKind::MessageCommitted {
                message: Message::Assistant {
                    text: "done".into(),
                    tool_calls: vec![],
                },
            },
            RuntimeEventKind::RunFinished {
                outcome: RunOutcome::Completed {
                    answer: "done".into(),
                },
            },
        ];
        for (seq, kind) in (4..).zip(kinds) {
            self.event(seq, kind);
        }
    }
}

#[test]
fn owner_added_during_final_turn_blocks_local_assistant_writeback() {
    let f = Fixture::new();
    f.store.begin_local_run(&f.project, &f.request()).unwrap();
    f.event(3, RuntimeEventKind::TurnStarted { turn: 1 });
    f.check().unwrap();
    let writer = f.add_owner();
    f.complete();
    assert!(matches!(
        f.store
            .reconcile_local_assistant(&f.project, &f.session.id, "run-local"),
        Err(RunStoreError::NotFound {
            entity: RunEntity::Conversation,
            ..
        })
    ));
    assert_eq!(f.counts(), (1, 2, 1, 1, 5));
    let rows: i64 = writer
        .query_row("SELECT count(*) FROM run_assistant_prompts", [], |r| {
            r.get(0)
        })
        .unwrap();
    assert_eq!(rows, 0);
}

#[test]
fn writeback_requires_the_local_run_binding_and_replays_only_while_ownerless() {
    let f = Fixture::new();
    f.store.begin_local_run(&f.project, &f.request()).unwrap();
    f.event(3, RuntimeEventKind::TurnStarted { turn: 1 });
    let reconcile = |session| {
        f.store
            .reconcile_local_assistant(&f.project, session, "run-local")
    };
    assert!(matches!(
        reconcile(&f.session.id),
        Err(RunStoreError::Conflict { .. })
    ));
    f.complete();
    let other = f
        .store
        .create_local_session(&f.project, "Other", "other")
        .unwrap();
    assert!(matches!(
        reconcile(&other.id),
        Err(RunStoreError::NotFound { .. })
    ));
    assert_eq!(f.counts(), (2, 3, 1, 1, 5));
    let first = reconcile(&f.session.id).unwrap();
    assert_eq!(first.role, "assistant");
    assert_eq!(first.content, "done");
    assert_eq!(reconcile(&f.session.id).unwrap(), first);
    f.add_owner();
    assert!(matches!(
        reconcile(&f.session.id),
        Err(RunStoreError::NotFound { .. })
    ));
    assert_eq!(f.counts(), (2, 4, 2, 1, 5));
}

#[test]
fn exact_replay_returns_original_records_and_never_duplicates_changes_or_events() {
    let f = Fixture::new();
    let store = SqliteHubStore::open_existing_current_writable(&f.store.database_path).unwrap();
    assert_eq!(
        store
            .create_local_session(&f.project, "Test", "session-key")
            .unwrap(),
        f.session
    );
    assert!(matches!(
        store.create_local_session(&f.project, "Other", "session-key"),
        Err(HubStoreError::Conflict { .. })
    ));
    let mut request = f.request();
    let seed = store.begin_local_run(&f.project, &request).unwrap();
    assert_eq!(seed.disposition, BeginRunDisposition::Created);
    f.check().unwrap();
    request.run.run_id = "fresh-run".into();
    request.run.prompt_id = "fresh-prompt".into();
    request.run.created_at_ms += 1;
    let replay = f.store.begin_local_run(&f.project, &request).unwrap();
    assert_eq!(replay.disposition, BeginRunDisposition::Replayed);
    assert_eq!((replay.run, replay.prompt), (seed.run, seed.prompt));
    request.prompt_content = "Edited".into();
    assert!(matches!(
        store.begin_local_run(&f.project, &request),
        Err(RunStoreError::Conflict { .. })
    ));
    assert_eq!(f.counts(), (1, 2, 1, 1, 2));
}

#[test]
fn replay_only_requires_both_original_key_and_run_id_even_with_a_busy_writer() {
    let f = Fixture::new();
    let reader =
        super::super::LocalRuntimeReader::open(&f.store.database_path, &f.project.path).unwrap();
    let mut request = f.request();
    assert!(matches!(
        reader.replay_local_run(&request),
        Err(RunStoreError::NotFound {
            entity: RunEntity::Run,
            ..
        })
    ));
    assert_eq!(f.counts(), (1, 1, 0, 0, 0));
    let original = f.store.begin_local_run(&f.project, &request).unwrap();
    let exact = reader.replay_local_run(&request).unwrap();
    assert_eq!(exact.disposition, BeginRunDisposition::Replayed);
    assert_eq!(exact.run, original.run);
    let mut writer = f.store.connect().unwrap();
    let guard = write::begin(&mut writer).unwrap();
    request.run.prompt_id = "unused-proposal".into();
    let repeated = reader.replay_local_run(&request).unwrap();
    assert_eq!(repeated, exact);
    request.run.idempotency_key = "missing".into();
    assert!(matches!(
        reader.replay_local_run(&request),
        Err(RunStoreError::NotFound {
            entity: RunEntity::Run,
            ..
        })
    ));
    request.run.idempotency_key = "run-key".into();
    request.run.run_id = "wrong-id".into();
    assert!(matches!(
        reader.replay_local_run(&request),
        Err(RunStoreError::Conflict { .. })
    ));
    guard.commit().unwrap();
    assert_eq!(f.counts(), (1, 2, 1, 1, 2));
}

#[test]
fn duplicate_run_id_rolls_back_the_prompt_timestamp_and_change_before_retry() {
    let f = Fixture::new();
    let mut request = f.request();
    f.store.begin_local_run(&f.project, &request).unwrap();
    let before = f.store.conversation_by_id(&f.session.id).unwrap();
    // Both keys are fresh. This fails only after the new Prompt and change
    // have been inserted, when begin_run_locked checks the proposed Run ID.
    request.run.idempotency_key = "run-key-2".into();
    request.prompt_idempotency_key = "prompt-key-2".into();
    request.run.prompt_id = "new-prompt".into();
    request.run.created_at_ms += 1;
    assert!(matches!(
        f.store.begin_local_run(&f.project, &request),
        Err(RunStoreError::Conflict {
            entity: RunEntity::Run,
            ..
        })
    ));
    assert_eq!(f.counts(), (1, 2, 1, 1, 2));
    assert_eq!(f.store.conversation_by_id(&f.session.id).unwrap(), before);
    request.run.run_id = "new-run".into();
    let retry = f.store.begin_local_run(&f.project, &request).unwrap();
    assert_eq!(retry.disposition, BeginRunDisposition::Created);
    assert_eq!(f.counts(), (1, 3, 2, 2, 4));
}

#[test]
fn local_calls_recheck_owner_even_on_replay_with_a_live_writer() {
    let f = Fixture::new();
    let reader =
        super::super::LocalRuntimeReader::open(&f.store.database_path, &f.project.path).unwrap();
    let request = f.request();
    f.store.begin_local_run(&f.project, &request).unwrap();
    f.check().unwrap();
    let _writer = f.add_owner();
    assert!(matches!(f.check(), Err(HubStoreError::NotFound { .. })));
    assert!(matches!(
        f.store
            .create_local_session(&f.project, "Test", "session-key"),
        Err(HubStoreError::Conflict { .. })
    ));
    assert!(matches!(
        f.store.begin_local_run(&f.project, &request),
        Err(RunStoreError::NotFound {
            entity: RunEntity::Conversation,
            ..
        })
    ));
    assert!(matches!(
        reader.replay_local_run(&request),
        Err(RunStoreError::NotFound {
            entity: RunEntity::Conversation,
            ..
        })
    ));
    assert_eq!(f.counts(), (1, 2, 1, 1, 2));
}

#[test]
fn first_write_into_owned_session_is_hidden_and_legacy_store_still_accepts_it() {
    let f = Fixture::new();
    let owner = ConversationOwner {
        issuer: "issuer".into(),
        subject: "subject".into(),
        tenant_id: "tenant".into(),
    };
    let shared = f
        .store
        .create_owned_conversation(&owner, &f.session.scope, "Shared", "owned-key")
        .unwrap();
    assert!(
        f.store
            .create_local_session(&f.project, "Shared", "owned-key")
            .is_err()
    );
    let mut request = f.request();
    request.run.conversation_id.clone_from(&shared.id);
    request.run.created_at_ms = shared.created_at_ms;
    assert!(matches!(
        f.store.begin_local_run(&f.project, &request),
        Err(RunStoreError::NotFound { .. })
    ));
    assert_eq!(f.counts(), (2, 2, 0, 0, 0));
    f.store.begin_run_with_prompt(&request).unwrap();
    assert_eq!(f.counts(), (2, 3, 1, 1, 2));
}

#[test]
fn mismatched_project_path_id_or_session_scope_cannot_create_or_bind() {
    let f = Fixture::new();
    let other = f.store.open_project(&f.project.path.join("other")).unwrap();
    let mut forged = f.project.clone();
    forged.path.clone_from(&other.path);
    assert!(
        f.store
            .create_local_session(&forged, "Test", "session-key")
            .is_err()
    );
    assert!(
        f.store
            .create_local_session(&forged, "New", "another-key")
            .is_err()
    );
    let mut request = f.request();
    assert!(f.store.begin_local_run(&forged, &request).is_err());
    assert!(
        f.store
            .check_local_scope(&forged, &f.session.id, None)
            .is_err()
    );
    assert!(f.store.begin_local_run(&other, &request).is_err());
    request.run.project_id.clone_from(&other.id);
    assert!(matches!(
        f.store.begin_local_run(&other, &request),
        Err(RunStoreError::NotFound { .. })
    ));
    assert_eq!(f.counts(), (1, 1, 0, 0, 0));
}

#[test]
fn scope_follows_the_run_to_a_user_prompt_in_the_same_session_only() {
    let f = Fixture::new();
    f.store.begin_local_run(&f.project, &f.request()).unwrap();
    let other = f
        .store
        .create_local_session(&f.project, "Other", "other")
        .unwrap();
    let foreign = f
        .store
        .append_prompt(&other.id, "user", "Read this", "foreign")
        .unwrap();
    assert!(
        f.store
            .check_local_scope(&f.project, &other.id, Some("run-local"))
            .is_err()
    );
    let writer = f.store.connect().unwrap();
    writer
        .execute("UPDATE runs SET prompt_id = ?1", [foreign.id])
        .unwrap();
    assert!(matches!(f.check(), Err(HubStoreError::NotFound { .. })));
    writer
        .execute("UPDATE runs SET prompt_id = 'prompt-local'", [])
        .unwrap();
    writer
        .execute(
            "UPDATE prompts SET role = 'assistant' WHERE id = 'prompt-local'",
            [],
        )
        .unwrap();
    assert!(matches!(f.check(), Err(HubStoreError::NotFound { .. })));
    writer
        .execute(
            "UPDATE prompts SET role = 'user' WHERE id = 'prompt-local'",
            [],
        )
        .unwrap();
    f.check().unwrap();
    let other_project = f.store.open_project(&f.project.path.join("other")).unwrap();
    writer
        .execute("UPDATE runs SET project_id = ?1", [other_project.id])
        .unwrap();
    assert!(matches!(f.check(), Err(HubStoreError::NotFound { .. })));
}

#[test]
fn read_only_modes_accept_scope_checks_and_reject_control_writes() {
    let f = Fixture::new();
    let verify = |reader: SqliteHubStore| {
        reader
            .check_local_scope(&f.project, &f.session.id, None)
            .unwrap();
        assert!(
            reader
                .create_local_session(&f.project, "Test", "session-key")
                .is_err()
        );
        assert!(reader.begin_local_run(&f.project, &f.request()).is_err());
    };
    verify(SqliteHubStore::open_existing_current_read_only(&f.store.database_path).unwrap());
    verify(SqliteHubStore::open_existing_current_live_read_only(&f.store.database_path).unwrap());
    assert_eq!(f.counts(), (1, 1, 0, 0, 0));
}

#[test]
fn failed_creation_change_rolls_back_the_new_session_and_its_key() {
    let f = Fixture::new();
    let writer = f.store.connect().unwrap();
    writer
        .execute("UPDATE conversation_change_state SET last_cursor = 2", [])
        .unwrap();
    assert!(matches!(
        f.store.create_local_session(&f.project, "Again", "new-key"),
        Err(HubStoreError::Corrupt { .. })
    ));
    assert_eq!(f.counts(), (1, 1, 0, 0, 0));
    writer
        .execute("UPDATE conversation_change_state SET last_cursor = 1", [])
        .unwrap();
    let session = f
        .store
        .create_local_session(&f.project, "Again", "new-key")
        .unwrap();
    f.store
        .check_local_scope(&f.project, &session.id, None)
        .unwrap();
    assert_eq!(f.counts(), (2, 2, 0, 0, 0));
}

#[test]
fn invalid_inputs_and_dev_mode_fail_before_a_valid_read_only_agent_seed() {
    let f = Fixture::new();
    for bad in ["  ", &"é".repeat(129)] {
        assert!(
            f.store
                .create_local_session(&f.project, bad, "title")
                .is_err()
        );
        assert!(
            f.store
                .create_local_session(&f.project, "Key", bad)
                .is_err()
        );
    }
    let mut request = f.request();
    request.prompt_content = "x".repeat(MAX_PROMPT_CONTENT_BYTES + 1);
    assert!(f.store.begin_local_run(&f.project, &request).is_err());
    request.prompt_content = " ".into();
    assert!(f.store.begin_local_run(&f.project, &request).is_err());
    request.prompt_content = "Read".into();
    request.run.execution.allowed_read_paths.clear();
    assert!(f.store.begin_local_run(&f.project, &request).is_err());
    let provider = |dev| RunProvider::OpenAiAgent {
        endpoint: "https://api.openai.com/v1".into(),
        model: "test".into(),
        dev,
        toolset_version: CURRENT_AGENT_TOOLSET_VERSION,
        workspace_identity: Some(WorkspaceIdentity::Unix {
            device: 1,
            inode: 2,
        }),
    };
    request.run.execution.provider = provider(true);
    assert!(f.store.begin_local_run(&f.project, &request).is_err());
    assert_eq!(f.counts(), (1, 1, 0, 0, 0));
    request.run.execution.provider = provider(false);
    f.store.begin_local_run(&f.project, &request).unwrap();
    f.check().unwrap();
}
