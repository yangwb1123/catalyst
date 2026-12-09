use std::{
    path::Path,
    sync::{
        Arc,
        atomic::{AtomicUsize, Ordering},
    },
};

use forge_runtime_application::{AgentRuntime, ConversationHistory, RuntimeError, ToolCatalog};
use forge_runtime_domain::{
    AgentResponseSchemaConfig, CURRENT_AGENT_TOOLSET_VERSION, Cancellation, Capability, Message,
    ModelEventStream, ModelProvider, ModelRequest, PROTOCOL_VERSION, RUN_STORE_VERSION,
    RunExecution, RunInspection, RunLimits, RunOutcome, RunProvider, RunRecord, RunRecoveryState,
    RunRequest, RunResult, RunResumePoint, RuntimeEvent, RuntimeEventKind, WorkspaceOpenError,
    WorkspaceReadCapability, WorkspaceReadFactory,
};
use forge_runtime_infrastructure::{
    CapStdAgentWorkspace, CapStdWorkspaceFactory, MemoryEventSink, ReadFileTool,
};
use tempfile::TempDir;

const RAW_ANSWER: &str = " \n{ \"result\" : \"done\" }\n";
const FENCED_ANSWER: &str = "```json\n{\"result\":\"done\"}\n```";

#[derive(Default)]
struct CountingProvider(AtomicUsize);

impl ModelProvider for CountingProvider {
    fn stream(&self, _request: ModelRequest) -> ModelEventStream {
        self.0.fetch_add(1, Ordering::SeqCst);
        Box::pin(futures_util::stream::empty())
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

struct Fixture {
    workspace: TempDir,
    provider: Arc<CountingProvider>,
    factory: Arc<CountingWorkspaceFactory>,
}

impl Fixture {
    fn new() -> Self {
        Self {
            workspace: TempDir::new().expect("workspace"),
            provider: Arc::default(),
            factory: Arc::default(),
        }
    }

    fn request(&self) -> RunRequest {
        RunRequest {
            session_id: "conversation-1".into(),
            run_id: "run-1".into(),
            prompt: "durable prompt".into(),
            system_prompt: "persisted system prompt".into(),
            workspace: self.workspace.path().to_path_buf(),
            allowed_capabilities: vec![Capability::WorkspaceRead],
            limits: RunLimits::default(),
        }
    }

    fn record(&self, response_format: Option<AgentResponseSchemaConfig>) -> RunRecord {
        let bundle = CapStdAgentWorkspace::open(self.workspace.path()).expect("Agent workspace");
        let workspace_identity = Some(bundle.workspace_identity().clone());
        let endpoint = "http://127.0.0.1:11434/v1".into();
        let model = "offline-fixture".into();
        let toolset_version = CURRENT_AGENT_TOOLSET_VERSION;
        let provider = match response_format {
            Some(response_format) => RunProvider::OpenAiAgentJsonSchema {
                endpoint,
                model,
                dev: false,
                toolset_version,
                workspace_identity,
                response_format,
            },
            None => RunProvider::OpenAiAgent {
                endpoint,
                model,
                dev: false,
                toolset_version,
                workspace_identity,
            },
        };
        run_record(provider)
    }

    fn runtime(&self, setter: Option<AgentResponseSchemaConfig>) -> AgentRuntime {
        let bundle = CapStdAgentWorkspace::open(self.workspace.path()).expect("Agent workspace");
        let mut tools = ToolCatalog::default();
        tools.register(Arc::new(ReadFileTool)).expect("read tool");
        tools
            .register(Arc::new(bundle.list_files_tool()))
            .expect("list tool");
        tools
            .register(Arc::new(bundle.search_text_tool()))
            .expect("search tool");
        let runtime = AgentRuntime::new(self.provider.clone(), tools, self.factory.clone());
        match setter {
            Some(config) => runtime.with_response_schema(config.validate().expect("setter schema")),
            None => runtime,
        }
    }

    fn assert_effect_counts(&self, workspace_opens: usize) {
        assert_eq!(self.provider.0.load(Ordering::SeqCst), 0);
        assert_eq!(self.factory.0.load(Ordering::SeqCst), workspace_opens);
    }
}

fn config() -> AgentResponseSchemaConfig {
    AgentResponseSchemaConfig::from_schema_bytes(
        br#"{"type":"object","properties":{"result":{"type":"string"}},"required":["result"],"additionalProperties":false}"#,
    )
    .expect("supported schema")
}

fn different_config() -> AgentResponseSchemaConfig {
    AgentResponseSchemaConfig::from_schema_bytes(
        br#"{"type":"object","properties":{"result":{"type":"boolean"}},"required":["result"],"additionalProperties":false}"#,
    )
    .expect("different supported schema")
}

fn run_record(provider: RunProvider) -> RunRecord {
    RunRecord {
        v: RUN_STORE_VERSION,
        run_id: "run-1".into(),
        conversation_id: "conversation-1".into(),
        prompt_id: "prompt-1".into(),
        project_id: "project-1".into(),
        execution: RunExecution {
            provider,
            system_prompt: "persisted system prompt".into(),
            allowed_read_paths: Vec::new(),
            limits: RunLimits::default(),
        },
        protocol_version: PROTOCOL_VERSION,
        created_at_ms: 1,
    }
}

fn event(seq: u64, kind: RuntimeEventKind) -> RuntimeEvent {
    RuntimeEvent {
        v: PROTOCOL_VERSION,
        session_id: "conversation-1".into(),
        run_id: "run-1".into(),
        seq,
        emitted_at_ms: seq,
        kind,
    }
}

fn finish_inspection(record: RunRecord, answer: &str) -> RunInspection {
    let kinds = [
        RuntimeEventKind::RunStarted {
            prompt: "durable prompt".into(),
        },
        RuntimeEventKind::MessageCommitted {
            message: Message::User {
                text: "durable prompt".into(),
            },
        },
        RuntimeEventKind::TurnStarted { turn: 1 },
        RuntimeEventKind::AssistantDelta {
            delta: answer.into(),
        },
        RuntimeEventKind::MessageCommitted {
            message: Message::Assistant {
                text: answer.into(),
                tool_calls: Vec::new(),
            },
        },
    ];
    let events = (1..)
        .zip(kinds)
        .map(|(seq, kind)| event(seq, kind))
        .collect();
    let inspection = RunInspection::validate(record, events).expect("valid incomplete prefix");
    assert_eq!(inspection.recovery.state, RunRecoveryState::Incomplete);
    assert_eq!(
        inspection.resume_point().expect("resume point"),
        RunResumePoint::Finish {
            outcome: RunOutcome::Completed {
                answer: answer.into()
            }
        }
    );
    inspection
}

async fn resume(
    fixture: &Fixture,
    inspection: RunInspection,
    setter: Option<AgentResponseSchemaConfig>,
) -> (Result<RunResult, RuntimeError>, Vec<RuntimeEvent>) {
    let mut sink = MemoryEventSink::default();
    let result = fixture
        .runtime(setter)
        .resume_with_inspection(
            fixture.request(),
            inspection,
            ConversationHistory::default(),
            Cancellation::default(),
            &mut sink,
        )
        .await;
    (result, sink.into_events())
}

fn terminal_inspection(mut prefix: RunInspection, appended: Vec<RuntimeEvent>) -> RunInspection {
    prefix.events.extend(appended);
    RunInspection::validate(prefix.run, prefix.events).expect("valid appended terminal journal")
}

async fn assert_bad_answer(answer: &str) {
    for setter in [None, Some(config())] {
        let fixture = Fixture::new();
        let prefix = finish_inspection(fixture.record(Some(config())), answer);
        let (result, events) = resume(&fixture, prefix.clone(), setter).await;
        let error = result.expect_err("stored schema must constrain recovered completion");
        assert!(matches!(error, RuntimeError::ResponseSchema));
        assert_eq!(error.code(), "response_schema_invalid");
        fixture.assert_effect_counts(1);
        assert_eq!(events.len(), 2);
        assert!(matches!(
            &events[0].kind,
            RuntimeEventKind::RuntimeError { code, .. } if code == "response_schema_invalid"
        ));
        assert!(events.iter().all(|event| !matches!(
            event.kind,
            RuntimeEventKind::RunFinished {
                outcome: RunOutcome::Completed { .. }
            }
        )));
        assert!(matches!(
            terminal_inspection(prefix, events).recovery.state,
            RunRecoveryState::Terminal { outcome: RunOutcome::Failed { code, .. } }
                if code == "response_schema_invalid"
        ));
    }
}

async fn assert_valid_answer(setter: Option<AgentResponseSchemaConfig>) {
    let fixture = Fixture::new();
    let prefix = finish_inspection(fixture.record(Some(config())), RAW_ANSWER);
    let (result, events) = resume(&fixture, prefix.clone(), setter).await;
    let expected = RunOutcome::Completed {
        answer: RAW_ANSWER.into(),
    };
    assert_eq!(result.expect("recovered JSON completes").outcome, expected);
    fixture.assert_effect_counts(1);
    assert_eq!(events.len(), 1);
    assert_eq!(events[0].seq, 6);
    assert_eq!(
        terminal_inspection(prefix, events).recovery.state,
        RunRecoveryState::Terminal { outcome: expected }
    );
}

async fn assert_preflight_rejection(
    fixture: &Fixture,
    record: RunRecord,
    setter: Option<AgentResponseSchemaConfig>,
    message: &str,
) {
    let prefix = finish_inspection(record, RAW_ANSWER);
    let (result, events) = resume(fixture, prefix, setter).await;
    let error = result.expect_err("invalid binding fails before effects");
    assert!(matches!(&error, RuntimeError::Protocol(detail) if detail == message));
    fixture.assert_effect_counts(0);
    assert!(events.is_empty());
}

#[tokio::test]
async fn recovered_fenced_json_never_completes_or_calls_the_provider() {
    assert_bad_answer(FENCED_ANSWER).await;
}

#[tokio::test]
async fn recovered_wrong_shape_never_completes_or_calls_the_provider() {
    for answer in [
        "{\"result\":true}",
        "{}",
        "{\"result\":\"done\",\"extra\":true}",
    ] {
        assert_bad_answer(answer).await;
    }
}

#[tokio::test]
async fn recovered_duplicate_keys_never_complete_or_call_the_provider() {
    assert_bad_answer("{\"result\":\"first\",\"result\":\"last\"}").await;
}

#[tokio::test]
async fn resume_binds_the_stored_schema_without_a_setter_and_preserves_raw_json() {
    assert_valid_answer(None).await;
}

#[tokio::test]
async fn resume_accepts_an_equal_schema_setter_and_preserves_raw_json() {
    assert_valid_answer(Some(config())).await;
}

#[tokio::test]
async fn resume_rejects_a_different_schema_setter_before_any_effect() {
    let fixture = Fixture::new();
    assert_preflight_rejection(
        &fixture,
        fixture.record(Some(config())),
        Some(different_config()),
        "response schema disagrees with persisted execution configuration",
    )
    .await;
}

#[tokio::test]
async fn plain_agent_resume_rejects_a_schema_setter_before_any_effect() {
    let fixture = Fixture::new();
    assert_preflight_rejection(
        &fixture,
        fixture.record(None),
        Some(config()),
        "response schema disagrees with persisted execution configuration",
    )
    .await;
}

#[tokio::test]
async fn resume_rejects_an_unknown_stored_schema_version_before_any_effect() {
    for setter in [None, Some(config())] {
        let fixture = Fixture::new();
        let mut stored = config();
        stored.profile_version = u16::MAX;
        assert_preflight_rejection(
            &fixture,
            fixture.record(Some(stored)),
            setter,
            "persisted response schema configuration is invalid",
        )
        .await;
    }
}

#[tokio::test]
async fn plain_agent_resume_without_a_setter_preserves_free_text_completion() {
    let fixture = Fixture::new();
    let prefix = finish_inspection(fixture.record(None), FENCED_ANSWER);
    let (result, events) = resume(&fixture, prefix.clone(), None).await;
    let expected = RunOutcome::Completed {
        answer: FENCED_ANSWER.into(),
    };
    assert_eq!(
        result.expect("plain completion is unchanged").outcome,
        expected
    );
    fixture.assert_effect_counts(1);
    assert_eq!(events.len(), 1);
    assert_eq!(
        terminal_inspection(prefix, events).recovery.state,
        RunRecoveryState::Terminal { outcome: expected }
    );
}
