#![cfg(unix)]

#[path = "cli_agent_e2e_support/mod.rs"]
#[allow(dead_code)]
mod e2e_support;
#[allow(dead_code)]
mod support;

use std::{
    fs,
    path::{Path, PathBuf},
    process::{Command, Output},
};

use serde_json::{Value, json};
use tempfile::TempDir;

use e2e_support::{LocalResponses, error_stream, final_stream, tool_stream};
use support::{assert_success, parse_jsonl, path_text, text_field};

const CRITERIA: [&str; 11] = [
    "test_pass",
    "app_test_pass",
    "complexity_violations",
    "arch_violations",
    "architecture",
    "security_findings",
    "dependency_vulnerabilities",
    "lint",
    "coverage",
    "typecheck",
    "build",
];
const PROMPT: &str = "repair note.txt and verify it";
const ACCEPT: &[&str] = &["--dev", "--accept"];

struct Fixture {
    project: TempDir,
    state: TempDir,
}

impl Fixture {
    fn new(action: &str) -> Self {
        let fixture = Self {
            project: TempDir::new().expect("project"),
            state: TempDir::new().expect("state outside project"),
        };
        let root = fixture.project.path();
        fs::create_dir(root.join("harness")).expect("harness directory");
        fs::write(
            root.join("harness/acceptance.mjs"),
            harness(&fixture.calls(), action),
        )
        .expect("Node acceptance fixture");
        fs::write(root.join("note.txt"), "broken\n").expect("tracked source");
        git(root, &["init", "--quiet"]);
        git(root, &["add", "harness/acceptance.mjs", "note.txt"]);
        git(root, &["commit", "--quiet", "-m", "fixture"]);
        fixture
    }

    fn calls(&self) -> PathBuf {
        self.state.path().join("harness-calls")
    }

    fn assert_ran_once(&self) {
        let calls = fs::read_to_string(self.calls()).expect("harness invoked");
        assert_eq!(calls, "[\"--json\"]\n");
    }

    fn command(&self, endpoint: &str) -> Command {
        let mut command = Command::new(env!("CARGO_BIN_EXE_forge-runtime"));
        isolate(&mut command);
        command
            .current_dir(self.state.path())
            .env("HOME", self.state.path())
            .env("OPENAI_API_KEY", "dummy-offline-key")
            .env("OPENAI_BASE_URL", endpoint)
            .args(["--state-dir", path_text(self.state.path())])
            .args(["-C", path_text(self.project.path())]);
        command
    }

    fn invoke(&self, endpoint: &str, options: &[&str], key: Option<&str>) -> Output {
        let mut command = self.command(endpoint);
        if let Some(key) = key {
            command.args(["--idempotency-key", key]);
        }
        command
            .args(["--json", "agent", "--model", "offline-test-model"])
            .args(options)
            .arg(PROMPT)
            .output()
            .expect("run agent")
    }

    fn completed(&self, responses: Vec<String>) -> Value {
        let count = responses.len();
        let server = LocalResponses::start(responses);
        let output = self.invoke(server.endpoint(), ACCEPT, None);
        let event = acceptance_event(&output, "completed");
        self.assert_ran_once();
        assert_eq!(server.finish().len(), count);
        event
    }
}

fn isolate(command: &mut Command) {
    command
        .env_clear()
        .env("PATH", std::env::var_os("PATH").expect("test PATH"))
        .env("GIT_CONFIG_NOSYSTEM", "1")
        .env("GIT_CONFIG_GLOBAL", "/dev/null");
}

fn git(root: &Path, args: &[&str]) {
    let mut command = Command::new("git");
    isolate(&mut command);
    let output = command
        .current_dir(root)
        .args([
            "-c",
            "user.name=Fixture",
            "-c",
            "user.email=test@example.invalid",
        ])
        .args(args)
        .output()
        .expect("run git");
    assert_success(&output);
}

fn harness(calls: &Path, action: &str) -> String {
    format!(
        r"import {{ appendFileSync, readFileSync, writeFileSync }} from 'node:fs';
appendFileSync({calls}, JSON.stringify(process.argv.slice(2)) + '\n');
console.error('private-harness-stderr');
const note = readFileSync('note.txt', 'utf8');
const rows = {names}.map(criterion => ({{
  criterion, status: 'PASS', category: 'applicable', detail: 'private-harness-detail'
}}));
Object.assign(rows.find(row => row.criterion === 'typecheck'),
  {{ status: 'N-A', category: 'inapplicable' }});
{action}
console.log(JSON.stringify(rows));
",
        calls = json!(calls),
        names = json!(CRITERIA),
    )
}

fn assert_private(output: &Output) {
    for stream in [&output.stdout, &output.stderr] {
        let text = String::from_utf8_lossy(stream);
        assert!(!text.contains("private-harness-detail"));
        assert!(!text.contains("private-harness-stderr"));
    }
}

fn acceptance_event(output: &Output, outcome: &str) -> Value {
    assert_private(output);
    let mut events = parse_jsonl(output);
    let event = events
        .pop()
        .unwrap_or_else(|| panic!("no events: {output:?}"));
    assert_eq!(event["type"], "agent_acceptance", "{output:?}");
    assert!(events.iter().all(|e| e["type"] != "agent_acceptance"));
    let finished = events.last().expect("terminal Run event");
    assert_eq!(finished["type"], "run_finished");
    assert_eq!(finished["outcome"]["status"], outcome);
    assert!(event["run_id"].is_string());
    assert_eq!(event["run_id"], finished["run_id"]);
    assert!(event.get("candidate_sha256").is_some());
    assert!(event["criteria"].is_array());
    assert_eq!(output.status.success(), event["status"] == "passed");
    if outcome == "completed" {
        let code = match event["status"].as_str().unwrap() {
            "passed" => 0,
            "failed" => 3,
            "unknown" | "not_run" | "stale" => 4,
            unexpected => panic!("unexpected verification {unexpected}"),
        };
        assert_eq!(output.status.code(), Some(code));
    }
    event
}

fn assert_criteria(event: &Value, test_status: &str) {
    let criteria = event["criteria"].as_array().expect("criterion list");
    assert_eq!(criteria.len(), CRITERIA.len());
    for criterion in CRITERIA {
        let (status, category) = match criterion {
            "test_pass" => (test_status, "applicable"),
            "typecheck" => ("N-A", "inapplicable"),
            _ => ("PASS", "applicable"),
        };
        assert!(criteria.contains(&json!({
            "criterion": criterion, "status": status, "category": category,
        })));
    }
}

#[test]
fn acceptance_checks_the_agent_edit_and_preserves_inapplicable_criteria() {
    let fixture = Fixture::new("if (note.trim() !== 'fixed') process.exit(3);");
    let event = fixture.completed(vec![
        tool_stream(1, "read_file", &json!({"path": "note.txt"})),
        tool_stream(
            2,
            "edit_file",
            &json!({"path": "note.txt", "old_text": "broken\n", "new_text": "fixed\n"}),
        ),
        final_stream("fixed"),
    ]);
    assert_eq!(event["status"], "passed");
    let hash = event["candidate_sha256"].as_str().expect("candidate hash");
    assert_eq!(hash.len(), 64);
    assert_ne!(event["baseline_sha256"], event["candidate_sha256"]);
    assert!(hash.bytes().all(|b| b.is_ascii_hexdigit()));
    assert_criteria(&event, "PASS");
}

#[test]
fn review_receipts_follow_the_verified_candidate_and_expire_on_edits() {
    for (action, status) in [
        ("", "passed"),
        ("rows[0].status = 'FAIL'; process.exitCode = 1;", "failed"),
    ] {
        let fixture = Fixture::new(action);
        let server = LocalResponses::start(vec![final_stream("done")]);
        let output = fixture.invoke(server.endpoint(), &["--dev", "--review", "--accept"], None);
        let event = acceptance_event(&output, "completed");
        assert_eq!(event["status"], status);
        let checkpoint = &parse_jsonl(&output)[0];
        assert_eq!(checkpoint["type"], "agent_checkpoint");
        let id = text_field(checkpoint, &["checkpoint_id"]);
        let work = PathBuf::from(text_field(checkpoint, &["workspace"]));
        let show = || {
            let result = fixture
                .command(server.endpoint())
                .args(["--json", "changes", "show", &id])
                .output()
                .unwrap();
            assert_success(&result);
            assert_private(&result);
            parse_jsonl(&result).remove(0)
        };
        let verified = show();
        assert_eq!(verified["run_id"], event["run_id"]);
        assert_eq!(verified["acceptance"], status);
        fs::write(work.join("note.txt"), "updated after verification\n").unwrap();
        assert_eq!(show()["acceptance"], "stale");
        fixture.assert_ran_once();
        assert_eq!(server.finish().len(), 1);
    }
}

#[test]
fn rejected_acceptance_fails_the_command_even_when_the_agent_completed() {
    let fixture = Fixture::new("rows[0].status = 'FAIL'; process.exitCode = 1;");
    let event = fixture.completed(vec![final_stream("all tests passed")]);
    assert_eq!(event["status"], "failed");
    assert_criteria(&event, "FAIL");
}

#[test]
fn human_rejection_keeps_harness_details_and_stderr_private() {
    let fixture = Fixture::new("rows[0].status = 'FAIL'; process.exitCode = 1;");
    let server = LocalResponses::start(vec![final_stream("done")]);
    let output = fixture
        .command(server.endpoint())
        .args(["agent", "--model", "offline-test-model"])
        .args(ACCEPT)
        .arg(PROMPT)
        .output()
        .expect("run human agent");
    fixture.assert_ran_once();
    assert!(!output.status.success());
    assert!(String::from_utf8_lossy(&output.stderr).contains("[acceptance] failed"));
    assert_private(&output);
    assert_eq!(server.finish().len(), 1);
}

#[test]
fn zero_exit_cannot_override_failed_or_missing_load_bearing_criteria() {
    for action in [
        "rows[0].status = 'FAIL';",
        "rows[0].status = 'N-A'; rows[0].category = 'inapplicable';",
        "rows[0] = rows[1];",
        "rows[0] = Object.values(rows[0]);",
        "rows[0].extra = 'unknown-field';",
        "rows[0].category = 'no_tool';",
        "rows.pop();",
        "process.exitCode = 3;",
    ] {
        let event = Fixture::new(action).completed(vec![final_stream("done")]);
        assert!(event["status"] == "unknown" || event["status"] == "failed");
    }
}

#[test]
fn missing_harness_is_rejected_before_the_model_or_hub() {
    let fixture = Fixture::new("");
    fs::remove_file(fixture.project.path().join("harness/acceptance.mjs")).unwrap();
    let output = fixture.invoke("http://127.0.0.1:9/v1", ACCEPT, None);
    assert!(!output.status.success());
    assert!(output.stdout.is_empty());
    assert!(String::from_utf8_lossy(&output.stderr).contains("acceptance_entry_unavailable"));
    assert!(!fixture.state.path().join("hub.sqlite3").exists());
}

#[test]
fn the_operator_sca_selection_survives_but_agent_secrets_do_not() {
    let fixture = Fixture::new(
        "if (process.env.FORGE_SCA_DB !== 'chosen.json' || process.env.OPENAI_API_KEY ||
             process.env.OPENAI_BASE_URL || process.env.NODE_OPTIONS) process.exit(3);",
    );
    let server = LocalResponses::start(vec![final_stream("done")]);
    let output = fixture
        .command(server.endpoint())
        .env("FORGE_SCA_DB", "chosen.json")
        .env("NODE_OPTIONS", "--invalid")
        .args(["--json", "agent", "--model", "offline-test-model"])
        .args(ACCEPT)
        .arg(PROMPT)
        .output()
        .unwrap();
    assert_eq!(acceptance_event(&output, "completed")["status"], "passed");
    fixture.assert_ran_once();
    assert_eq!(server.finish().len(), 1);
}

#[test]
fn agent_editing_the_gate_entry_does_not_trigger_the_new_program() {
    let fixture = Fixture::new("");
    let server = LocalResponses::start(vec![
        tool_stream(
            1,
            "exec_command",
            &json!({
                "program": "sh", "argv": ["-c", "echo >> harness/acceptance.mjs"],
            }),
        ),
        final_stream("done"),
    ]);
    let output = fixture.invoke(server.endpoint(), ACCEPT, None);
    let event = acceptance_event(&output, "completed");
    assert_eq!(event["status"], "not_run");
    assert_eq!(event["reason"], "acceptance_entry_changed");
    assert!(!fixture.calls().exists());
    assert_eq!(server.finish().len(), 2);
}

#[test]
fn malformed_json_cannot_produce_acceptance() {
    let fixture = Fixture::new("console.log('private-harness-detail {');");
    let event = fixture.completed(vec![final_stream("done")]);
    assert_eq!(event["status"], "unknown");
}

#[test]
fn changes_during_acceptance_make_a_green_verdict_stale() {
    for change in [
        "writeFileSync('note.txt', 'edited\\n');",
        "writeFileSync('untracked.txt', 'new source');",
    ] {
        let event = Fixture::new(change).completed(vec![final_stream("done")]);
        assert_eq!(event["status"], "stale");
    }
}

#[test]
fn terminal_key_replay_never_reruns_or_reuses_acceptance() {
    let fixture = Fixture::new("");
    let server = LocalResponses::start(vec![final_stream("done")]);
    let invoke = || fixture.invoke(server.endpoint(), ACCEPT, Some("accept-once"));
    let first = acceptance_event(&invoke(), "completed");
    assert_eq!(first["status"], "passed");
    fixture.assert_ran_once();

    let replay = acceptance_event(&invoke(), "completed");
    assert_eq!(replay["run_id"], first["run_id"]);
    assert_eq!(replay["status"], "not_run");
    assert!(replay["candidate_sha256"].is_null());
    assert_eq!(replay["criteria"], json!([]));
    fixture.assert_ran_once();
    assert_eq!(server.finish().len(), 1);
}

#[test]
fn failed_agent_does_not_launch_the_harness() {
    let fixture = Fixture::new("");
    let server = LocalResponses::start(vec![error_stream("provider fixture failure")]);
    let output = fixture.invoke(server.endpoint(), ACCEPT, None);
    let event = acceptance_event(&output, "failed");
    assert_eq!(event["status"], "not_run");
    assert!(!fixture.calls().exists());
    assert_eq!(server.finish().len(), 1);
}

#[test]
fn accept_requires_dev_before_opening_the_hub() {
    let fixture = Fixture::new("");
    let output = fixture.invoke("http://127.0.0.1:9/v1", &["--accept"], None);
    assert!(!output.status.success());
    let error = String::from_utf8_lossy(&output.stderr);
    assert!(
        error.contains("--dev") && error.contains("--accept"),
        "{error}"
    );
    assert!(!fixture.state.path().join("hub.sqlite3").exists());
    assert!(!fixture.calls().exists());
}

#[test]
fn dev_without_accept_does_not_launch_the_harness_or_append_a_verdict() {
    let fixture = Fixture::new("");
    let server = LocalResponses::start(vec![final_stream("done")]);
    let output = fixture.invoke(server.endpoint(), &["--dev"], None);
    assert_success(&output);
    let events = parse_jsonl(&output);
    assert_eq!(events.last().expect("event")["type"], "run_finished");
    assert!(!fixture.calls().exists());
    assert_eq!(server.finish().len(), 1);
}
