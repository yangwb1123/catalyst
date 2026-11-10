use super::super::*;
use crate::runtime_domain::{
    ConversationOwner, ConversationScope, HubStore, LocalIntentRunProfile, RunExecution, RunLimits,
    RunProvider, SubmitPendingRunIntent,
};
use tempfile::TempDir;

pub(super) struct Fixture {
    _root: TempDir,
    pub(super) store: SqliteHubStore,
    pub(super) request: PrepareIntentRun,
    pub(super) grant_id: String,
    pub(super) expiry: u64,
}

impl Fixture {
    pub(super) fn new() -> Self {
        Self::with_subject("account")
    }

    pub(super) fn with_subject(subject: &str) -> Self {
        let root = tempfile::tempdir().expect("root");
        let store = SqliteHubStore::open(root.path().join("state/hub.sqlite3")).expect("store");
        let directory = root.path().join("project");
        std::fs::create_dir(&directory).expect("project");
        let project = store.open_project(&directory).expect("registered Project");
        let owner = ConversationOwner {
            issuer: "https://issuer.example".into(),
            subject: subject.into(),
            tenant_id: "tenant".into(),
        };
        let conversation = store
            .create_owned_conversation(
                &owner,
                &ConversationScope::Project(project.id.clone()),
                "test",
                "conversation",
            )
            .expect("conversation");
        let profile = profile();
        let digest = profile.digest().expect("profile digest");
        let expiry = rows::now_ms().expect("clock") + 60_000;
        let (grant_id, intent_id) = submit(
            &store,
            &owner,
            &project.id,
            &conversation.id,
            &profile,
            &digest,
            expiry,
        );
        Self {
            _root: root,
            store,
            request: PrepareIntentRun {
                owner,
                intent_id,
                project_id: project.id,
                profile,
            },
            grant_id,
            expiry,
        }
    }

    pub(super) fn count(&self, table: &str) -> i64 {
        self.store
            .connect()
            .expect("connection")
            .query_row(&format!("SELECT COUNT(*) FROM {table}"), [], |row| {
                row.get(0)
            })
            .expect("count")
    }
}

fn profile() -> LocalIntentRunProfile {
    LocalIntentRunProfile {
        v: 1,
        profile_id: "offline-read-v1".into(),
        execution: RunExecution {
            provider: RunProvider::DeterministicRead {
                path: "README.md".into(),
            },
            system_prompt: "Read the declared file.".into(),
            allowed_read_paths: vec!["README.md".into()],
            limits: RunLimits::default(),
        },
    }
}

fn submit(
    store: &SqliteHubStore,
    owner: &ConversationOwner,
    project_id: &str,
    conversation_id: &str,
    profile: &LocalIntentRunProfile,
    digest: &[u8; 32],
    expiry: u64,
) -> (String, String) {
    let grant = store
        .grant_project_execution_consent(
            owner,
            project_id,
            &profile.profile_id,
            digest,
            expiry,
            "grant",
        )
        .expect("grant");
    let intent = store
        .submit_owned_prompt_run_intent(
            owner,
            &SubmitPendingRunIntent {
                conversation_id,
                content: "Read README.md",
                idempotency_key: "submit",
                expected_version: 1,
                profile_id: &profile.profile_id,
                profile_sha256: digest,
            },
        )
        .expect("pending intent");
    (grant.grant.grant_id, intent.intent.intent_id)
}
