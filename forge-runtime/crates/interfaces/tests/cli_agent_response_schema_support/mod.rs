use std::{
    fs,
    path::{Path, PathBuf},
    process::{Command, Output, Stdio},
    thread,
    time::{Duration, Instant},
};

#[cfg(unix)]
use std::sync::Arc;

#[cfg(unix)]
use forge_runtime_application::RunService;
#[cfg(unix)]
use forge_runtime_domain::{RunInspection, RunOutcome, RunRecoveryState, RuntimeEventKind};
#[cfg(unix)]
use forge_runtime_infrastructure::SqliteHubStore;
#[cfg(unix)]
use serde_json::{Value, json};
use tempfile::TempDir;

use crate::support::path_text;

#[cfg(unix)]
mod contracts;
mod preflight;
#[cfg(unix)]
mod resume;

const SCHEMA: &str = r#"{"type":"object","properties":{"answer":{"type":"string"}},"required":["answer"],"additionalProperties":false}"#;
const CANARY: &str = "private-response-schema-canary";

struct Fixture {
    workspace: TempDir,
    state: TempDir,
    cwd: TempDir,
}

impl Fixture {
    fn new() -> Self {
        Self {
            workspace: TempDir::new().expect("workspace"),
            state: TempDir::new().expect("state"),
            cwd: TempDir::new().expect("unrelated current directory"),
        }
    }

    fn schema_path(&self) -> PathBuf {
        self.workspace.path().join("response-schema.json")
    }

    fn write_schema(&self) {
        fs::write(self.schema_path(), SCHEMA).expect("write response schema");
    }

    fn command(&self, endpoint: &str, json: bool) -> Command {
        let mut command = Command::new(env!("CARGO_BIN_EXE_forge-runtime"));
        command
            .current_dir(self.cwd.path())
            .args(["--state-dir", path_text(self.state.path())])
            .args(["-C", path_text(self.workspace.path())])
            .env("OPENAI_API_KEY", "dummy-offline-key")
            .env("OPENAI_BASE_URL", endpoint);
        if json {
            command.arg("--json");
        }
        command
    }

    fn agent(&self, endpoint: &str, schema: &Path, json: bool) -> Output {
        let mut command = self.command(endpoint, json);
        command
            .args(["agent", "--model", "offline-schema-model"])
            .args(["--response-schema", path_text(schema)])
            .arg("inspect the response schema contract");
        bounded_output(&mut command)
    }

    #[cfg(unix)]
    fn resume(&self, ambient_endpoint: &str, run_id: &str) -> Output {
        let mut command = self.command(ambient_endpoint, true);
        command.args(["run", "resume", run_id]);
        bounded_output(&mut command)
    }
}

fn bounded_output(command: &mut Command) -> Output {
    let mut child = command
        .stdin(Stdio::null())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
        .expect("spawn bounded schema CLI");
    let deadline = Instant::now() + Duration::from_secs(10);
    loop {
        if child.try_wait().expect("poll schema CLI").is_some() {
            return child.wait_with_output().expect("collect schema CLI output");
        }
        if Instant::now() >= deadline {
            child.kill().expect("kill timed out schema CLI");
            let output = child.wait_with_output().expect("reap schema CLI");
            panic!("schema CLI exceeded 10 seconds: {output:?}");
        }
        thread::sleep(Duration::from_millis(10));
    }
}

#[cfg(unix)]
fn schema_value() -> Value {
    serde_json::from_str(SCHEMA).expect("fixture schema JSON")
}

#[cfg(unix)]
fn assert_format(request: &Value) {
    assert_eq!(
        request["text"],
        json!({"format": {
            "type": "json_schema",
            "name": "forge_agent_result",
            "strict": true,
            "schema": schema_value(),
        }})
    );
}

#[cfg(unix)]
fn inspection(fixture: &Fixture) -> RunInspection {
    let store = Arc::new(
        SqliteHubStore::open(fixture.state.path().join("hub.sqlite3"))
            .expect("open persisted schema Hub"),
    );
    let service = RunService::new(store);
    let runs = service.list_runs(None, 10).expect("list schema Runs");
    assert_eq!(runs.len(), 1);
    service
        .inspect_run(&runs[0].run_id)
        .expect("inspect schema Run")
}

#[cfg(unix)]
fn assert_schema_failure(fixture: &Fixture, output: &Output) -> RunInspection {
    assert!(!output.status.success());
    assert!(
        String::from_utf8_lossy(&output.stderr).contains("response_schema_invalid"),
        "{}",
        String::from_utf8_lossy(&output.stderr)
    );
    assert!(fixture.state.path().join("hub.sqlite3").is_file());
    let inspection = inspection(fixture);
    assert!(matches!(
        &inspection.recovery.state,
        RunRecoveryState::Terminal { outcome: RunOutcome::Failed { code, .. } }
            if code == "response_schema_invalid"
    ));
    assert!(inspection.events.iter().any(|event| matches!(
        &event.kind,
        RuntimeEventKind::RuntimeError { code, .. } if code == "response_schema_invalid"
    )));
    assert!(!inspection.events.iter().any(|event| matches!(
        &event.kind,
        RuntimeEventKind::RunFinished {
            outcome: RunOutcome::Completed { .. }
        }
    )));
    inspection
}
