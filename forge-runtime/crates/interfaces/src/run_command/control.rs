use std::{error::Error, sync::Arc};

use crate::runtime_domain::{Project, RunExecutionCheck, RunResumePoint, RunStoreError};

use super::{
    Cancellation, CapStdAgentWorkspace, PreparedResume, ResumeOutput, ResumePreparation,
    RunExecutionGuard, RunInspection, RunOutcome, RunProvider, RunRecoveryState, RunService,
    SqliteHubStore, resume_execution::execute_resume_with_cancellation, resume_setup,
};

struct LocalScope {
    store: Arc<SqliteHubStore>,
    project: Project,
    conversation_id: String,
    run_id: String,
}

impl RunExecutionCheck for LocalScope {
    fn check(&self) -> Result<(), RunStoreError> {
        self.store
            .check_local_scope(&self.project, &self.conversation_id, Some(&self.run_id))
            .map_err(|_| RunStoreError::Unavailable {
                message: "local Run scope is no longer available".into(),
            })
    }
}

impl LocalScope {
    fn reconcile(&self) -> Result<RunOutcome, Box<dyn Error>> {
        let inspection = RunService::new(self.store.clone()).inspect_run(&self.run_id)?;
        let RunRecoveryState::Terminal { outcome } = inspection.recovery.state else {
            return Err("local Run did not reach a terminal state".into());
        };
        if matches!(&outcome, RunOutcome::Completed { .. }) {
            // The owner can change during the last provider call. Authorize
            // in the same transaction that inserts the assistant Prompt.
            self.store.reconcile_local_assistant(
                &self.project,
                &self.conversation_id,
                &self.run_id,
            )?;
        }
        Ok(outcome)
    }
}

/// Carries ownership of the Hub execution slot through final reconciliation.
pub(crate) struct ControlRun {
    prepared: Box<PreparedResume>,
    scope: Arc<LocalScope>,
}

impl ControlRun {
    pub(crate) async fn execute(
        self,
        cancellation: Cancellation,
    ) -> Result<RunOutcome, Box<dyn Error>> {
        execute_resume_with_cancellation(*self.prepared, ResumeOutput::Silent, cancellation, || {
            self.scope.reconcile()
        })
        .await
    }
}

/// Only a newly committed seed or an explicit resume may reach this boundary.
/// The caller inspects the journal while holding the supplied execution guard.
pub(crate) fn prepare_control_run(
    store: Arc<SqliteHubStore>,
    guard: RunExecutionGuard,
    project: &Project,
    inspection: RunInspection,
    fresh: bool,
) -> Result<ControlRun, Box<dyn Error>> {
    validate_prefix(&inspection, fresh)?;
    let check = Arc::new(LocalScope {
        store: store.clone(),
        project: project.clone(),
        conversation_id: inspection.run.conversation_id.clone(),
        run_id: inspection.run.run_id.clone(),
    });
    // Authorize before reading history. Resume setup checks again before
    // constructing the provider and installs the same check on the engine.
    check.check()?;
    let root = CapStdAgentWorkspace::open_selected(&project.path)?;
    let prepared = resume_setup::from_inspection_with_anchor(
        store,
        guard,
        project.path.clone(),
        inspection,
        Some(check.clone()),
        Some(root),
        None,
    )?;
    let ResumePreparation::Execute(prepared) = prepared else {
        return Err("local control requires an incomplete Run".into());
    };
    Ok(ControlRun {
        prepared,
        scope: check,
    })
}

fn validate_prefix(inspection: &RunInspection, fresh: bool) -> Result<(), Box<dyn Error>> {
    let execution = &inspection.run.execution;
    let read_only = match &execution.provider {
        RunProvider::DeterministicRead { path } => {
            execution.allowed_read_paths.as_slice() == std::slice::from_ref(path)
        }
        RunProvider::OpenAiAgent {
            dev: false,
            workspace_identity: Some(_),
            ..
        } => execution.allowed_read_paths.is_empty(),
        _ => false,
    };
    if !read_only || !matches!(inspection.recovery.state, RunRecoveryState::Incomplete) {
        return Err("local control requires a resumable read-only Run".into());
    }
    let [started, user, ..] = inspection.events.as_slice() else {
        return Err("local control requires a complete Run seed".into());
    };
    if started.emitted_at_ms != inspection.run.created_at_ms
        || user.emitted_at_ms != inspection.run.created_at_ms
    {
        return Err("local control requires an atomic Run seed".into());
    }
    let point = inspection.resume_point()?;
    if matches!(
        point,
        RunResumePoint::Start
            | RunResumePoint::CommitUser { .. }
            | RunResumePoint::PendingTool { .. }
    ) {
        return Err("local control cannot resume this journal".into());
    }
    if fresh
        && (inspection.events.len() != 2 || !matches!(point, RunResumePoint::StartTurn { turn: 1 }))
    {
        return Err("local control requires an unexecuted Run seed".into());
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::runtime_domain::{
        BeginRun, BeginRunWithPrompt, ConversationScope, HubStore, Message, PROTOCOL_VERSION,
        RUN_STORE_VERSION, RunExecution, RunLimits, RunStore, RuntimeEvent, RuntimeEventKind,
        ToolCall,
    };
    use tempfile::TempDir;

    struct Fixture {
        root: TempDir,
        store: Arc<SqliteHubStore>,
        project: Project,
        conversation: String,
    }

    impl Fixture {
        fn new() -> Self {
            let root = TempDir::new().unwrap();
            let database = root.path().join("state/hub.sqlite3");
            let store = Arc::new(SqliteHubStore::open(database).unwrap());
            let workspace = root.path().join("project");
            std::fs::create_dir(&workspace).unwrap();
            std::fs::write(workspace.join("note.txt"), "expected line").unwrap();
            let project = store
                .open_project(&workspace.canonicalize().unwrap())
                .unwrap();
            let session = store
                .create_conversation(
                    &ConversationScope::Project(project.id.clone()),
                    "Local",
                    "session-key",
                )
                .unwrap();
            store
                .begin_local_run(
                    &project,
                    &BeginRunWithPrompt {
                        run: BeginRun {
                            v: RUN_STORE_VERSION,
                            run_id: "run".into(),
                            conversation_id: session.id.clone(),
                            prompt_id: "user".into(),
                            project_id: project.id.clone(),
                            execution: RunExecution {
                                provider: RunProvider::DeterministicRead {
                                    path: "note.txt".into(),
                                },
                                system_prompt: "Read".into(),
                                allowed_read_paths: vec!["note.txt".into()],
                                limits: RunLimits::default(),
                            },
                            idempotency_key: "run-key".into(),
                            created_at_ms: session.created_at_ms,
                        },
                        prompt_content: "Inspect the file".into(),
                        prompt_idempotency_key: "prompt-key".into(),
                    },
                )
                .unwrap();
            Self {
                root,
                store,
                project,
                conversation: session.id,
            }
        }

        fn prepare(&self, fresh: bool) -> Result<ControlRun, Box<dyn Error>> {
            let guard = self.store.try_acquire_run_execution_guard()?;
            let inspection = self.store.inspect_run("run")?;
            prepare_control_run(self.store.clone(), guard, &self.project, inspection, fresh)
        }

        fn append(&self, seq: u64, kind: RuntimeEventKind) {
            self.store
                .append_event(&RuntimeEvent {
                    v: PROTOCOL_VERSION,
                    session_id: self.conversation.clone(),
                    run_id: "run".into(),
                    seq,
                    emitted_at_ms: crate::state_path::unix_time_millis(),
                    kind,
                })
                .unwrap();
        }

        fn attach_owner(&self) {
            rusqlite::Connection::open(self.root.path().join("state/hub.sqlite3"))
                .unwrap()
                .execute(
                    "INSERT INTO conversation_owners VALUES (?1, 'issuer', 'subject', 'tenant', 1)",
                    [&self.conversation],
                )
                .unwrap();
        }
    }

    #[test]
    fn explicit_resume_requires_both_seed_events_at_the_run_creation_time() {
        let fixture = Fixture::new();
        let mut inspection = fixture.store.inspect_run("run").unwrap();
        assert!(validate_prefix(&inspection, false).is_ok());
        for index in 0..2 {
            let mut shifted = inspection.clone();
            shifted.events[index].emitted_at_ms += 1;
            assert!(validate_prefix(&shifted, false).is_err());
            assert!(validate_prefix(&shifted, true).is_err());
        }
        inspection.events.truncate(1);
        assert!(matches!(
            inspection.resume_point(),
            Ok(RunResumePoint::CommitUser { .. })
        ));
        assert!(validate_prefix(&inspection, false).is_err());
        assert!(validate_prefix(&inspection, true).is_err());
    }

    #[tokio::test]
    async fn only_explicit_resume_can_continue_an_advanced_prefix() {
        let fixture = Fixture::new();
        fixture.append(3, RuntimeEventKind::TurnStarted { turn: 1 });
        assert!(fixture.prepare(true).is_err());
        let run = fixture.prepare(false).unwrap();
        assert!(fixture.store.try_acquire_run_execution_guard().is_err());
        let outcome = run.execute(Cancellation::default()).await.unwrap();
        let RunOutcome::Completed { answer } = outcome else {
            panic!("expected completion")
        };
        assert!(answer.contains("expected line"));
        let prompts = fixture
            .store
            .list_prompts(Some(&fixture.conversation), 3)
            .unwrap();
        assert_eq!(prompts.len(), 2);
        assert!(
            prompts
                .iter()
                .any(|p| p.role == "assistant" && p.content == answer)
        );
        assert!(fixture.prepare(false).is_err());
        assert!(fixture.store.try_acquire_run_execution_guard().is_ok());
    }

    #[test]
    fn control_rejects_dev_agents_and_plain_responses_runs() {
        let fixture = Fixture::new();
        let mut inspection = fixture.store.inspect_run("run").unwrap();
        let workspace = CapStdAgentWorkspace::open_selected(&fixture.project.path).unwrap();
        inspection.run.execution.allowed_read_paths.clear();
        for provider in [
            RunProvider::OpenAiAgent {
                endpoint: "https://example.invalid".into(),
                model: "test".into(),
                dev: true,
                workspace_identity: Some(workspace.workspace_identity().clone()),
                toolset_version: crate::runtime_domain::CURRENT_AGENT_TOOLSET_VERSION,
            },
            RunProvider::OpenAiResponses {
                endpoint: "https://example.invalid".into(),
                model: "test".into(),
            },
        ] {
            inspection.run.execution.provider = provider;
            assert!(validate_prefix(&inspection, true).is_err());
            assert!(validate_prefix(&inspection, false).is_err());
        }
    }

    #[test]
    fn a_pending_read_is_never_replayed() {
        let fixture = Fixture::new();
        let call = ToolCall {
            id: "pending".into(),
            name: "read_file".into(),
            arguments: serde_json::json!({"path": "note.txt"}),
        };
        fixture.append(3, RuntimeEventKind::TurnStarted { turn: 1 });
        fixture.append(
            4,
            RuntimeEventKind::MessageCommitted {
                message: Message::Assistant {
                    text: String::new(),
                    tool_calls: vec![call.clone()],
                },
            },
        );
        fixture.append(5, RuntimeEventKind::ToolStarted { call });
        assert!(fixture.prepare(false).is_err());
        assert!(fixture.prepare(true).is_err());
        assert_eq!(fixture.store.inspect_run("run").unwrap().events.len(), 5);
    }

    #[cfg(unix)]
    #[tokio::test]
    async fn a_prepared_read_never_reopens_the_project_by_name() {
        let fixture = Fixture::new();
        let run = fixture.prepare(true).unwrap();
        let path = &fixture.project.path;
        std::fs::rename(path, fixture.root.path().join("moved")).unwrap();
        std::fs::create_dir(path).unwrap();
        std::fs::write(path.join("note.txt"), "replacement").unwrap();
        let outcome = run.execute(Cancellation::default()).await.unwrap();
        assert!(
            matches!(outcome, RunOutcome::Completed { answer } if answer.contains("expected line"))
        );
    }

    #[tokio::test]
    async fn external_cancellation_is_journaled_before_the_first_turn() {
        let fixture = Fixture::new();
        let run = fixture.prepare(true).unwrap();
        let cancellation = Cancellation::default();
        cancellation.cancel();
        assert_eq!(
            run.execute(cancellation).await.unwrap(),
            RunOutcome::Cancelled
        );
        let inspection = fixture.store.inspect_run("run").unwrap();
        assert_eq!(inspection.events.len(), 3);
        assert_eq!(
            inspection.recovery.state,
            RunRecoveryState::Terminal {
                outcome: RunOutcome::Cancelled,
            }
        );
    }

    #[tokio::test]
    async fn acquiring_an_owner_after_setup_stops_the_first_model_call() {
        let fixture = Fixture::new();
        let run = fixture.prepare(true).unwrap();
        fixture.attach_owner();
        assert_eq!(
            run.execute(Cancellation::default()).await.unwrap(),
            RunOutcome::Cancelled
        );
        assert_eq!(fixture.store.inspect_run("run").unwrap().events.len(), 3);
        assert!(fixture.prepare(false).is_err());
    }

    #[tokio::test]
    async fn finishing_a_committed_answer_reauthorizes_assistant_writeback() {
        let fixture = Fixture::new();
        fixture.append(3, RuntimeEventKind::TurnStarted { turn: 1 });
        fixture.append(
            4,
            RuntimeEventKind::MessageCommitted {
                message: Message::Assistant {
                    text: "answer already committed".into(),
                    tool_calls: vec![],
                },
            },
        );
        let run = fixture.prepare(false).unwrap();
        fixture.attach_owner();
        assert!(run.execute(Cancellation::default()).await.is_err());
        assert!(matches!(
            fixture.store.inspect_run("run").unwrap().recovery.state,
            RunRecoveryState::Terminal {
                outcome: RunOutcome::Completed { .. }
            }
        ));
        let prompts = fixture
            .store
            .list_prompts(Some(&fixture.conversation), 3)
            .unwrap();
        assert_eq!(prompts.len(), 1);
        assert_eq!(prompts[0].role, "user");
    }
}
