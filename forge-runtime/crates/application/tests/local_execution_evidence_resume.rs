use std::{
    fs,
    path::Path,
    sync::{
        Arc,
        atomic::{AtomicUsize, Ordering},
    },
};

use forge_runtime_application::{AgentRuntime, ConversationHistory, RuntimeError, ToolCatalog};
use forge_runtime_domain::{
    AgentTool, CURRENT_AGENT_TOOLSET_VERSION, Cancellation, Capability, Message, ModelEventStream,
    ModelFinishReason, ModelProvider, ModelRequest, PROTOCOL_VERSION, RUN_STORE_VERSION,
    RunExecution, RunInspection, RunOutcome, RunProvider, RunRecord, RunRecoveryState, RunRequest,
    RunResumePoint, RuntimeEventKind, ToolContext, ToolExecutionFuture, ToolFuture, ToolSpec,
    WorkspaceOpenError, WorkspaceReadCapability, WorkspaceReadFactory,
    execution::fabric::{
        ExecutionAttemptV2, ExecutionEvidence, RenderedOutputDigest, ToolInvocationRef,
    },
};
use forge_runtime_infrastructure::{
    CapStdAgentWorkspace, CapStdWorkspaceFactory, MemoryEventSink, ReadFileTool, ScriptedProvider,
};
use serde_json::{Value, json};
use tempfile::TempDir;

mod support;

struct CountingProvider {
    calls: AtomicUsize,
    scripted: ScriptedProvider,
}

impl ModelProvider for CountingProvider {
    fn stream(&self, request: ModelRequest) -> ModelEventStream {
        self.calls.fetch_add(1, Ordering::SeqCst);
        self.scripted.stream(request)
    }
}

#[derive(Default)]
struct CountingWorkspaceFactory(AtomicUsize);

impl WorkspaceReadFactory for CountingWorkspaceFactory {
    fn open(&self, workspace: &Path) -> Result<WorkspaceReadCapability, WorkspaceOpenError> {
        self.0.fetch_add(1, Ordering::SeqCst);
        CapStdWorkspaceFactory.open(workspace)
    }
}

struct CountingTool {
    inner: Arc<dyn AgentTool>,
    calls: Arc<AtomicUsize>,
}

impl AgentTool for CountingTool {
    fn spec(&self) -> ToolSpec {
        self.inner.spec()
    }

    fn execute(&self, arguments: Value, context: ToolContext) -> ToolFuture<'_> {
        self.calls.fetch_add(1, Ordering::SeqCst);
        self.inner.execute(arguments, context)
    }

    fn execute_with_invocation_evidence(
        &self,
        arguments: Value,
        context: ToolContext,
        invocation: ToolInvocationRef,
    ) -> ToolExecutionFuture<'_> {
        self.calls.fetch_add(1, Ordering::SeqCst);
        self.inner
            .execute_with_invocation_evidence(arguments, context, invocation)
    }
}

struct Fixture {
    _root: TempDir,
    request: RunRequest,
    prefix: RunInspection,
    runtime: AgentRuntime,
    provider: Arc<CountingProvider>,
    factory: Arc<CountingWorkspaceFactory>,
    tool_calls: Arc<AtomicUsize>,
}

impl Fixture {
    async fn new(tool_name: &str, arguments: Value) -> Self {
        let root = TempDir::new().expect("workspace");
        fs::write(root.path().join("note.txt"), "original note").expect("fixture file");
        let mut request = support::request(&root);
        request.allowed_capabilities = vec![
            Capability::WorkspaceRead,
            Capability::WorkspaceWrite,
            Capability::Process,
        ];
        let bundle = CapStdAgentWorkspace::open(root.path()).expect("Agent workspace");
        let prefix = observed_prefix(&request, &bundle, tool_name, arguments).await;
        fs::write(root.path().join("note.txt"), "original note")
            .expect("restore fixture after observed local effect");
        let provider = Arc::new(CountingProvider {
            calls: AtomicUsize::new(0),
            scripted: ScriptedProvider::new(vec![support::completed("done")]),
        });
        let factory = Arc::new(CountingWorkspaceFactory::default());
        let tool_calls = Arc::new(AtomicUsize::new(0));
        let runtime = AgentRuntime::new(
            provider.clone(),
            catalog(&bundle, &tool_calls),
            factory.clone(),
        );
        Self {
            _root: root,
            request,
            prefix,
            runtime,
            provider,
            factory,
            tool_calls,
        }
    }

    fn assert_effects(&self, provider_calls: usize, workspace_opens: usize) {
        assert_eq!(self.provider.calls.load(Ordering::SeqCst), provider_calls);
        assert_eq!(self.factory.0.load(Ordering::SeqCst), workspace_opens);
        assert_eq!(self.tool_calls.load(Ordering::SeqCst), 0);
        assert_eq!(
            fs::read_to_string(self.request.workspace.join("note.txt")).unwrap(),
            "original note"
        );
    }
}

fn catalog(bundle: &CapStdAgentWorkspace, calls: &Arc<AtomicUsize>) -> ToolCatalog {
    let tools: Vec<Arc<dyn AgentTool>> = vec![
        Arc::new(ReadFileTool),
        Arc::new(bundle.list_files_tool()),
        Arc::new(bundle.search_text_tool()),
        Arc::new(bundle.edit_file_tool()),
        Arc::new(bundle.exec_command_tool()),
    ];
    let mut catalog = ToolCatalog::default();
    for inner in tools {
        catalog
            .register(Arc::new(CountingTool {
                inner,
                calls: calls.clone(),
            }))
            .expect("current Agent tool");
    }
    catalog
}

fn record(request: &RunRequest, bundle: &CapStdAgentWorkspace) -> RunRecord {
    RunRecord {
        v: RUN_STORE_VERSION,
        run_id: request.run_id.clone(),
        conversation_id: request.session_id.clone(),
        prompt_id: "prompt-1".into(),
        project_id: "project-1".into(),
        execution: RunExecution {
            provider: RunProvider::OpenAiAgent {
                endpoint: "http://127.0.0.1".into(),
                model: "offline-fixture".into(),
                dev: true,
                toolset_version: CURRENT_AGENT_TOOLSET_VERSION,
                workspace_identity: Some(bundle.workspace_identity().clone()),
            },
            system_prompt: request.system_prompt.clone(),
            allowed_read_paths: Vec::new(),
            limits: request.limits.clone(),
        },
        protocol_version: PROTOCOL_VERSION,
        created_at_ms: 1,
    }
}

async fn observed_prefix(
    request: &RunRequest,
    bundle: &CapStdAgentWorkspace,
    tool_name: &str,
    arguments: Value,
) -> RunInspection {
    let turns = vec![
        support::tool_turn(
            vec![support::tool_call("observed-call", tool_name, arguments)],
            ModelFinishReason::ToolUse,
        ),
        support::completed("original completion"),
    ];
    let runtime = AgentRuntime::new(
        Arc::new(ScriptedProvider::new(turns)),
        catalog(bundle, &Arc::new(AtomicUsize::new(0))),
        Arc::new(CapStdWorkspaceFactory),
    );
    let mut sink = MemoryEventSink::default();
    runtime
        .run(request.clone(), Cancellation::default(), &mut sink)
        .await
        .expect("real local tool completes");
    let mut events = sink.into_events();
    let finished = events
        .iter()
        .position(|event| matches!(event.kind, RuntimeEventKind::ToolFinished { .. }))
        .expect("real ToolFinished");
    events.truncate(finished + 1);
    let prefix = RunInspection::validate(record(request, bundle), events).expect("valid prefix");
    assert!(matches!(
        prefix.resume_point().unwrap(),
        RunResumePoint::CommitToolMessage { .. }
    ));
    prefix
}

#[derive(Clone, Copy, Debug)]
enum Drift {
    OutputDigest,
    Call,
    Target,
    StartedSequence,
    EvidenceVersion,
    AttemptVersion,
}

fn corrupted_prefix(prefix: &RunInspection, drift: Drift) -> RunInspection {
    let mut prefix = prefix.clone();
    let evidence = prefix
        .events
        .iter_mut()
        .find_map(|event| match &mut event.kind {
            RuntimeEventKind::ToolFinished {
                execution_evidence: Some(evidence),
                ..
            } => Some(evidence),
            _ => None,
        })
        .expect("observed evidence");
    let (version, attempt, digest) = v2_parts(evidence);
    match drift {
        Drift::OutputDigest => digest.sha256 = "0".repeat(64),
        Drift::Call => attempt.tool_invocation.tool_call_id = "other-call".into(),
        Drift::Target => attempt.target.target_ref.target_id = "other-target".into(),
        Drift::StartedSequence => {
            attempt.attempt_ref.tool_started_sequence -= 1;
            attempt.tool_invocation.tool_started_sequence -= 1;
        }
        Drift::EvidenceVersion => *version = 1,
        Drift::AttemptVersion => attempt.v = 1,
    }
    prefix
}

fn v2_parts(
    evidence: &mut ExecutionEvidence,
) -> (&mut u16, &mut ExecutionAttemptV2, &mut RenderedOutputDigest) {
    match evidence {
        ExecutionEvidence::LocalProcessV2(value) => (
            &mut value.v,
            &mut value.attempt,
            &mut value.observation.rendered_output_digest,
        ),
        ExecutionEvidence::LocalWorkspaceReadV2(value) => (
            &mut value.v,
            &mut value.attempt,
            &mut value.observation.rendered_output_digest,
        ),
        ExecutionEvidence::LocalWorkspaceEditV2(value) => (
            &mut value.v,
            &mut value.attempt,
            &mut value.observation.rendered_output_digest,
        ),
        ExecutionEvidence::LocalProcessV1(_) => panic!("new local calls must produce v2"),
    }
}

async fn assert_corruption_is_effect_free(fixture: &Fixture) {
    for drift in [
        Drift::OutputDigest,
        Drift::Call,
        Drift::Target,
        Drift::StartedSequence,
        Drift::EvidenceVersion,
        Drift::AttemptVersion,
    ] {
        let mut sink = MemoryEventSink::default();
        let error = fixture
            .runtime
            .resume_with_inspection(
                fixture.request.clone(),
                corrupted_prefix(&fixture.prefix, drift),
                ConversationHistory::default(),
                Cancellation::default(),
                &mut sink,
            )
            .await
            .expect_err("caller-mutated evidence must fail before effects");
        assert!(
            matches!(error, RuntimeError::Protocol(ref message)
                if message.contains("invalid resume prefix") && message.contains("execution evidence")),
            "{drift:?}: {error}"
        );
        assert!(sink.events().is_empty(), "{drift:?}");
        fixture.assert_effects(0, 0);
    }
}

async fn assert_valid_prefix_resumes_without_tool_replay(fixture: &Fixture) {
    let mut sink = MemoryEventSink::default();
    let result = fixture
        .runtime
        .resume_with_inspection(
            fixture.request.clone(),
            fixture.prefix.clone(),
            ConversationHistory::default(),
            Cancellation::default(),
            &mut sink,
        )
        .await
        .expect("untouched prefix resumes");
    let expected = RunOutcome::Completed {
        answer: "done".into(),
    };
    assert_eq!(result.outcome, expected);
    fixture.assert_effects(1, 1);
    assert!(matches!(
        &sink.events()[0].kind,
        RuntimeEventKind::MessageCommitted {
            message: Message::Tool { call_id, .. }
        } if call_id == "observed-call"
    ));
    assert!(sink.events().iter().all(|event| !matches!(
        event.kind,
        RuntimeEventKind::ToolStarted { .. } | RuntimeEventKind::ToolFinished { .. }
    )));
    let mut events = fixture.prefix.events.clone();
    events.extend(sink.into_events());
    let completed = RunInspection::validate(fixture.prefix.run.clone(), events).unwrap();
    assert_eq!(
        completed.recovery.state,
        RunRecoveryState::Terminal { outcome: expected }
    );
}

#[tokio::test]
async fn workspace_read_v2_resume_revalidates_caller_mutations_before_effects() {
    let fixture = Fixture::new("read_file", json!({"path": "note.txt"})).await;
    assert_corruption_is_effect_free(&fixture).await;
    assert_valid_prefix_resumes_without_tool_replay(&fixture).await;
}

#[tokio::test]
async fn process_v2_resume_revalidates_caller_mutations_before_effects() {
    let program = std::env::current_exe().expect("test executable");
    let fixture = Fixture::new(
        "exec_command",
        json!({"program": program, "argv": ["--help"]}),
    )
    .await;
    assert_corruption_is_effect_free(&fixture).await;
    assert_valid_prefix_resumes_without_tool_replay(&fixture).await;
}

#[tokio::test]
async fn workspace_edit_v2_resume_revalidates_mutations_without_replaying_edit() {
    let fixture = Fixture::new(
        "edit_file",
        json!({
            "path": "note.txt",
            "old_text": "original note",
            "new_text": "changed note"
        }),
    )
    .await;
    assert_corruption_is_effect_free(&fixture).await;
    assert_valid_prefix_resumes_without_tool_replay(&fixture).await;
}
