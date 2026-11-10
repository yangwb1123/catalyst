use crate::runtime_domain::{
    ConversationOwner, ConversationScope, HubStore, IntentRunStore, LocalIntentPageRequest,
    LocalIntentRunProfile, LocalIntentSelection, Message, PrepareIntentRun, RunExecution,
    RunLimits, RunOutcome, RunProvider, RunStore, RuntimeEvent, RuntimeEventKind,
    SubmitPendingRunIntent,
};
use crate::sqlite_hub::{SqliteHubStore, rows};
use rusqlite::params;
use tempfile::TempDir;

pub(super) struct Fixture {
    root: TempDir,
    expiry: u64,
    pub(super) store: SqliteHubStore,
    pub(super) request: PrepareIntentRun,
}

impl Fixture {
    pub(super) fn new() -> Self {
        let root = tempfile::tempdir().unwrap();
        let store = SqliteHubStore::open(root.path().join("state/hub.sqlite3")).unwrap();
        let path = root.path().join("project");
        std::fs::create_dir(&path).unwrap();
        let project = store.open_project(&path).unwrap();
        let owner = ConversationOwner {
            issuer: "https://private-issuer.example".into(),
            subject: "private-owner-subject".into(),
            tenant_id: "private-tenant".into(),
        };
        let profile = LocalIntentRunProfile {
            v: 1,
            profile_id: "queue-read-v1".into(),
            execution: RunExecution {
                provider: RunProvider::DeterministicRead {
                    path: "private-file.txt".into(),
                },
                system_prompt: "private system prompt".into(),
                allowed_read_paths: vec!["private-file.txt".into()],
                limits: RunLimits::default(),
            },
        };
        let request = PrepareIntentRun {
            owner,
            project_id: project.id,
            intent_id: String::new(),
            profile,
        };
        let mut fixture = Self {
            root,
            expiry: rows::now_ms().unwrap() + 60_000,
            store,
            request,
        };
        fixture.request = fixture.add(
            "initial",
            &fixture.request.owner,
            &fixture.request.project_id,
        );
        fixture
    }

    pub(super) fn add(
        &self,
        key: &str,
        owner: &ConversationOwner,
        project_id: &str,
    ) -> PrepareIntentRun {
        let conversation = self
            .store
            .create_owned_conversation(
                owner,
                &ConversationScope::Project(project_id.into()),
                "private title",
                &format!("conversation-{key}"),
            )
            .unwrap();
        let digest = self.request.profile.digest().unwrap();
        self.store
            .grant_project_execution_consent(
                owner,
                project_id,
                &self.request.profile.profile_id,
                &digest,
                self.expiry,
                &format!("grant-{project_id}"),
            )
            .unwrap();
        let submitted = self
            .store
            .submit_owned_prompt_run_intent(
                owner,
                &SubmitPendingRunIntent {
                    conversation_id: &conversation.id,
                    content: "private admitted prompt",
                    idempotency_key: &format!("submit-{key}"),
                    expected_version: 1,
                    profile_id: &self.request.profile.profile_id,
                    profile_sha256: &digest,
                },
            )
            .unwrap();
        PrepareIntentRun {
            owner: owner.clone(),
            project_id: project_id.into(),
            intent_id: submitted.intent.intent_id,
            profile: self.request.profile.clone(),
        }
    }

    pub(super) fn other_project(&self) -> String {
        let path = self.root.path().join("other-project");
        std::fs::create_dir(&path).unwrap();
        self.store.open_project(&path).unwrap().id
    }

    pub(super) fn selection(&self) -> LocalIntentSelection {
        select(&self.request)
    }

    pub(super) fn page(&self, limit: usize) -> LocalIntentPageRequest {
        LocalIntentPageRequest {
            owner: self.request.owner.clone(),
            project_id: self.request.project_id.clone(),
            before: None,
            limit,
        }
    }

    pub(super) fn set_submitted_at(&self, request: &PrepareIntentRun, at: u64) {
        let at = i64::try_from(at).unwrap();
        let connection = self.store.connect().unwrap();
        connection
            .execute(
                "UPDATE pending_run_intents SET submitted_at_ms=?2 WHERE intent_id=?1",
                params![request.intent_id, at],
            )
            .unwrap();
        connection
            .execute(
                "UPDATE pending_run_intent_events SET occurred_at_ms=?2 WHERE intent_id=?1",
                params![request.intent_id, at],
            )
            .unwrap();
    }

    pub(super) fn prepare(&self, request: &PrepareIntentRun) -> String {
        self.store
            .prepare_intent_run(request)
            .unwrap()
            .result
            .run
            .run_id
    }

    pub(super) fn finish(&self, run_id: &str, outcome: RunOutcome) {
        let inspection = self.store.inspect_run(run_id).unwrap();
        let committed = match &outcome {
            RunOutcome::Failed { code, message } => RuntimeEventKind::RuntimeError {
                code: code.clone(),
                message: message.clone(),
            },
            RunOutcome::Completed { answer } => RuntimeEventKind::MessageCommitted {
                message: Message::Assistant {
                    text: answer.clone(),
                    tool_calls: vec![],
                },
            },
            _ => panic!("fixture only completes or fails a model turn"),
        };
        let events = [
            RuntimeEventKind::TurnStarted { turn: 1 },
            committed,
            RuntimeEventKind::RunFinished { outcome },
        ];
        for (index, kind) in events.into_iter().enumerate() {
            self.store
                .append_event(&RuntimeEvent {
                    v: 1,
                    session_id: inspection.run.conversation_id.clone(),
                    run_id: run_id.into(),
                    seq: 3 + u64::try_from(index).unwrap(),
                    emitted_at_ms: rows::now_ms().unwrap(),
                    kind,
                })
                .unwrap();
        }
    }
}

pub(super) fn select(request: &PrepareIntentRun) -> LocalIntentSelection {
    LocalIntentSelection {
        owner: request.owner.clone(),
        project_id: request.project_id.clone(),
        intent_id: request.intent_id.clone(),
    }
}
