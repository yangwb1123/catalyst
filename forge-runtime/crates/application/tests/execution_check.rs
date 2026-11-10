use std::sync::{
    Arc,
    atomic::{AtomicUsize, Ordering},
};

use forge_runtime_application::{AgentRuntime, ConversationHistory, ToolCatalog};
use forge_runtime_domain::{
    Cancellation, ModelEventStream, ModelFinishReason, ModelProvider, ModelRequest, RunExecution,
    RunExecutionCheck, RunInspection, RunOutcome, RunProvider, RunRecord, RunRequest,
    RunStoreError, RuntimeEvent, RuntimeEventKind,
};
use forge_runtime_infrastructure::{CapStdWorkspaceFactory, MemoryEventSink, ScriptedProvider};
use serde_json::json;
use tempfile::TempDir;

mod support;
use support::{ProbeTool, ScriptedTurn, completed, request, tool_call, tool_turn};

struct Check {
    calls: AtomicUsize,
    deny_at: AtomicUsize,
}

impl Check {
    fn new(deny_at: usize) -> Arc<Self> {
        Arc::new(Self {
            calls: AtomicUsize::new(0),
            deny_at: AtomicUsize::new(deny_at),
        })
    }
}

impl RunExecutionCheck for Check {
    fn check(&self) -> Result<(), RunStoreError> {
        let call = self.calls.fetch_add(1, Ordering::SeqCst) + 1;
        if call >= self.deny_at.load(Ordering::SeqCst) {
            Err(RunStoreError::Unavailable {
                message: "consent unavailable".into(),
            })
        } else {
            Ok(())
        }
    }
}

struct Provider {
    inner: ScriptedProvider,
    calls: AtomicUsize,
}

impl ModelProvider for Provider {
    fn stream(&self, request: ModelRequest) -> ModelEventStream {
        self.calls.fetch_add(1, Ordering::SeqCst);
        self.inner.stream(request)
    }
}

fn runtime(
    turns: Vec<ScriptedTurn>,
    probe: Arc<ProbeTool>,
    check: Arc<Check>,
) -> (AgentRuntime, Arc<Provider>) {
    let provider = Arc::new(Provider {
        inner: ScriptedProvider::new(turns),
        calls: AtomicUsize::new(0),
    });
    let mut tools = ToolCatalog::default();
    tools.register(probe).unwrap();
    let runtime = AgentRuntime::new(provider.clone(), tools, Arc::new(CapStdWorkspaceFactory))
        .with_execution_check(check);
    (runtime, provider)
}

fn calls(count: usize) -> ScriptedTurn {
    tool_turn(
        (1..=count)
            .map(|n| tool_call(&format!("call-{n}"), "probe", json!({})))
            .collect(),
        ModelFinishReason::ToolUse,
    )
}

fn record(request: &RunRequest) -> RunRecord {
    RunRecord {
        v: 1,
        run_id: request.run_id.clone(),
        conversation_id: request.session_id.clone(),
        prompt_id: "prompt-1".into(),
        project_id: "project-1".into(),
        protocol_version: 1,
        execution: RunExecution {
            provider: RunProvider::DeterministicRead {
                path: "README.md".into(),
            },
            system_prompt: request.system_prompt.clone(),
            allowed_read_paths: vec!["README.md".into()],
            limits: request.limits.clone(),
        },
        created_at_ms: 0,
    }
}

fn assert_valid_cancelled(request: &RunRequest, events: &[RuntimeEvent]) {
    let inspection = RunInspection::validate(record(request), events.to_vec()).unwrap();
    assert!(matches!(
        inspection.recovery.state,
        forge_runtime_domain::RunRecoveryState::Terminal {
            outcome: RunOutcome::Cancelled
        }
    ));
}

#[tokio::test]
async fn denied_first_check_never_starts_a_turn_or_calls_the_provider() {
    let root = TempDir::new().unwrap();
    let request = request(&root);
    let check = Check::new(1);
    let (runtime, provider) = runtime(
        vec![completed("unused")],
        ProbeTool::succeeds("probe", "unused"),
        check.clone(),
    );
    let mut sink = MemoryEventSink::default();
    let result = runtime
        .run(request.clone(), Cancellation::default(), &mut sink)
        .await
        .unwrap();
    assert_eq!(result.outcome, RunOutcome::Cancelled);
    assert_eq!(provider.calls.load(Ordering::SeqCst), 0);
    assert_eq!(check.calls.load(Ordering::SeqCst), 1);
    assert_eq!(sink.events().len(), 3);
    assert_valid_cancelled(&request, sink.events());
}

#[tokio::test]
async fn denied_first_tool_resolves_the_batch_without_any_tool_started() {
    let root = TempDir::new().unwrap();
    let request = request(&root);
    let probe = ProbeTool::succeeds("probe", "unused");
    let (runtime, provider) = runtime(vec![calls(2)], probe.clone(), Check::new(2));
    let mut sink = MemoryEventSink::default();
    let result = runtime
        .run(request.clone(), Cancellation::default(), &mut sink)
        .await
        .unwrap();
    assert_eq!(result.outcome, RunOutcome::Cancelled);
    assert_eq!(provider.calls.load(Ordering::SeqCst), 1);
    assert_eq!(probe.invocation_count(), 0);
    assert_eq!(
        sink.events()
            .iter()
            .filter(|event| matches!(event.kind, RuntimeEventKind::ToolRejected { .. }))
            .count(),
        2
    );
    assert!(
        !sink
            .events()
            .iter()
            .any(|event| matches!(event.kind, RuntimeEventKind::ToolStarted { .. }))
    );
    assert_valid_cancelled(&request, sink.events());
}

#[tokio::test]
async fn denial_between_tools_keeps_the_completed_effect_and_rejects_the_remainder() {
    let root = TempDir::new().unwrap();
    let request = request(&root);
    let probe = ProbeTool::succeeds("probe", "executed once");
    let check = Check::new(3);
    let (runtime, provider) = runtime(vec![calls(3)], probe.clone(), check.clone());
    let mut sink = MemoryEventSink::default();
    let result = runtime
        .run(request.clone(), Cancellation::default(), &mut sink)
        .await
        .unwrap();
    assert_eq!(result.outcome, RunOutcome::Cancelled);
    assert_eq!(provider.calls.load(Ordering::SeqCst), 1);
    assert_eq!(probe.invocation_count(), 1);
    assert_eq!(check.calls.load(Ordering::SeqCst), 3);
    assert_eq!(
        sink.events()
            .iter()
            .filter(|event| matches!(event.kind, RuntimeEventKind::ToolRejected { .. }))
            .count(),
        2
    );
    assert_valid_cancelled(&request, sink.events());
}

#[tokio::test]
async fn denial_before_the_second_model_call_does_not_start_another_turn() {
    let root = TempDir::new().unwrap();
    let request = request(&root);
    let probe = ProbeTool::succeeds("probe", "executed once");
    let (runtime, provider) = runtime(
        vec![calls(1), completed("unused")],
        probe.clone(),
        Check::new(3),
    );
    let mut sink = MemoryEventSink::default();
    let result = runtime
        .run(request.clone(), Cancellation::default(), &mut sink)
        .await
        .unwrap();
    assert_eq!(result.outcome, RunOutcome::Cancelled);
    assert_eq!(provider.calls.load(Ordering::SeqCst), 1);
    assert_eq!(probe.invocation_count(), 1);
    assert_eq!(
        sink.events()
            .iter()
            .filter(|event| matches!(event.kind, RuntimeEventKind::TurnStarted { .. }))
            .count(),
        1
    );
    assert_valid_cancelled(&request, sink.events());
}

#[tokio::test]
async fn allowed_execution_checks_every_model_and_every_tool_invocation() {
    let root = TempDir::new().unwrap();
    let request = request(&root);
    let probe = ProbeTool::succeeds("probe", "output");
    let check = Check::new(usize::MAX);
    let (runtime, provider) = runtime(
        vec![calls(2), completed("finished")],
        probe.clone(),
        check.clone(),
    );
    let mut sink = MemoryEventSink::default();
    let result = runtime
        .run(request.clone(), Cancellation::default(), &mut sink)
        .await
        .unwrap();
    assert!(matches!(result.outcome, RunOutcome::Completed { .. }));
    assert_eq!(provider.calls.load(Ordering::SeqCst), 2);
    assert_eq!(probe.invocation_count(), 2);
    assert_eq!(check.calls.load(Ordering::SeqCst), 4);
    RunInspection::validate(record(&request), sink.events().to_vec()).unwrap();
}

#[tokio::test]
async fn resumed_in_progress_model_turn_is_checked_even_without_new_turn_started() {
    let root = TempDir::new().unwrap();
    let request = request(&root);
    let (initial, _) = runtime(
        vec![completed("original")],
        ProbeTool::succeeds("probe", "unused"),
        Check::new(usize::MAX),
    );
    let mut initial_sink = MemoryEventSink::default();
    initial
        .run(request.clone(), Cancellation::default(), &mut initial_sink)
        .await
        .unwrap();
    let mut prefix = initial_sink.events()[..3].to_vec();
    let inspection = RunInspection::validate(record(&request), prefix.clone()).unwrap();
    let (runtime, provider) = runtime(
        vec![completed("unused")],
        ProbeTool::succeeds("probe", "unused"),
        Check::new(1),
    );
    let mut sink = MemoryEventSink::default();
    let result = runtime
        .resume_with_inspection(
            request.clone(),
            inspection,
            ConversationHistory::default(),
            Cancellation::default(),
            &mut sink,
        )
        .await
        .unwrap();
    assert_eq!(result.outcome, RunOutcome::Cancelled);
    assert_eq!(provider.calls.load(Ordering::SeqCst), 0);
    assert_eq!(sink.events().len(), 1);
    prefix.extend(sink.events().to_vec());
    assert_valid_cancelled(&request, &prefix);
}

struct RevokingProvider {
    check: Arc<Check>,
}

impl ModelProvider for RevokingProvider {
    fn stream(&self, request: ModelRequest) -> ModelEventStream {
        self.check.deny_at.store(1, Ordering::SeqCst);
        ScriptedProvider::new(vec![completed("already released invocation")]).stream(request)
    }
}

#[tokio::test]
async fn revocation_after_model_dispatch_does_not_preempt_the_released_invocation() {
    let root = TempDir::new().unwrap();
    let request = request(&root);
    let check = Check::new(usize::MAX);
    let runtime = AgentRuntime::new(
        Arc::new(RevokingProvider {
            check: check.clone(),
        }),
        ToolCatalog::default(),
        Arc::new(CapStdWorkspaceFactory),
    )
    .with_execution_check(check.clone());
    let mut sink = MemoryEventSink::default();
    let result = runtime
        .run(request.clone(), Cancellation::default(), &mut sink)
        .await
        .unwrap();
    assert_eq!(
        result.outcome,
        RunOutcome::Completed {
            answer: "already released invocation".into()
        }
    );
    assert_eq!(check.calls.load(Ordering::SeqCst), 1);
    assert!(check.check().is_err());
    RunInspection::validate(record(&request), sink.events().to_vec()).unwrap();
}

#[tokio::test]
async fn resumed_unstarted_tool_batch_is_checked_before_any_tool_started() {
    let root = TempDir::new().unwrap();
    let request = request(&root);
    let (initial, _) = runtime(
        vec![calls(1), completed("original")],
        ProbeTool::succeeds("probe", "output"),
        Check::new(usize::MAX),
    );
    let mut initial_sink = MemoryEventSink::default();
    initial
        .run(request.clone(), Cancellation::default(), &mut initial_sink)
        .await
        .unwrap();
    let mut prefix = initial_sink.events()[..4].to_vec();
    let inspection = RunInspection::validate(record(&request), prefix.clone()).unwrap();
    let probe = ProbeTool::succeeds("probe", "unused");
    let (runtime, provider) = runtime(vec![completed("unused")], probe.clone(), Check::new(1));
    let mut sink = MemoryEventSink::default();
    let result = runtime
        .resume_with_inspection(
            request.clone(),
            inspection,
            ConversationHistory::default(),
            Cancellation::default(),
            &mut sink,
        )
        .await
        .unwrap();
    assert_eq!(result.outcome, RunOutcome::Cancelled);
    assert_eq!(provider.calls.load(Ordering::SeqCst), 0);
    assert_eq!(probe.invocation_count(), 0);
    assert!(
        !sink
            .events()
            .iter()
            .any(|event| matches!(event.kind, RuntimeEventKind::ToolStarted { .. }))
    );
    prefix.extend(sink.events().to_vec());
    assert_valid_cancelled(&request, &prefix);
}
