#![allow(clippy::pedantic)] // test fixtures: ergonomics lints are noise here
use std::{fs, path::PathBuf};

use serde_json::Value;

use super::{DeviceCommand, execute, write_output};

fn fixture_path() -> PathBuf {
    PathBuf::from(env!("CARGO_MANIFEST_DIR"))
        .join("../../../docs/contracts/fixtures/forge-runner-attempt-boundary-v1.json")
}

#[test]
fn runner_attempt_boundary_preview_consumes_the_canonical_observation() {
    let output = execute(&DeviceCommand::RunnerAttemptBoundaryPreview {
        input: fixture_path().display().to_string(),
    })
    .expect("Runner Attempt boundary preview");
    assert!(output.attempt_boundary_ready);
    assert_eq!(output.current_attempt_state, "accepted");
    assert_eq!(output.next_attempt_state, "starting");
    assert_eq!(output.transition, "begin_starting");
    assert!(output.preview_only);
    assert!(!output.authority.attempt_persisted);
    assert!(!output.authority.dispatch_performed);
}

// Writes `value` as JSON to a temp file and asserts the preview rejects it.
fn assert_preview_rejects_value(value: &Value) {
    let path = tempfile::NamedTempFile::new().unwrap();
    fs::write(path.path(), serde_json::to_vec(value).unwrap()).unwrap();
    assert!(
        execute(&DeviceCommand::RunnerAttemptBoundaryPreview {
            input: path.path().display().to_string(),
        })
        .is_err()
    );
}

// Writes raw bytes to a temp file and asserts the preview rejects them.
fn assert_preview_rejects_raw(raw: &[u8]) {
    let path = tempfile::NamedTempFile::new().unwrap();
    fs::write(path.path(), raw).unwrap();
    assert!(
        execute(&DeviceCommand::RunnerAttemptBoundaryPreview {
            input: path.path().display().to_string(),
        })
        .is_err()
    );
}

#[test]
fn runner_attempt_boundary_preview_rejects_drift_duplicate_and_unknown_fields() {
    let original = fs::read(fixture_path()).unwrap();
    let mut value: Value = serde_json::from_slice(&original).unwrap();

    value["authority"]["dispatch_performed"] = Value::Bool(true);
    assert_preview_rejects_value(&value);

    value["authority"]["dispatch_performed"] = Value::Bool(false);
    value["attempt_boundary_ready"] = Value::Bool(false);
    assert_preview_rejects_value(&value);

    value["attempt_boundary_ready"] = Value::Bool(true);
    value["unexpected"] = Value::Bool(true);
    assert_preview_rejects_value(&value);

    assert_preview_rejects_raw(
        br#"{"schema_version":"forge.runner-attempt-boundary/v1","schema_version":"forge.runner-attempt-boundary/v1"}"#,
    );

    let mut trailing = original;
    trailing.extend_from_slice(b" {}\n");
    assert_preview_rejects_raw(&trailing);
}

#[test]
fn runner_attempt_boundary_preview_human_output_is_metadata_only() {
    let output = execute(&DeviceCommand::RunnerAttemptBoundaryPreview {
        input: fixture_path().display().to_string(),
    })
    .unwrap();
    let mut rendered = Vec::new();
    write_output(&output, false, &mut rendered).unwrap();
    let rendered = String::from_utf8(rendered).unwrap();
    assert!(rendered.contains("offline Runner Attempt boundary preview"));
    assert!(rendered.contains("attempt_boundary_ready=true"));
    assert!(rendered.contains("preview_only=true"));
    assert!(!rendered.contains("fencing_token"));
    assert!(!rendered.contains("argv"));
}
