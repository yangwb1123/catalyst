//! Opt-in proof that one real local process observation survives the native
//! journal, `SQLite` reopen and repair, and the unchanged release evidence guard.
#![cfg(unix)]

use std::{
    env, fs,
    fs::{File, OpenOptions},
    path::{Path, PathBuf},
    process::{Command, Stdio},
    sync::{
        Arc,
        atomic::{AtomicUsize, Ordering},
    },
};

use forge_runtime_application::{AgentRuntime, ConversationHistory, RuntimeError, ToolCatalog};
use forge_runtime_domain::{
    AgentTool, BeginRun, BeginRunDisposition, CURRENT_AGENT_TOOLSET_VERSION, Cancellation,
    Capability, ConversationScope, EventSink, EventSinkError, HubStore, Message, ModelFinishReason,
    RUN_STORE_VERSION, RunExecution, RunInspection, RunOutcome, RunProvider, RunRecoveryState,
    RunRequest, RunResumePoint, RunStore, RuntimeEvent, RuntimeEventKind, ToolContext,
    ToolExecutionFuture, ToolFuture, ToolSpec, execution::fabric::ToolInvocationRef,
};
use forge_runtime_infrastructure::{
    CapStdAgentWorkspace, CapStdWorkspaceFactory, DurableFirstEventSink, JsonlEventSink,
    ReadFileTool, ScriptedProvider, SqliteHubStore,
};
use serde_json::{Value, json};
use tempfile::TempDir;

mod support;

const MARKER: &str = "local-proof-count";
const OUTPUT: &str = "exit_code: 0\nstdout:\n731\nstderr:\n";
const CUT: &str = "intentional test interruption after durable native ToolFinished";

struct CountingExec {
    tool: Arc<dyn AgentTool>,
    calls: Arc<AtomicUsize>,
}

impl AgentTool for CountingExec {
    fn spec(&self) -> ToolSpec {
        self.tool.spec()
    }

    fn execute(&self, arguments: Value, context: ToolContext) -> ToolFuture<'_> {
        self.calls.fetch_add(1, Ordering::SeqCst);
        self.tool.execute(arguments, context)
    }

    fn execute_with_invocation_evidence(
        &self,
        arguments: Value,
        context: ToolContext,
        invocation: ToolInvocationRef,
    ) -> ToolExecutionFuture<'_> {
        self.calls.fetch_add(1, Ordering::SeqCst);
        self.tool
            .execute_with_invocation_evidence(arguments, context, invocation)
    }
}

struct CutAfterNativeFinish(JsonlEventSink<File>);

impl EventSink for CutAfterNativeFinish {
    fn emit(&mut self, event: &RuntimeEvent) -> Result<(), EventSinkError> {
        self.0.emit(event)?;
        if matches!(event.kind, RuntimeEventKind::ToolFinished { .. }) {
            return Err(EventSinkError::new(CUT));
        }
        Ok(())
    }
}

struct Proof {
    temp: TempDir,
    database: PathBuf,
    jsonl: PathBuf,
    workspace: CapStdAgentWorkspace,
    request: RunRequest,
    begin: BeginRun,
    calls: Arc<AtomicUsize>,
}

impl Proof {
    fn create() -> Self {
        let temp = TempDir::new().expect("isolated proof directory");
        let workspace_path = temp.path().join("workspace");
        fs::create_dir(&workspace_path).expect("isolated workspace");
        let workspace_path = workspace_path.canonicalize().expect("physical workspace");
        let workspace = CapStdAgentWorkspace::open(&workspace_path).expect("native workspace");
        let database = temp.path().join("private-state").join("hub.sqlite3");
        let jsonl = temp.path().join("native.jsonl");
        let store = SqliteHubStore::open(&database).expect("temporary SQLite");
        let mut request = support::request(&temp);
        request.workspace = workspace_path;
        request.allowed_capabilities = vec![
            Capability::WorkspaceRead,
            Capability::WorkspaceWrite,
            Capability::Process,
        ];
        let begin = bind_run(&store, &workspace, &mut request);
        let created = store.begin_run(&begin).expect("durable Run intent");
        assert_eq!(created.disposition, BeginRunDisposition::Created);
        assert!(store.inspect_run(&begin.run_id).unwrap().events.is_empty());
        Self {
            temp,
            database,
            jsonl,
            workspace,
            request,
            begin,
            calls: Arc::new(AtomicUsize::new(0)),
        }
    }

    fn runtime(&self, turns: Vec<support::ScriptedTurn>) -> AgentRuntime {
        let mut catalog = ToolCatalog::default();
        let tools: Vec<Arc<dyn AgentTool>> = vec![
            Arc::new(ReadFileTool),
            Arc::new(self.workspace.list_files_tool()),
            Arc::new(self.workspace.search_text_tool()),
            Arc::new(self.workspace.edit_file_tool()),
            Arc::new(CountingExec {
                tool: Arc::new(self.workspace.exec_command_tool()),
                calls: self.calls.clone(),
            }),
        ];
        for tool in tools {
            catalog.register(tool).expect("exact Agent tool catalog");
        }
        AgentRuntime::new(
            Arc::new(ScriptedProvider::new(turns)),
            catalog,
            Arc::new(CapStdWorkspaceFactory),
        )
    }

    fn inspect(&self) -> RunInspection {
        SqliteHubStore::open(&self.database)
            .expect("reopen proof database")
            .inspect_run(&self.begin.run_id)
            .expect("validate durable evidence")
    }

    fn assert_one_process(&self) {
        assert_eq!(self.calls.load(Ordering::SeqCst), 1);
        assert_eq!(
            fs::read(self.request.workspace.join(MARKER)).unwrap(),
            b"731\n"
        );
    }
}

fn bind_run(
    store: &SqliteHubStore,
    workspace: &CapStdAgentWorkspace,
    request: &mut RunRequest,
) -> BeginRun {
    let project = store.open_project(&request.workspace).expect("Project");
    let conversation = store
        .create_conversation(
            &ConversationScope::Project(project.id.clone()),
            "F0 local proof",
            "local-proof-conversation",
        )
        .expect("bound Conversation");
    let prompt = store
        .append_prompt(
            &conversation.id,
            "user",
            &request.prompt,
            "local-proof-prompt",
        )
        .expect("bound user Prompt");
    request.session_id.clone_from(&conversation.id);
    BeginRun {
        v: RUN_STORE_VERSION,
        run_id: request.run_id.clone(),
        conversation_id: conversation.id,
        prompt_id: prompt.id,
        project_id: project.id,
        execution: RunExecution {
            // A durable Agent descriptor only. This test never resolves or
            // dials it; both runtime phases use in-process scripted turns.
            provider: RunProvider::OpenAiAgent {
                endpoint: "http://127.0.0.1".into(),
                model: "offline-local-proof".into(),
                dev: true,
                toolset_version: CURRENT_AGENT_TOOLSET_VERSION,
                workspace_identity: Some(workspace.workspace_identity().clone()),
            },
            system_prompt: request.system_prompt.clone(),
            allowed_read_paths: Vec::new(),
            limits: request.limits.clone(),
        },
        idempotency_key: "local-proof-run".into(),
        created_at_ms: 1,
    }
}

async fn execute_until_durable_finish(proof: &Proof) {
    let store = SqliteHubStore::open(&proof.database).expect("SQLite writer");
    let native = OpenOptions::new()
        .create_new(true)
        .write(true)
        .open(&proof.jsonl)
        .expect("fresh native event capture");
    let mut downstream = CutAfterNativeFinish(JsonlEventSink::new(native));
    let mut sink = DurableFirstEventSink::new(&store, &mut downstream);
    let turn = support::tool_turn(
        vec![support::tool_call(
            "numeric-local-process",
            "exec_command",
            json!({"program": "/bin/sh", "argv": ["-c",
                "printf '%s\\n' 731 >> local-proof-count && printf %s 731"], "timeout_ms": 5000}),
        )],
        ModelFinishReason::ToolUse,
    );
    let error = proof
        .runtime(vec![turn])
        .run(proof.request.clone(), Cancellation::default(), &mut sink)
        .await
        .expect_err("test cuts delivery after native effect is durable");
    assert!(matches!(error, RuntimeError::EventSink(error) if error.message == CUT));
}

async fn resume(proof: &Proof, prefix: RunInspection) {
    let store = SqliteHubStore::open(&proof.database).expect("resume SQLite writer");
    let file = OpenOptions::new()
        .append(true)
        .open(&proof.jsonl)
        .expect("same native event capture");
    let mut downstream = JsonlEventSink::new(file);
    let mut sink = DurableFirstEventSink::new(&store, &mut downstream);
    let result = proof
        .runtime(vec![support::completed("local proof done")])
        .resume_with_inspection(
            proof.request.clone(),
            prefix,
            ConversationHistory::default(),
            Cancellation::default(),
            &mut sink,
        )
        .await
        .expect("resume the stored tool result without re-executing it");
    assert_eq!(result.outcome, terminal_outcome());
}

fn terminal_outcome() -> RunOutcome {
    RunOutcome::Completed {
        answer: "local proof done".into(),
    }
}

fn assert_replays(proof: &Proof, terminal: &RunInspection, finished: &RuntimeEvent) {
    let store = SqliteHubStore::open(&proof.database).expect("replay SQLite writer");
    store
        .append_event(finished)
        .expect("exact native event replay");
    let mut drifted = finished.clone();
    if let RuntimeEventKind::ToolFinished { output, .. } = &mut drifted.kind {
        output.push_str("drift");
    } else {
        panic!("test intended to alter the original native tool event");
    }
    assert!(
        store.append_event(&drifted).is_err(),
        "same-sequence drift rejected"
    );
    let replayed = store
        .begin_run(&proof.begin)
        .expect("replay same Run intent");
    assert_eq!(replayed.disposition, BeginRunDisposition::Replayed);
    assert_eq!(replayed.run, terminal.run);
    assert_eq!(store.inspect_run(&proof.begin.run_id).unwrap(), *terminal);
    proof.assert_one_process();
}

fn native_bytes(events: &[RuntimeEvent]) -> Vec<u8> {
    let mut emitter = JsonlEventSink::new(Vec::new());
    for event in events {
        emitter
            .emit(event)
            .expect("reserialize the admitted native event");
    }
    emitter.into_inner()
}

const PYTHON_GUARD: &str = r#"
import hashlib
import json
from pathlib import Path
import sys

sys.path.insert(0, sys.argv[1])
import forge_runtime_release_smoke as smoke

native = Path(sys.argv[2]).read_bytes()
events = [json.loads(line) for line in native.splitlines()]
inspection = json.loads(Path(sys.argv[3]).read_bytes())
smoke.require(inspection["recovery"]["status"] == "terminal", "SQLite Run is not terminal")
smoke.require(inspection["events"] == events, "SQLite events differ from native capture")
smoke.verify_tool_events(events, {"exec_command": sys.argv[4]})
print(f"LOCAL_NATIVE_F0_PASS events={len(events)} jsonl_sha256={hashlib.sha256(native).hexdigest()}")
"#;

fn check_same_native_output_with_python(proof: &Proof, terminal: &RunInspection, python: &Path) {
    let scripts = Path::new(env!("CARGO_MANIFEST_DIR"))
        .join("../../../scripts")
        .canonicalize()
        .expect("same-tree release-smoke source");
    let inspection_path = proof.temp.path().join("sqlite-inspection.json");
    serde_json::to_writer(File::create(&inspection_path).unwrap(), terminal)
        .expect("native inspection JSON");
    let checked = Command::new(python)
        .env_clear()
        .current_dir(proof.temp.path())
        .stdin(Stdio::null())
        .args(["-I", "-B", "-S", "-c", PYTHON_GUARD])
        .arg(scripts)
        .arg(&proof.jsonl)
        .arg(inspection_path)
        .arg(OUTPUT)
        .output()
        .expect("run existing offline Python release evidence guard");
    assert!(
        checked.status.success(),
        "release evidence guard: {}",
        String::from_utf8_lossy(&checked.stderr)
    );
    let receipt = String::from_utf8(checked.stdout).expect("proof result UTF-8");
    assert!(receipt.starts_with("LOCAL_NATIVE_F0_PASS events="));
    print!("{receipt}");
}

fn assert_resumed_terminal(proof: &Proof, terminal: &RunInspection, prefix_count: usize) {
    assert_eq!(
        terminal.recovery.state,
        RunRecoveryState::Terminal {
            outcome: terminal_outcome()
        }
    );
    assert!(matches!(
        terminal.events[prefix_count].kind,
        RuntimeEventKind::MessageCommitted {
            message: Message::Tool { .. }
        }
    ));
    assert!(
        terminal.events[prefix_count..]
            .iter()
            .all(|event| !matches!(
                event.kind,
                RuntimeEventKind::ToolStarted { .. } | RuntimeEventKind::ToolFinished { .. }
            ))
    );
    assert_eq!(
        fs::read(&proof.jsonl).unwrap(),
        native_bytes(&terminal.events)
    );
}

#[tokio::test]
#[ignore = "opt-in native Unix process + Python guard; set FORGE_F0_PYTHON to an absolute executable"]
async fn local_exec_sqlite_resume_and_release_guard_use_the_same_native_events() {
    let python = PathBuf::from(env::var_os("FORGE_F0_PYTHON").expect("explicit F0 Python opt-in"));
    assert!(
        python.is_absolute(),
        "use an absolute Python executable path"
    );
    let python = python
        .canonicalize()
        .expect("preinstalled Python executable");
    assert!(
        Path::new("/bin/sh").is_file(),
        "native process prerequisite missing"
    );
    let proof = Proof::create();
    execute_until_durable_finish(&proof).await;
    let prefix = proof.inspect();
    assert!(matches!(
        prefix.resume_point().unwrap(),
        RunResumePoint::CommitToolMessage { .. }
    ));
    assert_eq!(
        fs::read(&proof.jsonl).unwrap(),
        native_bytes(&prefix.events)
    );
    let finished = prefix.events.last().unwrap().clone();
    assert!(matches!(
        finished.kind,
        RuntimeEventKind::ToolFinished { .. }
    ));
    let prefix_count = prefix.events.len();
    proof.assert_one_process();

    resume(&proof, prefix).await;
    let terminal = proof.inspect();
    assert_resumed_terminal(&proof, &terminal, prefix_count);
    assert_replays(&proof, &terminal, &finished);
    check_same_native_output_with_python(&proof, &terminal, &python);
}
