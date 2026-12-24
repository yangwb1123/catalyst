use super::{BEFORE, Fixture, Patch, isolated, refused};
use serde_json::Value;
use sha2::{Digest, Sha256};
use std::{
    env, fs,
    os::unix::fs::{PermissionsExt, symlink},
};
use tempfile::TempDir;

#[test]
fn a_changed_rejection_marker_cannot_replay_a_successful_application() {
    let f = Fixture::new();
    let p = f.request();
    f.decision(&p, "reject");
    let path = p.work.parent().unwrap().join("record.json");
    let mut row: Value = serde_json::from_slice(&fs::read(&path).unwrap()).unwrap();
    row["status"] = "applied".into();
    fs::write(&path, serde_json::to_vec(&row).unwrap()).unwrap();
    refused(&f.invoke(&["approvals", "approve", &p.id, "--confirm", &p.sha]));
    refused(&f.invoke(&["changes", "undo", &p.id, "--confirm", &p.sha]));
    f.assert_note(BEFORE);
}

#[test]
fn an_application_receipt_requires_its_final_write_evidence() {
    let f = Fixture::new();
    let p = f.request();
    f.decision(&p, "approve");
    let path = p.work.parent().unwrap().join("record.json");
    let original: Value = serde_json::from_slice(&fs::read(&path).unwrap()).unwrap();
    for field in ["applied_sha256", "pinned_before", "existing_parents"] {
        let mut row = original.clone();
        row[field] = Value::Null;
        fs::write(&path, serde_json::to_vec(&row).unwrap()).unwrap();
        refused(&f.invoke(&["approvals", "approve", &p.id, "--confirm", &p.sha]));
        refused(&f.invoke(&["changes", "undo", &p.id, "--confirm", &p.sha]));
    }
    f.assert_note(super::AFTER);
}

#[test]
fn human_preview_distinguishes_escapes_and_trailing_spaces_while_json_keeps_exact_bytes() {
    let f = Fixture::new();
    let p = f.patch("one\tfield\none\\tfield\nsuffix  \nsuffix\\x20\n");
    f.decision(&p, "request");
    let args = ["approvals", "show", &p.id, "--patch"];
    let out = isolated(env!("CARGO_BIN_EXE_forge-runtime"))
        .env("HOME", f.state.path())
        .env("TOKIO_WORKER_THREADS", "2")
        .arg("--state-dir")
        .arg(f.state.path())
        .arg("-C")
        .arg(f.project.path())
        .args(args)
        .output()
        .unwrap();
    assert!(out.status.success(), "{out:?}");
    let text = String::from_utf8(out.stdout).unwrap();
    assert!(text.contains("+one\\tfield\n+one\\\\tfield\n"), "{text:?}");
    assert!(
        text.contains("+suffix\\x20\\x20\n+suffix\\\\x20\n"),
        "{text:?}"
    );
    let row = f.query(&args);
    let raw = row["patch"].as_str().unwrap();
    assert!(raw.contains("+one\tfield\n+one\\tfield\n+suffix  \n+suffix\\x20\n"));
    assert_eq!(format!("{:x}", Sha256::digest(raw.as_bytes())), p.sha);
    f.assert_note(BEFORE);
}

// Reject only the first Git inventory after the durable applying marker.
// Read the current record by name because each save uses atomic replacement.
fn failing_git(p: &Patch) -> TempDir {
    let dir = TempDir::new().unwrap();
    let git = dir.path().join("git");
    let record = p.work.parent().unwrap().join("record.json");
    symlink(record, dir.path().join("record")).unwrap();
    fs::write(
        &git,
        r#"#!/bin/sh
shim_dir="${0%/*}"
PATH="${PATH#*:}"
for arg do
    if [ "$arg" = ls-files ] && grep -q '"status":"applying"' "$shim_dir/record"; then
        : > "$shim_dir/triggered"
        exit 1
    fi
done
exec git "$@"
"#,
    )
    .unwrap();
    fs::set_permissions(&git, fs::Permissions::from_mode(0o700)).unwrap();
    dir
}

#[test]
fn a_real_guard_failure_after_the_applying_marker_requires_manual_recovery() {
    let f = Fixture::new();
    let p = f.request();
    let shim = failing_git(&p);
    let path = env::var_os("PATH").unwrap();
    let paths = std::iter::once(shim.path().to_owned()).chain(env::split_paths(&path));
    let args = ["approvals", "approve", &p.id, "--confirm", &p.sha];
    let out = f
        .cli()
        .arg("-C")
        .arg(f.project.path())
        .env("PATH", env::join_paths(paths).unwrap())
        .args(args)
        .output()
        .unwrap();
    refused(&out);
    assert!(shim.path().join("triggered").is_file());
    let error: Value = serde_json::from_slice(&out.stderr).unwrap();
    assert_eq!(
        error["code"],
        "inspect_checkpoint_and_project_before_recovery"
    );
    assert_eq!(f.query(&["approvals", "show", &p.id])["status"], "applying");
    refused(&f.invoke(&args));
    refused(&f.invoke(&["changes", "apply", &p.id, "--confirm", &p.sha]));
    assert_eq!(f.inbox(true)[0]["status"], "applying");
    f.assert_note(BEFORE);
}
