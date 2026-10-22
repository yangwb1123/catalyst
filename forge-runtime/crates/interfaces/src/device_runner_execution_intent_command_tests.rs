use std::{fs, path::PathBuf};

use serde_json::Value;

use super::{DeviceCommand, execute};

fn fixture_path() -> PathBuf {
    PathBuf::from(env!("CARGO_MANIFEST_DIR"))
        .join("../../../docs/contracts/fixtures/forge-runner-execution-intent-v1.json")
}

fn assert_text_field(object: &serde_json::Map<String, Value>, field: &str, expected: &str) {
    assert_eq!(object.get(field).and_then(Value::as_str), Some(expected));
}

fn assert_flag_field(object: &serde_json::Map<String, Value>, field: &str, expected: bool) {
    assert_eq!(object.get(field).and_then(Value::as_bool), Some(expected));
}

#[test]
fn runner_execution_intent_preview_emits_the_canonical_observation_envelope() {
    let command = DeviceCommand::RunnerExecutionIntentPreview {
        input: fixture_path().display().to_string(),
    };
    let output = execute(&command).expect("Runner execution intent preview");
    let value = serde_json::to_value(output).expect("JSON output");
    let object = value.as_object().expect("object output");
    assert_text_field(object, "schema_version", "forge.runner-execution-intent/v1");
    assert_text_field(object, "evaluation_mode", "pure_runner_binding_only");
    assert_text_field(object, "conversation_id", "conversation-001");
    assert_text_field(object, "prompt_id", "prompt-001");
    assert_text_field(object, "run_id", "run-001");
    assert_text_field(object, "attempt_id", "attempt-001");
    assert_text_field(object, "command_id", "command-001");
    assert_text_field(object, "target_id", "runner-1");
    assert_flag_field(object, "prompt_run_binding_valid", true);
    assert_flag_field(object, "runner_command_binding_valid", true);
    assert_flag_field(object, "preview_only", true);
    assert!(object.get("selected_target_id").is_some_and(Value::is_null));
    assert_eq!(
        object
            .get("authority")
            .and_then(|authority| authority.get("execution_authorized"))
            .and_then(Value::as_bool),
        Some(false)
    );
}

#[test]
fn runner_execution_intent_preview_rejects_authority_mutation_and_unknown_fields() {
    let mut fixture: Value = serde_json::from_slice(&fs::read(fixture_path()).unwrap()).unwrap();
    fixture["authority"]["execution_authorized"] = Value::Bool(true);
    let authority_path = tempfile::NamedTempFile::new().unwrap();
    fs::write(authority_path.path(), serde_json::to_vec(&fixture).unwrap()).unwrap();
    assert!(
        execute(&DeviceCommand::RunnerExecutionIntentPreview {
            input: authority_path.path().display().to_string(),
        })
        .is_err()
    );

    fixture["authority"]["execution_authorized"] = Value::Bool(false);
    fixture["unexpected"] = Value::Bool(true);
    let unknown_path = tempfile::NamedTempFile::new().unwrap();
    fs::write(unknown_path.path(), serde_json::to_vec(&fixture).unwrap()).unwrap();
    assert!(
        execute(&DeviceCommand::RunnerExecutionIntentPreview {
            input: unknown_path.path().display().to_string(),
        })
        .is_err()
    );
}
