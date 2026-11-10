use std::{
    fmt::Write as _,
    fs,
    path::PathBuf,
    process::{Command, Output},
    time::{Duration, SystemTime, UNIX_EPOCH},
};

use forge_runtime_domain::{
    ConversationOwner, ConversationScope, HubStore, LocalIntentRunProfile, RunExecution, RunLimits,
    RunProvider, RunStore, SubmitPendingRunIntent,
};
use forge_runtime_infrastructure::SqliteHubStore;
use serde_json::Value;
use sha2::{Digest, Sha256};
use tempfile::TempDir;

pub struct Fixture {
    pub root: TempDir,
    pub state: PathBuf,
    pub project: PathBuf,
    pub owner_path: PathBuf,
    pub profile_path: PathBuf,
    pub owner: ConversationOwner,
    pub profile: LocalIntentRunProfile,
    pub conversation_id: String,
    pub intent_id: String,
    pub grant_id: String,
    pub expires_at_ms: u64,
}

impl Fixture {
    pub fn new(ttl_ms: u64) -> Self {
        Self::with_profile(ttl_ms, profile())
    }

    pub fn with_profile(ttl_ms: u64, profile: LocalIntentRunProfile) -> Self {
        Self::with_profile_factory(ttl_ms, |_| profile)
    }

    pub fn with_profile_factory(
        ttl_ms: u64,
        make_profile: impl FnOnce(&std::path::Path) -> LocalIntentRunProfile,
    ) -> Self {
        let root = tempfile::tempdir().expect("temporary fixture");
        let state = root.path().join("state");
        let project = root.path().join("project");
        fs::create_dir(&project).expect("create workspace");
        fs::write(project.join("README.md"), "Offline intent fixture\n").expect("workspace file");
        let project = project.canonicalize().expect("canonical workspace");
        let owner = owner();
        let profile = make_profile(&project);
        let owner_path = root.path().join("owner.json");
        let profile_path = root.path().join("profile.json");
        fs::write(&owner_path, serde_json::to_vec(&owner).unwrap()).expect("write owner");
        fs::write(&profile_path, profile.to_bytes().unwrap()).expect("write profile");
        let store = SqliteHubStore::open(state.join("hub.sqlite3")).expect("open Hub");
        let project_id = store.open_project(&project).expect("register Project").id;
        let conversation_id = create_conversation(&store, &owner, &project_id);
        let expires_at_ms = now_ms() + ttl_ms;
        let grant_id = grant(&store, &owner, &project_id, &profile, expires_at_ms);
        let intent_id = submit(&store, &owner, &conversation_id, &profile);
        Self {
            root,
            state,
            project,
            owner_path,
            profile_path,
            owner,
            profile,
            conversation_id,
            intent_id,
            grant_id,
            expires_at_ms,
        }
    }

    pub fn store(&self) -> SqliteHubStore {
        SqliteHubStore::open(self.state.join("hub.sqlite3")).expect("reopen Hub")
    }

    pub fn command(&self, arguments: &[&str]) -> Command {
        let mut command = Command::new(env!("CARGO_BIN_EXE_forge-runtime"));
        command
            .args(["--state-dir", self.state.to_str().unwrap()])
            .args(arguments)
            .current_dir(self.root.path())
            .env_clear()
            .env("LANG", "C.UTF-8");
        command
    }

    pub fn invoke(&self, arguments: &[&str]) -> Output {
        self.command(arguments).output().expect("run offline CLI")
    }

    pub fn prepare(&self) -> Output {
        self.invoke(&[
            "--json",
            "-C",
            self.project.to_str().unwrap(),
            "run",
            "prepare-intent",
            &self.intent_id,
            "--owner",
            self.owner_path.to_str().unwrap(),
            "--profile",
            self.profile_path.to_str().unwrap(),
        ])
    }

    pub fn prompts(&self) -> Vec<forge_runtime_domain::ConversationPrompt> {
        self.store()
            .owned_conversation_prompt_page(&self.owner, &self.conversation_id, None, 128)
            .expect("read owner Prompt history")
            .prompts
    }

    pub fn assert_no_run(&self) {
        assert!(
            self.store()
                .list_runs(Some(&self.conversation_id), 10)
                .unwrap()
                .is_empty()
        );
        let prompts = self.prompts();
        assert_eq!(prompts.len(), 1);
        assert_eq!(prompts[0].role, "user");
    }
}

fn owner() -> ConversationOwner {
    ConversationOwner {
        issuer: "https://issuer.example".into(),
        subject: "intent-account".into(),
        tenant_id: "intent-tenant".into(),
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
            system_prompt: "Read only the explicitly admitted fixture file.".into(),
            allowed_read_paths: vec!["README.md".into()],
            limits: RunLimits::default(),
        },
    }
}

fn create_conversation(
    store: &SqliteHubStore,
    owner: &ConversationOwner,
    project_id: &str,
) -> String {
    store
        .create_owned_conversation(
            owner,
            &ConversationScope::Project(project_id.into()),
            "Intent fixture",
            "session-key",
        )
        .expect("create owner Project Conversation")
        .id
}

fn grant(
    store: &SqliteHubStore,
    owner: &ConversationOwner,
    project_id: &str,
    profile: &LocalIntentRunProfile,
    expires_at_ms: u64,
) -> String {
    store
        .grant_project_execution_consent(
            owner,
            project_id,
            &profile.profile_id,
            &profile.digest().unwrap(),
            expires_at_ms,
            "consent-key",
        )
        .expect("grant Project execution consent")
        .grant
        .grant_id
}

fn submit(
    store: &SqliteHubStore,
    owner: &ConversationOwner,
    conversation_id: &str,
    profile: &LocalIntentRunProfile,
) -> String {
    store
        .submit_owned_prompt_run_intent(
            owner,
            &SubmitPendingRunIntent {
                conversation_id,
                content: "Inspect the offline README fixture",
                idempotency_key: "intent-key",
                expected_version: 1,
                profile_id: &profile.profile_id,
                profile_sha256: &profile.digest().unwrap(),
            },
        )
        .expect("submit consent-checked pending intent")
        .intent
        .intent_id
}

pub fn now_ms() -> u64 {
    u64::try_from(
        SystemTime::now()
            .duration_since(UNIX_EPOCH)
            .unwrap()
            .as_millis(),
    )
    .unwrap()
}

pub fn wait_until_expired(fixture: &Fixture) {
    std::thread::sleep(Duration::from_millis(
        fixture.expires_at_ms.saturating_sub(now_ms()) + 1,
    ));
}

pub fn json_output(output: &Output) -> Value {
    assert!(
        output.status.success(),
        "CLI failed: {}",
        String::from_utf8_lossy(&output.stderr)
    );
    assert!(
        output.stderr.is_empty(),
        "unexpected stderr: {:?}",
        output.stderr
    );
    serde_json::from_slice(&output.stdout).expect("CLI JSON response")
}

pub fn assert_rejected(output: &Output) {
    assert!(
        !output.status.success(),
        "unexpected success: {:?}",
        output.stdout
    );
    assert!(output.stdout.is_empty(), "failure emitted success data");
    assert!(!output.stderr.is_empty(), "failure omitted its diagnostic");
    let diagnostic = String::from_utf8_lossy(&output.stderr);
    assert!(
        !diagnostic
            .lines()
            .next()
            .unwrap()
            .contains("OPENAI_API_KEY"),
        "preparation unexpectedly required provider credentials"
    );
}

pub fn digest_hex(bytes: &[u8]) -> String {
    let mut text = String::new();
    for byte in Sha256::digest(bytes) {
        write!(&mut text, "{byte:02x}").expect("format digest");
    }
    text
}
