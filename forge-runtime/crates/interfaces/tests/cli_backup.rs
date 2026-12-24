use std::{
    fs,
    path::{Path, PathBuf},
    process::{Command, Output},
};

use rusqlite::Connection;
use serde_json::{Value, json};
use sha2::{Digest, Sha256};
use tempfile::TempDir;

const TITLE: &str = "private conversation before upgrade";
const PROMPT: &str = "private prompt before upgrade";

fn invoke(state: &Path, args: &[&str]) -> Output {
    Command::new(env!("CARGO_BIN_EXE_forge-runtime"))
        .env_remove("OPENAI_API_KEY")
        .env_remove("FORGE_ACCESS_TOKEN")
        .env("FORGE_RUNTIME_HOME", state.with_file_name("unused-default"))
        .arg("--state-dir")
        .arg(state)
        .args(args)
        .output()
        .expect("run forge-runtime")
}

fn success(state: &Path, args: &[&str]) -> String {
    let output = invoke(state, args);
    assert!(
        output.status.success(),
        "{args:?} failed: {}",
        String::from_utf8_lossy(&output.stderr)
    );
    assert!(output.stderr.is_empty());
    String::from_utf8(output.stdout).unwrap()
}

fn query(state: &Path, args: &[&str]) -> Value {
    let mut arguments = vec!["--json"];
    arguments.extend_from_slice(args);
    serde_json::from_str(&success(state, &arguments)).unwrap()
}

fn rejected(state: &Path, args: &[&str], code: i32) {
    let output = invoke(state, args);
    assert_eq!(output.status.code(), Some(code), "{args:?}");
    assert!(output.stdout.is_empty());
    let error = String::from_utf8(output.stderr).unwrap();
    assert!(!error.is_empty());
    assert!(!error.contains(TITLE) && !error.contains(PROMPT));
}

fn seeded_state(root: &TempDir) -> PathBuf {
    let state = root.path().join("private state");
    let created = query(&state, &["session", "new", "--title", TITLE]);
    let id = created["session"]["id"].as_str().unwrap();
    query(&state, &["prompt", "add", id, PROMPT]);
    state
}

fn check_relative_name(relative: &str) {
    let suffix = relative
        .strip_prefix("backups/hub-v36-manual-")
        .and_then(|name| name.strip_suffix(".sqlite3"))
        .expect("relative manual snapshot name");
    assert!(!suffix.is_empty() && suffix.bytes().all(|byte| byte.is_ascii_alphanumeric()));
}

fn verify_receipt(state: &Path, receipt: &Value) -> PathBuf {
    let relative = receipt["backup_file"].as_str().unwrap();
    check_relative_name(relative);
    let snapshot = state.join(relative);
    assert!(snapshot.symlink_metadata().unwrap().is_file());
    let bytes = fs::read(&snapshot).unwrap();
    assert_eq!(
        *receipt,
        json!({
            "v": 1,
            "type": "hub_backup",
            "schema_version": 36,
            "backup_file": relative,
            "size_bytes": bytes.len(),
            "sha256": format!("{:x}", Sha256::digest(&bytes)),
        })
    );
    #[cfg(unix)]
    {
        assert_eq!(mode(&state.join("backups")), 0o700);
        assert_eq!(mode(&snapshot), 0o600);
    }
    snapshot
}

#[test]
fn verified_single_file_restores_the_session_and_prompt_at_backup_time() {
    let root = TempDir::new().unwrap();
    let state = seeded_state(&root);
    let sessions = query(&state, &["session", "list"]);
    let prompts = query(&state, &["prompt", "list"]);
    assert_eq!(prompts["prompts"][0]["content"], PROMPT);
    let database = state.join("hub.sqlite3");
    let before = fs::read(&database).unwrap();
    let receipt = query(&state, &["backup", "create"]);
    let snapshot = verify_receipt(&state, &receipt);
    assert_eq!(fs::read_dir(state.join("backups")).unwrap().count(), 1);
    assert_eq!(fs::read(&database).unwrap(), before);

    query(&state, &["session", "new", "--title", "after snapshot"]);
    let restored = root.path().join("restored");
    fs::create_dir(&restored).unwrap();
    #[cfg(unix)]
    set_mode(&restored, 0o700);
    fs::copy(snapshot, restored.join("hub.sqlite3")).unwrap();
    assert_eq!(query(&restored, &["session", "list"]), sessions);
    assert_eq!(query(&restored, &["prompt", "list"]), prompts);
    assert!(!restored.join("backups").exists());
}

#[test]
fn repeat_backup_keeps_the_first_snapshot_and_reports_the_new_path_and_digest() {
    let root = TempDir::new().unwrap();
    let state = seeded_state(&root);
    let first = verify_receipt(&state, &query(&state, &["backup", "create"]));
    let before = fs::read(&first).unwrap();
    query(&state, &["session", "new", "--title", "later"]);
    let human = success(&state, &["backup", "create"]);
    let mut files = fs::read_dir(state.join("backups"))
        .unwrap()
        .map(|entry| entry.unwrap().path())
        .filter(|path| *path != first);
    let second = files.next().expect("another snapshot");
    assert!(files.next().is_none());
    assert_eq!(fs::read(first).unwrap(), before);
    let relative = format!("backups/{}", second.file_name().unwrap().to_str().unwrap());
    check_relative_name(&relative);
    let bytes = fs::read(second).unwrap();
    assert_ne!(bytes, before);
    assert!(human.contains(&relative));
    assert!(human.contains(&format!("{:x}", Sha256::digest(&bytes))));
    assert!(!human.contains(TITLE) && !human.contains(PROMPT));
    let backups = state.join("backups");
    fs::create_dir(backups.join(".hub-backup-in-progress")).unwrap();
    fs::write(backups.join("unrelated.sqlite3"), b"keep").unwrap();
    fs::write(backups.join("hub-vx-manual-.sqlite3"), b"keep").unwrap();
    fs::write(backups.join("hub-v36-manual-bad.sqlite3"), b"keep").unwrap();
    fs::write(backups.join("hub-v36-before-upgrade-x.sqlite3"), b"keep").unwrap();
    assert_eq!(query(&state, &["status"])["backups"], 2);
    fs::write(
        backups.join("hub-v24-before-upgrade-123.sqlite3"),
        b"count by name",
    )
    .unwrap();
    assert_eq!(query(&state, &["status"])["backups"], 3);
}

#[test]
fn missing_state_and_missing_database_are_never_created() {
    let root = TempDir::new().unwrap();
    let state = root.path().join("missing");
    rejected(&state, &["--json", "backup", "create"], 1);
    assert!(!state.exists());
    fs::create_dir(&state).unwrap();
    #[cfg(unix)]
    set_mode(&state, 0o700);
    rejected(&state, &["backup", "create"], 1);
    assert_eq!(fs::read_dir(&state).unwrap().count(), 0);
    assert!(!root.path().join("unused-default").exists());
}

#[test]
fn invalid_or_unrecognized_hubs_are_never_repaired_or_migrated() {
    let root = TempDir::new().unwrap();
    let state = seeded_state(&root);
    let database = state.join("hub.sqlite3");
    for version in [0, 35, 37] {
        // A changed version alone does not make the current schema a valid legacy Hub.
        Connection::open(&database)
            .unwrap()
            .pragma_update(None, "user_version", version)
            .unwrap();
        let before = fs::read(&database).unwrap();
        rejected(&state, &["backup", "create"], 1);
        assert_eq!(fs::read(&database).unwrap(), before);
        assert!(!state.join("backups").exists());
    }
    fs::write(&database, b"invalid SQLite file").unwrap();
    rejected(&state, &["backup", "create"], 1);
    assert_eq!(fs::read(database).unwrap(), b"invalid SQLite file");
    assert!(!state.join("backups").exists());
}

#[test]
fn backup_rejects_extra_arguments_scope_and_operation_keys_before_opening_state() {
    let root = TempDir::new().unwrap();
    let state = seeded_state(&root);
    let before = fs::read(state.join("hub.sqlite3")).unwrap();
    for args in [
        &["backup"][..],
        &["backup", "unexpected"],
        &["backup", "create", "unexpected"],
        &["backup", "--json"],
        &["-C", ".", "backup", "create"],
        &[".", "backup", "create"],
        &["--group", "group-id", "backup", "create"],
        &["--idempotency-key", "key", "backup", "create"],
        &["--read", "file", "backup", "create"],
    ] {
        rejected(&state, args, 2);
    }
    assert_eq!(fs::read(state.join("hub.sqlite3")).unwrap(), before);
    assert!(!state.join("backups").exists());
}

#[test]
fn non_directory_destination_is_preserved() {
    let root = TempDir::new().unwrap();
    let state = seeded_state(&root);
    let backups = state.join("backups");
    fs::write(&backups, b"existing user file").unwrap();
    rejected(&state, &["backup", "create"], 1);
    assert_eq!(fs::read(backups).unwrap(), b"existing user file");
}

#[cfg(unix)]
fn mode(path: &Path) -> u32 {
    use std::os::unix::fs::PermissionsExt;
    path.symlink_metadata().unwrap().permissions().mode() & 0o777
}

#[cfg(unix)]
fn set_mode(path: &Path, value: u32) {
    use std::os::unix::fs::PermissionsExt;
    fs::set_permissions(path, fs::Permissions::from_mode(value)).unwrap();
}

#[cfg(unix)]
#[test]
fn backup_rejects_indirect_state_database_and_destination_paths() {
    use std::os::unix::fs::symlink;

    let root = TempDir::new().unwrap();
    let state = seeded_state(&root);
    let database = state.join("hub.sqlite3");
    let before = fs::read(&database).unwrap();
    let alias = root.path().join("alias");
    symlink(&state, &alias).unwrap();
    rejected(&alias, &["backup", "create"], 1);
    fs::remove_file(alias).unwrap();

    let other = root.path().join("other");
    fs::create_dir(&other).unwrap();
    set_mode(&other, 0o700);
    let indirect = other.join("hub.sqlite3");
    symlink(&database, &indirect).unwrap();
    rejected(&other, &["backup", "create"], 1);
    fs::remove_file(&indirect).unwrap();
    fs::hard_link(&database, &indirect).unwrap();
    rejected(&state, &["backup", "create"], 1);
    fs::remove_file(indirect).unwrap();
    assert!(!state.join("backups").exists());

    symlink(&other, state.join("backups")).unwrap();
    rejected(&state, &["backup", "create"], 1);
    assert_eq!(fs::read_dir(other).unwrap().count(), 0);
    assert_eq!(fs::read(database).unwrap(), before);
}

#[cfg(unix)]
#[test]
fn backup_refuses_shared_paths_without_changing_their_permissions() {
    let root = TempDir::new().unwrap();
    let state = seeded_state(&root);
    let database = state.join("hub.sqlite3");
    let backups = state.join("backups");
    let before = fs::read(&database).unwrap();
    fs::create_dir(&backups).unwrap();
    set_mode(&backups, 0o700);
    fs::write(backups.join("keep"), b"untouched").unwrap();
    for path in [&state, &database, &backups] {
        let original = mode(path);
        let shared = original | 0o040;
        set_mode(path, shared);
        rejected(&state, &["backup", "create"], 1);
        assert_eq!(mode(path), shared);
        set_mode(path, original);
    }
    assert_eq!(fs::read(database).unwrap(), before);
    assert_eq!(fs::read_dir(&backups).unwrap().count(), 1);
    assert_eq!(fs::read(backups.join("keep")).unwrap(), b"untouched");
}
