use super::client::Fixture;
use forge_runtime_domain::{
    BeginRun, ConversationScope, HubStore, RUN_STORE_VERSION, RunExecution, RunLimits, RunProvider,
    RunStore,
};

/// A non-control Run can be visible before it has produced any journal events.
pub(super) fn observed(f: &Fixture, run: &str, title: &str, created_at_ms: u64) -> String {
    let store = f.store();
    let project = store
        .open_project(&f.project.canonicalize().unwrap())
        .unwrap();
    let session = store
        .create_conversation(
            &ConversationScope::Project(project.id.clone()),
            title,
            &format!("control-private-session-{run}"),
        )
        .unwrap();
    let user = store
        .append_prompt(
            &session.id,
            "user",
            "control-private-input",
            &format!("p-{run}"),
        )
        .unwrap();
    store
        .begin_run(&BeginRun {
            v: RUN_STORE_VERSION,
            run_id: run.into(),
            conversation_id: session.id.clone(),
            prompt_id: user.id,
            project_id: project.id,
            execution: RunExecution {
                provider: RunProvider::DeterministicRead {
                    path: "README.md".into(),
                },
                system_prompt: "control-private-instructions".into(),
                allowed_read_paths: vec!["README.md".into()],
                limits: RunLimits::default(),
            },
            idempotency_key: format!("control-private-run-{run}"),
            created_at_ms,
        })
        .unwrap();
    session.id
}
