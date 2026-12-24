//! Exercise the command inbox with real CLI processes, no model and no Git.
#![cfg(unix)]
#[allow(dead_code)]
#[path = "cli_runtime_control/client.rs"]
mod client;
#[allow(dead_code)]
#[path = "cli_agent_e2e_support/mod.rs"]
mod e2e_support;
#[allow(dead_code)]
#[path = "cli_command_approvals/fixture.rs"]
mod fixture;

use client::{Client, Fixture};
use e2e_support::{LocalResponses, final_stream, tool_stream};
use serde_json::{Value, json};
use std::{
    fs,
    io::Write,
    process::{Command, Stdio},
};

const ID: &str = "cmd-0123456789abcdef0123456789abcdef";
const PATCH: &str = "cp-0123456789abcdef0123456789abcdef";
const SHA: &str = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";

fn list() -> Value {
    json!({"v":1, "id":"inbox", "method":"commands"})
}

fn show() -> Value {
    json!({"v":1, "id":"inspect", "method":"command", "command_id":ID})
}

fn decision(method: &str) -> Value {
    json!({"v":1, "id":"decision", "method":method, "command_id":ID,
           "command_sha256":SHA, "confirm":true})
}

fn operator(f: &Fixture) -> Client {
    Client::open(
        f.command(&f.project)
            .args(["runtime", "serve", "--commands"]),
    )
}

fn failure(pipe: &mut Client, request: &Value, code: &str) {
    pipe.send(format!("{request}\n").as_bytes());
    let response = pipe.failure();
    assert_eq!(response["error"], code, "{request}");
    if code == "invalid_request" && response["id"].is_null() {
        return;
    }
    assert_eq!(response["id"], request["id"]);
}

#[test]
fn commands_must_use_a_dedicated_process() {
    let f = Fixture::new();
    for flags in [
        "serve --commands --approvals",
        "serve --approvals --commands",
        "serve --control --commands",
        "serve --commands --control",
        "serve --commands --commands",
        "serve --commands --model offline-test-model",
        "worker --commands",
        "worker --control --commands",
        "sessions --commands",
    ] {
        let output = f
            .command(&f.project)
            .arg("runtime")
            .args(flags.split_ascii_whitespace())
            .output()
            .unwrap();
        assert_eq!(output.status.code(), Some(2), "{flags}");
        assert!(output.stdout.is_empty());
    }
    let patches = Client::open(
        f.command(&f.project)
            .args(["runtime", "serve", "--approvals"]),
    );
    for mut pipe in [f.observer(), f.control(), patches] {
        for request in [list(), show(), decision("approve"), decision("reject")] {
            failure(&mut pipe, &request, "invalid_request");
        }
        pipe.close();
    }
    assert!(!f.state.exists());
}

#[test]
fn commands_cannot_accept_patch_control_or_observer_frames() {
    let f = Fixture::new();
    let mut pipe = operator(&f);
    for request in [
        json!({"v":1, "id":"list", "method":"approvals"}),
        json!({"v":1, "id":"read", "method":"approval", "checkpoint_id":PATCH}),
        json!({"v":1, "id":"read", "method":"sessions"}),
        client::create("Untrusted title", "control-private-key"),
        client::submit("s"),
        client::scoped("cancel", "s", "r"),
        client::resume("s", "r", 1),
    ] {
        failure(&mut pipe, &request, "invalid_request");
    }
    for method in ["request_approval", "approve", "reject"] {
        let request = json!({"v":1, "id":"patch", "method":method, "checkpoint_id":PATCH,
                             "patch_sha256":SHA, "confirm":true});
        failure(&mut pipe, &request, "invalid_request");
    }
    pipe.close();
    assert!(!f.state.exists());
}

#[test]
fn command_id_digest_and_confirmation_are_strict_and_methods_have_closed_fields() {
    let f = Fixture::new();
    let mut pipe = operator(&f);
    for (field, value) in [
        ("confirm", json!(false)),
        ("confirm", json!("true")),
        ("confirm", Value::Null),
        ("id", json!("bad id")),
        ("v", json!(2)),
        ("all", json!(false)),
        ("patch", json!(false)),
        ("patch_sha256", json!(SHA)),
        ("checkpoint_id", json!(PATCH)),
        ("command_id", json!(PATCH)),
        ("command_id", json!("../x")),
        ("command_id", json!(ID.to_uppercase())),
        ("command_sha256", json!(SHA.to_uppercase())),
        ("command_sha256", json!(&SHA[..63])),
        ("command_sha256", Value::Null),
        ("program", json!("control-private-executable")),
        ("method", json!("command")),
        ("method", json!("commands")),
        ("method", json!("request_approval")),
        ("method", json!("execute")),
    ] {
        let mut request = decision("approve");
        request[field] = value;
        failure(&mut pipe, &request, "invalid_request");
    }
    for field in ["confirm", "command_id", "command_sha256"] {
        let mut request = decision("reject");
        request.as_object_mut().unwrap().remove(field);
        failure(&mut pipe, &request, "invalid_request");
    }
    for (mut request, extra) in [(list(), Value::Null), (show(), json!(false))] {
        request["all"] = extra;
        failure(&mut pipe, &request, "invalid_request");
    }
    pipe.close();
    assert!(!f.state.exists());
}

#[test]
fn explicit_command_ids_never_select_a_patch_and_cli_requires_exact_confirmation() {
    let f = Fixture::new();
    let upper = SHA.to_uppercase();
    for args in [
        vec!["command", PATCH],
        vec!["command", ID, "--patch"],
        vec!["command", ID, "--all"],
        vec!["command", "cmd-0123"],
        vec!["commands", "--all", "--all"],
        vec!["commands", ID],
        vec!["request", ID, "--confirm", SHA],
        vec!["show", ID],
        vec!["approve", ID],
        vec!["reject", ID, SHA],
        vec!["approve", ID, "--confirm", &upper],
        vec!["reject", ID, "--confirm", SHA, "--confirm", SHA],
    ] {
        let result = f
            .command(&f.project)
            .arg("approvals")
            .args(&args)
            .output()
            .unwrap();
        assert_eq!(result.status.code(), Some(2), "{args:?}");
        assert!(result.stdout.is_empty());
    }
    assert!(!f.state.exists());
    for args in [
        vec!["command", ID],
        vec!["approve", ID, "--confirm", SHA],
        vec!["reject", ID, "--confirm", SHA],
    ] {
        let result = f
            .command(&f.project)
            .args(["--json", "approvals"])
            .args(&args)
            .output()
            .unwrap();
        assert_eq!(result.status.code(), Some(1), "{args:?}");
        assert!(result.stdout.is_empty());
        let error: Value = serde_json::from_slice(&result.stderr).unwrap();
        assert_eq!(
            error,
            json!({"type":"approvals_failed", "code":"command_not_found"})
        );
    }
    assert!(!f.state.exists());
}

#[test]
fn command_pipe_stays_bound_to_the_original_project() {
    let f = Fixture::new();
    let mut pipe = operator(&f);
    for request in [show(), decision("approve"), decision("reject")] {
        failure(&mut pipe, &request, "command_not_found");
    }
    fs::rename(&f.project, f.project.with_extension("old")).unwrap();
    fs::create_dir(&f.project).unwrap();
    for request in [list(), show(), decision("approve"), decision("reject")] {
        failure(&mut pipe, &request, "unavailable");
    }
    pipe.close();
}

fn requests(mut command: Command, input: &[u8]) -> Vec<Value> {
    let mut child = command
        .args(["runtime", "serve", "--commands"])
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
        .unwrap();
    child.stdin.take().unwrap().write_all(input).unwrap();
    let output = child.wait_with_output().unwrap();
    assert!(output.status.success(), "{output:?}");
    assert!(output.stderr.is_empty());
    let stdout = String::from_utf8(output.stdout).unwrap();
    assert!(!stdout.contains("control-private"));
    stdout
        .lines()
        .map(|line| serde_json::from_str(line).unwrap())
        .collect()
}

#[test]
fn malformed_and_oversized_lines_recover_and_eof_cannot_confirm_a_command() {
    let f = Fixture::new();
    let approve = decision("approve");
    let duplicate = format!("{{\"confirm\":false,{}", &approve.to_string()[1..]);
    let mut all = list();
    all["all"] = json!(true);
    let mut input = vec![b' '; 16 * 1024];
    input.extend_from_slice(format!("{approve}\n{duplicate}\n").as_bytes());
    input.extend_from_slice(b"\xff\n");
    input.extend_from_slice(format!("{}\n{all}\n{approve}", list()).as_bytes());
    let responses = requests(f.command(&f.project), &input);
    assert_eq!(responses.len(), 6);
    assert_eq!(responses[0]["error"], "request_too_large");
    let invalid = json!({"v":1, "ok":false, "id":null, "error":"invalid_request"});
    for i in [1, 2, 5] {
        assert_eq!(responses[i], invalid);
    }
    let empty = json!({"type":"command_list", "truncated":false, "commands":[]});
    let success = json!({"v":1, "ok":true, "method":"commands", "id":"inbox", "data":empty});
    assert_eq!(responses[3], success);
    assert_eq!(responses[4], success);
    let output = f
        .command(&f.project)
        .args(["--json", "approvals", "commands", "--all"])
        .output()
        .unwrap();
    assert!(output.status.success(), "{output:?}");
    assert_eq!(
        serde_json::from_slice::<Value>(&output.stdout).unwrap(),
        empty
    );
    assert!(!f.state.exists());
}

fn check_terminal(f: &fixture::Fixture, request: &fixture::Request) {
    let output = Command::new(env!("CARGO_BIN_EXE_forge-runtime"))
        .env_clear()
        .env("HOME", f.root.path())
        .env("TOKIO_WORKER_THREADS", "2")
        .arg("--state-dir")
        .arg(&f.state)
        .arg("-C")
        .arg(&f.project)
        .args(["approvals", "command", &request.id])
        .output()
        .unwrap();
    assert!(output.status.success(), "{output:?}");
    assert!(output.stdout.is_empty());
    let rendered = String::from_utf8(output.stderr).unwrap();
    for expected in [
        &request.digest,
        &request.id,
        &request.run,
        "program: \"/bin/sh\"",
        "argv[0]: \"-c\"",
        &format!("argv[1]: \"{}\"", fixture::SCRIPT),
        "cwd: \".\"",
        "timeout_ms: 5000",
        "tool_call_id: \"call-1\"",
    ] {
        assert!(rendered.contains(expected), "{rendered}");
    }
}

fn invalid_decisions_leave_command_pending(f: &fixture::Fixture, pending: &fixture::Request) {
    let mut command = f.project_cli(&f.project);
    let mut pipe = Client::open(command.args(["runtime", "serve", "--commands"]));
    let mut request = decision("approve");
    request["command_id"] = json!(pending.id);
    request["command_sha256"] = json!(pending.digest);
    let mut wrong = request.clone();
    wrong["command_sha256"] = json!("0".repeat(64));
    failure(&mut pipe, &wrong, "command_digest_mismatch");
    let mut mixed = request.clone();
    mixed["patch_sha256"] = json!(SHA);
    failure(&mut pipe, &mixed, "invalid_request");
    let mut unconfirmed = request.clone();
    unconfirmed["confirm"] = json!(false);
    failure(&mut pipe, &unconfirmed, "invalid_request");
    pipe.send(request.to_string().as_bytes());
    pipe.eof();
    assert_eq!(pipe.failure()["error"], "invalid_request");
    pipe.close();
    assert_eq!(f.show(pending)["status"], "pending");
}

#[test]
fn a_rejection_on_the_command_pipe_has_a_replayable_cli_receipt() {
    let f = fixture::Fixture::new();
    let server = LocalResponses::start(vec![fixture::invocation(1), final_stream("done")]);
    let mut agent = f.spawn(&server, fixture::ARGS);
    let pending = f.pending(&mut agent);
    check_terminal(&f, &pending);
    invalid_decisions_leave_command_pending(&f, &pending);
    let mut inspect = show();
    inspect["command_id"] = json!(pending.id);
    let mut reject = decision("reject");
    reject["command_id"] = json!(pending.id);
    reject["command_sha256"] = json!(pending.digest);
    let input = format!("{}\n{inspect}\n{reject}\n", list());
    let responses = requests(f.project_cli(&f.project), input.as_bytes());
    assert_eq!(responses.len(), 3);
    let row = &responses[0]["data"]["commands"][0];
    assert_eq!(row["command_id"], pending.id);
    assert!(row.get("argv").is_none());
    let details = &responses[1]["data"];
    assert_eq!(details["argv"], json!(["-c", fixture::SCRIPT]));
    assert_eq!(details["command_sha256"], pending.digest);
    assert_eq!(details["status"], "pending");
    let receipt = &responses[2]["data"];
    assert_eq!(receipt["status"], "rejected");
    assert_eq!(receipt["replayed"], false);
    assert!(!receipt.to_string().contains(fixture::SCRIPT));
    agent.finish(0);
    assert_eq!(f.decide(&pending, "reject")["replayed"], true);
    assert!(!f.marker().exists());
    assert_eq!(server.finish().len(), 2);
}
