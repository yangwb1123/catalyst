//! Drive the operator protocol using real private pipes and Git checkouts.
#![cfg(unix)]
#[allow(dead_code)]
#[path = "cli_runtime_control/client.rs"]
mod client;

use client::Fixture;
use serde_json::{Value, json};
use std::{
    fs,
    io::{BufRead, BufReader, Write},
    os::unix::fs::symlink,
    path::Path,
    process::{Child, Command, Stdio},
    sync::mpsc::{self, Receiver},
    thread,
    time::Duration,
};
use tempfile::TempDir;

const TIMEOUT: Duration = Duration::from_secs(20);
const PROPOSAL: &str = "private-patch-marker\n";

fn command(f: &Fixture, project: &Path) -> Command {
    let mut cmd = f.command(project);
    cmd.env("PATH", std::env::var_os("PATH").unwrap())
        .env("GIT_CONFIG_NOSYSTEM", "1")
        .env("GIT_CONFIG_GLOBAL", "/dev/null");
    cmd
}

fn cli(f: &Fixture, args: &[&str]) -> Value {
    let output = command(f, &f.project)
        .arg("--json")
        .args(args)
        .output()
        .unwrap();
    assert!(output.status.success(), "{output:?}");
    serde_json::from_slice(&output.stdout).unwrap()
}

fn checkpoint(f: &Fixture, proposal: &str) -> Value {
    let git = Command::new("git")
        .current_dir(&f.project)
        .env_clear()
        .env("PATH", std::env::var_os("PATH").unwrap())
        .env("GIT_CONFIG_NOSYSTEM", "1")
        .args(["init", "--quiet", "--template="])
        .output()
        .unwrap();
    assert!(git.status.success(), "{git:?}");
    fs::write(f.project.join("README.md"), "before\n").unwrap();
    let row = cli(f, &["changes", "start"]);
    let workspace = Path::new(row["workspace"].as_str().unwrap());
    fs::write(workspace.join("README.md"), proposal).unwrap();
    cli(
        f,
        &["changes", "show", row["checkpoint_id"].as_str().unwrap()],
    )
}

struct Pipe {
    child: Child,
    lines: Receiver<String>,
}

impl Pipe {
    fn at(f: &Fixture, project: &Path) -> Self {
        let mut child = command(f, project)
            .args(["runtime", "serve", "--approvals"])
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .spawn()
            .unwrap();
        let reader = BufReader::new(child.stdout.take().unwrap());
        let (tx, lines) = mpsc::channel();
        thread::spawn(move || {
            for line in reader.lines() {
                if tx.send(line.unwrap()).is_err() {
                    break;
                }
            }
        });
        Self { child, lines }
    }

    fn raw(&mut self, frame: &[u8], eof: bool) -> Value {
        self.child.stdin.as_mut().unwrap().write_all(frame).unwrap();
        if eof {
            drop(self.child.stdin.take());
        }
        let line = self.lines.recv_timeout(TIMEOUT).expect("one flushed reply");
        assert!(line.len() < 128 * 1024);
        assert!(!line.contains("control-private"), "{line}");
        let value: Value = serde_json::from_str(&line).unwrap();
        assert_eq!(value["v"], 1);
        value
    }

    fn success(&mut self, request: &Value) -> Value {
        let value = self.raw(format!("{request}\n").as_bytes(), false);
        assert_eq!(value["id"], request["id"]);
        assert_eq!(value["ok"], true, "{value}");
        assert_eq!(value["method"], request["method"]);
        assert_eq!(value.as_object().unwrap().len(), 5);
        assert!(value["data"].is_object());
        if request["patch"] != true {
            assert!(!value.to_string().contains(PROPOSAL.trim_end()));
        }
        value["data"].clone()
    }

    fn error(&mut self, request: &Value) -> Value {
        let value = self.raw(format!("{request}\n").as_bytes(), false);
        assert_eq!(value["ok"], false, "{value}");
        assert_eq!(value.as_object().unwrap().len(), 4);
        assert!(value["id"].is_null() || value["id"] == request["id"]);
        assert!(!value.to_string().contains(PROPOSAL.trim_end()));
        value["error"].clone()
    }

    fn close(mut self) {
        drop(self.child.stdin.take());
        assert_eq!(
            self.lines.recv_timeout(TIMEOUT),
            Err(mpsc::RecvTimeoutError::Disconnected)
        );
        assert!(self.child.wait().unwrap().success());
        let mut err = String::new();
        std::io::Read::read_to_string(&mut self.child.stderr.take().unwrap(), &mut err).unwrap();
        assert!(err.is_empty(), "{err}");
    }
}

impl Drop for Pipe {
    fn drop(&mut self) {
        let _ = self.child.kill();
        let _ = self.child.wait();
    }
}

fn action(method: &str, cp: &Value) -> Value {
    json!({"v":1,"id":"operation","method":method,"checkpoint_id":cp["checkpoint_id"],
        "patch_sha256":cp["patch_sha256"],"confirm":true})
}

fn list() -> Value {
    json!({"v":1,"id":"ls","method":"approvals"})
}

fn show(cp: &Value) -> Value {
    json!({"v":1,"id":"review","method":"approval","checkpoint_id":cp["checkpoint_id"]})
}

#[test]
fn empty_inbox_and_unknown_decisions_leave_a_fresh_state_directory_absent() {
    let f = Fixture::new();
    let mut pipe = Pipe::at(&f, &f.project);
    let empty = json!({"type":"approval_list","checkpoints":[],"truncated":false});
    assert_eq!(pipe.success(&list()), empty);
    let cp =
        json!({"checkpoint_id":format!("cp-{}", "a".repeat(32)), "patch_sha256":"0".repeat(64)});
    assert_eq!(pipe.error(&show(&cp)), "approval_not_available");
    for method in ["request_approval", "approve", "reject"] {
        assert_eq!(pipe.error(&action(method, &cp)), "approval_not_available");
    }
    assert!(!f.state.exists());
    // The process can observe a later request created by the CLI.
    let cp = checkpoint(&f, PROPOSAL);
    let id = cp["checkpoint_id"].as_str().unwrap();
    let digest = cp["patch_sha256"].as_str().unwrap();
    cli(&f, &["approvals", "request", id, "--confirm", digest]);
    assert_eq!(pipe.success(&list())["checkpoints"][0]["checkpoint_id"], id);
    pipe.close();
    assert!(!f.state.join("hub.sqlite3").exists());
}

#[test]
fn exchange_is_shared_with_the_cli_in_both_directions_without_a_hub() {
    let f = Fixture::new();
    let cp = checkpoint(&f, PROPOSAL);
    let id = cp["checkpoint_id"].as_str().unwrap();
    let mut pipe = Pipe::at(&f, &f.project);
    assert_eq!(pipe.success(&list()), cli(&f, &["approvals", "list"]));
    let request = action("request_approval", &cp);
    assert_eq!(pipe.success(&request)["status"], "awaiting_approval");
    assert_eq!(pipe.success(&request)["replayed"], true);
    let summary = pipe.success(&show(&cp));
    assert_eq!(summary, cli(&f, &["approvals", "show", id]));
    assert!(summary.get("patch").is_none());
    let mut preview = show(&cp);
    preview["patch"] = json!(true);
    assert_eq!(
        pipe.success(&preview),
        cli(&f, &["approvals", "show", id, "--patch"])
    );
    let digest = cp["patch_sha256"].as_str().unwrap();
    cli(&f, &["approvals", "approve", id, "--confirm", digest]);
    assert_eq!(pipe.success(&list())["checkpoints"], json!([]));
    let all = json!({"v":1,"method":"approvals","id":"decisions","all":true});
    assert_eq!(pipe.success(&all), cli(&f, &["approvals", "list", "--all"]));
    assert_eq!(pipe.success(&action("approve", &cp))["replayed"], true);
    assert!(pipe.error(&action("reject", &cp)).is_string());
    pipe.close();
    assert_eq!(
        fs::read_to_string(f.project.join("README.md")).unwrap(),
        PROPOSAL
    );
    assert!(!f.state.join("hub.sqlite3").exists());
}

#[test]
fn mixed_server_modes_and_control_operations_are_rejected() {
    let f = Fixture::new();
    for args in [
        &["worker", "--approvals"][..],
        &["serve", "--control", "--approvals"],
        &["serve", "--approvals", "--model", "test"],
        &["serve", "--approvals", "--control"],
        &["serve", "--approvals", "--approvals"],
        &["serve", "--approvals", "ignored"],
    ] {
        let result = f
            .command(&f.project)
            .arg("runtime")
            .args(args)
            .output()
            .unwrap();
        assert!(!result.status.success(), "{args:?}");
        assert!(result.stdout.is_empty());
    }
    let mut pipe = Pipe::at(&f, &f.project);
    for frame in [
        client::create("new", "key"),
        json!({"v":1,"id":"see","method":"tasks"}),
        client::submit("session"),
        client::scoped("cancel", "session", "run"),
        client::resume("session", "run", 3),
    ] {
        assert_eq!(pipe.error(&frame), "invalid_request");
    }
    pipe.close();
    assert!(!f.state.exists());
}

#[test]
fn only_the_approval_pipe_can_release_a_pending_patch() {
    let f = Fixture::new();
    let cp = checkpoint(&f, PROPOSAL);
    let mut pipe = Pipe::at(&f, &f.project);
    pipe.success(&action("request_approval", &cp));
    for mut other in [f.observer(), f.control()] {
        other.reject(&list());
        other.reject(&show(&cp));
        for method in ["request_approval", "approve", "reject"] {
            other.reject(&action(method, &cp));
        }
        other.close();
    }
    assert_eq!(
        fs::read_to_string(f.project.join("README.md")).unwrap(),
        "before\n"
    );
    let mut wrong = action("approve", &cp);
    wrong["patch_sha256"] = json!("0".repeat(64));
    assert_eq!(pipe.error(&wrong), "patch_confirmation_mismatch");
    assert_eq!(pipe.success(&action("approve", &cp))["status"], "applied");
    pipe.close();
    assert_eq!(
        fs::read_to_string(f.project.join("README.md")).unwrap(),
        PROPOSAL
    );
}

#[test]
fn explicit_method_fields_and_confirmation_are_required_without_side_effects() {
    let f = Fixture::new();
    let cp = checkpoint(&f, PROPOSAL);
    let mut pipe = Pipe::at(&f, &f.project);
    pipe.success(&action("request_approval", &cp));
    let approve = action("approve", &cp);
    let mut missing = approve.clone();
    missing.as_object_mut().unwrap().remove("confirm");
    assert_eq!(pipe.error(&missing), "invalid_request");
    for (field, bad) in [
        ("confirm", json!(false)),
        ("confirm", json!("true")),
        ("confirm", Value::Null),
        ("id", json!("bad id")),
        ("v", json!(2)),
        ("all", json!(false)),
        ("patch", json!(false)),
        ("all", Value::Null),
        ("checkpoint_id", json!("../a")),
        ("patch_sha256", json!("A".repeat(64))),
        ("prompt", json!("arbitrary")),
        ("method", json!("approval")),
        ("method", json!("apply")),
    ] {
        let mut malformed = approve.clone();
        malformed[field] = bad;
        assert_eq!(pipe.error(&malformed), "invalid_request");
    }
    let duplicate = format!("{{\"confirm\":false,{}\n", &approve.to_string()[1..]);
    assert_eq!(
        pipe.raw(duplicate.as_bytes(), false)["error"],
        "invalid_request"
    );
    assert_eq!(pipe.success(&action("reject", &cp))["status"], "rejected");
    assert_eq!(pipe.success(&action("reject", &cp))["replayed"], true);
    pipe.close();
    assert_eq!(
        fs::read_to_string(f.project.join("README.md")).unwrap(),
        "before\n"
    );
}

#[test]
fn bounded_framing_drains_a_large_line_and_eof_never_commits_a_decision() {
    let f = Fixture::new();
    let cp = checkpoint(&f, PROPOSAL);
    let request = action("request_approval", &cp);
    let mut pipe = Pipe::at(&f, &f.project);
    let oversized = format!("{}{request}\n", " ".repeat(16 * 1024));
    assert_eq!(
        pipe.raw(oversized.as_bytes(), false)["error"],
        "request_too_large"
    );
    assert_eq!(pipe.success(&list())["checkpoints"], json!([]));
    assert_eq!(
        pipe.raw(request.to_string().as_bytes(), true)["error"],
        "invalid_request"
    );
    pipe.close();
    assert_eq!(cli(&f, &["approvals", "list"])["checkpoints"], json!([]));
}

#[test]
fn escaping_a_large_patch_cannot_break_subsequent_frames() {
    let f = Fixture::new();
    let cp = checkpoint(&f, &"\"".repeat(70_000));
    assert!(cp["patch_bytes"].as_u64().unwrap() < 128 * 1024);
    let mut pipe = Pipe::at(&f, &f.project);
    pipe.success(&action("request_approval", &cp));
    let mut preview = show(&cp);
    preview["patch"] = json!(true);
    assert_eq!(pipe.error(&preview), "result_too_large");
    assert_eq!(pipe.success(&show(&cp))["patch_sha256"], cp["patch_sha256"]);
    assert_eq!(pipe.success(&action("reject", &cp))["status"], "rejected");
    pipe.close();
}

#[test]
fn an_oversized_run_id_cannot_turn_a_decision_into_a_lost_receipt() {
    let f = Fixture::new();
    let cp = checkpoint(&f, PROPOSAL);
    let record = Path::new(cp["workspace"].as_str().unwrap())
        .parent()
        .unwrap()
        .join("record.json");
    let mut pipe = Pipe::at(&f, &f.project);
    pipe.success(&action("request_approval", &cp));
    let original = fs::read(&record).unwrap();
    let mut bad: Value = serde_json::from_slice(&original).unwrap();
    bad["run_id"] = json!("x".repeat(130 * 1024));
    fs::write(&record, bad.to_string()).unwrap();
    assert_eq!(pipe.error(&action("approve", &cp)), "invalid_checkpoint");
    assert_eq!(
        fs::read_to_string(f.project.join("README.md")).unwrap(),
        "before\n"
    );
    fs::write(&record, original).unwrap();
    assert_eq!(pipe.success(&show(&cp))["status"], "awaiting_approval");
    pipe.close();
}

#[test]
fn a_changed_project_directory_or_selection_cannot_retarget_an_operator() {
    let f = Fixture::new();
    let cp = checkpoint(&f, PROPOSAL);
    let other = TempDir::new().unwrap();
    let alias = other.path().join("alias");
    symlink(&f.project, &alias).unwrap();
    let mut selected = Pipe::at(&f, &alias);
    let mut original = Pipe::at(&f, &f.project);
    original.success(&action("request_approval", &cp));
    assert_eq!(
        selected.success(&list())["checkpoints"]
            .as_array()
            .unwrap()
            .len(),
        1
    );
    fs::remove_file(&alias).unwrap();
    symlink(other.path(), &alias).unwrap();
    assert_eq!(selected.error(&list()), "unavailable");
    selected.close();
    let saved = f.project.with_extension("old");
    fs::rename(&f.project, &saved).unwrap();
    fs::create_dir(&f.project).unwrap();
    assert_eq!(original.error(&list()), "unavailable");
    assert_eq!(original.error(&action("approve", &cp)), "unavailable");
    original.close();
    assert_eq!(
        fs::read_to_string(saved.join("README.md")).unwrap(),
        "before\n"
    );
}
