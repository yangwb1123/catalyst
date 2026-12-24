#![cfg(unix)]

#[path = "cli_agent_e2e_support/mod.rs"]
#[allow(dead_code)]
mod e2e_support;
#[path = "cli_changes/edge_cases.rs"]
mod edge_cases;
#[allow(dead_code)]
mod support;

use std::{
    fs,
    os::unix::fs::{PermissionsExt, symlink},
    path::{Path, PathBuf},
    process::{Command, Output},
};

use base64::{Engine, engine::general_purpose::STANDARD};
use serde_json::{Value, json};
use sha2::{Digest, Sha256};
use tempfile::TempDir;

use e2e_support::{LocalResponses, assert_agent_trust, final_stream, tool_stream};
use support::{assert_success, parse_jsonl, text_field};

const USER_NOTE: &str = "user-unstaged\n";
const REVIEW_NOTE: &str = "private-candidate\n";
const NEW_FILE: &str = "added file.txt";

fn isolated(program: &str) -> Command {
    let mut command = Command::new(program);
    command
        .env_clear()
        .env("PATH", std::env::var_os("PATH").expect("test PATH"))
        .env("GIT_CONFIG_NOSYSTEM", "1")
        .env("GIT_CONFIG_GLOBAL", "/dev/null");
    command
}

fn git(project: &Path, args: &[&str]) -> Vec<u8> {
    let output = isolated("git")
        .current_dir(project)
        .env("GIT_AUTHOR_DATE", "2025-01-01T00:00:00+00:00")
        .env("GIT_COMMITTER_DATE", "2025-01-01T00:00:00+00:00")
        .args([
            "-c",
            "user.name=Fixture",
            "-c",
            "user.email=test@example.invalid",
        ])
        .args(args)
        .output()
        .expect("git");
    assert_success(&output);
    output.stdout
}

fn read(root: &Path, name: &str) -> String {
    fs::read_to_string(root.join(name)).expect("read fixture")
}

struct Fixture {
    project: TempDir,
    state: TempDir,
    index: Vec<u8>,
    head: Vec<u8>,
}

impl Fixture {
    fn new() -> Self {
        let project = TempDir::new().expect("project");
        let root = project.path();
        git(root, &["init", "--quiet"]);
        fs::write(root.join("note.txt"), "committed\n").unwrap();
        fs::write(root.join("obsolete.txt"), "old\n").unwrap();
        fs::write(root.join(".gitignore"), "cache.txt\n").unwrap();
        git(root, &["add", "."]);
        git(root, &["commit", "--quiet", "-m", "fixture"]);
        fs::write(root.join("note.txt"), "user-staged\n").unwrap();
        fs::write(root.join("staged.txt"), "user-addition\n").unwrap();
        git(root, &["add", "."]);
        fs::write(root.join("note.txt"), USER_NOTE).unwrap();
        fs::write(root.join("draft.txt"), "user-draft\n").unwrap();
        fs::write(root.join("cache.txt"), "private-ignored\n").unwrap();
        Self {
            index: fs::read(root.join(".git/index")).unwrap(),
            head: git(root, &["rev-parse", "HEAD"]),
            project,
            state: TempDir::new().expect("state outside project"),
        }
    }

    fn command(&self) -> Command {
        let mut command = isolated(env!("CARGO_BIN_EXE_forge-runtime"));
        command
            .current_dir(self.state.path())
            .env("HOME", self.state.path())
            .args(["--json", "--state-dir"])
            .arg(self.state.path())
            .arg("-C")
            .arg(self.project.path());
        command
    }

    fn changes(&self, args: &[&str]) -> Output {
        let output = self.command().arg("changes").args(args).output().unwrap();
        assert_private(&output.stderr);
        if !args.contains(&"--patch") || !output.status.success() {
            assert_private(&output.stdout);
        }
        output
    }

    fn receipt(&self, args: &[&str], status: &str) -> Value {
        let output = self.changes(args);
        assert_success(&output);
        let mut rows = parse_jsonl(&output);
        assert_eq!(rows.len(), 1);
        let row = rows.pop().unwrap();
        assert_eq!(row["status"], status);
        if args[0] != "start" {
            assert_eq!(row["checkpoint_id"], args[1]);
        }
        if !args.contains(&"--patch") {
            assert!(row["patch"].is_null());
            assert!(row["patch_base64"].is_null());
        }
        row
    }

    fn listing(&self) -> Value {
        let output = self.changes(&["list"]);
        assert_success(&output);
        let rows = parse_jsonl(&output);
        assert_eq!(rows.len(), 1);
        rows[0]["checkpoints"].clone()
    }

    fn rejected(&self, args: &[&str]) {
        let output = self.changes(args);
        assert!(!output.status.success(), "{args:?}: {output:?}");
        assert_ne!(output.status.code(), Some(101), "{output:?}");
    }

    fn start(&self) -> (String, PathBuf) {
        let row = self.receipt(&["start"], "pending");
        let id = text_field(&row, &["checkpoint_id"]);
        let workspace = PathBuf::from(text_field(&row, &["workspace"]));
        assert!(!id.is_empty());
        assert!(
            !workspace
                .canonicalize()
                .unwrap()
                .starts_with(self.project.path().canonicalize().unwrap())
        );
        (id, workspace)
    }

    fn review(&self, id: &str) -> String {
        let row = self.receipt(&["show", id], "pending");
        text_field(&row, &["patch_sha256"])
    }

    fn proposed_edit(&self) -> (String, String) {
        let (id, workspace) = self.start();
        fs::write(workspace.join("note.txt"), REVIEW_NOTE).unwrap();
        fs::write(workspace.join(NEW_FILE), "new\n").unwrap();
        let sha = self.review(&id);
        (id, sha)
    }

    fn assert_original(&self, expected_note: &str) {
        let root = self.project.path();
        assert_eq!(read(root, "note.txt"), expected_note);
        assert_eq!(read(root, "staged.txt"), "user-addition\n");
        assert_eq!(read(root, "cache.txt"), "private-ignored\n");
        assert_eq!(git(root, &["rev-parse", "HEAD"]), self.head);
        assert_eq!(fs::read(root.join(".git/index")).unwrap(), self.index);
    }

    fn assert_unapplied(&self) {
        self.assert_original(USER_NOTE);
        let root = self.project.path();
        assert_eq!(read(root, "draft.txt"), "user-draft\n");
        assert_eq!(read(root, "obsolete.txt"), "old\n");
        assert!(!root.join(NEW_FILE).exists());
    }
}

fn assert_private(bytes: &[u8]) {
    let text = String::from_utf8_lossy(bytes);
    for marker in [
        "private-candidate",
        "private-ignored",
        "user-unstaged",
        "user-draft",
    ] {
        assert!(!text.contains(marker), "{text}");
    }
}

fn assert_changes(summary: &Value) {
    let files = summary.as_array().unwrap();
    assert_eq!(files.len(), 4);
    for (path, change) in [
        ("note.txt", "modified"),
        ("draft.txt", "modified"),
        (NEW_FILE, "added"),
        ("obsolete.txt", "deleted"),
    ] {
        assert!(
            files
                .iter()
                .any(|f| f["path"] == path && f["change"] == change)
        );
    }
}

#[test]
fn review_apply_and_undo_restore_a_dirty_tree_and_preserve_the_original_index() {
    let fixture = Fixture::new();
    let root = fixture.project.path();
    let (id, workspace) = fixture.start();
    assert_eq!(
        git(&workspace, &["rev-parse", "--is-inside-work-tree"]),
        b"true\n"
    );
    assert_eq!(read(&workspace, "note.txt"), USER_NOTE);
    assert_eq!(read(&workspace, "staged.txt"), "user-addition\n");
    assert_eq!(read(&workspace, "draft.txt"), "user-draft\n");
    assert!(!workspace.join("cache.txt").exists());
    fs::write(workspace.join("note.txt"), REVIEW_NOTE).unwrap();
    git(&workspace, &["add", "note.txt"]);
    fs::write(workspace.join("draft.txt"), "edited\n").unwrap();
    fs::write(workspace.join(NEW_FILE), "new\n").unwrap();
    fs::remove_file(workspace.join("obsolete.txt")).unwrap();

    let sha = fixture.review(&id);
    let row = fixture.receipt(&["show", &id, "--patch"], "pending");
    let patch = text_field(&row, &["patch"]);
    assert_changes(&row["files"]);
    assert_eq!(row["patch_sha256"], sha);
    assert_eq!(format!("{:x}", Sha256::digest(patch.as_bytes())), sha);
    assert!(patch.contains("-user-unstaged\n"));
    assert!(patch.contains("+private-candidate\n"));
    assert!(!patch.contains("user-staged"));
    assert!(!patch.contains("user-addition"));
    assert!(!patch.contains("private-ignored"));
    fixture.assert_unapplied();

    fixture.receipt(&["apply", &id, "--confirm", &sha], "applied");
    fixture.assert_original(REVIEW_NOTE);
    assert_eq!(read(root, "draft.txt"), "edited\n");
    assert_eq!(read(root, NEW_FILE), "new\n");
    assert!(!root.join("obsolete.txt").exists());
    fixture.rejected(&["discard", &id, "--confirm", &sha]);
    fixture.rejected(&["apply", &id, "--confirm", &sha]);
    fixture.receipt(&["undo", &id, "--confirm", &sha], "undone");
    fixture.rejected(&["undo", &id, "--confirm", &sha]);
    fixture.assert_unapplied();
}

#[test]
fn changed_candidate_invalidates_confirmation_and_discard_never_applies() {
    let fixture = Fixture::new();
    let (id, workspace) = fixture.start();
    fs::write(workspace.join("note.txt"), REVIEW_NOTE).unwrap();
    let stale = fixture.review(&id);
    fs::write(workspace.join("note.txt"), "revised\n").unwrap();
    fixture.rejected(&["apply", &id, "--confirm", &stale]);
    fixture.rejected(&["discard", &id, "--confirm", &stale]);
    fixture.assert_unapplied();
    let sha = fixture.review(&id);
    assert_ne!(stale, sha);
    fixture.receipt(&["discard", &id, "--confirm", &sha], "discarded");
    fixture.rejected(&["apply", &id, "--confirm", &sha]);
    fixture.assert_unapplied();
}

#[test]
fn concurrent_original_edit_blocks_the_entire_apply() {
    let fixture = Fixture::new();
    let (id, sha) = fixture.proposed_edit();
    let root = fixture.project.path();
    fs::write(root.join("note.txt"), "concurrent\n").unwrap();
    fixture.rejected(&["apply", &id, "--confirm", &sha]);
    fixture.assert_original("concurrent\n");
    assert!(!root.join(NEW_FILE).exists());
}

#[test]
fn post_apply_edits_block_undo_without_removing_new_files() {
    let fixture = Fixture::new();
    let (id, sha) = fixture.proposed_edit();
    let root = fixture.project.path();
    fixture.receipt(&["apply", &id, "--confirm", &sha], "applied");
    fs::write(root.join("note.txt"), "later\n").unwrap();
    fixture.rejected(&["undo", &id, "--confirm", &sha]);
    fixture.assert_original("later\n");
    assert_eq!(read(root, NEW_FILE), "new\n");
}

#[test]
fn apply_and_undo_keep_original_private_permissions_after_a_candidate_rewrite() {
    let fixture = Fixture::new();
    let note = fixture.project.path().join("note.txt");
    fs::set_permissions(&note, fs::Permissions::from_mode(0o600)).unwrap();
    let (id, workspace) = fixture.start();
    let candidate = workspace.join("note.txt");
    fs::write(&candidate, REVIEW_NOTE).unwrap();
    fs::set_permissions(&candidate, fs::Permissions::from_mode(0o644)).unwrap();
    let sha = fixture.review(&id);
    let mode = || fs::metadata(&note).unwrap().permissions().mode() & 0o777;
    fixture.receipt(&["apply", &id, "--confirm", &sha], "applied");
    fixture.assert_original(REVIEW_NOTE);
    assert_eq!(mode(), 0o600);
    fixture.receipt(&["undo", &id, "--confirm", &sha], "undone");
    fixture.assert_unapplied();
    assert_eq!(mode(), 0o600);
}

#[test]
fn identical_repository_at_a_different_path_cannot_use_the_checkpoint() {
    let mut fixture = Fixture::new();
    let (id, sha) = fixture.proposed_edit();
    let mut other = Fixture::new();
    assert_eq!(other.head, fixture.head);
    let rows = fixture.listing();
    assert_eq!(rows.as_array().unwrap().len(), 1);
    assert_eq!(rows[0]["checkpoint_id"], id);
    assert_eq!(rows[0]["status"], "pending");
    std::mem::swap(&mut other.state, &mut fixture.state);
    assert_eq!(other.listing(), json!([]));
    other.rejected(&["show", &id, "--patch"]);
    other.rejected(&["apply", &id, "--confirm", &sha]);
    other.assert_unapplied();
    fixture.assert_unapplied();
}

#[test]
fn non_utf8_patch_requires_explicit_disclosure_and_round_trips_without_loss() {
    let fixture = Fixture::new();
    let (id, workspace) = fixture.start();
    let bytes = b"private-candidate\xff\n";
    fs::write(workspace.join("note.txt"), bytes).unwrap();
    let sha = fixture.review(&id);
    let row = fixture.receipt(&["show", &id, "--patch"], "pending");
    assert!(row["patch"].is_null());
    let patch = STANDARD
        .decode(text_field(&row, &["patch_base64"]))
        .unwrap();
    assert!(patch.windows(bytes.len()).any(|window| window == bytes));
    assert_eq!(format!("{:x}", Sha256::digest(patch)), sha);
    fixture.receipt(&["apply", &id, "--confirm", &sha], "applied");
    assert_eq!(
        fs::read(fixture.project.path().join("note.txt")).unwrap(),
        bytes
    );
    fixture.receipt(&["undo", &id, "--confirm", &sha], "undone");
    fixture.assert_unapplied();
}

#[test]
fn symlink_in_candidate_prevents_patch_disclosure() {
    let fixture = Fixture::new();
    let outside = TempDir::new().unwrap();
    let target = outside.path().join("target");
    fs::write(&target, USER_NOTE).unwrap();
    let (id, workspace) = fixture.start();
    fs::remove_file(workspace.join("note.txt")).unwrap();
    symlink(&target, workspace.join("note.txt")).unwrap();
    fixture.rejected(&["show", &id, "--patch"]);
    fixture.assert_unapplied();
}

#[test]
fn symlink_replacing_original_cannot_redirect_an_edit() {
    let fixture = Fixture::new();
    let outside = TempDir::new().unwrap();
    let target = outside.path().join("target");
    fs::write(&target, USER_NOTE).unwrap();
    let (id, sha) = fixture.proposed_edit();
    let note = fixture.project.path().join("note.txt");
    fs::remove_file(&note).unwrap();
    symlink(&target, &note).unwrap();
    fixture.rejected(&["apply", &id, "--confirm", &sha]);
    assert_eq!(fs::read_link(note).unwrap(), target);
    assert_eq!(fs::read_to_string(target).unwrap(), USER_NOTE);
    assert!(!fixture.project.path().join(NEW_FILE).exists());
}

#[test]
fn candidate_that_unignores_a_file_cannot_overwrite_existing_ignored_bytes() {
    let fixture = Fixture::new();
    let (id, workspace) = fixture.start();
    fs::write(workspace.join(".gitignore"), "").unwrap();
    fs::write(workspace.join("cache.txt"), REVIEW_NOTE).unwrap();
    let sha = fixture.review(&id);
    fixture.rejected(&["apply", &id, "--confirm", &sha]);
    assert_eq!(read(fixture.project.path(), ".gitignore"), "cache.txt\n");
    fixture.assert_unapplied();
}

#[test]
fn confirmation_and_patch_flags_are_strictly_scoped() {
    let fixture = Fixture::new();
    let (id, sha) = fixture.proposed_edit();
    fixture.rejected(&["start", "--patch"]);
    fixture.rejected(&["show", "../outside"]);
    fixture.rejected(&["show", &id, "--patch", "--patch"]);
    fixture.rejected(&["show", &id, "--confirm", &sha]);
    for operation in ["apply", "discard"] {
        fixture.rejected(&[operation, &id]);
        fixture.rejected(&[operation, &id, "--confirm", "bad"]);
        fixture.rejected(&[operation, &id, "--confirm", &sha, "--patch"]);
    }
    fixture.assert_unapplied();
    fixture.receipt(&["apply", &id, "--confirm", &sha], "applied");
    fixture.rejected(&["undo", &id]);
    fixture.rejected(&["undo", &id, "--confirm", &"0".repeat(64)]);
    fixture.assert_original(REVIEW_NOTE);
}

#[test]
fn agent_review_requires_dev_access_and_a_fresh_invocation() {
    let fixture = Fixture::new();
    for args in [
        "agent --review edit",
        "agent --dev --review --review edit",
        "agent --dev --review --session previous edit",
        "--idempotency-key key agent --dev --review edit",
    ] {
        let output = fixture
            .command()
            .args(args.split_ascii_whitespace())
            .output()
            .unwrap();
        assert_eq!(output.status.code(), Some(2), "{args}: {output:?}");
    }
    assert!(!fixture.state.path().join("hub.sqlite3").exists());
    assert_eq!(fixture.listing(), json!([]));
    fixture.assert_unapplied();
}

#[test]
fn agent_review_announces_a_checkpoint_and_edits_only_its_workspace() {
    let fixture = Fixture::new();
    let server = LocalResponses::start(vec![
        tool_stream(1, "read_file", &json!({"path": "note.txt"})),
        tool_stream(
            2,
            "edit_file",
            &json!({
                "path": "note.txt", "old_text": USER_NOTE, "new_text": REVIEW_NOTE
            }),
        ),
        final_stream("ready for review"),
    ]);
    let output = fixture
        .command()
        .env("OPENAI_BASE_URL", server.endpoint())
        .env("OPENAI_API_KEY", "dummy-offline-key")
        .args([
            "agent",
            "--dev",
            "--review",
            "--model",
            "offline-test-model",
            "edit note.txt",
        ])
        .output()
        .expect("run review Agent");
    assert_success(&output);
    assert_eq!(server.finish().len(), 3);
    let events = parse_jsonl(&output);
    assert_eq!(events[0]["type"], "agent_checkpoint");
    assert_eq!(events[1]["type"], "agent_started");
    assert_agent_trust(&events[1], true);
    let finished = events.last().expect("terminal Run event");
    assert_eq!(finished["type"], "run_finished");
    assert_eq!(finished["outcome"]["status"], "completed");
    let workspace = PathBuf::from(text_field(&events[0], &["workspace"]));
    assert_eq!(read(&workspace, "note.txt"), REVIEW_NOTE);
    let id = text_field(&events[0], &["checkpoint_id"]);
    let row = fixture.receipt(&["show", &id, "--patch"], "pending");
    assert_eq!(row["run_id"], finished["run_id"]);
    assert!(text_field(&row, &["patch"]).contains("+private-candidate"));
    fixture.assert_unapplied();
}
