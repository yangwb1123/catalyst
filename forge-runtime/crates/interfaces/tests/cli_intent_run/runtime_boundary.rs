use std::sync::{
    Arc,
    atomic::{AtomicUsize, Ordering},
};

use forge_runtime_application::{
    AgentRuntime, ConversationHistory, IntentRunExecutionCheck, IntentRunService, ToolCatalog,
};
use forge_runtime_domain::{
    AgentTool, Cancellation, Capability, ConversationOwner, HubStore, ModelEvent, ModelEventStream,
    ModelFinishReason, ModelProvider, ModelRequest, PrepareIntentRun, RunExecutionCheck,
    RunInspection, RunOutcome, RunRecoveryState, RunRequest, RunStore, RuntimeEventKind, ToolCall,
    ToolContext, ToolFuture, ToolOutput, ToolSpec,
};
use forge_runtime_infrastructure::{
    CapStdWorkspaceFactory, DurableFirstEventSink, MemoryEventSink, ScriptedProvider,
    SqliteHubStore,
};
use serde_json::{Value, json};

use super::{Fixture, json_output};

struct Revoker {
    store: Arc<SqliteHubStore>,
    owner: ConversationOwner,
    grant_id: String,
}

impl Revoker {
    fn revoke(&self) {
        self.store
            .revoke_project_execution_consent(
                &self.owner,
                &self.grant_id,
                "revoke-after-released-effect",
            )
            .expect("revoke the actual source grant while the execution lock is held");
    }
}

struct Provider {
    revoker: Arc<Revoker>,
    revoke_during_model: bool,
    calls: AtomicUsize,
}

impl ModelProvider for Provider {
    fn stream(&self, request: ModelRequest) -> ModelEventStream {
        assert_eq!(self.calls.fetch_add(1, Ordering::SeqCst), 0);
        if self.revoke_during_model {
            self.revoker.revoke();
        }
        let mut events: Vec<_> = (1..=2)
            .map(|index| {
                Ok(ModelEvent::ToolCall {
                    call: ToolCall {
                        id: format!("call-{index}"),
                        name: "read_file".into(),
                        arguments: json!({"path":"README.md"}),
                    },
                })
            })
            .collect();
        events.push(Ok(ModelEvent::Finished {
            reason: ModelFinishReason::ToolUse,
        }));
        ScriptedProvider::new(vec![events]).stream(request)
    }
}

struct ProbeTool {
    revoker: Arc<Revoker>,
    calls: AtomicUsize,
}

impl AgentTool for ProbeTool {
    fn spec(&self) -> ToolSpec {
        ToolSpec {
            name: "read_file".into(),
            description: "Offline boundary probe".into(),
            input_schema: json!({"type":"object"}),
            capability: Capability::WorkspaceRead,
        }
    }

    fn execute(&self, _arguments: Value, _context: ToolContext) -> ToolFuture<'_> {
        assert_eq!(self.calls.fetch_add(1, Ordering::SeqCst), 0);
        self.revoker.revoke();
        Box::pin(async {
            Ok(ToolOutput {
                content: "released tool completed".into(),
                truncated: false,
            })
        })
    }
}

fn request(fixture: &Fixture, inspection: &RunInspection) -> RunRequest {
    let RuntimeEventKind::RunStarted { prompt } = &inspection.events[0].kind else {
        panic!("prepared Run has its canonical seed");
    };
    RunRequest {
        session_id: inspection.run.conversation_id.clone(),
        run_id: inspection.run.run_id.clone(),
        prompt: prompt.clone(),
        system_prompt: inspection.run.execution.system_prompt.clone(),
        workspace: fixture.project.clone(),
        allowed_capabilities: inspection.run.execution.allowed_capabilities(),
        limits: inspection.run.execution.limits.clone(),
    }
}

#[tokio::test]
async fn sqlite_revocation_inside_released_model_stops_the_first_tool() {
    assert_runtime_boundary(true, 0).await;
}

#[tokio::test]
async fn sqlite_revocation_inside_first_tool_stops_the_rest_of_the_batch() {
    assert_runtime_boundary(false, 1).await;
}

async fn assert_runtime_boundary(revoke_during_model: bool, expected_tools: usize) {
    let fixture = Fixture::new(60_000);
    let prepared = json_output(&fixture.prepare());
    let run_id = prepared["run_id"].as_str().unwrap();
    let store = Arc::new(fixture.store());
    let _guard = store.try_acquire_run_execution_guard().unwrap();
    let inspection = store.inspect_run(run_id).unwrap();
    let check = execution_check(&fixture, store.clone(), &inspection);
    let (runtime, provider, tool) =
        runtime(&fixture, store.clone(), check.clone(), revoke_during_model);
    let mut downstream = MemoryEventSink::default();
    let mut sink = DurableFirstEventSink::new(store.as_ref(), &mut downstream);
    let result = runtime
        .resume_with_inspection(
            request(&fixture, &inspection),
            inspection,
            ConversationHistory::default(),
            Cancellation::default(),
            &mut sink,
        )
        .await
        .unwrap();
    assert_eq!(result.outcome, RunOutcome::Cancelled);
    assert_eq!(provider.calls.load(Ordering::SeqCst), 1);
    assert_eq!(tool.calls.load(Ordering::SeqCst), expected_tools);
    assert!(check.failure().is_some());
    assert_cancelled_journal(&store, run_id, expected_tools);
    assert_eq!(fixture.prompts().len(), 1);
}

fn execution_check(
    fixture: &Fixture,
    store: Arc<SqliteHubStore>,
    inspection: &RunInspection,
) -> Arc<IntentRunExecutionCheck> {
    let check = IntentRunService::new(store)
        .execution_check(
            PrepareIntentRun {
                owner: fixture.owner.clone(),
                intent_id: fixture.intent_id.clone(),
                project_id: inspection.run.project_id.clone(),
                profile: fixture.profile.clone(),
            },
            inspection.run.run_id.clone(),
        )
        .unwrap();
    check
        .check()
        .expect("current consent before the first invocation");
    check
}

fn runtime(
    fixture: &Fixture,
    store: Arc<SqliteHubStore>,
    check: Arc<IntentRunExecutionCheck>,
    revoke_during_model: bool,
) -> (AgentRuntime, Arc<Provider>, Arc<ProbeTool>) {
    let revoker = Arc::new(Revoker {
        store,
        owner: fixture.owner.clone(),
        grant_id: fixture.grant_id.clone(),
    });
    let provider = Arc::new(Provider {
        revoker: revoker.clone(),
        revoke_during_model,
        calls: AtomicUsize::new(0),
    });
    let tool = Arc::new(ProbeTool {
        revoker,
        calls: AtomicUsize::new(0),
    });
    let mut catalog = ToolCatalog::default();
    catalog.register(tool.clone()).unwrap();
    let runtime = AgentRuntime::new(provider.clone(), catalog, Arc::new(CapStdWorkspaceFactory))
        .with_execution_check(check);
    (runtime, provider, tool)
}

fn assert_cancelled_journal(store: &SqliteHubStore, run_id: &str, expected_tools: usize) {
    let inspection = store
        .inspect_run(run_id)
        .expect("valid durable cancellation journal");
    assert_eq!(
        inspection.recovery.state,
        RunRecoveryState::Terminal {
            outcome: RunOutcome::Cancelled
        }
    );
    assert_eq!(
        inspection
            .events
            .iter()
            .filter(|event| matches!(event.kind, RuntimeEventKind::ToolStarted { .. }))
            .count(),
        expected_tools
    );
    assert_eq!(
        inspection
            .events
            .iter()
            .filter(|event| matches!(event.kind, RuntimeEventKind::ToolFinished { .. }))
            .count(),
        expected_tools
    );
    assert_eq!(
        inspection
            .events
            .iter()
            .filter(|event| matches!(event.kind, RuntimeEventKind::ToolRejected { .. }))
            .count(),
        2 - expected_tools
    );
}
