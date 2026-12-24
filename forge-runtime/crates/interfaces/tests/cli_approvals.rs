//! Cross-process approval requests pin a reviewed patch and a project.
//! Each command starts a fresh client with no provider or external credentials.
#![cfg(unix)]

#[path = "cli_approvals/confirmation.rs"]
mod confirmation;

use serde_json::Value;
use sha2::{Digest, Sha256};
use std::{
    fs::{self, File},
    path::PathBuf,
    process::{Command, Output},
    sync::Barrier,
    thread,
};
use tempfile::TempDir;

const BEFORE: &str = "local-uncommitted-edit\n";
const AFTER: &str = "private-proposal\n";
const WAITING: &str = "awaiting_approval";

struct Fixture {
    state: TempDir,
    project: TempDir,
    index: Vec<u8>,
}

struct Patch {
    id: String,
    sha: String,
    work: PathBuf,
}

fn isolated(binary: &str) -> Command {
    let mut cmd = Command::new(binary);
    cmd.env_clear()
        .env("PATH", std::env::var_os("PATH").unwrap())
        .env("GIT_CONFIG_NOSYSTEM", "1")
        .env("GIT_CONFIG_GLOBAL", "/dev/null")
        .env("TOKIO_WORKER_THREADS", "2");
    cmd
}

fn success(output: &Output) -> Value {
    assert!(output.status.success(), "{output:?}");
    assert_eq!(output.stdout.split(|&c| c == b'\n').count(), 2);
    serde_json::from_slice(&output.stdout).unwrap()
}

fn refused(output: &Output) {
    assert!(!output.status.success(), "{output:?}");
    assert_ne!(output.status.code(), Some(101));
    assert!(output.stdout.is_empty(), "{output:?}");
    for value in ["local-uncommitted-edit", "private-proposal"] {
        assert!(!String::from_utf8_lossy(&output.stderr).contains(value));
    }
}

impl Fixture {
    fn new() -> Self {
        let project = TempDir::new().unwrap();
        let state = TempDir::new().unwrap();
        let root = project.path();
        let git = |args: &[&str]| {
            let output = isolated("git")
                .current_dir(root)
                .args(args)
                .output()
                .unwrap();
            assert!(output.status.success(), "{output:?}");
        };
        git(&["init", "--quiet", "--template="]);
        fs::write(root.join("file.txt"), "staged\n").unwrap();
        git(&["add", "file.txt"]);
        fs::write(root.join("file.txt"), BEFORE).unwrap();
        let index = fs::read(root.join(".git/index")).unwrap();
        Self {
            state,
            project,
            index,
        }
    }

    fn cli(&self) -> Command {
        let mut cmd = isolated(env!("CARGO_BIN_EXE_forge-runtime"));
        cmd.current_dir(self.state.path())
            .env("HOME", self.state.path())
            .args(["--json", "--state-dir"])
            .arg(self.state.path());
        cmd
    }

    fn invoke(&self, args: &[&str]) -> Output {
        self.cli()
            .arg("-C")
            .arg(self.project.path())
            .args(args)
            .output()
            .unwrap()
    }

    fn query(&self, args: &[&str]) -> Value {
        let reply = success(&self.invoke(args));
        if args[0] == "approvals" {
            assert!(reply.get("workspace").is_none());
            if !args.contains(&"--patch") {
                assert!(reply.get("patch").is_none());
                assert!(reply.get("patch_base64").is_none());
                assert!(!reply.to_string().contains("private-proposal"));
            }
        }
        reply
    }

    fn inbox(&self, all: bool) -> Vec<Value> {
        let mut args = vec!["approvals", "list"];
        if all {
            args.push("--all");
        }
        let listing = self.query(&args);
        assert_eq!(listing["type"], "approval_list");
        assert_eq!(listing["truncated"], false);
        let rows = listing["checkpoints"].as_array().unwrap();
        for row in rows {
            for key in ["workspace", "patch", "patch_base64", "files"] {
                assert!(row.get(key).is_none(), "{listing}");
            }
        }
        rows.clone()
    }

    fn patch(&self, text: &str) -> Patch {
        let row = self.query(&["changes", "start"]);
        let id = row["checkpoint_id"].as_str().unwrap().to_owned();
        let work = PathBuf::from(row["workspace"].as_str().unwrap());
        fs::write(work.join("file.txt"), text).unwrap();
        let proposal = self.query(&["changes", "show", &id]);
        let sha = proposal["patch_sha256"].as_str().unwrap().to_owned();
        Patch { id, sha, work }
    }

    fn request(&self) -> Patch {
        let patch = self.patch(AFTER);
        assert_eq!(self.decision(&patch, "request")["status"], WAITING);
        patch
    }

    fn decision(&self, p: &Patch, op: &str) -> Value {
        let value = self.query(&["approvals", op, &p.id, "--confirm", &p.sha]);
        assert_eq!(value["checkpoint_id"], p.id);
        assert_eq!(value["patch_sha256"], p.sha);
        value
    }

    fn assert_note(&self, expected: &str) {
        let root = self.project.path();
        assert_eq!(fs::read_to_string(root.join("file.txt")).unwrap(), expected);
        assert_eq!(fs::read(root.join(".git/index")).unwrap(), self.index);
    }
}

#[test]
fn a_second_client_sees_the_sealed_patch_and_can_apply_then_undo_it() {
    let f = Fixture::new();
    let p = f.request();
    f.assert_note(BEFORE);
    let rows = f.inbox(false);
    assert_eq!(rows.len(), 1);
    assert_eq!(rows[0]["checkpoint_id"], p.id);
    assert_eq!(rows[0]["status"], WAITING);
    assert_eq!(rows[0]["patch_sha256"], p.sha);
    assert!(rows[0]["requested_at_ms"].is_u64());
    assert!(rows[0]["decision"].is_null());
    fs::write(p.work.join("file.txt"), "late edit\n").unwrap();
    assert_eq!(f.decision(&p, "request")["replayed"], true);
    assert_eq!(f.inbox(false), rows);
    let shown = f.query(&["approvals", "show", &p.id, "--patch"]);
    let patch = shown["patch"].as_str().unwrap();
    assert!(patch.contains("+private-proposal\n"));
    assert!(!patch.contains("late edit"));
    assert_eq!(format!("{:x}", Sha256::digest(patch.as_bytes())), p.sha);
    let review = f.query(&["changes", "show", &p.id, "--patch"]);
    assert_eq!(review["patch"], patch);
    assert_eq!(review["status"], WAITING);
    assert_eq!(f.decision(&p, "approve")["status"], "applied");
    f.assert_note(AFTER);
    assert!(f.inbox(false).is_empty());
    let applied = f.inbox(true);
    assert_eq!(applied[0]["status"], "applied");
    assert_eq!(applied[0]["decision"], "approved");
    assert_eq!(f.decision(&p, "approve")["replayed"], true);
    refused(&f.invoke(&["approvals", "reject", &p.id, "--confirm", &p.sha]));
    let undone = f.query(&["changes", "undo", &p.id, "--confirm", &p.sha]);
    assert_eq!(undone["status"], "undone");
    let history = f.inbox(true);
    assert_eq!(history[0]["status"], "undone");
    assert_eq!(history[0]["decision"], "approved");
    assert_eq!(history[0]["decided_at_ms"], applied[0]["decided_at_ms"]);
    refused(&f.invoke(&["approvals", "approve", &p.id, "--confirm", &p.sha]));
    f.assert_note(BEFORE);
}

#[test]
fn only_explicit_nonempty_requests_enter_the_inbox() {
    let f = Fixture::new();
    let blank = f.patch(BEFORE);
    refused(&f.invoke(&["approvals", "request", &blank.id, "--confirm", &blank.sha]));
    let p = f.patch(AFTER);
    refused(&f.invoke(&["approvals", "show", &p.id, "--patch"]));
    for action in ["approve", "reject"] {
        refused(&f.invoke(&["approvals", action, &p.id, "--confirm", &p.sha]));
    }
    assert!(f.inbox(true).is_empty());
    fs::write(p.work.join("file.txt"), "not reviewed yet\n").unwrap();
    refused(&f.invoke(&["approvals", "request", &p.id, "--confirm", &p.sha]));
    assert_eq!(f.query(&["changes", "show", &p.id])["status"], "pending");
    assert!(f.inbox(false).is_empty());
    f.assert_note(BEFORE);
}

#[test]
fn rejection_is_final_and_legacy_review_commands_cannot_bypass_approval() {
    let f = Fixture::new();
    let p = f.request();
    for action in ["apply", "undo", "discard"] {
        refused(&f.invoke(&["changes", action, &p.id, "--confirm", &p.sha]));
    }
    assert_eq!(f.decision(&p, "reject")["status"], "rejected");
    assert_eq!(f.decision(&p, "reject")["replayed"], true);
    for (noun, action) in [
        ("approvals", "request"),
        ("approvals", "approve"),
        ("changes", "apply"),
        ("changes", "discard"),
    ] {
        refused(&f.invoke(&[noun, action, &p.id, "--confirm", &p.sha]));
    }
    assert!(f.inbox(false).is_empty());
    assert_eq!(f.inbox(true)[0]["status"], "rejected");
    assert_eq!(f.query(&["approvals", "show", &p.id])["status"], "rejected");
    f.assert_note(BEFORE);
}

#[test]
fn approval_cannot_overwrite_project_drift_or_a_tampered_snapshot() {
    let f = Fixture::new();
    let p = f.request();
    let approval = ["approvals", "approve", &p.id, "--confirm", &p.sha];
    let note = f.project.path().join("file.txt");
    fs::write(&note, "new local content\n").unwrap();
    refused(&f.invoke(&approval));
    f.assert_note("new local content\n");
    assert_eq!(f.query(&["approvals", "show", &p.id])["status"], WAITING);
    fs::write(&note, BEFORE).unwrap();
    let sealed = p.work.parent().unwrap().join("after/file.txt");
    fs::write(sealed, "not the reviewed patch\n").unwrap();
    refused(&f.invoke(&approval));
    refused(&f.invoke(&["approvals", "show", &p.id, "--patch"]));
    f.assert_note(BEFORE);
}

#[test]
fn checkpoint_and_project_locks_reject_conflicting_decisions() {
    let f = Fixture::new();
    let p = f.request();
    for path in [p.work.parent().unwrap(), f.project.path()] {
        let lock = File::open(path).unwrap();
        lock.try_lock().unwrap();
        if path == p.work.parent().unwrap() {
            let rows = f.inbox(false);
            assert_eq!(rows.len(), 1);
            assert_eq!(rows[0]["status"], "busy");
            assert_eq!(rows[0]["checkpoint_id"], p.id);
            assert!(rows[0].get("patch_sha256").is_none());
        }
        for action in ["approve", "reject"] {
            let out = f.invoke(&["approvals", action, &p.id, "--confirm", &p.sha]);
            refused(&out);
            let error: Value = serde_json::from_slice(&out.stderr).unwrap();
            assert_eq!(error["code"], "checkpoint_busy");
        }
        f.assert_note(BEFORE);
    }
    assert_eq!(f.decision(&p, "approve")["status"], "applied");
    f.assert_note(AFTER);
}

#[test]
fn cold_list_and_failed_lookup_leave_state_untouched() {
    let f = Fixture::new();
    let id = "cp-00000000000000000000000000000000";
    assert!(f.inbox(false).is_empty());
    assert!(f.inbox(true).is_empty());
    refused(&f.invoke(&["approvals", "show", id]));
    assert_eq!(fs::read_dir(f.state.path()).unwrap().count(), 0);
    f.assert_note(BEFORE);
}

#[test]
fn drift_before_a_request_preserves_the_pending_review() {
    let f = Fixture::new();
    let p = f.patch(AFTER);
    fs::write(f.project.path().join("elsewhere"), "new local file\n").unwrap();
    refused(&f.invoke(&["approvals", "request", &p.id, "--confirm", &p.sha]));
    assert_eq!(f.query(&["changes", "show", &p.id])["status"], "pending");
    assert!(f.inbox(true).is_empty());
    f.assert_note(BEFORE);
}

#[test]
fn simultaneous_approval_and_rejection_have_only_one_winner() {
    let f = Fixture::new();
    let p = f.request();
    let barrier = Barrier::new(2);
    let decide = |action: &str| {
        barrier.wait();
        f.invoke(&["approvals", action, &p.id, "--confirm", &p.sha])
    };
    let (approve, reject) = thread::scope(|s| {
        let approve = s.spawn(|| decide("approve"));
        let reject = decide("reject");
        (approve.join().unwrap(), reject)
    });
    assert_ne!(approve.status.success(), reject.status.success());
    let (winner, loser, status, note) = if approve.status.success() {
        (&approve, &reject, "applied", AFTER)
    } else {
        (&reject, &approve, "rejected", BEFORE)
    };
    assert_eq!(success(winner)["status"], status);
    refused(loser);
    let all = f.inbox(true);
    assert_eq!(all.len(), 1);
    assert_eq!(all[0]["status"], status);
    f.assert_note(note);
}

#[test]
fn a_shared_state_directory_never_lends_approval_to_a_different_project() {
    let f = Fixture::new();
    let p = f.request();
    let other = Fixture::new();
    let invoke = |args: &[&str]| {
        f.cli()
            .arg("-C")
            .arg(other.project.path())
            .arg("approvals")
            .args(args)
            .output()
            .unwrap()
    };
    let listing = success(&invoke(&["list", "--all"]));
    assert_eq!(listing["checkpoints"].as_array().unwrap().len(), 0);
    refused(&invoke(&["show", &p.id, "--patch"]));
    refused(&invoke(&["approve", &p.id, "--confirm", &p.sha]));
    assert_eq!(f.inbox(false)[0]["checkpoint_id"], p.id);
    f.assert_note(BEFORE);
    other.assert_note(BEFORE);
}

#[test]
fn malformed_arguments_or_unconfirmed_operations_leave_the_proposal_alone() {
    let f = Fixture::new();
    let p = f.request();
    for args in [
        vec!["approvals"],
        vec!["approvals", "list", "--all", "--all"],
        vec!["approvals", "list", "--patch"],
        vec!["approvals", "show", "../bad", "--patch"],
        vec!["approvals", "show", &p.id, "--all"],
        vec!["approvals", "show", &p.id, "--patch", "--patch"],
        vec!["approvals", "allow", &p.id, "--confirm", &p.sha],
        vec!["approvals", "approve", &p.id, "--confirm", &p.sha, "extra"],
        vec!["approvals", "approve", &p.id, "--confirm", "123"],
    ] {
        refused(&f.invoke(&args));
    }
    let wrong = "0".repeat(64);
    for action in ["request", "approve", "reject"] {
        refused(&f.invoke(&["approvals", action, &p.id]));
        refused(&f.invoke(&["approvals", action, &p.id, "--confirm", &wrong]));
    }
    for args in [
        vec!["approvals", "list"],
        vec!["--group", "g", "approvals", "list"],
        vec!["--workspace", ".", "approvals", "list"],
    ] {
        refused(&f.cli().args(args).output().unwrap());
    }
    assert_eq!(f.inbox(false)[0]["status"], WAITING);
    f.assert_note(BEFORE);
}

#[test]
fn a_lost_receipt_can_be_retried_without_rewriting_later_local_changes() {
    let f = Fixture::new();
    let p = f.request();
    let first = f.decision(&p, "approve");
    assert!(first["decided_at_ms"].is_u64());
    f.assert_note(AFTER);
    fs::write(f.project.path().join("file.txt"), "newer local edit\n").unwrap();
    let retry = f.decision(&p, "approve");
    assert_eq!(retry["replayed"], true);
    assert_eq!(retry["requested_at_ms"], first["requested_at_ms"]);
    assert_eq!(retry["decided_at_ms"], first["decided_at_ms"]);
    let wrong = "0".repeat(64);
    refused(&f.invoke(&["approvals", "approve", &p.id, "--confirm", &wrong]));
    f.assert_note("newer local edit\n");
}

#[test]
fn a_direct_application_is_never_replayed_as_an_approval_receipt() {
    let f = Fixture::new();
    let p = f.patch(AFTER);
    f.query(&["changes", "apply", &p.id, "--confirm", &p.sha]);
    assert!(f.inbox(true).is_empty());
    for action in ["request", "approve", "reject"] {
        refused(&f.invoke(&["approvals", action, &p.id, "--confirm", &p.sha]));
    }
    f.assert_note(AFTER);
}

#[test]
fn interrupted_or_inconsistent_state_never_authorizes_a_new_write() {
    let f = Fixture::new();
    let p = f.request();
    let record = p.work.parent().unwrap().join("record.json");
    let original: Value = serde_json::from_slice(&fs::read(&record).unwrap()).unwrap();
    let mut interrupted = original.clone();
    interrupted["status"] = "applying".into();
    interrupted["review_request"]["decided_at_ms"] =
        original["review_request"]["requested_at_ms"].clone();
    let mut missing = original.clone();
    missing.as_object_mut().unwrap().remove("review_request");
    let mut invalid = original;
    invalid["review_request"]["decided_at_ms"] = 123.into();
    for row in [interrupted, missing, invalid] {
        fs::write(&record, serde_json::to_vec(&row).unwrap()).unwrap();
        for action in ["approve", "reject"] {
            refused(&f.invoke(&["approvals", action, &p.id, "--confirm", &p.sha]));
        }
        refused(&f.invoke(&["changes", "apply", &p.id, "--confirm", &p.sha]));
        f.assert_note(BEFORE);
    }
}
